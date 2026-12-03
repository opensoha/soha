package networkingest

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	domainnetworkingest "github.com/opensoha/soha/internal/domain/networkingest"
	"github.com/opensoha/soha/internal/networkidentity"
)

type endpointStatusStub struct {
	checkActive   bool
	confirmActive bool
	checkErr      error
	confirmErr    error
	checkCalls    int
	confirmCalls  int
	identity      networkidentity.Identity
	deadline      bool
}

func (stub *endpointStatusStub) CheckEndpoint(ctx context.Context, identity networkidentity.Identity) (bool, error) {
	stub.checkCalls++
	stub.identity = identity
	_, stub.deadline = ctx.Deadline()
	return stub.checkActive, stub.checkErr
}

func (stub *endpointStatusStub) ConfirmEndpoint(ctx context.Context, identity networkidentity.Identity) (bool, error) {
	stub.confirmCalls++
	stub.identity = identity
	_, stub.deadline = ctx.Deadline()
	return stub.confirmActive, stub.confirmErr
}

type endpointIngestServiceStub struct {
	ingestCalls int
	radiusCalls int
	identity    networkidentity.Identity
}

func (stub *endpointIngestServiceStub) Ingest(_ context.Context, identity networkidentity.Identity, _ []byte) (domainnetworkingest.Acknowledgement, error) {
	stub.ingestCalls++
	stub.identity = identity
	return domainnetworkingest.Acknowledgement{BatchID: "batch-1", Accepted: 1}, nil
}

func (stub *endpointIngestServiceStub) IngestRADIUS(_ context.Context, identity networkidentity.Identity, _ []byte) (domainnetworkingest.Acknowledgement, error) {
	stub.radiusCalls++
	stub.identity = identity
	return domainnetworkingest.Acknowledgement{BatchID: "radius-1", Accepted: 1}, nil
}

func (stub *endpointIngestServiceStub) Summary(context.Context, networkidentity.Identity, domainnetworkingest.SummaryFilter) (domainnetworkingest.Summary, error) {
	return domainnetworkingest.Summary{}, nil
}

func (stub *endpointIngestServiceStub) ProxyRuntimeSamples(context.Context, networkidentity.Identity, string, time.Time, time.Time) (domainnetworkingest.ProxyRuntimeSeries, error) {
	return domainnetworkingest.ProxyRuntimeSeries{}, nil
}

func TestManagedEndpointIngestChecksCurrentStatusOnEveryRequest(t *testing.T) {
	service := &endpointIngestServiceStub{}
	status := &endpointStatusStub{checkActive: true}
	router, err := NewRouter(service, readyStoreStub{}, Options{MaxBodyBytes: 1024, RequestsPerMinute: 10, EndpointStatus: status})
	if err != nil {
		t.Fatal(err)
	}
	certificate := testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-1", true)
	peer := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{certificate}}}
	body := `{"schemaVersion":"network-ingest/v1alpha1","producerKind":"endpoint","producerId":"endpoint-1"}`

	response := httptest.NewRecorder()
	router.ServeHTTP(response, testIngestRequest(t, "/api/ingest/v1/events:batch", body, peer))
	if response.Code != http.StatusAccepted || status.checkCalls != 1 || status.confirmCalls != 0 || service.ingestCalls != 1 {
		t.Fatalf("active status = %d, check/confirm/ingest = %d/%d/%d: %s", response.Code, status.checkCalls, status.confirmCalls, service.ingestCalls, response.Body.String())
	}
	if !status.deadline {
		t.Fatal("managed endpoint check did not receive a request-derived deadline")
	}
	expected, err := networkidentity.ParseCertificate(certificate, networkidentity.ScopeIngest)
	if err != nil {
		t.Fatal(err)
	}
	if status.identity != expected {
		t.Fatalf("status identity = %#v, want %#v", status.identity, expected)
	}

	status.checkActive = false
	response = httptest.NewRecorder()
	router.ServeHTTP(response, testIngestRequest(t, "/api/ingest/v1/events:batch", body, peer))
	if response.Code != http.StatusUnauthorized || status.checkCalls != 2 || service.ingestCalls != 1 {
		t.Fatalf("revoked same peer = %d, check/ingest = %d/%d: %s", response.Code, status.checkCalls, service.ingestCalls, response.Body.String())
	}
}

func TestManagedEndpointIngestFailsClosedWithoutStatusDependency(t *testing.T) {
	body := `{"schemaVersion":"network-ingest/v1alpha1","producerKind":"endpoint","producerId":"endpoint-1"}`
	peer := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-1", true)}}}

	for _, item := range []struct {
		name   string
		status EndpointStatus
	}{
		{name: "missing dependency"},
		{name: "lookup failure", status: &endpointStatusStub{checkErr: errors.New("status backend boom")}},
	} {
		t.Run(item.name, func(t *testing.T) {
			service := &endpointIngestServiceStub{}
			router, err := NewRouter(service, readyStoreStub{}, Options{MaxBodyBytes: 1024, RequestsPerMinute: 10, EndpointStatus: item.status})
			if err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, testIngestRequest(t, "/api/ingest/v1/events:batch", body, peer))
			if response.Code != http.StatusServiceUnavailable || service.ingestCalls != 0 || strings.Contains(response.Body.String(), "boom") {
				t.Fatalf("status = %d, ingest calls = %d, body = %s", response.Code, service.ingestCalls, response.Body.String())
			}
		})
	}
}

func TestManagedEndpointGateLeavesLegacyAndOtherIngestPathsAlone(t *testing.T) {
	status := &endpointStatusStub{checkErr: errors.New("status backend must not be called")}
	service := &endpointIngestServiceStub{}
	router, err := NewRouter(service, readyStoreStub{}, Options{MaxBodyBytes: 1024, RequestsPerMinute: 10, EndpointStatus: status})
	if err != nil {
		t.Fatal(err)
	}
	legacyPeer := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-legacy", false)}}}
	gatewayPeer := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{testEndpointCertificate(t, networkidentity.ScopeIngest, "gateway-1", false)}}}
	radiusPeer := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{testEndpointCertificate(t, networkidentity.ScopeIngest, "freeradius-1", false)}}}

	for _, item := range []struct {
		name   string
		path   string
		body   string
		peer   *tls.ConnectionState
		radius bool
	}{
		{name: "legacy unmarked endpoint", path: "/api/ingest/v1/events:batch", body: `{"producerKind":"endpoint","producerId":"endpoint-legacy"}`, peer: legacyPeer},
		{name: "non-endpoint kind", path: "/api/ingest/v1/events:batch", body: `{"producerKind":"gateway","producerId":"gateway-1"}`, peer: gatewayPeer},
		{name: "radius accounting", path: "/api/ingest/v1/radius/accounting", body: `{"schemaVersion":"network-radius-accounting/v1alpha1"}`, peer: radiusPeer, radius: true},
	} {
		t.Run(item.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, testIngestRequest(t, item.path, item.body, item.peer))
			if response.Code != http.StatusAccepted {
				t.Fatalf("status = %d: %s", response.Code, response.Body.String())
			}
		})
	}
	if status.checkCalls != 0 || status.confirmCalls != 0 || service.ingestCalls != 2 || service.radiusCalls != 1 {
		t.Fatalf("unexpected status/service calls = %d/%d/%d/%d", status.checkCalls, status.confirmCalls, service.ingestCalls, service.radiusCalls)
	}
}

func TestManagedEndpointConfirmUsesOnlyBoundCertificateIdentity(t *testing.T) {
	service := &endpointIngestServiceStub{}
	status := &endpointStatusStub{checkActive: true, confirmActive: true}
	router, err := NewRouter(service, readyStoreStub{}, Options{MaxBodyBytes: 1024, RequestsPerMinute: 10, EndpointStatus: status})
	if err != nil {
		t.Fatal(err)
	}
	certificate := testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-1", true)
	peer := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{certificate}}}

	response := httptest.NewRecorder()
	router.ServeHTTP(response, testIngestRequest(t, "/api/ingest/v1/endpoint-credentials:confirm", "", peer))
	if response.Code != http.StatusNoContent || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("confirm status/cache = %d/%q: %s", response.Code, response.Header().Get("Cache-Control"), response.Body.String())
	}
	expected, err := networkidentity.ParseCertificate(certificate, networkidentity.ScopeIngest)
	if err != nil {
		t.Fatal(err)
	}
	if status.confirmCalls != 1 || status.checkCalls != 0 || status.identity != expected || !status.deadline {
		t.Fatalf("confirm identity/calls/deadline = %#v, %d/%d/%v", status.identity, status.confirmCalls, status.checkCalls, status.deadline)
	}

	headerSpoof := httptest.NewRequest(http.MethodPost, "/api/ingest/v1/endpoint-credentials:confirm", nil)
	headerSpoof.Header.Set("X-Client-Identity", expected.ID)
	headerSpoof.Header.Set("X-Certificate-Fingerprint", expected.CertificateFingerprint)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, headerSpoof)
	if response.Code != http.StatusUnauthorized || status.confirmCalls != 1 {
		t.Fatalf("header identity confirmed = %d, calls = %d", response.Code, status.confirmCalls)
	}

	for _, item := range []struct {
		name   string
		cert   *x509.Certificate
		active bool
		err    error
		want   int
	}{
		{name: "unmanaged endpoint", cert: testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-legacy", false), active: true, want: http.StatusUnauthorized},
		{name: "non-endpoint kind", cert: testEndpointCertificate(t, networkidentity.ScopeIngest, "gateway-1", false), active: true, want: http.StatusUnauthorized},
		{name: "inactive endpoint", cert: testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-2", true), active: false, want: http.StatusUnauthorized},
		{name: "status failure", cert: testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-3", true), err: errors.New("confirm backend boom"), want: http.StatusServiceUnavailable},
	} {
		t.Run(item.name, func(t *testing.T) {
			status.confirmActive, status.confirmErr = item.active, item.err
			itemPeer := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{item.cert}}}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, testIngestRequest(t, "/api/ingest/v1/endpoint-credentials:confirm", "", itemPeer))
			if response.Code != item.want || strings.Contains(response.Body.String(), "boom") {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestManagedEndpointConfirmRequiresExactPath(t *testing.T) {
	status := &endpointStatusStub{confirmActive: true}
	router, err := NewRouter(&endpointIngestServiceStub{}, readyStoreStub{}, Options{MaxBodyBytes: 1024, RequestsPerMinute: 10, EndpointStatus: status})
	if err != nil {
		t.Fatal(err)
	}
	peer := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-1", true)}}}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, testIngestRequest(t, "/api/ingest/v1/endpoint-credentials:other", "", peer))
	if response.Code != http.StatusNotFound || status.confirmCalls != 0 {
		t.Fatalf("unexpected action path = %d, calls = %d", response.Code, status.confirmCalls)
	}
}

func TestManagedEndpointConfirmRateLimitsPerPeer(t *testing.T) {
	status := &endpointStatusStub{confirmActive: true}
	router, err := NewRouter(&endpointIngestServiceStub{}, readyStoreStub{}, Options{MaxBodyBytes: 1024, RequestsPerMinute: 1, EndpointStatus: status})
	if err != nil {
		t.Fatal(err)
	}
	first := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-1", true)}}}
	second := &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-2", true)}}}

	for index, peer := range []*tls.ConnectionState{first, first, second} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, testIngestRequest(t, "/api/ingest/v1/endpoint-credentials:confirm", "", peer))
		want := http.StatusNoContent
		if index == 1 {
			want = http.StatusTooManyRequests
		}
		if response.Code != want {
			t.Fatalf("request %d status = %d, want %d: %s", index, response.Code, want, response.Body.String())
		}
	}
}

func testEndpointCertificate(t *testing.T, scope, id string, managed bool) *x509.Certificate {
	t.Helper()
	kind := strings.SplitN(id, "-", 2)[0]
	identityURI, err := url.Parse("spiffe://opensoha.local/" + scope + "/" + kind + "/" + id)
	if err != nil {
		t.Fatal(err)
	}
	certificate := &x509.Certificate{Raw: []byte("cert:" + scope + ":" + id), RawSubjectPublicKeyInfo: []byte("key:" + scope + ":" + id), URIs: []*url.URL{identityURI}}
	if managed {
		certificate.Subject.OrganizationalUnit = []string{"OpenSoha Managed Endpoint v1"}
	}
	return certificate
}

func testIngestRequest(t *testing.T, path, body string, peer *tls.ConnectionState) *http.Request {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.TLS = peer
	return request
}
