package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	cr "github.com/opensoha/soha/contracts/resource"
	dc "github.com/opensoha/soha/internal/domain/catalog"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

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
		old.ExecutorKind == "observe_only" && strings.TrimSpace(next.ExecutorKind) != "observe_only"
}
