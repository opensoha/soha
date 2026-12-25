package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const uiPreferencesKey = "ui"

type userUIPreferencesWriter interface {
	UpdateUserUIPreferences(ctx context.Context, userID string, uiJSON []byte) error
}

func normalizeOptionalHexColor(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return "", nil
	}
	cleaned := strings.TrimPrefix(value, "#")
	if len(cleaned) == 3 {
		cleaned = string([]byte{cleaned[0], cleaned[0], cleaned[1], cleaned[1], cleaned[2], cleaned[2]})
	}
	if len(cleaned) != 6 || !isLowercaseHex(cleaned) {
		return "", fmt.Errorf("%w: invalid color %q", apperrors.ErrInvalidArgument, raw)
	}
	return "#" + cleaned, nil
}

func isLowercaseHex(value string) bool {
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func normalizeModeColors(in domainidentity.UIPreferencesModeColors) (domainidentity.UIPreferencesModeColors, error) {
	var out domainidentity.UIPreferencesModeColors
	pairs := []struct {
		src string
		dst *string
	}{
		{in.Surface, &out.Surface},
		{in.Border, &out.Border},
		{in.NavActive, &out.NavActive},
		{in.Ink, &out.Ink},
		{in.Text, &out.Text},
		{in.Muted, &out.Muted},
		{in.Success, &out.Success},
		{in.Warning, &out.Warning},
		{in.Danger, &out.Danger},
		{in.Sky1, &out.Sky1},
		{in.Sky2, &out.Sky2},
		{in.Sky3, &out.Sky3},
	}
	for _, pair := range pairs {
		normalized, err := normalizeOptionalHexColor(pair.src)
		if err != nil {
			return domainidentity.UIPreferencesModeColors{}, err
		}
		*pair.dst = normalized
	}
	return out, nil
}

func normalizeUIPreferences(in domainidentity.UIPreferences) (domainidentity.UIPreferences, error) {
	var out domainidentity.UIPreferences
	switch strings.ToLower(strings.TrimSpace(in.ThemeMode)) {
	case "":
	case "light", "dark", "system":
		out.ThemeMode = strings.ToLower(strings.TrimSpace(in.ThemeMode))
	default:
		return out, fmt.Errorf("%w: invalid themeMode %q", apperrors.ErrInvalidArgument, in.ThemeMode)
	}

	switch strings.TrimSpace(in.LocaleCode) {
	case "":
	case "zh_CN", "en_US":
		out.LocaleCode = strings.TrimSpace(in.LocaleCode)
	default:
		return out, fmt.Errorf("%w: invalid localeCode %q", apperrors.ErrInvalidArgument, in.LocaleCode)
	}

	var err error
	if out.AccentColor, err = normalizeOptionalHexColor(in.AccentColor); err != nil {
		return out, err
	}
	if out.LightCanvasColor, err = normalizeOptionalHexColor(in.LightCanvasColor); err != nil {
		return out, err
	}
	if out.DarkCanvasColor, err = normalizeOptionalHexColor(in.DarkCanvasColor); err != nil {
		return out, err
	}
	if in.CornerRadius != nil {
		r := *in.CornerRadius
		if r < 4 || r > 20 {
			return out, fmt.Errorf("%w: cornerRadius must be between 4 and 20", apperrors.ErrInvalidArgument)
		}
		out.CornerRadius = &r
	}
	if in.ThemeColors != nil {
		light, err := normalizeModeColors(in.ThemeColors.Light)
		if err != nil {
			return out, err
		}
		dark, err := normalizeModeColors(in.ThemeColors.Dark)
		if err != nil {
			return out, err
		}
		var zero domainidentity.UIPreferencesModeColors
		if light != zero || dark != zero {
			out.ThemeColors = &domainidentity.UIPreferencesThemeColors{
				Light: light,
				Dark:  dark,
			}
		}
	}
	return out, nil
}

func isEmptyUIPreferences(p domainidentity.UIPreferences) bool {
	if p.ThemeMode != "" || p.LocaleCode != "" || p.AccentColor != "" || p.LightCanvasColor != "" || p.DarkCanvasColor != "" || p.CornerRadius != nil {
		return false
	}
	if p.ThemeColors != nil {
		var zero domainidentity.UIPreferencesModeColors
		if p.ThemeColors.Light != zero || p.ThemeColors.Dark != zero {
			return false
		}
	}
	return true
}

func extractUIPreferences(preferences map[string]any) *domainidentity.UIPreferences {
	if preferences == nil {
		return nil
	}
	raw, ok := preferences[uiPreferencesKey]
	if !ok || raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var parsed domainidentity.UIPreferences
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return nil
	}
	normalized, err := normalizeUIPreferences(parsed)
	if err != nil || isEmptyUIPreferences(normalized) {
		return nil
	}
	return &normalized
}

func (s *Service) CurrentUIPreferences(ctx context.Context, principal domainidentity.Principal) (*domainidentity.UIPreferences, error) {
	userID := strings.TrimSpace(principal.UserID)
	if userID == "" {
		return nil, fmt.Errorf("%w: current user is required", apperrors.ErrUnauthorized)
	}
	user, err := s.accounts.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("%w: user not found", apperrors.ErrUnauthorized)
	}
	return extractUIPreferences(user.Preferences), nil
}

func (s *Service) UpdateCurrentUIPreferences(ctx context.Context, principal domainidentity.Principal, input domainidentity.UIPreferences) (*domainidentity.UIPreferences, error) {
	userID := strings.TrimSpace(principal.UserID)
	if userID == "" {
		return nil, fmt.Errorf("%w: current user is required", apperrors.ErrUnauthorized)
	}
	normalized, err := normalizeUIPreferences(input)
	if err != nil {
		return nil, err
	}
	empty := isEmptyUIPreferences(normalized)
	if writer, ok := s.accounts.(userUIPreferencesWriter); ok {
		var payload []byte
		if !empty {
			payload, err = json.Marshal(normalized)
			if err != nil {
				return nil, fmt.Errorf("encode ui preferences: %w", err)
			}
		}
		if err := writer.UpdateUserUIPreferences(ctx, userID, payload); err != nil {
			if errors.Is(err, apperrors.ErrNotFound) {
				return nil, fmt.Errorf("%w: user not found", apperrors.ErrUnauthorized)
			}
			return nil, fmt.Errorf("update ui preferences: %w", err)
		}
		if empty {
			return nil, nil
		}
		return &normalized, nil
	}
	user, err := s.accounts.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("%w: user not found", apperrors.ErrUnauthorized)
	}
	preferences := clonePreferences(user.Preferences)
	if empty {
		delete(preferences, uiPreferencesKey)
	} else {
		raw, err := json.Marshal(normalized)
		if err != nil {
			return nil, fmt.Errorf("encode ui preferences: %w", err)
		}
		var mapped map[string]any
		if err := json.Unmarshal(raw, &mapped); err != nil {
			return nil, fmt.Errorf("map ui preferences: %w", err)
		}
		preferences[uiPreferencesKey] = mapped
	}
	user.Preferences = preferences
	if err := s.accounts.UpsertUser(ctx, user); err != nil {
		return nil, fmt.Errorf("update ui preferences: %w", err)
	}
	if empty {
		return nil, nil
	}
	return &normalized, nil
}

func normalizeCallbackHexColor(raw string) string {
	cleaned := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "#")
	if len(cleaned) != 6 || !isLowercaseHex(cleaned) {
		return ""
	}
	return cleaned
}

func appendUIPreferencesToCallbackURL(rawURL string, prefs *domainidentity.UIPreferences) string {
	if prefs == nil {
		return rawURL
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := parsed.Query()
	setIfEmpty := func(key, value string) {
		if value != "" && q.Get(key) == "" {
			q.Set(key, value)
		}
	}
	explicitMode := ""
	if prefs.ThemeMode == "light" || prefs.ThemeMode == "dark" {
		explicitMode = prefs.ThemeMode
		setIfEmpty("theme", explicitMode)
	}
	if prefs.LocaleCode == "zh_CN" || prefs.LocaleCode == "en_US" {
		setIfEmpty("lang", prefs.LocaleCode)
	}
	setIfEmpty("primary", normalizeCallbackHexColor(prefs.AccentColor))
	if explicitMode != "" {
		if explicitMode == "light" {
			setIfEmpty("bg", normalizeCallbackHexColor(prefs.LightCanvasColor))
		} else {
			setIfEmpty("bg", normalizeCallbackHexColor(prefs.DarkCanvasColor))
		}
		if prefs.ThemeColors != nil {
			modeColors := prefs.ThemeColors.Light
			if explicitMode == "dark" {
				modeColors = prefs.ThemeColors.Dark
			}
			setIfEmpty("paper", normalizeCallbackHexColor(modeColors.Surface))
			setIfEmpty("border", normalizeCallbackHexColor(modeColors.Border))
			setIfEmpty("ink", normalizeCallbackHexColor(modeColors.Ink))
			setIfEmpty("text", normalizeCallbackHexColor(modeColors.Text))
			setIfEmpty("muted", normalizeCallbackHexColor(modeColors.Muted))
			s1 := normalizeCallbackHexColor(modeColors.Sky1)
			s2 := normalizeCallbackHexColor(modeColors.Sky2)
			s3 := normalizeCallbackHexColor(modeColors.Sky3)
			if s1 != "" && s2 != "" && s3 != "" {
				setIfEmpty("sky", s1+","+s2+","+s3)
			}
		}
	}
	if prefs.CornerRadius != nil && *prefs.CornerRadius >= 4 && *prefs.CornerRadius <= 20 {
		setIfEmpty("radius", strconv.Itoa(*prefs.CornerRadius))
	}
	parsed.RawQuery = q.Encode()
	return parsed.String()
}
