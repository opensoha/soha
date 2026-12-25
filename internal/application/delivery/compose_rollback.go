package delivery

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type dockerDeliveryRollbacker interface {
	QueueDeliveryRollback(context.Context, domainidentity.Principal, sohaapi.DockerDeliverySnapshot, string, string, string) (domaindocker.Operation, error)
}

type composeRevisionRecord struct {
	plan     domaindelivery.DeliveryPlan
	snapshot sohaapi.DockerDeliverySnapshot
	bundle   domaindelivery.ReleaseBundle
	at       time.Time
}

func (s *Service) ListServiceComposeRevisions(ctx context.Context, principal domainidentity.Principal, applicationID, applicationEnvironmentID, serviceID string) ([]sohaapi.ComposeDeliveryRevision, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationEnvView); err != nil {
		return nil, err
	}
	applicationID = strings.TrimSpace(applicationID)
	applicationEnvironmentID = strings.TrimSpace(applicationEnvironmentID)
	serviceID = strings.TrimSpace(serviceID)
	if applicationID == "" || applicationEnvironmentID == "" || serviceID == "" {
		return nil, apperrors.ErrInvalidArgument
	}
	if err := s.authorizeRuntimeScope(ctx, principal, applicationID, applicationEnvironmentID); err != nil {
		return nil, err
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, applicationEnvironmentID)
	if err != nil {
		return nil, err
	}
	if binding.ApplicationID != applicationID {
		return nil, apperrors.ErrAccessDenied
	}
	target, ok := serviceComposeTarget(binding.Targets, serviceID)
	if !ok {
		return nil, apperrors.ErrNotFound
	}
	records, err := s.listComposeRevisionRecords(ctx, applicationID, applicationEnvironmentID, target.ID)
	if err != nil {
		return nil, err
	}
	items := make([]sohaapi.ComposeDeliveryRevision, 0, len(records))
	for i, rec := range records {
		current := i == 0
		items = append(items, sohaapi.ComposeDeliveryRevision{
			DeliveryPlanID:    rec.plan.ID,
			ReleaseBundleID:   rec.snapshot.ReleaseBundleID,
			BundleVersion:     rec.bundle.Version,
			ProjectDigest:     rec.snapshot.ProjectDigest,
			RenderedDigest:    rec.snapshot.RenderedDigest,
			DeployOperationID: rec.snapshot.DeployOperationID,
			Images:            rec.snapshot.Images,
			ConfigFileDigests: rec.snapshot.ConfigFileDigests,
			CreatedBy:         rec.plan.CreatedBy,
			ConfirmedAt:       rec.at,
			Current:           current,
		})
	}
	return items, nil
}

func (s *Service) RollbackServiceCompose(ctx context.Context, principal domainidentity.Principal, applicationID, applicationEnvironmentID, serviceID string, input sohaapi.ComposeRollbackInput) (sohaapi.ComposeRollbackResult, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleasesTrigger); err != nil {
		return sohaapi.ComposeRollbackResult{}, err
	}
	applicationID = strings.TrimSpace(applicationID)
	applicationEnvironmentID = strings.TrimSpace(applicationEnvironmentID)
	serviceID = strings.TrimSpace(serviceID)
	if applicationID == "" || applicationEnvironmentID == "" || serviceID == "" {
		return sohaapi.ComposeRollbackResult{}, apperrors.ErrInvalidArgument
	}
	if err := s.authorizeRuntimeScope(ctx, principal, applicationID, applicationEnvironmentID); err != nil {
		return sohaapi.ComposeRollbackResult{}, err
	}
	if err := s.authorizeApplicationDeliveryAction(ctx, principal, applicationEnvironmentID, domaindelivery.ApplicationDeliveryActionDeploy); err != nil {
		return sohaapi.ComposeRollbackResult{}, err
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, applicationEnvironmentID)
	if err != nil {
		return sohaapi.ComposeRollbackResult{}, err
	}
	if binding.ApplicationID != applicationID {
		return sohaapi.ComposeRollbackResult{}, apperrors.ErrAccessDenied
	}
	target, ok := serviceComposeTarget(binding.Targets, serviceID)
	if !ok {
		return sohaapi.ComposeRollbackResult{}, apperrors.ErrNotFound
	}
	rollbacker, ok := s.docker.(dockerDeliveryRollbacker)
	if !ok {
		return sohaapi.ComposeRollbackResult{}, apperrors.ErrUnsupportedOperation
	}
	records, err := s.listComposeRevisionRecords(ctx, applicationID, applicationEnvironmentID, target.ID)
	if err != nil {
		return sohaapi.ComposeRollbackResult{}, err
	}
	selected, err := selectComposeRollbackRecord(records, strings.TrimSpace(input.TargetDeliveryPlanID), strings.TrimSpace(input.ReleaseBundleID))
	if err != nil {
		return sohaapi.ComposeRollbackResult{}, err
	}
	ciphertext := selected.plan.DockerPrepared[target.ID]
	if ciphertext == "" {
		return sohaapi.ComposeRollbackResult{}, fmt.Errorf("%w: selected Compose revision has no frozen payload", apperrors.ErrConflict)
	}
	operation, err := rollbacker.QueueDeliveryRollback(ctx, principal, selected.snapshot, ciphertext, input.Reason, input.IdempotencyKey)
	if err != nil {
		return sohaapi.ComposeRollbackResult{}, err
	}
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	s.recordArtifactAction(auditCtx, principal, "delivery.compose.rollback", "DockerProject", selected.snapshot.ProjectID)
	createdAt := time.Now().UTC()
	if !operation.CreatedAt.IsZero() {
		createdAt = operation.CreatedAt
	}
	return sohaapi.ComposeRollbackResult{
		OperationID:          operation.ID,
		Status:               operation.Status,
		HostID:               selected.snapshot.HostID,
		ProjectID:            selected.snapshot.ProjectID,
		TargetID:             selected.snapshot.TargetID,
		SourceDeliveryPlanID: selected.plan.ID,
		ReleaseBundleID:      selected.snapshot.ReleaseBundleID,
		RenderedDigest:       selected.snapshot.RenderedDigest,
		Images:               selected.snapshot.Images,
		ConfigFileDigests:    selected.snapshot.ConfigFileDigests,
		CreatedAt:            createdAt,
	}, nil
}

func (s *Service) listComposeRevisionRecords(ctx context.Context, applicationID, applicationEnvironmentID, targetID string) ([]composeRevisionRecord, error) {
	reader, ok := s.repository.(channelDeliveryPlanReader)
	if !ok {
		return nil, apperrors.ErrUnsupportedOperation
	}
	bundles, err := s.repository.ListReleaseBundles(ctx, domaindelivery.ReleaseBundleFilter{
		ApplicationID: applicationID,
		Limit:         100,
	})
	if err != nil {
		return nil, err
	}
	records := make([]composeRevisionRecord, 0)
	seen := make(map[string]struct{})
	for _, bundle := range bundles {
		plans, pErr := reader.ListDeliveryPlansByBundle(ctx, bundle.ID)
		if pErr != nil {
			return nil, pErr
		}
		for _, plan := range plans {
			if _, dup := seen[plan.ID]; dup {
				continue
			}
			if plan.Status != domaindelivery.DeliveryPlanStatusConfirmed || plan.ApplicationEnvironmentID != applicationEnvironmentID {
				continue
			}
			ciphertext := plan.DockerPrepared[targetID]
			if ciphertext == "" {
				continue
			}
			for _, snapshot := range plan.DockerSnapshots {
				if snapshot.TargetID != targetID {
					continue
				}
				at := plan.UpdatedAt
				if plan.ConfirmedAt != nil {
					at = *plan.ConfirmedAt
				}
				seen[plan.ID] = struct{}{}
				records = append(records, composeRevisionRecord{plan: plan, snapshot: snapshot, bundle: bundle, at: at})
				break
			}
		}
	}
	sort.Slice(records, func(i, j int) bool {
		if !records[i].at.Equal(records[j].at) {
			return records[i].at.After(records[j].at)
		}
		return records[i].plan.ID > records[j].plan.ID
	})
	return records, nil
}

func selectComposeRollbackRecord(records []composeRevisionRecord, targetPlanID, bundleID string) (composeRevisionRecord, error) {
	if targetPlanID != "" {
		for _, rec := range records {
			if rec.plan.ID == targetPlanID {
				if bundleID != "" && rec.snapshot.ReleaseBundleID != bundleID {
					return composeRevisionRecord{}, fmt.Errorf("%w: targetDeliveryPlanId does not match releaseBundleId", apperrors.ErrConflict)
				}
				return rec, nil
			}
		}
		return composeRevisionRecord{}, fmt.Errorf("%w: target Compose delivery revision not found", apperrors.ErrNotFound)
	}
	if bundleID != "" {
		for _, rec := range records {
			if rec.snapshot.ReleaseBundleID == bundleID {
				return rec, nil
			}
		}
		return composeRevisionRecord{}, fmt.Errorf("%w: Compose delivery revision for release bundle not found", apperrors.ErrNotFound)
	}
	if len(records) < 2 {
		return composeRevisionRecord{}, fmt.Errorf("%w: no prior confirmed Compose revision available for rollback", apperrors.ErrConflict)
	}
	return records[1], nil
}
