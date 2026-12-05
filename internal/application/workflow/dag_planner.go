package workflow

import (
	"context"
	"strings"

	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
)

// dagPlanner owns definition and input resolution. It is stateless apart from
// the narrow application reader needed by service selectors.
type dagPlanner struct {
	apps ApplicationReader
}

type dagWorkflowNode struct {
	TargetID            string           `json:"targetId,omitempty"`
	Stage               string           `json:"stage,omitempty"`
	ID                  string           `json:"id"`
	Name                string           `json:"name,omitempty"`
	Type                string           `json:"type"`
	ExecutorKind        string           `json:"executorKind,omitempty"`
	TargetKind          string           `json:"targetKind,omitempty"`
	CapabilityRef       string           `json:"capabilityRef,omitempty"`
	ProviderRef         string           `json:"providerRef,omitempty"`
	TimeoutSeconds      int              `json:"timeoutSeconds,omitempty"`
	ContinueOnFailure   bool             `json:"continueOnFailure,omitempty"`
	Config              map[string]any   `json:"config,omitempty"`
	Inputs              []string         `json:"inputs,omitempty"`
	Outputs             []string         `json:"outputs,omitempty"`
	ServiceSelector     map[string]any   `json:"serviceSelector,omitempty"`
	EnvironmentSelector map[string]any   `json:"environmentSelector,omitempty"`
	TargetSelector      map[string]any   `json:"targetSelector,omitempty"`
	InputMapping        map[string]any   `json:"inputMapping,omitempty"`
	ArtifactOutputs     []map[string]any `json:"artifactOutputs,omitempty"`
	ArtifactKinds       []string         `json:"artifactKinds,omitempty"`
	RunCondition        string           `json:"runCondition,omitempty"`
	FailurePolicy       string           `json:"failurePolicy,omitempty"`
	FanOutStrategy      string           `json:"fanOutStrategy,omitempty"`
	FanOutBatchSize     int              `json:"fanOutBatchSize,omitempty"`
	FanOutFailurePolicy string           `json:"fanOutFailurePolicy,omitempty"`
	Observability       map[string]any   `json:"observability,omitempty"`
}

type dagWorkflowEdge struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	Target    string `json:"target"`
	Condition string `json:"condition,omitempty"`
}

type dagWorkflowDefinition struct {
	SchemaVersion int               `json:"schemaVersion"`
	Mode          string            `json:"mode"`
	Nodes         []dagWorkflowNode `json:"nodes"`
	Edges         []dagWorkflowEdge `json:"edges"`
}

func (s *Service) dagPlanner() dagPlanner {
	if s == nil {
		return dagPlanner{}
	}
	return dagPlanner{apps: s.apps}
}

func (p dagPlanner) parse(definition map[string]any) (dagWorkflowDefinition, bool) {
	return parseDAGWorkflowDefinition(definition)
}

func (p dagPlanner) validate(definition dagWorkflowDefinition, binding domaincatalog.ApplicationEnvironment, app domainapp.App, input domainworkflow.Input) error {
	return validateDAGExecutionDefinition(definition, binding, app, input)
}

func (p dagPlanner) resolveInputs(node dagWorkflowNode, app domainapp.App, input domainworkflow.Input, binding domaincatalog.ApplicationEnvironment, artifactState map[string]any) map[string]any {
	return resolveDAGNodeInputs(node, app, input, binding, artifactState)
}

func (p dagPlanner) resolveSelectors(ctx context.Context, app domainapp.App, input domainworkflow.Input, binding domaincatalog.ApplicationEnvironment, node dagWorkflowNode) (map[string]any, error) {
	var services []domainapp.Service
	if p.apps != nil && strings.TrimSpace(app.ID) != "" {
		items, err := p.apps.ListServices(ctx, strings.TrimSpace(app.ID))
		if err == nil {
			services = items
		}
	}
	return resolveDAGNodeSelectorsWithServices(app, input, binding, node, services)
}
