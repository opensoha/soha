package pluginsdk

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"strconv"
	"strings"
)

const maxBootstrapBytes = 64 << 10

// Bootstrap is sent once over private subprocess stdin. Close stdin after
// writing it. It contains launch secrets and must stay out of logs and disk.
type Bootstrap struct {
	Network      string        `json:"network"`
	Address      string        `json:"address"`
	LaunchSecret []byte        `json:"launchSecret"`
	TLS          *TLSBootstrap `json:"tls,omitempty"`
}

type TLSBootstrap struct {
	CertificateDER []byte `json:"certificateDER"`
	PrivateKeyDER  []byte `json:"privateKeyDER"`
}

// NewBootstrap generates the one-time launch secret and, for TCP, a TLS leaf.
func NewBootstrap(network, address string) (Bootstrap, error) {
	b := Bootstrap{Network: network, Address: address, LaunchSecret: make([]byte, LaunchSecretBytes)}
	if !validAddress(network, address) {
		return Bootstrap{}, ErrBootstrap
	}
	rand.Read(b.LaunchSecret)
	if network == "tcp" {
		cfg, err := newTLSBootstrap()
		if err != nil {
			b.erase()
			return Bootstrap{}, err
		}
		b.TLS = cfg
	}
	return b, nil
}

func WriteBootstrap(w io.Writer, b Bootstrap) error {
	if w == nil || !b.valid() {
		return ErrBootstrap
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return ErrBootstrap
	}
	defer clear(raw)
	if len(raw) > maxBootstrapBytes {
		return ErrBootstrap
	}
	if n, err := w.Write(raw); err != nil || n != len(raw) {
		return ErrBootstrap
	}
	return nil
}

func readBootstrap(ctx context.Context, input io.Reader) (Bootstrap, error) {
	if ctx.Err() != nil {
		return Bootstrap{}, ctx.Err()
	}
	if input == nil {
		return Bootstrap{}, ErrBootstrap
	}
	if closer, ok := input.(io.Closer); ok {
		stop := context.AfterFunc(ctx, func() { _ = closer.Close() })
		defer stop()
	}
	raw, err := io.ReadAll(io.LimitReader(input, maxBootstrapBytes+1))
	defer clear(raw)
	if ctx.Err() != nil {
		return Bootstrap{}, ctx.Err()
	}
	var b Bootstrap
	if err != nil || len(raw) > maxBootstrapBytes || decodeObject(raw, &b) != nil || !b.valid() {
		b.erase()
		return Bootstrap{}, ErrBootstrap
	}
	return b, nil
}

func (b Bootstrap) valid() bool {
	if !validAddress(b.Network, b.Address) || len(b.LaunchSecret) != LaunchSecretBytes {
		return false
	}
	if b.Network == "unix" {
		return b.TLS == nil
	}
	return b.TLS != nil && len(b.TLS.CertificateDER) > 0 && len(b.TLS.PrivateKeyDER) > 0 &&
		len(b.TLS.CertificateDER)+len(b.TLS.PrivateKeyDER) <= maxBootstrapBytes/2
}

func (b Bootstrap) erase() {
	clear(b.LaunchSecret)
	if b.TLS != nil {
		clear(b.TLS.PrivateKeyDER)
	}
}

func validAddress(network, address string) bool {
	switch network {
	case "unix":
		return len(address) <= 4096 && filepath.IsAbs(address) && filepath.Clean(address) == address &&
			filepath.Dir(address) != address && !strings.ContainsRune(address, 0)
	case "tcp":
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return false
		}
		p, err := strconv.ParseUint(port, 10, 16)
		ip := net.ParseIP(host)
		return err == nil && p != 0 && ip != nil && ip.IsLoopback()
	default:
		return false
	}
}
