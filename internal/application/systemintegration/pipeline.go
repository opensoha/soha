package systemintegration

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domain "github.com/opensoha/soha/internal/domain/systemintegration"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/netguard"
)

// Called after application/repository authorization, before an execution exists.
func (s *Service) PrepareExternalPipeline(ctx context.Context, repository domainapp.SourceRepository, configuration sohaapi.ExternalPipelineConfiguration, sourceCommit string) (sohaapi.ExternalPipelineExecutionSpec, error) {
	spec := sohaapi.ExternalPipelineExecutionSpec{
		Configuration:      configuration,
		RepositoryID:       repository.ID,
		RepositoryURL:      repository.URL,
		SourceConnectionID: repository.SourceConnectionID,
		ProviderProjectID:  repository.ProviderRepositoryID,
		SourceCommit:       sourceCommit,
	}
	if !validAnalysisCommit(sourceCommit) {
		return spec, fmt.Errorf("%w: external pipeline requires a frozen source commit", apperrors.ErrInvalidArgument)
	}
	switch configuration.Provider {
	case sohaapi.ExternalPipelineGitLab:
		project, err := strconv.ParseInt(spec.ProviderProjectID, 10, 64)
		if err != nil || project <= 0 || repository.Provider != domain.ProviderGitLab {
			return spec, fmt.Errorf("%w: external pipeline requires a registered GitLab project and frozen source commit", apperrors.ErrInvalidArgument)
		}
		item, err := s.repo.Get(ctx, spec.SourceConnectionID)
		if err != nil {
			return spec, err
		}
		spec.ConnectionEndpoint = sourceProviderBaseURL(item)
		provider, closeClient, err := s.ExternalPipelineProvider(ctx, spec)
		if err != nil {
			return spec, err
		}
		defer closeClient()
		spec.PipelineCommit, err = provider.ResolvePipelineTag(ctx, spec.ProviderProjectID, configuration.PipelineTag)
		if err == nil && !validAnalysisCommit(spec.PipelineCommit) {
			err = fmt.Errorf("%w: invalid CI definition commit", apperrors.ErrInvalidArgument)
		}
		return spec, err
	case sohaapi.ExternalPipelineGitHubActions:
		if repository.Provider != domain.ProviderGitHub || spec.SourceConnectionID == "" || spec.ProviderProjectID == "" || strings.TrimSpace(configuration.WorkflowFile) == "" {
			return spec, fmt.Errorf("%w: GitHub Actions pipeline requires a registered GitHub repository and workflowFile", apperrors.ErrInvalidArgument)
		}
		item, err := s.repo.Get(ctx, spec.SourceConnectionID)
		if err != nil {
			return spec, err
		}
		spec.ConnectionEndpoint = sourceProviderBaseURL(item)
		provider, closeClient, err := s.ExternalPipelineProvider(ctx, spec)
		if err != nil {
			return spec, err
		}
		defer closeClient()
		spec.PipelineCommit, err = provider.ResolvePipelineTag(ctx, spec.ProviderProjectID, configuration.PipelineTag)
		if err == nil && !validAnalysisCommit(spec.PipelineCommit) {
			err = fmt.Errorf("%w: invalid CI definition commit", apperrors.ErrInvalidArgument)
		}
		return spec, err
	case sohaapi.ExternalPipelineWebhook:
		integrationID := strings.TrimSpace(configuration.WebhookIntegrationID)
		if integrationID == "" {
			return spec, fmt.Errorf("%w: webhook pipeline requires webhookIntegrationId", apperrors.ErrInvalidArgument)
		}
		item, err := s.repo.Get(ctx, integrationID)
		if err != nil {
			return spec, err
		}
		if !item.Enabled || item.Category != domain.CategoryCICD || item.ProviderType != domain.ProviderWebhook {
			return spec, fmt.Errorf("%w: webhook pipeline integration is unavailable", apperrors.ErrAccessDenied)
		}
		spec.SourceConnectionID = item.ID
		spec.ConnectionEndpoint = strings.TrimRight(configurationMap(item.Configuration)["base_url"], "/")
		if spec.ProviderProjectID == "" {
			spec.ProviderProjectID = repository.ID
		}
		spec.PipelineCommit = sourceCommit
		_, closeClient, err := s.ExternalPipelineProvider(ctx, spec)
		if err != nil {
			return spec, err
		}
		closeClient()
		return spec, nil
	default:
		return spec, fmt.Errorf("%w: unsupported external pipeline provider", apperrors.ErrInvalidArgument)
	}
}

// Recreate the authenticated adapter per action so connection revocation, OAuth
// rotation and endpoint policy are checked without persisting plaintext tokens.
func (s *Service) ExternalPipelineProvider(ctx context.Context, spec sohaapi.ExternalPipelineExecutionSpec) (domainbuild.PipelineProvider, func(), error) {
	item, err := s.repo.Get(ctx, spec.SourceConnectionID)
	if err != nil {
		return nil, nil, err
	}
	configuration := configurationMap(item.Configuration)
	switch spec.Configuration.Provider {
	case sohaapi.ExternalPipelineGitLab:
		if !item.Enabled || item.Category != domain.CategorySourceControl || item.ProviderType != domain.ProviderGitLab || sourceProviderBaseURL(item) != spec.ConnectionEndpoint {
			return nil, nil, fmt.Errorf("%w: frozen pipeline connection is unavailable or changed", apperrors.ErrAccessDenied)
		}
		return s.sourcePipelineProvider(ctx, item, spec, configuration)
	case sohaapi.ExternalPipelineGitHubActions:
		if !item.Enabled || item.Category != domain.CategorySourceControl || item.ProviderType != domain.ProviderGitHub || sourceProviderBaseURL(item) != spec.ConnectionEndpoint {
			return nil, nil, fmt.Errorf("%w: frozen pipeline connection is unavailable or changed", apperrors.ErrAccessDenied)
		}
		return s.sourcePipelineProvider(ctx, item, spec, configuration)
	case sohaapi.ExternalPipelineWebhook:
		if !item.Enabled || item.Category != domain.CategoryCICD || item.ProviderType != domain.ProviderWebhook || strings.TrimRight(configuration["base_url"], "/") != spec.ConnectionEndpoint {
			return nil, nil, fmt.Errorf("%w: frozen webhook pipeline connection is unavailable or changed", apperrors.ErrAccessDenied)
		}
		client, err := webhookPipelineHTTPClient(ctx, item)
		if err != nil {
			return nil, nil, err
		}
		credentials, err := s.decryptCredentials(ctx, item.ID)
		if err != nil {
			client.CloseIdleConnections()
			return nil, nil, err
		}
		factory := s.pipelineAdapters[item.ProviderType]
		if factory == nil {
			client.CloseIdleConnections()
			return nil, nil, fmt.Errorf("%w: webhook pipeline adapter is unavailable", apperrors.ErrInvalidArgument)
		}
		provider, err := factory.Build(item, credentials, client)
		if err != nil {
			client.CloseIdleConnections()
			return nil, nil, err
		}
		return provider, client.CloseIdleConnections, nil
	default:
		return nil, nil, fmt.Errorf("%w: frozen pipeline provider is unsupported", apperrors.ErrAccessDenied)
	}
}

func (s *Service) sourcePipelineProvider(ctx context.Context, item domain.Integration, spec sohaapi.ExternalPipelineExecutionSpec, configuration map[string]string) (domainbuild.PipelineProvider, func(), error) {
	_, base, allowed, err := deliveryGitPolicy(item, spec.RepositoryURL)
	if err != nil {
		return nil, nil, err
	}
	client, err := netguard.PinnedHTTPSClient(ctx, base.Hostname(), sourceGitPort(base), allowed, configuration["git_ca_certificate"])
	if err != nil {
		return nil, nil, err
	}
	provider, err := s.pipelineAdapter(ctx, item, spec, client)
	if err != nil {
		client.CloseIdleConnections()
		return nil, nil, err
	}
	return provider, client.CloseIdleConnections, nil
}

func (s *Service) pipelineAdapter(ctx context.Context, item domain.Integration, spec sohaapi.ExternalPipelineExecutionSpec, client *http.Client) (domainbuild.PipelineProvider, error) {
	credentials, err := s.decryptCredentials(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	if item.ProviderType == domain.ProviderGitLab {
		item, credentials, err = s.refreshOAuthCredentials(ctx, item, credentials, client)
		if err != nil {
			return nil, err
		}
	}
	factory := s.adapters[item.ProviderType]
	if factory == nil {
		return nil, apperrors.ErrAccessDenied
	}
	adapter, err := factory.Build(item, credentials, client)
	if err != nil {
		return nil, err
	}
	reader, ok := adapter.(domainapp.SourceMetadataReader)
	if !ok {
		return nil, apperrors.ErrAccessDenied
	}
	if err := validateSourceIdentity(ctx, reader, spec.ProviderProjectID, spec.RepositoryURL); err != nil {
		return nil, err
	}
	provider, ok := adapter.(domainbuild.PipelineProvider)
	if !ok {
		return nil, fmt.Errorf("%w: source connection has no pipeline adapter", apperrors.ErrInvalidArgument)
	}
	return provider, nil
}
