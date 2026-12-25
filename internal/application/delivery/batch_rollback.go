package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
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
	taskID := firstNonEmpty(node.ExecutionTaskID, capability.ResourceID("task"))
	task, err := s.repository.GetExecutionTask(ctx, taskID)
	if err == nil {
		return projectBatchTask(node, task), nil
	}
	if !errors.Is(err, apperrors.ErrNotFound) {
		return node, err
	}
	rollbackSnap := *snapshot.FrozenHelm
	rollbackSnap.RollbackRevision = rollbackSnap.ExpectedRevision
	rollbackSnap.Operation = sohaapi.HelmDeliverySnapshotOperationRollback
	prepared, err := s.historicalHelmPreparation(ctx, principal, rollbackSnap)
	if err != nil {
		node.Status, node.Summary = "skipped", err.Error()
		return node, nil
	}
	rollbackPlanID := capability.ResourceID("helm_rollback_plan")
	prepared.Payload.Snapshot.DeliveryPlanID = rollbackPlanID
	prepared.Payload.Snapshot.Operation = sohaapi.HelmDeliverySnapshotOperationRollback
	plan, err := s.repository.GetDeliveryPlan(ctx, rollbackPlanID)
	if errors.Is(err, apperrors.ErrNotFound) {
		encoded, marshalErr := json.Marshal(map[string]helmPreparation{prepared.Payload.Snapshot.TargetID: prepared})
		if marshalErr != nil {
			return node, marshalErr
		}
		ciphertext, encryptErr := secretcrypto.EncryptStringWithKeyring(s.helm.Keys, string(encoded))
		if encryptErr != nil {
			return node, encryptErr
		}
		plan, err = s.createPlanWithServiceReferenceImpact(ctx, principal, domaindelivery.DeliveryPlanInput{
			ID:                       rollbackPlanID,
			Source:                   "delivery_batch_rollback",
			ApplicationID:            prepared.Payload.Snapshot.ApplicationID,
			ApplicationEnvironmentID: prepared.Payload.Snapshot.ApplicationEnvironmentID,
			Action:                   domaindelivery.ApplicationDeliveryActionDeploy,
			TargetIDs:                []string{prepared.Payload.Snapshot.TargetID},
			ReleaseBundleID:          prepared.Payload.Snapshot.ReleaseBundleID,
			HelmSnapshots:            []sohaapi.HelmDeliverySnapshot{prepared.Payload.Snapshot},
			HelmPreparedCiphertext:   ciphertext,
			RequiresApproval:         false,
		})
		if err != nil {
			return node, err
		}
	} else if err != nil {
		return node, err
	}
	if plan.Status != domaindelivery.DeliveryPlanStatusConfirmed {
		now := time.Now().UTC()
		plan.Status = domaindelivery.DeliveryPlanStatusConfirmed
		plan.ConfirmedAt = &now
		plan.UpdatedAt = now
		if plan, err = s.repository.UpdateDeliveryPlan(ctx, plan); err != nil {
			return node, err
		}
	}
	node.DeliveryPlanID = plan.ID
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
	taskID := firstNonEmpty(node.ExecutionTaskID, capability.ResourceID("task"))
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
		if pErr != nil {
			if errors.Is(pErr, apperrors.ErrNotFound) {
				continue
			}
			return node, pErr
		}
		if len(priorPlan.ManifestSnapshots) == 0 {
			continue
		}
		for _, candidate := range priorPlan.ManifestSnapshots {
			if candidate.TargetID == snapshot.Target.ReleaseTargetID {
				var appliedTask domaindelivery.ExecutionTask
				var applyErr error
				if rollbacker, ok := s.manifestDelivery.(interface {
					ApplyDeliveryRollback(context.Context, domainidentity.Principal, domainmanifest.DeliverySnapshot) (domainmanifest.Deployment, domaindelivery.ExecutionTask, error)
				}); ok {
					_, appliedTask, applyErr = rollbacker.ApplyDeliveryRollback(ctx, principal, candidate)
				} else {
					_, appliedTask, applyErr = s.manifestDelivery.ApplyDeliverySnapshot(ctx, principal, candidate)
				}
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
	bestPlan, bestSnap, err := s.findBatchDockerRollbackPlan(ctx, reader, snapshot.Target, deployNode.DeliveryPlanID)
	if err != nil {
		return node, err
	}
	if bestPlan.ID == "" {
		node.Status, node.Summary = "skipped", "no prior confirmed Docker deployment available for rollback"
		return node, nil
	}
	capability, _ := domainworkflow.NodeExecutionFrom(ctx)
	rollbackKey := capability.ResourceID("docker_rollback")
	var operation domaindocker.Operation
	var opErr error
	found := false
	if node.DockerOperationID != "" {
		operation, opErr = s.docker.GetOperation(ctx, principal, node.DockerOperationID)
		if opErr == nil {
			found = true
		} else if !errors.Is(opErr, apperrors.ErrNotFound) {
			return node, opErr
		}
	}
	if !found {
		rollbacker, ok := s.docker.(dockerDeliveryRollbacker)
		if !ok {
			node.Status, node.Summary = "skipped", "Docker rollback capability unavailable"
			return node, nil
		}
		operation, opErr = rollbacker.QueueDeliveryRollback(ctx, principal, bestSnap, bestPlan.DockerPrepared[bestSnap.TargetID], "automatic rollback after delivery failure", rollbackKey)
		if opErr != nil {
			return node, opErr
		}
	}
	node.DeliveryPlanID = bestPlan.ID
	return projectDockerOperation(node, operation), nil
}

func (s *Service) findBatchDockerRollbackPlan(ctx context.Context, reader channelDeliveryPlanReader, target domainworkflow.DeliveryTargetInput, excludePlanID string) (domaindelivery.DeliveryPlan, sohaapi.DockerDeliverySnapshot, error) {
	bundles, err := s.repository.ListReleaseBundles(ctx, domaindelivery.ReleaseBundleFilter{
		ApplicationID: target.ApplicationID,
		Limit:         50,
	})
	if err != nil {
		return domaindelivery.DeliveryPlan{}, sohaapi.DockerDeliverySnapshot{}, err
	}
	var bestPlan domaindelivery.DeliveryPlan
	var bestSnap sohaapi.DockerDeliverySnapshot
	var bestTime time.Time
	for _, bundle := range bundles {
		plans, pErr := reader.ListDeliveryPlansByBundle(ctx, bundle.ID)
		if pErr != nil {
			return domaindelivery.DeliveryPlan{}, sohaapi.DockerDeliverySnapshot{}, pErr
		}
		for _, plan := range plans {
			if plan.ID == excludePlanID || plan.Status != domaindelivery.DeliveryPlanStatusConfirmed || plan.ApplicationEnvironmentID != target.ApplicationEnvironmentID {
				continue
			}
			for _, candidate := range plan.DockerSnapshots {
				if candidate.TargetID != target.ReleaseTargetID || plan.DockerPrepared[candidate.TargetID] == "" {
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
	return bestPlan, bestSnap, nil
}
