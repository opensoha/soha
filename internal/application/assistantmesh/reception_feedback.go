package assistantmesh

import (
	"context"
	"errors"

	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	identity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (s *Reception) SaveReuseFeedback(ctx context.Context, p identity.Principal, inquiryID string, input domain.ReuseFeedbackInput) (InquiryView, error) {
	p, err := s.prepare(ctx, p)
	if err != nil {
		return InquiryView{}, err
	}
	if !validReceptionID(inquiryID) {
		return InquiryView{}, apperrors.ErrInvalidArgument
	}
	feedback, err := input.Validate()
	if err != nil {
		return InquiryView{}, apperrors.ErrInvalidArgument
	}
	feedback.ReportedAt = nowUTC()
	var item domain.Inquiry
	err = s.store.WithReceptionTransaction(ctx, func(txCtx context.Context) error {
		current, err := s.store.GetInquiryByID(txCtx, p.UserID, inquiryID)
		if err != nil {
			return err
		}
		if _, ok, err := s.answerCard(txCtx, p, current); err != nil {
			return err
		} else if !ok {
			return apperrors.ErrNotFound
		}
		item, err = s.store.PutReuseFeedback(txCtx, p.UserID, inquiryID, feedback)
		return err
	})
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return InquiryView{}, apperrors.ErrNotFound
		}
		return InquiryView{}, err
	}
	return s.inquiryView(ctx, p, item)
}
