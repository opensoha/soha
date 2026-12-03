package assistantmesh

import (
	"context"
	"errors"
	"fmt"

	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// ResolveApprovedSkill requires an exact, current, caller-visible published
// Skill. It intentionally does not consult the referenced asset's last trial:
// an unchanged published version remains eligible until it is replaced.
func (s *Service) ResolveApprovedSkill(ctx context.Context, principal domainidentity.Principal, ref domain.SkillReference) (Version, error) {
	_, value, err := s.resolveApprovedSkill(ctx, principal, ref)
	if err != nil {
		return Version{}, err
	}
	return *value.Published, nil
}

func (s *Service) GetLinkedSkill(ctx context.Context, principal domainidentity.Principal, ref domain.SkillReference) (Asset, error) {
	record, value, err := s.resolveApprovedSkill(ctx, principal, ref)
	if err != nil {
		return Asset{}, err
	}
	return s.publishedAsset(ctx, principal, record, value), nil
}

func (s *Service) resolveApprovedSkill(ctx context.Context, principal domainidentity.Principal, ref domain.SkillReference) (domain.Record, payload, error) {
	if err := ref.Validate(); err != nil {
		return domain.Record{}, payload{}, fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err)
	}
	if _, err := s.prepare(ctx, principal); err != nil {
		return domain.Record{}, payload{}, err
	}
	record, value, published, err := s.resolvePublished(ctx, principal, ref.AssetID, ref.Digest)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, apperrors.ErrAccessDenied) {
			return domain.Record{}, payload{}, fmt.Errorf("%w: skill reference is unavailable", apperrors.ErrConflict)
		}
		return domain.Record{}, payload{}, err
	}
	if published.Version != ref.Version {
		return domain.Record{}, payload{}, fmt.Errorf("%w: skill reference version is stale", apperrors.ErrConflict)
	}
	return record, value, nil
}

func (s *Service) requireSkillReference(ctx context.Context, principal domainidentity.Principal, input domain.AssetInput) error {
	if input.SkillRef == nil {
		return nil
	}
	_, err := s.ResolveApprovedSkill(ctx, principal, *input.SkillRef)
	return err
}

func (s *Service) skillReferenceVisible(ctx context.Context, principal domainidentity.Principal, ref domain.SkillReference) bool {
	_, err := s.ResolveApprovedSkill(ctx, principal, ref)
	return err == nil
}

func (s *Service) requireOwnerSkillReference(ctx context.Context, ownerID string, input domain.AssetInput) error {
	if input.SkillRef == nil {
		return nil
	}
	owner, err := s.identities.CurrentPrincipal(ctx, ownerID)
	if err != nil {
		return err
	}
	return s.requireSkillReference(ctx, owner, input)
}

func (s *Service) visibleAssetInput(ctx context.Context, principal domainidentity.Principal, input *domain.AssetInput) *domain.AssetInput {
	if input == nil {
		return nil
	}
	value := cloneAssetInput(*input)
	if value.SkillRef != nil {
		ref := cloneSkillReference(*value.SkillRef)
		if !s.skillReferenceVisible(ctx, principal, ref) {
			value.SkillRef = nil
			value.SkillRefSet = false
		} else {
			value.SkillRef = &ref
		}
	}
	return &value
}

func (s *Service) visibleVersion(ctx context.Context, principal domainidentity.Principal, version *Version) *Version {
	if version == nil {
		return nil
	}
	value := *version
	value.Input = *s.visibleAssetInput(ctx, principal, &version.Input)
	return &value
}

func cloneAssetInput(input domain.AssetInput) domain.AssetInput {
	value := input
	value.SkillRef = cloneSkillReferencePtr(input.SkillRef)
	if input.Files != nil {
		value.Files = make(map[string]string, len(input.Files))
		for name, content := range input.Files {
			value.Files[name] = content
		}
	}
	if input.Dependencies != nil {
		value.Dependencies = append([]domain.Dependency(nil), input.Dependencies...)
	}
	if input.Parameters != nil {
		value.Parameters = make(map[string]domain.Parameter, len(input.Parameters))
		for name, parameter := range input.Parameters {
			value.Parameters[name] = parameter
		}
	}
	return value
}

func cloneSkillReferencePtr(ref *domain.SkillReference) *domain.SkillReference {
	if ref == nil {
		return nil
	}
	value := *ref
	return &value
}

func cloneSkillReference(ref domain.SkillReference) domain.SkillReference {
	return ref
}
