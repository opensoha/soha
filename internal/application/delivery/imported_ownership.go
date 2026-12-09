package delivery

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appcatalog "github.com/opensoha/soha/internal/application/catalog"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type targetOwnershipWriter interface {
	UpdateAuthorizedTargetOwnership(context.Context, domainidentity.Principal, string, time.Time, domaincatalog.ReleaseTargetInput) (domaincatalog.ApplicationEnvironment, error)
}

type rootCRUpdateAuthorizer interface {
	AuthorizeRootCRUpdate(context.Context, domainidentity.Principal, domainresource.ResourceSourceSnapshot) error
}

func (s *Service) UpdateApplicationEnvironmentTargetOwnership(ctx context.Context, principal domainidentity.Principal, bindingID, targetID string, req sohaapi.ApplicationEnvironmentTargetOwnershipRequest) (domaincatalog.ApplicationEnvironment, error) {
	if !req.OwnershipMode.Valid() {
		return domaincatalog.ApplicationEnvironment{}, fmt.Errorf("%w: ownershipMode must be managed or observe_only", apperrors.ErrInvalidArgument)
	}
	permission := appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update")
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permission); err != nil {
		return domaincatalog.ApplicationEnvironment{}, err
	}
	writer, ok := s.catalog.(targetOwnershipWriter)
	if !ok {
		return domaincatalog.ApplicationEnvironment{}, apperrors.ErrUnsupportedOperation
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, bindingID)
	if err != nil {
		return domaincatalog.ApplicationEnvironment{}, err
	}
	if req.ExpectedUpdatedAt != nil && !req.ExpectedUpdatedAt.Equal(binding.UpdatedAt) {
		return domaincatalog.ApplicationEnvironment{}, fmt.Errorf("%w: application environment changed; reload before saving", apperrors.ErrConflict)
	}
	index := slices.IndexFunc(binding.Targets, func(target domaincatalog.ReleaseTarget) bool { return target.ID == targetID })
	if index < 0 {
		return domaincatalog.ApplicationEnvironment{}, apperrors.ErrNotFound
	}
	target := binding.Targets[index]
	next, err := s.prepareImportedTargetOwnership(ctx, principal, target, req)
	if err != nil {
		return domaincatalog.ApplicationEnvironment{}, err
	}
	updated, err := writer.UpdateAuthorizedTargetOwnership(appcatalog.WithAuthorizedTargetOwnershipTransition(ctx, targetID), principal, binding.ID, binding.UpdatedAt, next)
	if err != nil {
		return domaincatalog.ApplicationEnvironment{}, err
	}
	s.recordServiceImport(ctx, principal, target.ClusterID, target.Namespace, binding.ID, "application_environment.target.ownership.update", "updated imported target ownership", map[string]any{
		"targetId": target.ID, "previousOwnershipMode": target.Metadata["ownershipMode"], "ownershipMode": string(req.OwnershipMode),
	})
	return updated, nil
}

func (s *Service) prepareImportedTargetOwnership(ctx context.Context, principal domainidentity.Principal, target domaincatalog.ReleaseTarget, req sohaapi.ApplicationEnvironmentTargetOwnershipRequest) (domaincatalog.ReleaseTargetInput, error) {
	if metadataString(target.Metadata, "importSource") != "kubernetes" || !supportedImportKind(target.WorkloadKind) {
		return domaincatalog.ReleaseTargetInput{}, fmt.Errorf("%w: ownership requires a Kubernetes import", apperrors.ErrInvalidArgument)
	}
	next := target.Input()
	next.Metadata["ownershipMode"] = string(req.OwnershipMode)
	next.Enabled = req.OwnershipMode == managedOwnershipMode
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if target.WorkloadKind == "CustomResource" {
		err := s.prepareRootCROwnership(ctx, principal, target, req, &next)
		return next, err
	}
	if !next.Enabled {
		return next, s.authorizeNativeImportManagement(ctx, principal, target)
	}
	if req.ExpectedUID == "" || req.ExpectedSpecDigest == "" {
		return next, fmt.Errorf("%w: expectedUid and expectedSpecDigest are required", apperrors.ErrInvalidArgument)
	}
	executor, err := managedNativeExecutor(target, req.ExecutorKind)
	if err != nil {
		return next, err
	}
	if err := s.ValidateManagedImportHandoff(ctx, principal, target, req.ExpectedUID, req.ExpectedSpecDigest); err != nil {
		return next, err
	}
	next.ExecutorKind = executor
	if ref := strings.TrimSpace(req.ConfigRef); ref != "" {
		next.ConfigRef = ref
	}
	return next, nil
}

func managedNativeExecutor(target domaincatalog.ReleaseTarget, requested string) (string, error) {
	switch {
	case requested == "manifest_ssa", requested == "k8s_job_runner" && target.WorkloadKind == "Deployment":
		return requested, nil
	case requested != "":
		return "", fmt.Errorf("%w: unsupported executorKind for %s", apperrors.ErrInvalidArgument, target.WorkloadKind)
	case target.ExecutorKind == "manifest_ssa" || target.WorkloadKind != "Deployment":
		return "manifest_ssa", nil
	default:
		return "k8s_job_runner", nil
	}
}

func (s *Service) prepareRootCROwnership(ctx context.Context, principal domainidentity.Principal, target domaincatalog.ReleaseTarget, req sohaapi.ApplicationEnvironmentTargetOwnershipRequest, next *domaincatalog.ReleaseTargetInput) error {
	stored, err := importedTargetSource(target)
	if err != nil {
		return err
	}
	reader, err := s.importSourceReader()
	if err != nil {
		return err
	}
	authorizer, ok := reader.(rootCRUpdateAuthorizer)
	if !ok {
		return fmt.Errorf("%w: root CR update authorization is unavailable", apperrors.ErrUnsupportedOperation)
	}
	if !next.Enabled {
		next.ExecutorKind, next.ConfigRef = "observe_only", ""
		return authorizer.AuthorizeRootCRUpdate(ctx, principal, stored)
	}
	if err := s.validateManagedRootCRHandoff(ctx, principal, target, stored, req, authorizer); err != nil {
		return err
	}
	next.ExecutorKind, next.ConfigRef = "manifest_ssa", strings.TrimSpace(req.ConfigRef)
	next.Metadata["rootCRGeneration"] = req.RootCRGeneration
	return nil
}

func (s *Service) validateManagedRootCRHandoff(ctx context.Context, principal domainidentity.Principal, target domaincatalog.ReleaseTarget, stored domainresource.ResourceSourceSnapshot, req sohaapi.ApplicationEnvironmentTargetOwnershipRequest, authorizer rootCRUpdateAuthorizer) error {
	if strings.TrimSpace(req.ConfigRef) == "" || req.RootCRGeneration < 1 || req.ExpectedUID == "" {
		return fmt.Errorf("%w: configRef, rootCRGeneration and expectedUid are required for managed root CRs", apperrors.ErrInvalidArgument)
	}
	if req.ExecutorKind != "" && req.ExecutorKind != "manifest_ssa" {
		return fmt.Errorf("%w: managed root CRs require manifest_ssa", apperrors.ErrInvalidArgument)
	}
	if req.ExpectedUID != stored.Resource.UID {
		return fmt.Errorf("%w: linked root CR identity changed", apperrors.ErrConflict)
	}
	current, err := s.readLinkedImportSource(ctx, principal, target, stored)
	if err != nil {
		return err
	}
	if current.Generation != req.RootCRGeneration || req.ExpectedSpecDigest != "" && current.SpecDigest != req.ExpectedSpecDigest {
		return fmt.Errorf("%w: root CR configuration changed; review it again", apperrors.ErrConflict)
	}
	if err := validateUnownedImport(current); err != nil {
		return err
	}
	return authorizer.AuthorizeRootCRUpdate(ctx, principal, current)
}
