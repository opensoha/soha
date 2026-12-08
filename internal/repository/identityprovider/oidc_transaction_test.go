package identityprovider

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestOIDCCodeConsumptionAndSessionCreationShareTransaction(t *testing.T) {
	repo, mock := newOutpostSQLRepository(t)
	ctx := context.Background()
	now := time.Now().UTC()
	session := domainprovider.OIDCSession{
		ID: "session", AuthorizationCodeID: "code", ProviderID: "provider", ClientID: "client", UserID: "user",
		CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	refresh := &domainprovider.OIDCRefreshToken{ID: "refresh", SessionID: session.ID, FamilyID: "family", ExpiresAt: session.ExpiresAt}
	expectCodeLock := func(consumedAt *time.Time) {
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT consumed_at, expires_at FROM identity_authorization_codes .*FOR UPDATE`).
			WithArgs(session.AuthorizationCodeID, session.ProviderID, session.ClientID, session.UserID).
			WillReturnRows(sqlmock.NewRows([]string{"consumed_at", "expires_at"}).AddRow(consumedAt, now.Add(time.Hour)))
	}
	expectInsert := func() *sqlmock.ExpectedExec {
		expectCodeLock(nil)
		mock.ExpectExec(`UPDATE identity_authorization_codes SET consumed_at`).WithArgs(sqlmock.AnyArg(), session.AuthorizationCodeID).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(`INSERT INTO identity_oidc_sessions`).WillReturnResult(sqlmock.NewResult(0, 1))
		return mock.ExpectExec(`INSERT INTO identity_oidc_refresh_tokens`)
	}

	writeFailed := errors.New("refresh insert failed")
	expectInsert().WillReturnError(writeFailed)
	mock.ExpectRollback()
	if err := repo.CreateOIDCSession(ctx, session, refresh); !errors.Is(err, writeFailed) {
		t.Fatalf("failed refresh insert: %v", err)
	}

	expectInsert().WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := repo.CreateOIDCSession(ctx, session, refresh); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}

	expectCodeLock(&now)
	mock.ExpectExec(`UPDATE identity_oidc_sessions SET revoked_at`).WithArgs(sqlmock.AnyArg(), session.AuthorizationCodeID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE identity_oidc_refresh_tokens SET revoked_at`).WithArgs(sqlmock.AnyArg(), session.AuthorizationCodeID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	session.ID = "competing-session"
	if err := repo.CreateOIDCSession(ctx, session, refresh); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("already redeemed code: %v", err)
	}
}

func TestProxyTicketBindingFailureRollsBackWithoutConsumption(t *testing.T) {
	repo, mock := newOutpostSQLRepository(t)
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT provider_id, host, state_hash FROM identity_proxy_tickets .*FOR UPDATE`).
		WithArgs("ticket", now).
		WillReturnRows(sqlmock.NewRows([]string{"provider_id", "host", "state_hash"}).AddRow("provider", "app.example", "state"))
	mock.ExpectRollback()
	_, err := repo.ConsumeProxyTicketValidated(context.Background(), "ticket", now, func(providerID, host, stateHash string) error {
		if providerID != "provider" || host != "app.example" || stateHash != "state" {
			t.Fatalf("unexpected locked ticket binding for provider %q and host %q", providerID, host)
		}
		return apperrors.ErrUnauthorized
	})
	if !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("rejected ticket binding: %v", err)
	}
}
