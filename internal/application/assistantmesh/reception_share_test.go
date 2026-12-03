package assistantmesh

import (
	"errors"
	"strings"
	"testing"
	"time"

	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	identity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/domain/knowledge"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestInquiryShareTeamMode(t *testing.T) {
	const sensitiveText = "Authorization: Bearer abcdefghijklmnopqrstuvwxyz123456"
	for _, tc := range []struct {
		name    string
		change  func(*SharedReplyInput)
		invalid bool
		dlp     bool
	}{
		{name: "team experience card"},
		{name: "another team", change: func(in *SharedReplyInput) { in.Audience.Teams = []string{"other"} }, invalid: true},
		{name: "organization", change: func(in *SharedReplyInput) { in.Audience.Visibility = "organization" }, invalid: true},
		{name: "private", change: func(in *SharedReplyInput) { in.Audience.Visibility = "private" }, invalid: true},
		{name: "project", change: func(in *SharedReplyInput) { in.Audience.Visibility = "projects" }, invalid: true},
		{name: "work pulse", change: func(in *SharedReplyInput) { in.Kind = domain.KindWorkPulse }, invalid: true},
		{name: "sensitive answer", change: func(in *SharedReplyInput) { in.Answer = sensitiveText }, invalid: true, dlp: true},
		{name: "sensitive card", change: func(in *SharedReplyInput) { in.Summary = sensitiveText }, invalid: true, dlp: true},
		{name: "legacy sensitive answer", change: func(in *SharedReplyInput) { in.Mode = ""; in.Answer = sensitiveText }, invalid: true},
		{name: "legacy project work pulse", change: func(in *SharedReplyInput) {
			in.Mode, in.Kind, in.WorkStatus = "", domain.KindWorkPulse, "in_progress"
			in.Audience = knowledge.AccessScope{Visibility: "projects", Projects: []string{"vpn"}}
		}},
		{name: "legacy organization review", change: func(in *SharedReplyInput) {
			in.Mode = ""
			in.Audience = knowledge.AccessScope{Visibility: "organization"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			owner, caller := employee(receptionOwner, "support"), employee(receptionCaller)
			owner.Projects = []string{"vpn"}
			f.users.users[owner.UserID] = identity.User{ID: owner.UserID, Status: "active"}
			item := domain.Inquiry{
				ID: receptionReq, CallerID: caller.UserID, OwnerID: owner.UserID, Question: "Internal DNS is unavailable.",
				Status: domain.InquiryPending, DueAt: nowUTC().Add(time.Hour),
			}
			store := &policyReceptionStore{receptionTestStore: &receptionTestStore{
				inquiries: map[string]domain.Inquiry{item.ID: item},
			}}
			service := NewReception(f.service, store, receptionTestIdentities{owner.UserID: owner, caller.UserID: caller}, receptionTestAccess{}, nil)
			input := SharedReplyInput{
				Mode: shareTeamExperienceCard, Kind: domain.KindExperienceCard, Answer: "Try the assigned resolver.",
				Title: "VPN DNS", Summary: "Check split DNS on VPN.", Audience: knowledge.AccessScope{Visibility: "teams", Teams: []string{"support"}},
			}
			if tc.change != nil {
				tc.change(&input)
			}
			view, err := service.ReplyAndPublish(t.Context(), owner, item.ID, input)
			if tc.invalid {
				var business *apperrors.BusinessError
				dlp := errors.As(err, &business) && business.Code() == "assistant_mesh_sensitive_content"
				if !errors.Is(err, apperrors.ErrInvalidArgument) || dlp != tc.dlp || strings.Contains(err.Error(), sensitiveText) {
					t.Fatalf("expected invalid argument with DLP code=%v, got %v", tc.dlp, err)
				}
				return
			}
			if err != nil || view.Answer != input.Answer || view.SharedExperienceCard != (input.Mode == shareTeamExperienceCard) {
				t.Fatalf("unexpected assignee share response: %+v, %v", view, err)
			}
			callerView, err := service.inquiryView(t.Context(), caller, store.inquiries[item.ID])
			if err != nil || callerView.Answer != input.Answer || callerView.SharedExperienceCard {
				t.Fatalf("unexpected caller projection: %+v, %v", callerView, err)
			}
		})
	}
}
