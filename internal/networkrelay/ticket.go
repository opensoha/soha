package networkrelay

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// TransportUDP relays opaque WireGuard ciphertext datagrams.
	TransportUDP = "udp"
	// TransportTLSTCP relays opaque WireGuard ciphertext frames over TLS.
	TransportTLSTCP = "tls_tcp"

	// MaxTicketTTL bounds how long an issued relay ticket may be reused.
	MaxTicketTTL = 10 * time.Minute
	// MaxTicketClockSkew bounds tolerated issuer clock skew.
	MaxTicketClockSkew = 2 * time.Minute
)

var (
	ErrTicketInvalid     = errors.New("relay ticket invalid")
	ErrTicketExpired     = errors.New("relay ticket expired")
	ErrTicketReplay      = errors.New("relay ticket replay")
	ErrTicketSuperseded  = errors.New("relay ticket superseded")
	ErrPairMismatch      = errors.New("relay pair mismatch")
	ErrTransportMismatch = errors.New("relay transport mismatch")
	ErrRateLimited       = errors.New("relay rate limited")
	ErrPairLimit         = errors.New("relay pair limit reached")
)

var (
	relayIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	relayNoncePattern      = regexp.MustCompile(`^[A-Za-z0-9._:-]{16,128}$`)
)

// RelayTicket is the short-lived authorization a peer presents to the relay.
// It binds a source runtime to exactly one peer runtime for a single pair and
// carries no WireGuard key material.
type RelayTicket struct {
	DeploymentID    string    `json:"deploymentId"`
	SessionID       string    `json:"sessionId"`
	PairID          string    `json:"pairId"`
	SourceRuntimeID string    `json:"sourceRuntimeId"`
	PeerRuntimeID   string    `json:"peerRuntimeId"`
	RelayID         string    `json:"relayId"`
	Transport       string    `json:"transport"`
	PolicyEpoch     int64     `json:"policyEpoch"`
	IssuedAt        time.Time `json:"issuedAt"`
	ExpiresAt       time.Time `json:"expiresAt"`
	Nonce           string    `json:"nonce"`
	Signature       string    `json:"signature,omitempty"`
}

// Sign returns a copy of the ticket carrying an Ed25519 signature over the
// canonical claim encoding.
func (t RelayTicket) Sign(privateKey ed25519.PrivateKey) (RelayTicket, error) {
	if len(privateKey) != ed25519.PrivateKeySize {
		return RelayTicket{}, fmt.Errorf("%w: signing key size", ErrTicketInvalid)
	}
	payload, err := t.canonicalBytes()
	if err != nil {
		return RelayTicket{}, err
	}
	t.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(privateKey, payload))
	return t, nil
}

// Wire encodes the signed ticket for the relay handshake frame.
func (t RelayTicket) Wire() ([]byte, error) {
	return json.Marshal(t)
}

func (t RelayTicket) canonicalBytes() ([]byte, error) {
	t.Signature = ""
	return json.Marshal(t)
}

func (t RelayTicket) pairKey() string {
	return t.RelayID + "\x00" + t.PairID
}

// ParseTicket decodes a signed relay ticket without verifying it.
func ParseTicket(raw []byte) (RelayTicket, error) {
	var ticket RelayTicket
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&ticket); err != nil {
		return RelayTicket{}, fmt.Errorf("%w: %v", ErrTicketInvalid, err)
	}
	return ticket, nil
}

func (t RelayTicket) validateStructure(now time.Time) error {
	for _, identifier := range []string{t.DeploymentID, t.SessionID, t.PairID, t.SourceRuntimeID, t.PeerRuntimeID, t.RelayID} {
		if !relayIdentifierPattern.MatchString(identifier) {
			return fmt.Errorf("%w: identifier", ErrTicketInvalid)
		}
	}
	if t.SourceRuntimeID == t.PeerRuntimeID {
		return fmt.Errorf("%w: runtime roles", ErrTicketInvalid)
	}
	if t.Transport != TransportUDP && t.Transport != TransportTLSTCP {
		return fmt.Errorf("%w: transport", ErrTicketInvalid)
	}
	if t.PolicyEpoch < 1 {
		return fmt.Errorf("%w: policy epoch", ErrTicketInvalid)
	}
	if !relayNoncePattern.MatchString(t.Nonce) {
		return fmt.Errorf("%w: nonce", ErrTicketInvalid)
	}
	if t.IssuedAt.IsZero() || t.ExpiresAt.IsZero() {
		return fmt.Errorf("%w: timestamps", ErrTicketInvalid)
	}
	ttl := t.ExpiresAt.Sub(t.IssuedAt)
	if ttl <= 0 || ttl > MaxTicketTTL {
		return fmt.Errorf("%w: ticket lifetime", ErrTicketInvalid)
	}
	if t.IssuedAt.After(now.Add(MaxTicketClockSkew)) {
		return fmt.Errorf("%w: issued in future", ErrTicketInvalid)
	}
	if !t.ExpiresAt.After(now) {
		return ErrTicketExpired
	}
	return nil
}

// requireTransport rejects a ticket that was issued for a different relay
// transport than the one that received it, so a UDP ticket cannot be presented
// to the TLS stream listener and vice versa.
func (t RelayTicket) requireTransport(want string) error {
	if t.Transport != want {
		return fmt.Errorf("%w: ticket transport %q cannot use %q", ErrTransportMismatch, t.Transport, want)
	}
	return nil
}

// ValidatePair verifies that two verified tickets describe the two directions
// of one authorized relay pair.
func ValidatePair(a, b RelayTicket) error {
	if a.PairID != b.PairID || a.RelayID != b.RelayID || a.DeploymentID != b.DeploymentID ||
		a.SessionID != b.SessionID || a.Transport != b.Transport || a.PolicyEpoch != b.PolicyEpoch {
		return fmt.Errorf("%w: scope", ErrPairMismatch)
	}
	if a.SourceRuntimeID != b.PeerRuntimeID || a.PeerRuntimeID != b.SourceRuntimeID {
		return fmt.Errorf("%w: runtime binding", ErrPairMismatch)
	}
	if a.Nonce == b.Nonce {
		return fmt.Errorf("%w: nonce reuse", ErrPairMismatch)
	}
	return nil
}

// TicketVerifier authenticates relay tickets and enforces replay and epoch
// supersession with a bounded, expiring cache.
type TicketVerifier struct {
	publicKey ed25519.PublicKey
	now       func() time.Time
	replay    *ReplayCache
}

// NewTicketVerifier builds a verifier from a 32-byte Ed25519 public key.
func NewTicketVerifier(publicKey ed25519.PublicKey) (*TicketVerifier, error) {
	if len(publicKey) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: public key size", ErrTicketInvalid)
	}
	key := make(ed25519.PublicKey, ed25519.PublicKeySize)
	copy(key, publicKey)
	return &TicketVerifier{publicKey: key, now: time.Now, replay: NewReplayCache()}, nil
}

// Verify parses, authenticates, time-checks, and admits a relay ticket.
func (v *TicketVerifier) Verify(raw []byte) (RelayTicket, error) {
	ticket, err := ParseTicket(raw)
	if err != nil {
		return RelayTicket{}, err
	}
	now := v.now().UTC()
	if err := ticket.validateStructure(now); err != nil {
		return RelayTicket{}, err
	}
	signature, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(ticket.Signature))
	if err != nil || len(signature) != ed25519.SignatureSize {
		return RelayTicket{}, fmt.Errorf("%w: signature encoding", ErrTicketInvalid)
	}
	payload, err := ticket.canonicalBytes()
	if err != nil {
		return RelayTicket{}, err
	}
	if !ed25519.Verify(v.publicKey, payload, signature) {
		return RelayTicket{}, fmt.Errorf("%w: signature", ErrTicketInvalid)
	}
	if err := v.replay.Admit(ticket.PairID, ticket.PolicyEpoch, ticket.Nonce, ticket.ExpiresAt, now); err != nil {
		return RelayTicket{}, err
	}
	return ticket, nil
}

// Revoke supersedes every admitted ticket for a pair.
func (v *TicketVerifier) Revoke(pairID string) int64 {
	return v.replay.Revoke(pairID)
}

type replayEntry struct {
	pairID    string
	epoch     int64
	expiresAt time.Time
}

// ReplayCache tracks admitted nonces and the highest observed policy epoch per
// pair. Nonces expire with their ticket and are evicted when a pair supersedes
// an older epoch.
type ReplayCache struct {
	mu      sync.Mutex
	entries map[string]replayEntry
	epochs  map[string]int64
}

// NewReplayCache returns an empty replay cache.
func NewReplayCache() *ReplayCache {
	return &ReplayCache{entries: map[string]replayEntry{}, epochs: map[string]int64{}}
}

// Admit records a nonce and enforces replay and epoch supersession atomically.
func (c *ReplayCache) Admit(pairID string, epoch int64, nonce string, expiresAt, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked(now)
	if epoch < c.epochs[pairID] {
		return ErrTicketSuperseded
	}
	key := pairID + "\x00" + nonce
	if _, seen := c.entries[key]; seen {
		return ErrTicketReplay
	}
	if epoch > c.epochs[pairID] {
		c.epochs[pairID] = epoch
		for entryKey, entry := range c.entries {
			if entry.pairID == pairID && entry.epoch < epoch {
				delete(c.entries, entryKey)
			}
		}
	}
	c.entries[key] = replayEntry{pairID: pairID, epoch: epoch, expiresAt: expiresAt}
	return nil
}

// Revoke advances the pair epoch and drops all recorded nonces for it.
func (c *ReplayCache) Revoke(pairID string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.epochs[pairID] + 1
	c.epochs[pairID] = next
	for key, entry := range c.entries {
		if entry.pairID == pairID {
			delete(c.entries, key)
		}
	}
	return next
}

func (c *ReplayCache) pruneLocked(now time.Time) {
	for key, entry := range c.entries {
		if !entry.expiresAt.After(now) {
			delete(c.entries, key)
		}
	}
}
