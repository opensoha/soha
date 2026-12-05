package auth

import "testing"

func TestOutpostIdentityHeaders(t *testing.T) {
	for _, name := range []string{
		"X-Soha-User", "X-Soha-Name", "X-Soha-User-ID", "X-Soha-Projects", "X-Soha-Tags",
		" x-auth-request-email ", "Remote-User", "Remote-Email", "Remote-Groups", "Remote-Name",
		"X-Forwarded-User", "X-Forwarded-Email", "X-Forwarded-Groups",
	} {
		if !IsOutpostIdentityHeader(name) {
			t.Errorf("supported identity header %q rejected", name)
		}
	}
	for _, name := range []string{
		"Set-Cookie", "Cookie", "Authorization", "Location", "Host", "Transfer-Encoding",
		"X-Forwarded-Host", "X-Forwarded-For", "X-Original-URL",
		"X-Soha-Outpost-Token", "X-Soha-Session-Token", "X-Soha-Proxy-Session",
		"X-Auth-Email", "X-Soha-Email\r\nInjected",
	} {
		if IsOutpostIdentityHeader(name) {
			t.Errorf("unsupported header %q accepted", name)
		}
	}
	for _, dangerous := range []string{"Set-Cookie", "Authorization", "Location", "Host", "Transfer-Encoding", "X-Original-URL", "X-Soha-Proxy-Session"} {
		if !IsDangerousProxyHeader(dangerous) {
			t.Errorf("dangerous header %q was not rejected", dangerous)
		}
	}
}

func TestCanonicalizeProxyPathAndSkipValidation(t *testing.T) {
	validCases := map[string]string{
		"":              "/",
		"/":             "/",
		"/healthz":      "/healthz",
		"/api/v1/items": "/api/v1/items",
		"/public/?a=1":  "/public",
	}
	for raw, want := range validCases {
		got, err := CanonicalizeProxyPath(raw)
		if err != nil || got != want {
			t.Fatalf("CanonicalizeProxyPath(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}

	for _, bad := range []string{
		"/public/../admin",
		"/public/%2e%2e/admin",
		"/public/%2E/admin",
		"/public/%2fadmin",
		"/public/%5cadmin",
		"/public\\admin",
		"/public;jsessionid=1/admin",
		"/public/./admin",
		"/public\x00/admin",
		"/public\r\nX-Inject: 1",
	} {
		if got, err := CanonicalizeProxyPath(bad); err == nil {
			t.Fatalf("CanonicalizeProxyPath(%q) = %q, want error", bad, got)
		}
	}

	for _, badSkip := range []string{"", "/", "   ", "healthz", "/public/../admin", "/public;v=1"} {
		if _, err := ValidateProxySkipPath(badSkip); err == nil {
			t.Fatalf("ValidateProxySkipPath(%q) succeeded, want error", badSkip)
		}
	}
	if got, err := ValidateProxySkipPath("/healthz/"); err != nil || got != "/healthz" {
		t.Fatalf("ValidateProxySkipPath(/healthz/) = %q, %v; want /healthz", got, err)
	}

	if !ProxyPathHasPrefix("/healthz/live", "/healthz") || ProxyPathHasPrefix("/healthz2", "/healthz") {
		t.Fatal("ProxyPathHasPrefix segment boundary check failed")
	}

	if host, port := SplitProxyHostPort("[2001:db8::1]:8443"); host != "2001:db8::1" || port != "8443" {
		t.Fatalf("SplitProxyHostPort IPv6 = %q, %q", host, port)
	}
	if host, err := NormalizeProxyHost("App.Example.COM.:8443"); err != nil || host != "app.example.com:8443" {
		t.Fatalf("NormalizeProxyHost = %q, %v", host, err)
	}
	if _, err := NormalizeProxyHost("https://app.example.com"); err == nil {
		t.Fatal("NormalizeProxyHost accepted URL with scheme")
	}
}
