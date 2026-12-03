package networkrelay

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func newRelayKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return publicKey, privateKey
}

func baseRelayTicket(now time.Time) RelayTicket {
	return RelayTicket{
		DeploymentID:    "lab",
		SessionID:       "session-0001",
		PairID:          "pair-u30",
		SourceRuntimeID: "endpoint-alice",
		PeerRuntimeID:   "gateway-site-a",
		RelayID:         "relay-a",
		Transport:       TransportTLSTCP,
		PolicyEpoch:     2,
		IssuedAt:        now,
		ExpiresAt:       now.Add(5 * time.Minute),
		Nonce:           "nonce-0000000000001",
	}
}

func mustSignTicket(t *testing.T, privateKey ed25519.PrivateKey, ticket RelayTicket) []byte {
	t.Helper()
	signed, err := ticket.Sign(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := signed.Wire()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestTicketVerificationRejectsReplayExpirySupersessionAndTampering(t *testing.T) {
	publicKey, privateKey := newRelayKey(t)
	verifier, err := NewTicketVerifier(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	verifier.now = func() time.Time { return now }
	ticket := baseRelayTicket(now)
	raw := mustSignTicket(t, privateKey, ticket)
	verified, err := verifier.Verify(raw)
	if err != nil || verified.PairID != ticket.PairID {
		t.Fatalf("Verify() = %#v, %v", verified, err)
	}
	if _, err := verifier.Verify(raw); !errors.Is(err, ErrTicketReplay) {
		t.Fatalf("replay error = %v, want %v", err, ErrTicketReplay)
	}

	var tampered map[string]any
	if err := json.Unmarshal(raw, &tampered); err != nil {
		t.Fatal(err)
	}
	tampered["peerRuntimeId"] = "gateway-site-b"
	tamperedRaw, err := json.Marshal(tampered)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.Verify(tamperedRaw); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("tampered ticket error = %v, want invalid", err)
	}

	expired := baseRelayTicket(now)
	expired.IssuedAt = now.Add(-10 * time.Minute)
	expired.ExpiresAt = now.Add(-time.Minute)
	expired.Nonce = "nonce-0000000000002"
	if _, err := verifier.Verify(mustSignTicket(t, privateKey, expired)); !errors.Is(err, ErrTicketExpired) {
		t.Fatalf("expired ticket error = %v, want expired", err)
	}

	superseded := baseRelayTicket(now)
	superseded.PolicyEpoch = 1
	superseded.Nonce = "nonce-0000000000003"
	if _, err := verifier.Verify(mustSignTicket(t, privateKey, superseded)); !errors.Is(err, ErrTicketSuperseded) {
		t.Fatalf("superseded ticket error = %v, want superseded", err)
	}

	_, otherKey := newRelayKey(t)
	wrongKey := baseRelayTicket(now)
	wrongKey.Nonce = "nonce-0000000000004"
	if _, err := verifier.Verify(mustSignTicket(t, otherKey, wrongKey)); !errors.Is(err, ErrTicketInvalid) {
		t.Fatalf("foreign signature error = %v, want invalid", err)
	}
}

func TestValidatePairRequiresComplementaryRuntimeBinding(t *testing.T) {
	now := time.Now().UTC()
	a := baseRelayTicket(now)
	b := baseRelayTicket(now)
	b.SourceRuntimeID, b.PeerRuntimeID = a.PeerRuntimeID, a.SourceRuntimeID
	b.Nonce = "nonce-0000000000002"
	if err := ValidatePair(a, b); err != nil {
		t.Fatalf("valid pair rejected: %v", err)
	}
	b.PeerRuntimeID = "gateway-site-c"
	if err := ValidatePair(a, b); !errors.Is(err, ErrPairMismatch) {
		t.Fatalf("mismatched pair error = %v, want pair mismatch", err)
	}
}

func TestPairLimiterIsolatesNoisyPair(t *testing.T) {
	now := time.Now()
	limiter := NewPairLimiter(2, 2, 100)
	limiter.now = func() time.Time { return now }
	for _, pairID := range []string{"pair-a", "pair-b"} {
		if err := limiter.Admit(pairID); err != nil {
			t.Fatal(err)
		}
	}
	if err := limiter.Admit("pair-c"); !errors.Is(err, ErrPairLimit) {
		t.Fatalf("third pair error = %v, want pair limit", err)
	}
	for range 2 {
		if err := limiter.Take("pair-a", 10); err != nil {
			t.Fatal(err)
		}
	}
	if err := limiter.Take("pair-a", 10); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("noisy pair error = %v, want rate limited", err)
	}
	if err := limiter.Take("pair-b", 10); err != nil {
		t.Fatalf("neighbor pair was affected: %v", err)
	}
	now = now.Add(time.Second)
	if err := limiter.Take("pair-a", 10); err != nil {
		t.Fatalf("refill failed: %v", err)
	}
}

func TestRelayForwardsOpaqueFramesOverPipe(t *testing.T) {
	publicKey, privateKey := newRelayKey(t)
	verifier, err := NewTicketVerifier(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(verifier, NewPairLimiter(4, 100, 1<<20), nil)
	if err != nil {
		t.Fatal(err)
	}
	clientA, serverA := net.Pipe()
	clientB, serverB := net.Pipe()
	defer func() { _ = clientA.Close() }()
	defer func() { _ = clientB.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errs := make(chan error, 2)
	go func() { errs <- server.ServeStream(ctx, serverA) }()
	go func() { errs <- server.ServeStream(ctx, serverB) }()

	now := time.Now().UTC()
	a := baseRelayTicket(now)
	b := baseRelayTicket(now)
	b.SourceRuntimeID, b.PeerRuntimeID = a.PeerRuntimeID, a.SourceRuntimeID
	b.Nonce = "nonce-0000000000002"
	if err := writeFrame(clientA, mustSignTicket(t, privateKey, a)); err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(clientB, mustSignTicket(t, privateKey, b)); err != nil {
		t.Fatal(err)
	}
	if err := ReadAck(clientA); err != nil {
		t.Fatalf("client A ack: %v", err)
	}
	if err := ReadAck(clientB); err != nil {
		t.Fatalf("client B ack: %v", err)
	}

	payload := []byte{0x01, 0x02, 0x03, 0xff}
	if err := writeFrame(clientA, payload); err != nil {
		t.Fatal(err)
	}
	got, err := readFrame(clientB, MaxDataFrameSize)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("forwarded frame = %x, %v", got, err)
	}
	if err := writeFrame(clientB, []byte("ciphertext")); err != nil {
		t.Fatal(err)
	}
	got, err = readFrame(clientA, MaxDataFrameSize)
	if err != nil || string(got) != "ciphertext" {
		t.Fatalf("reverse frame = %q, %v", got, err)
	}
	_ = clientA.Close()
	_ = clientB.Close()
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("relay ended with error: %v", err)
		}
	}
}

func TestTicketFramingOverTLS(t *testing.T) {
	publicKey, privateKey := newRelayKey(t)
	verifier, err := NewTicketVerifier(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	client, server, closePipe := tlsPipe(t)
	defer closePipe()
	done := make(chan error, 1)
	go func() {
		if _, err := ReadTicket(server, verifier); err != nil {
			done <- err
			return
		}
		done <- WriteAck(server, nil)
	}()
	now := time.Now().UTC()
	if err := writeFrame(client, mustSignTicket(t, privateKey, baseRelayTicket(now))); err != nil {
		t.Fatal(err)
	}
	if err := ReadAck(client); err != nil {
		t.Fatalf("TLS handshake failed: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestPacketRelayForwardsBetweenPairedPeers(t *testing.T) {
	publicKey, privateKey := newRelayKey(t)
	verifier, err := NewTicketVerifier(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	relay, err := NewPacketRelay(verifier, NewPairLimiter(4, 100, 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	sent := map[string][][]byte{}
	send := func(peer string, payload []byte) error {
		mu.Lock()
		defer mu.Unlock()
		sent[peer] = append(sent[peer], append([]byte(nil), payload...))
		return nil
	}
	now := time.Now().UTC()
	a := baseRelayTicket(now)
	a.Transport = TransportUDP
	b := baseRelayTicket(now)
	b.Transport = TransportUDP
	b.SourceRuntimeID, b.PeerRuntimeID = a.PeerRuntimeID, a.SourceRuntimeID
	b.Nonce = "nonce-0000000000002"
	if err := relay.HandlePacket("10.0.0.1:1000", append([]byte{packetFrameTicket}, mustSignTicket(t, privateKey, a)...), send); err != nil {
		t.Fatal(err)
	}
	if err := relay.HandlePacket("10.0.0.2:2000", append([]byte{packetFrameTicket}, mustSignTicket(t, privateKey, b)...), send); err != nil {
		t.Fatal(err)
	}
	if err := relay.HandlePacket("10.0.0.1:1000", append([]byte{packetFrameData}, []byte("opaque")...), send); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	frames := sent["10.0.0.2:2000"]
	if len(frames) != 1 || frames[0][0] != packetFrameData || string(frames[0][1:]) != "opaque" {
		t.Fatalf("forwarded frames = %#v", frames)
	}
}

func TestPacketRelayRejectsMismatchedPeers(t *testing.T) {
	publicKey, privateKey := newRelayKey(t)
	verifier, err := NewTicketVerifier(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	relay, err := NewPacketRelay(verifier, NewPairLimiter(4, 100, 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	send := func(string, []byte) error { return nil }
	now := time.Now().UTC()
	a := baseRelayTicket(now)
	a.Transport = TransportUDP
	b := baseRelayTicket(now)
	b.Transport = TransportUDP
	b.Nonce = "nonce-0000000000002"
	if err := relay.HandlePacket("10.0.0.1:1000", append([]byte{packetFrameTicket}, mustSignTicket(t, privateKey, a)...), send); err != nil {
		t.Fatal(err)
	}
	if err := relay.HandlePacket("10.0.0.2:2000", append([]byte{packetFrameTicket}, mustSignTicket(t, privateKey, b)...), send); !errors.Is(err, ErrPairMismatch) {
		t.Fatalf("mismatched peer error = %v, want pair mismatch", err)
	}
}

func TestHealthHandlerReportsOK(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	recorder := httptest.NewRecorder()
	HealthHandler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || recorder.Body.String() != "ok\n" {
		t.Fatalf("healthz = %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestServerRejectsUDPTicketOnStreamTransport(t *testing.T) {
	publicKey, privateKey := newRelayKey(t)
	verifier, err := NewTicketVerifier(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(verifier, NewPairLimiter(4, 100, 1<<20), nil)
	if err != nil {
		t.Fatal(err)
	}
	client, serverConn := net.Pipe()
	defer func() { _ = client.Close() }()
	errs := make(chan error, 1)
	go func() { errs <- server.ServeStream(context.Background(), serverConn) }()
	ticket := baseRelayTicket(time.Now().UTC())
	ticket.Transport = TransportUDP
	if err := writeFrame(client, mustSignTicket(t, privateKey, ticket)); err != nil {
		t.Fatal(err)
	}
	if err := ReadAck(client); err == nil {
		t.Fatal("TLS stream accepted a UDP transport ticket")
	}
	if err := <-errs; !errors.Is(err, ErrTransportMismatch) {
		t.Fatalf("ServeStream error = %v, want %v", err, ErrTransportMismatch)
	}
}

func TestPacketRelayRejectsTLSTicketOnUDPTransport(t *testing.T) {
	publicKey, privateKey := newRelayKey(t)
	verifier, err := NewTicketVerifier(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	relay, err := NewPacketRelay(verifier, NewPairLimiter(4, 100, 1<<20))
	if err != nil {
		t.Fatal(err)
	}
	send := func(string, []byte) error { return nil }
	ticket := baseRelayTicket(time.Now().UTC())
	err = relay.HandlePacket("10.0.0.1:1000", append([]byte{packetFrameTicket}, mustSignTicket(t, privateKey, ticket)...), send)
	if !errors.Is(err, ErrTransportMismatch) {
		t.Fatalf("HandlePacket error = %v, want %v", err, ErrTransportMismatch)
	}
}

func tlsPipe(t *testing.T) (net.Conn, net.Conn, func()) {
	t.Helper()
	publicKey, privateKey := newRelayKey(t)
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "relay.local"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:              []string{"relay.local"},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, publicKey, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	certificate := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: privateKey}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	clientRaw, serverRaw := net.Pipe()
	server := tls.Server(serverRaw, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS13})
	client := tls.Client(clientRaw, &tls.Config{RootCAs: roots, ServerName: "relay.local", MinVersion: tls.VersionTLS13})
	return client, server, func() {
		_ = clientRaw.Close()
		_ = serverRaw.Close()
	}
}
