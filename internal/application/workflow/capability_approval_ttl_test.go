package workflow

import (
	"testing"
	"time"

	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domaincopilot "github.com/opensoha/soha/internal/domain/copilot"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
)

func TestCapabilityTaskWaitingApprovalFollowsApprovalTTLNotExecutionTimeout(t *testing.T) {
	now := time.Now().UTC()
	execExpired := now.Add(-5 * time.Minute)
	approvalExpires := now.Add(20 * time.Hour)
	waitCeiling := now.Add(24 * time.Hour)

	intent := domainworkflow.CapabilityIntent{
		ActorID:              "user-1",
		Digest:               "digest-1",
		PlanVersion:          1,
		Deadline:             execExpired,
		ApprovalWaitDeadline: waitCeiling,
		Input: domainaigateway.CapabilityTaskInput{
			Plan: domainaigateway.CapabilityPlan{
				Goal:           "deploy prod",
				TimeoutSeconds: 3600,
				Steps: []domainaigateway.CapabilityPlanStep{
					{ID: "deploy", TimeoutSeconds: 600},
				},
			},
		},
	}
	waitingNode := domainworkflow.NodeRun{
		NodeID:            "deploy",
		Status:            "waiting_approval",
		DispatchAttempted: true,
		StartedAt:         now.Add(-2 * time.Hour).Format(time.RFC3339),
		Invocation: &domainaigateway.ToolInvocationResult{
			RequiresApproval: true,
			Result:           "pending_approval",
			Output:           map[string]any{"expiresAt": approvalExpires.Format(time.RFC3339Nano)},
		},
	}
	run := domainworkflow.Run{
		ID:       "run-1",
		Scope:    domainworkflow.ScopeCapabilityTask,
		Status:   "waiting_approval",
		NodeRuns: []domainworkflow.NodeRun{waitingNode},
	}

	nodeDeadline := domainworkflow.CapabilityNodeDeadline(intent, waitingNode)
	if !nodeDeadline.Equal(approvalExpires) {
		t.Fatalf("waiting_approval node deadline = %s, want approval expiresAt %s", nodeDeadline, approvalExpires)
	}
	runDeadline := capabilityRunDeadline(intent, run)
	if !runDeadline.After(now) || !runDeadline.Equal(approvalExpires) {
		t.Fatalf("waiting_approval run deadline = %s, want %s", runDeadline, approvalExpires)
	}

	// If approval itself expired, deadline reflects expiry.
	expiredApprovalNode := waitingNode
	expiredAt := now.Add(-time.Minute)
	expiredApprovalNode.Invocation = &domainaigateway.ToolInvocationResult{
		RequiresApproval: true,
		Result:           "pending_approval",
		Output:           map[string]any{"expiresAt": expiredAt.Format(time.RFC3339Nano)},
	}
	if got := domainworkflow.CapabilityNodeDeadline(intent, expiredApprovalNode); got.After(now) {
		t.Fatalf("expired approval node deadline = %s, want <= now", got)
	}

	// Native parent deadline always remains an unbreakable upper bound.
	nativeIntent := intent
	nativeDeadline := now.Add(5 * time.Minute)
	nativeIntent.Deadline = nativeDeadline
	nativeIntent.NativeParent = &domaincopilot.NativeTaskParent{Deadline: nativeDeadline}
	nativeWaitingNode := waitingNode
	nativeWaitingNode.StartedAt = now.Format(time.RFC3339)
	if got := domainworkflow.CapabilityNodeDeadline(nativeIntent, nativeWaitingNode); !got.Equal(nativeDeadline) {
		t.Fatalf("native parent waiting_approval deadline = %s, want native deadline %s", got, nativeDeadline)
	}
}
