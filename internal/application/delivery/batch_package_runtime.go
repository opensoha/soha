package delivery

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func isPackageBatchTarget(snapshot domainworkflow.DeliveryTargetSnapshot) bool {
	return snapshot.FrozenReleaseTarget != nil && packagePreflightTarget(*snapshot.FrozenReleaseTarget)
}

func (s *Service) batchPackagePreflight(ctx context.Context, principal domainidentity.Principal, frozen domainworkflow.DeliveryTargetSnapshot, plan domaindelivery.DeliveryPlan) (domaindelivery.ExecutionTask, error) {
	var task domaindelivery.ExecutionTask
	snapshots, err := frozenPackagePreflights(plan)
	if err != nil {
		return task, err
	}
	pkgSnap, ok := snapshots[frozen.Target.ReleaseTargetID]
	if !ok || pkgSnap.ExecutorKind != frozen.FrozenReleaseTarget.ExecutorKind || pkgSnap.PreflightTaskID == "" {
		return task, fmt.Errorf("%w: package target preflight snapshot is missing", apperrors.ErrConflict)
	}
	if err := s.validatePackagePreflightEvidence(ctx, principal, plan, *frozen.FrozenReleaseTarget, pkgSnap); err != nil {
		return task, err
	}
	return s.repository.GetExecutionTask(ctx, pkgSnap.PreflightTaskID)
}

func (s *Service) confirmBatchPackagePlan(ctx context.Context, principal domainidentity.Principal, planID string) (domaindelivery.DeliveryPlan, error) {
	plan, err := s.repository.GetDeliveryPlan(ctx, strings.TrimSpace(planID))
	if err != nil {
		return plan, err
	}
	if err := s.authorizeRootPlanRead(ctx, principal, plan); err != nil {
		return plan, err
	}
	if err := s.authorizeRuntimeScope(ctx, principal, plan.ApplicationID, plan.ApplicationEnvironmentID); err != nil {
		return plan, err
	}
	if err := requireBatchPlanWorker(ctx, plan); err != nil {
		return plan, err
	}
	if plan.Status == domaindelivery.DeliveryPlanStatusConfirmed {
		return plan, nil
	}
	if err := s.authorizeApplicationDeliveryAction(ctx, principal, plan.ApplicationEnvironmentID, plan.Action); err != nil {
		return plan, err
	}
	if err := validateDeliveryPlanConfirmStatus(plan); err != nil {
		return plan, err
	}
	floor, err := s.confirmationFloor(ctx, principal, plan)
	if err != nil {
		return plan, err
	}
	if plan.RequiresApproval && !deliveryPlanApprovalGranted(plan) {
		return plan, fmt.Errorf("%w: delivery plan approval is required before execution", apperrors.ErrConflict)
	}
	if err := s.validateDeliveryPlanGovernanceForFloor(ctx, principal, plan, floor); err != nil {
		return plan, err
	}
	now := time.Now().UTC()
	plan.Status = domaindelivery.DeliveryPlanStatusConfirmed
	plan.ConfirmedAt = &now
	plan.UpdatedAt = now
	return s.repository.UpdateDeliveryPlan(ctx, plan)
}

func (s *Service) executeBatchVMDeploy(ctx context.Context, principal domainidentity.Principal, snapshot domainworkflow.DeliveryTargetSnapshot, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	repo, err := s.vmDeploymentRepo()
	if err != nil {
		return node, err
	}
	capability, _ := domainworkflow.NodeExecutionFrom(ctx)
	depID := firstNonEmpty(node.VMDeploymentID, capability.ResourceID("vm_deployment"))
	dep, err := repo.GetVMDeployment(ctx, depID)
	if errors.Is(err, apperrors.ErrNotFound) {
		if err := s.validateBatchConfiguration(ctx, principal, snapshot); err != nil {
			return node, err
		}
		if _, err := s.confirmBatchPackagePlan(ctx, principal, node.DeliveryPlanID); err != nil {
			return node, err
		}
		expectedRevision := 0
		if snapshot.FrozenReleaseTarget != nil && snapshot.FrozenReleaseTarget.VM != nil {
			expectedRevision = effectiveCommandRevision(snapshot.FrozenReleaseTarget.VM)
		}
		dep, err = s.createVMDeployment(ctx, principal, domaindelivery.VMDeployInput{
			ApplicationID:            snapshot.Target.ApplicationID,
			ApplicationEnvironmentID: snapshot.Target.ApplicationEnvironmentID,
			ServiceID:                snapshot.Target.ServiceID,
			TargetID:                 snapshot.Target.ReleaseTargetID,
			ReleaseBundleID:          node.ReleaseBundleID,
			ExpectedCommandRevision:  expectedRevision,
		}, vmDeploymentIntent{Action: domaindelivery.VMActionDeploy, RequestedID: depID})
		if err != nil {
			if existing, readErr := repo.GetVMDeployment(ctx, depID); readErr == nil {
				existing.Hosts, _ = repo.ListVMHostExecutions(ctx, existing.ID)
				return projectVMDeploymentNode(node, projectVMDeployment(existing)), nil
			}
			return node, err
		}
		return projectVMDeploymentNode(node, dep), nil
	}
	if err != nil {
		return node, err
	}
	if dep.Status == domaindelivery.VMDeployStatusQueued || dep.Status == domaindelivery.VMDeployStatusRunning {
		if progressed, pErr := s.progressVMDeployment(ctx, repo, depID, &principal, true); pErr == nil {
			dep = progressed
		} else {
			return node, pErr
		}
	} else {
		dep.Hosts, err = repo.ListVMHostExecutions(ctx, dep.ID)
		if err != nil {
			return node, err
		}
		dep = projectVMDeployment(dep)
	}
	return projectVMDeploymentNode(node, dep), nil
}

func projectVMDeploymentNode(node domainworkflow.NodeRun, dep domaindelivery.VMDeployment) domainworkflow.NodeRun {
	node.VMDeploymentID = dep.ID
	switch dep.Status {
	case domaindelivery.VMDeployStatusCompleted:
		node.Status, node.Summary = "completed", "VM deployment completed"
	case domaindelivery.VMDeployStatusFailed, domaindelivery.VMDeployStatusPartialSuccess, domaindelivery.VMDeployStatusUnknown:
		node.Status, node.Summary = "failed", firstNonEmpty(dep.ErrorMessage, "VM deployment "+dep.Status)
	case domaindelivery.VMDeployStatusCanceled:
		node.Status, node.Summary = "canceled", "VM deployment canceled"
	case domaindelivery.VMDeployStatusCancelRequested:
		node.Status, node.Summary = "canceling", "waiting for VM deployment stop confirmation"
	default:
		node.Status, node.Summary = "waiting_execution", "waiting for VM deployment completion"
	}
	return node
}

func (s *Service) executeBatchChannelDeploy(ctx context.Context, principal domainidentity.Principal, run domainworkflow.Run, snapshot domainworkflow.DeliveryTargetSnapshot, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	repo, err := s.channelPublicationRepo()
	if err != nil {
		return node, err
	}
	capability, _ := domainworkflow.NodeExecutionFrom(ctx)
	pubID := firstNonEmpty(node.ChannelPublicationID, capability.ResourceID("channel_publication"))
	pub, err := repo.GetChannelPublication(ctx, pubID)
	if errors.Is(err, apperrors.ErrNotFound) {
		if err := s.validateBatchConfiguration(ctx, principal, snapshot); err != nil {
			return node, err
		}
		if _, err := s.confirmBatchPackagePlan(ctx, principal, node.DeliveryPlanID); err != nil {
			return node, err
		}
		pub, err = s.publishChannelArtifactWithID(ctx, principal, pubID, domaindelivery.ChannelPublishInput{
			ApplicationID:            snapshot.Target.ApplicationID,
			ApplicationEnvironmentID: snapshot.Target.ApplicationEnvironmentID,
			ServiceID:                snapshot.Target.ServiceID,
			TargetID:                 snapshot.Target.ReleaseTargetID,
			ReleaseBundleID:          node.ReleaseBundleID,
		})
		if err != nil {
			if pub.ID != "" {
				return projectChannelPublicationNode(node, pub, hasBatchHealthStage(run, node.TargetID)), nil
			}
			if existing, readErr := repo.GetChannelPublication(ctx, pubID); readErr == nil {
				return projectChannelPublicationNode(node, existing, hasBatchHealthStage(run, node.TargetID)), nil
			}
			return node, err
		}
		return projectChannelPublicationNode(node, pub, hasBatchHealthStage(run, node.TargetID)), nil
	}
	if err != nil {
		return node, err
	}
	return projectChannelPublicationNode(node, pub, hasBatchHealthStage(run, node.TargetID)), nil
}

func hasBatchHealthStage(run domainworkflow.Run, targetID string) bool {
	return batchStageNode(run, targetID, "health").NodeID != ""
}

func projectChannelPublicationNode(node domainworkflow.NodeRun, pub domaindelivery.ChannelPublication, deferAckToHealth bool) domainworkflow.NodeRun {
	node.ChannelPublicationID = pub.ID
	if pub.ExecutionStatus == domaindelivery.ChannelExecutionFailed || pub.TargetEffectiveStatus == domaindelivery.ChannelEffectiveFailed {
		node.Status, node.Summary = "failed", firstNonEmpty(pub.ErrorMessage, "channel publication failed")
		return node
	}
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectiveWithdrawn {
		node.Status, node.Summary = "canceled", "channel publication withdrawn"
		return node
	}
	if pub.ExecutionStatus == domaindelivery.ChannelExecutionCompleted && pub.TargetEffectiveStatus == domaindelivery.ChannelEffectivePublishedVisible {
		node.Status, node.Summary = "completed", "channel publication visible"
		return node
	}
	if pub.ExecutionStatus == domaindelivery.ChannelExecutionCompleted && pub.TargetEffectiveStatus == domaindelivery.ChannelEffectivePendingAck {
		if deferAckToHealth {
			node.Status, node.Summary = "completed", "channel webhook dispatched; awaiting acknowledgement"
		} else {
			node.Status, node.Summary = "waiting_execution", "waiting for channel acknowledgement"
		}
		return node
	}
	node.Status, node.Summary = "waiting_execution", "waiting for channel publication"
	return node
}

func (s *Service) observeBatchVMHealth(ctx context.Context, principal domainidentity.Principal, snapshot domainworkflow.DeliveryTargetSnapshot, previous, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	node.VMDeploymentID = previous.VMDeploymentID
	if node.VMDeploymentID == "" {
		return node, fmt.Errorf("%w: VM deployment id is missing", apperrors.ErrConflict)
	}
	repo, err := s.vmDeploymentRepo()
	if err != nil {
		return node, err
	}
	dep, err := repo.GetVMDeployment(ctx, node.VMDeploymentID)
	if err != nil {
		return node, err
	}
	if dep.Status == domaindelivery.VMDeployStatusQueued || dep.Status == domaindelivery.VMDeployStatusRunning {
		if progressed, pErr := s.progressVMDeployment(ctx, repo, dep.ID, &principal, true); pErr == nil {
			dep = progressed
		} else {
			return node, pErr
		}
	} else {
		dep.Hosts, err = repo.ListVMHostExecutions(ctx, dep.ID)
		if err != nil {
			return node, err
		}
		dep = projectVMDeployment(dep)
	}
	if dep.Status == domaindelivery.VMDeployStatusCompleted && len(dep.Hosts) > 0 && !slices.ContainsFunc(dep.Hosts, func(h domaindelivery.VMHostExecution) bool {
		return h.TargetEffectiveStatus != domaindelivery.VMEffectiveSwitched || h.VerificationStatus != domaindelivery.VMVerifyPassed
	}) {
		node.Status, node.Summary = "completed", "VM deployment hosts are switched and healthy"
		return node, nil
	}
	switch dep.Status {
	case domaindelivery.VMDeployStatusFailed, domaindelivery.VMDeployStatusPartialSuccess, domaindelivery.VMDeployStatusUnknown, domaindelivery.VMDeployStatusCanceled:
		node.Status, node.Summary = "failed", firstNonEmpty(dep.ErrorMessage, "VM deployment "+dep.Status)
		return node, nil
	}
	node.Status, node.Summary = "waiting_execution", "waiting for VM deployment verification"
	timeout := snapshot.HealthTimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	if started, err := time.Parse(time.RFC3339, node.StartedAt); err == nil && time.Since(started) > time.Duration(timeout)*time.Second {
		node.Status, node.Summary = "failed", fmt.Sprintf("VM deployment did not become healthy within %d seconds", timeout)
	}
	return node, nil
}

func (s *Service) observeBatchChannelHealth(ctx context.Context, principal domainidentity.Principal, snapshot domainworkflow.DeliveryTargetSnapshot, previous, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	node.ChannelPublicationID = previous.ChannelPublicationID
	if node.ChannelPublicationID == "" {
		return node, fmt.Errorf("%w: channel publication id is missing", apperrors.ErrConflict)
	}
	repo, err := s.channelPublicationRepo()
	if err != nil {
		return node, err
	}
	pub, err := repo.GetChannelPublication(ctx, node.ChannelPublicationID)
	if err != nil {
		return node, err
	}
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectivePendingAck &&
		strings.TrimSpace(pub.ProbeURL) != "" &&
		(pub.LastProbeAt == nil || time.Since(*pub.LastProbeAt) >= 10*time.Second) {
		if probed, pErr := s.ReprobeChannelPublication(ctx, principal, pub.ID); pErr == nil {
			pub = probed
		} else if refreshed, rErr := repo.GetChannelPublication(ctx, pub.ID); rErr == nil {
			pub = refreshed
		}
	}
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectivePublishedVisible && pub.VerificationStatus == domaindelivery.ChannelVerificationPassed {
		node.Status, node.Summary = "completed", "channel publication verified visible"
		return node, nil
	}
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectiveFailed || pub.ExecutionStatus == domaindelivery.ChannelExecutionFailed {
		node.Status, node.Summary = "failed", firstNonEmpty(pub.ErrorMessage, "channel publication failed")
		return node, nil
	}
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectiveWithdrawn {
		node.Status, node.Summary = "failed", "channel publication was withdrawn"
		return node, nil
	}
	node.Status, node.Summary = "waiting_execution", "waiting for channel publication verification"
	timeout := snapshot.HealthTimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	if started, err := time.Parse(time.RFC3339, node.StartedAt); err == nil && time.Since(started) > time.Duration(timeout)*time.Second {
		node.Status, node.Summary = "failed", fmt.Sprintf("channel publication did not verify within %d seconds", timeout)
	}
	return node, nil
}

func (s *Service) cancelBatchPackageStage(ctx context.Context, run domainworkflow.Run, batch domainworkflow.DeliveryBatch, snapshot domainworkflow.DeliveryTargetSnapshot, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	capability, _ := domainworkflow.NodeExecutionFrom(domainworkflow.WithNodeExecution(ctx, run, node))
	if snapshot.FrozenReleaseTarget.ExecutorKind == vmPackageExecutor {
		repo, err := s.vmDeploymentRepo()
		if err != nil {
			return node, err
		}
		depID := node.VMDeploymentID
		if depID == "" {
			if node.Stage == "rollback" {
				depID = capability.ResourceID("vm_rollback")
			} else {
				depID = capability.ResourceID("vm_deployment")
			}
		}
		dep, err := repo.GetVMDeployment(ctx, depID)
		if errors.Is(err, apperrors.ErrNotFound) {
			node.Status, node.Summary = "canceled", "VM stage stopped before dispatch"
			return node, nil
		}
		if err != nil {
			return node, err
		}
		dep.Hosts, err = repo.ListVMHostExecutions(ctx, dep.ID)
		if err != nil {
			return node, err
		}
		dep = projectVMDeployment(dep)
		if !slices.ContainsFunc(dep.Hosts, vmHostActive) {
			if dep.Status == domaindelivery.VMDeployStatusCompleted {
				node.Status, node.Summary = "canceled", "delivery stopped after VM deployment completed"
			} else {
				node = projectVMDeploymentNode(node, dep)
			}
			return node, nil
		}
		if s.executionPrincipals == nil {
			return node, fmt.Errorf("%w: execution principal resolver is unavailable", apperrors.ErrUnsupportedOperation)
		}
		tokenID, _ := run.Metadata["executionTokenId"].(string)
		actor, err := s.executionPrincipals.CurrentExecutionPrincipal(ctx, batch.CreatedBy, tokenID)
		if err != nil {
			return node, err
		}
		canceled, err := s.CancelVMDeployment(ctx, actor, dep.ID, domaindelivery.VMCancelInput{Reason: strings.TrimSpace(run.StopSummary)})
		if err != nil {
			return node, err
		}
		return projectVMDeploymentNode(node, canceled), nil
	}
	repo, err := s.channelPublicationRepo()
	if err != nil {
		return node, err
	}
	pubID := firstNonEmpty(node.ChannelPublicationID, capability.ResourceID("channel_publication"))
	pub, err := repo.GetChannelPublication(ctx, pubID)
	if errors.Is(err, apperrors.ErrNotFound) {
		node.Status, node.Summary = "canceled", "channel publication stopped before dispatch"
		return node, nil
	}
	if err != nil {
		return node, err
	}
	node.ChannelPublicationID = pub.ID
	if pub.ExecutionStatus == domaindelivery.ChannelExecutionRunning {
		node.Status, node.Summary = "canceling", "waiting for in-flight channel publication to finish"
		return node, nil
	}
	node.Status, node.Summary = "canceled", "channel delivery stage stopped"
	return node, nil
}
