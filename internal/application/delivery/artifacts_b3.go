package delivery

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appexecution "github.com/opensoha/soha/internal/application/execution"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

type ArtifactObjectReader interface {
	Open(ctx context.Context, integrationID, key string) (io.ReadCloser, error)
}

type TestRunTraceReader interface {
	ListTestRuns(context.Context, domaintest.TestRunFilter) ([]domaintest.TestRun, error)
}

type deliveryViewOptions struct {
	testRuns TestRunTraceReader
	basePath string
}

func (v deliveryViewOptions) ListTestRuns(ctx context.Context, filter domaintest.TestRunFilter) ([]domaintest.TestRun, error) {
	if v.testRuns == nil {
		return nil, nil
	}
	return v.testRuns.ListTestRuns(ctx, filter)
}

type downloadableArtifactReader interface {
	GetExecutionArtifact(ctx context.Context, artifactID string) (domaindelivery.ExecutionArtifact, error)
	GetUploadTicket(ctx context.Context, id string) (domaindelivery.ArtifactUploadTicket, error)
}

func (s *Service) SetArtifactObjectStorage(store ArtifactObjectReader) { s.artifactStorage = store }

func (s *Service) SetTestRunTraceReader(reader TestRunTraceReader) {
	if options, ok := s.testRunTraceReader.(deliveryViewOptions); ok {
		options.testRuns = reader
		s.testRunTraceReader = options
	} else {
		s.testRunTraceReader = reader
	}
}

func (s *Service) SetAPIBasePath(basePath string) {
	options, ok := s.testRunTraceReader.(deliveryViewOptions)
	if !ok {
		options.testRuns = s.testRunTraceReader
	}
	basePath = strings.Trim(strings.TrimSpace(basePath), "/")
	if basePath == "" {
		s.testRunTraceReader = options.testRuns
		return
	}
	options.basePath = "/" + basePath
	s.testRunTraceReader = options
}

type channelAPIBasePathKey struct{}

func (s *Service) WithChannelAPIBasePath(ctx context.Context, basePath string) context.Context {
	return context.WithValue(ctx, channelAPIBasePathKey{}, strings.TrimRight(basePath, "/"))
}

func (s *Service) channelAPIBasePath(ctx context.Context) string {
	if basePath, ok := ctx.Value(channelAPIBasePathKey{}).(string); ok {
		return basePath
	}
	if options, ok := s.testRunTraceReader.(deliveryViewOptions); ok {
		return options.basePath
	}
	return "/api/v1"
}

func (s *Service) PromoteReleaseBundle(ctx context.Context, principal domainidentity.Principal, bundleID string, input domaindelivery.ReleaseBundlePromoteInput) (domaindelivery.ReleaseBundle, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleasesTrigger); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	bundle, err := s.scopedReleaseBundle(ctx, principal, bundleID)
	if err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	targetID := strings.TrimSpace(input.TargetApplicationEnvironmentID)
	if targetID == "" || targetID == bundle.ApplicationEnvironmentID {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("%w: promotion requires a different target application environment", apperrors.ErrInvalidArgument)
	}
	if err := s.authorizeRuntimeScope(ctx, principal, bundle.ApplicationID, targetID); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	if bundle.Status != "ready" {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("%w: only ready release bundles can be promoted", apperrors.ErrInvalidArgument)
	}
	build, err := s.bundleBuildTask(ctx, principal, bundle)
	if err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	if err := validatePromotionArtifact(bundle, build); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	promoted := promotedBuildBundle(bundle, build, uuid.NewString(), targetID)
	promoted.Version = firstNonEmpty(input.Version, bundle.Version)
	delete(promoted.Metadata, "promotionReason")
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		promoted.Metadata["promotionReason"] = reason
	}
	promoted, err = s.repository.CreateReleaseBundle(ctx, promoted)
	if err == nil {
		s.recordArtifactAction(ctx, principal, "delivery.bundle.promote", "ReleaseBundle", promoted.ID)
	}
	return promoted, err
}

func validatePromotionArtifact(bundle domaindelivery.ReleaseBundle, build domaindelivery.ExecutionTask) error {
	if bundle.EffectiveArtifactKind() != domaindelivery.ArtifactKindOCIImage {
		return validateBundlePackageManifest(bundle, build)
	}
	image, err := domaindelivery.ImmutableImageReference(bundle.ArtifactRef, bundle.ArtifactDigest)
	if err != nil {
		return fmt.Errorf("%w: invalid immutable bundle image: %v", apperrors.ErrInvalidArgument, err)
	}
	actual, err := appexecution.BuildArtifactImage(build)
	if err != nil || actual != image {
		return fmt.Errorf("%w: bundle image disagrees with its completed build", apperrors.ErrInvalidArgument)
	}
	return nil
}

func (s *Service) scopedReleaseBundle(ctx context.Context, principal domainidentity.Principal, bundleID string) (domaindelivery.ReleaseBundle, error) {
	bundleID = strings.TrimSpace(bundleID)
	if bundleID == "" {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("%w: releaseBundleId is required", apperrors.ErrInvalidArgument)
	}
	bundle, err := s.repository.GetReleaseBundle(ctx, bundleID)
	if err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	if err := s.authorizeRuntimeScope(ctx, principal, bundle.ApplicationID, bundle.ApplicationEnvironmentID); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	return bundle, nil
}

func (s *Service) DownloadArtifact(ctx context.Context, principal domainidentity.Principal, artifactID string) (domaindelivery.ExecutionArtifact, io.ReadCloser, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return domaindelivery.ExecutionArtifact{}, nil, err
	}
	repo, ok := s.repository.(downloadableArtifactReader)
	if !ok || s.artifactStorage == nil {
		return domaindelivery.ExecutionArtifact{}, nil, fmt.Errorf("%w: artifact download is unavailable", apperrors.ErrServiceUnavailable)
	}
	artifact, err := repo.GetExecutionArtifact(ctx, strings.TrimSpace(artifactID))
	if err != nil {
		return domaindelivery.ExecutionArtifact{}, nil, err
	}
	if err := s.authorizeRuntimeScope(ctx, principal, artifact.ApplicationID, artifact.ApplicationEnvironmentID); err != nil {
		return domaindelivery.ExecutionArtifact{}, nil, err
	}
	ticket, err := repo.GetUploadTicket(ctx, artifact.ID)
	if err != nil {
		return domaindelivery.ExecutionArtifact{}, nil, err
	}
	if ticket.Status != domaindelivery.UploadTicketStatusCompleted || ticket.ArtifactID != artifact.ID ||
		ticket.ExecutionTaskID == "" || ticket.ExecutionTaskID != artifact.ExecutionTaskID || !validArtifactObjectKey(ticket.StorageKey) {
		return domaindelivery.ExecutionArtifact{}, nil, fmt.Errorf("%w: artifact has no matching completed storage upload", apperrors.ErrInvalidArgument)
	}
	body, err := s.artifactStorage.Open(ctx, ticket.StorageIntegrationID, ticket.StorageKey)
	if err != nil {
		return domaindelivery.ExecutionArtifact{}, nil, err
	}
	artifact.SizeBytes = ticket.SizeBytes
	artifact.Metadata = map[string]any{"contentType": ticket.ContentType}
	s.recordArtifactAction(ctx, principal, "delivery.artifact.download", "ExecutionArtifact", artifact.ID)
	return artifact, body, nil
}

func validArtifactObjectKey(key string) bool {
	decoded, err := url.PathUnescape(key)
	return relativeArtifactObjectKey(key) && (err != nil || relativeArtifactObjectKey(decoded))
}

func relativeArtifactObjectKey(key string) bool {
	firstSegment, _, _ := strings.Cut(key, "/")
	return strings.Trim(key, "./") != "" && !strings.HasPrefix(key, "/") && !strings.ContainsRune(firstSegment, ':') &&
		!strings.ContainsRune(key, '\\') && strings.IndexFunc(key, unicode.IsControl) < 0 && !slices.Contains(strings.Split(key, "/"), "..")
}

func (s *Service) recordArtifactAction(ctx context.Context, principal domainidentity.Principal, action, kind, id string) {
	meta := requestctx.FromContext(ctx)
	if s.audit != nil {
		_ = s.audit.Record(ctx, domainaudit.Entry{
			ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams,
			ResourceKind: kind, ResourceName: id, Action: action, Result: "success", Summary: action,
			RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP,
		})
	}
	if s.operations != nil && action != "delivery.artifact.download" {
		_ = s.operations.Record(ctx, operationentry.New(ctx, principal, action,
			map[string]any{"module": "delivery", "resourceKind": kind, "targetId": id}, "success", action, nil))
	}
}
