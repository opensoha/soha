package catalog

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

type BuildPolicy struct {
	SourceID         string         `json:"sourceId,omitempty"`
	RefType          string         `json:"refType,omitempty"`
	RefValue         string         `json:"refValue,omitempty"`
	ImageTagMode     string         `json:"imageTagMode,omitempty"`
	ImageTagTemplate string         `json:"imageTagTemplate,omitempty"`
	Variables        map[string]any `json:"variables,omitempty"`
	BuildArgs        map[string]any `json:"buildArgs,omitempty"`
}

type ResourceSelector struct {
	MatchLabels map[string]string `json:"matchLabels,omitempty"`
}

type ReleasePolicy struct {
	FloorPolicy           *sohaapi.DeliveryFloorPolicy `json:"floorPolicy,omitempty"`
	ActionKind            string                       `json:"actionKind,omitempty"`
	RequiresApproval      bool                         `json:"requiresApproval"`
	ApproverRoles         []string                     `json:"approverRoles,omitempty"`
	AutoRollback          bool                         `json:"autoRollback"`
	RolloutTimeoutSeconds int                          `json:"rolloutTimeoutSeconds,omitempty"`
	VerificationMode      string                       `json:"verificationMode,omitempty"`
}

type Environment struct {
	FloorPolicy      *sohaapi.DeliveryFloorPolicy `json:"floorPolicy,omitempty"`
	ID               string                       `json:"id"`
	Key              string                       `json:"key"`
	Name             string                       `json:"name"`
	Tier             string                       `json:"tier,omitempty"`
	StageLevel       int                          `json:"stageLevel"`
	SortOrder        int                          `json:"sortOrder"`
	IsProduction     bool                         `json:"isProduction"`
	RequiresApproval bool                         `json:"requiresApproval"`
	Enabled          bool                         `json:"enabled"`
	CreatedAt        time.Time                    `json:"createdAt"`
	UpdatedAt        time.Time                    `json:"updatedAt"`
}

func EffectiveFloorPolicy(env Environment, binding ApplicationEnvironment) sohaapi.DeliveryFloorPolicy {
	policy := sohaapi.DeliveryFloorPolicy{
		RequireApproval: env.IsProduction || env.RequiresApproval || binding.ReleasePolicy.RequiresApproval,
	}
	for _, floor := range []*sohaapi.DeliveryFloorPolicy{env.FloorPolicy, binding.ReleasePolicy.FloorPolicy} {
		if floor == nil {
			continue
		}
		policy.RequireApproval = policy.RequireApproval || floor.RequireApproval
		policy.RequirePreflight = policy.RequirePreflight || floor.RequirePreflight
		policy.RequireSignedBundle = policy.RequireSignedBundle || floor.RequireSignedBundle
		for _, key := range floor.RequiredTestPlanKeys {
			if key = strings.ToLower(strings.TrimSpace(key)); key != "" {
				policy.RequiredTestPlanKeys = append(policy.RequiredTestPlanKeys, key)
			}
		}
		for _, id := range floor.RequiredTestPlanIDs {
			if id = strings.TrimSpace(id); id != "" {
				policy.RequiredTestPlanIDs = append(policy.RequiredTestPlanIDs, id)
			}
		}
		for _, envID := range floor.AllowedTestSourceEnvIDs {
			if envID = strings.TrimSpace(envID); envID != "" {
				policy.AllowedTestSourceEnvIDs = append(policy.AllowedTestSourceEnvIDs, envID)
			}
		}
	}
	slices.Sort(policy.RequiredTestPlanKeys)
	policy.RequiredTestPlanKeys = slices.Compact(policy.RequiredTestPlanKeys)
	slices.Sort(policy.RequiredTestPlanIDs)
	policy.RequiredTestPlanIDs = slices.Compact(policy.RequiredTestPlanIDs)
	slices.Sort(policy.AllowedTestSourceEnvIDs)
	policy.AllowedTestSourceEnvIDs = slices.Compact(policy.AllowedTestSourceEnvIDs)
	return policy
}

type ReleaseTarget struct {
	ServiceID                string                                `json:"serviceId,omitempty"`
	Docker                   *sohaapi.DockerDeliveryConfiguration  `json:"docker,omitempty"`
	Helm                     *sohaapi.HelmDeliveryConfiguration    `json:"helm,omitempty"`
	ArtifactPublish          *sohaapi.ArtifactPublishConfiguration `json:"artifactPublish,omitempty"`
	VM                       *sohaapi.VMDeliveryConfiguration      `json:"vm,omitempty"`
	ID                       string                                `json:"id"`
	ApplicationEnvironmentID string                                `json:"applicationEnvironmentId"`
	ClusterID                string                                `json:"clusterId"`
	Namespace                string                                `json:"namespace"`
	TargetKind               string                                `json:"targetKind,omitempty"`
	ExecutorKind             string                                `json:"executorKind,omitempty"`
	GroupKey                 string                                `json:"groupKey,omitempty"`
	WaveKey                  string                                `json:"waveKey,omitempty"`
	RegionKey                string                                `json:"regionKey,omitempty"`
	ConfigRef                string                                `json:"configRef,omitempty"`
	WorkloadKind             string                                `json:"workloadKind"`
	WorkloadName             string                                `json:"workloadName"`
	ContainerName            string                                `json:"containerName,omitempty"`
	Metadata                 map[string]any                        `json:"metadata,omitempty"`
	Enabled                  bool                                  `json:"enabled"`
	CreatedAt                time.Time                             `json:"createdAt"`
	UpdatedAt                time.Time                             `json:"updatedAt"`
}

type ReleaseTargetInput struct {
	ServiceID       string                                `json:"serviceId,omitempty"`
	Docker          *sohaapi.DockerDeliveryConfiguration  `json:"docker,omitempty"`
	Helm            *sohaapi.HelmDeliveryConfiguration    `json:"helm,omitempty"`
	ArtifactPublish *sohaapi.ArtifactPublishConfiguration `json:"artifactPublish,omitempty"`
	VM              *sohaapi.VMDeliveryConfiguration      `json:"vm,omitempty"`
	ID              string                                `json:"id"`
	ClusterID       string                                `json:"clusterId"`
	Namespace       string                                `json:"namespace"`
	TargetKind      string                                `json:"targetKind,omitempty"`
	ExecutorKind    string                                `json:"executorKind,omitempty"`
	GroupKey        string                                `json:"groupKey,omitempty"`
	WaveKey         string                                `json:"waveKey,omitempty"`
	RegionKey       string                                `json:"regionKey,omitempty"`
	ConfigRef       string                                `json:"configRef,omitempty"`
	WorkloadKind    string                                `json:"workloadKind"`
	WorkloadName    string                                `json:"workloadName"`
	ContainerName   string                                `json:"containerName,omitempty"`
	Metadata        map[string]any                        `json:"metadata,omitempty"`
	Enabled         bool                                  `json:"enabled"`
}

type ApplicationEnvironment struct {
	WorkflowTemplateVersion int64             `json:"workflowTemplateVersion,omitempty"`
	ID                      string            `json:"id"`
	ApplicationID           string            `json:"applicationId"`
	BusinessLineID          string            `json:"businessLineId,omitempty"`
	ApplicationGroup        string            `json:"applicationGroup,omitempty"`
	EnvironmentID           string            `json:"environmentId"`
	EnvironmentKey          string            `json:"environmentKey,omitempty"`
	Alias                   string            `json:"alias,omitempty"`
	ClusterID               string            `json:"clusterId,omitempty"`
	Namespace               string            `json:"namespace,omitempty"`
	RegistryID              string            `json:"registryId,omitempty"`
	StrategyProfileID       string            `json:"strategyProfileId,omitempty"`
	PromotionPolicyID       string            `json:"promotionPolicyId,omitempty"`
	ArtifactPolicyID        string            `json:"artifactPolicyId,omitempty"`
	WorkflowTemplateID      string            `json:"workflowTemplateId,omitempty"`
	WorkflowTemplate        *WorkflowTemplate `json:"workflowTemplate,omitempty"`
	BuildPolicy             BuildPolicy       `json:"buildPolicy,omitempty"`
	ReleasePolicy           ReleasePolicy     `json:"releasePolicy,omitempty"`
	ResourceSelector        ResourceSelector  `json:"resourceSelector,omitempty"`
	Targets                 []ReleaseTarget   `json:"targets,omitempty"`
	CreatedAt               time.Time         `json:"createdAt"`
	UpdatedAt               time.Time         `json:"updatedAt"`
}

type ApplicationEnvironmentInput struct {
	ExpectedUpdatedAt       *time.Time           `json:"expectedUpdatedAt,omitempty"`
	WorkflowTemplateVersion int64                `json:"workflowTemplateVersion,omitempty"`
	ID                      string               `json:"id"`
	ApplicationID           string               `json:"applicationId"`
	EnvironmentID           string               `json:"environmentId"`
	Alias                   string               `json:"alias,omitempty"`
	ClusterID               string               `json:"clusterId,omitempty"`
	Namespace               string               `json:"namespace,omitempty"`
	RegistryID              string               `json:"registryId,omitempty"`
	StrategyProfileID       string               `json:"strategyProfileId,omitempty"`
	PromotionPolicyID       string               `json:"promotionPolicyId,omitempty"`
	ArtifactPolicyID        string               `json:"artifactPolicyId,omitempty"`
	WorkflowTemplateID      string               `json:"workflowTemplateId,omitempty"`
	BuildPolicy             BuildPolicy          `json:"buildPolicy,omitempty"`
	ReleasePolicy           ReleasePolicy        `json:"releasePolicy,omitempty"`
	ResourceSelector        ResourceSelector     `json:"resourceSelector,omitempty"`
	Targets                 []ReleaseTargetInput `json:"targets,omitempty"`
}

type BuildTemplate struct {
	MigrationPolicy    *sohaapi.TemplateMigrationPolicy `json:"migrationPolicy,omitempty"`
	Revision           int64                            `json:"revision"`
	PublishedVersion   int64                            `json:"publishedVersion"`
	PublicationState   string                           `json:"publicationState"`
	ContentDigest      string                           `json:"contentDigest,omitempty"`
	ID                 string                           `json:"id"`
	Key                string                           `json:"key"`
	Name               string                           `json:"name"`
	Description        string                           `json:"description,omitempty"`
	BuilderKind        string                           `json:"builderKind,omitempty"`
	DockerfileTemplate string                           `json:"dockerfileTemplate,omitempty"`
	BuildCommands      []string                         `json:"buildCommands,omitempty"`
	VariableSchema     map[string]any                   `json:"variableSchema,omitempty"`
	DefaultVariables   map[string]any                   `json:"defaultVariables,omitempty"`
	Enabled            bool                             `json:"enabled"`
	CreatedAt          time.Time                        `json:"createdAt"`
	UpdatedAt          time.Time                        `json:"updatedAt"`
}

type TemplateCopyOrigin = sohaapi.TemplateCopyOrigin

type BuildTemplateInput struct {
	MigrationPolicy    *sohaapi.TemplateMigrationPolicy `json:"migrationPolicy,omitempty"`
	CopiedFrom         *TemplateCopyOrigin              `json:"copiedFrom,omitempty"`
	ExpectedRevision   *int64                           `json:"expectedRevision,omitempty"`
	Publish            *bool                            `json:"publish,omitempty"`
	ID                 string                           `json:"id"`
	Key                string                           `json:"key"`
	Name               string                           `json:"name"`
	Description        string                           `json:"description,omitempty"`
	BuilderKind        string                           `json:"builderKind,omitempty"`
	DockerfileTemplate string                           `json:"dockerfileTemplate,omitempty"`
	BuildCommands      []string                         `json:"buildCommands,omitempty"`
	VariableSchema     map[string]any                   `json:"variableSchema,omitempty"`
	DefaultVariables   map[string]any                   `json:"defaultVariables,omitempty"`
	Enabled            bool                             `json:"enabled"`
}

type WorkflowTemplate struct {
	MigrationPolicy  *sohaapi.TemplateMigrationPolicy `json:"migrationPolicy,omitempty"`
	Revision         int64                            `json:"revision"`
	PublishedVersion int64                            `json:"publishedVersion"`
	PublicationState string                           `json:"publicationState"`
	ContentDigest    string                           `json:"contentDigest,omitempty"`
	ID               string                           `json:"id"`
	Key              string                           `json:"key"`
	Name             string                           `json:"name"`
	Description      string                           `json:"description,omitempty"`
	Category         string                           `json:"category,omitempty"`
	Definition       map[string]any                   `json:"definition,omitempty"`
	Enabled          bool                             `json:"enabled"`
	CreatedAt        time.Time                        `json:"createdAt"`
	UpdatedAt        time.Time                        `json:"updatedAt"`
}

type WorkflowTemplateInput struct {
	MigrationPolicy  *sohaapi.TemplateMigrationPolicy `json:"migrationPolicy,omitempty"`
	CopiedFrom       *TemplateCopyOrigin              `json:"copiedFrom,omitempty"`
	ExpectedRevision *int64                           `json:"expectedRevision,omitempty"`
	Publish          *bool                            `json:"publish,omitempty"`
	ID               string                           `json:"id"`
	Key              string                           `json:"key"`
	Name             string                           `json:"name"`
	Description      string                           `json:"description,omitempty"`
	Category         string                           `json:"category,omitempty"`
	Definition       map[string]any                   `json:"definition,omitempty"`
	Enabled          bool                             `json:"enabled"`
}

type ApplicationWorkflowInput struct {
	ExpectedRevision *int64         `json:"expectedRevision,omitempty"`
	Name             string         `json:"name"`
	Description      string         `json:"description,omitempty"`
	Definition       map[string]any `json:"definition"`
	Enabled          bool           `json:"enabled"`
}

type TemplateUsageKind string

const (
	TemplateUsageKindWorkflow  TemplateUsageKind = "workflow"
	TemplateUsageKindBuild     TemplateUsageKind = "build"
	TemplateUsageKindBlueprint TemplateUsageKind = "blueprint"
)

type TemplateUsageRiskLevel string

const (
	TemplateUsageRiskLow    TemplateUsageRiskLevel = "low"
	TemplateUsageRiskMedium TemplateUsageRiskLevel = "medium"
	TemplateUsageRiskHigh   TemplateUsageRiskLevel = "high"
)

type TemplateUsageApplication struct {
	ID             string `json:"id"`
	Name           string `json:"name,omitempty"`
	Key            string `json:"key,omitempty"`
	BusinessLineID string `json:"businessLineId,omitempty"`
	Group          string `json:"group,omitempty"`
}

type TemplateUsageEnvironment struct {
	ID               string `json:"id,omitempty"`
	Key              string `json:"key,omitempty"`
	Name             string `json:"name,omitempty"`
	IsProduction     bool   `json:"isProduction"`
	RequiresApproval bool   `json:"requiresApproval"`
}

type TemplateUsageBinding struct {
	ID               string                   `json:"id,omitempty"`
	ApplicationID    string                   `json:"applicationId,omitempty"`
	EnvironmentID    string                   `json:"environmentId,omitempty"`
	EnvironmentKey   string                   `json:"environmentKey,omitempty"`
	RequiresApproval bool                     `json:"requiresApproval"`
	TargetCount      int                      `json:"targetCount"`
	RiskLevel        TemplateUsageRiskLevel   `json:"riskLevel"`
	Application      TemplateUsageApplication `json:"application,omitempty"`
	Environment      TemplateUsageEnvironment `json:"environment,omitempty"`
}

type TemplateUsageBuildSource struct {
	ApplicationID   string                   `json:"applicationId"`
	BuildSourceID   string                   `json:"buildSourceId"`
	BuildSourceName string                   `json:"buildSourceName,omitempty"`
	Application     TemplateUsageApplication `json:"application,omitempty"`
	BindingCount    int                      `json:"bindingCount"`
	RiskLevel       TemplateUsageRiskLevel   `json:"riskLevel"`
}

type TemplateUsageSummary struct {
	TemplateKind               TemplateUsageKind          `json:"templateKind"`
	TemplateID                 string                     `json:"templateId"`
	UsageCount                 int                        `json:"usageCount"`
	ApplicationCount           int                        `json:"applicationCount"`
	EnvironmentCount           int                        `json:"environmentCount"`
	ProductionEnvironmentCount int                        `json:"productionEnvironmentCount"`
	ApprovalBindingCount       int                        `json:"approvalBindingCount"`
	TargetCount                int                        `json:"targetCount"`
	RiskLevel                  TemplateUsageRiskLevel     `json:"riskLevel"`
	RiskReasons                []string                   `json:"riskReasons,omitempty"`
	RecommendedAction          string                     `json:"recommendedAction,omitempty"`
	Applications               []TemplateUsageApplication `json:"applications,omitempty"`
	Bindings                   []TemplateUsageBinding     `json:"bindings,omitempty"`
	BuildSources               []TemplateUsageBuildSource `json:"buildSources,omitempty"`
	FileKindCounts             map[string]int             `json:"fileKindCounts,omitempty"`
	LastExecutionSummary       map[string]any             `json:"lastExecutionSummary,omitempty"`
}

// EnvironmentNavigationRow pairs the binding authorization scope with its catalog label.
type EnvironmentNavigationRow struct {
	Binding     ApplicationEnvironment
	Environment Environment
}

type Repository interface {
	TemplateVersionRepository
	ListEnvironments(context.Context) ([]Environment, error)
	GetEnvironment(context.Context, string) (Environment, error)

	ListApplicationEnvironments(context.Context) ([]ApplicationEnvironment, error)
	ListEnvironmentNavigation(context.Context, string) ([]EnvironmentNavigationRow, error)
	ListApplicationEnvironmentsByApplication(context.Context, string) ([]ApplicationEnvironment, error)
	GetApplicationEnvironment(context.Context, string) (ApplicationEnvironment, error)
	CreateApplicationEnvironment(context.Context, ApplicationEnvironmentInput) (ApplicationEnvironment, error)
	UpdateApplicationEnvironment(context.Context, string, ApplicationEnvironmentInput) (ApplicationEnvironment, error)
	DeleteApplicationEnvironment(context.Context, string) error

	ListBuildTemplates(context.Context) ([]BuildTemplate, error)
	GetBuildTemplate(context.Context, string) (BuildTemplate, error)
	CreateBuildTemplate(context.Context, BuildTemplateInput) (BuildTemplate, error)
	UpdateBuildTemplate(context.Context, string, BuildTemplateInput) (BuildTemplate, error)
	DeleteBuildTemplate(context.Context, string) error

	ListWorkflowTemplates(context.Context) ([]WorkflowTemplate, error)
	GetWorkflowTemplate(context.Context, string) (WorkflowTemplate, error)
	CreateWorkflowTemplate(context.Context, WorkflowTemplateInput) (WorkflowTemplate, error)
	UpdateWorkflowTemplate(context.Context, string, WorkflowTemplateInput) (WorkflowTemplate, error)
	DeleteWorkflowTemplate(context.Context, string) error
	SaveApplicationWorkflow(context.Context, string, string, WorkflowTemplateInput) (WorkflowTemplate, error)
}

// Published versions remain readable after their catalog entry is deprecated.
type TemplateVersionRepository interface {
	ListBuildTemplateVersions(context.Context, string) ([]BuildTemplate, error)
	GetBuildTemplateVersion(context.Context, string, int64) (BuildTemplate, error)
	PublishBuildTemplate(context.Context, string, int64) (BuildTemplate, error)
	ListWorkflowTemplateVersions(context.Context, string) ([]WorkflowTemplate, error)
	GetWorkflowTemplateVersion(context.Context, string, int64) (WorkflowTemplate, error)
	PublishWorkflowTemplate(context.Context, string, int64) (WorkflowTemplate, error)
}
