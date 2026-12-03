package aigatewayconnector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/opensoha/soha/internal/application/aigateway/connectorport"
)

func TestHTTPTransportDisablesRedirectsAndTracksTruncation(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/target", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer server.Close()

	transport := NewHTTPTransport(nil)
	if transport.client == nil || transport.client.Timeout != DefaultTimeout {
		t.Fatalf("expected bounded default timeout %s, got %+v", DefaultTimeout, transport.client)
	}

	redirectResp, err := transport.Execute(context.Background(), connectorport.Request{
		Method:           http.MethodGet,
		URL:              server.URL + "/redirect",
		DisableRedirects: true,
	})
	if err != nil || redirectResp.StatusCode != http.StatusFound {
		t.Fatalf("expected unfollowed 302 response, got status=%d err=%v", redirectResp.StatusCode, err)
	}

	truncResp, err := transport.Execute(context.Background(), connectorport.Request{
		Method:           http.MethodGet,
		URL:              server.URL + "/target",
		MaxResponseBytes: 4,
	})
	if err != nil || !truncResp.Truncated || string(truncResp.Body) != "0123" {
		t.Fatalf("expected truncated 4-byte response, got %+v err=%v", truncResp, err)
	}
}
