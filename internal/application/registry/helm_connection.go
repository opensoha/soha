package registry

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// ResolveHelmCredentials reuses a configured registry connection for private
// HTTPS/OCI Helm chart fetches. Credentials are scoped strictly to the
// connection's host to prevent cross-origin leakage.
func (s *Service) ResolveHelmCredentials(ctx context.Context, principal domainidentity.Principal, connectionID, repositoryURL string) (map[string]string, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryRegistriesView); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(connectionID)
	if id == "" {
		return nil, fmt.Errorf("%w: connectionId is required", apperrors.ErrInvalidArgument)
	}
	repoURL, err := url.Parse(strings.TrimSpace(repositoryURL))
	if err != nil || repoURL.Hostname() == "" {
		return nil, fmt.Errorf("%w: invalid Helm repository URL", apperrors.ErrInvalidArgument)
	}
	items, err := s.repo.List(ctx, 10000)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.ID != id {
			continue
		}
		endpoint, err := registryEndpoint(item.Endpoint, item.Insecure)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(endpoint.Hostname(), repoURL.Hostname()) {
			return nil, fmt.Errorf("%w: Helm repository host does not match registry connection", apperrors.ErrAccessDenied)
		}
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
	return nil, fmt.Errorf("%w: registry connection %q not found", apperrors.ErrNotFound, id)
}
