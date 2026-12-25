package identityprovider

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	dbpkg "github.com/opensoha/soha/internal/infrastructure/db"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func openOIDCTestPostgres(t *testing.T) *dbpkg.Store {
	t.Helper()
	dsn := os.Getenv("SOHA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SOHA_TEST_POSTGRES_DSN not set")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	pw, _ := u.User.Password()
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port = 5432
	}
	sslmode := u.Query().Get("sslmode")
	if sslmode == "" {
		sslmode = "disable"
	}
	store, err := dbpkg.New(cfgpkg.DatabaseConfig{
		Driver: "postgres", Host: u.Hostname(), Port: port, Name: u.Path[1:],
		User: u.User.Username(), Password: pw, SSLMode: sslmode,
		MaxOpenConns: 10, MaxIdleConns: 4, ConnMaxLifetime: 5 * time.Minute,
	}, zap.NewNop())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	_, file, _, _ := runtime.Caller(0)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	require.NoError(t, store.MigrateFromFile(t.Context(), filepath.Join(repoRoot, "migrations", "postgres")))
	return store
}

func TestPostgresOIDCConsentAndBackchannelRevocation(t *testing.T) {
	store := openOIDCTestPostgres(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)

	userID := uuid.NewString()
	appID := "app-" + uuid.NewString()[:8]
	providerID := "prov-" + uuid.NewString()[:8]
	clientID := "cli-" + uuid.NewString()[:8]
	platformSessionID := "plat-" + uuid.NewString()[:8]

	require.NoError(t, store.DB().Exec(`
		INSERT INTO public.users (id, username, email, display_name, status, created_at, updated_at)
		VALUES (?::uuid, ?, ?, 'OIDC User', 'active', ?, ?)
	`, userID, "oidc-"+uuid.NewString()[:6], "oidc-"+uuid.NewString()[:6]+"@example.com", now, now).Error)
	require.NoError(t, store.DB().Exec(`
		INSERT INTO identity_applications (id, slug, name, description, status, created_at, updated_at)
		VALUES (?, ?, 'OIDC Demo App', 'desc', 'enabled', ?, ?)
	`, appID, appID, now, now).Error)
	require.NoError(t, store.DB().Exec(`
		INSERT INTO identity_providers (id, application_id, name, type, enabled, config, secret_refs, status, created_by, updated_by, created_at, updated_at)
		VALUES (?, ?, 'OIDC Provider', 'oidc', true, '{}'::jsonb, '{}'::jsonb, 'enabled', 'test', 'test', ?, ?)
	`, providerID, appID, now, now).Error)
	require.NoError(t, store.DB().Exec(`
		INSERT INTO identity_oidc_clients (id, provider_id, client_id, status, created_at, updated_at)
		VALUES (?, ?, ?, 'enabled', ?, ?)
	`, "oc-"+uuid.NewString()[:8], providerID, clientID, now, now).Error)
	require.NoError(t, store.DB().Exec(`
		INSERT INTO public.sessions (id, user_id, refresh_token_id, provider_type, status, expires_at, created_at, updated_at)
		VALUES (?, ?::uuid, ?, 'password', 'active', ?, ?, ?)
	`, platformSessionID, userID, "prt-"+uuid.NewString()[:8], now.Add(time.Hour), now, now).Error)

	repo := New(store.DB())

	// 1. UpsertOIDCUserGrant + ListActiveOIDCUserGrants UUID join works.
	_, err := repo.UpsertOIDCUserGrant(ctx, domainprovider.OIDCUserGrant{
		ID: uuid.NewString(), ProviderID: providerID, ClientID: clientID, UserID: userID,
		GrantedScopes: []string{"openid", "profile", "offline_access"}, CreatedAt: now, UpdatedAt: now,
	})
	require.NoError(t, err)

	sessOnlineID := "sid-on-" + uuid.NewString()[:8]
	sessOfflineID := "sid-off-" + uuid.NewString()[:8]
	for _, s := range []struct {
		id      string
		offline bool
	}{
		{sessOnlineID, false},
		{sessOfflineID, true},
	} {
		require.NoError(t, store.DB().Exec(`
			INSERT INTO identity_oidc_sessions (
				id, provider_id, client_id, user_id, platform_session_id, authorization_code_id,
				platform_session_bound, offline_access, scopes, auth_time, expires_at, last_seen_at, created_at
			) VALUES (?, ?, ?, ?, ?, ?, true, ?, '["openid"]'::jsonb, ?, ?, ?, ?)
		`, s.id, providerID, clientID, userID, platformSessionID, "code-"+s.id, s.offline, now, now.Add(time.Hour), now, now).Error)
		require.NoError(t, store.DB().Exec(`
			INSERT INTO identity_oidc_refresh_tokens (
				id, session_id, family_id, token_hash, expires_at, created_at
			) VALUES (?, ?, ?, ?, ?, ?)
		`, "rt-"+s.id, s.id, "fam-"+s.id, "hash-"+s.id, now.Add(time.Hour), now).Error)
	}

	apps, err := repo.ListActiveOIDCUserGrants(ctx, userID, now)
	require.NoError(t, err)
	require.Len(t, apps, 1)
	require.Equal(t, 2, apps[0].ActiveSessionCount)

	// 2. RevokeOIDCSessionsByPlatformSession preserves offline_access session.
	revokedByPlat, err := repo.RevokeOIDCSessionsByPlatformSession(ctx, platformSessionID, now)
	require.NoError(t, err)
	require.Len(t, revokedByPlat, 1)
	require.Equal(t, sessOnlineID, revokedByPlat[0].ID)

	remaining, err := repo.ListActiveOIDCSessionsByUser(ctx, userID, now)
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	require.Equal(t, sessOfflineID, remaining[0].ID)

	// 3. RevokeOIDCUserGrantAndSessions atomically revokes grant + remaining session + refresh token.
	revokedAll, err := repo.RevokeOIDCUserGrantAndSessions(ctx, userID, clientID, now)
	require.NoError(t, err)
	require.Len(t, revokedAll, 1)
	require.Equal(t, sessOfflineID, revokedAll[0].ID)

	_, err = repo.GetActiveOIDCUserGrant(ctx, userID, clientID)
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	var activeRT int
	require.NoError(t, store.DB().Raw(`SELECT COUNT(*) FROM identity_oidc_refresh_tokens WHERE session_id = ? AND revoked_at IS NULL`, sessOfflineID).Row().Scan(&activeRT))
	require.Equal(t, 0, activeRT)

	assertConcurrentOIDCConsentConsumption(t, repo, userID, providerID, clientID, platformSessionID, now)
}

func assertConcurrentOIDCConsentConsumption(t *testing.T, repo *Repository, userID, providerID, clientID, platformSessionID string, now time.Time) {
	t.Helper()
	ctx := t.Context()
	tokenHash := "consent-hash-" + uuid.NewString()
	require.NoError(t, repo.CreateOIDCConsentRequest(ctx, domainprovider.OIDCConsentRequest{
		ID: uuid.NewString(), TokenHash: tokenHash, ProviderID: providerID, ClientID: clientID,
		UserID: userID, PlatformSessionID: platformSessionID, Issuer: "https://soha.example.com",
		RedirectURI: "https://app.example.com/cb", ResponseMode: "query",
		Scopes: []string{"openid"}, AuthTime: now, ExpiresAt: now.Add(5 * time.Minute), CreatedAt: now,
	}))
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = repo.ConsumeOIDCConsentRequest(ctx, tokenHash, userID, now)
		}(i)
	}
	wg.Wait()
	var winners, losers int
	for _, cerr := range errs {
		if cerr == nil {
			winners++
		} else if errors.Is(cerr, apperrors.ErrConflict) || errors.Is(cerr, apperrors.ErrNotFound) {
			losers++
		} else {
			t.Fatalf("unexpected consent consume error: %v", cerr)
		}
	}
	require.Equal(t, 1, winners)
	require.Equal(t, 3, losers)
}
