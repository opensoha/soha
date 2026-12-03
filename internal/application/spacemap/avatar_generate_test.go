package spacemap

import (
	"context"
	"errors"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestGenerateAvatarSynthesizesAndNormalizesSpec(t *testing.T) {
	svc := newServiceForTest(
		newFakeRepo(),
		[]string{appaccess.PermIdentityPortalView, appaccess.PermObserveAIChatUse},
		nil, nil, nil, nil,
	)
	svc.SetSeatMapAIConverter(&stubSeatMapConverter{
		response: SeatMapAIResponse{
			Model:     "gpt-4o",
			RequestID: "req-avatar-1",
			Content:   `{"style":"anime","hairStyle":"twintails","hairColor":"#E2E8F0","skinColor":"#ffe4cf","outfitColor":"#7C3AED","pantsColor":"#1e293b","accentColor":"invalid","accessory":"cat_ears","expression":"wink","statusText":"灵感爆发"}`,
		},
	})

	result, err := svc.GenerateAvatar(context.Background(), testPrincipal("u-1"), testAccess(), AvatarGenerateInput{
		Prompt:         "银发双马尾猫耳动漫少女",
		PreferredStyle: "auto",
	})
	if err != nil {
		t.Fatalf("GenerateAvatar failed: %v", err)
	}
	if result.Avatar.Style != "anime" || result.Avatar.HairStyle != "twintails" || result.Avatar.Accessory != "cat_ears" {
		t.Fatalf("unexpected avatar spec: %+v", result.Avatar)
	}
	if result.Avatar.HairColor != "#e2e8f0" || result.Avatar.AccentColor != "#38bdf8" {
		t.Fatalf("expected normalized/fallback hex colors, got %+v", result.Avatar)
	}
	if result.Model != "gpt-4o" || result.RequestID != "req-avatar-1" {
		t.Fatalf("unexpected metadata: %+v", result)
	}
}

func TestGenerateAvatarRequiresAuthAndPrompt(t *testing.T) {
	svcNoAI := newServiceForTest(newFakeRepo(), []string{appaccess.PermIdentityPortalView}, nil, nil, nil, nil)
	svcNoAI.SetSeatMapAIConverter(&stubSeatMapConverter{})
	if _, err := svcNoAI.GenerateAvatar(context.Background(), testPrincipal("u-1"), testAccess(), AvatarGenerateInput{Prompt: "pixel dev"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied without observe.ai.chat, got %v", err)
	}

	svc := newServiceForTest(newFakeRepo(), []string{appaccess.PermIdentityPortalView, appaccess.PermObserveAIChatUse}, nil, nil, nil, nil)
	svc.SetSeatMapAIConverter(&stubSeatMapConverter{})
	if _, err := svc.GenerateAvatar(context.Background(), testPrincipal("u-1"), testAccess(), AvatarGenerateInput{Prompt: "   "}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for blank prompt, got %v", err)
	}
}
