package aigatewayrelay

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/opensoha/soha/internal/application/aigateway/relayport"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestRelayHTTPTransportEnforcesStreamDeadlines(t *testing.T) {
	for _, test := range []struct {
		name         string
		flushHeaders bool
		failureCode  string
	}{
		{name: "first byte", failureCode: "upstream_request_failed"},
		{name: "idle body", flushHeaders: true, failureCode: "upstream_read_failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cancelled := make(chan struct{})
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if test.flushHeaders {
					w.WriteHeader(http.StatusOK)
					if err := http.NewResponseController(w).Flush(); err != nil {
						t.Errorf("flush response headers: %v", err)
					}
				}
				select {
				case <-r.Context().Done():
					close(cancelled)
				case <-release:
				}
			}))
			defer server.Close()
			defer close(release)
			adapter := New(Config{AllowInsecureUpstreamHTTP: true, AllowPrivateUpstreamHosts: true})
			opts := relayport.HTTPOptions{
				Timeout: 3 * time.Second, FirstByteTimeout: 100 * time.Millisecond, IdleTimeout: 100 * time.Millisecond,
				StartStream: func(*http.Response) io.Writer { return io.Discard },
			}
			started := time.Now()
			result, err := executeRelayTestRequest(context.Background(), adapter, relayport.Target{BaseURL: server.URL, ProviderKind: "openai"}, opts)
			if err != nil || result.Failure == nil || result.Failure.Code != test.failureCode || result.Wrote != test.flushHeaders {
				t.Fatalf("execute result = %+v, err = %v", result, err)
			}
			if elapsed := time.Since(started); elapsed >= time.Second {
				t.Fatalf("deadline elapsed = %v", elapsed)
			}
			select {
			case <-cancelled:
			case <-time.After(time.Second):
				t.Fatal("upstream did not observe stream cancellation")
			}
		})
	}
}

func TestRelayHTTPTransportResponseLimits(t *testing.T) {
	t.Run("non-stream rejects oversized response", func(t *testing.T) {
		body := strings.Repeat("x", relayMaxNonStreamResponseBytes+1)
		resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
		result := readResponse(resp, relayport.HTTPResult{Response: resp}, nil, 0, func() {})
		if result.Failure == nil || result.Failure.Code != "upstream_response_too_large" {
			t.Fatalf("failure = %+v", result.Failure)
		}
		if len(result.Body) != relayMaxNonStreamResponseBytes || !result.BodyTruncated {
			t.Fatalf("buffered=%d truncated=%v", len(result.Body), result.BodyTruncated)
		}
	})
	t.Run("stream retains bounded audit tail", func(t *testing.T) {
		body := strings.Repeat("prefix", relayStreamAuditBufferBytes/6+100) + "usage-tail"
		resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
		writer := httptest.NewRecorder()
		result := readResponse(resp, relayport.HTTPResult{Response: resp}, writer, 0, func() {})
		if result.Failure != nil || !result.Wrote || result.OutputBytes != int64(len(body)) {
			t.Fatalf("failure=%+v wrote=%v output bytes=%d", result.Failure, result.Wrote, result.OutputBytes)
		}
		if len(result.Body) != relayStreamAuditBufferBytes || !result.BodyTruncated || !strings.HasSuffix(string(result.Body), "usage-tail") {
			t.Fatalf("buffered=%d truncated=%v", len(result.Body), result.BodyTruncated)
		}
		if writer.Body.Len() != len(body) {
			t.Fatalf("forwarded bytes=%d, want %d", writer.Body.Len(), len(body))
		}
	})
}

func TestRelayHTTPTransportUsesOperationDeadline(t *testing.T) {
	if got := New(Config{}).client.Timeout; got != 0 {
		t.Fatalf("HTTP client timeout = %v, want request context to own deadlines", got)
	}
}

type relayProbeRoundTripper func(*http.Request) (*http.Response, error)

func (f relayProbeRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestRelayProbeValidatesModelList(t *testing.T) {
	emptyList := `{"data":[]}`
	for _, test := range []struct {
		name    string
		body    string
		models  []string
		code    string
		readErr error
	}{
		{name: "OpenAI list", body: `{"data":[{"id":"m2"},{"id":"m1"}]}`, models: []string{"m1", "m2"}},
		{name: "Gemini list", body: `{"models":[{"name":"models/gemini"}]}`, models: []string{"gemini"}},
		{name: "empty list", body: emptyList},
		{name: "exact size limit", body: emptyList + strings.Repeat(" ", relayMaxModelListResponseBytes-len(emptyList))},
		{name: "HTML", body: `<html>Proxy error</html>`, code: "relay_upstream_invalid_model_list"},
		{name: "truncated JSON", body: `{"data":[`, code: "relay_upstream_invalid_model_list"},
		{name: "top-level array", body: `[]`, code: "relay_upstream_invalid_model_list"},
		{name: "top-level null", body: `null`, code: "relay_upstream_invalid_model_list"},
		{name: "error object", body: `{"error":{"message":"not allowed"}}`, code: "relay_upstream_invalid_model_list"},
		{name: "null list", body: `{"data":null}`, code: "relay_upstream_invalid_model_list"},
		{name: "invalid list field", body: `{"data":{}}`, code: "relay_upstream_invalid_model_list"},
		{name: "null list entry", body: `{"data":[null]}`, code: "relay_upstream_invalid_model_list"},
		{name: "truncated HTTP body", body: emptyList, readErr: io.ErrUnexpectedEOF, code: "relay_upstream_model_list_read_failed"},
		{name: "oversized with valid JSON prefix", body: emptyList + strings.Repeat(" ", relayMaxModelListResponseBytes+1-len(emptyList)), code: "relay_upstream_model_list_too_large"},
	} {
		t.Run(test.name, func(t *testing.T) {
			adapter := New(Config{})
			adapter.client.Transport = relayProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				if request.Method != http.MethodGet || request.URL.Path != "/v1/models" {
					t.Fatalf("unexpected probe request: %s %s", request.Method, request.URL.Path)
				}
				var body io.Reader = strings.NewReader(test.body)
				if test.readErr != nil {
					body = io.MultiReader(body, iotest.ErrReader(test.readErr))
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
			})
			result, err := adapter.Probe(t.Context(), relayport.Target{BaseURL: "https://provider.example.com", ProviderKind: "openai"}, "synthetic-key", time.Second)
			if result.HTTPStatus != http.StatusOK || result.ModelCount != len(test.models) || !slices.Equal(result.Models, test.models) {
				t.Fatalf("probe result = %+v, err = %v, want model list %v", result, err, test.models)
			}
			if test.code == "" {
				if err != nil || result.Status != "success" {
					t.Fatalf("probe status = %s, err = %v, want success", result.Status, err)
				}
				return
			}
			var business *apperrors.BusinessError
			if result.Status != "failure" || !errors.As(err, &business) || business.Code() != test.code {
				t.Fatalf("probe status = %s, err = %v, want failure with %s", result.Status, err, test.code)
			}
		})
	}
}

func TestRelayProbeClassifiesTransportErrorsWithoutClusterMessage(t *testing.T) {
	t.Run("disallowed private or fake-ip DNS answer returns business invalid argument", func(t *testing.T) {
		adapter := New(Config{})
		adapter.resolve = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("198.18.0.38")}, nil
		}
		_, err := adapter.Probe(
			context.Background(),
			relayport.Target{BaseURL: "https://provider.example.com", ProviderKind: "deepseek"},
			"synthetic-key",
			time.Second,
		)
		if !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("err = %v, want ErrInvalidArgument", err)
		}
		var business *apperrors.BusinessError
		if !errors.As(err, &business) || business.Code() != "relay_upstream_host_disallowed" {
			t.Fatalf("business err = %v, want relay_upstream_host_disallowed", err)
		}
		if strings.Contains(business.Message("zh-CN"), "集群") {
			t.Fatalf("unexpected cluster wording in message: %q", business.Message("zh-CN"))
		}
	})

	t.Run("unreachable upstream returns relay business error wrapping bad gateway kind", func(t *testing.T) {
		adapter := New(Config{AllowPrivateUpstreamHosts: true})
		adapter.resolve = func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		_, err := adapter.Probe(
			context.Background(),
			relayport.Target{BaseURL: "https://127.0.0.1:1", ProviderKind: "deepseek"},
			"synthetic-key",
			500*time.Millisecond,
		)
		if !errors.Is(err, apperrors.ErrClusterUnready) {
			t.Fatalf("err = %v, want ErrClusterUnready kind for 502 mapping", err)
		}
		var business *apperrors.BusinessError
		if !errors.As(err, &business) || business.Code() != "relay_upstream_unreachable" {
			t.Fatalf("business err = %v, want relay_upstream_unreachable", err)
		}
		if strings.Contains(business.Message("zh-CN"), "集群") {
			t.Fatalf("unexpected cluster wording in message: %q", business.Message("zh-CN"))
		}
	})
}
