package identityprovider

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
)

func TestDiscoveryAdvertisesBackchannelLogout(t *testing.T) {
	service := New(newMemoryRepo(t), &memoryUsers{}, nil, nil, "test-encryption-key-32-bytes-long")
	doc := service.Discovery("https://auth.example.com")
	if !doc.BackchannelLogoutSupported || !doc.BackchannelLogoutSessionSupported {
		t.Fatalf("expected backchannel logout discovery flags true, got %+v", doc)
	}
}

func TestBackchannelLogoutDispatchesValidLogoutTokenWithoutNonce(t *testing.T) {
	var mu sync.Mutex
	receivedTokens := make([]string, 0)
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
			t.Errorf("unexpected Content-Type: %s", ct)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm failed: %v", err)
		}
		mu.Lock()
		receivedTokens = append(receivedTokens, r.PostForm.Get("logout_token"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer rp.Close()

	repo := newMemoryRepo(t)
	users := &memoryUsers{}
	audit := &oidcSecretAuditRecorder{}
	service := New(repo, users, nil, audit, "test-encryption-key-32-bytes-long")
	service.SetBackchannelHTTPClient(rp.Client())
	service.SetBackchannelLogoutSyncForTest(true)
	ctx := context.Background()
	principal := users.principal()
	repo.client.BackchannelLogoutURI = rp.URL + "/backchannel-logout"
	repo.client.BackchannelLogoutSessionRequired = true

	// Seed an active signing key and OIDC session.
	if _, _, err := service.ensureSigningKey(ctx, repo.provider); err != nil {
		t.Fatalf("ensureSigningKey failed: %v", err)
	}
	now := time.Now().UTC()
	repo.sessions["oidc-sess-1"] = domainprovider.OIDCSession{
		ID:                "oidc-sess-1",
		ProviderID:        repo.provider.ID,
		ClientID:          repo.client.ClientID,
		UserID:            principal.UserID,
		PlatformSessionID: "platform-1",
		Scopes:            []string{"openid"},
		AuthTime:          now,
		ExpiresAt:         now.Add(time.Hour),
		LastSeenAt:        now,
		CreatedAt:         now,
	}

	// NotifyPlatformSessionRevoked revokes session and posts signed logout_token.
	service.NotifyPlatformSessionRevoked(ctx, "https://auth.example.com", principal.UserID, "platform-1")

	mu.Lock()
	if len(receivedTokens) != 1 || receivedTokens[0] == "" {
		mu.Unlock()
		t.Fatalf("expected 1 logout_token, got %d", len(receivedTokens))
	}
	rawToken := receivedTokens[0]
	mu.Unlock()

	if repo.sessions["oidc-sess-1"].RevokedAt == nil {
		t.Fatalf("expected OIDC session to be revoked")
	}

	keys, err := service.cachedPublicKeys(ctx)
	if err != nil || len(keys) == 0 {
		t.Fatalf("cachedPublicKeys failed: %v", err)
	}
	parsed, err := jwt.Parse(rawToken, func(tok *jwt.Token) (any, error) {
		return keys[0].publicKey, nil
	})
	if err != nil || !parsed.Valid {
		t.Fatalf("logout_token verification failed: %v", err)
	}
	if parsed.Header["typ"] != "logout+jwt" {
		t.Fatalf("expected typ=logout+jwt, got %v", parsed.Header["typ"])
	}
	assertBackchannelLogoutClaims(t, parsed.Claims, principal.UserID, repo.client.ClientID)

	foundAudit := false
	for _, entry := range audit.entries {
		if entry.Action == "oidc.backchannel_logout" && entry.Result == "success" {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatalf("expected oidc.backchannel_logout success audit entry, got %+v", audit.entries)
	}
}

func assertBackchannelLogoutClaims(t *testing.T, tokenClaims jwt.Claims, userID, clientID string) {
	t.Helper()
	claims, ok := tokenClaims.(jwt.MapClaims)
	if !ok {
		t.Fatalf("expected logout_token map claims, got %T", tokenClaims)
	}
	if _, hasNonce := claims["nonce"]; hasNonce {
		t.Fatalf("logout_token MUST NOT contain nonce claim: %+v", claims)
	}
	if claims["iss"] != "https://auth.example.com" || claims["sub"] != userID || claims["sid"] != "oidc-sess-1" {
		t.Fatalf("unexpected logout_token claims: %+v", claims)
	}
	events, ok := claims["events"].(map[string]any)
	if !ok {
		t.Fatalf("expected events map, got %T", claims["events"])
	}
	if _, ok := events[oidcBackchannelLogoutEventURI]; !ok {
		t.Fatalf("missing backchannel-logout event URI in %+v", events)
	}
	audList, ok := claims["aud"].([]any)
	if !ok || len(audList) != 1 || audList[0] != clientID {
		t.Fatalf("unexpected aud claim: %#v", claims["aud"])
	}
}

func TestBackchannelLogoutFailureDoesNotBreakRevoke(t *testing.T) {
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer rp.Close()

	repo := newMemoryRepo(t)
	users := &memoryUsers{}
	audit := &oidcSecretAuditRecorder{}
	service := New(repo, users, nil, audit, "test-encryption-key-32-bytes-long")
	service.SetBackchannelHTTPClient(rp.Client())
	service.SetBackchannelLogoutSyncForTest(true)
	ctx := context.Background()
	principal := users.principal()
	repo.client.BackchannelLogoutURI = rp.URL + "/fail"
	if _, _, err := service.ensureSigningKey(ctx, repo.provider); err != nil {
		t.Fatalf("ensureSigningKey failed: %v", err)
	}
	now := time.Now().UTC()
	repo.sessions["oidc-sess-2"] = domainprovider.OIDCSession{
		ID:         "oidc-sess-2",
		ProviderID: repo.provider.ID,
		ClientID:   repo.client.ClientID,
		UserID:     principal.UserID,
		Scopes:     []string{"openid"},
		AuthTime:   now,
		ExpiresAt:  now.Add(time.Hour),
		LastSeenAt: now,
		CreatedAt:  now,
	}

	service.NotifyUserSessionsRevoked(ctx, "https://auth.example.com", principal.UserID)
	if repo.sessions["oidc-sess-2"].RevokedAt == nil {
		t.Fatalf("expected session revoked despite RP 500")
	}
	foundFail := false
	for _, entry := range audit.entries {
		if entry.Action == "oidc.backchannel_logout" && entry.Result == "failure" {
			foundFail = true
			break
		}
	}
	if !foundFail {
		t.Fatalf("expected failure audit entry, got %+v", audit.entries)
	}
}

func TestBackchannelLogoutPreservesOfflineAccessAndReusesClientWithoutRace(t *testing.T) {
	repo := newMemoryRepo(t)
	users := &memoryUsers{}
	service := New(repo, users, nil, nil, "test-encryption-key-32-bytes-long")
	if c1, c2 := service.backchannelHTTPClient(), service.backchannelHTTPClient(); c1 != c2 {
		t.Fatal("expected backchannelHTTPClient to reuse a single shared http.Client")
	}
	if !isBlockedBackchannelIP(net.ParseIP("169.254.169.254")) || !isBlockedBackchannelIP(net.ParseIP("0.0.0.0")) {
		t.Fatal("expected link-local and unspecified IPs to be blocked")
	}
	if isBlockedBackchannelIP(net.ParseIP("127.0.0.1")) {
		t.Fatal("expected loopback IP to remain allowed for local dev apps")
	}

	now := time.Now().UTC()
	principal := users.principal()
	repo.sessions["online-1"] = domainprovider.OIDCSession{
		ID: "online-1", ProviderID: repo.provider.ID, ClientID: repo.client.ClientID,
		UserID: principal.UserID, PlatformSessionID: "plat-1", OfflineAccess: false,
		Scopes: []string{"openid"}, AuthTime: now, ExpiresAt: now.Add(time.Hour), LastSeenAt: now, CreatedAt: now,
	}
	repo.sessions["offline-1"] = domainprovider.OIDCSession{
		ID: "offline-1", ProviderID: repo.provider.ID, ClientID: repo.client.ClientID,
		UserID: principal.UserID, PlatformSessionID: "plat-1", OfflineAccess: true,
		Scopes: []string{"openid", "offline_access"}, AuthTime: now, ExpiresAt: now.Add(time.Hour), LastSeenAt: now, CreatedAt: now,
	}
	revoked, err := repo.RevokeOIDCSessionsByPlatformSession(context.Background(), "plat-1", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(revoked) != 1 || revoked[0].ID != "online-1" {
		t.Fatalf("expected only non-offline session revoked, got %+v", revoked)
	}
	if repo.sessions["offline-1"].RevokedAt != nil {
		t.Fatal("offline_access session must survive platform browser logout")
	}

	// Concurrent async dispatches under -race must share initialized semaphore safely.
	var wg sync.WaitGroup
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer rp.Close()
	service.SetBackchannelHTTPClient(rp.Client())
	repo.client.BackchannelLogoutURI = rp.URL + "/bcl"
	if _, _, err := service.ensureSigningKey(context.Background(), repo.provider); err != nil {
		t.Fatal(err)
	}
	dispatch := service.PrepareUserSessionsRevocation(context.Background(), "https://auth.example.com", principal.UserID)
	if dispatch == nil {
		t.Fatal("expected PrepareUserSessionsRevocation to snapshot remaining offline-1 session")
	}
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dispatch(context.Background())
		}()
	}
	wg.Wait()
}
