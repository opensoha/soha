package spacemap

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	maxAvatarPromptRunes = 600
	maxAvatarStatusRunes = 64
)

var hexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// AvatarSpec defines a customizable pixel or chibi anime 3D character.
type AvatarSpec struct {
	Style       string
	HairStyle   string
	HairColor   string
	SkinColor   string
	OutfitColor string
	PantsColor  string
	AccentColor string
	Accessory   string
	Expression  string
	StatusText  string
}

// AvatarGenerateInput carries an employee's natural-language avatar description.
type AvatarGenerateInput struct {
	Prompt         string
	PreferredStyle string
}

// AvatarGenerateResult contains the AI-synthesized 3D character spec and relay trace metadata.
type AvatarGenerateResult struct {
	Avatar    AvatarSpec
	Model     string
	RequestID string
}

// GenerateAvatar uses the configured AI Workbench model to synthesize a pixel or chibi anime 3D avatar.
func (s *Service) GenerateAvatar(
	ctx context.Context,
	principal domainidentity.Principal,
	access domainidentity.AccessContext,
	input AvatarGenerateInput,
) (AvatarGenerateResult, error) {
	if err := s.authorizePortal(ctx, principal, access); err != nil {
		return AvatarGenerateResult{}, err
	}
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermObserveAIChatUse); err != nil {
		return AvatarGenerateResult{}, err
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" {
		return AvatarGenerateResult{}, fmt.Errorf("%w: prompt is required", apperrors.ErrInvalidArgument)
	}
	if utf8.RuneCountInString(prompt) > maxAvatarPromptRunes {
		return AvatarGenerateResult{}, fmt.Errorf("%w: prompt exceeds %d characters", apperrors.ErrInvalidArgument, maxAvatarPromptRunes)
	}
	preferred := strings.ToLower(strings.TrimSpace(input.PreferredStyle))
	if preferred != "" && preferred != "auto" && preferred != "pixel" && preferred != "anime" {
		return AvatarGenerateResult{}, fmt.Errorf("%w: preferredStyle must be auto, pixel, or anime", apperrors.ErrInvalidArgument)
	}
	if s.seatMapAI == nil {
		return AvatarGenerateResult{}, fmt.Errorf("%w: AI Workbench model converter is not configured", apperrors.ErrServiceUnavailable)
	}

	userPrompt := fmt.Sprintf("Employee avatar description: %s", prompt)
	if preferred == "pixel" || preferred == "anime" {
		userPrompt += fmt.Sprintf("\nRequired style: %s", preferred)
	}

	resp, err := s.seatMapAI.ConvertSeatMap(ctx, principal, SeatMapAIRequest{
		SystemPrompt: avatarGenerateSystemPrompt(),
		UserPrompt:   userPrompt,
	})
	if err != nil {
		return AvatarGenerateResult{}, err
	}

	avatar, err := parseAvatarSpecJSON(resp.Content, preferred)
	if err != nil {
		return AvatarGenerateResult{}, err
	}

	return AvatarGenerateResult{
		Avatar:    avatar,
		Model:     strings.TrimSpace(resp.Model),
		RequestID: strings.TrimSpace(resp.RequestID),
	}, nil
}

func avatarGenerateSystemPrompt() string {
	return strings.Join([]string{
		"You design cute 3D pixel-voxel or chibi anime office avatars for employees.",
		"Return STRICT JSON ONLY with no markdown prose outside the JSON object.",
		"Schema:",
		`{"style":"pixel|anime","hairStyle":"short|long|twintails|ponytail|curly|cyber","hairColor":"#hex","skinColor":"#hex","outfitColor":"#hex","pantsColor":"#hex","accentColor":"#hex","accessory":"none|glasses|headphones|cap|cat_ears|halo","expression":"happy|focused|wink|cool|sleepy","statusText":"short cute status <= 12 chars"}`,
		"Always use valid 6-digit hex colors (#rrggbb) and keep the palette tasteful and cohesive.",
	}, "\n")
}

type rawAvatarPayload struct {
	Style       string `json:"style"`
	HairStyle   string `json:"hairStyle"`
	HairColor   string `json:"hairColor"`
	SkinColor   string `json:"skinColor"`
	OutfitColor string `json:"outfitColor"`
	PantsColor  string `json:"pantsColor"`
	AccentColor string `json:"accentColor"`
	Accessory   string `json:"accessory"`
	Expression  string `json:"expression"`
	StatusText  string `json:"statusText"`
}

func parseAvatarSpecJSON(content, preferredStyle string) (AvatarSpec, error) {
	raw, ok := extractJSONObject(content)
	if !ok {
		return AvatarSpec{}, fmt.Errorf("%w: AI model did not return a valid avatar JSON object", apperrors.ErrInvalidArgument)
	}
	var parsed rawAvatarPayload
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return AvatarSpec{}, fmt.Errorf("%w: could not parse AI avatar JSON", apperrors.ErrInvalidArgument)
	}

	style := normalizeEnum(parsed.Style, []string{"pixel", "anime"}, "anime")
	if preferredStyle == "pixel" || preferredStyle == "anime" {
		style = preferredStyle
	}
	status := strings.TrimSpace(parsed.StatusText)
	if utf8.RuneCountInString(status) > maxAvatarStatusRunes {
		status = string([]rune(status)[:maxAvatarStatusRunes])
	}

	return AvatarSpec{
		Style:       style,
		HairStyle:   normalizeEnum(parsed.HairStyle, []string{"short", "long", "twintails", "ponytail", "curly", "cyber"}, "short"),
		HairColor:   normalizeHex(parsed.HairColor, "#232838"),
		SkinColor:   normalizeHex(parsed.SkinColor, "#ffe4cf"),
		OutfitColor: normalizeHex(parsed.OutfitColor, "#4f46e5"),
		PantsColor:  normalizeHex(parsed.PantsColor, "#1e293b"),
		AccentColor: normalizeHex(parsed.AccentColor, "#38bdf8"),
		Accessory:   normalizeEnum(parsed.Accessory, []string{"none", "glasses", "headphones", "cap", "cat_ears", "halo"}, "none"),
		Expression:  normalizeEnum(parsed.Expression, []string{"happy", "focused", "wink", "cool", "sleepy"}, "happy"),
		StatusText:  status,
	}, nil
}

func normalizeEnum(raw string, allowed []string, fallback string) string {
	val := strings.ToLower(strings.TrimSpace(raw))
	for _, item := range allowed {
		if val == item {
			return item
		}
	}
	return fallback
}

func normalizeHex(raw, fallback string) string {
	val := strings.TrimSpace(raw)
	if hexColorPattern.MatchString(val) {
		return strings.ToLower(val)
	}
	return fallback
}
