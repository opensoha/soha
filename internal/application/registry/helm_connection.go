package registry

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainregistry "github.com/opensoha/soha/internal/domain/registry"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func effectiveRegistryPort(u *url.URL) string {
	if port := strings.TrimSpace(u.Port()); port != "" {
		return port
	}
	switch strings.ToLower(strings.TrimSpace(u.Scheme)) {
	case "http":
		return "80"
	case "https", "oci":
		return "443"
	default:
		return ""
	}
}

// ResolveHelmCredentials reuses a configured registry connection for private
// HTTPS/OCI Helm chart fetches. Credentials are scoped strictly to the
// connection's normalized origin (scheme policy, host, and port) to prevent
// cross-origin leakage.
func (s *Service) ResolveHelmCredentials(ctx context.Context, principal domainidentity.Principal, connectionID, repositoryURL string) (map[string]string, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryRegistriesView); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(connectionID)
	if id == "" {
		return nil, fmt.Errorf("%w: connectionId is required", apperrors.ErrInvalidArgument)
	}
	repoURL, err := url.Parse(strings.TrimSpace(repositoryURL))
	if err != nil || repoURL.Hostname() == "" || repoURL.User != nil {
		return nil, fmt.Errorf("%w: invalid Helm repository URL", apperrors.ErrInvalidArgument)
	}
	repoScheme := strings.ToLower(strings.TrimSpace(repoURL.Scheme))
	if repoScheme != "https" && repoScheme != "http" && repoScheme != "oci" {
		return nil, fmt.Errorf("%w: unsupported Helm repository scheme", apperrors.ErrInvalidArgument)
	}
	item, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return nil, fmt.Errorf("%w: registry connection %q not found", apperrors.ErrNotFound, id)
		}
		return nil, err
	}
	if repoScheme == "http" && !item.Insecure {
		return nil, fmt.Errorf("%w: plaintext HTTP Helm repository is not allowed for TLS registry connection", apperrors.ErrAccessDenied)
	}
	endpoint, err := registryEndpoint(item.Endpoint, item.Insecure)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(endpoint.Hostname(), repoURL.Hostname()) || effectiveRegistryPort(endpoint) != effectiveRegistryPort(repoURL) {
		return nil, fmt.Errorf("%w: Helm repository origin does not match registry connection", apperrors.ErrAccessDenied)
	}
	return s.helmConnectionCredentials(item)
}

func (s *Service) helmConnectionCredentials(item domainregistry.Connection) (map[string]string, error) {
	credentials := map[string]string{}
	if strings.TrimSpace(item.Username) != "" {
		credentials["CHART_USERNAME"] = strings.TrimSpace(item.Username)
	}
	if strings.TrimSpace(item.Secret) != "" {
		secret, err := s.decryptImageCredential(item.Secret)
		if err != nil {
			return nil, err
		}
		credentials["CHART_PASSWORD"] = secret
	}
	if ca, ok := item.Metadata["caCertificate"].(string); ok && strings.TrimSpace(ca) != "" {
		credentials["CHART_CA_CERT"] = ca
	}
	return credentials, nil
}
