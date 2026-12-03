package assistantmesh

import (
	"context"
	"errors"
	"testing"

	"github.com/opensoha/soha/internal/domain/copilot"
	"github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type personalVisitAccess struct{ calls int }

func (s *personalVisitAccess) GetPersonalAgentAccess(context.Context, identity.Principal) (copilot.PersonalAgentAccess, error) {
	s.calls++
	return copilot.PersonalAgentAccess{Status: "pending"}, nil
}

func TestVisitMetadataEligibility(t *testing.T) {
	f := newFixture(t)
	actor := employee("user-a")
	access := &personalVisitAccess{}
	svc := NewReception(f.service, nil, receptionTestIdentities{actor.UserID: actor}, access, nil)
	if err := svc.AuthorizeVisitMetadata(t.Context(), actor, false); !errors.Is(err, apperrors.ErrAccessDenied) || access.calls != 1 {
		t.Fatalf("ordinary self review = %v, accesses=%d, want Heya denied", err, access.calls)
	}
	actor.Roles = nil
	if err := svc.AuthorizeVisitMetadata(t.Context(), actor, true); err != nil || access.calls != 1 {
		t.Fatalf("reviewer eligibility = %v, personal accesses=%d", err, access.calls)
	}
	f.settings.value.Enabled = false
	if err := svc.AuthorizeVisitMetadata(t.Context(), actor, true); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("reviewer eligibility with Mesh disabled = %v", err)
	}
	f.settings.value.Enabled = true
	f.users.users[actor.UserID] = identity.User{ID: actor.UserID, Status: "disabled"}
	if err := svc.AuthorizeVisitMetadata(t.Context(), actor, true); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("inactive reviewer eligibility = %v", err)
	}
}
