package catalog

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func validateVMTargets(targets []domaincatalog.ReleaseTargetInput) error {
	for i := range targets {
		target := &targets[i]
		cfg := target.VM
		if cfg == nil && strings.TrimSpace(target.ExecutorKind) != "vm_package" && strings.TrimSpace(target.TargetKind) != "vm_host" {
			continue
		}
		if cfg == nil || target.Docker != nil || target.Helm != nil || target.ArtifactPublish != nil ||
			target.ExecutorKind != "vm_package" || target.TargetKind != "vm_host" || target.ClusterID != "" || target.Namespace != "" {
			return fmt.Errorf("%w: VM targets require vm configuration and no Docker, Helm, artifact publication, or Kubernetes fields", apperrors.ErrInvalidArgument)
		}
		if err := domaindelivery.ValidateVMDeliveryConfiguration(cfg); err != nil {
			return err
		}
		if cfg.KeepReleases == 0 {
			cfg.KeepReleases = 5
		}
		target.WorkloadKind = firstNonEmpty(target.WorkloadKind, "VirtualMachineGroup")
		target.WorkloadName = firstNonEmpty(target.WorkloadName, cfg.VMIDs[0])
		cfg.CommandRevision = max(cfg.CommandRevision, 1)
	}
	return nil
}

type vmTargetKey struct {
	id, serviceID, workloadName string
}

func vmCommandTargetKey(id, serviceID, workloadName string) vmTargetKey {
	if id = strings.TrimSpace(id); id != "" {
		return vmTargetKey{id: id}
	}
	return vmTargetKey{serviceID: serviceID, workloadName: strings.TrimSpace(workloadName)}
}

func enforceVMCommandEditPermissions(ctx context.Context, permissions *appaccess.PermissionResolver, principal domainidentity.Principal, previous []domaincatalog.ReleaseTarget, next []domaincatalog.ReleaseTargetInput) error {
	stored := make(map[vmTargetKey]*sohaapi.VMDeliveryConfiguration, len(previous))
	for _, target := range previous {
		stored[vmCommandTargetKey(target.ID, target.ResolvedServiceID(), target.WorkloadName)] = target.VM
	}
	for i := range next {
		target := &next[i]
		if target.VM == nil {
			continue
		}
		prev := stored[vmCommandTargetKey(target.ID, target.ResolvedServiceID(), target.WorkloadName)]
		if !domaindelivery.VMCommandsChanged(prev, target.VM) {
			if prev != nil && prev.CommandRevision >= 1 {
				target.VM.CommandRevision = prev.CommandRevision
			}
			continue
		}
		if err := appaccess.AuthorizeRuntimePermission(ctx, permissions, principal, appaccess.PermVirtualizationVMAccessUpdate); err != nil {
			return err
		}
		target.VM.CommandRevision = 1
		if prev != nil && prev.CommandRevision >= 1 {
			if prev.CommandRevision == math.MaxInt {
				return fmt.Errorf("%w: VM command revision limit reached", apperrors.ErrConflict)
			}
			target.VM.CommandRevision = prev.CommandRevision + 1
		}
	}
	return nil
}

func preserveVMTargetsForValidation(validation *domaincatalog.ApplicationEnvironmentInput, current domaincatalog.ApplicationEnvironment) {
	for i, target := range current.Targets {
		if target.VM != nil {
			cfg := *target.VM
			cfg.VMIDs = slices.Clone(cfg.VMIDs)
			if cfg.HealthCheck != nil {
				check := *cfg.HealthCheck
				cfg.HealthCheck = &check
			}
			validation.Targets[i].VM = &cfg
		}
	}
}

func fenceVMTargetUpdates(input *domaincatalog.ApplicationEnvironmentInput, current domaincatalog.ApplicationEnvironment) {
	if input.ExpectedUpdatedAt == nil && slices.ContainsFunc(input.Targets, func(target domaincatalog.ReleaseTargetInput) bool {
		return target.VM != nil
	}) {
		// Apply the command check against the same binding version the repository updates.
		input.ExpectedUpdatedAt = &current.UpdatedAt
	}
}
