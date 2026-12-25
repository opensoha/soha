package identityprovider

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestAuthorizeConsentPolicyAndGrantLifecycle(t *testing.T) {
	repo := newMemoryRepo(t)
	users := &memoryUsers{}
	service := New(repo, users, nil, &oidcSecretAuditRecorder{}, "test-encryption-key-32-bytes-long")
	ctx := context.Background()
	principal := users.principal()
	challenge := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"

	assertOIDCConsentSkipPolicy(t, ctx, service, repo, principal, challenge)
	assertFirstOIDCConsentGrant(t, ctx, service, repo, principal, challenge)

	// 3. Subsequent first_time request with same scopes skips consent.
	repeat, err := service.Authorize(ctx, "https://auth.example.com", principal, domainprovider.AuthorizeInput{
		ResponseType:        "code",
		ClientID:            repo.client.ClientID,
		RedirectURI:         repo.client.RedirectURIs[0],
		Scope:               "openid profile",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		PlatformSessionID:   "platform-1",
	})
	if err != nil || repeat.Code == "" {
		t.Fatalf("repeat first_time with covered scopes failed: %+v err=%v", repeat, err)
	}

	// 4. Expanded scope re-prompts consent and surfaces previously granted scopes.
	var consentErr *domainprovider.AuthorizeConsentError
	_, err = service.Authorize(ctx, "https://auth.example.com", principal, domainprovider.AuthorizeInput{
		ResponseType:        "code",
		ClientID:            repo.client.ClientID,
		RedirectURI:         repo.client.RedirectURIs[0],
		Scope:               "openid profile email",
		State:               "s-expand",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		PlatformSessionID:   "platform-1",
	})
	if !errors.As(err, &consentErr) {
		t.Fatalf("expanded scope expected AuthorizeConsentError, got %v", err)
	}
	expandedView, err := service.InspectOIDCConsent(ctx, principal, consentErr.ConsentToken)
	if err != nil || len(expandedView.PreviouslyGrantedScopes) != 2 {
		t.Fatalf("expected previously granted scopes [openid profile], got %+v err=%v", expandedView, err)
	}

	// Deny returns access_denied.
	denied, err := service.DecideOIDCConsent(ctx, principal, domainprovider.OIDCConsentDecisionInput{
		ConsentToken: consentErr.ConsentToken,
		Decision:     "deny",
	})
	if err != nil || denied.Status != "denied" || !strings.Contains(denied.RedirectURL, "error=access_denied") {
		t.Fatalf("deny decision unexpected: %+v err=%v", denied, err)
	}

	// 5. always policy prompts every time even when scopes are already granted.
	repo.client.ConsentPolicy = domainprovider.OIDCConsentPolicyAlways
	_, err = service.Authorize(ctx, "https://auth.example.com", principal, domainprovider.AuthorizeInput{
		ResponseType:        "code",
		ClientID:            repo.client.ClientID,
		RedirectURI:         repo.client.RedirectURIs[0],
		Scope:               "openid profile",
		ResponseMode:        "form_post",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		PlatformSessionID:   "platform-1",
	})
	if !errors.As(err, &consentErr) {
		t.Fatalf("always policy expected AuthorizeConsentError, got %v", err)
	}
	denyFormPost, err := service.DecideOIDCConsent(ctx, principal, domainprovider.OIDCConsentDecisionInput{
		ConsentToken: consentErr.ConsentToken,
		Decision:     "deny",
	})
	if err != nil || denyFormPost.ResponseMode != "form_post" || denyFormPost.FormFields["error"] != "access_denied" {
		t.Fatalf("form_post deny unexpected: %+v err=%v", denyFormPost, err)
	}

	// 6. List and revoke authorized app.
	apps, err := service.ListUserOIDCGrants(ctx, principal)
	if err != nil || len(apps) != 1 || apps[0].ClientID != repo.client.ClientID {
		t.Fatalf("ListUserOIDCGrants unexpected: %+v err=%v", apps, err)
	}
	if err := service.RevokeUserOIDCGrant(ctx, "https://auth.example.com", principal, repo.client.ClientID); err != nil {
		t.Fatalf("RevokeUserOIDCGrant failed: %v", err)
	}
	appsAfter, err := service.ListUserOIDCGrants(ctx, principal)
	if err != nil || len(appsAfter) != 0 {
		t.Fatalf("expected 0 grants after revoke, got %+v err=%v", appsAfter, err)
	}
}

func assertOIDCConsentSkipPolicy(t *testing.T, ctx context.Context, service *Service, repo *memoryRepo, principal domainidentity.Principal, challenge string) {
	t.Helper()
	// skip policy issues code directly; prompt=consent forces consent even on skip.
	repo.client.ConsentPolicy = domainprovider.OIDCConsentPolicySkip
	direct, err := service.Authorize(ctx, "https://auth.example.com", principal, domainprovider.AuthorizeInput{
		ResponseType:        "code",
		ClientID:            repo.client.ClientID,
		RedirectURI:         repo.client.RedirectURIs[0],
		Scope:               "openid profile",
		State:               "s-skip",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		PlatformSessionID:   "platform-1",
	})
	if err != nil || direct.Code == "" {
		t.Fatalf("skip policy Authorize failed: result=%+v err=%v", direct, err)
	}

	_, err = service.Authorize(ctx, "https://auth.example.com", principal, domainprovider.AuthorizeInput{
		ResponseType:        "code",
		ClientID:            repo.client.ClientID,
		RedirectURI:         repo.client.RedirectURIs[0],
		Scope:               "openid profile",
		Prompt:              "consent",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		PlatformSessionID:   "platform-1",
	})
	var consentErr *domainprovider.AuthorizeConsentError
	if !errors.As(err, &consentErr) || consentErr.ConsentToken == "" {
		t.Fatalf("prompt=consent on skip expected AuthorizeConsentError, got %v", err)
	}
}

func assertFirstOIDCConsentGrant(t *testing.T, ctx context.Context, service *Service, repo *memoryRepo, principal domainidentity.Principal, challenge string) {
	t.Helper()
	var consentErr *domainprovider.AuthorizeConsentError
	// first_time policy prompts when no grant exists; prompt=none returns consent_required.
	repo.client.ConsentPolicy = domainprovider.OIDCConsentPolicyFirstTime
	_, err := service.Authorize(ctx, "https://auth.example.com", principal, domainprovider.AuthorizeInput{
		ResponseType:        "code",
		ClientID:            repo.client.ClientID,
		RedirectURI:         repo.client.RedirectURIs[0],
		Scope:               "openid profile",
		Prompt:              "none",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		PlatformSessionID:   "platform-1",
	})
	var redirectErr *domainprovider.AuthorizeRedirectError
	if !errors.As(err, &redirectErr) || redirectErr.Code != "consent_required" {
		t.Fatalf("prompt=none missing grant expected consent_required, got %v", err)
	}

	_, err = service.Authorize(ctx, "https://auth.example.com", principal, domainprovider.AuthorizeInput{
		ResponseType:        "code",
		ClientID:            repo.client.ClientID,
		RedirectURI:         repo.client.RedirectURIs[0],
		Scope:               "openid profile",
		State:               "s-first",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		PlatformSessionID:   "platform-1",
	})
	if !errors.As(err, &consentErr) || consentErr.ConsentToken == "" {
		t.Fatalf("first_time missing grant expected AuthorizeConsentError, got %v", err)
	}

	// Inspect returns expected app metadata and requested scopes.
	view, err := service.InspectOIDCConsent(ctx, principal, consentErr.ConsentToken)
	if err != nil {
		t.Fatalf("InspectOIDCConsent failed: %v", err)
	}
	if view.ClientID != repo.client.ClientID || view.RedirectHost == "" || len(view.RequestedScopes) != 2 {
		t.Fatalf("unexpected consent view: %+v", view)
	}

	// Wrong user cannot inspect or decide.
	other := principal
	other.UserID = "other-user"
	if _, err := service.InspectOIDCConsent(ctx, other, consentErr.ConsentToken); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("wrong user Inspect expected ErrAccessDenied, got %v", err)
	}

	// Approve persists grant and issues authorization code.
	decision, err := service.DecideOIDCConsent(ctx, principal, domainprovider.OIDCConsentDecisionInput{
		ConsentToken: consentErr.ConsentToken,
		Decision:     "approve",
	})
	if err != nil || decision.Status != "approved" {
		t.Fatalf("DecideOIDCConsent approve failed: %+v err=%v", decision, err)
	}
	parsedRedirect, err := url.Parse(decision.RedirectURL)
	if err != nil || parsedRedirect.Query().Get("code") == "" || parsedRedirect.Query().Get("state") != "s-first" {
		t.Fatalf("unexpected approve redirect URL: %q err=%v", decision.RedirectURL, err)
	}

	// Replaying the consumed consent token is rejected.
	if _, err := service.DecideOIDCConsent(ctx, principal, domainprovider.OIDCConsentDecisionInput{
		ConsentToken: consentErr.ConsentToken,
		Decision:     "approve",
	}); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("replayed consent token expected ErrConflict, got %v", err)
	}
}

func TestDecideOIDCConsentEnforcesPlatformSessionBindingWithoutConsuming(t *testing.T) {
	repo := newMemoryRepo(t)
	users := &memoryUsers{}
	service := New(repo, users, nil, &oidcSecretAuditRecorder{}, "test-encryption-key-32-bytes-long")
	ctx := context.Background()
	principal := users.principal()
	challenge := "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	repo.client.ConsentPolicy = domainprovider.OIDCConsentPolicyAlways

	_, err := service.Authorize(ctx, "https://auth.example.com", principal, domainprovider.AuthorizeInput{
		ResponseType:        "code",
		ClientID:            repo.client.ClientID,
		RedirectURI:         repo.client.RedirectURIs[0],
		Scope:               "openid profile",
		State:               "s-bind",
		CodeChallenge:       challenge,
		CodeChallengeMethod: "S256",
		PlatformSessionID:   "platform-1",
	})
	var consentErr *domainprovider.AuthorizeConsentError
	if !errors.As(err, &consentErr) || consentErr.ConsentToken == "" {
		t.Fatalf("expected AuthorizeConsentError, got %v", err)
	}

	if _, err := service.DecideOIDCConsent(ctx, principal, domainprovider.OIDCConsentDecisionInput{
		ConsentToken:      consentErr.ConsentToken,
		Decision:          "approve",
		PlatformSessionID: "platform-other",
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("mismatched PlatformSessionID expected ErrAccessDenied, got %v", err)
	}

	// Token must remain unconsumed for the rightful session.
	decision, err := service.DecideOIDCConsent(ctx, principal, domainprovider.OIDCConsentDecisionInput{
		ConsentToken:      consentErr.ConsentToken,
		Decision:          "approve",
		PlatformSessionID: "platform-1",
	})
	if err != nil || decision.Status != "approved" {
		t.Fatalf("matching PlatformSessionID approve failed: %+v err=%v", decision, err)
	}
}
