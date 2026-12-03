package networkingest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opensoha/soha/internal/networkidentity"
)

type mutableEndpointStatus struct{ active atomic.Bool }

func (s *mutableEndpointStatus) CheckEndpoint(context.Context, networkidentity.Identity) (bool, error) {
	return s.active.Load(), nil
}

func (s *mutableEndpointStatus) ConfirmEndpoint(ctx context.Context, peer networkidentity.Identity) (bool, error) {
	return s.CheckEndpoint(ctx, peer)
}

func TestManagedEndpointRevocationOnReusedMutualTLSConnection(t *testing.T) {
	peerTemplate := testEndpointCertificate(t, networkidentity.ScopeIngest, "endpoint-real-tls", true)
	peerTemplate.SerialNumber = big.NewInt(1)
	peerTemplate.NotBefore = time.Now().Add(-time.Minute)
	peerTemplate.NotAfter = time.Now().Add(time.Minute)
	peerTemplate.KeyUsage = x509.KeyUsageDigitalSignature
	peerTemplate.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, peerTemplate, peerTemplate, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	clientRoots := x509.NewCertPool()
	clientRoots.AddCert(cert)
	status := &mutableEndpointStatus{}
	status.active.Store(true)
	router, err := NewRouter(&endpointIngestServiceStub{}, readyStoreStub{}, Options{MaxBodyBytes: 1024, RequestsPerMinute: 10, EndpointStatus: status})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(router)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: clientRoots}
	server.StartTLS()
	defer server.Close()
	client := server.Client()
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("test client transport has type %T", client.Transport)
	}
	transport.TLSClientConfig.Certificates = []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}

	post := func(want int) bool {
		t.Helper()
		var reused atomic.Bool
		ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{
			GotConn: func(info httptrace.GotConnInfo) { reused.Store(info.Reused) },
		})
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/ingest/v1/events:batch", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		reply, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_, readErr := io.Copy(io.Discard, reply.Body)
		closeErr := reply.Body.Close()
		if readErr != nil || closeErr != nil || reply.StatusCode != want {
			t.Fatalf("ingest got %d, want %d (read: %v, close: %v)", reply.StatusCode, want, readErr, closeErr)
		}
		return reused.Load()
	}
	post(http.StatusAccepted)
	status.active.Store(false)
	if !post(http.StatusUnauthorized) {
		t.Fatal("revocation was not checked on the reused TLS connection")
	}
}
