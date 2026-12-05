package bootstrap

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type stubAppHostingSessionReader struct {
	session domainidentity.Session
	authz   domainidentity.AuthzState
}

func (s stubAppHostingSessionReader) GetAuthSessionByID(context.Context, string) (domainidentity.Session, error) {
	return s.session, nil
}

func (s stubAppHostingSessionReader) GetAuthzState(context.Context, string) (domainidentity.AuthzState, error) {
	return s.authz, nil
}

func TestAppHostingSessionValidatorEnforcesAuthzVersionAndSessionType(t *testing.T) {
	now := time.Now().UTC()
	baseSession := domainidentity.Session{
		ID:           "sess-1",
		UserID:       "user-1",
		ProviderType: "password",
		Status:       "active",
		ExpiresAt:    now.Add(time.Hour),
		AuthzVersion: 3,
	}
	baseAuthz := domainidentity.AuthzState{UserID: "user-1", Status: "active", AuthzVersion: 3}

	cases := []struct {
		name       string
		mutate     func(*domainidentity.Session, *domainidentity.AuthzState)
		wantActive bool
	}{
		{name: "active browser session", mutate: func(*domainidentity.Session, *domainidentity.AuthzState) {}, wantActive: true},
		{name: "stale authz version", mutate: func(s *domainidentity.Session, a *domainidentity.AuthzState) { a.AuthzVersion = 4 }, wantActive: false},
		{name: "disabled user", mutate: func(s *domainidentity.Session, a *domainidentity.AuthzState) { a.Status = "disabled" }, wantActive: false},
		{name: "cli session rejected", mutate: func(s *domainidentity.Session, _ *domainidentity.AuthzState) { s.ProviderType = "cli_v2" }, wantActive: false},
		{name: "governed AI session rejected", mutate: func(s *domainidentity.Session, _ *domainidentity.AuthzState) {
			s.AccessMode = domainidentity.CredentialAccessModeGatewayOnly
			s.GovernedAI = &domainidentity.GovernedAIBinding{Mode: domainidentity.CredentialAccessModeGatewayOnly, AIClientID: "c1", SkillID: "s1"}
		}, wantActive: false},
		{name: "expired session rejected", mutate: func(s *domainidentity.Session, _ *domainidentity.AuthzState) { s.ExpiresAt = now.Add(-time.Minute) }, wantActive: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := baseSession
			authz := baseAuthz
			tc.mutate(&sess, &authz)
			validator := appHostingSessionValidator{sessions: stubAppHostingSessionReader{session: sess, authz: authz}}
			state, err := validator.ValidateBrowserSession(context.Background(), "sess-1", "user-1")
			if err != nil {
				t.Fatalf("ValidateBrowserSession() error = %v", err)
			}
			if state.Active != tc.wantActive {
				t.Fatalf("Active = %t, want %t", state.Active, tc.wantActive)
			}
		})
	}
}

func TestCleanupExpiredAuthStateDeletesAllTargets(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	defer func() { _ = sqlDB.Close() }()

	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}

	now := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	for _, target := range authStateCleanupTargets {
		mock.ExpectExec(`DELETE FROM public\.` + target.name + ` WHERE expires_at <= \$1`).
			WithArgs(now.Add(-target.grace)).
			WillReturnResult(sqlmock.NewResult(0, 1))
	}

	cleanupExpiredAuthState(context.Background(), gdb, now, zap.NewNop())

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
