package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"

	cr "github.com/opensoha/soha/contracts/resource"
	appaccess "github.com/opensoha/soha/internal/application/access"
	da "github.com/opensoha/soha/internal/domain/access"
	dc "github.com/opensoha/soha/internal/domain/catalog"
	di "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type targetOwnershipTransitionKey struct{}

func WithAuthorizedTargetOwnershipTransition(ctx context.Context, targetID string) context.Context {
	return context.WithValue(ctx, targetOwnershipTransitionKey{}, targetID)
}

func (s *Service) UpdateAuthorizedTargetOwnership(ctx context.Context, principal di.Principal, bindingID string, expectedUpdatedAt time.Time, next dc.ReleaseTargetInput) (dc.ApplicationEnvironment, error) {
	if targetID, ok := ctx.Value(targetOwnershipTransitionKey{}).(string); !ok || targetID == "" || targetID != next.ID {
		return dc.ApplicationEnvironment{}, apperrors.ErrAccessDenied
	}
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update")); err != nil {
		return dc.ApplicationEnvironment{}, err
	}
	current, err := s.repo.GetApplicationEnvironment(ctx, bindingID)
	if err != nil {
		return dc.ApplicationEnvironment{}, normalizeRepoError(err)
	}
	if err := s.authorizeApplicationEnvironment(ctx, principal, da.ActionUpdate, current); err != nil {
		return dc.ApplicationEnvironment{}, err
	}
	if !expectedUpdatedAt.Equal(current.UpdatedAt) {
		return dc.ApplicationEnvironment{}, fmt.Errorf("%w: application environment changed; reload before saving", apperrors.ErrConflict)
	}
	input, err := targetOwnershipUpdateInput(current, next)
	if err != nil {
		return dc.ApplicationEnvironment{}, err
	}
	item, err := s.repo.UpdateApplicationEnvironment(ctx, bindingID, input)
	return item, normalizeRepoError(err)
}

func targetOwnershipUpdateInput(current dc.ApplicationEnvironment, next dc.ReleaseTargetInput) (dc.ApplicationEnvironmentInput, error) {
	input := dc.ApplicationEnvironmentInput{
		ID: current.ID, ApplicationID: current.ApplicationID, EnvironmentID: current.EnvironmentID,
		Alias: current.Alias, ClusterID: current.ClusterID, Namespace: current.Namespace, RegistryID: current.RegistryID,
		StrategyProfileID: current.StrategyProfileID, PromotionPolicyID: current.PromotionPolicyID, ArtifactPolicyID: current.ArtifactPolicyID,
		WorkflowTemplateID: current.WorkflowTemplateID, WorkflowTemplateVersion: current.WorkflowTemplateVersion,
		BuildPolicy: current.BuildPolicy, ReleasePolicy: current.ReleasePolicy, ResourceSelector: current.ResourceSelector,
		ExpectedUpdatedAt: &current.UpdatedAt, Targets: make([]dc.ReleaseTargetInput, 0, len(current.Targets)),
	}
	found := false
	for _, previous := range current.Targets {
		target := previous.Input()
		if target.ID == next.ID {
			if err := validateTargetOwnershipTransition(target, next); err != nil {
				return dc.ApplicationEnvironmentInput{}, err
			}
			target = next
			found = true
		}
		input.Targets = append(input.Targets, target)
	}
	if !found {
		return dc.ApplicationEnvironmentInput{}, apperrors.ErrNotFound
	}
	return input, validateRelationTargets(input.Targets)
}

func validateTargetOwnershipTransition(previous, next dc.ReleaseTargetInput) error {
	if previous.Metadata["importSource"] != "kubernetes" {
		return fmt.Errorf("%w: ownership transitions require a Kubernetes import", apperrors.ErrConflict)
	}
	mode := metadataString(next.Metadata, "ownershipMode")
	if next.Enabled != (mode == "managed") || mode != "managed" && mode != "observe_only" {
		return fmt.Errorf("%w: target activation must match ownership mode", apperrors.ErrInvalidArgument)
	}
	previous.Enabled, previous.ExecutorKind, previous.ConfigRef = next.Enabled, next.ExecutorKind, next.ConfigRef
	for _, key := range []string{"ownershipMode", "rootCRGeneration"} {
		if value, ok := next.Metadata[key]; ok {
			previous.Metadata[key] = value
		} else {
			delete(previous.Metadata, key)
		}
	}
	if !reflect.DeepEqual(previous, next) {
		return fmt.Errorf("%w: ownership transition cannot modify target identity or unrelated configuration", apperrors.ErrConflict)
	}
	return nil
}

func validateRelationTargets(targets []dc.ReleaseTargetInput) error {
	for _, target := range targets {
		if target.Metadata["importSource"] == "kubernetes" && target.WorkloadKind == "CustomResource" && target.ExecutorKind == "manifest_ssa" {
			if target.Metadata["ownershipMode"] != "managed" || target.ConfigRef == "" {
				return fmt.Errorf("%w: root CR publication requires explicit managed ownership and Manifest binding", apperrors.ErrInvalidArgument)
			}
		}
		value, exists := target.Metadata["resourceRelations"]
		if !exists {
			continue
		}
		invalid := fmt.Errorf("%w: relation rules require a valid imported target and matching root UID", apperrors.ErrInvalidArgument)
		if target.Metadata["importSource"] != "kubernetes" {
			return invalid
		}
		data, err := json.Marshal(value)
		if err != nil || len(data) > 16<<10 {
			return invalid
		}
		var config cr.RelationConfig
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&config) != nil || decoder.Decode(new(any)) != io.EOF || cr.ValidateRelationConfig(config) != nil {
			return invalid
		}
		var source struct {
			Resource struct {
				UID string `json:"uid"`
			} `json:"resource"`
		}
		if json.Unmarshal([]byte(metadataString(target.Metadata, "resourceSource")), &source) != nil || source.Resource.UID != config.RootUID {
			return invalid
		}
	}
	return nil
}

// A binding update replaces targets as a set. Always fence this replacement
// when either the stored or submitted binding contains relation rules.
func validateRelationRuleRevision(input dc.ApplicationEnvironmentInput, current dc.ApplicationEnvironment) error {
	if err := validateImportedRootIdentity(input, current); err != nil {
		return err
	}
	if input.ExpectedUpdatedAt != nil {
		return nil
	}
	for _, target := range current.Targets {
		if _, present := target.Metadata["resourceRelations"]; present || target.Metadata["importSource"] == "kubernetes" && target.WorkloadKind == "CustomResource" {
			return fmt.Errorf("%w: updating a binding with relation rules requires expectedUpdatedAt", apperrors.ErrInvalidArgument)
		}
	}
	for _, target := range input.Targets {
		if _, present := target.Metadata["resourceRelations"]; present || target.Metadata["importSource"] == "kubernetes" && target.WorkloadKind == "CustomResource" {
			return fmt.Errorf("%w: updating relation rules requires expectedUpdatedAt", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func validateImportedRootIdentity(input dc.ApplicationEnvironmentInput, current dc.ApplicationEnvironment) error {
	imported := make(map[string]dc.ReleaseTarget, len(current.Targets))
	for _, old := range current.Targets {
		if old.Metadata["importSource"] == "kubernetes" {
			imported[old.ID] = old
		}
	}
	for _, next := range input.Targets {
		if old, exists := imported[strings.TrimSpace(next.ID)]; exists {
			if changesImportedTarget(old, next) {
				return fmt.Errorf("%w: imported target identity and ownership are immutable through a binding update", apperrors.ErrConflict)
			}
		} else if next.Metadata["importSource"] == "kubernetes" && next.Metadata["ownershipMode"] == "managed" {
			return fmt.Errorf("%w: managed Kubernetes targets require an explicit import or handoff", apperrors.ErrConflict)
		}
	}
	return nil
}

func changesImportedTarget(old dc.ReleaseTarget, next dc.ReleaseTargetInput) bool {
	return next.ClusterID != old.ClusterID || next.Namespace != old.Namespace ||
		next.WorkloadKind != old.WorkloadKind || next.WorkloadName != old.WorkloadName ||
		next.Metadata["importSource"] != "kubernetes" ||
		!reflect.DeepEqual(next.Metadata["resourceSource"], old.Metadata["resourceSource"]) ||
		!reflect.DeepEqual(next.Metadata["ownershipMode"], old.Metadata["ownershipMode"]) ||
		normalizedImportedExecutorKind(next.ExecutorKind) != normalizedImportedExecutorKind(old.ExecutorKind) ||
		old.Metadata["ownershipMode"] == "observe_only" && next.Enabled && !old.Enabled ||
		old.WorkloadKind == "CustomResource" && changesImportedRootConfiguration(old, next)
}

func normalizedImportedExecutorKind(kind string) string {
	trimmed := strings.TrimSpace(kind)
	if trimmed == "" {
		return "k8s_job_runner"
	}
	return trimmed
}

func changesImportedRootConfiguration(old dc.ReleaseTarget, next dc.ReleaseTargetInput) bool {
	return next.ConfigRef != old.ConfigRef || !reflect.DeepEqual(next.Metadata["rootCRGeneration"], old.Metadata["rootCRGeneration"])
}
