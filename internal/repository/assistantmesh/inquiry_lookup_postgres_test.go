package assistantmesh_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	"github.com/opensoha/soha/internal/platform/apperrors"
	reception "github.com/opensoha/soha/internal/repository/assistantmesh"
)

func TestVisibleInquiryWithPostgres(t *testing.T) {
	ctx, store := t.Context(), receptionPostgres(t)
	repo := reception.New(store.DB())
	now := time.Now().UTC()
	caller, owner, other := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, id := range []string{caller, owner, other} {
		mustUser(t, ctx, store, id, "active")
	}
	if err := repo.PutProfile(ctx, domain.Profile{OwnerID: owner, Open: true}, now, time.Hour); err != nil {
		t.Fatal(err)
	}
	item := pendingInquiry(caller, owner, "original-request", "original-question", now, now.Add(time.Hour))
	if _, err := repo.CreateInquiry(ctx, item, generousLimits()); err != nil {
		t.Fatal(err)
	}
	if err := store.Exec(ctx, `
		INSERT INTO assistant_mesh_inquiries (id, caller_id, owner_id, request_id, question_key, question, status, escalated, created_at, due_at)
		SELECT gen_random_uuid(), $1, $2, 'newer-' || n, 'newer-' || n, 'Newer inquiry', 'pending', true, $3::timestamptz + interval '1 second' * n, $4
		FROM generate_series(1, 100) AS n`, caller, owner, now, item.DueAt); err != nil {
		t.Fatal(err)
	}
	inbox, err := repo.ListInquiries(ctx, owner, true, now, time.Hour)
	if err != nil || len(inbox) != 100 || inbox[len(inbox)-1].ID == item.ID {
		t.Fatalf("the original ID should fall outside the first inbox page, count=%d err=%v", len(inbox), err)
	}
	for _, viewer := range []string{caller, owner} {
		if got, err := repo.FindVisibleInquiry(ctx, viewer, item.ID, now); err != nil || got.ID != item.ID || got.Status != domain.InquiryPending {
			t.Fatalf("exact visible lookup = %+v, %v", got, err)
		}
	}
	assertInquiryHidden(t, ctx, repo, other, item.ID, now)
	assertInquiryHidden(t, ctx, repo, owner, item.ID, item.DueAt)
	if err := store.Exec(ctx, `UPDATE assistant_mesh_inquiries SET escalated = false WHERE id = $1`, item.ID); err != nil {
		t.Fatal(err)
	}
	assertInquiryHidden(t, ctx, repo, owner, item.ID, now)
	if got, err := repo.FindVisibleInquiry(ctx, caller, item.ID, now); err != nil || got.ID != item.ID {
		t.Fatalf("caller should still see a non-escalated inquiry: %+v, %v", got, err)
	}
	if _, err := repo.GetInquiryByID(ctx, owner, item.ID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("feedback lookup must remain restricted to the original caller: %v", err)
	}
	if err := store.Exec(ctx, `UPDATE assistant_mesh_inquiries SET status = 'invalidated', escalated = true WHERE id = $1`, item.ID); err != nil {
		t.Fatal(err)
	}
	assertInquiryHidden(t, ctx, repo, caller, item.ID, now)
	assertInquiryHidden(t, ctx, repo, owner, item.ID, now)
}

func TestInquiryShareReceiptWithPostgres(t *testing.T) {
	ctx, store := t.Context(), receptionPostgres(t)
	repo := reception.New(store.DB())
	now := time.Now().UTC()
	caller, owner := uuid.NewString(), uuid.NewString()
	mustUser(t, ctx, store, caller, "active")
	mustUser(t, ctx, store, owner, "active")
	if err := repo.PutProfile(ctx, domain.Profile{OwnerID: owner, Open: true}, now, time.Hour); err != nil {
		t.Fatal(err)
	}
	item := pendingInquiry(caller, owner, "share-request", "share-question", now, now.Add(time.Hour))
	if _, err := repo.CreateInquiry(ctx, item, generousLimits()); err != nil {
		t.Fatal(err)
	}
	failedPublication := errors.New("publication rejected")
	err := repo.WithReceptionTransaction(ctx, func(tx context.Context) error {
		if _, err := repo.ReplyInquiry(tx, owner, item.ID, "Reply", now, time.Hour, true); err != nil {
			return err
		}
		return failedPublication
	})
	if !errors.Is(err, failedPublication) {
		t.Fatalf("rollback returned %v", err)
	}
	got, err := repo.FindVisibleInquiry(ctx, owner, item.ID, now)
	if err != nil || got.Status != domain.InquiryPending || got.Answer != "" || got.SharedExperienceCard {
		t.Fatalf("failed share left a reply or receipt: %+v, %v", got, err)
	}
	if _, err := repo.ReplyInquiry(ctx, owner, item.ID, "Reply", now, time.Hour, true); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ReplyInquiry(ctx, owner, item.ID, "Retry", now, time.Hour, true); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("terminal reply accepted a retry: %v", err)
	}
	got, err = repo.FindVisibleInquiry(ctx, owner, item.ID, now)
	if err != nil || got.Status != domain.InquiryReplied || got.Answer != "Reply" || !got.SharedExperienceCard {
		t.Fatalf("committed reply did not retain its original receipt: %+v, %v", got, err)
	}
	assertInquiryHidden(t, ctx, repo, caller, item.ID, now.Add(time.Hour))
	assertInquiryHidden(t, ctx, repo, owner, item.ID, now.Add(time.Hour))
}

func assertInquiryHidden(t *testing.T, ctx context.Context, repo *reception.Repository, userID, inquiryID string, now time.Time) {
	t.Helper()
	if _, err := repo.FindVisibleInquiry(ctx, userID, inquiryID, now); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("expected an indistinguishable not-found response, got %v", err)
	}
}
