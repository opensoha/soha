package memory

import (
	"errors"
	"testing"
	"time"

	app "github.com/opensoha/soha/internal/application/memory"
	"gorm.io/gorm"
)

func executeMemoryFixture(t *testing.T, db *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := db.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func TestSelectiveSourceAndPolicyRevocationPostgres(t *testing.T) {
	db := newMemoryPostgresFixture(t)
	r := New(db)
	ctx := t.Context()
	executeMemoryFixture(t, db, `INSERT INTO ai_sessions(id,title,created_by,created_at,updated_at,metadata) VALUES('s1','s1','alice',now(),now(),'{}'),('s2','s2','alice',now(),now(),'{}')`)
	p := app.Policy{ID: "legacy", Version: "v1", Enabled: true, OwnerTypes: []string{"user"}}
	consent := app.Policy{ID: app.PrivatePolicyID("alice", "chat"), Version: "v1", OwnerID: "alice", Mode: "chat", Enabled: true, OwnerTypes: []string{"user"}}
	for _, policy := range []app.Policy{p, consent} {
		if err := r.PutPolicy(ctx, policy); err != nil {
			t.Fatal(err)
		}
	}
	expiry := time.Now().Add(time.Hour)
	for _, item := range []struct{ id, owner, source string }{
		{"deleted-source", "alice", "soha://session/s1/message/m1"},
		{"legacy-in-mode", "alice", "soha://session/s2/message/m2"},
		{"other-owner", "bob", "soha://session/s3/message/m3"},
	} {
		record := app.Record{ID: item.id, OwnerType: "user", OwnerID: item.owner, ScopeHash: app.Scope(item.owner, "chat"),
			Status: "active", SourceType: "explicit_user", SourceRefs: []string{item.source}, PolicyID: p.ID, PolicyVer: p.Version,
			CreatedAt: time.Now(), ExpiresAt: &expiry}
		if err := r.PutRecord(ctx, record); err != nil {
			t.Fatal(err)
		}
		executeMemoryFixture(t, db, `UPDATE ai_memory_sync_outbox SET attempted=true,state='done' WHERE record_id=?`, item.id)
	}
	requireState := func(id, status, sync string, revision int64) {
		t.Helper()
		got, err := r.GetRecord(ctx, id)
		if err != nil || got.Status != status || got.SyncStatus != sync || got.Revision != revision || got.Quarantined {
			t.Fatalf("unexpected record state: %+v %v", got, err)
		}
	}
	requireState("deleted-source", "active", "synced", 1)
	executeMemoryFixture(t, db, `UPDATE ai_sessions SET deleted_at=now() WHERE id='s1'`)
	requireState("deleted-source", "deleted", "delete_pending", 2)
	requireState("legacy-in-mode", "active", "synced", 1)
	requireState("other-owner", "active", "synced", 1)
	writeDenied := false
	consent.WriteEnabled = &writeDenied
	if err := r.PutPolicy(ctx, consent); err != nil {
		t.Fatal(err)
	}
	requireState("legacy-in-mode", "active", "synced", 1)
	queued := app.Record{ID: "queued-before-write-check", OwnerType: "user", OwnerID: "alice", ScopeHash: app.Scope("alice", "chat"),
		Status: "active", SourceType: "explicit_user", SourceRefs: []string{"soha://session/s2/message/m2"},
		PolicyID: p.ID, PolicyVer: p.Version, CreatedAt: time.Now(), ExpiresAt: &expiry}
	if err := r.PutRecord(ctx, queued); err != nil {
		t.Fatal(err)
	}
	lease := "leased-before-policy-recheck"
	var jobID string
	if err := db.Raw(`UPDATE ai_memory_sync_outbox SET lease_token=?,lease_until=now()+interval '1 minute' WHERE record_id=? RETURNING id`, lease, queued.ID).Row().Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	if err := r.MarkSubmitting(ctx, app.SyncJob{ID: jobID, LeaseToken: lease}); err == nil {
		t.Fatal("global policy bypassed the private write opt-out at the durable submission fence")
	}
	consent.ReadEnabled = &writeDenied
	if err := r.PutPolicy(ctx, consent); err != nil {
		t.Fatal(err)
	}
	requireState("legacy-in-mode", "active", "delete_pending", 2)
	requireState("other-owner", "active", "synced", 1)
}

func TestAlwaysOnMemoryFencesRejectInvalidWritesPostgres(t *testing.T) {
	db := newMemoryPostgresFixture(t)
	ctx := t.Context()
	r := New(db)
	now := time.Now().UTC().Truncate(time.Microsecond).Add(999 * time.Nanosecond)
	expiry := now.Add(time.Hour)
	rec := app.Record{
		ID: "fenced-record", OwnerType: "user", OwnerID: "alice", ScopeHash: app.Scope("alice", "chat"),
		Status: "active", Fact: "initial", SourceType: "explicit_user", ExpiresAt: &expiry, CreatedAt: now, ValidFrom: now,
	}
	if err := r.PutRecord(ctx, rec); err != nil {
		t.Fatal(err)
	}
	v, err := r.GetRecord(ctx, rec.ID)
	if err != nil || v.Quarantined {
		t.Fatalf("benign precision mismatch quarantined: %+v %v", v, err)
	}
	if err := db.Exec(`UPDATE ai_memory_records SET payload=payload || '{"fact":"old write"}' WHERE id=?`, rec.ID).Error; err == nil {
		t.Fatal("in-place payload update bypassed revision fence")
	}
	if err := db.Exec(`INSERT INTO ai_memory_records(id,owner_type,owner_id,scope_hash,status,expires_at,payload,created_at)
	 SELECT 'bypass-insert',owner_type,owner_id,scope_hash,status,expires_at,payload,created_at FROM ai_memory_records WHERE id=?`, rec.ID).Error; err == nil {
		t.Fatal("direct insert bypassed outbox fence")
	}
	if _, err := r.GetRecord(ctx, "bypass-insert"); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("direct insert persisted: %v", err)
	}
	if err := db.Exec(`UPDATE ai_memory_records SET owner_id='bob',revision=revision+1 WHERE id=?`, rec.ID).Error; err == nil {
		t.Fatal("owner mutation bypassed record fence")
	}
	if err := r.DeleteRecord(ctx, rec.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE ai_memory_records SET status='active',revision=revision+1 WHERE id=?`, rec.ID).Error; err == nil {
		t.Fatal("revival of deleted record bypassed record fence")
	}
}
