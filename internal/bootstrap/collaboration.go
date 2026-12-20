package bootstrap

import (
	"context"
	"fmt"
	"strings"

	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	apiroutes "github.com/opensoha/soha/internal/api/routes"
	appcollab "github.com/opensoha/soha/internal/application/collaboration"
	domaindirectory "github.com/opensoha/soha/internal/domain/directorysync"
	feishucollab "github.com/opensoha/soha/internal/infrastructure/collaboration/feishu"
	feishudirectory "github.com/opensoha/soha/internal/infrastructure/directoryconnector/feishu"
	collabrepo "github.com/opensoha/soha/internal/repository/collaboration"
	directorysyncrepo "github.com/opensoha/soha/internal/repository/directorysync"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

func wireCollaboration(deps *apiroutes.Dependencies, db *gorm.DB, repos *repositories, core *coreServices) (*appcollab.Service, error) {
	if deps == nil || db == nil || core == nil {
		return nil, nil
	}
	repo, err := collabrepo.New(db)
	if err != nil {
		return nil, fmt.Errorf("wire collaboration repository: %w", err)
	}
	var dirRepo *directorysyncrepo.Repository
	if repos != nil {
		dirRepo = repos.directorySyncRepository
	}
	tokenResolver := feishudirectory.NewTenantTokenResolver(core.settingsService, nil, "")
	feishuTokens := func(ctx context.Context, directoryConnectionID string) (string, error) {
		if dirRepo == nil {
			return "", fmt.Errorf("%w: directory sync repository is unavailable", apperrors.ErrServiceUnavailable)
		}
		conn, _, err := dirRepo.GetConnection(ctx, strings.TrimSpace(directoryConnectionID))
		if err != nil {
			return "", err
		}
		return tokenResolver(ctx, conn)
	}
	registry := appcollab.NewRegistry(
		appcollab.NewSohaNativeProvider(),
		feishucollab.NewProvider(feishuTokens),
	)
	users := directoryExternalUserResolver{repo: dirRepo}
	secrets := directoryWebhookSecretResolver{repo: dirRepo}
	service := appcollab.NewService(repo, registry, users, secrets)
	deps.Collaboration = apiHandlers.NewCollaborationHandler(service, core.permissionResolver)
	return service, nil
}

type directoryExternalUserResolver struct {
	repo *directorysyncrepo.Repository
}

func (r directoryExternalUserResolver) ResolveExternalUserID(ctx context.Context, connectionID, _ string, localUserID string) (string, error) {
	if r.repo == nil {
		return "", fmt.Errorf("%w: directory sync repository is unavailable", apperrors.ErrServiceUnavailable)
	}
	connID := strings.TrimSpace(connectionID)
	target := strings.TrimSpace(localUserID)
	if connID == "" || target == "" {
		return "", fmt.Errorf("%w: connection id and local user id are required", apperrors.ErrInvalidArgument)
	}
	people, err := r.repo.ListPeople(ctx, connID)
	if err != nil {
		return "", err
	}
	for _, person := range people {
		if person.LocalUserID != target || person.Status != domaindirectory.ProjectionActive || person.ArchivedAt != nil || person.DepartedAt != nil {
			continue
		}
		if id := strings.TrimSpace(person.ProviderSubject); id != "" {
			return id, nil
		}
		if id := strings.TrimSpace(person.ExternalID); id != "" {
			return id, nil
		}
	}
	return "", fmt.Errorf("%w: active external user mapping for %q", apperrors.ErrNotFound, target)
}

type directoryWebhookSecretResolver struct {
	repo *directorysyncrepo.Repository
}

// ResolveSecretValue resolves directory-connection webhook secrets encoded as
// "dirconn:<connectionId>:encrypt_key" or "dirconn:<connectionId>:verification_token".
func (r directoryWebhookSecretResolver) ResolveSecretValue(ctx context.Context, secretRefID string) (string, error) {
	ref := strings.TrimSpace(secretRefID)
	if ref == "" {
		return "", nil
	}
	if strings.HasPrefix(ref, "dirconn:") && r.repo != nil {
		parts := strings.SplitN(strings.TrimPrefix(ref, "dirconn:"), ":", 2)
		if len(parts) == 2 {
			cred, err := r.repo.GetWebhookCredential(ctx, strings.TrimSpace(parts[0]))
			if err != nil {
				return "", err
			}
			switch parts[1] {
			case "encrypt_key":
				return cred.EncryptKey, nil
			case "verification_token":
				return cred.VerificationToken, nil
			}
		}
	}
	return "", fmt.Errorf("%w: secret reference %q cannot be resolved by collaboration runtime", apperrors.ErrNotFound, ref)
}
