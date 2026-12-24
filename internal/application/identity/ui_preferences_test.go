package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type uiPrefsUserStore struct {
	users map[string]domainidentity.User
}

func (s *uiPrefsUserStore) FindByEmail(_ context.Context, email string) (domainidentity.User, error) {
	for _, u := range s.users {
		if u.Email == email {
			return u, nil
		}
	}
	return domainidentity.User{}, apperrors.ErrNotFound
}

func (s *uiPrefsUserStore) GetByID(_ context.Context, id string) (domainidentity.User, error) {
	u, ok := s.users[id]
	if !ok {
		return domainidentity.User{}, apperrors.ErrNotFound
	}
	return u, nil
}

func (s *uiPrefsUserStore) UpsertUser(_ context.Context, user domainidentity.User) error {
	s.users[user.ID] = user
	return nil
}

type uiPrefsTokenStore struct {
	items map[string]domainidentity.EphemeralToken
}

func (s *uiPrefsTokenStore) CreateEphemeralToken(_ context.Context, token domainidentity.EphemeralToken) error {
	s.items[token.Kind+":"+token.Token] = token
	return nil
}

func (s *uiPrefsTokenStore) GetEphemeralToken(_ context.Context, token, kind string) (domainidentity.EphemeralToken, error) {
	item, ok := s.items[kind+":"+token]
	if !ok {
		return domainidentity.EphemeralToken{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (s *uiPrefsTokenStore) ConsumeEphemeralToken(_ context.Context, token, kind string) (domainidentity.EphemeralToken, error) {
	item, ok := s.items[kind+":"+token]
	if !ok {
		return domainidentity.EphemeralToken{}, apperrors.ErrNotFound
	}
	delete(s.items, kind+":"+token)
	return item, nil
}

type uiPrefsSessionStore struct {
	byID map[string]domainidentity.Session
}

func (s *uiPrefsSessionStore) CreateSession(_ context.Context, session domainidentity.Session) error {
	s.byID[session.ID] = session
	return nil
}

func (s *uiPrefsSessionStore) GetSessionByRefreshID(_ context.Context, refreshID string) (domainidentity.Session, error) {
	for _, sess := range s.byID {
		if sess.RefreshTokenID == refreshID {
			return sess, nil
		}
	}
	return domainidentity.Session{}, apperrors.ErrNotFound
}

func (s *uiPrefsSessionStore) GetAuthSessionByID(_ context.Context, id string) (domainidentity.Session, error) {
	sess, ok := s.byID[id]
	if !ok {
		return domainidentity.Session{}, apperrors.ErrNotFound
	}
	return sess, nil
}

func (s *uiPrefsSessionStore) TouchSession(_ context.Context, _ string, _ time.Time, _ int64) error {
	return nil
}

func (s *uiPrefsSessionStore) RevokeSession(_ context.Context, id string) error {
	delete(s.byID, id)
	return nil
}

func TestUIPreferencesRoundTripAndValidation(t *testing.T) {
	repo := &uiPrefsUserStore{users: map[string]domainidentity.User{
		"u-1": {
			ID:          "u-1",
			Username:    "alice",
			Email:       "alice@example.com",
			DisplayName: "Alice",
			Status:      "active",
			Preferences: map[string]any{"phone": "13800138000"},
		},
	}}
	service := &Service{accounts: repo}
	principal := domainidentity.Principal{UserID: "u-1", UserName: "alice"}

	radius := 14
	saved, err := service.UpdateCurrentUIPreferences(context.Background(), principal, domainidentity.UIPreferences{
		ThemeMode:        "dark",
		LocaleCode:       "en_US",
		AccentColor:      "#0F7",
		LightCanvasColor: "#f8fafc",
		DarkCanvasColor:  "#09090b",
		CornerRadius:     &radius,
		ThemeColors: &domainidentity.UIPreferencesThemeColors{
			Dark: domainidentity.UIPreferencesModeColors{
				Surface: "#111827",
				Sky1:    "#22d3ee",
			},
		},
	})
	if err != nil {
		t.Fatalf("UpdateCurrentUIPreferences err = %v", err)
	}
	if saved == nil || saved.AccentColor != "#00ff77" || saved.ThemeMode != "dark" || saved.LocaleCode != "en_US" || *saved.CornerRadius != 14 {
		t.Fatalf("unexpected saved preferences: %#v", saved)
	}
	if repo.users["u-1"].Preferences["phone"] != "13800138000" {
		t.Fatalf("existing phone preference was lost: %#v", repo.users["u-1"].Preferences)
	}

	got, err := service.CurrentUIPreferences(context.Background(), principal)
	if err != nil {
		t.Fatalf("CurrentUIPreferences err = %v", err)
	}
	if got == nil || got.ThemeColors == nil || got.ThemeColors.Dark.Surface != "#111827" || got.ThemeColors.Dark.Sky1 != "#22d3ee" {
		t.Fatalf("unexpected fetched preferences: %#v", got)
	}

	badRadius := 99
	for name, bad := range map[string]domainidentity.UIPreferences{
		"bad theme":  {ThemeMode: "purple"},
		"bad locale": {LocaleCode: "fr_FR"},
		"bad color":  {AccentColor: "red;body{display:none}"},
		"bad radius": {CornerRadius: &badRadius},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := service.UpdateCurrentUIPreferences(context.Background(), principal, bad); !errors.Is(err, apperrors.ErrInvalidArgument) {
				t.Fatalf("expected ErrInvalidArgument for %s, got %v", name, err)
			}
		})
	}
}

func TestGetBrowserHandoffIncludesUserUIPreferences(t *testing.T) {
	accounts := &uiPrefsUserStore{users: map[string]domainidentity.User{
		"u-handoff": {
			ID:          "u-handoff",
			Username:    "bob",
			Email:       "bob@example.com",
			Status:      "active",
			Preferences: map[string]any{"ui": map[string]any{"themeMode": "dark", "localeCode": "en_US", "accentColor": "#8b5cf6"}},
		},
	}}
	tokens := &uiPrefsTokenStore{items: map[string]domainidentity.EphemeralToken{}}
	sessions := &uiPrefsSessionStore{byID: map[string]domainidentity.Session{
		"sess-1": {
			ID:              "sess-1",
			UserID:          "u-handoff",
			Status:          "active",
			ExpiresAt:       time.Now().UTC().Add(time.Hour),
			AuthenticatedAt: time.Now().UTC(),
		},
	}}
	service := &Service{accounts: accounts, ephemeralTokens: tokens, sessions: sessions}
	handoff, err := service.CreateBrowserHandoff(
		context.Background(),
		domainidentity.Principal{UserID: "u-handoff", UserName: "bob"},
		domainidentity.AccessContext{TokenKind: "session_access", SessionID: "sess-1"},
		domainportal.Application{ID: "app-1", Name: "Demo", LaunchURL: "https://demo.example"},
		"http://127.0.0.1:8080",
	)
	if err != nil {
		t.Fatalf("CreateBrowserHandoff err = %v", err)
	}
	loaded, err := service.GetBrowserHandoff(context.Background(), handoff.ID)
	if err != nil {
		t.Fatalf("GetBrowserHandoff err = %v", err)
	}
	if loaded.UIPreferences == nil || loaded.UIPreferences.ThemeMode != "dark" || loaded.UIPreferences.LocaleCode != "en_US" || loaded.UIPreferences.AccentColor != "#8b5cf6" {
		t.Fatalf("expected hydrated UI preferences, got %#v", loaded.UIPreferences)
	}
}

type uiPrefsAtomicUserStore struct {
	uiPrefsUserStore
	calls []struct {
		userID string
		uiJSON []byte
	}
}

func (s *uiPrefsAtomicUserStore) UpdateUserUIPreferences(_ context.Context, userID string, uiJSON []byte) error {
	s.calls = append(s.calls, struct {
		userID string
		uiJSON []byte
	}{userID: userID, uiJSON: append([]byte(nil), uiJSON...)})
	u, ok := s.users[userID]
	if !ok {
		return apperrors.ErrNotFound
	}
	if u.Preferences == nil {
		u.Preferences = map[string]any{}
	}
	if len(uiJSON) == 0 {
		delete(u.Preferences, "ui")
	} else {
		var mapped map[string]any
		if err := json.Unmarshal(uiJSON, &mapped); err != nil {
			return err
		}
		u.Preferences["ui"] = mapped
	}
	s.users[userID] = u
	return nil
}

func TestUIPreferencesUsesAtomicWriterAndOmitsEmptyThemeColors(t *testing.T) {
	store := &uiPrefsAtomicUserStore{
		uiPrefsUserStore: uiPrefsUserStore{users: map[string]domainidentity.User{
			"u-atomic": {
				ID:          "u-atomic",
				Username:    "carol",
				Email:       "carol@example.com",
				Status:      "active",
				Preferences: map[string]any{"phone": "13900139000"},
			},
		}},
	}
	service := &Service{accounts: store}
	principal := domainidentity.Principal{UserID: "u-atomic", UserName: "carol"}

	saved, err := service.UpdateCurrentUIPreferences(context.Background(), principal, domainidentity.UIPreferences{
		ThemeMode:   "light",
		LocaleCode:  "zh_CN",
		ThemeColors: &domainidentity.UIPreferencesThemeColors{},
	})
	if err != nil {
		t.Fatalf("UpdateCurrentUIPreferences err = %v", err)
	}
	if saved == nil || saved.ThemeColors != nil {
		t.Fatalf("expected empty ThemeColors to be normalized to nil, got %#v", saved)
	}
	if len(store.calls) != 1 || strings.Contains(string(store.calls[0].uiJSON), "themeColors") {
		t.Fatalf("expected single atomic write without themeColors, got %+v", store.calls)
	}
	if store.users["u-atomic"].Preferences["phone"] != "13900139000" {
		t.Fatalf("existing phone preference was lost: %#v", store.users["u-atomic"].Preferences)
	}

	cleared, err := service.UpdateCurrentUIPreferences(context.Background(), principal, domainidentity.UIPreferences{})
	if err != nil || cleared != nil {
		t.Fatalf("expected empty clear to return (nil, nil), got (%#v, %v)", cleared, err)
	}
	if len(store.calls) != 2 || len(store.calls[1].uiJSON) != 0 {
		t.Fatalf("expected atomic delete call with empty json, got %+v", store.calls[1])
	}
}

func TestDesktopAuthCallbackIncludesUserUIPreferences(t *testing.T) {
	verifier := strings.Repeat("a", 43)
	radius := 16
	accounts := &uiPrefsUserStore{users: map[string]domainidentity.User{
		"u-dark": {
			ID: "u-dark", Username: "dan", Email: "dan@example.com", Status: "active",
			Preferences: map[string]any{
				"ui": map[string]any{
					"themeMode":       "dark",
					"localeCode":      "en_US",
					"accentColor":     "#7c3aed",
					"darkCanvasColor": "#0b1020",
					"cornerRadius":    radius,
					"themeColors": map[string]any{
						"dark": map[string]any{
							"surface": "#111827",
							"sky1":    "#a855f7",
							"sky2":    "#6366f1",
							"sky3":    "#22d3ee",
						},
					},
				},
			},
		},
		"u-system": {
			ID: "u-system", Username: "eve", Email: "eve@example.com", Status: "active",
			Preferences: map[string]any{
				"ui": map[string]any{
					"themeMode":   "system",
					"localeCode":  "zh_CN",
					"accentColor": "#2563eb",
				},
			},
		},
	}}
	tokens := &uiPrefsTokenStore{items: map[string]domainidentity.EphemeralToken{}}
	service := &Service{accounts: accounts, ephemeralTokens: tokens}
	provider := domainsettings.LoginProviderSettings{ID: "soha-web", Type: "soha_web"}

	redirectDark, err := service.storeDesktopAuthCallback(
		context.Background(),
		domainidentity.Principal{UserID: "u-dark", UserName: "dan"},
		provider,
		desktopAuthCompletion{
			AttemptID:     "att-1",
			RedirectURI:   "http://127.0.0.1:49152/callback/abcdefghijklmnop",
			CodeChallenge: desktopCodeChallenge(verifier),
		},
	)
	if err != nil {
		t.Fatalf("storeDesktopAuthCallback(dark) err = %v", err)
	}
	parsedDark, err := url.Parse(redirectDark)
	if err != nil {
		t.Fatalf("parse dark redirect err = %v", err)
	}
	q := parsedDark.Query()
	if q.Get("theme") != "dark" || q.Get("lang") != "en_US" || q.Get("primary") != "7c3aed" ||
		q.Get("bg") != "0b1020" || q.Get("paper") != "111827" || q.Get("radius") != "16" ||
		q.Get("sky") != "a855f7,6366f1,22d3ee" {
		t.Fatalf("unexpected dark callback query: %v", q)
	}

	redirectSys, err := service.storeDesktopAuthCallback(
		context.Background(),
		domainidentity.Principal{UserID: "u-system", UserName: "eve"},
		provider,
		desktopAuthCompletion{
			AttemptID:     "att-2",
			RedirectURI:   "http://127.0.0.1:49152/callback/abcdefghijklmnop",
			CodeChallenge: desktopCodeChallenge(verifier),
		},
	)
	if err != nil {
		t.Fatalf("storeDesktopAuthCallback(system) err = %v", err)
	}
	parsedSys, err := url.Parse(redirectSys)
	if err != nil {
		t.Fatalf("parse system redirect err = %v", err)
	}
	qs := parsedSys.Query()
	if qs.Get("theme") != "" || qs.Get("lang") != "zh_CN" || qs.Get("primary") != "2563eb" || qs.Get("bg") != "" {
		t.Fatalf("expected system mode to omit theme/bg while keeping lang/primary, got %v", qs)
	}
}
