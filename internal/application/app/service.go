package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

type Repository interface {
	List(context.Context, domainapp.Filter) ([]domainapp.App, error)
	Get(context.Context, string) (domainapp.App, error)
	Create(context.Context, domainapp.UpsertInput) (domainapp.App, error)
	Update(context.Context, string, domainapp.UpsertInput) (domainapp.App, error)
	Delete(context.Context, string) error
	ListServices(context.Context, string) ([]domainapp.Service, error)
	ListServiceIdentities(context.Context, string) ([]domainapp.ServiceIdentity, error)
	GetService(context.Context, string, string) (domainapp.Service, error)
	CreateService(context.Context, string, domainapp.ServiceInput) (domainapp.Service, error)
	UpdateService(context.Context, string, string, domainapp.ServiceInput) (domainapp.Service, error)
	DeleteService(context.Context, string, string) error
}

type GitLabClient interface {
	ListProjects(context.Context, string, int) ([]domainapp.GitRepository, error)
	ListBranches(context.Context, string, string, int) ([]domainapp.GitReference, error)
	ListTags(context.Context, string, string, int) ([]domainapp.GitReference, error)
	ListCommits(context.Context, string, string, int, int) (domainapp.GitCommitPage, error)
}

type RepositoryCatalog interface {
	ListRepositories(context.Context, domainapp.SourceRepositoryFilter) ([]domainapp.SourceRepository, error)
	GetRepository(context.Context, string) (domainapp.SourceRepository, error)
	CreateRepository(context.Context, domainapp.SourceRepositoryInput) (domainapp.SourceRepository, error)
	UpdateRepository(context.Context, string, domainapp.SourceRepositoryInput) (domainapp.SourceRepository, error)
	DeleteRepository(context.Context, string) error
}

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type Service struct {
	analyzer            RepositoryAnalyzer
	deploymentTemplates DeploymentTemplateReader
	deploymentPackages  DeploymentPackageReader
	templates           BuildTemplateReader
	repo                Repository
	repositories        RepositoryCatalog
	gitlab              GitLabClient
	authorizer          domainaccess.Authorizer
	permissions         *appaccess.PermissionResolver
	audit               AuditRecorder
	operations          OperationRecorder
}

func New(repo Repository, gitlab GitLabClient, authorizer domainaccess.Authorizer, audit AuditRecorder, operations OperationRecorder) *Service {
	service := &Service{repo: repo, gitlab: gitlab, authorizer: authorizer, audit: audit, operations: operations}
	service.repositories, _ = repo.(RepositoryCatalog)
	service.analyzer, _ = gitlab.(RepositoryAnalyzer)
	return service
}

func (s *Service) SetPermissionResolver(permissions *appaccess.PermissionResolver) {
	s.permissions = permissions
}

func (s *Service) List(ctx context.Context, principal domainidentity.Principal, filter domainapp.Filter) ([]domainapp.App, error) {
	reader := *s
	reader.authorizer = appaccess.SnapshotForRead(ctx, s.authorizer)
	if err := reader.authorize(ctx, principal, domainaccess.ActionList, "Application", "", "", "", "", ""); err != nil {
		return nil, err
	}
	items, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "Application", "", string(domainaccess.ActionList), "success", "listed applications")
	allowed := make([]domainapp.App, 0, len(items))
	for _, item := range items {
		if err := reader.authorize(ctx, principal, domainaccess.ActionList, "Application", item.Name, item.Key, item.BusinessLineID, item.Group, item.ID); err != nil {
			continue
		}
		allowed = append(allowed, item)
	}
	if err := reader.attachServiceSummaries(ctx, principal, allowed); err != nil {
		return nil, err
	}
	return allowed, nil
}

func (s *Service) Get(ctx context.Context, principal domainidentity.Principal, applicationID string) (domainapp.App, error) {
	item, err := s.repo.Get(ctx, strings.TrimSpace(applicationID))
	if err != nil {
		return domainapp.App{}, normalizeRepoError(err)
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionView, "Application", item.Name, item.Key, item.BusinessLineID, item.Group, item.ID); err != nil {
		return domainapp.App{}, err
	}
	items := []domainapp.App{item}
	if err := s.attachServiceSummaries(ctx, principal, items); err != nil {
		return domainapp.App{}, err
	}
	item = items[0]
	_ = s.recordAudit(ctx, principal, "", "Application", item.Name, string(domainaccess.ActionView), "success", "viewed application")
	return item, nil
}

func (s *Service) Create(ctx context.Context, principal domainidentity.Principal, input domainapp.UpsertInput) (domainapp.App, error) {
	if err := validateInput(input); err != nil {
		return domainapp.App{}, err
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionCreate, "Application", input.Name, input.Key, input.BusinessLineID, input.Group, input.ID); err != nil {
		return domainapp.App{}, err
	}
	if err := s.authorizeRepositoryAssociations(ctx, principal, input.RepositoryIDs, nil); err != nil {
		return domainapp.App{}, err
	}
	if err := s.pinBuildTemplates(ctx, &input, domainapp.App{}); err != nil {
		return domainapp.App{}, err
	}
	item, err := s.repo.Create(ctx, input)
	if err != nil {
		return domainapp.App{}, normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "Application", item.Name, string(domainaccess.ActionCreate), "success", "created application")
	s.recordOperation(ctx, principal, "delivery.application.create", item.ID, item.Name, "created application")
	return item, nil
}

func (s *Service) Update(ctx context.Context, principal domainidentity.Principal, applicationID string, input domainapp.UpsertInput) (domainapp.App, error) {
	if err := validateInput(input); err != nil {
		return domainapp.App{}, err
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionUpdate, "Application", input.Name, input.Key, input.BusinessLineID, input.Group, strings.TrimSpace(applicationID)); err != nil {
		return domainapp.App{}, err
	}
	current, err := s.repo.Get(ctx, strings.TrimSpace(applicationID))
	if err != nil {
		return domainapp.App{}, normalizeRepoError(err)
	}
	if current.Name != input.Name || current.Key != input.Key || current.BusinessLineID != input.BusinessLineID || current.Group != input.Group {
		if err := s.authorize(ctx, principal, domainaccess.ActionUpdate, "Application", current.Name, current.Key, current.BusinessLineID, current.Group, current.ID); err != nil {
			return domainapp.App{}, err
		}
	}
	if input.ExpectedVersion == nil {
		input.ExpectedVersion = &current.Version
	}
	if err := s.authorizeRepositoryAssociations(ctx, principal, input.RepositoryIDs, current.RepositoryIDs); err != nil {
		return domainapp.App{}, err
	}
	if err := s.pinBuildTemplates(ctx, &input, current); err != nil {
		return domainapp.App{}, err
	}
	item, err := s.repo.Update(ctx, strings.TrimSpace(applicationID), input)
	if err != nil {
		return domainapp.App{}, normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "Application", item.Name, string(domainaccess.ActionUpdate), "success", "updated application")
	s.recordOperation(ctx, principal, "delivery.application.update", item.ID, item.Name, "updated application")
	return item, nil
}

func (s *Service) Delete(ctx context.Context, principal domainidentity.Principal, applicationID string) error {
	item, err := s.repo.Get(ctx, strings.TrimSpace(applicationID))
	if err != nil {
		return normalizeRepoError(err)
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionDelete, "Application", item.Name, item.Key, item.BusinessLineID, item.Group, item.ID); err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, applicationID); err != nil {
		return normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "Application", item.Name, string(domainaccess.ActionDelete), "success", "deleted application")
	s.recordOperation(ctx, principal, "delivery.application.delete", item.ID, item.Name, "deleted application")
	return nil
}

func (s *Service) ListServices(ctx context.Context, principal domainidentity.Principal, applicationID string) ([]domainapp.Service, error) {
	app, err := s.applicationForServiceList(ctx, principal, applicationID)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.ListServices(ctx, app.ID)
	if err != nil {
		return nil, normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "ApplicationService", app.Name, string(domainaccess.ActionList), "success", "listed application services")
	return items, nil
}

func (s *Service) ListServiceIdentities(ctx context.Context, principal domainidentity.Principal, applicationID string) ([]domainapp.ServiceIdentity, error) {
	app, err := s.applicationForServiceList(ctx, principal, applicationID)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.ListServiceIdentities(ctx, app.ID)
	if err != nil {
		return nil, normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "ApplicationService", app.Name, string(domainaccess.ActionList), "success", "listed application services")
	return items, nil
}

func (s *Service) applicationForServiceList(ctx context.Context, principal domainidentity.Principal, applicationID string) (domainapp.App, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationServicesView); err != nil {
		return domainapp.App{}, err
	}
	return s.Get(ctx, principal, applicationID)
}

func (s *Service) GetService(ctx context.Context, principal domainidentity.Principal, applicationID, serviceID string) (domainapp.Service, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationServicesView); err != nil {
		return domainapp.Service{}, err
	}
	app, err := s.Get(ctx, principal, applicationID)
	if err != nil {
		return domainapp.Service{}, err
	}
	item, err := s.repo.GetService(ctx, app.ID, strings.TrimSpace(serviceID))
	if err != nil {
		return domainapp.Service{}, normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "ApplicationService", item.Name, string(domainaccess.ActionView), "success", "viewed application service")
	return item, nil
}

// AuthorizeServiceImport checks the same application scope as normal creation without writing records.
func (s *Service) AuthorizeServiceImport(ctx context.Context, principal domainidentity.Principal, applicationID string, input domainapp.UpsertInput, services []domainapp.ServiceInput) error {
	app := domainapp.App{Key: input.Key, Name: input.Name, Group: "imported"}
	if applicationID == "" {
		if err := s.authorize(ctx, principal, domainaccess.ActionCreate, "Application", input.Name, input.Key, "", "imported", ""); err != nil {
			return err
		}
	} else {
		var err error
		app, err = s.repo.Get(ctx, applicationID)
		if err != nil {
			return normalizeRepoError(err)
		}
	}
	for _, service := range services {
		if strings.TrimSpace(service.ID) != "" {
			if err := s.authorizeExistingServiceImport(ctx, principal, app, service.ID); err != nil {
				return err
			}
			continue
		}
		if err := s.authorize(ctx, principal, domainaccess.ActionCreate, "ApplicationService", service.Name, service.Key, app.BusinessLineID, app.Group, app.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) authorizeExistingServiceImport(ctx context.Context, principal domainidentity.Principal, app domainapp.App, serviceID string) error {
	if app.ID == "" {
		return fmt.Errorf("%w: an existing service requires an existing application", apperrors.ErrInvalidArgument)
	}
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationServicesManage, "update")); err != nil {
		return err
	}
	service, err := s.repo.GetService(ctx, app.ID, strings.TrimSpace(serviceID))
	if err != nil {
		return normalizeRepoError(err)
	}
	if service.ID != strings.TrimSpace(serviceID) || service.ApplicationID != app.ID || !service.Enabled {
		return fmt.Errorf("%w: selected service is not available in this application", apperrors.ErrConflict)
	}
	return s.authorize(ctx, principal, domainaccess.ActionUpdate, "ApplicationService", service.Name, service.Key, app.BusinessLineID, app.Group, app.ID)
}

func (s *Service) CreateService(ctx context.Context, principal domainidentity.Principal, applicationID string, input domainapp.ServiceInput) (domainapp.Service, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationServicesManage, "create")); err != nil {
		return domainapp.Service{}, err
	}
	app, err := s.repo.Get(ctx, strings.TrimSpace(applicationID))
	if err != nil {
		return domainapp.Service{}, normalizeRepoError(err)
	}
	if err := validateServiceInput(input); err != nil {
		return domainapp.Service{}, err
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionCreate, "ApplicationService", input.Name, input.Key, app.BusinessLineID, app.Group, app.ID); err != nil {
		return domainapp.Service{}, err
	}
	if input.ExpectedVersion != nil {
		return domainapp.Service{}, fmt.Errorf("%w: new service has no expectedVersion", apperrors.ErrInvalidArgument)
	}
	if err := s.prepareServiceDeploymentTemplate(ctx, principal, app.ID, "", &input); err != nil {
		return domainapp.Service{}, err
	}
	item, err := s.repo.CreateService(ctx, app.ID, input)
	if err != nil {
		return domainapp.Service{}, normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "ApplicationService", item.Name, string(domainaccess.ActionUpdate), "success", "created application service")
	s.recordOperation(ctx, principal, "delivery.application-service.create", item.ID, item.Name, "created application service")
	return item, nil
}

func (s *Service) UpdateService(ctx context.Context, principal domainidentity.Principal, applicationID, serviceID string, input domainapp.ServiceInput) (domainapp.Service, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationServicesManage, "update")); err != nil {
		return domainapp.Service{}, err
	}
	app, err := s.repo.Get(ctx, strings.TrimSpace(applicationID))
	if err != nil {
		return domainapp.Service{}, normalizeRepoError(err)
	}
	if err := validateServiceInput(input); err != nil {
		return domainapp.Service{}, err
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionUpdate, "ApplicationService", input.Name, input.Key, app.BusinessLineID, app.Group, app.ID); err != nil {
		return domainapp.Service{}, err
	}
	if err := s.prepareServiceDeploymentTemplate(ctx, principal, app.ID, strings.TrimSpace(serviceID), &input); err != nil {
		return domainapp.Service{}, err
	}
	item, err := s.repo.UpdateService(ctx, app.ID, strings.TrimSpace(serviceID), input)
	if err != nil {
		return domainapp.Service{}, normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "ApplicationService", item.Name, string(domainaccess.ActionUpdate), "success", "updated application service")
	s.recordOperation(ctx, principal, "delivery.application-service.update", item.ID, item.Name, "updated application service")
	return item, nil
}

func (s *Service) DeleteService(ctx context.Context, principal domainidentity.Principal, applicationID, serviceID string) error {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationServicesManage, "delete")); err != nil {
		return err
	}
	app, err := s.repo.Get(ctx, strings.TrimSpace(applicationID))
	if err != nil {
		return normalizeRepoError(err)
	}
	item, err := s.repo.GetService(ctx, app.ID, strings.TrimSpace(serviceID))
	if err != nil {
		return normalizeRepoError(err)
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionDelete, "ApplicationService", item.Name, item.Key, app.BusinessLineID, app.Group, app.ID); err != nil {
		return err
	}
	if err := s.repo.DeleteService(ctx, app.ID, item.ID); err != nil {
		return normalizeRepoError(err)
	}
	_ = s.recordAudit(ctx, principal, "", "ApplicationService", item.Name, string(domainaccess.ActionDelete), "success", "deleted application service")
	s.recordOperation(ctx, principal, "delivery.application-service.delete", item.ID, item.Name, "deleted application service")
	return nil
}

func normalizeRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, apperrors.ErrNotFound) {
		return err
	}
	return err
}

func (s *Service) ListGitRepositories(ctx context.Context, principal domainidentity.Principal, search string, limit int) ([]domainapp.GitRepository, error) {
	if s.gitlab == nil {
		return nil, fmt.Errorf("%w: gitlab client is not configured", apperrors.ErrInvalidArgument)
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionList, "GitRepository", "", "", "", "", ""); err != nil {
		return nil, err
	}
	items, err := s.gitlab.ListProjects(ctx, search, limit)
	if err != nil {
		return nil, err
	}
	_ = s.recordAudit(ctx, principal, "", "GitRepository", "", string(domainaccess.ActionList), "success", "listed gitlab repositories")
	return items, nil
}

func (s *Service) ListGitBranches(ctx context.Context, principal domainidentity.Principal, projectID, search string, limit int) ([]domainapp.GitReference, error) {
	if s.gitlab == nil {
		return nil, fmt.Errorf("%w: gitlab client is not configured", apperrors.ErrInvalidArgument)
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionList, "GitBranch", projectID, "", "", "", ""); err != nil {
		return nil, err
	}
	items, err := s.gitlab.ListBranches(ctx, projectID, search, limit)
	if err != nil {
		return nil, err
	}
	_ = s.recordAudit(ctx, principal, "", "GitBranch", projectID, string(domainaccess.ActionList), "success", "listed gitlab branches")
	return items, nil
}

func (s *Service) ListGitTags(ctx context.Context, principal domainidentity.Principal, projectID, search string, limit int) ([]domainapp.GitReference, error) {
	if s.gitlab == nil {
		return nil, fmt.Errorf("%w: gitlab client is not configured", apperrors.ErrInvalidArgument)
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionList, "GitTag", projectID, "", "", "", ""); err != nil {
		return nil, err
	}
	items, err := s.gitlab.ListTags(ctx, projectID, search, limit)
	if err != nil {
		return nil, err
	}
	_ = s.recordAudit(ctx, principal, "", "GitTag", projectID, string(domainaccess.ActionList), "success", "listed gitlab tags")
	return items, nil
}

func (s *Service) ListGitCommits(ctx context.Context, principal domainidentity.Principal, projectID, search string, page, limit int) (domainapp.GitCommitPage, error) {
	if s.gitlab == nil {
		return domainapp.GitCommitPage{}, fmt.Errorf("%w: gitlab client is not configured", apperrors.ErrInvalidArgument)
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionList, "GitCommit", projectID, "", "", "", ""); err != nil {
		return domainapp.GitCommitPage{}, err
	}
	items, err := s.gitlab.ListCommits(ctx, projectID, search, page, limit)
	if err != nil {
		return domainapp.GitCommitPage{}, err
	}
	_ = s.recordAudit(ctx, principal, "", "GitCommit", projectID, string(domainaccess.ActionList), "success", "listed gitlab commits")
	return items, nil
}

func (s *Service) ListRepositories(ctx context.Context, principal domainidentity.Principal, filter domainapp.SourceRepositoryFilter) ([]domainapp.SourceRepository, error) {
	if err := s.authorize(ctx, principal, domainaccess.ActionList, "Repository", "", "", "", "", filter.ApplicationID); err != nil {
		return nil, err
	}
	if s.repositories == nil {
		return nil, fmt.Errorf("%w: repository catalog is unavailable", apperrors.ErrInvalidArgument)
	}
	return s.repositories.ListRepositories(ctx, filter)
}

func (s *Service) GetRepository(ctx context.Context, principal domainidentity.Principal, id string) (domainapp.SourceRepository, error) {
	if err := s.authorize(ctx, principal, domainaccess.ActionView, "Repository", id, "", "", "", ""); err != nil {
		return domainapp.SourceRepository{}, err
	}
	if s.repositories == nil {
		return domainapp.SourceRepository{}, fmt.Errorf("%w: repository catalog is unavailable", apperrors.ErrInvalidArgument)
	}
	return s.repositories.GetRepository(ctx, strings.TrimSpace(id))
}

func (s *Service) CreateRepository(ctx context.Context, principal domainidentity.Principal, input domainapp.SourceRepositoryInput) (domainapp.SourceRepository, error) {
	if err := validateSourceRepositoryInput(input); err != nil {
		return domainapp.SourceRepository{}, err
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionCreate, "Repository", input.Name, "", "", "", ""); err != nil {
		return domainapp.SourceRepository{}, err
	}
	if s.repositories == nil {
		return domainapp.SourceRepository{}, fmt.Errorf("%w: repository catalog is unavailable", apperrors.ErrInvalidArgument)
	}
	if err := s.validateRepositoryBindingChange(ctx, principal, input, domainapp.SourceRepository{}); err != nil {
		return domainapp.SourceRepository{}, err
	}
	item, err := s.repositories.CreateRepository(ctx, input)
	if err == nil {
		_ = s.recordAudit(ctx, principal, "", "Repository", item.Name, string(domainaccess.ActionCreate), "success", "created repository")
	}
	return item, err
}

func (s *Service) UpdateRepository(ctx context.Context, principal domainidentity.Principal, id string, input domainapp.SourceRepositoryInput) (domainapp.SourceRepository, error) {
	if err := validateSourceRepositoryInput(input); err != nil {
		return domainapp.SourceRepository{}, err
	}
	if err := s.authorize(ctx, principal, domainaccess.ActionUpdate, "Repository", input.Name, "", "", "", ""); err != nil {
		return domainapp.SourceRepository{}, err
	}
	if s.repositories == nil {
		return domainapp.SourceRepository{}, fmt.Errorf("%w: repository catalog is unavailable", apperrors.ErrInvalidArgument)
	}
	current, err := s.repositories.GetRepository(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainapp.SourceRepository{}, normalizeRepoError(err)
	}
	if err := s.validateRepositoryBindingChange(ctx, principal, input, current); err != nil {
		return domainapp.SourceRepository{}, err
	}
	return s.repositories.UpdateRepository(ctx, strings.TrimSpace(id), input)
}

func (s *Service) DeleteRepository(ctx context.Context, principal domainidentity.Principal, id string) error {
	if err := s.authorize(ctx, principal, domainaccess.ActionDelete, "Repository", id, "", "", "", ""); err != nil {
		return err
	}
	if s.repositories == nil {
		return fmt.Errorf("%w: repository catalog is unavailable", apperrors.ErrInvalidArgument)
	}
	return s.repositories.DeleteRepository(ctx, strings.TrimSpace(id))
}

func validateSourceRepositoryInput(input domainapp.SourceRepositoryInput) error {
	if err := validateSourceRepositoryIdentifiers(input); err != nil {
		return err
	}
	if strings.TrimSpace(input.Name) == "" {
		return fmt.Errorf("%w: repository name is required", apperrors.ErrInvalidArgument)
	}
	provider := strings.ToLower(strings.TrimSpace(input.Provider))
	if provider != "gitlab" && provider != "github" && provider != "gitea" && provider != "git" {
		return fmt.Errorf("%w: repository provider must be gitlab, github, gitea, or git", apperrors.ErrInvalidArgument)
	}
	protocol := strings.ToLower(strings.TrimSpace(input.Protocol))
	if protocol != "https" && protocol != "ssh" {
		return fmt.Errorf("%w: repository protocol must be https or ssh", apperrors.ErrInvalidArgument)
	}
	if err := validateSourceRepositoryURL(protocol, strings.TrimSpace(input.URL)); err != nil {
		return err
	}
	if provider == "gitlab" && strings.TrimSpace(input.GitLabProjectID) == "" {
		return fmt.Errorf("%w: gitlabProjectId is required for gitlab repositories", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateSourceRepositoryIdentifiers(input domainapp.SourceRepositoryInput) error {
	paired := (input.SourceConnectionID == "") == (input.ProviderRepositoryID == "")
	withinBounds := len(input.SourceConnectionID) <= 200 && len(input.ProviderRepositoryID) <= 512
	trimmed := strings.TrimSpace(input.SourceConnectionID) == input.SourceConnectionID &&
		strings.TrimSpace(input.ProviderRepositoryID) == input.ProviderRepositoryID
	if !paired || !withinBounds || !trimmed {
		return fmt.Errorf("%w: source connection and provider repository identifiers must be supplied together", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateSourceRepositoryURL(protocol, raw string) error {
	parsed, err := url.Parse(raw)
	if protocol == "https" {
		if err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil {
			return nil
		}
		return fmt.Errorf("%w: repository URL does not match protocol", apperrors.ErrInvalidArgument)
	}
	if err == nil && parsed.User != nil {
		if _, hasPassword := parsed.User.Password(); hasPassword {
			return fmt.Errorf("%w: repository URL does not match protocol", apperrors.ErrInvalidArgument)
		}
	}
	validURLSSH := err == nil && parsed.Scheme == "ssh" && parsed.Host != ""
	validSCPLike := strings.Contains(raw, "@") && strings.Contains(raw, ":") && !strings.ContainsAny(raw, " \t\r\n")
	if !validURLSSH && !validSCPLike {
		return fmt.Errorf("%w: repository URL does not match protocol", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateInput(input domainapp.UpsertInput) error {
	if input.ExpectedVersion != nil && *input.ExpectedVersion < 1 {
		return fmt.Errorf("%w: expectedVersion must be positive", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(input.Name) == "" {
		return fmt.Errorf("%w: application name is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(input.Key) == "" {
		return fmt.Errorf("%w: application key is required", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateServiceInput(input domainapp.ServiceInput) error {
	if err := input.ValidateServiceRole(); err != nil {
		return err
	}
	if strings.TrimSpace(input.Name) == "" {
		return fmt.Errorf("%w: service name is required", apperrors.ErrInvalidArgument)
	}
	if strings.TrimSpace(input.Key) == "" {
		return fmt.Errorf("%w: service key is required", apperrors.ErrInvalidArgument)
	}
	if input.ServiceKind != "" {
		switch input.ServiceKind {
		case domainapp.ServiceKindKubernetesWorkload, domainapp.ServiceKindHelmRelease, domainapp.ServiceKindExternalService, domainapp.ServiceKindJob:
		default:
			return fmt.Errorf("%w: unsupported serviceKind %s", apperrors.ErrInvalidArgument, input.ServiceKind)
		}
	}
	for _, container := range input.Containers {
		if strings.TrimSpace(container.Name) == "" {
			return fmt.Errorf("%w: container name is required", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func applicationScopePermission(kind string, action domainaccess.Action) string {
	read := action == domainaccess.ActionView || action == domainaccess.ActionList || action == domainaccess.ActionWatch
	switch kind {
	case "Application":
		if read {
			return appaccess.PermDeliveryApplicationsView
		}
		return "delivery.application." + string(action)
	case "ApplicationService":
		if read {
			return appaccess.PermDeliveryApplicationServicesView
		}
		return appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationServicesManage, string(action))
	case "GitRepository", "GitBranch", "GitTag", "GitCommit":
		return appaccess.PermDeliveryApplicationsView
	case "Repository":
		if read {
			return appaccess.PermDeliveryApplicationsView
		}
		return appaccess.ManagedActionPermission(appaccess.PermDeliveryRegistriesManage, string(action))
	default:
		return ""
	}
}

func (s *Service) authorize(ctx context.Context, principal domainidentity.Principal, action domainaccess.Action, resourceKind, resourceName, owner, businessLineID, applicationGroup, applicationID string) error {
	if s.authorizer == nil {
		return nil
	}
	decision, err := s.authorizer.Authorize(ctx, domainaccess.Request{
		PermissionKey: applicationScopePermission(resourceKind, action),
		Principal:     principal,
		Action:        action,
		Subject: domainaccess.SubjectAttributes{
			UserID:   principal.UserID,
			Roles:    principal.Roles,
			Teams:    principal.Teams,
			Projects: principal.Projects,
			Tags:     principal.Tags,
		},
		Resource: domainaccess.ResourceAttributes{
			Kind:  resourceKind,
			Name:  resourceName,
			Owner: owner,
		},
		Delivery: domainaccess.DeliveryAttributes{
			BusinessLineID:   strings.TrimSpace(businessLineID),
			ApplicationGroup: strings.TrimSpace(applicationGroup),
			ApplicationID:    strings.TrimSpace(applicationID),
		},
		Context: domainaccess.ContextAttributes{
			Source:     requestctx.FromContext(ctx).Source,
			OccurredAt: time.Now().UTC(),
		},
	})
	if err != nil {
		return err
	}
	if !decision.Allowed {
		return fmt.Errorf("%w: %s", apperrors.ErrAccessDenied, decision.Reason)
	}
	return nil
}

func (s *Service) recordAudit(ctx context.Context, principal domainidentity.Principal, namespace, resourceKind, resourceName, action, result, summary string) error {
	if s.audit == nil {
		return nil
	}
	meta := requestctx.FromContext(ctx)
	return s.audit.Record(ctx, domainaudit.Entry{
		ID:            uuid.NewString(),
		ActorID:       principal.UserID,
		ActorName:     principal.UserName,
		Roles:         principal.Roles,
		Teams:         principal.Teams,
		Namespace:     namespace,
		ResourceKind:  resourceKind,
		ResourceName:  resourceName,
		Action:        action,
		Result:        result,
		Summary:       summary,
		RequestPath:   meta.Path,
		RequestMethod: meta.Method,
		RequestID:     meta.RequestID,
		SourceIP:      meta.SourceIP,
		Metadata: map[string]any{
			"source": meta.Source,
		},
	})
}

func (s *Service) recordOperation(ctx context.Context, principal domainidentity.Principal, operationType, targetID, targetLabel, summary string) {
	if s.operations == nil {
		return
	}
	_ = s.operations.Record(ctx, operationentry.New(
		ctx,
		principal,
		operationType,
		map[string]any{
			"module":       "delivery",
			"resourceKind": "Application",
			"targetId":     targetID,
			"targetLabel":  targetLabel,
		},
		"success",
		summary,
		map[string]any{
			"targetId": targetID,
		},
	))
}
