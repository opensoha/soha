package deliverytest

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
)

const (
	TestKindUnit            = "unit"
	TestKindAPI             = "api"
	TestKindUI              = "ui"
	TestKindE2E             = "e2e"
	TestKindSmoke           = "smoke"
	TestKindPerformance     = "performance"
	TestKindSecurity        = "security"
	TestKindManualChecklist = "manual_checklist"

	ExecutionModeCIAgentRunner = "ci_agent_runner"
	ExecutionModeK8sJobRunner  = "k8s_job_runner"
	ExecutionModeManual        = "manual"

	ReportFormatJUnitXML  = "junit_xml"
	ReportFormatSohaJSON  = "soha_json"
	ReportFormatAllureDir = "allure_dir"
	ReportFormatHTMLFile  = "html_file"
	ReportFormatNone      = "none"

	RunStatusQueued   = "queued"
	RunStatusRunning  = "running"
	RunStatusPassed   = "passed"
	RunStatusFailed   = "failed"
	RunStatusCanceled = "canceled"
	RunStatusError    = "error"

	TriggerSourceManual   = "manual"
	TriggerSourceWorkflow = "workflow"
	TriggerSourceSchedule = "schedule"
	TriggerSourceWebhook  = "webhook"

	VerdictScopeDiagnosticOnly    = "diagnostic_only"
	VerdictScopePromotionEligible = "promotion_eligible"

	InvalidationObservedVersionMismatch   = "observed_version_mismatch"
	InvalidationTargetRedeployedDuringRun = "target_redeployed_during_run"
	InvalidationReferenceSwitched         = "reference_switched_during_run"
	InvalidationCanaryMixedTraffic        = "canary_mixed_traffic"
	InvalidationStandaloneNoTargetProof   = "standalone_without_target_proof"
	InvalidationReportParseFailed         = "report_parse_failed"
	InvalidationThresholdNotMet           = "threshold_not_met"
	InvalidationNoExecutedCases           = "no_executed_cases"
	InvalidationManualImportOnly          = "manual_report_import_only"
	InvalidationManualSameApprover        = "manual_submitter_matches_approver"

	UploadTicketStatusIssued    = domaindelivery.UploadTicketStatusIssued
	UploadTicketStatusCompleted = domaindelivery.UploadTicketStatusCompleted
	UploadTicketStatusExpired   = domaindelivery.UploadTicketStatusExpired
)

var (
	validTestKinds      = []string{TestKindUnit, TestKindAPI, TestKindUI, TestKindE2E, TestKindSmoke, TestKindPerformance, TestKindSecurity, TestKindManualChecklist}
	validExecutionModes = []string{ExecutionModeCIAgentRunner, ExecutionModeK8sJobRunner, ExecutionModeManual}
	validReportFormats  = []string{ReportFormatJUnitXML, ReportFormatSohaJSON, ReportFormatAllureDir, ReportFormatHTMLFile, ReportFormatNone}
	validTriggerSources = []string{TriggerSourceManual, TriggerSourceWorkflow, TriggerSourceSchedule, TriggerSourceWebhook}
	planKeyPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
)

type PassThreshold struct {
	MinPassRate    float64 `json:"minPassRate,omitempty"`
	MaxFailedCases *int    `json:"maxFailedCases,omitempty"`
}

type ChecklistItem struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
}

type ChecklistResult struct {
	Key         string   `json:"key"`
	Passed      bool     `json:"passed"`
	Note        string   `json:"note,omitempty"`
	Attachments []string `json:"attachments,omitempty"`
}

type FailureSample struct {
	Suite      string `json:"suite,omitempty"`
	Name       string `json:"name"`
	Message    string `json:"message,omitempty"`
	StackTrace string `json:"stackTrace,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

type TargetProofSnapshot struct {
	TargetID            string              `json:"targetId,omitempty"`
	ServiceID           string              `json:"serviceId,omitempty"`
	TargetKind          string              `json:"targetKind,omitempty"`
	WorkloadKind        string              `json:"workloadKind,omitempty"`
	WorkloadName        string              `json:"workloadName,omitempty"`
	ResourceUID         string              `json:"resourceUid,omitempty"`
	Generation          int64               `json:"generation,omitempty"`
	ObservedGeneration  int64               `json:"observedGeneration,omitempty"`
	SlotBindingMode     string              `json:"slotBindingMode,omitempty"`
	SourceEnvironmentID string              `json:"sourceEnvironmentId,omitempty"`
	ReferenceID         string              `json:"referenceId,omitempty"`
	ReferenceRevision   int                 `json:"referenceRevision,omitempty"`
	ObservedDigests     []string            `json:"observedDigests,omitempty"`
	ContainerDigests    map[string][]string `json:"containerDigests,omitempty"`
	ReadyPodCount       int                 `json:"readyPodCount,omitempty"`
	HelmRevision        int                 `json:"helmRevision,omitempty"`
	ObservedAt          string              `json:"observedAt,omitempty"`
}

type ObservedTargetProof struct {
	SelectedBundleDigest string                `json:"selectedBundleDigest,omitempty"`
	ObservedDigest       string                `json:"observedDigest,omitempty"`
	PreRun               []TargetProofSnapshot `json:"preRun,omitempty"`
	PostRun              []TargetProofSnapshot `json:"postRun,omitempty"`
	RedeployDetected     bool                  `json:"redeployDetected,omitempty"`
	ReferenceSwitched    bool                  `json:"referenceSwitched,omitempty"`
	CanaryMixedTraffic   bool                  `json:"canaryMixedTraffic,omitempty"`
	ProofComplete        bool                  `json:"proofComplete,omitempty"`
	Summary              string                `json:"summary,omitempty"`
}

type TestPlan struct {
	ID               string            `json:"id"`
	ApplicationID    string            `json:"applicationId"`
	ServiceID        string            `json:"serviceId,omitempty"`
	Key              string            `json:"key"`
	Name             string            `json:"name"`
	Description      string            `json:"description,omitempty"`
	TestKind         string            `json:"testKind"`
	ExecutionMode    string            `json:"executionMode"`
	RunnerLabels     map[string]string `json:"runnerLabels,omitempty"`
	RepositoryID     string            `json:"repositoryId,omitempty"`
	DefaultRefType   string            `json:"defaultRefType,omitempty"`
	DefaultRefValue  string            `json:"defaultRefValue,omitempty"`
	WorkingDir       string            `json:"workingDir,omitempty"`
	Commands         []string          `json:"commands,omitempty"`
	TimeoutSeconds   int               `json:"timeoutSeconds"`
	EnvVars          map[string]string `json:"envVars,omitempty"`
	SecretRefs       []string          `json:"secretRefs,omitempty"`
	EndpointSelector string            `json:"endpointSelector,omitempty"`
	ReportFormat     string            `json:"reportFormat"`
	ReportPaths      []string          `json:"reportPaths,omitempty"`
	PassThreshold    PassThreshold     `json:"passThreshold"`
	ChecklistSchema  []ChecklistItem   `json:"checklistSchema,omitempty"`
	Enabled          bool              `json:"enabled"`
	Version          int               `json:"version"`
	CreatedBy        string            `json:"createdBy,omitempty"`
	UpdatedBy        string            `json:"updatedBy,omitempty"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
}

type TestPlanInput struct {
	ApplicationID    string            `json:"applicationId"`
	ServiceID        string            `json:"serviceId,omitempty"`
	Key              string            `json:"key"`
	Name             string            `json:"name"`
	Description      string            `json:"description,omitempty"`
	TestKind         string            `json:"testKind"`
	ExecutionMode    string            `json:"executionMode"`
	RunnerLabels     map[string]string `json:"runnerLabels,omitempty"`
	RepositoryID     string            `json:"repositoryId,omitempty"`
	DefaultRefType   string            `json:"defaultRefType,omitempty"`
	DefaultRefValue  string            `json:"defaultRefValue,omitempty"`
	WorkingDir       string            `json:"workingDir,omitempty"`
	Commands         []string          `json:"commands,omitempty"`
	TimeoutSeconds   int               `json:"timeoutSeconds,omitempty"`
	EnvVars          map[string]string `json:"envVars,omitempty"`
	SecretRefs       []string          `json:"secretRefs,omitempty"`
	EndpointSelector string            `json:"endpointSelector,omitempty"`
	ReportFormat     string            `json:"reportFormat,omitempty"`
	ReportPaths      []string          `json:"reportPaths,omitempty"`
	PassThreshold    PassThreshold     `json:"passThreshold"`
	ChecklistSchema  []ChecklistItem   `json:"checklistSchema,omitempty"`
	Enabled          *bool             `json:"enabled,omitempty"`
	ExpectedVersion  int               `json:"expectedVersion,omitempty"`
}

type TestPlanFilter struct {
	ApplicationID string
	ServiceID     string
	TestKind      string
	Enabled       *bool
	Limit         int
	Offset        int
}

type TestRun struct {
	ID                       string              `json:"id"`
	TestPlanID               string              `json:"testPlanId"`
	TestPlanVersion          int                 `json:"testPlanVersion"`
	ApplicationID            string              `json:"applicationId"`
	ApplicationEnvironmentID string              `json:"applicationEnvironmentId"`
	ServiceID                string              `json:"serviceId,omitempty"`
	ReleaseBundleID          string              `json:"releaseBundleId,omitempty"`
	BundleArtifactDigest     string              `json:"bundleArtifactDigest,omitempty"`
	WorkflowRunID            string              `json:"workflowRunId,omitempty"`
	WorkflowNodeID           string              `json:"workflowNodeId,omitempty"`
	ExecutionTaskID          string              `json:"executionTaskId,omitempty"`
	ExecutionAttempt         int                 `json:"executionAttempt,omitempty"`
	TriggerSource            string              `json:"triggerSource"`
	Status                   string              `json:"status"`
	VerdictScope             string              `json:"verdictScope"`
	ObservedTargetProof      ObservedTargetProof `json:"observedTargetProof"`
	InvalidationReason       string              `json:"invalidationReason,omitempty"`
	TotalCases               int                 `json:"totalCases"`
	PassedCases              int                 `json:"passedCases"`
	FailedCases              int                 `json:"failedCases"`
	SkippedCases             int                 `json:"skippedCases"`
	DurationMs               int64               `json:"durationMs"`
	FailureSamples           []FailureSample     `json:"failureSamples,omitempty"`
	ChecklistResults         []ChecklistResult   `json:"checklistResults,omitempty"`
	ReportArtifactID         string              `json:"reportArtifactId,omitempty"`
	ReportFormat             string              `json:"reportFormat,omitempty"`
	InjectedEndpointsSummary map[string]string   `json:"injectedEndpointsSummary,omitempty"`
	StartedAt                *time.Time          `json:"startedAt,omitempty"`
	FinishedAt               *time.Time          `json:"finishedAt,omitempty"`
	CreatedBy                string              `json:"createdBy,omitempty"`
	SubmittedBy              string              `json:"submittedBy,omitempty"`
	CreatedAt                time.Time           `json:"createdAt"`
	UpdatedAt                time.Time           `json:"updatedAt"`
}

type TriggerTestRunInput struct {
	ApplicationEnvironmentID string `json:"applicationEnvironmentId"`
	ReleaseBundleID          string `json:"releaseBundleId,omitempty"`
	EndpointSelector         string `json:"endpointSelector,omitempty"`
	TriggerSource            string `json:"triggerSource,omitempty"`
	WorkflowRunID            string `json:"workflowRunId,omitempty"`
	WorkflowNodeID           string `json:"workflowNodeId,omitempty"`
}

type ManualChecklistSubmission struct {
	Passed           bool              `json:"passed"`
	Summary          string            `json:"summary,omitempty"`
	ChecklistResults []ChecklistResult `json:"checklistResults"`
}

type ReportIngestionInput struct {
	Format          string   `json:"format"`
	Content         string   `json:"content"`
	ArtifactID      string   `json:"artifactId,omitempty"`
	UploadTicketID  string   `json:"uploadTicketId,omitempty"`
	ObservedDigests []string `json:"observedDigests,omitempty"`
}

type TestRunFilter struct {
	ApplicationID            string
	ApplicationEnvironmentID string
	ServiceID                string
	TestPlanID               string
	ReleaseBundleID          string
	VerdictScope             string
	Status                   string
	Limit                    int
	Offset                   int
}

type ResolvedEndpoint struct {
	Name       string `json:"name"`
	Purpose    string `json:"purpose"`
	Scope      string `json:"scope"`
	URL        string `json:"url"`
	ServiceKey string `json:"serviceKey,omitempty"`
	SourceKind string `json:"sourceKind,omitempty"`
	FromEnvRef bool   `json:"fromEnvRef,omitempty"`
}

type EndpointPreview struct {
	ApplicationEnvironmentID string             `json:"applicationEnvironmentId"`
	EnvironmentKey           string             `json:"environmentKey,omitempty"`
	ServiceID                string             `json:"serviceId,omitempty"`
	ServiceKey               string             `json:"serviceKey,omitempty"`
	HasExposedEndpoints      bool               `json:"hasExposedEndpoints"`
	RequiresSelection        bool               `json:"requiresSelection"`
	SelectedEndpoint         string             `json:"selectedEndpoint,omitempty"`
	Endpoints                []ResolvedEndpoint `json:"endpoints"`
	InjectedEnv              map[string]string  `json:"injectedEnv"`
	Warnings                 []string           `json:"warnings,omitempty"`
}

type ArtifactUploadTicket = domaindelivery.ArtifactUploadTicket

type GovernanceTestPlanStatus struct {
	TestPlanID         string `json:"testPlanId"`
	TestPlanName       string `json:"testPlanName,omitempty"`
	Status             string `json:"status"`
	VerdictScope       string `json:"verdictScope,omitempty"`
	LatestRunID        string `json:"latestRunId,omitempty"`
	InvalidationReason string `json:"invalidationReason,omitempty"`
	ObservedDigest     string `json:"observedDigest,omitempty"`
}

type GovernanceMatrixEntry struct {
	ApplicationID            string                     `json:"applicationId"`
	ApplicationEnvironmentID string                     `json:"applicationEnvironmentId"`
	EnvironmentKey           string                     `json:"environmentKey,omitempty"`
	ReleaseBundleID          string                     `json:"releaseBundleId"`
	BundleVersion            string                     `json:"bundleVersion,omitempty"`
	ArtifactDigest           string                     `json:"artifactDigest,omitempty"`
	Decision                 string                     `json:"decision"`
	RequiresApproval         bool                       `json:"requiresApproval,omitempty"`
	RequirePreflight         bool                       `json:"requirePreflight,omitempty"`
	RequireSignedBundle      bool                       `json:"requireSignedBundle,omitempty"`
	SignatureStatus          string                     `json:"signatureStatus,omitempty"`
	SourceEnvironmentIDs     []string                   `json:"sourceEnvironmentIds,omitempty"`
	Reasons                  []string                   `json:"reasons,omitempty"`
	RequiredPlans            []GovernanceTestPlanStatus `json:"requiredPlans"`
	RecentRuns               []TestRun                  `json:"recentRuns,omitempty"`
}

func ValidateTestPlanInput(input TestPlanInput) (TestPlanInput, error) {
	input = normalizeTestPlanInput(input)
	if err := validateTestPlanIdentity(input); err != nil {
		return input, err
	}
	if err := validateTestPlanExecution(&input); err != nil {
		return input, err
	}
	if err := validateTestPlanLimits(&input); err != nil {
		return input, err
	}
	input.RunnerLabels = normalizeLabels(input.RunnerLabels)
	return input, nil
}

func normalizeTestPlanInput(input TestPlanInput) TestPlanInput {
	input.ApplicationID = strings.TrimSpace(input.ApplicationID)
	input.ServiceID = strings.TrimSpace(input.ServiceID)
	input.Key = strings.ToLower(strings.TrimSpace(input.Key))
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	input.TestKind = strings.ToLower(strings.TrimSpace(input.TestKind))
	input.ExecutionMode = strings.ToLower(strings.TrimSpace(input.ExecutionMode))
	input.ReportFormat = strings.ToLower(strings.TrimSpace(input.ReportFormat))
	input.EndpointSelector = strings.TrimSpace(input.EndpointSelector)
	return input
}

func validateTestPlanIdentity(input TestPlanInput) error {
	if input.ApplicationID == "" {
		return fmt.Errorf("applicationId is required")
	}
	if !planKeyPattern.MatchString(input.Key) {
		return fmt.Errorf("key must match ^[a-z0-9][a-z0-9._-]{0,63}$")
	}
	if input.Name == "" || len(input.Name) > 128 {
		return fmt.Errorf("name is required and must be <= 128 chars")
	}
	if !slices.Contains(validTestKinds, input.TestKind) {
		return fmt.Errorf("unsupported testKind %q", input.TestKind)
	}
	return nil
}

func validateTestPlanExecution(input *TestPlanInput) error {
	if input.ExecutionMode == "" {
		if input.TestKind == TestKindManualChecklist {
			input.ExecutionMode = ExecutionModeManual
		} else {
			input.ExecutionMode = ExecutionModeCIAgentRunner
		}
	}
	if !slices.Contains(validExecutionModes, input.ExecutionMode) {
		return fmt.Errorf("unsupported executionMode %q", input.ExecutionMode)
	}
	if input.TestKind == TestKindManualChecklist && input.ExecutionMode != ExecutionModeManual {
		return fmt.Errorf("manual_checklist test plans must use manual executionMode")
	}
	if input.ReportFormat == "" {
		if input.ExecutionMode == ExecutionModeManual {
			input.ReportFormat = ReportFormatNone
		} else {
			input.ReportFormat = ReportFormatJUnitXML
		}
	}
	if !slices.Contains(validReportFormats, input.ReportFormat) {
		return fmt.Errorf("unsupported reportFormat %q", input.ReportFormat)
	}
	return nil
}

func validateTestPlanLimits(input *TestPlanInput) error {
	if input.TimeoutSeconds <= 0 {
		input.TimeoutSeconds = 600
	}
	if input.TimeoutSeconds > 7200 {
		return fmt.Errorf("timeoutSeconds must be <= 7200")
	}
	if input.PassThreshold.MinPassRate < 0 || input.PassThreshold.MinPassRate > 100 {
		return fmt.Errorf("passThreshold.minPassRate must be between 0 and 100")
	}
	if input.PassThreshold.MaxFailedCases != nil && *input.PassThreshold.MaxFailedCases < 0 {
		return fmt.Errorf("passThreshold.maxFailedCases must be >= 0")
	}
	return nil
}

func NormalizeTriggerSource(source string) string {
	normalized := strings.ToLower(strings.TrimSpace(source))
	if slices.Contains(validTriggerSources, normalized) {
		return normalized
	}
	return TriggerSourceManual
}

func MatchesRunnerLabels(required, provided map[string]string) bool {
	if len(required) == 0 {
		return true
	}
	for key, want := range required {
		k := strings.TrimSpace(key)
		w := strings.TrimSpace(want)
		if k == "" {
			continue
		}
		got, ok := provided[k]
		if !ok || strings.TrimSpace(got) != w {
			return false
		}
	}
	return true
}

func normalizeLabels(raw map[string]string) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		k := strings.TrimSpace(key)
		v := strings.TrimSpace(value)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
