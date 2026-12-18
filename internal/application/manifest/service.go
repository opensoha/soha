package manifest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type RevisionPromoter interface {
	PromoteRevision(context.Context, domainidentity.Principal, domainmanifest.Package, int) error
}

type ApplicationReader interface {
	List(context.Context, domainidentity.Principal, domainapp.Filter) ([]domainapp.App, error)
	Get(context.Context, domainidentity.Principal, string) (domainapp.App, error)
	GetService(context.Context, domainidentity.Principal, string, string) (domainapp.Service, error)
}

type EnvironmentReader interface {
	GetApplicationEnvironment(context.Context, domainidentity.Principal, string) (domaincatalog.ApplicationEnvironment, error)
}

type ClusterReader interface {
	GetConnection(context.Context, string) (domaincluster.Connection, error)
}

type Service struct {
	deploymentTemplates DeploymentTemplateReader
	repository          domainmanifest.Repository
	applications        ApplicationReader
	environments        EnvironmentReader
	clusters            ClusterReader
	authorizer          domainaccess.Authorizer
	permissions         *appaccess.PermissionResolver
	audit               AuditRecorder
	operations          OperationRecorder
	promoter            RevisionPromoter
}

func New(repository domainmanifest.Repository, applications ApplicationReader, environments EnvironmentReader, clusters ClusterReader, authorizer domainaccess.Authorizer, permissions *appaccess.PermissionResolver, audit AuditRecorder, operations OperationRecorder) *Service {
	return &Service{repository: repository, applications: applications, environments: environments, clusters: clusters, authorizer: authorizer, permissions: permissions, audit: audit, operations: operations}
}

func (s *Service) SetRevisionPromoter(promoter RevisionPromoter) {
	s.promoter = promoter
}

func (s *Service) List(ctx context.Context, principal domainidentity.Principal, filter domainmanifest.Filter) (domainmanifest.Page, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryApplicationsView); err != nil {
		return domainmanifest.Page{}, err
	}
	filter.Page, filter.PageSize = normalizePagination(filter.Page, filter.PageSize, filter.Limit)
	cluster, err := s.loadCluster(ctx, filter.ClusterID)
	if err != nil {
		return domainmanifest.Page{}, err
	}
	reader := *s
	reader.authorizer = appaccess.SnapshotForRead(ctx, s.authorizer)
	applicationIDs, authorizedNamespaces, err := reader.authorizedManifestListScope(ctx, principal, filter.ApplicationID, cluster, filter.Namespaces)
	if err != nil {
		return domainmanifest.Page{}, err
	}
	if len(filter.Namespaces) > 0 && (len(applicationIDs) == 0 || len(authorizedNamespaces) == 0) {
		return domainmanifest.Page{Items: []domainmanifest.Package{}, Page: filter.Page, PageSize: filter.PageSize}, nil
	}
	filter.ApplicationIDs = applicationIDs
	filter.Namespaces = authorizedNamespaces
	page, err := s.repository.List(ctx, filter)
	if err != nil {
		return page, err
	}
	for _, item := range page.Items {
		if err = s.authorizeSensitiveFiles(ctx, principal, item.Files); err != nil {
			return domainmanifest.Page{}, err
		}
	}
	return page, nil
}

func (s *Service) Get(ctx context.Context, principal domainidentity.Principal, packageID string) (domainmanifest.Package, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryApplicationsView); err != nil {
		return domainmanifest.Package{}, err
	}
	item, err := s.get(ctx, packageID)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	if _, err := s.authorizePackage(ctx, principal, domainaccess.ActionView, item); err != nil {
		return domainmanifest.Package{}, err
	}
	return item, nil
}

func (s *Service) Create(ctx context.Context, principal domainidentity.Principal, input domainmanifest.Input) (domainmanifest.Package, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryApplicationsUpdate); err != nil {
		return domainmanifest.Package{}, err
	}
	item, err := normalizeInput(input)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	app, err := s.authorizeInput(ctx, principal, domainaccess.ActionCreate, item)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	if err := s.validateServiceScope(ctx, principal, item); err != nil {
		return domainmanifest.Package{}, err
	}
	item.BusinessLineID = app.BusinessLineID
	if err := s.validateBindings(ctx, principal, domainaccess.ActionCreate, &item, app); err != nil {
		return domainmanifest.Package{}, err
	}
	now := time.Now().UTC()
	item.ID = uuid.NewString()
	item.Status = domainmanifest.StatusDraft
	item.CreatedBy = principal.UserID
	item.UpdatedBy = principal.UserID
	item.CreatedAt = now
	item.UpdatedAt = now
	created, err := s.repository.Create(ctx, item)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	s.record(ctx, principal, "delivery.manifest.create", created, "created manifest package")
	return created, nil
}

func manifestFilesEqual(left, right []domainmanifest.File) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func (s *Service) Update(ctx context.Context, principal domainidentity.Principal, packageID string, input domainmanifest.Input) (domainmanifest.Package, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryApplicationsUpdate); err != nil {
		return domainmanifest.Package{}, err
	}
	existing, err := s.get(ctx, packageID)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	if _, err := s.authorizePackage(ctx, principal, domainaccess.ActionUpdate, existing); err != nil {
		return domainmanifest.Package{}, err
	}
	if err := s.validateTemplateDraftVersion(ctx, principal, existing, input); err != nil {
		return domainmanifest.Package{}, err
	}
	item, err := normalizeInput(input)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	item.ID = existing.ID
	// Older clients omit environment template parameters; preserve the persisted values.
	for index := range item.Bindings {
		if item.Bindings[index].TemplateParameters != nil {
			continue
		}
		for _, previous := range existing.Bindings {
			if previous.ID == item.Bindings[index].ID {
				item.Bindings[index].TemplateParameters = previous.TemplateParameters
				break
			}
		}
	}
	if sourceReader, ok := s.repository.(interface {
		GetSource(context.Context, string) (domainmanifest.Source, error)
	}); ok {
		source, sourceErr := sourceReader.GetSource(ctx, existing.ID)
		if sourceErr == nil && source.Mode == domainmanifest.SourceModeGitSynced && !manifestFilesEqual(existing.Files, item.Files) {
			return domainmanifest.Package{}, fmt.Errorf("%w: Git-synchronized manifest files are read-only", apperrors.ErrConflict)
		}
	}
	app, err := s.authorizeInput(ctx, principal, domainaccess.ActionUpdate, item)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	if err := s.validateServiceScope(ctx, principal, item); err != nil {
		return domainmanifest.Package{}, err
	}
	item.BusinessLineID = app.BusinessLineID
	if err := s.validateBindings(ctx, principal, domainaccess.ActionUpdate, &item, app); err != nil {
		return domainmanifest.Package{}, err
	}
	item.ExpectedUpdatedAt = &existing.UpdatedAt
	item.ID = existing.ID
	item.Status = domainmanifest.StatusDraft
	item.CurrentRevision = existing.CurrentRevision
	item.CreatedBy = existing.CreatedBy
	item.UpdatedBy = principal.UserID
	item.CreatedAt = existing.CreatedAt
	item.UpdatedAt = time.Now().UTC()
	updated, err := s.repository.Update(ctx, existing.ID, item)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	s.record(ctx, principal, "delivery.manifest.update", updated, "updated manifest draft")
	return updated, nil
}

func (s *Service) Delete(ctx context.Context, principal domainidentity.Principal, packageID string) error {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryApplicationsDelete); err != nil {
		return err
	}
	item, err := s.get(ctx, packageID)
	if err != nil {
		return err
	}
	if _, err := s.authorizePackage(ctx, principal, domainaccess.ActionDelete, item); err != nil {
		return err
	}
	if err := s.repository.Delete(ctx, item.ID); err != nil {
		return err
	}
	summary := "deleted manifest draft"
	if item.CurrentRevision > 0 {
		summary = "archived published manifest package"
	}
	s.record(ctx, principal, "delivery.manifest.delete", item, summary)
	return nil
}

func (s *Service) Publish(ctx context.Context, principal domainidentity.Principal, packageID, note string) (domainmanifest.Package, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryReleasesTrigger); err != nil {
		return domainmanifest.Package{}, err
	}
	item, err := s.get(ctx, packageID)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	app, err := s.authorizePackage(ctx, principal, domainaccess.ActionTrigger, item, appaccess.PermDeliveryReleasesTrigger)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	if err := s.validateBindings(ctx, principal, domainaccess.ActionTrigger, &item, app, appaccess.PermDeliveryReleasesTrigger); err != nil {
		return domainmanifest.Package{}, err
	}
	if err := validateRenderableFiles(item); err != nil {
		return domainmanifest.Package{}, err
	}
	published, err := s.saveRevision(ctx, principal, item, note)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	s.record(ctx, principal, "delivery.manifest.publish", published, fmt.Sprintf("published manifest revision v%d", published.CurrentRevision))
	if s.promoter != nil {
		if err := s.promoter.PromoteRevision(ctx, principal, published, published.CurrentRevision); err != nil {
			return published, fmt.Errorf("promote manifest revision v%d: %w", published.CurrentRevision, err)
		}
	}
	return published, nil
}

// SaveRevision persists configuration only. Release authorization, final plans
// and execution remain at the explicit delivery entry points.
func (s *Service) SaveRevision(ctx context.Context, principal domainidentity.Principal, packageID string, input domainmanifest.RevisionInput) (domainmanifest.Package, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryApplicationsUpdate); err != nil {
		return domainmanifest.Package{}, err
	}
	item, err := s.get(ctx, packageID)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	app, err := s.authorizePackage(ctx, principal, domainaccess.ActionUpdate, item)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	if input.ExpectedUpdatedAt.IsZero() || !input.ExpectedUpdatedAt.Equal(item.UpdatedAt) {
		return domainmanifest.Package{}, fmt.Errorf("%w: manifest configuration changed; reload before saving its revision", apperrors.ErrConflict)
	}
	if len(input.Note) > 4096 {
		return domainmanifest.Package{}, fmt.Errorf("%w: revision note exceeds 4096 bytes", apperrors.ErrInvalidArgument)
	}
	if err := s.validateBindings(ctx, principal, domainaccess.ActionUpdate, &item, app); err != nil {
		return domainmanifest.Package{}, err
	}
	if err := s.validateConfigurationRevision(ctx, item); err != nil {
		return domainmanifest.Package{}, err
	}
	saved, err := s.saveRevision(ctx, principal, item, input.Note)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	s.record(ctx, principal, "delivery.manifest.revision.save", saved, fmt.Sprintf("saved manifest configuration v%d", saved.CurrentRevision))
	return saved, nil
}

func (s *Service) validateConfigurationRevision(ctx context.Context, item domainmanifest.Package) error {
	if len(item.Files) == 0 {
		if reader, ok := s.repository.(interface {
			GetSource(context.Context, string) (domainmanifest.Source, error)
		}); ok {
			source, err := reader.GetSource(ctx, item.ID)
			if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
				return err
			}
			if err == nil && source.Mode == domainmanifest.SourceModeGitSynced {
				return nil
			}
		}
	}
	return validateRenderableFiles(item)
}

func (s *Service) saveRevision(ctx context.Context, principal domainidentity.Principal, item domainmanifest.Package, note string) (domainmanifest.Package, error) {
	if item.Status == domainmanifest.StatusPublished && item.CurrentRevision > 0 {
		return item, nil
	}
	payload, err := json.Marshal(struct {
		Files    []domainmanifest.File    `json:"files"`
		Bindings []domainmanifest.Binding `json:"bindings"`
	}{item.Files, item.Bindings})
	if err != nil {
		return domainmanifest.Package{}, fmt.Errorf("encode manifest revision: %w", err)
	}
	sum := sha256.Sum256(payload)
	revision := domainmanifest.Revision{
		ID: uuid.NewString(), PackageID: item.ID, Version: item.CurrentRevision + 1,
		Digest: hex.EncodeToString(sum[:]), Note: strings.TrimSpace(note), Files: item.Files,
		Bindings: item.Bindings, CreatedBy: principal.UserID, CreatedAt: time.Now().UTC(),
	}
	expected := item.UpdatedAt
	item.ExpectedUpdatedAt = &expected
	item.Status = domainmanifest.StatusPublished
	item.CurrentRevision = revision.Version
	item.UpdatedBy = principal.UserID
	item.UpdatedAt = revision.CreatedAt
	return s.repository.Publish(ctx, item, revision)
}

func (s *Service) ListRevisions(ctx context.Context, principal domainidentity.Principal, packageID string) ([]domainmanifest.Revision, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDeliveryApplicationsView); err != nil {
		return nil, err
	}
	item, err := s.get(ctx, packageID)
	if err != nil {
		return nil, err
	}
	if _, err := s.authorizePackage(ctx, principal, domainaccess.ActionView, item); err != nil {
		return nil, err
	}
	revisions, err := s.repository.ListRevisions(ctx, strings.TrimSpace(packageID))
	if err != nil {
		return nil, err
	}
	for _, revision := range revisions {
		if err = s.authorizeSensitiveFiles(ctx, principal, revision.Files); err != nil {
			return nil, err
		}
	}
	return revisions, nil
}

func normalizePagination(page, pageSize, legacyLimit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = legacyLimit
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	return page, pageSize
}

func (s *Service) authorizedManifestListScope(ctx context.Context, principal domainidentity.Principal, applicationID string, cluster *domaincluster.Connection, namespaces []string) ([]string, []string, error) {
	if len(namespaces) <= 1 {
		singleNS := ""
		if len(namespaces) == 1 {
			singleNS = namespaces[0]
		}
		apps, err := s.authorizedApplicationIDs(ctx, principal, applicationID, cluster, singleNS)
		if err != nil {
			return nil, nil, err
		}
		return apps, namespaces, nil
	}
	applicationID = strings.TrimSpace(applicationID)
	if applicationID != "" {
		app, err := s.applications.Get(ctx, principal, applicationID)
		if err != nil {
			return nil, nil, err
		}
		for _, ns := range namespaces {
			if err := s.authorizeManifest(ctx, principal, domainaccess.ActionList, domainmanifest.Package{ApplicationID: app.ID}, app, cluster, "", ns, ""); err != nil {
				return nil, nil, err
			}
		}
		return []string{app.ID}, namespaces, nil
	}
	apps, err := s.applications.List(ctx, principal, domainapp.Filter{Limit: 10000})
	if err != nil {
		return nil, nil, err
	}
	appAllowedNS := make(map[string]map[string]struct{}, len(apps))
	allowedNSSet := make(map[string]struct{}, len(namespaces))
	for _, app := range apps {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		nsSet := make(map[string]struct{}, len(namespaces))
		for _, ns := range namespaces {
			if err := s.authorizeManifest(ctx, principal, domainaccess.ActionList, domainmanifest.Package{ApplicationID: app.ID}, app, cluster, "", ns, ""); err == nil {
				nsSet[ns] = struct{}{}
				allowedNSSet[ns] = struct{}{}
			}
		}
		if len(nsSet) > 0 {
			appAllowedNS[app.ID] = nsSet
		}
	}
	allowedNS := make([]string, 0, len(allowedNSSet))
	for _, ns := range namespaces {
		if _, ok := allowedNSSet[ns]; ok {
			allowedNS = append(allowedNS, ns)
		}
	}
	if len(allowedNS) == 0 {
		return nil, nil, nil
	}
	allowedApps := make([]string, 0, len(apps))
	for _, app := range apps {
		if len(appAllowedNS[app.ID]) == len(allowedNS) {
			allowedApps = append(allowedApps, app.ID)
		}
	}
	return allowedApps, allowedNS, nil
}

func (s *Service) authorizedApplicationIDs(ctx context.Context, principal domainidentity.Principal, applicationID string, cluster *domaincluster.Connection, namespace string) ([]string, error) {
	applicationID = strings.TrimSpace(applicationID)
	if applicationID != "" {
		app, err := s.applications.Get(ctx, principal, applicationID)
		if err != nil {
			return nil, err
		}
		if err := s.authorizeManifest(ctx, principal, domainaccess.ActionList, domainmanifest.Package{ApplicationID: app.ID}, app, cluster, "", namespace, ""); err != nil {
			return nil, err
		}
		return []string{app.ID}, nil
	}
	apps, err := s.applications.List(ctx, principal, domainapp.Filter{Limit: 10000})
	if err != nil {
		return nil, err
	}
	allowed := make([]string, 0, len(apps))
	for _, app := range apps {
		if err := s.authorizeManifest(ctx, principal, domainaccess.ActionList, domainmanifest.Package{ApplicationID: app.ID}, app, cluster, "", namespace, ""); err == nil {
			allowed = append(allowed, app.ID)
		}
	}
	return allowed, nil
}

func (s *Service) authorizeInput(ctx context.Context, principal domainidentity.Principal, action domainaccess.Action, item domainmanifest.Package, permissionKeys ...string) (domainapp.App, error) {
	if err := s.authorizeSensitiveFiles(ctx, principal, item.Files); err != nil {
		return domainapp.App{}, err
	}
	app, err := s.applications.Get(ctx, principal, item.ApplicationID)
	if err != nil {
		return domainapp.App{}, err
	}
	if err := s.authorizeManifest(ctx, principal, action, item, app, nil, "", "", firstNonEmptyString(permissionKeys...)); err != nil {
		return domainapp.App{}, err
	}
	return app, nil
}

func (s *Service) authorizePackage(ctx context.Context, principal domainidentity.Principal, action domainaccess.Action, item domainmanifest.Package, permissionKeys ...string) (domainapp.App, error) {
	return s.authorizeInput(ctx, principal, action, item, permissionKeys...)
}

func (s *Service) validateServiceScope(ctx context.Context, principal domainidentity.Principal, item domainmanifest.Package) error {
	if item.ServiceID == "" {
		return nil
	}
	if _, err := s.applications.GetService(ctx, principal, item.ApplicationID, item.ServiceID); err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return fmt.Errorf("%w: service %s does not belong to application %s", apperrors.ErrInvalidArgument, item.ServiceID, item.ApplicationID)
		}
		return fmt.Errorf("validate manifest service: %w", err)
	}
	return nil
}

func (s *Service) validateBindings(ctx context.Context, principal domainidentity.Principal, action domainaccess.Action, item *domainmanifest.Package, app domainapp.App, permissionKeys ...string) error {
	for index := range item.Bindings {
		binding := &item.Bindings[index]
		environment, err := s.environments.GetApplicationEnvironment(ctx, principal, binding.ApplicationEnvironmentID)
		if err != nil {
			return fmt.Errorf("validate binding %d environment: %w", index+1, err)
		}
		if environment.ApplicationID != app.ID {
			return fmt.Errorf("%w: binding %d environment does not belong to application %s", apperrors.ErrInvalidArgument, index+1, app.ID)
		}
		cluster, err := s.clusters.GetConnection(ctx, binding.ClusterID)
		if err != nil {
			if errors.Is(err, apperrors.ErrNotFound) {
				return fmt.Errorf("%w: binding %d references unknown cluster %s", apperrors.ErrInvalidArgument, index+1, binding.ClusterID)
			}
			return fmt.Errorf("validate binding %d cluster: %w", index+1, err)
		}
		binding.EnvironmentKey = environment.EnvironmentKey
		if binding.EnvironmentKey == "" {
			binding.EnvironmentKey = environment.EnvironmentID
		}
		if err := s.authorizeManifest(ctx, principal, action, *item, app, &cluster, binding.EnvironmentKey, binding.Namespace, firstNonEmptyString(permissionKeys...)); err != nil {
			return err
		}
		if err := s.validateTemplateParameters(ctx, principal, *item, binding.TemplateParameters); err != nil {
			return err
		}

	}
	return nil
}

func (s *Service) loadCluster(ctx context.Context, clusterID string) (*domaincluster.Connection, error) {
	clusterID = strings.TrimSpace(clusterID)
	if clusterID == "" {
		return nil, nil
	}
	cluster, err := s.clusters.GetConnection(ctx, clusterID)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return nil, fmt.Errorf("%w: cluster not found", apperrors.ErrNotFound)
		}
		return nil, err
	}
	return &cluster, nil
}

func (s *Service) authorizeManifest(ctx context.Context, principal domainidentity.Principal, action domainaccess.Action, item domainmanifest.Package, app domainapp.App, cluster *domaincluster.Connection, environmentKey, namespace, permissionKey string) error {
	if s.authorizer == nil {
		return nil
	}
	if permissionKey == "" {
		switch action {
		case domainaccess.ActionView, domainaccess.ActionList, domainaccess.ActionWatch:
			permissionKey = appaccess.PermDeliveryApplicationsView
		case domainaccess.ActionTrigger:
			permissionKey = appaccess.ManagedActionPermission(appaccess.PermDeliveryManifestDeploymentsManage, "trigger")
		case domainaccess.ActionCreate, domainaccess.ActionUpdate:
			permissionKey = appaccess.PermDeliveryApplicationsUpdate
		case domainaccess.ActionDelete:
			permissionKey = appaccess.PermDeliveryApplicationsDelete
		}
	}
	request := domainaccess.Request{
		PermissionKey: permissionKey,
		Principal:     principal,
		Action:        action,
		Subject: domainaccess.SubjectAttributes{
			UserID: principal.UserID, Roles: principal.Roles, Teams: principal.Teams,
			Projects: principal.Projects, Tags: principal.Tags,
		},
		Resource:  domainaccess.ResourceAttributes{Kind: "ManifestPackage", Name: item.Name, Owner: app.Key},
		Namespace: domainaccess.NamespaceAttributes{Namespace: strings.TrimSpace(namespace)},
		Delivery: domainaccess.DeliveryAttributes{
			BusinessLineID: app.BusinessLineID, ApplicationGroup: app.Group,
			EnvironmentKey: strings.TrimSpace(environmentKey), ApplicationID: app.ID,
		},
		Context: domainaccess.ContextAttributes{Source: requestctx.FromContext(ctx).Source, OccurredAt: time.Now().UTC()},
	}
	if cluster != nil {
		request.Cluster = domainaccess.ClusterAttributes{
			ClusterID: cluster.Summary.ID, Region: cluster.Summary.Region,
			Environment: cluster.Summary.Environment, Labels: cluster.Summary.Labels,
		}
	}
	decision, err := s.authorizer.Authorize(ctx, request)
	if err != nil {
		return err
	}
	if !decision.Allowed {
		return fmt.Errorf("%w: %s", apperrors.ErrAccessDenied, decision.Reason)
	}
	return nil
}

func normalizeInput(input domainmanifest.Input) (domainmanifest.Package, error) {
	name := strings.TrimSpace(input.Name)
	applicationID := strings.TrimSpace(input.ApplicationID)
	if name == "" || applicationID == "" {
		return domainmanifest.Package{}, fmt.Errorf("%w: name and applicationId are required", apperrors.ErrInvalidArgument)
	}
	renderer := strings.TrimSpace(input.Renderer)
	if renderer == "" {
		renderer = domainmanifest.RendererRaw
	}
	if renderer != domainmanifest.RendererRaw && renderer != domainmanifest.RendererKustomize {
		return domainmanifest.Package{}, fmt.Errorf("%w: unsupported renderer %s", apperrors.ErrInvalidArgument, renderer)
	}
	files, err := normalizeFiles(input.Files)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	bindings, err := normalizeBindings(input.Bindings)
	if err != nil {
		return domainmanifest.Package{}, err
	}
	return domainmanifest.Package{Name: name, Description: strings.TrimSpace(input.Description), ApplicationID: applicationID, ServiceID: strings.TrimSpace(input.ServiceID), BusinessLineID: strings.TrimSpace(input.BusinessLineID), Renderer: renderer, Files: files, Bindings: bindings}, nil
}

func (s *Service) get(ctx context.Context, packageID string) (domainmanifest.Package, error) {
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return domainmanifest.Package{}, fmt.Errorf("%w: manifest package id is required", apperrors.ErrInvalidArgument)
	}
	item, err := s.repository.Get(ctx, packageID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return domainmanifest.Package{}, fmt.Errorf("%w: manifest package not found", apperrors.ErrNotFound)
	}
	return item, err
}

func (s *Service) authorize(ctx context.Context, principal domainidentity.Principal, permission string) error {
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permission)
}

func (s *Service) record(ctx context.Context, principal domainidentity.Principal, operationType string, item domainmanifest.Package, summary string) {
	meta := requestctx.FromContext(ctx)
	if s.audit != nil {
		_ = s.audit.Record(ctx, domainaudit.Entry{ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams, ResourceKind: "ManifestPackage", ResourceName: item.Name, Action: strings.TrimPrefix(operationType, "delivery.manifest."), Result: "success", Summary: summary, RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP, Metadata: map[string]any{"manifestPackageId": item.ID, "applicationId": item.ApplicationID}})
	}
	if s.operations != nil {
		_ = s.operations.Record(ctx, operationentry.New(ctx, principal, operationType, map[string]any{"module": "delivery", "resourceKind": "ManifestPackage", "targetId": item.ID, "targetLabel": item.Name}, "success", summary, map[string]any{"manifestPackageId": item.ID, "applicationId": item.ApplicationID}))
	}
}
