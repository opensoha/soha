package delivery

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (s *Service) executeBatchRollback(
	ctx context.Context,
	principal domainidentity.Principal,
	run domainworkflow.Run,
	snapshot domainworkflow.DeliveryTargetSnapshot,
	node domainworkflow.NodeRun,
) (domainworkflow.NodeRun, error) {
	deployNode := batchStageNode(run, node.TargetID, "deploy")
	if deployNode.NodeID == "" {
		deployNode = batchStageNode(run, node.TargetID, "publish")
	}
	if snapshot.FrozenReleaseTarget != nil {
		switch snapshot.FrozenReleaseTarget.ExecutorKind {
		case vmPackageExecutor:
			return s.executeBatchVMRollback(ctx, principal, deployNode, node)
		case artifactPublishExecutor:
			return s.executeBatchChannelRollback(ctx, principal, deployNode, node)
		}
	}
	if snapshot.FrozenDocker != nil {
		return s.executeBatchDockerRollback(ctx, principal, snapshot, deployNode, node)
	}
	if snapshot.FrozenHelm != nil {
		return s.executeBatchHelmRollback(ctx, principal, snapshot, node)
	}
	if snapshot.FrozenManifest != nil {
		return s.executeBatchManifestRollback(ctx, principal, snapshot, deployNode, node)
	}
	node.Status, node.Summary = "skipped", "rollback is not applicable for this target type"
	return node, nil
}

func (s *Service) executeBatchVMRollback(ctx context.Context, principal domainidentity.Principal, deployNode, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	repo, err := s.vmDeploymentRepo()
	if err != nil {
		return node, err
	}
	capability, _ := domainworkflow.NodeExecutionFrom(ctx)
	rollbackID := firstNonEmpty(node.VMDeploymentID, capability.ResourceID("vm_rollback"))
	existing, err := repo.GetVMDeployment(ctx, rollbackID)
	if err == nil {
		if existing.Status == domaindelivery.VMDeployStatusQueued || existing.Status == domaindelivery.VMDeployStatusRunning {
			if progressed, pErr := s.progressVMDeployment(ctx, repo, rollbackID, &principal, true); pErr == nil {
				existing = progressed
			} else {
				return node, pErr
			}
		} else {
			existing.Hosts, err = repo.ListVMHostExecutions(ctx, existing.ID)
			if err != nil {
				return node, err
			}
			existing = projectVMDeployment(existing)
		}
		return projectVMDeploymentNode(node, existing), nil
	}
	if !errors.Is(err, apperrors.ErrNotFound) {
		return node, err
	}
	if deployNode.VMDeploymentID == "" {
		node.Status, node.Summary = "skipped", "no VM deployment found to roll back"
		return node, nil
	}
	source, err := repo.GetVMDeployment(ctx, deployNode.VMDeploymentID)
	if err != nil {
		return node, err
	}
	source.Hosts, err = repo.ListVMHostExecutions(ctx, source.ID)
	if err != nil {
		return node, err
	}
	switched := slices.DeleteFunc(slices.Clone(source.Hosts), func(h domaindelivery.VMHostExecution) bool {
		return h.TargetEffectiveStatus != domaindelivery.VMEffectiveSwitched
	})
	if len(switched) == 0 {
		node.Status, node.Summary = "completed", "no VM hosts switched; rollback not required"
		return node, nil
	}
	ids := make([]string, 0, len(switched))
	for _, h := range switched {
		ids = append(ids, h.VMID)
	}
	bundleID, artifactPath, err := previousVMBundle(ctx, repo, source, switched)
	if err != nil {
		node.Status, node.Summary = "skipped", err.Error()
		return node, nil
	}
	expectedDigest, _ := domaindelivery.NormalizeSHA256Digest(switched[0].PreviousReleaseDigest)
	deployInput := vmRecoveryInput(source, bundleID, ids)
	deployInput.ArtifactFilePath = artifactPath
	rollbackDep, err := s.createVMDeployment(ctx, principal, deployInput, vmDeploymentIntent{
		Action:                 domaindelivery.VMActionRollback,
		RequestedID:            rollbackID,
		Source:                 &source,
		Reason:                 "automatic rollback after delivery failure",
		ExpectedArtifactDigest: expectedDigest,
	})
	if err != nil {
		return node, err
	}
	return projectVMDeploymentNode(node, rollbackDep), nil
}

func (s *Service) executeBatchChannelRollback(ctx context.Context, principal domainidentity.Principal, deployNode, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	if deployNode.ChannelPublicationID == "" {
		node.Status, node.Summary = "skipped", "no channel publication found to withdraw"
		return node, nil
	}
	repo, err := s.channelPublicationRepo()
	if err != nil {
		return node, err
	}
	pub, err := repo.GetChannelPublication(ctx, deployNode.ChannelPublicationID)
	if errors.Is(err, apperrors.ErrNotFound) {
		node.Status, node.Summary = "skipped", "channel publication no longer exists"
		return node, nil
	}
	if err != nil {
		return node, err
	}
	node.ChannelPublicationID = pub.ID
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectiveWithdrawn {
		node.Status, node.Summary = "completed", "channel publication already withdrawn"
		return node, nil
	}
	if pub.ExecutionStatus == domaindelivery.ChannelExecutionRunning {
		node.Status, node.Summary = "waiting_execution", "waiting for in-flight channel publication before withdrawal"
		return node, nil
	}
	withdrawn, err := s.WithdrawChannelPublication(ctx, principal, pub.ID, domaindelivery.ChannelWithdrawInput{
		Reason: "automatic rollback after delivery failure",
	})
	if err != nil {
		return node, err
	}
	node.ChannelPublicationID = withdrawn.ID
	node.Status, node.Summary = "completed", "channel publication withdrawn during rollback"
	return node, nil
}

func (s *Service) executeBatchHelmRollback(ctx context.Context, principal domainidentity.Principal, snapshot domainworkflow.DeliveryTargetSnapshot, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	if s.helm.Runtime == nil || snapshot.FrozenHelm == nil || snapshot.FrozenHelm.ExpectedRevision <= 0 {
		node.Status, node.Summary = "skipped", "no prior Helm revision available for rollback"
		return node, nil
	}
	capability, _ := domainworkflow.NodeExecutionFrom(ctx)
	taskID := capability.ResourceID("task")
	task, err := s.repository.GetExecutionTask(ctx, taskID)
	if err == nil {
		return projectBatchTask(node, task), nil
	}
	if !errors.Is(err, apperrors.ErrNotFound) {
		return node, err
	}
	rollbackSnap := *snapshot.FrozenHelm
	rollbackSnap.RollbackRevision = rollbackSnap.ExpectedRevision
	prepared, err := s.historicalHelmPreparation(ctx, principal, rollbackSnap)
	if err != nil {
		node.Status, node.Summary = "skipped", err.Error()
		return node, nil
	}
	task, err = s.queueHelmTask(ctx, principal, prepared.Payload.Snapshot, sohaapi.Apply, 0)
	if err != nil {
		return node, err
	}
	return projectBatchTask(node, task), nil
}

func (s *Service) executeBatchManifestRollback(ctx context.Context, principal domainidentity.Principal, snapshot domainworkflow.DeliveryTargetSnapshot, deployNode, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	if s.manifestDelivery == nil {
		node.Status, node.Summary = "skipped", "manifest runtime unavailable for rollback"
		return node, nil
	}
	capability, _ := domainworkflow.NodeExecutionFrom(ctx)
	taskID := capability.ResourceID("task")
	task, err := s.repository.GetExecutionTask(ctx, taskID)
	if err == nil {
		return projectBatchTask(node, task), nil
	}
	if !errors.Is(err, apperrors.ErrNotFound) {
		return node, err
	}
	tasks, err := s.repository.ListExecutionTasks(ctx, domaindelivery.ExecutionTaskFilter{
		ApplicationID:            snapshot.Target.ApplicationID,
		ApplicationEnvironmentID: snapshot.Target.ApplicationEnvironmentID,
		TaskKinds:                []string{"manifest_apply"},
		Status:                   "completed",
		Limit:                    100,
	})
	if err != nil {
		return node, err
	}
	for _, priorTask := range tasks {
		priorPlanID := metadataString(priorTask.Payload, "deliveryPlanId")
		if priorPlanID == "" || priorPlanID == deployNode.DeliveryPlanID {
			continue
		}
		priorPlan, pErr := s.repository.GetDeliveryPlan(ctx, priorPlanID)
		if pErr != nil || len(priorPlan.ManifestSnapshots) == 0 {
			continue
		}
		for _, candidate := range priorPlan.ManifestSnapshots {
			if candidate.TargetID == snapshot.Target.ReleaseTargetID {
				_, appliedTask, applyErr := s.manifestDelivery.ApplyDeliverySnapshot(ctx, principal, candidate)
				if applyErr != nil {
					return node, applyErr
				}
				return projectBatchTask(node, appliedTask), nil
			}
		}
	}
	node.Status, node.Summary = "skipped", "no prior completed manifest deployment available for rollback"
	return node, nil
}

func (s *Service) executeBatchDockerRollback(ctx context.Context, principal domainidentity.Principal, snapshot domainworkflow.DeliveryTargetSnapshot, deployNode, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	if s.docker == nil {
		node.Status, node.Summary = "skipped", "Docker runtime unavailable for rollback"
		return node, nil
	}
	reader, ok := s.repository.(channelDeliveryPlanReader)
	if !ok {
		node.Status, node.Summary = "skipped", "delivery plan history unavailable for Docker rollback"
		return node, nil
	}
	bundles, err := s.repository.ListReleaseBundles(ctx, domaindelivery.ReleaseBundleFilter{
		ApplicationID: snapshot.Target.ApplicationID,
		Limit:         50,
	})
	if err != nil {
		return node, err
	}
	var bestPlan domaindelivery.DeliveryPlan
	var bestSnap sohaapi.DockerDeliverySnapshot
	var bestTime time.Time
	for _, bundle := range bundles {
		plans, pErr := reader.ListDeliveryPlansByBundle(ctx, bundle.ID)
		if pErr != nil {
			continue
		}
		for _, plan := range plans {
			if plan.ID == deployNode.DeliveryPlanID || plan.Status != domaindelivery.DeliveryPlanStatusConfirmed || plan.ApplicationEnvironmentID != snapshot.Target.ApplicationEnvironmentID {
				continue
			}
			for _, candidate := range plan.DockerSnapshots {
				if candidate.TargetID != snapshot.Target.ReleaseTargetID || plan.DockerPrepared[candidate.TargetID] == "" {
					continue
				}
				at := plan.UpdatedAt
				if plan.ConfirmedAt != nil {
					at = *plan.ConfirmedAt
				}
				if bestPlan.ID == "" || at.After(bestTime) {
					bestPlan, bestSnap, bestTime = plan, candidate, at
				}
			}
		}
	}
	if bestPlan.ID == "" {
		node.Status, node.Summary = "skipped", "no prior confirmed Docker deployment available for rollback"
		return node, nil
	}
	capability, _ := domainworkflow.NodeExecutionFrom(ctx)
	rollbackOpID := uuid.NewSHA1(uuid.NameSpaceURL, []byte(capability.ResourceID("docker_rollback"))).String()
	rollbackSnap := bestSnap
	rollbackSnap.DeployOperationID = rollbackOpID
	operation, err := s.docker.GetOperation(ctx, principal, rollbackOpID)
	if errors.Is(err, apperrors.ErrNotFound) {
		operation, err = s.docker.QueueDeliveryProject(ctx, principal, rollbackSnap, bestPlan.DockerPrepared[bestSnap.TargetID], "delivery_deploy")
	}
	if err != nil {
		return node, err
	}
	return projectDockerOperation(node, operation), nil
}
