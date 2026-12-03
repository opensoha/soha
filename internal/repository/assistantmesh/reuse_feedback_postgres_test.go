package assistantmesh_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	"github.com/opensoha/soha/internal/platform/apperrors"
	reception "github.com/opensoha/soha/internal/repository/assistantmesh"
)

func TestInquiryReuseFeedbackWithPostgres(t *testing.T) {
	store := receptionPostgres(t)
	repo := reception.New(store.DB())
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	owner, caller := uuid.NewString(), uuid.NewString()
	for _, id := range []string{owner, caller} {
		mustUser(t, ctx, store, id, "active")
	}
	if err := repo.PutProfile(ctx, domain.Profile{OwnerID: owner, Open: true}, now, time.Hour); err != nil {
		t.Fatal(err)
	}
	item := pendingInquiry(caller, owner, "feedback", "feedback", now, now.Add(time.Hour))
	item.Status = domain.InquiryAnswered
	item.Answer = "A grounded answer"
	item.ClosedAt, item.PurgeAfter = &now, &item.DueAt
	if _, err := repo.CreateInquiry(ctx, item, generousLimits()); err != nil {
		t.Fatal(err)
	}

	independent := false
	first := domain.ReuseFeedback{Outcome: domain.ReuseFeedbackResolved, Independent: &independent, ReportedAt: now}
	got, err := repo.PutReuseFeedback(ctx, caller, item.ID, first)
	if err != nil || got.ReuseFeedback == nil || got.ReuseFeedback.Independent == nil || *got.ReuseFeedback.Independent ||
		!got.ReuseFeedback.ReportedAt.Equal(now) {
		t.Fatalf("first feedback = %#v, %v", got.ReuseFeedback, err)
	}
	retry := first
	retry.ReportedAt = now.Add(time.Minute)
	got, err = repo.PutReuseFeedback(ctx, caller, item.ID, retry)
	if err != nil || got.ReuseFeedback == nil || !got.ReuseFeedback.ReportedAt.Equal(now) {
		t.Fatalf("replayed feedback = %#v, %v", got.ReuseFeedback, err)
	}
	changed := domain.ReuseFeedback{Outcome: domain.ReuseFeedbackNotApplicable, ReportedAt: retry.ReportedAt}
	got, err = repo.PutReuseFeedback(ctx, caller, item.ID, changed)
	if err != nil || got.ReuseFeedback == nil || got.ReuseFeedback.Outcome != changed.Outcome ||
		got.ReuseFeedback.Independent != nil || !got.ReuseFeedback.ReportedAt.Equal(changed.ReportedAt) {
		t.Fatalf("changed feedback = %#v, %v", got.ReuseFeedback, err)
	}
	if _, err := repo.PutReuseFeedback(ctx, owner, item.ID, first); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("feedback by recipient: %v", err)
	}
	if err := store.Exec(ctx, `UPDATE assistant_mesh_inquiries SET purge_after=$1 WHERE id=$2`, now.Add(-time.Second), item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.PutReuseFeedback(ctx, caller, item.ID, first); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("feedback after expiry: %v", err)
	}
}
