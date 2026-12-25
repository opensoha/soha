package delivery

import (
	"context"
	"fmt"
	"strings"

	domainalert "github.com/opensoha/soha/internal/domain/alert"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
)

// DeliveryNotifier dispatches real notifications for DeliveryBatch notify stages.
type DeliveryNotifier interface {
	DeliverWorkflowNotification(context.Context, domainalert.WorkflowNotificationRequest) (domainalert.WorkflowNotificationResult, error)
}

func (s *Service) SetDeliveryNotifier(notifier DeliveryNotifier) {
	s.notifier = notifier
}

func (s *Service) executeBatchNotify(
	ctx context.Context,
	_ domainidentity.Principal,
	run domainworkflow.Run,
	batch domainworkflow.DeliveryBatch,
	snapshot domainworkflow.DeliveryTargetSnapshot,
	node domainworkflow.NodeRun,
) (domainworkflow.NodeRun, error) {
	outcome, failed := targetDeliveryOutcome(run, node.TargetID)
	cfg := batch.Definition.Notification
	onSuccess := cfg == nil || cfg.OnSuccess == nil || *cfg.OnSuccess
	onFailure := cfg == nil || cfg.OnFailure == nil || *cfg.OnFailure
	if failed && !onFailure {
		node.Status, node.Summary = "skipped", "failure notification disabled by workflow configuration"
		return node, nil
	}
	if !failed && !onSuccess {
		node.Status, node.Summary = "skipped", "success notification disabled by workflow configuration"
		return node, nil
	}
	if s.notifier == nil {
		node.Status, node.Summary = "failed", "delivery notification dispatcher is unavailable"
		return node, nil
	}
	capability, _ := domainworkflow.NodeExecutionFrom(ctx)
	severity := "info"
	status := "resolved"
	if failed {
		severity = "warning"
		status = "firing"
	}
	req := domainalert.WorkflowNotificationRequest{
		EventID:  capability.ResourceID("notify"),
		Title:    fmt.Sprintf("交付批次 %s · %s", batch.Definition.Name, outcome),
		Summary:  fmt.Sprintf("目标 %s（%s/%s）执行结果：%s", snapshot.Target.ID, snapshot.ApplicationName, snapshot.ServiceName, outcome),
		Severity: severity,
		Status:   status,
		Labels: map[string]string{
			"batchId":                  batch.ID,
			"runId":                    run.ID,
			"applicationId":            snapshot.Target.ApplicationID,
			"serviceId":                snapshot.Target.ServiceID,
			"applicationEnvironmentId": snapshot.Target.ApplicationEnvironmentID,
			"targetId":                 snapshot.Target.ID,
			"outcome":                  outcome,
		},
	}
	if cfg != nil {
		req.PolicyID = strings.TrimSpace(cfg.PolicyID)
		req.ChannelIDs = cfg.ChannelIDs
	}
	res, err := s.notifier.DeliverWorkflowNotification(ctx, req)
	if err != nil {
		node.Status, node.Summary = "failed", err.Error()
		return node, nil
	}
	if res.DeliveredCount == 0 && res.FailedCount == 0 && res.SkippedCount > 0 {
		node.Status, node.Summary = "skipped", firstNonEmpty(res.Summary, "notification skipped")
		return node, nil
	}
	if res.FailedCount > 0 {
		node.Status, node.Summary = "failed", firstNonEmpty(res.Summary, "notification delivery failed")
		return node, nil
	}
	node.Status, node.Summary = "completed", firstNonEmpty(res.Summary, "notification delivered")
	return node, nil
}

func targetDeliveryOutcome(run domainworkflow.Run, targetID string) (string, bool) {
	if rollback := batchStageNode(run, targetID, "rollback"); rollback.NodeID != "" && rollback.Status == "completed" {
		return "rolled_back", true
	}
	for _, stage := range []string{"health", "publish", "deploy", "plan", "build"} {
		stageNode := batchStageNode(run, targetID, stage)
		if stageNode.NodeID == "" {
			continue
		}
		switch stageNode.Status {
		case "failed", "canceled":
			return stageNode.Status, true
		case "completed":
			return "succeeded", false
		}
	}
	if run.StopReason == "failure" {
		return "failed", true
	}
	return "completed", false
}
