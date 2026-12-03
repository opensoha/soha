package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type trustedRequestResult struct {
	origin         string
	secure         bool
	err            error
	requiredOrigin string
	requiredErr    error
}

type trustedRequestCase struct {
	name       string
	trusted    []string
	tls        bool
	host       string
	remoteAddr string
	headers    http.Header
	wantOrigin string
	wantSecure bool
}

func TestTrustedRequestOriginUsesOnlyDirectTLSOrTrustedProxyPeer(t *testing.T) {
	for _, tc := range trustedRequestCases() {
		t.Run(tc.name, func(t *testing.T) {
			result := evaluateTrustedRequest(t, tc.trusted, newTrustedRequest(tc.tls, tc.host, tc.remoteAddr, tc.headers), true)
			if result.err != nil {
				t.Fatalf("TrustedRequestOrigin() error = %v", result.err)
			}
			if result.origin != tc.wantOrigin || result.secure != tc.wantSecure {
				t.Fatalf("TrustedRequestOrigin() = (%q, %v), want (%q, %v)", result.origin, result.secure, tc.wantOrigin, tc.wantSecure)
			}
			if tc.wantSecure {
				if result.requiredErr != nil || result.requiredOrigin != tc.wantOrigin {
					t.Fatalf("RequireTrustedHTTPSOrigin() = (%q, %v), want (%q, nil)", result.requiredOrigin, result.requiredErr, tc.wantOrigin)
				}
				return
			}
			if !errors.Is(result.requiredErr, apperrors.ErrAccessDenied) {
				t.Fatalf("RequireTrustedHTTPSOrigin() error = %v, want access denied", result.requiredErr)
			}
		})
	}
}

func trustedRequestCases() []trustedRequestCase {
	return append(trustedRequestTLSAndProxyCases(), trustedRequestRejectionCases()...)
}

func trustedRequestTLSAndProxyCases() []trustedRequestCase {
	return []trustedRequestCase{
		{
			name:       "direct TLS ignores forwarded scheme",
			tls:        true,
			host:       "Example.test:443",
			remoteAddr: "203.0.113.9:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"http"}},
			wantOrigin: "https://example.test:443",
			wantSecure: true,
		},
		{
			name:       "trusted proxy exact IP with one HTTPS indication",
			trusted:    []string{"10.0.0.5"},
			host:       "Example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{" HTTPS "}},
			wantOrigin: "https://example.test",
			wantSecure: true,
		},
		{
			name:       "trusted proxy CIDR",
			trusted:    []string{"10.42.0.0/16"},
			host:       "example.test",
			remoteAddr: "10.42.9.7:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https"}},
			wantOrigin: "https://example.test",
			wantSecure: true,
		},
		{
			name:       "forwarded client address cannot establish trust",
			trusted:    []string{"10.0.0.5"},
			host:       "example.test",
			remoteAddr: "203.0.113.7:4321",
			headers: http.Header{
				"X-Forwarded-For":   []string{"10.0.0.5"},
				"X-Forwarded-Proto": []string{"https"},
			},
			wantOrigin: "http://example.test",
		},
		{
			name:       "trusted proxy with multiple forwarded scheme values is rejected",
			trusted:    []string{"10.0.0.5"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https", "http"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "trusted proxy with chained forwarded scheme is rejected",
			trusted:    []string{"10.0.0.5"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https, http"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "trusted proxy without HTTPS indication is rejected",
			trusted:    []string{"10.0.0.5"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			wantOrigin: "http://example.test",
		},
		{
			name:       "empty trusted proxy list fails closed",
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "invalid trusted proxy list fails closed",
			trusted:    []string{"not-a-proxy"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "untrimmed trusted proxy entry matches Gin validation",
			trusted:    []string{" 10.0.0.5"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "trusted IPv6 proxy peer",
			trusted:    []string{"fd00::/64"},
			host:       "example.test",
			remoteAddr: "[fd00::7]:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https"}},
			wantOrigin: "https://example.test",
			wantSecure: true,
		},
	}
}

func trustedRequestRejectionCases() []trustedRequestCase {
	return []trustedRequestCase{
		{
			name:       "forwarded client address cannot establish trust",
			trusted:    []string{"10.0.0.5"},
			host:       "example.test",
			remoteAddr: "203.0.113.7:4321",
			headers: http.Header{
				"X-Forwarded-For":   []string{"10.0.0.5"},
				"X-Forwarded-Proto": []string{"https"},
			},
			wantOrigin: "http://example.test",
		},
		{
			name:       "trusted proxy with multiple forwarded scheme values is rejected",
			trusted:    []string{"10.0.0.5"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https", "http"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "trusted proxy with chained forwarded scheme is rejected",
			trusted:    []string{"10.0.0.5"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https, http"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "trusted proxy without HTTPS indication is rejected",
			trusted:    []string{"10.0.0.5"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			wantOrigin: "http://example.test",
		},
		{
			name:       "empty trusted proxy list fails closed",
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "invalid trusted proxy list fails closed",
			trusted:    []string{"not-a-proxy"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "untrimmed trusted proxy entry matches Gin validation",
			trusted:    []string{" 10.0.0.5"},
			host:       "example.test",
			remoteAddr: "10.0.0.5:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https"}},
			wantOrigin: "http://example.test",
		},
		{
			name:       "trusted IPv6 proxy peer",
			trusted:    []string{"fd00::/64"},
			host:       "example.test",
			remoteAddr: "[fd00::7]:4321",
			headers:    http.Header{"X-Forwarded-Proto": []string{"https"}},
			wantOrigin: "https://example.test",
			wantSecure: true,
		},
	}
}

func TestTrustedRequestOriginFailsClosedWithoutMiddleware(t *testing.T) {
	result := evaluateTrustedRequest(t, nil, newTrustedRequest(false, "example.test", "10.0.0.5:4321", http.Header{
		"X-Forwarded-Proto": []string{"https"},
	}), false)
	if result.err != nil || result.origin != "http://example.test" || result.secure {
		t.Fatalf("TrustedRequestOrigin() = (%q, %v, %v), want http origin without trust", result.origin, result.secure, result.err)
	}

	result = evaluateTrustedRequest(t, nil, newTrustedRequest(true, "example.test", "203.0.113.9:4321", nil), false)
	if result.err != nil || result.origin != "https://example.test" || !result.secure {
		t.Fatalf("TrustedRequestOrigin() = (%q, %v, %v), want direct TLS origin", result.origin, result.secure, result.err)
	}
}

func TestTrustedRequestOriginPreservesHostValidation(t *testing.T) {
	for _, host := range []string{"", "user@example.test", "example.test/path", "example.test?query"} {
		t.Run(host, func(t *testing.T) {
			result := evaluateTrustedRequest(t, nil, newTrustedRequest(true, host, "203.0.113.9:4321", nil), false)
			if !errors.Is(result.err, apperrors.ErrInvalidArgument) {
				t.Fatalf("TrustedRequestOrigin() error = %v, want invalid argument for host %q", result.err, host)
			}
		})
	}
}

func evaluateTrustedRequest(t *testing.T, trusted []string, request *http.Request, withMiddleware bool) trustedRequestResult {
	t.Helper()
	gin.SetMode(gin.TestMode)
	result := trustedRequestResult{}
	router := gin.New()
	if withMiddleware {
		router.Use(TrustedRequestTLS(trusted))
	}
	router.GET("/probe", func(c *gin.Context) {
		result.origin, result.secure, result.err = TrustedRequestOrigin(c)
		result.requiredOrigin, result.requiredErr = RequireTrustedHTTPSOrigin(c)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("probe status = %d, want %d", recorder.Code, http.StatusOK)
	}
	return result
}

func newTrustedRequest(tls bool, host, remoteAddr string, headers http.Header) *http.Request {
	scheme := "http"
	if tls {
		scheme = "https"
	}
	request := httptest.NewRequest(http.MethodGet, scheme+"://example.test/probe", nil)
	request.Host = host
	request.RemoteAddr = remoteAddr
	for name, values := range headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	return request
}
