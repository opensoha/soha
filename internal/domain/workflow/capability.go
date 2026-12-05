package workflow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domaincopilot "github.com/opensoha/soha/internal/domain/copilot"
)

const (
	ScopeCapabilityTask                  = "capability_task"
	DefaultCapabilityApprovalWaitTimeout = 24 * time.Hour
)

type CapabilityIntent struct {
	Input                domainaigateway.CapabilityTaskInput `json:"input"`
	ActorID              string                              `json:"actorId"`
	ActorTokenID         string                              `json:"actorTokenId,omitempty"`
	ActorSessionID       string                              `json:"actorSessionId,omitempty"`
	PermissionCeiling    []string                            `json:"permissionCeiling,omitempty"`
	NativeParent         *domaincopilot.NativeTaskParent     `json:"nativeParent,omitempty"`
	Digest               string                              `json:"digest"`
	PlanVersion          int                                 `json:"planVersion"`
	Deadline             time.Time                           `json:"deadline"`
	ApprovalWaitDeadline time.Time                           `json:"approvalWaitDeadline,omitempty"`
}

// Revisions retain the frozen plan and every previous child reference. They do
// not run independently; only the current Run can be claimed by the worker.
type CapabilityRevision struct {
	Intent     CapabilityIntent `json:"intent"`
	Nodes      []NodeRun        `json:"nodes"`
	Status     string           `json:"status"`
	Version    int64            `json:"version"`
	ArchivedAt string           `json:"archivedAt"`
}

func CapabilityRevisionsFrom(run Run) ([]CapabilityRevision, error) {
	var revisions []CapabilityRevision
	raw, err := json.Marshal(run.Metadata["capabilityRevisions"])
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	err = decoder.Decode(&revisions)
	return revisions, err
}

func CapabilityIntentFrom(run Run) (CapabilityIntent, error) {
	var intent CapabilityIntent
	if run.Scope != ScopeCapabilityTask {
		return intent, fmt.Errorf("workflow is not a capability task")
	}
	raw, err := json.Marshal(run.Metadata["capabilityIntent"])
	if err != nil {
		return intent, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&intent); err != nil {
		return intent, err
	}
	if intent.ActorID == "" || intent.Digest == "" || intent.Deadline.IsZero() {
		return intent, fmt.Errorf("capability intent is incomplete")
	}
	return intent, nil
}

func AssessCapabilityRun(run Run, plan domainaigateway.CapabilityPlan) domainaigateway.CapabilityAssessment {
	assessment := domainaigateway.CapabilityAssessment{Verdict: "satisfied", Summary: "all frozen verification steps satisfied", Evidence: []domainaigateway.CapabilityEvidence{}}
	if len(plan.VerificationSteps) == 0 {
		assessment.Verdict = "inconclusive"
	}
	for _, id := range plan.VerificationSteps {
		found := false
		for _, node := range run.NodeRuns {
			if node.NodeID != id || node.Status != "completed" || node.Invocation == nil || node.Invocation.Assessment == nil {
				continue
			}
			found = true
			current := node.Invocation.Assessment
			assessment.Evidence = append(assessment.Evidence, current.Evidence...)
			if current.Verdict == "unsatisfied" {
				assessment.Verdict = "unsatisfied"
			} else if assessment.Verdict != "unsatisfied" && (current.Verdict != "satisfied" || len(current.Evidence) == 0) {
				assessment.Verdict = "inconclusive"
			}
		}
		if !found && assessment.Verdict != "unsatisfied" {
			assessment.Verdict = "inconclusive"
		}
	}
	if assessment.Verdict != "satisfied" {
		assessment.Summary = "goal verification is " + string(assessment.Verdict)
	}
	return assessment
}

func CapabilityNodeApprovalExpiresAt(node NodeRun) (time.Time, bool) {
	if node.Invocation == nil {
		return time.Time{}, false
	}
	output, ok := node.Invocation.Output.(map[string]any)
	if !ok {
		return time.Time{}, false
	}
	switch value := output["expiresAt"].(type) {
	case time.Time:
		if !value.IsZero() {
			return value, true
		}
	case *time.Time:
		if value != nil && !value.IsZero() {
			return *value, true
		}
	case string:
		if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
			return parsed, true
		}
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func CapabilityNodeDeadline(intent CapabilityIntent, node NodeRun) time.Time {
	deadline := intent.Deadline
	if node.Status == "waiting_approval" && intent.NativeParent == nil && !intent.ApprovalWaitDeadline.IsZero() {
		waitDeadline := intent.ApprovalWaitDeadline
		if approvalExpires, ok := CapabilityNodeApprovalExpiresAt(node); ok && approvalExpires.Before(waitDeadline) {
			waitDeadline = approvalExpires
		}
		if waitDeadline.After(deadline) {
			return waitDeadline
		}
		return deadline
	}
	started, err := time.Parse(time.RFC3339, node.StartedAt)
	if err != nil {
		return deadline
	}
	for _, step := range intent.Input.Plan.Steps {
		if step.ID == node.NodeID && step.TimeoutSeconds > 0 {
			stepDeadline := started.Add(time.Duration(step.TimeoutSeconds) * time.Second)
			if stepDeadline.Before(deadline) {
				return stepDeadline
			}
		}
	}
	return deadline
}
