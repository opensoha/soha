package delivery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	VMTransportSSHRelay    = "ssh_relay"
	VMTransportAgent       = "vm_agent"
	VMTransportAuto        = "auto"
	VMTransportUnavailable = "unavailable"

	VMActionDeploy      = "deploy"
	VMActionRollback    = "rollback"
	VMActionRetryFailed = "retry_failed_hosts"

	VMExecQueued          = "queued"
	VMExecRunning         = "running"
	VMExecCompleted       = "completed"
	VMExecFailed          = "failed"
	VMExecCancelRequested = "cancel_requested"
	VMExecCanceled        = "canceled"
	VMExecUnknown         = "unknown"

	VMDeployStatusQueued          = "queued"
	VMDeployStatusRunning         = "running"
	VMDeployStatusCompleted       = "completed"
	VMDeployStatusPartialSuccess  = "partial_success"
	VMDeployStatusFailed          = "failed"
	VMDeployStatusCancelRequested = "cancel_requested"
	VMDeployStatusCanceled        = "canceled"
	VMDeployStatusUnknown         = "unknown"

	VMEffectiveSwitched  = "switched"
	VMEffectiveUnchanged = "unchanged"
	VMEffectiveUnknown   = "unknown"

	VMVerifyPending = "pending"
	VMVerifyPassed  = "passed"
	VMVerifyFailed  = "failed"
	VMVerifyUnknown = "unknown"

	VMTaskKindDeploy = "vm_package_deploy"
	VMTaskKindProbe  = "vm_package_probe"
	VMProviderAgent  = "vm_agent"
)

var (
	allowedVMDeployRoots = []string{
		"/opt/soha/",
		"/srv/soha/",
		"/var/lib/soha/apps/",
		"/home/",
	}
	vmDeployDirSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	secretKeyValuePattern     = regexp.MustCompile(`(?i)\b(password|passwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key)\s*([=:])\s*([^\s'"]+|'[^']*'|"[^"]*")`)
	bearerSecretPattern       = regexp.MustCompile(`(?i)\b(bearer)\s+[A-Za-z0-9._~+/=-]+`)
	urlCredsPattern           = regexp.MustCompile(`(https?://)([^/\s:@]+):([^/\s@]+)@`)
)

type VMCommandDiffItem struct {
	Field            string `json:"field"`
	PreviousHash     string `json:"previousHash,omitempty"`
	CurrentHash      string `json:"currentHash,omitempty"`
	SanitizedPreview string `json:"sanitizedPreview"`
}

type VMHostExecution struct {
	ID                       string         `json:"id"`
	DeploymentID             string         `json:"deploymentId"`
	ApplicationID            string         `json:"applicationId"`
	ApplicationEnvironmentID string         `json:"applicationEnvironmentId"`
	ServiceID                string         `json:"serviceId,omitempty"`
	TargetID                 string         `json:"targetId,omitempty"`
	VMID                     string         `json:"vmId"`
	VMName                   string         `json:"vmName,omitempty"`
	HostAddress              string         `json:"hostAddress,omitempty"`
	WaveIndex                int            `json:"waveIndex"`
	GroupKey                 string         `json:"groupKey,omitempty"`
	FrozenTransportMode      string         `json:"frozenTransportMode"`
	AgentID                  string         `json:"agentId,omitempty"`
	SSHBindingRevision       int            `json:"sshBindingRevision,omitempty"`
	LockKey                  string         `json:"lockKey,omitempty"`
	ExecutionTaskID          string         `json:"executionTaskId,omitempty"`
	SSHCommandID             string         `json:"sshCommandId,omitempty"`
	ExecutionStatus          string         `json:"executionStatus"`
	TargetEffectiveStatus    string         `json:"targetEffectiveStatus"`
	VerificationStatus       string         `json:"verificationStatus"`
	PreviousReleaseDigest    string         `json:"previousReleaseDigest,omitempty"`
	TargetReleaseDigest      string         `json:"targetReleaseDigest,omitempty"`
	ObservedReleaseDigest    string         `json:"observedReleaseDigest,omitempty"`
	ReleaseDir               string         `json:"releaseDir,omitempty"`
	AllowedActions           []string       `json:"allowedActions,omitempty"`
	LastProbeAt              *time.Time     `json:"lastProbeAt,omitempty"`
	StartedAt                *time.Time     `json:"startedAt,omitempty"`
	FinishedAt               *time.Time     `json:"finishedAt,omitempty"`
	ErrorMessage             string         `json:"errorMessage,omitempty"`
	LogsSummary              string         `json:"logsSummary,omitempty"`
	Metadata                 map[string]any `json:"-"`
	CreatedAt                time.Time      `json:"createdAt"`
	UpdatedAt                time.Time      `json:"updatedAt"`
}

type VMDeploymentSummary struct {
	TotalHosts     int `json:"totalHosts"`
	SwitchedCount  int `json:"switchedCount"`
	UnchangedCount int `json:"unchangedCount"`
	UnknownCount   int `json:"unknownCount"`
	FailedCount    int `json:"failedCount"`
	VerifiedCount  int `json:"verifiedCount"`
}

type VMDeployment struct {
	ID                       string              `json:"id"`
	ApplicationID            string              `json:"applicationId"`
	ApplicationEnvironmentID string              `json:"applicationEnvironmentId"`
	ServiceID                string              `json:"serviceId,omitempty"`
	TargetID                 string              `json:"targetId,omitempty"`
	ReleaseBundleID          string              `json:"releaseBundleId"`
	DeliveryPlanID           string              `json:"deliveryPlanId,omitempty"`
	Action                   string              `json:"action"`
	SourceDeploymentID       string              `json:"sourceDeploymentId,omitempty"`
	ManifestDigest           string              `json:"manifestDigest,omitempty"`
	ArtifactPath             string              `json:"artifactPath,omitempty"`
	ArtifactSHA256           string              `json:"artifactSha256,omitempty"`
	DeployDir                string              `json:"deployDir,omitempty"`
	CommandRevision          int                 `json:"commandRevision"`
	CommandRevisionDigest    string              `json:"commandRevisionDigest,omitempty"`
	SanitizedCommandDiff     []VMCommandDiffItem `json:"sanitizedCommandDiff,omitempty"`
	Status                   string              `json:"status"`
	WaveSize                 int                 `json:"waveSize"`
	StopOnWaveFailure        bool                `json:"stopOnWaveFailure"`
	Summary                  VMDeploymentSummary `json:"summary"`
	Hosts                    []VMHostExecution   `json:"hosts"`
	AllowedRecoveryActions   []string            `json:"allowedRecoveryActions,omitempty"`
	ErrorMessage             string              `json:"errorMessage,omitempty"`
	Metadata                 map[string]any      `json:"-"`
	CreatedBy                string              `json:"createdBy,omitempty"`
	CreatedAt                time.Time           `json:"createdAt"`
	UpdatedAt                time.Time           `json:"updatedAt"`
	FinishedAt               *time.Time          `json:"finishedAt,omitempty"`
}

type VMRuntimeHost struct {
	VMID                  string     `json:"vmId"`
	VMName                string     `json:"vmName"`
	HostAddress           string     `json:"hostAddress,omitempty"`
	Status                string     `json:"status"`
	ResolvedTransportMode string     `json:"resolvedTransportMode"`
	AgentID               string     `json:"agentId,omitempty"`
	SSHBindingRevision    int        `json:"sshBindingRevision,omitempty"`
	WaveIndex             int        `json:"waveIndex"`
	GroupKey              string     `json:"groupKey,omitempty"`
	ObservedReleaseDigest string     `json:"observedReleaseDigest,omitempty"`
	TargetEffectiveStatus string     `json:"targetEffectiveStatus,omitempty"`
	VerificationStatus    string     `json:"verificationStatus,omitempty"`
	LastDeployedAt        *time.Time `json:"lastDeployedAt,omitempty"`
	LastProbeAt           *time.Time `json:"lastProbeAt,omitempty"`
	ActiveLockKey         string     `json:"activeLockKey,omitempty"`
}

type VMRuntime struct {
	ApplicationID            string              `json:"applicationId"`
	ApplicationEnvironmentID string              `json:"applicationEnvironmentId"`
	ServiceID                string              `json:"serviceId"`
	TargetID                 string              `json:"targetId"`
	DeployDir                string              `json:"deployDir"`
	TransportMode            string              `json:"transportMode"`
	CommandRevision          int                 `json:"commandRevision"`
	CommandRevisionDigest    string              `json:"commandRevisionDigest,omitempty"`
	SanitizedCommandPreview  []VMCommandDiffItem `json:"sanitizedCommandPreview,omitempty"`
	CanDeploy                bool                `json:"canDeploy"`
	CanEditCommands          bool                `json:"canEditCommands"`
	Hosts                    []VMRuntimeHost     `json:"hosts"`
	LatestDeployment         *VMDeployment       `json:"latestDeployment,omitempty"`
	RecentDeployments        []VMDeployment      `json:"recentDeployments,omitempty"`
}

type VMDeploymentFilter struct {
	ApplicationID            string
	ApplicationEnvironmentID string
	ServiceID                string
	Status                   string
	Limit                    int
	Offset                   int
}

type VMDeployInput struct {
	ApplicationID            string   `json:"applicationId"`
	ApplicationEnvironmentID string   `json:"applicationEnvironmentId"`
	ServiceID                string   `json:"serviceId,omitempty"`
	TargetID                 string   `json:"targetId,omitempty"`
	ReleaseBundleID          string   `json:"releaseBundleId"`
	ArtifactFilePath         string   `json:"artifactFilePath,omitempty"`
	ExpectedCommandRevision  int      `json:"expectedCommandRevision,omitempty"`
	VMIDs                    []string `json:"vmIds,omitempty"`
	WaveSize                 int      `json:"waveSize,omitempty"`
	StopOnWaveFailure        *bool    `json:"stopOnWaveFailure,omitempty"`
}

type VMReprobeInput struct {
	VMIDs []string `json:"vmIds,omitempty"`
}

type VMRetryFailedInput struct {
	VMIDs                   []string `json:"vmIds,omitempty"`
	ExpectedCommandRevision int      `json:"expectedCommandRevision,omitempty"`
}

type VMRollbackInput struct {
	ReleaseBundleID string   `json:"releaseBundleId,omitempty"`
	VMIDs           []string `json:"vmIds,omitempty"`
	Reason          string   `json:"reason,omitempty"`
}

type VMCancelInput struct {
	VMIDs  []string `json:"vmIds,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

func ValidateVMDeployDir(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 240 || !strings.HasPrefix(trimmed, "/") ||
		strings.ContainsRune(trimmed, '\\') || strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%w: deployDir must be a bounded absolute Linux path", apperrors.ErrInvalidArgument)
	}
	parts := strings.Split(strings.TrimPrefix(trimmed, "/"), "/")
	if slices.Contains(parts, "..") || slices.Contains(parts, "") {
		return "", fmt.Errorf("%w: deployDir must not contain traversal or empty path segments", apperrors.ErrInvalidArgument)
	}
	for _, seg := range parts {
		if seg == "." || !vmDeployDirSegmentPattern.MatchString(seg) {
			return "", fmt.Errorf("%w: deployDir segment %q contains disallowed characters", apperrors.ErrInvalidArgument, seg)
		}
	}
	cleaned := path.Clean(trimmed)
	matchedRoot := ""
	for _, root := range allowedVMDeployRoots {
		if strings.HasPrefix(cleaned, root) && len(cleaned) > len(root) {
			matchedRoot = root
			break
		}
	}
	if matchedRoot == "" {
		return "", fmt.Errorf("%w: deployDir must be a subdirectory under an allowlisted root (/opt/soha/, /srv/soha/, /var/lib/soha/apps/, /home/)", apperrors.ErrInvalidArgument)
	}
	return cleaned, nil
}

func VMHostLockKey(vmID, deployDir string) string {
	return "vm-deploy:" + strings.TrimSpace(vmID) + ":" + path.Clean(strings.TrimSpace(deployDir))
}

func ValidateVMDeliveryConfiguration(cfg *sohaapi.VMDeliveryConfiguration) error {
	if cfg == nil {
		return fmt.Errorf("%w: vm delivery configuration is required", apperrors.ErrInvalidArgument)
	}
	switch string(cfg.TransportMode) {
	case VMTransportSSHRelay, VMTransportAgent, VMTransportAuto:
	default:
		return fmt.Errorf("%w: unsupported vm transportMode %q", apperrors.ErrInvalidArgument, cfg.TransportMode)
	}
	cleanedDir, err := ValidateVMDeployDir(cfg.DeployDir)
	if err != nil {
		return err
	}
	cfg.DeployDir = cleanedDir
	if len(cfg.VMIDs) == 0 || len(cfg.VMIDs) > 200 {
		return fmt.Errorf("%w: vmIds must contain between 1 and 200 host IDs", apperrors.ErrInvalidArgument)
	}
	vmSet := make(map[string]struct{}, len(cfg.VMIDs))
	for i, rawID := range cfg.VMIDs {
		id := strings.TrimSpace(rawID)
		if id == "" || strings.IndexFunc(id, unicode.IsControl) >= 0 {
			return fmt.Errorf("%w: invalid vmId %q", apperrors.ErrInvalidArgument, rawID)
		}
		if _, dup := vmSet[id]; dup {
			return fmt.Errorf("%w: duplicate vmId %q", apperrors.ErrInvalidArgument, id)
		}
		vmSet[id] = struct{}{}
		cfg.VMIDs[i] = id
	}
	if p := strings.TrimSpace(cfg.ArtifactFilePath); p != "" {
		cleaned, err := cleanBoundedRelativePath(p)
		if err != nil {
			return fmt.Errorf("%w: invalid artifactFilePath: %v", apperrors.ErrInvalidArgument, err)
		}
		cfg.ArtifactFilePath = cleaned
	}
	if cfg.KeepReleases < 0 || cfg.KeepReleases > 50 || cfg.WaveSize < 0 || cfg.WaveSize > 100 {
		return fmt.Errorf("%w: invalid keepReleases or waveSize", apperrors.ErrInvalidArgument)
	}
	if err := validateVMCommands(cfg); err != nil {
		return err
	}
	if err := validateVMHealthCheck(cfg.HealthCheck); err != nil {
		return err
	}
	return validateVMHostOverrides(cfg.HostOverrides, vmSet)
}

func validateVMCommands(cfg *sohaapi.VMDeliveryConfiguration) error {
	if len(cfg.PreSwitchCommands) > 20 {
		return fmt.Errorf("%w: preSwitchCommands exceeds 20 entries", apperrors.ErrInvalidArgument)
	}
	check := func(name, value string) error {
		if len(value) > 4096 || strings.ContainsRune(value, 0) {
			return fmt.Errorf("%w: invalid %s command", apperrors.ErrInvalidArgument, name)
		}
		return nil
	}
	if err := normalizeVMCommand("unpackCommand", &cfg.UnpackCommand, 4096); err != nil {
		return err
	}
	if err := normalizeVMCommand("reloadCommand", &cfg.ReloadCommand, 4096); err != nil {
		return err
	}
	for _, cmd := range cfg.PreSwitchCommands {
		if strings.TrimSpace(cmd) == "" {
			return fmt.Errorf("%w: preSwitchCommands cannot contain empty entries", apperrors.ErrInvalidArgument)
		}
		if err := check("preSwitchCommands", cmd); err != nil {
			return err
		}
	}
	return nil
}

func normalizeVMCommand(name string, command *string, limit int) error {
	trimmed := strings.TrimSpace(*command)
	if len(*command) > limit || strings.ContainsRune(*command, 0) || (*command != "" && trimmed == "") {
		return fmt.Errorf("%w: invalid %s command", apperrors.ErrInvalidArgument, name)
	}
	*command = trimmed
	return nil
}

func validateVMHealthCheck(hc *sohaapi.VMHealthCheckSpec) error {
	if hc == nil {
		return nil
	}
	if hc.TimeoutSeconds < 0 || hc.TimeoutSeconds > 300 || hc.IntervalSeconds < 0 || hc.IntervalSeconds > 60 || hc.Retries < 0 || hc.Retries > 20 {
		return fmt.Errorf("%w: invalid vm healthCheck timing bounds", apperrors.ErrInvalidArgument)
	}
	if err := normalizeVMCommand("healthCheck", &hc.Command, 1024); err != nil {
		return err
	}
	switch string(hc.Kind) {
	case "http":
		if err := ValidateVMHealthHTTPURL(hc.URL); err != nil {
			return err
		}
		hc.URL = strings.TrimSpace(hc.URL)
		if hc.ExpectedStatus != 0 && (hc.ExpectedStatus < 200 || hc.ExpectedStatus > 399) {
			return fmt.Errorf("%w: invalid vm healthCheck expectedStatus", apperrors.ErrInvalidArgument)
		}
	case "tcp":
		if hc.Port < 1 || hc.Port > 65535 {
			return fmt.Errorf("%w: tcp healthCheck requires port 1..65535", apperrors.ErrInvalidArgument)
		}
	case "command":
		if hc.Command == "" {
			return fmt.Errorf("%w: command healthCheck requires bounded command", apperrors.ErrInvalidArgument)
		}
	default:
		return fmt.Errorf("%w: unsupported vm healthCheck kind %q", apperrors.ErrInvalidArgument, hc.Kind)
	}
	return nil
}

func ValidateVMHealthHTTPURL(raw string) error {
	if err := validateChannelHTTPURL(raw, false); err != nil {
		return fmt.Errorf("%w: invalid vm healthCheck url: %v", apperrors.ErrInvalidArgument, err)
	}
	location, err := url.Parse(strings.TrimSpace(raw))
	if err == nil {
		switch strings.ToLower(location.Hostname()) {
		case "127.0.0.1", "::1", "localhost":
			return nil
		}
	}
	return fmt.Errorf("%w: vm healthCheck URL must use a loopback host", apperrors.ErrInvalidArgument)
}

func validateVMHostOverrides(overrides []sohaapi.VMHostTransportOverride, vmSet map[string]struct{}) error {
	seen := make(map[string]struct{}, len(overrides))
	for _, item := range overrides {
		id := strings.TrimSpace(item.VMID)
		if _, exists := vmSet[id]; !exists {
			return fmt.Errorf("%w: hostOverride vmId %q is not in vmIds", apperrors.ErrInvalidArgument, item.VMID)
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("%w: duplicate hostOverride for vmId %q", apperrors.ErrInvalidArgument, id)
		}
		seen[id] = struct{}{}
		switch string(item.TransportMode) {
		case "", VMTransportSSHRelay, VMTransportAgent:
		default:
			return fmt.Errorf("%w: invalid hostOverride transportMode %q", apperrors.ErrInvalidArgument, item.TransportMode)
		}
		if item.WaveIndex < 0 || item.SSHBindingRevision < 0 {
			return fmt.Errorf("%w: invalid hostOverride waveIndex or sshBindingRevision", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

type canonicalVMCommands struct {
	UnpackCommand      string   `json:"unpackCommand"`
	PreSwitchCommands  []string `json:"preSwitchCommands"`
	ReloadCommand      string   `json:"reloadCommand"`
	HealthCheckCommand string   `json:"healthCheckCommand"`
}

func extractCanonicalVMCommands(cfg *sohaapi.VMDeliveryConfiguration) canonicalVMCommands {
	if cfg == nil {
		return canonicalVMCommands{PreSwitchCommands: []string{}}
	}
	pre := make([]string, 0, len(cfg.PreSwitchCommands))
	for _, cmd := range cfg.PreSwitchCommands {
		pre = append(pre, strings.TrimSpace(cmd))
	}
	hcCmd := ""
	if cfg.HealthCheck != nil && string(cfg.HealthCheck.Kind) == "command" {
		hcCmd = strings.TrimSpace(cfg.HealthCheck.Command)
	}
	return canonicalVMCommands{
		UnpackCommand:      strings.TrimSpace(cfg.UnpackCommand),
		PreSwitchCommands:  pre,
		ReloadCommand:      strings.TrimSpace(cfg.ReloadCommand),
		HealthCheckCommand: hcCmd,
	}
}

func VMHasControlledCommands(cfg *sohaapi.VMDeliveryConfiguration) bool {
	cmds := extractCanonicalVMCommands(cfg)
	return cmds.UnpackCommand != "" || len(cmds.PreSwitchCommands) > 0 || cmds.ReloadCommand != "" || cmds.HealthCheckCommand != ""
}

func VMCommandRevisionDigest(cfg *sohaapi.VMDeliveryConfiguration) string {
	raw, _ := json.Marshal(extractCanonicalVMCommands(cfg))
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func VMCommandsChanged(prev, next *sohaapi.VMDeliveryConfiguration) bool {
	if prev == nil {
		return VMHasControlledCommands(next)
	}
	return VMCommandRevisionDigest(prev) != VMCommandRevisionDigest(next)
}

func SanitizeVMCommand(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = urlCredsPattern.ReplaceAllString(s, "${1}${2}:[redacted]@")
	s = bearerSecretPattern.ReplaceAllString(s, "${1} [redacted]")
	s = secretKeyValuePattern.ReplaceAllString(s, "${1}${2}[redacted]")
	if len(s) > 240 {
		return s[:240] + "...[truncated]"
	}
	return s
}

func hashOptionalCommand(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func BuildVMCommandDiff(prev, next *sohaapi.VMDeliveryConfiguration) []VMCommandDiffItem {
	oldCmds := extractCanonicalVMCommands(prev)
	newCmds := extractCanonicalVMCommands(next)
	fields := []struct {
		name string
		oldV string
		newV string
	}{
		{"unpackCommand", oldCmds.UnpackCommand, newCmds.UnpackCommand},
		{"preSwitchCommands", strings.Join(oldCmds.PreSwitchCommands, " && "), strings.Join(newCmds.PreSwitchCommands, " && ")},
		{"reloadCommand", oldCmds.ReloadCommand, newCmds.ReloadCommand},
		{"healthCheck.command", oldCmds.HealthCheckCommand, newCmds.HealthCheckCommand},
	}
	items := make([]VMCommandDiffItem, 0, len(fields))
	for _, f := range fields {
		if f.oldV == "" && f.newV == "" {
			continue
		}
		if prev != nil && f.oldV == f.newV {
			continue
		}
		preview := SanitizeVMCommand(f.newV)
		if preview == "" {
			preview = "(removed)"
		}
		items = append(items, VMCommandDiffItem{
			Field:            f.name,
			PreviousHash:     hashOptionalCommand(f.oldV),
			CurrentHash:      hashOptionalCommand(f.newV),
			SanitizedPreview: preview,
		})
	}
	return items
}

func SummarizeVMDeployment(hosts []VMHostExecution) (VMDeploymentSummary, string, []string) {
	summary := VMDeploymentSummary{TotalHosts: len(hosts)}
	var queued int
	var hasRunning, hasCancelReq, hasCanceled, hasUnverifiedSwitched bool
	for _, host := range hosts {
		switch host.TargetEffectiveStatus {
		case VMEffectiveSwitched:
			summary.SwitchedCount++
			if host.VerificationStatus != VMVerifyPassed {
				hasUnverifiedSwitched = true
			}
		case VMEffectiveUnknown:
			summary.UnknownCount++
		default:
			summary.UnchangedCount++
		}
		if host.VerificationStatus == VMVerifyPassed {
			summary.VerifiedCount++
		}
		if host.ExecutionStatus == VMExecFailed || host.VerificationStatus == VMVerifyFailed {
			summary.FailedCount++
		}
		switch host.ExecutionStatus {
		case VMExecQueued:
			queued++
		case VMExecRunning:
			hasRunning = true
		case VMExecCancelRequested:
			hasCancelReq = true
		case VMExecCanceled:
			hasCanceled = true
		}
	}
	status := resolveVMDeploymentStatus(summary, queued, hasRunning, hasCancelReq, hasCanceled, hasUnverifiedSwitched)
	recovery := resolveVMRecoveryActions(summary, queued > 0 || hasRunning || hasCancelReq, hasUnverifiedSwitched)
	return summary, status, recovery
}

func resolveVMDeploymentStatus(s VMDeploymentSummary, queued int, hasRunning, hasCancelReq, hasCanceled, hasUnverifiedSwitched bool) string {
	if s.TotalHosts == 0 {
		return VMDeployStatusCompleted
	}
	if hasCancelReq {
		return VMDeployStatusCancelRequested
	}
	if hasRunning {
		return VMDeployStatusRunning
	}
	if queued > 0 {
		if queued == s.TotalHosts {
			return VMDeployStatusQueued
		}
		return VMDeployStatusRunning
	}
	if s.SwitchedCount == s.TotalHosts && s.FailedCount == 0 && s.UnknownCount == 0 && !hasUnverifiedSwitched {
		return VMDeployStatusCompleted
	}
	if s.SwitchedCount > 0 {
		return VMDeployStatusPartialSuccess
	}
	if s.UnknownCount > 0 {
		return VMDeployStatusUnknown
	}
	if hasCanceled && s.FailedCount == 0 {
		return VMDeployStatusCanceled
	}
	return VMDeployStatusFailed
}

func resolveVMRecoveryActions(s VMDeploymentSummary, active, hasUnverifiedSwitched bool) []string {
	if active {
		return []string{"cancel"}
	}
	actions := make([]string, 0, 3)
	if s.UnknownCount > 0 {
		actions = append(actions, "reprobe")
	}
	if s.UnknownCount == 0 && (s.UnchangedCount > 0 || s.FailedCount > 0 || hasUnverifiedSwitched) {
		actions = append(actions, "retry_failed_hosts")
	}
	if s.SwitchedCount > 0 {
		actions = append(actions, "create_rollback_plan")
	}
	return actions
}
