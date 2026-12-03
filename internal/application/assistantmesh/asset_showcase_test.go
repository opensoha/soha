package assistantmesh

import (
	"errors"
	"slices"
	"testing"
	"time"

	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/domain/knowledge"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestListPublishedByAuthorRespectsMeshVisibility(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	author := "a4e7fe34-1e26-4f98-935f-dca7cd621e11"
	other := "b11180f8-20d8-4976-8811-04d121d990e0"
	for _, id := range []string{author, other} {
		f.users.users[id] = domainidentity.User{ID: id, Status: "active"}
	}
	allowed := employee("user-b", "team-1")
	team := knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-1"}}
	expiredAt := time.Now().Add(-time.Hour)
	input := skillInput("Published\n summary")
	tests := []struct {
		id, owner, kind string
		published       *Version
	}{
		{id: "visible", owner: author, kind: domain.KindSkill, published: &Version{Input: input, Audience: team}},
		{id: "other", owner: other, kind: domain.KindSkill, published: &Version{Input: input, Audience: team}},
		{id: "private", owner: author, kind: domain.KindSkill, published: &Version{Input: input, Audience: knowledge.AccessScope{Visibility: "private"}}},
		{id: "expired", owner: author, kind: domain.KindSkill, published: &Version{Input: input, Audience: team, ExpiresAt: &expiredAt}},
		{id: "revoked", owner: author, kind: domain.KindSkill},
		{id: "work-pulse", owner: author, kind: domain.KindWorkPulse, published: &Version{Input: input, Audience: team}},
	}
	for _, tt := range tests {
		body, err := encodePayload(payload{Published: tt.published, Draft: &domain.AssetInput{Title: "Unpublished edit"}, LastVersion: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.store.Create(ctx, domain.Record{ID: tt.id, OwnerID: tt.owner, Kind: tt.kind, Payload: body}); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		author, id string
	}{{author, "visible"}, {other, "other"}} {
		assets, err := f.service.ListPublishedByAuthor(ctx, allowed, tc.author)
		want := []PublishedAsset{{ID: tc.id, Kind: domain.KindSkill, Title: input.Title, Summary: "Published summary"}}
		if err != nil || !slices.Equal(assets, want) {
			t.Fatalf("author %s assets = %+v err=%v, want %+v", tc.author, assets, err, want)
		}
	}
	wrongTeam := employee(allowed.UserID, "team-2")
	if assets, err := f.service.ListPublishedByAuthor(ctx, wrongTeam, author); err != nil || len(assets) != 0 {
		t.Fatalf("out-of-audience assets = %+v err=%v, want empty result", assets, err)
	}
	denied := allowed
	denied.Roles = nil
	if _, err := f.service.ListPublishedByAuthor(ctx, denied, author); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("viewer without Mesh permission error = %v, want access denied", err)
	}
	f.users.users[allowed.UserID] = domainidentity.User{ID: allowed.UserID, Status: "disabled"}
	if _, err := f.service.ListPublishedByAuthor(ctx, allowed, author); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("disabled viewer error = %v, want unauthorized", err)
	}
	f.users.users[allowed.UserID] = domainidentity.User{ID: allowed.UserID, Status: "active"}
	f.users.users[author] = domainidentity.User{ID: author, Status: "disabled"}
	if assets, err := f.service.ListPublishedByAuthor(ctx, allowed, author); err != nil || len(assets) != 0 {
		t.Fatalf("disabled author assets = %+v err=%v, want empty result", assets, err)
	}
}
