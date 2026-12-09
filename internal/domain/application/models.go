package application

import (
	"context"
	"fmt"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type BuildSourceType string

const (
	BuildSourceTypeRepoDockerfile   BuildSourceType = "repo_dockerfile"
	BuildSourceTypePlatformTemplate BuildSourceType = "platform_build_template"
	BuildSourceTypeExternalPipeline BuildSourceType = "external_pipeline"
	BuildSourceTypeBuildpacks       BuildSourceType = "repo_buildpacks"
)

type BuildSource struct {
	OutputKind string          `json:"outputKind,omitempty"`
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Type       BuildSourceType `json:"type"`
	Enabled    bool            `json:"enabled"`
	IsDefault  bool            `json:"isDefault"`
	BuildImage string          `json:"buildImage,omitempty"`
	DefaultTag string          `json:"defaultTag,omitempty"`
	Config     map[string]any  `json:"config,omitempty"`
	CreatedAt  time.Time       `json:"createdAt"`
	UpdatedAt  time.Time       `json:"updatedAt"`
}

type BuildSourceInput struct {
	OutputKind string          `json:"outputKind,omitempty"`
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Type       BuildSourceType `json:"type"`
	Enabled    bool            `json:"enabled"`
	IsDefault  bool            `json:"isDefault"`
	BuildImage string          `json:"buildImage,omitempty"`
	DefaultTag string          `json:"defaultTag,omitempty"`
	Config     map[string]any  `json:"config,omitempty"`
}

func (s BuildSource) EffectiveOutputKind() string {
	if s.OutputKind != "" {
		return s.OutputKind
	}
	return string(sohaapi.BuildSourceOutputKindOciImage)
}

func (s BuildSourceInput) ValidateOutputKind() error {
	switch sohaapi.BuildSourceOutputKind(s.OutputKind) {
	case "", sohaapi.BuildSourceOutputKindOciImage, sohaapi.BuildSourceOutputKindFileArtifact, sohaapi.BuildSourceOutputKindAppPackage:
		return nil
	default:
		return fmt.Errorf("%w: unsupported outputKind %q", apperrors.ErrInvalidArgument, s.OutputKind)
	}
}

type ServiceKind string

const (
	ServiceKindKubernetesWorkload ServiceKind = "kubernetes_workload"
	ServiceKindHelmRelease        ServiceKind = "helm_release"
	ServiceKindExternalService    ServiceKind = "external_service"
	ServiceKindJob                ServiceKind = "job"
)

type ServiceContainer struct {
	ID                 string         `json:"id"`
	ServiceID          string         `json:"serviceId,omitempty"`
	Name               string         `json:"name"`
	ImageRepository    string         `json:"imageRepository,omitempty"`
	DefaultTagTemplate string         `json:"defaultTagTemplate,omitempty"`
	DockerfilePath     string         `json:"dockerfilePath,omitempty"`
	BuildContextDir    string         `json:"buildContextDir,omitempty"`
	RuntimePorts       []int          `json:"runtimePorts,omitempty"`
	EnvSchema          map[string]any `json:"envSchema,omitempty"`
	ResourceProfile    map[string]any `json:"resourceProfile,omitempty"`
	HealthCheck        map[string]any `json:"healthCheck,omitempty"`
	Metadata           map[string]any `json:"metadata,omitempty"`
	CreatedAt          time.Time      `json:"createdAt"`
	UpdatedAt          time.Time      `json:"updatedAt"`
}

type ServiceContainerInput struct {
	ID                 string         `json:"id"`
	Name               string         `json:"name"`
	ImageRepository    string         `json:"imageRepository,omitempty"`
	DefaultTagTemplate string         `json:"defaultTagTemplate,omitempty"`
	DockerfilePath     string         `json:"dockerfilePath,omitempty"`
	BuildContextDir    string         `json:"buildContextDir,omitempty"`
	RuntimePorts       []int          `json:"runtimePorts,omitempty"`
	EnvSchema          map[string]any `json:"envSchema,omitempty"`
	ResourceProfile    map[string]any `json:"resourceProfile,omitempty"`
	HealthCheck        map[string]any `json:"healthCheck,omitempty"`
	Metadata           map[string]any `json:"metadata,omitempty"`
}

type Service struct {
	ServiceRole         string                                   `json:"serviceRole,omitempty"`
	Version             int64                                    `json:"version"`
	DeploymentTemplate  *domaincatalog.DeploymentTemplateBinding `json:"deploymentTemplate,omitempty"`
	ID                  string                                   `json:"id"`
	ApplicationID       string                                   `json:"applicationId"`
	Key                 string                                   `json:"key"`
	Name                string                                   `json:"name"`
	Description         string                                   `json:"description,omitempty"`
	ServiceKind         ServiceKind                              `json:"serviceKind"`
	OwnerTeam           string                                   `json:"ownerTeam,omitempty"`
	RepositoryProvider  string                                   `json:"repositoryProvider,omitempty"`
	RepositoryID        string                                   `json:"repositoryId,omitempty"`
	RepositoryProjectID string                                   `json:"repositoryProjectId,omitempty"`
	RepositoryPath      string                                   `json:"repositoryPath,omitempty"`
	DefaultBranch       string                                   `json:"defaultBranch,omitempty"`
	BuildSourceID       string                                   `json:"buildSourceId,omitempty"`
	Enabled             bool                                     `json:"enabled"`
	Metadata            map[string]any                           `json:"metadata,omitempty"`
	Containers          []ServiceContainer                       `json:"containers,omitempty"`
	CreatedAt           time.Time                                `json:"createdAt"`
	UpdatedAt           time.Time                                `json:"updatedAt"`
}

func (s Service) EffectiveServiceRole() string {
	if s.ServiceRole != "" {
		return s.ServiceRole
	}
	switch s.ServiceKind {
	case ServiceKindJob:
		return string(sohaapi.ApplicationServiceServiceRoleJob)
	case ServiceKindExternalService:
		return string(sohaapi.ApplicationServiceServiceRoleExternal)
	default:
		return string(sohaapi.ApplicationServiceServiceRoleService)
	}
}

// ServiceIdentity is the service directory projection used by delivery reads.
type ServiceIdentity struct {
	ID            string
	ApplicationID string
	Key           string
	Name          string
	ServiceKind   ServiceKind
	Enabled       bool
}

type ServiceInput struct {
	ServiceRole         string                                   `json:"serviceRole,omitempty"`
	ExpectedVersion     *int64                                   `json:"expectedVersion,omitempty"`
	DeploymentTemplate  *domaincatalog.DeploymentTemplateBinding `json:"deploymentTemplate,omitempty"`
	ID                  string                                   `json:"id"`
	Key                 string                                   `json:"key"`
	Name                string                                   `json:"name"`
	Description         string                                   `json:"description,omitempty"`
	ServiceKind         ServiceKind                              `json:"serviceKind"`
	OwnerTeam           string                                   `json:"ownerTeam,omitempty"`
	RepositoryProvider  string                                   `json:"repositoryProvider,omitempty"`
	RepositoryID        string                                   `json:"repositoryId,omitempty"`
	RepositoryProjectID string                                   `json:"repositoryProjectId,omitempty"`
	RepositoryPath      string                                   `json:"repositoryPath,omitempty"`
	DefaultBranch       string                                   `json:"defaultBranch,omitempty"`
	BuildSourceID       string                                   `json:"buildSourceId,omitempty"`
	Enabled             bool                                     `json:"enabled"`
	Metadata            map[string]any                           `json:"metadata,omitempty"`
	Containers          []ServiceContainerInput                  `json:"containers,omitempty"`
}

func (s ServiceInput) ValidateServiceRole() error {
	switch sohaapi.ApplicationServiceServiceRole(s.ServiceRole) {
	case "", sohaapi.ApplicationServiceServiceRoleService, sohaapi.ApplicationServiceServiceRoleJob,
		sohaapi.ApplicationServiceServiceRoleArtifactPackage, sohaapi.ApplicationServiceServiceRoleExternal:
		return nil
	default:
		return fmt.Errorf("%w: unsupported serviceRole %q", apperrors.ErrInvalidArgument, s.ServiceRole)
	}
}

type App struct {
	Version             int64          `json:"version"`
	ID                  string         `json:"id"`
	Name                string         `json:"name"`
	Key                 string         `json:"key"`
	Group               string         `json:"group"`
	BusinessLineID      string         `json:"businessLineId,omitempty"`
	Language            string         `json:"language"`
	Description         string         `json:"description,omitempty"`
	OwnerTeam           string         `json:"ownerTeam,omitempty"`
	RepositoryProvider  string         `json:"repositoryProvider,omitempty"`
	RepositoryIDs       []string       `json:"repositoryIds,omitempty"`
	RepositoryProjectID string         `json:"repositoryProjectId,omitempty"`
	RepositoryPath      string         `json:"repositoryPath,omitempty"`
	DefaultBranch       string         `json:"defaultBranch,omitempty"`
	DefaultTag          string         `json:"defaultTag,omitempty"`
	BuildImage          string         `json:"buildImage,omitempty"`
	BuildContextDir     string         `json:"buildContextDir,omitempty"`
	DockerfilePath      string         `json:"dockerfilePath,omitempty"`
	Enabled             bool           `json:"enabled"`
	Metadata            map[string]any `json:"metadata,omitempty"`
	BuildSources        []BuildSource  `json:"buildSources,omitempty"`
	EnvironmentCount    int            `json:"environmentCount,omitempty"`
	ServiceCount        *int           `json:"serviceCount,omitempty"`
	ServiceKinds        []string       `json:"serviceKinds,omitempty"`
	CreatedAt           time.Time      `json:"createdAt"`
	UpdatedAt           time.Time      `json:"updatedAt"`
}

type ServiceSummary struct {
	Count int
	Kinds []string
}

type UpsertInput struct {
	ExpectedVersion     *int64             `json:"expectedVersion,omitempty"`
	ID                  string             `json:"id"`
	Name                string             `json:"name"`
	Key                 string             `json:"key"`
	Group               string             `json:"group"`
	BusinessLineID      string             `json:"businessLineId,omitempty"`
	Language            string             `json:"language"`
	Description         string             `json:"description,omitempty"`
	OwnerTeam           string             `json:"ownerTeam,omitempty"`
	RepositoryProvider  string             `json:"repositoryProvider,omitempty"`
	RepositoryIDs       []string           `json:"repositoryIds,omitempty"`
	RepositoryProjectID string             `json:"repositoryProjectId,omitempty"`
	RepositoryPath      string             `json:"repositoryPath,omitempty"`
	DefaultBranch       string             `json:"defaultBranch,omitempty"`
	DefaultTag          string             `json:"defaultTag,omitempty"`
	BuildImage          string             `json:"buildImage,omitempty"`
	BuildContextDir     string             `json:"buildContextDir,omitempty"`
	DockerfilePath      string             `json:"dockerfilePath,omitempty"`
	Enabled             bool               `json:"enabled"`
	Metadata            map[string]any     `json:"metadata,omitempty"`
	BuildSources        []BuildSourceInput `json:"buildSources,omitempty"`
}

type Filter struct {
	Search string
	Limit  int
	After  *ListCursor
}

type ListCursor struct {
	Group string
	Name  string
	ID    string
}

type GitRepository struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Path              string `json:"path"`
	PathWithNamespace string `json:"pathWithNamespace"`
	DefaultBranch     string `json:"defaultBranch,omitempty"`
	WebURL            string `json:"webUrl,omitempty"`
}

type GitReference struct {
	Name      string    `json:"name"`
	CommitSHA string    `json:"commitSha,omitempty"`
	Protected bool      `json:"protected"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

type SourceRepository struct {
	SourceConnectionID   string    `json:"sourceConnectionId,omitempty"`
	ProviderRepositoryID string    `json:"providerRepositoryId,omitempty"`
	ID                   string    `json:"id"`
	Name                 string    `json:"name"`
	Provider             string    `json:"provider"`
	URL                  string    `json:"url"`
	Protocol             string    `json:"protocol"`
	GitLabProjectID      string    `json:"gitlabProjectId,omitempty"`
	Path                 string    `json:"path,omitempty"`
	CredentialRef        string    `json:"credentialRef,omitempty"`
	DefaultBranch        string    `json:"defaultBranch,omitempty"`
	ApplicationIDs       []string  `json:"applicationIds,omitempty"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

type SourceRepositoryInput struct {
	SourceConnectionID   string   `json:"sourceConnectionId,omitempty"`
	ProviderRepositoryID string   `json:"providerRepositoryId,omitempty"`
	Name                 string   `json:"name"`
	Provider             string   `json:"provider"`
	URL                  string   `json:"url"`
	Protocol             string   `json:"protocol"`
	GitLabProjectID      string   `json:"gitlabProjectId,omitempty"`
	Path                 string   `json:"path,omitempty"`
	CredentialRef        string   `json:"credentialRef,omitempty"`
	DefaultBranch        string   `json:"defaultBranch,omitempty"`
	ApplicationIDs       []string `json:"applicationIds,omitempty"`
}

type SourceRepositoryFilter struct {
	ApplicationID string
	Search        string
	Limit         int
}

type GitCommit struct {
	ID          string    `json:"id"`
	ShortID     string    `json:"shortId"`
	Title       string    `json:"title"`
	Message     string    `json:"message,omitempty"`
	AuthorName  string    `json:"authorName,omitempty"`
	AuthorEmail string    `json:"authorEmail,omitempty"`
	CommittedAt time.Time `json:"committedAt"`
	WebURL      string    `json:"webUrl,omitempty"`
}

type GitCommitPage struct {
	Items   []GitCommit `json:"items"`
	Page    int         `json:"page"`
	Limit   int         `json:"limit"`
	HasMore bool        `json:"hasMore"`
}

type Repository interface {
	List(context.Context, Filter) ([]App, error)
	Get(context.Context, string) (App, error)
	Create(context.Context, UpsertInput) (App, error)
	Update(context.Context, string, UpsertInput) (App, error)
	Delete(context.Context, string) error
	ListServices(context.Context, string) ([]Service, error)
	ListServiceIdentities(context.Context, string) ([]ServiceIdentity, error)
	GetService(context.Context, string, string) (Service, error)
	CreateService(context.Context, string, ServiceInput) (Service, error)
	UpdateService(context.Context, string, string, ServiceInput) (Service, error)
	DeleteService(context.Context, string, string) error
}
