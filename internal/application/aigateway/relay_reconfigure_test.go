package aigateway

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/opensoha/soha/internal/application/aigateway/relayport"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
)

type stubRelayTransport struct {
	allowPrivate bool
}

func (t stubRelayTransport) ValidateURL(string) error { return nil }
func (t stubRelayTransport) Probe(context.Context, relayport.Target, string, time.Duration) (domainaigateway.LLMUpstreamTestResult, error) {
	return domainaigateway.LLMUpstreamTestResult{Status: "success"}, nil
}
func (t stubRelayTransport) Prepare(relayport.Request, relayport.Target, relayport.RequestOptions) (relayport.PreparedRequest, error) {
	return relayport.PreparedRequest{}, nil
}
func (t stubRelayTransport) Execute(context.Context, relayport.PreparedRequest, relayport.HTTPOptions) (relayport.HTTPResult, error) {
	return relayport.HTTPResult{Response: &http.Response{StatusCode: http.StatusOK}}, nil
}
func (t stubRelayTransport) WebSocket(context.Context, relayport.Request, relayport.Target, relayport.WebSocketOptions) (relayport.WebSocketResult, error) {
	return relayport.WebSocketResult{}, nil
}

func TestReconfigureRelayIsRaceFreeAndUpdatesRuntimeValues(t *testing.T) {
	service := NewWithDeps(ServiceDeps{
		RelayConfig: LLMRelayConfig{
			Enabled:             true,
			DefaultTimeout:      120 * time.Second,
			MaxRequestBodyBytes: 32 << 20,
		},
		RelayTransport: stubRelayTransport{allowPrivate: false},
	})

	if service.LLMRelayMaxRequestBodyBytes() != 32<<20 {
		t.Fatalf("initial max request bytes = %d, want %d", service.LLMRelayMaxRequestBodyBytes(), 32<<20)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = service.LLMRelayMaxRequestBodyBytes()
				_ = service.ValidateRelayTransport()
				if err := service.ReconfigureRelay(LLMRelayConfig{
					Enabled:             idx%2 == 0,
					DefaultTimeout:      45 * time.Second,
					MaxRequestBodyBytes: 64 << 20,
				}, stubRelayTransport{allowPrivate: true}); err != nil {
					t.Errorf("ReconfigureRelay failed: %v", err)
				}
			}
		}(i)
	}
	wg.Wait()

	if err := service.ReconfigureRelay(LLMRelayConfig{
		Enabled:             false,
		MaxRequestBodyBytes: 16 << 20,
	}, nil); err != nil {
		t.Fatalf("disable relay without transport should succeed: %v", err)
	}
	if service.LLMRelayMaxRequestBodyBytes() != 16<<20 {
		t.Fatalf("updated max request bytes = %d, want %d", service.LLMRelayMaxRequestBodyBytes(), 16<<20)
	}
	if err := service.ReconfigureRelay(LLMRelayConfig{Enabled: true}, nil); err == nil {
		t.Fatal("enabling relay with nil transport must return an error")
	}
}
