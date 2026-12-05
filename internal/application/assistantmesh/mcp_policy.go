package assistantmesh

import (
	"math"
	"strings"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	defaultMCPToolName = "docker.projects.get"
	maxMCPIdentLen     = 256
	maxMCPSearchLen    = 256
)

// MCPToolSpec defines one read-only AI Gateway capability permitted for
// policy-delegated Assistant Mesh sharing.
type MCPToolSpec struct {
	ToolName          string
	CapabilityVersion string
	AdapterID         string
	PermissionKey     string
	BuildInput        func(ActionRequest) (map[string]any, error)
}

// MCPToolPolicy resolves allowlisted read-only tools for Assistant Mesh MCP proposals.
type MCPToolPolicy interface {
	Lookup(toolName string) (MCPToolSpec, bool)
}

type staticMCPToolPolicy struct {
	specs map[string]MCPToolSpec
}

func (p staticMCPToolPolicy) Lookup(toolName string) (MCPToolSpec, bool) {
	spec, ok := p.specs[strings.TrimSpace(toolName)]
	return spec, ok
}

// DefaultMCPToolPolicy exposes strictly read-only AI Gateway tools that can be
// delegated through Assistant Mesh under explicit per-caller ToolGrants.
func DefaultMCPToolPolicy() MCPToolPolicy {
	entries := []MCPToolSpec{
		{
			ToolName:          "docker.projects.get",
			CapabilityVersion: "1",
			AdapterID:         "docker.v1",
			PermissionKey:     appaccess.PermDockerProjectsView,
			BuildInput:        buildDockerProjectGetInput,
		},
		{
			ToolName:          "k8s.namespaces.list",
			CapabilityVersion: "1",
			AdapterID:         "platform-native.v1",
			PermissionKey:     appaccess.PermPlatformNamespacesView,
			BuildInput:        buildClusterOnlyInput,
		},
		{
			ToolName:          "k8s.workloads.overview",
			CapabilityVersion: "1",
			AdapterID:         "platform-native.v1",
			PermissionKey:     appaccess.PermPlatformWorkloadsOverviewView,
			BuildInput:        buildClusterNamespaceInput,
		},
		{
			ToolName:          "k8s.pods.list",
			CapabilityVersion: "1",
			AdapterID:         "platform-native.v1",
			PermissionKey:     appaccess.PermPlatformPodsView,
			BuildInput:        buildClusterNamespaceInput,
		},
		{
			ToolName:          "k8s.deployments.list",
			CapabilityVersion: "1",
			AdapterID:         "platform-native.v1",
			PermissionKey:     appaccess.PermPlatformDeploymentView,
			BuildInput:        buildClusterNamespaceInput,
		},
		{
			ToolName:          "k8s.deployments.rollout_status",
			CapabilityVersion: "1",
			AdapterID:         "platform-native.v1",
			PermissionKey:     appaccess.PermPlatformDeploymentView,
			BuildInput:        buildDeploymentRolloutInput,
		},
		{
			ToolName:          "k8s.events.list",
			CapabilityVersion: "1",
			AdapterID:         "platform-native.v1",
			PermissionKey:     appaccess.PermObserveEventsView,
			BuildInput:        buildClusterEventsInput,
		},
		{
			ToolName:          "delivery.applications.list",
			CapabilityVersion: "",
			AdapterID:         "delivery.v1",
			PermissionKey:     appaccess.PermDeliveryApplicationsView,
			BuildInput:        buildApplicationsListInput,
		},
		{
			ToolName:          "delivery.applications.detail",
			CapabilityVersion: "",
			AdapterID:         "delivery.v1",
			PermissionKey:     appaccess.PermDeliveryApplicationsView,
			BuildInput:        buildApplicationIDInput,
		},
		{
			ToolName:          "delivery.execution_tasks.list",
			CapabilityVersion: "",
			AdapterID:         "delivery.v1",
			PermissionKey:     appaccess.PermDeliveryExecutionTasksView,
			BuildInput:        buildExecutionTasksListInput,
		},
		{
			ToolName:          "compute.overview.read",
			CapabilityVersion: "",
			AdapterID:         "compute.v1",
			PermissionKey:     appaccess.PermAIGatewayInvoke,
			BuildInput:        buildEmptyInput,
		},
		{
			ToolName:          "gateway.manifest.read",
			CapabilityVersion: "",
			AdapterID:         "gateway-governance.v1",
			PermissionKey:     appaccess.PermAIGatewayView,
			BuildInput:        buildEmptyInput,
		},
	}
	specs := make(map[string]MCPToolSpec, len(entries))
	for _, entry := range entries {
		specs[entry.ToolName] = entry
	}
	return staticMCPToolPolicy{specs: specs}
}

func rejectUnknownParams(params map[string]any, allowed ...string) error {
	if len(params) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		set[key] = struct{}{}
	}
	for key := range params {
		if _, ok := set[key]; !ok {
			return apperrors.ErrInvalidArgument
		}
	}
	return nil
}

func boundedParamString(params map[string]any, key string, maxLen int) (string, bool, error) {
	if params == nil {
		return "", false, nil
	}
	raw, exists := params[key]
	if !exists {
		return "", false, nil
	}
	text, ok := raw.(string)
	if !ok {
		return "", false, apperrors.ErrInvalidArgument
	}
	text = strings.TrimSpace(text)
	if text == "" || text == "*" || len(text) > maxLen {
		return "", false, apperrors.ErrInvalidArgument
	}
	return text, true, nil
}

func boundedParamInt(params map[string]any, key string, minVal, maxVal int) (int, bool, error) {
	if params == nil {
		return 0, false, nil
	}
	raw, exists := params[key]
	if !exists {
		return 0, false, nil
	}
	switch v := raw.(type) {
	case int:
		if v < minVal || v > maxVal {
			return 0, false, apperrors.ErrInvalidArgument
		}
		return v, true, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < float64(minVal) || v > float64(maxVal) {
			return 0, false, apperrors.ErrInvalidArgument
		}
		return int(v), true, nil
	default:
		return 0, false, apperrors.ErrInvalidArgument
	}
}

func resolvePrimaryID(req ActionRequest, paramKey string) (string, error) {
	paramVal, hasParam, err := boundedParamString(req.Parameters, paramKey, maxMCPIdentLen)
	if err != nil {
		return "", err
	}
	resourceVal := strings.TrimSpace(req.ResourceID)
	if resourceVal == "*" {
		return "", apperrors.ErrInvalidArgument
	}
	if hasParam && resourceVal != "" && paramVal != resourceVal {
		return "", apperrors.ErrInvalidArgument
	}
	if hasParam {
		return paramVal, nil
	}
	if resourceVal == "" || len(resourceVal) > maxMCPIdentLen {
		return "", apperrors.ErrInvalidArgument
	}
	return resourceVal, nil
}

func buildDockerProjectGetInput(req ActionRequest) (map[string]any, error) {
	if err := rejectUnknownParams(req.Parameters, "projectId"); err != nil {
		return nil, err
	}
	projectStr, err := resolvePrimaryID(req, "projectId")
	if err != nil {
		return nil, err
	}
	parsed, err := uuid.Parse(projectStr)
	if err != nil || parsed.String() != projectStr {
		return nil, apperrors.ErrInvalidArgument
	}
	return map[string]any{"projectId": projectStr}, nil
}

func buildClusterOnlyInput(req ActionRequest) (map[string]any, error) {
	if err := rejectUnknownParams(req.Parameters, "clusterId"); err != nil {
		return nil, err
	}
	clusterID, err := resolvePrimaryID(req, "clusterId")
	if err != nil {
		return nil, err
	}
	return map[string]any{"clusterId": clusterID}, nil
}

func buildClusterNamespaceInput(req ActionRequest) (map[string]any, error) {
	if err := rejectUnknownParams(req.Parameters, "clusterId", "namespace"); err != nil {
		return nil, err
	}
	clusterID, err := resolvePrimaryID(req, "clusterId")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"clusterId": clusterID}
	if ns, ok, err := boundedParamString(req.Parameters, "namespace", maxMCPIdentLen); err != nil {
		return nil, err
	} else if ok {
		out["namespace"] = ns
	}
	return out, nil
}

func buildDeploymentRolloutInput(req ActionRequest) (map[string]any, error) {
	if err := rejectUnknownParams(req.Parameters, "clusterId", "namespace", "deploymentName"); err != nil {
		return nil, err
	}
	clusterID, err := resolvePrimaryID(req, "clusterId")
	if err != nil {
		return nil, err
	}
	ns, hasNS, err := boundedParamString(req.Parameters, "namespace", maxMCPIdentLen)
	if err != nil || !hasNS {
		return nil, apperrors.ErrInvalidArgument
	}
	deployment, hasDep, err := boundedParamString(req.Parameters, "deploymentName", maxMCPIdentLen)
	if err != nil || !hasDep {
		return nil, apperrors.ErrInvalidArgument
	}
	return map[string]any{"clusterId": clusterID, "namespace": ns, "deploymentName": deployment}, nil
}

func buildClusterEventsInput(req ActionRequest) (map[string]any, error) {
	if err := rejectUnknownParams(req.Parameters, "clusterId", "namespace", "limit"); err != nil {
		return nil, err
	}
	clusterID, err := resolvePrimaryID(req, "clusterId")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"clusterId": clusterID}
	if ns, ok, err := boundedParamString(req.Parameters, "namespace", maxMCPIdentLen); err != nil {
		return nil, err
	} else if ok {
		out["namespace"] = ns
	}
	if limit, ok, err := boundedParamInt(req.Parameters, "limit", 1, 200); err != nil {
		return nil, err
	} else if ok {
		out["limit"] = limit
	}
	return out, nil
}

func buildApplicationsListInput(req ActionRequest) (map[string]any, error) {
	if req.ResourceID != "" {
		return nil, apperrors.ErrInvalidArgument
	}
	if err := rejectUnknownParams(req.Parameters, "search", "limit"); err != nil {
		return nil, err
	}
	out := map[string]any{}
	if search, ok, err := boundedParamString(req.Parameters, "search", maxMCPSearchLen); err != nil {
		return nil, err
	} else if ok {
		out["search"] = search
	}
	if limit, ok, err := boundedParamInt(req.Parameters, "limit", 1, 100); err != nil {
		return nil, err
	} else if ok {
		out["limit"] = limit
	}
	return out, nil
}

func buildApplicationIDInput(req ActionRequest) (map[string]any, error) {
	if err := rejectUnknownParams(req.Parameters, "applicationId"); err != nil {
		return nil, err
	}
	appID, err := resolvePrimaryID(req, "applicationId")
	if err != nil {
		return nil, err
	}
	return map[string]any{"applicationId": appID}, nil
}

func buildExecutionTasksListInput(req ActionRequest) (map[string]any, error) {
	if err := rejectUnknownParams(req.Parameters, "applicationId", "applicationEnvironmentId", "limit"); err != nil {
		return nil, err
	}
	appID, err := resolvePrimaryID(req, "applicationId")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"applicationId": appID}
	if envID, ok, err := boundedParamString(req.Parameters, "applicationEnvironmentId", maxMCPIdentLen); err != nil {
		return nil, err
	} else if ok {
		out["applicationEnvironmentId"] = envID
	}
	if limit, ok, err := boundedParamInt(req.Parameters, "limit", 1, 100); err != nil {
		return nil, err
	} else if ok {
		out["limit"] = limit
	}
	return out, nil
}

func buildEmptyInput(req ActionRequest) (map[string]any, error) {
	if req.ResourceID != "" || len(req.Parameters) != 0 {
		return nil, apperrors.ErrInvalidArgument
	}
	return map[string]any{}, nil
}
