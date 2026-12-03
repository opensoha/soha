package assistantmesh_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	dbstore "github.com/opensoha/soha/internal/infrastructure/db"
	mesh "github.com/opensoha/soha/internal/repository/assistantmesh"
)

func TestVisitMetadataWithPostgres(t *testing.T) {
	store := receptionPostgres(t)
	ctx := t.Context()
	repo := mesh.New(store.DB())
	caller, owner, inactive, noVisits := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustUser(t, ctx, store, caller.String(), "active")
	mustUser(t, ctx, store, owner.String(), "active")
	mustUser(t, ctx, store, noVisits.String(), "active")
	mustUser(t, ctx, store, inactive.String(), "disabled")
	if err := store.Exec(ctx, `UPDATE users SET display_name = 'Ada Team%100' WHERE id IN ($1, $2)`, caller, noVisits); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 30, 18, 0, 0, 123456000, time.UTC)
	end := start.Add(time.Hour)
	sharedID := seedVisitReceipts(t, store, repo, caller, owner, start)
	for _, row := range []struct {
		caller, owner uuid.UUID
		at            time.Time
	}{
		{caller, owner, start},                   // Inclusive lower bound.
		{owner, caller, start.Add(time.Minute)},  // Reverse is a distinct direction.
		{caller, owner, end},                     // Exclusive upper bound.
		{caller, owner, start.Add(-time.Second)}, // Before window.
		{caller, caller, start},                  // No self visits.
		{caller, inactive, start},                // Inactive recipient.
		{inactive, owner, start},                 // Inactive visitor.
	} {
		seedVisitInquiry(t, store, row.caller, row.owner, row.at)
	}

	t.Run("exact count and stable keyset include both persisted kinds once", func(t *testing.T) {
		assertVisitKeysetPagination(t, repo, caller, owner, sharedID, start, end)
	})
	t.Run("active contacts and literal case insensitive matching", func(t *testing.T) {
		assertVisitContactFiltering(t, repo, caller, owner, noVisits, start, end)
	})
	t.Run("capped graph flags omitted directions without capping timeline", func(t *testing.T) {
		assertVisitGraphCap(t, store, repo, caller, start, end)
	})
}

func assertVisitKeysetPagination(t *testing.T, repo *mesh.Repository, caller, owner, sharedID uuid.UUID, start, end time.Time) {
	t.Helper()
	ctx := t.Context()
	query := domain.VisitQuery{VisitorID: caller, From: start, Until: end, Limit: 1}
	wantDirections := []domain.VisitDirection{{VisitorID: caller, RecipientID: owner, Count: 3}}
	for index, kind := range []domain.VisitKind{domain.VisitInquiry, domain.VisitDelegation, domain.VisitInquiry} {
		page, err := repo.ListVisitMetadata(ctx, query)
		if err != nil || !slices.Equal(page.Directions, wantDirections) || len(page.Records) != 1 || page.HasMore != (index < 2) {
			t.Fatalf("page %d = %+v, err=%v", index, page, err)
		}
		record := page.Records[0]
		if record.Kind != kind {
			t.Fatalf("page %d kind = %s, want %s", index, record.Kind, kind)
		}
		assertVisitRecordTimestamp(t, index, record, sharedID, start)
		metadata, err := json.Marshal(page)
		if err != nil || strings.Contains(string(metadata), "do-not-project") {
			t.Fatalf("unexpected visit projection %s, err=%v", metadata, err)
		}
		query.After = &record.VisitPosition
	}
}

func assertVisitRecordTimestamp(t *testing.T, index int, record domain.VisitRecord, sharedID uuid.UUID, start time.Time) {
	t.Helper()
	if index < 2 && (record.ID != sharedID || !record.VisitedAt.Equal(start.Add(time.Minute))) {
		t.Fatalf("page %d record = %+v", index, record)
	}
	if index == 2 && !record.VisitedAt.Equal(start) {
		t.Fatalf("page %d record = %+v", index, record)
	}
}

func assertVisitContactFiltering(t *testing.T, repo *mesh.Repository, caller, owner, noVisits uuid.UUID, start, end time.Time) {
	t.Helper()
	ctx := t.Context()
	query := domain.VisitQuery{From: start, Until: end, Limit: 50}
	page, err := repo.ListVisitMetadata(ctx, query)
	if err != nil || len(page.Directions) != 2 || page.Directions[0].Count != 3 || page.Directions[1].VisitorID != owner || len(page.Records) != 4 || len(page.People) != 2 {
		t.Fatalf("organization = %+v, err=%v", page, err)
	}
	query.VisitorQuery = "aDA tEAM%"
	page, err = repo.ListVisitMetadata(ctx, query)
	if err != nil || len(page.Directions) != 1 || page.Directions[0].VisitorID != caller || len(page.People) != 3 ||
		!slices.Contains(page.People, domain.VisitPerson{UserID: noVisits, DisplayName: "Ada Team%100"}) {
		t.Fatalf("text-filtered page = %+v, err=%v", page, err)
	}
	query.RecipientID = caller
	page, err = repo.ListVisitMetadata(ctx, query)
	if err != nil || len(page.Directions) != 0 || len(page.Records) != 0 || len(page.People) != 2 {
		t.Fatalf("combined filters = %+v, err=%v", page, err)
	}
	query.VisitorQuery = "%_"
	page, err = repo.ListVisitMetadata(ctx, query)
	if err != nil || len(page.People) != 0 {
		t.Fatalf("SQL wildcard was not treated literally: %+v, err=%v", page, err)
	}
}

func assertVisitGraphCap(t *testing.T, store *dbstore.Store, repo *mesh.Repository, caller uuid.UUID, start, end time.Time) {
	t.Helper()
	ctx := t.Context()
	if err := store.Exec(ctx, `INSERT INTO users (id, username, email)
		SELECT ('00000000-0000-4000-8000-' || LPAD(n::text, 12, '0'))::uuid, 'extra-' || n, 'extra-' || n || '@example.test'
		FROM generate_series(1, 101) n`); err != nil {
		t.Fatal(err)
	}
	if err := store.Exec(ctx, `INSERT INTO assistant_mesh_inquiries (id, caller_id, owner_id, request_id, question_key, question, created_at, due_at)
		SELECT gen_random_uuid(), id, $1, 'extra-visit', 'extra', 'do-not-project', $2, $3 FROM users WHERE username LIKE 'extra-%'`, caller, start, end); err != nil {
		t.Fatal(err)
	}
	page, err := repo.ListVisitMetadata(ctx, domain.VisitQuery{From: start, Until: end, Limit: 100})
	if err != nil || !page.GraphTruncated || !page.HasMore || len(page.Directions) != 100 || len(page.Records) != 100 || page.Directions[0].Count != 3 {
		t.Fatalf("capped page direction/record lengths %d/%d, graphTruncated=%t hasMore=%t err=%v", len(page.Directions), len(page.Records), page.GraphTruncated, page.HasMore, err)
	}
}

func seedVisitReceipts(t *testing.T, store *dbstore.Store, repo *mesh.Repository, caller, owner uuid.UUID, from time.Time) uuid.UUID {
	t.Helper()
	ctx := t.Context()
	at := from.Add(time.Minute)
	if err := repo.PutProfile(ctx, domain.Profile{OwnerID: owner.String(), Open: true}, at, time.Hour); err != nil {
		t.Fatal(err)
	}
	inquiry := pendingInquiry(caller.String(), owner.String(), "visit-original", "visit-question", at, at.Add(time.Hour))
	inquiry.Question = "do-not-project question"
	inquiry.Citations = []domain.Citation{{Title: "do-not-project citation"}}
	limits := generousLimits()
	limits.MergeWindow = 5 * time.Minute
	if _, err := repo.CreateInquiry(ctx, inquiry, limits); err != nil {
		t.Fatal(err)
	}
	alias := pendingInquiry(caller.String(), owner.String(), "visit-alias", inquiry.QuestionKey, at.Add(time.Second), at.Add(time.Hour))
	got, err := repo.CreateInquiry(ctx, alias, limits)
	if err != nil || got.ID != inquiry.ID {
		t.Fatalf("inquiry alias = %v, err=%v", got.ID, err)
	}
	if err := store.Exec(ctx, `UPDATE assistant_mesh_inquiries SET status = 'replied', answer = 'do-not-project reply' WHERE id = $1`, inquiry.ID); err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("a", 64)
	if err := repo.PutManagedDevice(ctx, domain.ManagedDevice{OwnerID: owner.String(), DeviceID: "visit-device", SessionID: "visit-session", ProofHash: digest}); err != nil {
		t.Fatal(err)
	}
	delegation := domain.DelegationRecord{RequestID: uuid.NewString(), Delegation: domain.Delegation{
		ID: inquiry.ID, CallerID: caller.String(), OwnerID: owner.String(), Capability: domain.ManagedOSVersion,
		Field: "productVersion", InputHash: digest, CreatedAt: at, ExpiresAt: at.Add(time.Hour),
		Status: domain.DelegationAwaitingApproval,
	}}
	for range 2 {
		got, err := repo.CreateDelegation(ctx, delegation)
		if err != nil || got.ID != delegation.ID {
			t.Fatalf("delegation receipt = %v, err=%v", got.ID, err)
		}
	}
	if err := store.Exec(ctx, `UPDATE assistant_mesh_delegations SET status = 'completed', result = 'do-not-project delegation' WHERE id = $1`, delegation.ID); err != nil {
		t.Fatal(err)
	}
	return uuid.MustParse(inquiry.ID)
}

func seedVisitInquiry(t *testing.T, store *dbstore.Store, caller, owner uuid.UUID, at time.Time) {
	t.Helper()
	if err := store.Exec(t.Context(), `INSERT INTO assistant_mesh_inquiries (id, caller_id, owner_id, request_id, question_key, question, created_at, due_at)
		VALUES ($1, $2, $3, $4, 'visit-fixture', 'do-not-project', $5, $6)`, uuid.New(), caller, owner, uuid.NewString(), at, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}
