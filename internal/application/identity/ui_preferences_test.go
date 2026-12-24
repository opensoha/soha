package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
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
