package identityprovider

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
	userrepo "github.com/opensoha/soha/internal/repository/user"
)

type w2Users struct {
	memoryUsers
	oidcTestProofStore
	authTime time.Time
	lastSeen time.Time
	teams    []string
}

func (u *w2Users) GetAuthSessionByID(_ context.Context, sessionID string) (domainidentity.Session, error) {
	status := "active"
	if sessionID == u.revokedSessionID {
		status = "revoked"
	}
	authAt := u.authTime
	if authAt.IsZero() {
		authAt = time.Now().UTC().Add(-2 * time.Minute)
	}
	lastSeen := u.lastSeen
	if lastSeen.IsZero() {
		lastSeen = time.Now().UTC()
	}
	return domainidentity.Session{
		ID:              sessionID,
		UserID:          "user-1",
		Status:          status,
		ExpiresAt:       time.Now().UTC().Add(time.Hour),
		AuthenticatedAt: authAt,
		LastSeenAt:      lastSeen,
		AuthzVersion:    1,
		Metadata:        map[string]any{"mfa": true},
	}, nil
}

func (u *w2Users) ListTeams(context.Context, string) ([]string, error) {
	return u.teams, nil
}

func (u *w2Users) GetByID(context.Context, string) (userrepo.User, error) {
	return userrepo.User{
		ID:          "user-1",
		Username:    "ada.lovelace",
		DisplayName: "Ada Lovelace",
		Email:       "ada@example.com",
		Status:      "active",
	}, nil
}

type staleCodeReadRepo struct {
	*memoryRepo
}

func (r staleCodeReadRepo) GetAuthorizationCode(ctx context.Context, hash string, now time.Time) (domainprovider.AuthorizationCode, error) {
	code, err := r.memoryRepo.GetAuthorizationCode(ctx, hash, now)
	code.ConsumedAt = nil
	return code, err
}

func TestW2OIDCCodeReplayRevokesSessionAndRefreshFamily(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo(t)
	repo.client.AllowedGrantTypes = []string{"authorization_code", "refresh_token"}
	repo.client.AllowedScopes = append(repo.client.AllowedScopes, "offline_access")
	users := &w2Users{teams: []string{"eng"}}
	audit := &oidcSecretAuditRecorder{}
	service := New(repo, users, nil, audit, "test-encryption-key-32-bytes-long")

	const verifier = "0123456789abcdefghijklmnopqrstuvwxyz-._~REPLAY0"
	auth, err := service.Authorize(ctx, "https://soha.example", users.principal(), domainprovider.AuthorizeInput{
		ResponseType: "code", ClientID: "client-1", RedirectURI: "https://app.example/callback",
		Scope: "openid offline_access", CodeChallenge: pkceChallenge(verifier), CodeChallengeMethod: "S256",
		PlatformSessionID: "platform-1",
	})
	if err != nil {
		t.Fatalf("Authorize: %v", err)
	}
	input := domainprovider.TokenInput{
		GrantType: "authorization_code", Code: auth.Code, RedirectURI: "https://app.example/callback",
		ClientID: "client-1", ClientSecret: "secret-1", CodeVerifier: verifier,
	}
	for _, tc := range []struct {
		name   string
		change func(*domainprovider.TokenInput)
	}{
		{"client mismatch", func(i *domainprovider.TokenInput) { repo.client.ClientID, i.ClientID = "client-2", "client-2" }},
		{"redirect mismatch", func(i *domainprovider.TokenInput) { i.RedirectURI = "https://app.example/other" }},
		{"PKCE mismatch", func(i *domainprovider.TokenInput) { i.CodeVerifier = verifier + "x" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() { repo.client.ClientID = input.ClientID }()
			bad := input
			tc.change(&bad)
			_, err := service.Token(ctx, "https://soha.example", bad)
			assertW2OAuthError(t, err, "invalid_grant")
			if repo.codes[hashToken(auth.Code)].ConsumedAt != nil || len(repo.sessions) != 0 || len(repo.refreshTokens) != 0 {
				t.Fatal("invalid request consumed the code or created session state")
			}
		})
	}
	tokens, err := service.Token(ctx, "https://soha.example", input)
	if err != nil {
		t.Fatalf("initial Token: %v", err)
	}

	badReplay := input
	badReplay.CodeVerifier += "x"
	_, err = service.Token(ctx, "https://soha.example", badReplay)
	assertW2OAuthError(t, err, "invalid_grant")
	if _, err := service.UserInfo(ctx, "https://soha.example", tokens.AccessToken); err != nil {
		t.Fatalf("invalid replay revoked the session: %v", err)
	}

	// A competing exchange can read the code before the first exchange commits.
	contender := service.ForTransaction(staleCodeReadRepo{repo}, audit)
	_, err = contender.Token(ctx, "https://soha.example", input)
	assertW2OAuthError(t, err, "invalid_grant")
	if len(repo.sessions) != 1 || len(repo.refreshTokens) != 1 {
		t.Fatal("competing exchange created a second session or refresh token")
	}
	foundAudit := false
	for _, entry := range audit.entries {
		if entry.Action == "oidc.code.replay" {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatalf("expected oidc.code.replay audit entry, got %#v", audit.entries)
	}
	if _, err := service.UserInfo(ctx, "https://soha.example", tokens.AccessToken); err == nil {
		t.Fatal("access token remained usable after authorization code replay")
	}
	info, err := service.Introspect(ctx, "https://soha.example", tokens.RefreshToken, domainprovider.ClientAuthInput{ClientID: "client-1", ClientSecret: "secret-1"})
	if err != nil || info.Active {
		t.Fatalf("refresh token introspect after code replay = %+v, err=%v; want inactive", info, err)
	}
	_, err = service.Token(ctx, "https://soha.example", input)
	assertW2OAuthError(t, err, "invalid_grant")
}

func assertW2OAuthError(t *testing.T, err error, code string) {
	t.Helper()
	var oauthErr *domainprovider.OAuthError
	if !errors.As(err, &oauthErr) || oauthErr.Code != code || oauthErr.HTTPStatus != 400 {
		t.Fatalf("OAuth error = %v, want 400 %s", err, code)
	}
}

func TestW2OIDCPKCERejectsVerifierWithoutChallenge(t *testing.T) {
	const verifier = "0123456789abcdefghijklmnopqrstuvwxyz-._~PKCE"
	for _, input := range []string{verifier, " "} {
		assertW2OAuthError(t, verifyPKCE(domainprovider.AuthorizationCode{}, input), "invalid_grant")
	}
	if err := verifyPKCE(domainprovider.AuthorizationCode{}, ""); err != nil {
		t.Fatalf("verifyPKCE without a challenge or verifier: %v", err)
	}
}

func TestW2OIDCLogoutConfirmationValidity(t *testing.T) {
	service := New(nil, nil, nil, nil, "test-encryption-key-32-bytes-long")
	const session = "platform-1"
	for _, issuedAt := range []time.Time{time.Now().Add(-6 * time.Minute), time.Now().Add(time.Minute)} {
		timestamp := strconv.FormatInt(issuedAt.Unix(), 10)
		mac := service.SignReauthCookie(oidcLogoutConfirmationFlow, timestamp+"|"+session)
		token := timestamp + "." + base64.RawURLEncoding.EncodeToString(mac)
		if service.VerifyOIDCLogoutConfirmation(session, token) {
			t.Fatalf("accepted confirmation issued at %s", issuedAt)
		}
	}
}

func TestW2OIDCTokenTypeIsolationAndStandardClaims(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo(t)
	repo.client.AllowedScopes = []string{"openid", "profile", "email", "roles", "groups", "offline_access"}
	repo.client.AllowedGrantTypes = []string{"authorization_code", "refresh_token"}
	authAt := time.Now().UTC().Add(-5 * time.Minute).Truncate(time.Second)
	users := &w2Users{authTime: authAt, lastSeen: time.Now().UTC(), teams: []string{"platform", "security"}}
	service := New(repo, users, nil, nil, "test-encryption-key-32-bytes-long")

	const verifier = "0123456789abcdefghijklmnopqrstuvwxyz-._~CLAIMS0"
	const rawState = "  opaque-state-with-spaces  "
	const rawNonce = "  opaque-nonce-with-spaces  "
	auth, err := service.Authorize(ctx, "https://soha.example", users.principal(), domainprovider.AuthorizeInput{
		ResponseType: "code", ClientID: "client-1", RedirectURI: "https://app.example/callback",
		Scope: "openid profile email groups offline_access", State: rawState, Nonce: rawNonce,
		CodeChallenge: pkceChallenge(verifier), CodeChallengeMethod: "S256", PlatformSessionID: "platform-1",
	})
	if err != nil || auth.State != rawState {
		t.Fatalf("Authorize = (%+v, %v), want state %q", auth, err, rawState)
	}
	tokens, err := service.Token(ctx, "https://soha.example", domainprovider.TokenInput{
		GrantType: "authorization_code", Code: auth.Code, RedirectURI: "https://app.example/callback",
		ClientID: "client-1", ClientSecret: "secret-1", CodeVerifier: verifier,
	})
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	assertW2TokenHeadersAndIDClaims(t, tokens, rawNonce, authAt)
	assertW2TokenIsolationUserInfoAndRefresh(t, ctx, service, tokens)
}

func assertW2TokenHeadersAndIDClaims(t *testing.T, tokens domainprovider.TokenResponse, rawNonce string, authAt time.Time) {
	t.Helper()
	accessUnverified, _, err := jwt.NewParser().ParseUnverified(tokens.AccessToken, jwt.MapClaims{})
	if err != nil || accessUnverified.Header["typ"] != "at+jwt" || accessUnverified.Header["alg"] != "RS256" {
		t.Fatalf("access token header = %#v, err=%v", accessUnverified, err)
	}
	idClaimsMap := jwt.MapClaims{}
	idUnverified, _, err := jwt.NewParser().ParseUnverified(tokens.IDToken, idClaimsMap)
	if err != nil || idUnverified.Header["typ"] != "JWT" || idUnverified.Header["alg"] != "RS256" {
		t.Fatalf("ID token header = %#v, err=%v", idUnverified, err)
	}
	if _, hasNBF := idClaimsMap["nbf"]; hasNBF {
		t.Fatalf("ID token must omit nbf claim, got %#v", idClaimsMap["nbf"])
	}
	authTimeFloat, ok := idClaimsMap["auth_time"].(float64)
	if !ok || int64(authTimeFloat) != authAt.Unix() {
		t.Fatalf("auth_time = %v, want %d (AuthenticatedAt)", idClaimsMap["auth_time"], authAt.Unix())
	}
	if idClaimsMap["nonce"] != rawNonce || idClaimsMap["azp"] != "client-1" || idClaimsMap["at_hash"] != computeOIDCATHash(tokens.AccessToken) || idClaimsMap["preferred_username"] != "ada.lovelace" || idClaimsMap["email_verified"] != true || idClaimsMap["acr"] != "urn:soha:acr:mfa" {
		t.Fatalf("unexpected ID token claims: %#v", idClaimsMap)
	}
}

func assertW2TokenIsolationUserInfoAndRefresh(t *testing.T, ctx context.Context, service *Service, tokens domainprovider.TokenResponse) {
	t.Helper()
	if _, err := service.UserInfo(ctx, "https://soha.example", tokens.IDToken); err == nil {
		t.Fatal("UserInfo accepted ID token")
	}
	if _, err := service.EndSession(ctx, "https://soha.example", domainprovider.EndSessionInput{
		IDTokenHint: tokens.AccessToken, CurrentUserID: "user-1", CurrentSessionID: "platform-1",
	}); err == nil {
		t.Fatal("EndSession accepted access token as id_token_hint")
	}
	info, err := service.UserInfo(ctx, "https://soha.example", tokens.AccessToken)
	if err != nil || info.PreferredUsername != "ada.lovelace" || info.EmailVerified == nil || !*info.EmailVerified || len(info.Groups) != 3 {
		t.Fatalf("UserInfo = (%#v, %v)", info, err)
	}
	intro, err := service.Introspect(ctx, "https://soha.example", tokens.RefreshToken, domainprovider.ClientAuthInput{ClientID: "client-1", ClientSecret: "secret-1"})
	if err != nil || !intro.Active || intro.TokenType != "refresh_token" {
		t.Fatalf("refresh Introspect = %+v, err=%v", intro, err)
	}
	narrowed, err := service.Token(ctx, "https://soha.example", domainprovider.TokenInput{
		GrantType: "refresh_token", RefreshToken: tokens.RefreshToken, Scope: "openid email",
		ClientID: "client-1", ClientSecret: "secret-1",
	})
	if err != nil || narrowed.Scope != "email openid" {
		t.Fatalf("narrowed refresh = %+v, err=%v", narrowed, err)
	}
	_, err = service.Token(ctx, "https://soha.example", domainprovider.TokenInput{
		GrantType: "refresh_token", RefreshToken: narrowed.RefreshToken, Scope: "openid roles",
		ClientID: "client-1", ClientSecret: "secret-1",
	})
	var scopeErr *domainprovider.OAuthError
	if !errors.As(err, &scopeErr) || scopeErr.Code != "invalid_scope" {
		t.Fatalf("scope escalation error = %#v (%v), want invalid_scope", scopeErr, err)
	}
	retried, err := service.Token(ctx, "https://soha.example", domainprovider.TokenInput{
		GrantType: "refresh_token", RefreshToken: narrowed.RefreshToken, Scope: "openid",
		ClientID: "client-1", ClientSecret: "secret-1",
	})
	if err != nil || retried.RefreshToken == "" || retried.RefreshToken == narrowed.RefreshToken {
		t.Fatalf("retry after invalid_scope: scope=%q, err=%v", retried.Scope, err)
	}
}

func TestW2OIDCEndSessionExpiredHintAndOwnership(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo(t)
	users := &w2Users{}
	service := New(repo, users, nil, nil, "test-encryption-key-32-bytes-long")
	key, priv, err := service.ensureSigningKey(ctx, repo.provider)
	if err != nil {
		t.Fatalf("ensureSigningKey: %v", err)
	}
	past := time.Now().UTC().Add(-2 * time.Hour)
	repo.sessions["oidc-sess-1"] = domainprovider.OIDCSession{
		ID: "oidc-sess-1", ProviderID: repo.provider.ID, ClientID: "client-1", UserID: "user-1",
		PlatformSessionID: "platform-1", PlatformSessionBound: true, ExpiresAt: time.Now().UTC().Add(time.Hour),
	}
	expiredClaims := newOIDCTokenClaims(domainprovider.TokenTypeID, "https://soha.example", "client-1", users.principal(), "oidc-sess-1", past, past, 300, false)
	expiredIDToken, err := signOIDCToken(key.Algorithm, priv, key.KeyID, oidcIDTokenHeaderTyp, expiredClaims)
	if err != nil {
		t.Fatalf("sign expired ID token: %v", err)
	}

	// Mismatched authenticated caller cannot log out another user's session.
	if _, err := service.EndSession(ctx, "https://soha.example", domainprovider.EndSessionInput{
		IDTokenHint: expiredIDToken, PostLogoutRedirectURI: "https://app.example/logout", CurrentUserID: "attacker", CurrentSessionID: "attacker-sess",
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("cross-user EndSession error = %v, want ErrAccessDenied", err)
	}

	// Expired id_token_hint is accepted for the rightful owner and revokes both OIDC & platform sessions.
	res, err := service.EndSession(ctx, "https://soha.example", domainprovider.EndSessionInput{
		IDTokenHint: expiredIDToken, PostLogoutRedirectURI: "https://app.example/logout", State: "done",
		CurrentUserID: "user-1", CurrentSessionID: "platform-1",
	})
	if err != nil || !res.ClearCookies || res.RedirectURI != "https://app.example/logout" || res.State != "done" {
		t.Fatalf("EndSession with expired hint = %+v, err=%v", res, err)
	}
	if users.revokedSessionID != "platform-1" {
		t.Fatalf("revoked platform session = %q, want platform-1", users.revokedSessionID)
	}

	// No id_token_hint logout clears current caller session without redirect.
	users.revokedSessionID = ""
	res, err = service.EndSession(ctx, "https://soha.example", domainprovider.EndSessionInput{
		CurrentUserID: "user-1", CurrentSessionID: "platform-2",
	})
	if err != nil || !res.ClearCookies || users.revokedSessionID != "platform-2" {
		t.Fatalf("no-hint EndSession = %+v, revoked=%q, err=%v", res, users.revokedSessionID, err)
	}
}

func TestW2OIDCES256AndRedirectValidationAndPublicRevokeAndSecretBounds(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepo(t)
	repo.provider.Config = map[string]any{"signingAlgorithm": "ES256"}
	users := &w2Users{authTime: time.Now().UTC().Add(-10 * time.Minute), lastSeen: time.Now().UTC()}
	service := New(repo, users, identityProviderTestPermissions(), nil, "test-encryption-key-32-bytes-long")

	jwks, err := service.JWKS(ctx)
	if err != nil || len(jwks.Keys) != 0 {
		t.Fatalf("initial JWKS = (%d, %v), want 0", len(jwks.Keys), err)
	}
	if _, _, err := service.ensureSigningKey(ctx, repo.provider); err != nil {
		t.Fatalf("ensureSigningKey ES256: %v", err)
	}
	jwks, err = service.JWKS(ctx)
	if err != nil || len(jwks.Keys) != 1 || jwks.Keys[0]["alg"] != "ES256" || jwks.Keys[0]["kty"] != "EC" {
		t.Fatalf("ES256 JWKS = %#v, err=%v", jwks.Keys, err)
	}

	const verifier = "0123456789abcdefghijklmnopqrstuvwxyz-._~MAXAGE0"
	_, err = service.Authorize(ctx, "https://soha.example", users.principal(), domainprovider.AuthorizeInput{
		ResponseType: "code", ClientID: "client-1", RedirectURI: "https://app.example/callback", Scope: "openid",
		MaxAge: "60", CodeChallenge: pkceChallenge(verifier), CodeChallengeMethod: "S256", PlatformSessionID: "platform-1",
	})
	var reauthErr *domainprovider.AuthorizeReauthError
	if !errors.As(err, &reauthErr) {
		t.Fatalf("stale AuthenticatedAt with fresh LastSeenAt error = %v, want AuthorizeReauthError", err)
	}

	assertW2RedirectAndPKCEAndPublicRevoke(t, ctx, repo, users, service, verifier)
}

func assertW2RedirectAndPKCEAndPublicRevoke(t *testing.T, ctx context.Context, repo *memoryRepo, users *w2Users, service *Service, verifier string) {
	t.Helper()
	for _, bad := range []string{
		"https://user:pass@app.example/cb",
		"https://app.example/a\\b",
		"https://app.example/cb#frag",
		"https://app.example/../secret",
		"https://app.example/cb\r\n",
	} {
		if validRedirectURI(bad) {
			t.Fatalf("validRedirectURI(%q) = true, want false", bad)
		}
	}
	pubClient := domainprovider.OIDCClient{ClientType: domainprovider.OIDCClientTypePublic, RedirectURIs: []string{"http://127.0.0.1/cb", "http://[::1]/cb"}}
	confClient := domainprovider.OIDCClient{ClientType: domainprovider.OIDCClientTypeConfidential, RedirectURIs: []string{"http://127.0.0.1/cb"}}
	if !redirectURIAllowed(pubClient, "http://127.0.0.1:49152/cb") || !redirectURIAllowed(pubClient, "http://[::1]:55555/cb") || redirectURIAllowed(confClient, "http://127.0.0.1:49152/cb") {
		t.Fatal("unexpected RFC 8252 loopback port redirect behavior")
	}

	repo.client.RequirePKCE = false
	users.authTime = time.Now().UTC()
	_, err := service.Authorize(ctx, "https://soha.example", users.principal(), domainprovider.AuthorizeInput{
		ResponseType: "code", ClientID: "client-1", RedirectURI: "https://app.example/callback", Scope: "openid",
		CodeChallenge: pkceChallenge(verifier), CodeChallengeMethod: "", PlatformSessionID: "platform-1",
	})
	var redirectErr *domainprovider.AuthorizeRedirectError
	if !errors.As(err, &redirectErr) || redirectErr.Code != "invalid_request" {
		t.Fatalf("plain PKCE when RequirePKCE=false error = %v, want invalid_request", err)
	}

	repo.client.ClientType, repo.client.ClientSecretHash, repo.client.RequirePKCE = domainprovider.OIDCClientTypePublic, "", true
	auth, err := service.Authorize(ctx, "https://soha.example", users.principal(), domainprovider.AuthorizeInput{
		ResponseType: "code", ClientID: "client-1", RedirectURI: "https://app.example/callback", Scope: "openid",
		CodeChallenge: pkceChallenge(verifier), CodeChallengeMethod: "S256", PlatformSessionID: "platform-1",
	})
	if err != nil {
		t.Fatalf("public Authorize: %v", err)
	}
	pubTokens, err := service.Token(ctx, "https://soha.example", domainprovider.TokenInput{
		GrantType: "authorization_code", Code: auth.Code, RedirectURI: "https://app.example/callback",
		ClientID: "client-1", CodeVerifier: verifier,
	})
	if err != nil {
		t.Fatalf("public Token: %v", err)
	}
	if err := service.Revoke(ctx, "https://soha.example", pubTokens.AccessToken, domainprovider.ClientAuthInput{ClientID: "client-1"}); err != nil {
		t.Fatalf("public client Revoke: %v", err)
	}
	if _, err := service.UserInfo(ctx, "https://soha.example", pubTokens.AccessToken); err == nil {
		t.Fatal("public client revoked token remained active")
	}
	if err := validateOIDCClientSecretLength(strings.Repeat("a", 73)); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("secret > 72 bytes error = %v, want ErrInvalidArgument", err)
	}
}
