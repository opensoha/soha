package pluginsdk

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"
)

// ClientOptions uses only the launch secret and public leaf pin. The private
// TLS key is needed exclusively by the receiving subprocess.
type ClientOptions struct {
	Network       string
	Address       string
	LaunchSecret  []byte
	TLSLeafSHA256 [sha256.Size]byte
	Expected      Identity
}

func (b Bootstrap) ClientOptions(expected Identity) ClientOptions {
	opts := ClientOptions{
		Network: b.Network, Address: b.Address,
		LaunchSecret: bytes.Clone(b.LaunchSecret), Expected: expected,
	}
	if b.TLS != nil {
		opts.TLSLeafSHA256 = sha256.Sum256(b.TLS.CertificateDER)
	}
	return opts
}

// Dial opens a secure transport and verifies the complete launch handshake.
func Dial(ctx context.Context, opts ClientOptions) (*Client, error) {
	if !validAddress(opts.Network, opts.Address) || !opts.Expected.validate() ||
		len(opts.LaunchSecret) != LaunchSecretBytes || opts.Network == "tcp" && opts.TLSLeafSHA256 == [sha256.Size]byte{} {
		return nil, ErrBootstrap
	}
	dialer := net.Dialer{Timeout: handshakeTimeout}
	if opts.Network == "unix" && !privateDirectory(opts.Address) {
		return nil, ErrBootstrap
	}
	conn, err := dialer.DialContext(ctx, opts.Network, opts.Address)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrClosed
	}
	if opts.Network == "tcp" {
		conn = tls.Client(conn, pinnedTLS(opts.TLSLeafSHA256))
	}
	return NewClient(ctx, conn, opts.LaunchSecret, opts.Expected)
}

// Serve reads private stdin bootstrap, listens, and serves a single authenticated
// supervisor. It returns after graceful drain or cancellation.
func (s *Server) Serve(ctx context.Context, input io.Reader) error {
	if err := s.start(); err != nil {
		return err
	}
	b, err := readBootstrap(ctx, input)
	if err != nil {
		return err
	}
	defer b.erase()
	listener, err := listen(b)
	if err != nil {
		return err
	}
	defer listener.Close()
	s.mu.Lock()
	if s.draining {
		s.mu.Unlock()
		return nil
	}
	s.connections.listener = listener
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.connections.listener = nil
		s.mu.Unlock()
	}()
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	return s.accept(ctx, listener, b.LaunchSecret)
}

func (s *Server) accept(ctx context.Context, listener net.Listener, secret []byte) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			select {
			case <-s.idle:
				return nil
			default:
				return ErrClosed
			}
		}
		err = s.serveConn(ctx, conn, secret)
		_ = conn.Close()
		if err != ErrHandshake {
			return err
		}
	}
}

func listen(b Bootstrap) (net.Listener, error) {
	if b.Network == "tcp" {
		cert, err := tlsCertificate(b.TLS)
		if err != nil {
			return nil, err
		}
		cfg := tlsConfig()
		cfg.Certificates = []tls.Certificate{cert}
		listener, err := net.Listen("tcp", b.Address)
		if err != nil {
			return nil, ErrClosed
		}
		return tls.NewListener(listener, cfg), nil
	}
	if !privateDirectory(b.Address) {
		return nil, ErrBootstrap
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: b.Address, Net: "unix"})
	if err != nil {
		return nil, ErrClosed
	}
	if err := os.Chmod(b.Address, 0o600); err != nil {
		_ = listener.Close()
		return nil, ErrBootstrap
	}
	return listener, nil
}

func privateDirectory(address string) bool {
	dir, err := os.Lstat(filepath.Dir(address))
	return err == nil && dir.IsDir() && dir.Mode().Perm() == 0o700
}

func tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13,
		NextProtos: []string{Protocol},
	}
}

func pinnedTLS(pin [sha256.Size]byte) *tls.Config {
	cfg := tlsConfig()
	cfg.InsecureSkipVerify = true // VerifyConnection requires the launch-specific leaf.
	cfg.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) != 1 || state.NegotiatedProtocol != Protocol {
			return ErrHandshake
		}
		leaf := state.PeerCertificates[0]
		actual := sha256.Sum256(leaf.Raw)
		now := time.Now()
		if subtle.ConstantTimeCompare(pin[:], actual[:]) != 1 || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
			return ErrHandshake
		}
		return nil
	}
	return cfg
}

func newTLSBootstrap() (*TLSBootstrap, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, ErrBootstrap
	}
	now := time.Now()
	leaf := &x509.Certificate{
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(15 * time.Minute),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, key.Public(), key)
	if err != nil {
		return nil, ErrBootstrap
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, ErrBootstrap
	}
	return &TLSBootstrap{CertificateDER: der, PrivateKeyDER: pkcs8}, nil
}

func tlsCertificate(b *TLSBootstrap) (tls.Certificate, error) {
	leaf, err := x509.ParseCertificate(b.CertificateDER)
	if err != nil {
		return tls.Certificate{}, ErrBootstrap
	}
	key, err := x509.ParsePKCS8PrivateKey(b.PrivateKeyDER)
	signer, ok := key.(crypto.Signer)
	if err != nil || !ok {
		return tls.Certificate{}, ErrBootstrap
	}
	pub, err := x509.MarshalPKIXPublicKey(signer.Public())
	if err != nil || !bytes.Equal(pub, leaf.RawSubjectPublicKeyInfo) {
		return tls.Certificate{}, ErrBootstrap
	}
	return tls.Certificate{Certificate: [][]byte{b.CertificateDER}, PrivateKey: signer, Leaf: leaf}, nil
}
