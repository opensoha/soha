package identityprovider

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var (
	pkceVerifierPattern  = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
	pkceChallengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	redirectRegexScheme  = regexp.MustCompile(`^(?:\^)?https?(?:\?)?://`)
)

func hasControlChars(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] < 0x20 || value[i] == 0x7f {
			return true
		}
	}
	return false
}

func validRedirectURI(value string) bool {
	if value == "" || hasControlChars(value) || strings.Contains(value, `\`) || strings.Contains(value, "#") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	if strings.Contains(parsed.RawPath, "..") || strings.Contains(parsed.Path, "/../") || strings.HasSuffix(parsed.Path, "/..") {
		return false
	}
	return true
}

func normalizeRedirectURIRegexes(values []string) ([]string, error) {
	out := compactStrings(values)
	if len(out) > maxOIDCRedirectURIRegexes {
		return nil, fmt.Errorf("%w: too many redirect_uri regular expressions", apperrors.ErrInvalidArgument)
	}
	for _, pattern := range out {
		if len(pattern) > maxOIDCRedirectURIRegexLength {
			return nil, fmt.Errorf("%w: redirect_uri regular expression is too long", apperrors.ErrInvalidArgument)
		}
		if !redirectRegexScheme.MatchString(pattern) {
			return nil, fmt.Errorf("%w: redirect_uri regular expression must start with http:// or https://", apperrors.ErrInvalidArgument)
		}
		if _, err := regexp.Compile(fullRedirectURIRegex(pattern)); err != nil {
			return nil, fmt.Errorf("%w: invalid redirect_uri regular expression", apperrors.ErrInvalidArgument)
		}
	}
	return out, nil
}

func redirectURIAllowed(client domainprovider.OIDCClient, candidate string) bool {
	if !validRedirectURI(candidate) {
		return false
	}
	if containsString(client.RedirectURIs, candidate) {
		return true
	}
	if client.ClientType == domainprovider.OIDCClientTypePublic && matchesLoopbackRedirectURI(client.RedirectURIs, candidate) {
		return true
	}
	for _, pattern := range client.RedirectURIRegexes {
		matched, err := regexp.MatchString(fullRedirectURIRegex(pattern), candidate)
		if err == nil && matched {
			return true
		}
	}
	return false
}

// matchesLoopbackRedirectURI implements RFC 8252 §7.3 dynamic loopback port matching
// for public native/desktop clients using literal 127.0.0.1 or [::1].
func matchesLoopbackRedirectURI(registered []string, candidate string) bool {
	candURL, err := url.Parse(candidate)
	if err != nil || candURL.Scheme != "http" {
		return false
	}
	candAddr, err := netip.ParseAddr(candURL.Hostname())
	if err != nil || !candAddr.IsLoopback() {
		return false
	}
	for _, item := range registered {
		regURL, parseErr := url.Parse(item)
		if parseErr != nil || regURL.Scheme != "http" {
			continue
		}
		regAddr, addrErr := netip.ParseAddr(regURL.Hostname())
		if addrErr != nil || regAddr != candAddr {
			continue
		}
		if regURL.Path == candURL.Path && regURL.RawQuery == candURL.RawQuery {
			return true
		}
	}
	return false
}

func parseOIDCPrompt(raw string) (map[string]bool, error) {
	prompts := map[string]bool{}
	fields := strings.Fields(raw)
	for _, field := range fields {
		switch field {
		case "none", "login", "consent", "select_account":
			if prompts[field] {
				return nil, fmt.Errorf("%w: duplicate prompt value", apperrors.ErrInvalidArgument)
			}
			prompts[field] = true
		default:
			return nil, fmt.Errorf("%w: unsupported prompt", apperrors.ErrInvalidArgument)
		}
	}
	if prompts["none"] && len(prompts) > 1 {
		return nil, fmt.Errorf("%w: prompt=none cannot be combined with other prompt values", apperrors.ErrInvalidArgument)
	}
	return prompts, nil
}

func validateAuthorizePKCE(client domainprovider.OIDCClient, codeChallenge, rawMethod string) (string, error) {
	challenge := strings.TrimSpace(codeChallenge)
	method := strings.TrimSpace(rawMethod)
	if challenge == "" && method == "" {
		if client.RequirePKCE {
			return "", fmt.Errorf("%w: code_challenge is required", apperrors.ErrInvalidArgument)
		}
		return "", nil
	}
	if challenge == "" {
		return "", fmt.Errorf("%w: code_challenge is required when code_challenge_method is specified", apperrors.ErrInvalidArgument)
	}
	// Per RFC 7636 §4.3, omitted code_challenge_method defaults to "plain", which we reject.
	if method == "" {
		return "", fmt.Errorf("%w: only S256 PKCE is supported", apperrors.ErrInvalidArgument)
	}
	if !strings.EqualFold(method, "S256") {
		return "", fmt.Errorf("%w: only S256 PKCE is supported", apperrors.ErrInvalidArgument)
	}
	if !pkceChallengePattern.MatchString(challenge) {
		return "", fmt.Errorf("%w: invalid code_challenge format", apperrors.ErrInvalidArgument)
	}
	return "S256", nil
}

func verifyPKCE(code domainprovider.AuthorizationCode, verifier string) error {
	challenge := strings.TrimSpace(code.CodeChallenge)
	if challenge == "" {
		if verifier != "" {
			return oauthInvalidGrantError("code_verifier requires a code_challenge", apperrors.ErrUnauthorized)
		}
		return nil
	}
	if !pkceVerifierPattern.MatchString(verifier) {
		return oauthInvalidGrantError("invalid code_verifier", apperrors.ErrUnauthorized)
	}
	if !strings.EqualFold(strings.TrimSpace(code.CodeChallengeMethod), "S256") {
		return oauthInvalidGrantError("unsupported code_challenge_method", apperrors.ErrUnauthorized)
	}
	sum := sha256.Sum256([]byte(verifier))
	expected := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(expected), []byte(challenge)) != 1 {
		return oauthInvalidGrantError("invalid code_verifier", apperrors.ErrUnauthorized)
	}
	return nil
}

func validateOIDCClientSecretLength(plainSecret string) error {
	if len(plainSecret) < 16 {
		return fmt.Errorf("%w: oidc client secret must be at least 16 characters", apperrors.ErrInvalidArgument)
	}
	if len(plainSecret) > 72 {
		return fmt.Errorf("%w: oidc client secret must be at most 72 bytes", apperrors.ErrInvalidArgument)
	}
	return nil
}
