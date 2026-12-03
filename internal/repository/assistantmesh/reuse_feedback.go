package assistantmesh

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
)

func (r *Repository) GetInquiryByID(ctx context.Context, callerID, inquiryID string) (domain.Inquiry, error) {
	if !canonicalUUID(callerID) || !canonicalUUID(inquiryID) {
		return domain.Inquiry{}, fmt.Errorf("%w: inquiry caller and id must be canonical UUIDs", apperrors.ErrInvalidArgument)
	}
	item, err := scanInquiry(dbtx.DB(ctx, r.db).Raw(
		`SELECT `+inquiryColumns+` FROM assistant_mesh_inquiries WHERE id = ? AND caller_id = ?`,
		inquiryID, callerID,
	).Row())
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Inquiry{}, apperrors.ErrNotFound
	}
	if err != nil {
		return domain.Inquiry{}, fmt.Errorf("get assistant mesh inquiry: %w", err)
	}
	return item, nil
}

func (r *Repository) PutReuseFeedback(ctx context.Context, callerID, inquiryID string, feedback domain.ReuseFeedback) (domain.Inquiry, error) {
	if !canonicalUUID(callerID) || !canonicalUUID(inquiryID) {
		return domain.Inquiry{}, fmt.Errorf("%w: inquiry caller and id must be canonical UUIDs", apperrors.ErrInvalidArgument)
	}
	if _, err := (domain.ReuseFeedbackInput{Outcome: feedback.Outcome, Independent: feedback.Independent}).Validate(); err != nil {
		return domain.Inquiry{}, fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err)
	}
	raw, err := json.Marshal(feedback)
	if err != nil {
		return domain.Inquiry{}, fmt.Errorf("encode inquiry reuse feedback: %w", err)
	}
	independent := ""
	if feedback.Independent != nil {
		independent = strconv.FormatBool(*feedback.Independent)
	}
	item, err := scanInquiry(dbtx.DB(ctx, r.db).Raw(`
		UPDATE assistant_mesh_inquiries
		SET reuse_feedback = CASE
			WHEN reuse_feedback IS NOT NULL
			  AND reuse_feedback->>'outcome' = ?
			  AND COALESCE(reuse_feedback->>'independent', '') = ?
			THEN reuse_feedback
			ELSE ?::jsonb END
		WHERE id = ? AND caller_id = ? AND status = ? AND answer <> '' AND purge_after > now()
		RETURNING `+inquiryColumns,
		feedback.Outcome, independent, string(raw), inquiryID, callerID, domain.InquiryAnswered,
	).Row())
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Inquiry{}, apperrors.ErrNotFound
	}
	if err != nil {
		return domain.Inquiry{}, fmt.Errorf("put assistant mesh inquiry reuse feedback: %w", err)
	}
	return item, nil
}
