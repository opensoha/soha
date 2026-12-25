package work

import (
	"context"
	"testing"
	"time"

	domainwork "github.com/opensoha/soha/internal/domain/work"
)

func TestMemoryRepositoryOutboxIdempotency(t *testing.T) {
	repo := NewMemoryRepository()
	ctx := context.Background()
	now := time.Now().UTC()

	dev, created, err := repo.UpsertDevice(ctx, "user-1", domainwork.DeviceRegisterRequest{
		DeviceID: "dev-1", Hostname: "mac", OS: "darwin", Arch: "arm64", AppVersion: "2.2.2",
	}, now)
	if err != nil || !created || dev.Status != domainwork.DeviceStatusActive {
		t.Fatalf("unexpected upsert result: dev=%+v created=%v err=%v", dev, created, err)
	}
	_, created, err = repo.UpsertDevice(ctx, "user-1", domainwork.DeviceRegisterRequest{
		DeviceID: "dev-1", Hostname: "mac-2", OS: "darwin", Arch: "arm64", AppVersion: "2.2.3",
	}, now.Add(time.Minute))
	if err != nil || created {
		t.Fatalf("expected update on second upsert, created=%v err=%v", created, err)
	}

	ev := domainwork.SyncEventRecord{
		ID: "ev-1", UserID: "user-1", DeviceID: "dev-1", LocalSeq: 1,
		EntityType: domainwork.EntitySession, EntityID: "sess-1", SessionID: "sess-1",
		PayloadJSON: `{"title":"demo"}`, ContentSHA256: "abc", DLPStatus: "clean", OccurredAt: now, IngestedAt: now,
	}
	dup, err := repo.RecordOutboxEvent(ctx, ev)
	if err != nil || dup {
		t.Fatalf("first insert failed: dup=%v err=%v", dup, err)
	}
	dup, err = repo.RecordOutboxEvent(ctx, ev)
	if err != nil || !dup {
		t.Fatalf("second insert must be duplicate: dup=%v err=%v", dup, err)
	}
	stats, err := repo.GetSyncStats(ctx, "user-1", "dev-1", nil)
	if err != nil || stats.AckedSeq != 1 || stats.SessionCount != 1 {
		t.Fatalf("unexpected stats: %+v err=%v", stats, err)
	}
}
