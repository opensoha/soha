package delivery

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type expectedResourceUIDKey struct{}

func ExpectedReleaseResourceUID(ctx context.Context) string {
	return domainrelease.ExpectedResourceUID(ctx)
}

func isManagedKubernetesImport(target domaincatalog.ReleaseTarget) bool {
	return metadataString(target.Metadata, "importSource") == "kubernetes" && metadataString(target.Metadata, "ownershipMode") == managedOwnershipMode
}

func validateManagedImportPreview(source domainresource.ResourceSourceSnapshot, expectedUID, expectedSpecDigest string) error {
	if expectedUID == "" || expectedSpecDigest == "" || source.Resource.UID != expectedUID || source.SpecDigest != expectedSpecDigest {
		return fmt.Errorf("%w: workload changed since preview; select it again", apperrors.ErrConflict)
	}
	return validateUnownedImport(source)
}

func validateUnownedImport(source domainresource.ResourceSourceSnapshot) error {
	if len(source.Owners) != 0 || source.ExternallyManaged {
		return fmt.Errorf("%w: publish through the owning controller", apperrors.ErrConflict)
	}
	return nil
}

func managedNativeImportSource(target domaincatalog.ReleaseTarget) (domainresource.ResourceSourceSnapshot, error) {
	source, err := importedTargetSource(target)
	if err != nil {
		return source, err
	}
	if !supportedImportKind(target.WorkloadKind) || target.WorkloadKind == "CustomResource" || strings.TrimSpace(source.Resource.APIVersion) == "" || strings.TrimSpace(source.Resource.UID) != source.Resource.UID {
		return source, fmt.Errorf("%w: managed workload requires a stable native resource identity", apperrors.ErrConflict)
	}
	return source, nil
}

func (s *Service) verifyManagedImportTargetLiveIdentity(ctx context.Context, principal domainidentity.Principal, target domaincatalog.ReleaseTarget) (string, error) {
	if !isManagedKubernetesImport(target) {
		return "", nil
	}
	current, err := s.readManagedImportSource(ctx, principal, target)
	if err != nil {
		return "", err
	}
	return current.Resource.UID, validateUnownedImport(current)
}

func (s *Service) ValidateManagedImportHandoff(ctx context.Context, principal domainidentity.Principal, target domaincatalog.ReleaseTarget, expectedUID, expectedSpecDigest string) error {
	if metadataString(target.Metadata, "importSource") != "kubernetes" || metadataString(target.Metadata, "ownershipMode") != observeOnlyOwnershipMode {
		return fmt.Errorf("%w: handoff requires an observe-only Kubernetes target", apperrors.ErrConflict)
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	current, err := s.readManagedImportSource(ctx, principal, target)
	if err != nil {
		return err
	}
	if err := validateManagedImportPreview(current, expectedUID, expectedSpecDigest); err != nil {
		return err
	}
	return s.authorizeNativeImportManagement(ctx, principal, target)
}

func (s *Service) readManagedImportSource(ctx context.Context, principal domainidentity.Principal, target domaincatalog.ReleaseTarget) (domainresource.ResourceSourceSnapshot, error) {
	source, err := managedNativeImportSource(target)
	if err != nil {
		return source, err
	}
	return s.readLinkedImportSource(ctx, principal, target, source)
}

func (s *Service) importSourceReader() (KubernetesImportSourceReader, error) {
	reader, ok := s.targets.(KubernetesImportSourceReader)
	if !ok || reflect.ValueOf(reader).Kind() == reflect.Pointer && reflect.ValueOf(reader).IsNil() {
		return nil, fmt.Errorf("%w: stable source reads are unavailable", apperrors.ErrUnsupportedOperation)
	}
	return reader, nil
}

func (s *Service) authorizeNativeImportManagement(ctx context.Context, principal domainidentity.Principal, target domaincatalog.ReleaseTarget) error {
	reader, err := s.importSourceReader()
	if err != nil {
		return err
	}
	return reader.AuthorizeImportManagement(ctx, principal, target.ClusterID, target.Namespace, target.WorkloadKind, target.WorkloadName)
}

func (s *Service) readLinkedImportSource(ctx context.Context, principal domainidentity.Principal, target domaincatalog.ReleaseTarget, source domainresource.ResourceSourceSnapshot) (domainresource.ResourceSourceSnapshot, error) {
	reader, err := s.importSourceReader()
	if err != nil {
		return source, err
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	current, err := reader.GetImportSource(ctx, principal, target.ClusterID, target.Namespace, target.WorkloadKind, target.WorkloadName, source.CRDName)
	if errors.Is(err, apperrors.ErrNotFound) {
		return current, fmt.Errorf("%w: linked workload no longer exists", apperrors.ErrConflict)
	}
	if err != nil {
		return current, err
	}
	if current.Resource.UID != source.Resource.UID || current.Resource.APIVersion != source.Resource.APIVersion || current.Resource.Kind != source.Resource.Kind {
		return current, fmt.Errorf("%w: linked workload identity changed", apperrors.ErrConflict)
	}
	return current, nil
}
