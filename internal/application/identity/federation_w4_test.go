package identity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"github.com/opensoha/soha/internal/platform/apperrors"
	userrepo "github.com/opensoha/soha/internal/repository/user"
	"golang.org/x/oauth2"
)

type w4FederationRepo struct {
	*loginMappingUserRepo
	suppressions map[string]bool
}

type federationRolePermissions map[string][]string

func (permissions federationRolePermissions) ListRolePermissions(context.Context) (map[string][]string, error) {
	return permissions, nil
}

func newW4FederationRepo() *w4FederationRepo {
	return &w4FederationRepo{
		loginMappingUserRepo: newLoginMappingUserRepo(),
		suppressions:         map[string]bool{},
	}
}

func (r *w4FederationRepo) HasActiveLinkSuppression(_ context.Context, userID, providerType, providerID, providerUserID string) (bool, error) {
	return r.suppressions[userID+"|"+providerType+"|"+providerID+"|"+providerUserID], nil
}

func (r *w4FederationRepo) FindByLogin(_ context.Context, login string) (userrepo.User, error) {
	lower := strings.ToLower(strings.TrimSpace(login))
	for _, u := range r.usersByID {
		if strings.EqualFold(u.Username, lower) || strings.EqualFold(u.Email, lower) {
			return u, nil
		}
	}
	return userrepo.User{}, userrepo.ErrNotFound
}

func newW4Service(repo *w4FederationRepo) *Service {
	svc, err := New(Dependencies{
		Config: cfgpkg.AuthConfig{JWT: cfgpkg.JWTConfig{
			Secret: "w4-test-secret", Issuer: "soha-test", AccessTTL: time.Minute, RefreshTTL: time.Hour,
		}},
		Accounts: repo, Passwords: repo, Authorization: repo,
		RoleBindings: repo, TeamBindings: repo, Identities: repo,
		Sessions: repo, SessionAdmin: repo, EphemeralTokens: repo,
	})
	if err != nil {
		panic(err)
	}
	return svc
}

func TestW4IdentifierOnlyRefusesSilentEmailMergeAndDisambiguatesUsername(t *testing.T) {
	ctx := context.Background()
	repo := newW4FederationRepo()
	repo.usersByID["local-1"] = userrepo.User{
		ID: "local-1", Username: "ada", Email: "ada@example.com", DisplayName: "Ada Local", Status: "active", Preferences: map[string]any{},
	}
	repo.emailToID["ada@example.com"] = "local-1"
	svc := newW4Service(repo)

	// #nosec G101 -- Test fixture OAuth client settings, not real credentials.
	provider := domainsettings.LoginProviderSettings{ID: "oidc-main", Type: "oidc", Enabled: true}
	_, err := svc.reconcileOIDCUser(ctx, oidcProfile{
		Sub: "oidc-sub-1", Email: "ada@example.com", EmailVerified: true, Name: "Ada OIDC",
	}, provider)
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("identifier_only email collision error = %v, want ErrConflict", err)
	}
	if _, linked := repo.identities["oidc|oidc-main|oidc-sub-1"]; linked {
		t.Fatal("identifier_only collision unexpectedly linked identity")
	}

	// Username collision without email collision gets disambiguated with a random suffix.
	principal, err := svc.reconcileOIDCUser(ctx, oidcProfile{
		Sub: "oidc-sub-2", Email: "ada-new@example.com", EmailVerified: true, PreferredUsername: "ada", Name: "Ada Two",
	}, provider)
	if err != nil {
		t.Fatalf("reconcileOIDCUser() error = %v", err)
	}
	created := repo.usersByID[principal.UserID]
	if created.Username == "ada" || !strings.HasPrefix(created.Username, "ada-") {
		t.Fatalf("disambiguated username = %q, want ada-<hex>", created.Username)
	}
}

func TestW4EmailVerifiedLinkPolicyGuards(t *testing.T) {
	ctx := context.Background()
	// #nosec G101 -- Test fixture OAuth client settings, not real credentials.
	provider := domainsettings.LoginProviderSettings{
		ID: "oidc-main", Type: "oidc", Enabled: true,
		UserMatchingMode: domainsettings.UserMatchingModeEmailVerifiedLink,
	}

	t.Run("unverified external email cannot link", func(t *testing.T) {
		for _, providerType := range []string{"feishu", "dingtalk", "wecom", "saml"} {
			t.Run(providerType, func(t *testing.T) {
				repo := newW4FederationRepo()
				repo.usersByID["u1"] = userrepo.User{ID: "u1", Email: "owner@example.com", Status: "active"}
				repo.emailToID["owner@example.com"] = "u1"
				external := provider
				external.Type = providerType
				_, err := newW4Service(repo).reconcileExternalUser(ctx, external, genericProfile{ID: "external", Email: "owner@example.com"})
				if !errors.Is(err, apperrors.ErrConflict) || len(repo.identities) != 0 {
					t.Fatalf("unverified email was accepted: %v", err)
				}
			})
		}
	})

	t.Run("unverified OIDC email cannot link", func(t *testing.T) {
		repo := newW4FederationRepo()
		repo.usersByID["u1"] = userrepo.User{ID: "u1", Username: "alice", Email: "alice@example.com", Status: "active", Preferences: map[string]any{}}
		repo.emailToID["alice@example.com"] = "u1"
		svc := newW4Service(repo)

		_, err := svc.reconcileOIDCUser(ctx, oidcProfile{
			Sub: "sub-unverified", Email: "alice@example.com", EmailVerified: false, Name: "Alice",
		}, provider)
		if !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("unverified email error = %v, want ErrConflict", err)
		}
	})

	t.Run("self-edited local email is marked unverified and blocks auto-link", func(t *testing.T) {
		repo := newW4FederationRepo()
		repo.usersByID["u1"] = userrepo.User{ID: "u1", Username: "alice", Email: "old@example.com", Status: "active", Preferences: map[string]any{}}
		repo.emailToID["old@example.com"] = "u1"
		svc := newW4Service(repo)

		if _, err := svc.UpdateCurrentProfile(ctx, domainidentity.Principal{UserID: "u1"}, domainidentity.ProfileUpdate{
			DisplayName: "Alice", Email: "victim@example.com",
		}); err != nil {
			t.Fatalf("UpdateCurrentProfile() error = %v", err)
		}
		if !userEmailUnverified(repo.usersByID["u1"].Preferences) {
			t.Fatal("expected emailUnverified preference after local email change")
		}
		_, err := svc.reconcileOIDCUser(ctx, oidcProfile{
			Sub: "sub-victim", Email: "victim@example.com", EmailVerified: true, Name: "Victim",
		}, provider)
		if !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("self-edited local email auto-link error = %v, want ErrConflict", err)
		}
	})

	t.Run("suppressed link blocks auto-link", func(t *testing.T) {
		repo := newW4FederationRepo()
		repo.usersByID["u1"] = userrepo.User{ID: "u1", Username: "bob", Email: "bob@example.com", Status: "active", Preferences: map[string]any{}}
		repo.emailToID["bob@example.com"] = "u1"
		repo.suppressions["u1|oidc|oidc-main|sub-bob"] = true
		svc := newW4Service(repo)

		_, err := svc.reconcileOIDCUser(ctx, oidcProfile{
			Sub: "sub-bob", Email: "bob@example.com", EmailVerified: true, Name: "Bob",
		}, provider)
		if !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("suppressed link error = %v, want ErrAccessDenied", err)
		}
	})

	t.Run("privileged local admin cannot be auto-linked by email", func(t *testing.T) {
		repo := newW4FederationRepo()
		repo.usersByID["admin-1"] = userrepo.User{ID: "admin-1", Username: "admin", Email: "admin@example.com", Status: "active", Preferences: map[string]any{}}
		repo.emailToID["admin@example.com"] = "admin-1"
		repo.roleBindings["admin-1"] = map[string]loginMappingBinding{"admin": {source: "local"}}
		svc := newW4Service(repo)

		_, err := svc.reconcileOIDCUser(ctx, oidcProfile{
			Sub: "sub-admin", Email: "admin@example.com", EmailVerified: true, Name: "Admin",
		}, provider)
		if !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("privileged auto-link error = %v, want ErrAccessDenied", err)
		}
	})

	t.Run("ordinary active verified user succeeds", func(t *testing.T) {
		repo := newW4FederationRepo()
		repo.usersByID["u1"] = userrepo.User{ID: "u1", Username: "carol", Email: "carol@example.com", Status: "active", Preferences: map[string]any{}}
		repo.emailToID["carol@example.com"] = "u1"
		repo.roleBindings["u1"] = map[string]loginMappingBinding{"viewer": {source: "local"}}
		svc := newW4Service(repo)
		svc.permissions = appaccess.NewPermissionResolver(federationRolePermissions{"viewer": {appaccess.PermAccessUsersView}})
		t.Cleanup(func() { appaccess.SetRolePermissionMatrix(nil) })

		principal, err := svc.reconcileOIDCUser(ctx, oidcProfile{
			Sub: "sub-carol", Email: "carol@example.com", EmailVerified: true, Name: "Carol",
		}, provider)
		if err != nil {
			t.Fatalf("verified link error = %v", err)
		}
		if principal.UserID != "u1" {
			t.Fatalf("principal.UserID = %q, want u1", principal.UserID)
		}
	})

	t.Run("admin permission in a custom role blocks automatic linking", func(t *testing.T) {
		repo := newW4FederationRepo()
		repo.usersByID["u1"] = userrepo.User{ID: "u1", Email: "admin@example.com", Status: "active"}
		repo.emailToID["admin@example.com"] = "u1"
		repo.roleBindings["u1"] = map[string]loginMappingBinding{"custom": {source: "local"}}
		svc := newW4Service(repo)
		svc.permissions = appaccess.NewPermissionResolver(federationRolePermissions{
			"custom": {appaccess.ManagedActionPermission(appaccess.PermAccessRolesManage, "update")},
		})
		t.Cleanup(func() { appaccess.SetRolePermissionMatrix(nil) })
		_, err := svc.reconcileOIDCUser(ctx, oidcProfile{Sub: "external", Email: "admin@example.com", EmailVerified: true}, provider)
		if !errors.Is(err, apperrors.ErrAccessDenied) || len(repo.identities) != 0 {
			t.Fatalf("custom administrative role was eligible for automatic linking: %v", err)
		}
	})
}

func TestW4DisabledUserRejectedBeforeAnyWriteAndSyntheticEmailNeverOverwritesReal(t *testing.T) {
	ctx := context.Background()
	repo := newW4FederationRepo()
	repo.usersByID["u-disabled"] = userrepo.User{
		ID: "u-disabled", Username: "disabled_user", Email: "disabled@example.com", DisplayName: "Old Name", Status: "disabled", Preferences: map[string]any{},
	}
	repo.identities["feishu|feishu-main|ou_disabled"] = userrepo.OIDCIdentity{
		ID: "id-1", UserID: "u-disabled", ProviderType: "feishu", ProviderID: "feishu-main", ProviderUserID: "ou_disabled",
	}
	repo.usersByID["u-active"] = userrepo.User{
		ID: "u-active", Username: "stable_name", Email: "real@example.com", DisplayName: "Old Display", Status: "active", Preferences: map[string]any{},
	}
	repo.identities["feishu|feishu-main|ou_active"] = userrepo.OIDCIdentity{
		ID: "id-2", UserID: "u-active", ProviderType: "feishu", ProviderID: "feishu-main", ProviderUserID: "ou_active",
	}
	svc := newW4Service(repo)

	_, err := svc.reconcileExternalUser(ctx, domainsettings.LoginProviderSettings{ID: "feishu-main", Type: "feishu"}, genericProfile{
		ID: "ou_disabled", Name: "Mutated Name", Email: "new@example.com",
	})
	if !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("disabled user reconcile error = %v, want ErrUnauthorized", err)
	}
	if repo.usersByID["u-disabled"].DisplayName != "Old Name" {
		t.Fatalf("disabled user profile was mutated before status check: %#v", repo.usersByID["u-disabled"])
	}

	_, err = svc.reconcileExternalUser(ctx, domainsettings.LoginProviderSettings{ID: "feishu-main", Type: "feishu"}, genericProfile{
		ID: "ou_active", Name: "Updated Display", Email: "ou_active@feishu.login.local",
	})
	if err != nil {
		t.Fatalf("active user reconcile error = %v", err)
	}
	u := repo.usersByID["u-active"]
	if u.Username != "stable_name" || u.Email != "real@example.com" || u.DisplayName != "Updated Display" {
		t.Fatalf("profile invariant violated: %#v", u)
	}
}

func TestW4RoleSyncAllowlistBlocksPrivilegedByDefault(t *testing.T) {
	ctx := context.Background()
	repo := newW4FederationRepo()
	repo.roleRefs["admin"] = "admin"
	repo.roleRefs["ops"] = "ops"
	repo.roleRefs["viewer"] = "viewer"
	svc := newW4Service(repo)

	// Without AllowedSyncRoles, privileged role "admin" must be stripped.
	principal, err := svc.reconcileExternalUser(ctx, domainsettings.LoginProviderSettings{
		ID: "oauth-main", Type: "oauth2", Enabled: true,
		SyncRolesOnLogin: true, RoleSyncMode: "replace", RoleField: "roles",
	}, genericProfile{
		ID: "u-ext-1", Email: "ext1@example.com", Name: "Ext One",
		Raw: map[string]any{"roles": []any{"admin", "ops"}},
	})
	if err != nil {
		t.Fatalf("reconcileExternalUser() error = %v", err)
	}
	if _, hasAdmin := repo.roleBindings[principal.UserID]["admin"]; hasAdmin {
		t.Fatal("privileged admin role was synced without explicit AllowedSyncRoles")
	}
	if _, hasOps := repo.roleBindings[principal.UserID]["ops"]; !hasOps {
		t.Fatal("expected non-privileged ops role to be synced")
	}

	// With explicit AllowedSyncRoles=["viewer"], only "viewer" is granted.
	principal2, err := svc.reconcileExternalUser(ctx, domainsettings.LoginProviderSettings{
		ID: "oauth-main", Type: "oauth2", Enabled: true,
		SyncRolesOnLogin: true, RoleSyncMode: "replace", RoleField: "roles",
		AllowedSyncRoles: []string{"viewer"},
	}, genericProfile{
		ID: "u-ext-2", Email: "ext2@example.com", Name: "Ext Two",
		Raw: map[string]any{"roles": []any{"ops", "viewer"}},
	})
	if err != nil {
		t.Fatalf("reconcileExternalUser() allowlist error = %v", err)
	}
	roles := sortedBindingIDs(repo.roleBindings[principal2.UserID])
	if !slices.Equal(roles, []string{"viewer"}) {
		t.Fatalf("synced roles = %#v, want [viewer]", roles)
	}
}

func TestW4FederationTxBindingAndAccountLinkActorAndDefaultReturnTo(t *testing.T) {
	ctx := context.Background()
	repo := newW4FederationRepo()
	// #nosec G101 -- Test fixture OAuth client settings, not real credentials.
	provider := domainsettings.LoginProviderSettings{
		ID: "oauth-main", Type: "oauth2", Enabled: true,
		ClientID: "cid", ClientSecret: "csec",
		AuthorizeURL: "https://idp.example/auth", TokenURL: "https://idp.example/token",
		UserInfoURL: "https://idp.example/me", RedirectURL: "https://soha.example/api/v1/auth/login/oauth-main/callback",
		FrontendRedirectURL: "/login/callback",
	}
	svc := newW4Service(repo)
	svc.settings = loginProviderSettingsStub{providers: map[string]domainsettings.LoginProviderSettings{provider.ID: provider}}

	txSum := sha256.Sum256([]byte("browser-tx-token"))
	txHash := hex.EncodeToString(txSum[:])
	startCtx := domainidentity.WithFederationTxHash(ctx, txHash)

	authURL, err := svc.BeginProviderLink(startCtx, domainidentity.Principal{UserID: "user-a"}, provider.ID, "")
	if err != nil {
		t.Fatalf("BeginProviderLink() error = %v", err)
	}
	parsedAuth, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	state := parsedAuth.Query().Get("state")
	if parsedAuth.Query().Get("code_challenge_method") != "S256" || parsedAuth.Query().Get("code_challenge") == "" {
		t.Fatalf("expected outbound PKCE S256 on oauth2 login, got %s", authURL)
	}
	stored := repo.ephemeral[oauthStateKind+"|"+state]
	if stored.Payload["returnTo"] != "/portal/profile" {
		t.Fatalf("default link returnTo = %#v, want /portal/profile", stored.Payload["returnTo"])
	}

	// Missing tx cookie -> 401 unauthorized (blocks Login CSRF).
	if _, err := svc.HandleProviderCallback(ctx, provider.ID, state, "code-1"); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("missing tx cookie error = %v, want ErrUnauthorized", err)
	}

	// Re-seed state and test wrong authenticated actor on account link -> 403 access denied.
	repo.ephemeral[oauthStateKind+"|"+state] = stored
	wrongActorCtx := domainidentity.WithFederationActorUserID(domainidentity.WithFederationTxHash(ctx, txHash), "user-b")
	if _, err := svc.HandleProviderCallback(wrongActorCtx, provider.ID, state, "code-1"); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("mismatched link actor error = %v, want ErrAccessDenied", err)
	}
}

func TestW4SafeOAuthHTTPClientBlocksPrivateAndRedirects(t *testing.T) {
	client := newSafeOAuthHTTPClient()
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer httpSrv.Close()

	respHTTP, err := client.Get(httpSrv.URL)
	if respHTTP != nil {
		_ = respHTTP.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("plain HTTP loopback request err = %v, want HTTPS required error", err)
	}

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer tlsSrv.Close()

	resp1, err := client.Get(tlsSrv.URL)
	if resp1 != nil {
		_ = resp1.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("loopback HTTPS request err = %v, want SSRF blocked error", err)
	}
	resp2, err := client.Get("https://169.254.169.254/latest/meta-data/")
	if resp2 != nil {
		_ = resp2.Body.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("IMDS HTTPS request err = %v, want SSRF blocked error", err)
	}
	if err := client.CheckRedirect(&http.Request{}, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("CheckRedirect err = %v, want ErrUseLastResponse", err)
	}
}

type w4OIDCMockState struct {
	issuer          string
	discoveryHits   atomic.Int32
	gotCodeVerifier string
	tokenAZP        string
	userInfoSub     string
	callbackNonce   string
}

func newW4OIDCMockServer(t *testing.T, state *w4OIDCMockState) *httptest.Server {
	t.Helper()
	signingKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const kid = "w4-oidc-key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			state.discoveryHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer": state.issuer, "authorization_endpoint": state.issuer + "/authorize",
				"token_endpoint": state.issuer + "/token", "jwks_uri": state.issuer + "/keys",
				"userinfo_endpoint":        state.issuer + "/userinfo",
				"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
				"id_token_signing_alg_values_supported": []string{"RS256"},
			})
		case "/keys":
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
				"kty": "RSA", "use": "sig", "alg": "RS256", "kid": kid,
				"n": base64.RawURLEncoding.EncodeToString(signingKey.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(signingKey.PublicKey.E)).Bytes()),
			}}})
		case "/token":
			_ = r.ParseForm()
			state.gotCodeVerifier = r.FormValue("code_verifier")
			now := time.Now().UTC()
			claims := jwt.MapClaims{
				"iss": state.issuer, "sub": "real-sub", "aud": []string{"soha-client", "other-aud"},
				"nonce": state.callbackNonce, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
			}
			if state.tokenAZP != "" {
				claims["azp"] = state.tokenAZP
			}
			tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
			tok.Header["kid"] = kid
			signed, _ := tok.SignedString(signingKey)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok-1", "token_type": "Bearer", "expires_in": 300, "id_token": signed,
			})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub": state.userInfoSub, "email": "spoofed@example.com", "name": "Spoofed Name",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	state.issuer = srv.URL
	return srv
}

func TestW4OIDCPKCEAZPUserInfoSubAndProviderCache(t *testing.T) {
	state := &w4OIDCMockState{}
	srv := newW4OIDCMockServer(t, state)
	defer srv.Close()

	provider := domainsettings.LoginProviderSettings{
		ID: "oidc-w4", Name: "OIDC W4", Type: "oidc", Enabled: true,
		ClientID: "soha-client", ClientSecret: "secret", Issuer: state.issuer,
		RedirectURL: state.issuer + "/cb", FrontendRedirectURL: "/login/callback",
		Scopes: []string{"openid", "profile", "email"},
	}
	repo := newW4FederationRepo()
	svc := newW4Service(repo)
	svc.httpClient = srv.Client()
	svc.settings = loginProviderSettingsStub{providers: map[string]domainsettings.LoginProviderSettings{provider.ID: provider}}

	state.tokenAZP = "wrong-client"
	authURL, err := svc.BeginProviderLogin(context.Background(), provider.ID, "/")
	if err != nil {
		t.Fatalf("BeginProviderLogin() error = %v", err)
	}
	st := queryValue(t, authURL, "state")
	state.callbackNonce = queryValue(t, authURL, "nonce")
	if queryValue(t, authURL, "code_challenge_method") != "S256" {
		t.Fatalf("missing PKCE S256 in %s", authURL)
	}
	if _, err := svc.HandleProviderCallback(context.Background(), provider.ID, st, "code-azp"); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("azp mismatch error = %v, want ErrUnauthorized", err)
	}
	if state.gotCodeVerifier == "" {
		t.Fatal("expected outbound code_verifier on token exchange")
	}

	state.tokenAZP = "soha-client"
	state.userInfoSub = "different-sub"
	authURL2, err := svc.BeginProviderLogin(context.Background(), provider.ID, "/")
	if err != nil {
		t.Fatalf("second BeginProviderLogin() error = %v", err)
	}
	st2 := queryValue(t, authURL2, "state")
	state.callbackNonce = queryValue(t, authURL2, "nonce")
	if _, err := svc.HandleProviderCallback(context.Background(), provider.ID, st2, "code-ok"); err != nil {
		t.Fatalf("valid OIDC callback error = %v", err)
	}
	if state.discoveryHits.Load() != 1 {
		t.Fatalf("OIDC discovery hits = %d, want 1 (cached)", state.discoveryHits.Load())
	}
	ident, ok := repo.identities["oidc|oidc-w4|real-sub"]
	if !ok || repo.usersByID[ident.UserID].Email == "spoofed@example.com" {
		t.Fatalf("unexpected persisted oidc identity: ok=%v user=%#v", ok, repo.usersByID[ident.UserID])
	}
}

func TestW4DingTalkFeishuAndWeComFixes(t *testing.T) {
	ctx := context.Background()
	t.Run("DingTalk v1.0 JSON token exchange and x-acs header", func(t *testing.T) {
		assertW4DingTalkExchange(t, ctx)
	})
	t.Run("Feishu non-zero code rejected and tenant token cached", func(t *testing.T) {
		assertW4FeishuTenantTokenCache(t, ctx)
	})
	t.Run("WeCom authorize URL includes agentid", func(t *testing.T) {
		assertW4WeComAgentID(t)
	})
}

func assertW4DingTalkExchange(t *testing.T, ctx context.Context) {
	t.Helper()
	var gotAuthHeader string
	var gotTokenReq map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/oauth2/userAccessToken":
			_ = json.NewDecoder(r.Body).Decode(&gotTokenReq)
			_ = json.NewEncoder(w).Encode(map[string]any{"accessToken": "dt-access-1", "expireIn": 7200})
		case "/v1.0/contact/users/me":
			gotAuthHeader = r.Header.Get("x-acs-dingtalk-access-token")
			_ = json.NewEncoder(w).Encode(map[string]any{"unionId": "dt-u1", "nick": "DingUser", "email": "dt@example.com"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &Service{httpClient: srv.Client()}
	provider := domainsettings.LoginProviderSettings{
		ID: "dt-1", Type: "dingtalk", ClientID: "app-key", ClientSecret: "app-sec",
		TokenURL: srv.URL + "/v1.0/oauth2/userAccessToken", UserInfoURL: srv.URL + "/v1.0/contact/users/me",
	}
	tok, err := svc.exchangeDingTalkCode(ctx, provider, "auth-code-99")
	if err != nil || tok.AccessToken != "dt-access-1" {
		t.Fatalf("exchangeDingTalkCode() = %#v, %v", tok, err)
	}
	if gotTokenReq["clientId"] != "app-key" || gotTokenReq["code"] != "auth-code-99" || gotTokenReq["grantType"] != "authorization_code" {
		t.Fatalf("unexpected DingTalk token payload: %#v", gotTokenReq)
	}
	profile, err := svc.fetchOAuth2Profile(ctx, provider, tok)
	if err != nil || gotAuthHeader != "dt-access-1" || profile.ID != "dt-u1" || profile.Email != "dt@example.com" {
		t.Fatalf("DingTalk profile = %#v, header = %q, err = %v", profile, gotAuthHeader, err)
	}
}

func assertW4FeishuTenantTokenCache(t *testing.T, ctx context.Context) {
	t.Helper()
	var tenantHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/userinfo-err":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 99991663, "msg": "invalid token"})
		case "/userinfo-ok":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"open_id": "ou_1", "name": "Ada"}})
		case "/open-apis/auth/v3/tenant_access_token/internal":
			tenantHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "tenant_access_token": "t-tok", "expire": 7200})
		case "/open-apis/contact/v3/users/ou_1":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"user": map[string]any{"open_id": "ou_1", "department_ids": []string{"d1"}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &Service{httpClient: srv.Client(), appTokens: newAppTokenCache()}
	if _, err := svc.fetchOAuth2Profile(ctx, domainsettings.LoginProviderSettings{
		ID: "fs-1", Type: "feishu", UserInfoURL: srv.URL + "/userinfo-err",
	}, &oauth2.Token{AccessToken: "bad"}); err == nil {
		t.Fatal("expected error for Feishu non-zero code response")
	}
	p := domainsettings.LoginProviderSettings{
		ID: "fs-1", Type: "feishu", ClientID: "cid", ClientSecret: "csec",
		UserInfoURL: srv.URL + "/userinfo-ok", SyncOrgsOnLogin: true, OrganizationField: "department_ids",
	}
	for i := 0; i < 2; i++ {
		if _, err := svc.fetchOAuth2Profile(ctx, p, &oauth2.Token{AccessToken: "ok"}); err != nil {
			t.Fatalf("fetchOAuth2Profile #%d error = %v", i, err)
		}
	}
	if tenantHits.Load() != 1 {
		t.Fatalf("Feishu tenant token hits = %d, want 1 (cached)", tenantHits.Load())
	}
}

func assertW4WeComAgentID(t *testing.T) {
	t.Helper()
	raw := buildWecomAuthorizeURL(domainsettings.LoginProviderSettings{
		ID: "wecom-1", Type: "wecom", ClientID: "corp-1", AgentID: "1000002",
		AuthorizeURL: "https://open.weixin.qq.com/connect/oauth2/authorize",
		RedirectURL:  "https://soha.example/api/v1/auth/login/wecom-1/callback",
	}, "state-1")
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("agentid") != "1000002" {
		t.Fatalf("WeCom authorize URL missing agentid: %s", raw)
	}
}
