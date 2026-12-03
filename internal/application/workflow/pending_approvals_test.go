package workflow

import (
	"context"
	"errors"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type pendingWorkflowRuns []domainworkflow.Run

func (runs pendingWorkflowRuns) ListPendingApprovalRuns(context.Context, int) ([]domainworkflow.Run, error) {
	return runs, nil
}

func TestListPendingRunApprovalsUsesDecisionScope(t *testing.T) {
	service := &Service{
		apps:       &stubWorkflowApps{},
		authorizer: environmentWorkflowAuthorizer{},
		catalog: &stubWorkflowCatalog{items: []domaincatalog.ApplicationEnvironment{
			{ID: "dev", ApplicationID: "app", EnvironmentKey: "dev"},
			{ID: "prod", ApplicationID: "app", EnvironmentKey: "prod"},
		}},
		permissions: appaccess.NewPermissionResolver(stubWorkflowRolePermissionReader{matrix: map[string][]string{
			"approver": {appaccess.PermDeliveryApplicationEnvApprove},
		}}),
	}
	run := func(id, binding, nodeType string) domainworkflow.Run {
		return domainworkflow.Run{
			ID: id, ApplicationID: "app", Scope: "application", Status: workflowStatusWaitingApproval,
			Metadata: map[string]any{"bindingId": binding, "mode": "release_dag",
				"nodes": []map[string]any{{"id": "review", "type": "manual_approval"}}, "edges": []map[string]any{}},
			NodeRuns: []domainworkflow.NodeRun{{NodeID: "review", Type: nodeType, Status: workflowStatusWaitingApproval}},
		}
	}
	candidates := pendingWorkflowRuns{
		run("visible", "dev", "manual_approval"),
		run("outside-scope", "prod", "manual_approval"),
		run("no-manual-node", "dev", "check"),
	}
	ctx := context.Background()
	principal := domainidentity.Principal{UserID: "employee", Roles: []string{"employee"}}
	if _, err := service.ListPendingRunApprovals(ctx, principal, candidates, 50); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("employee list error = %v, want access denied", err)
	}
	principal.Roles = []string{"approver"}
	rows, err := service.ListPendingRunApprovals(ctx, principal, candidates, 50)
	if err != nil || len(rows) != 1 || rows[0].ID != "visible" {
		t.Fatalf("approver list = %+v, %v", rows, err)
	}
}
