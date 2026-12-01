package pluginsdk

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestUnixBootstrapAndDrain(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("use the pinned loopback TLS transport on Windows")
	}
	dir, err := os.MkdirTemp("", "s-rpc-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	check, err := net.Listen("unix", filepath.Join(dir, "test.sock"))
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("environment does not permit Unix socket bind: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = check.Close()
	address := filepath.Join(dir, "p.sock")
	id := Identity{PluginID: "example.driver", Version: "1.0", ProtocolMajor: ProtocolMajor}
	b, err := NewBootstrap("unix", address)
	if err != nil {
		t.Fatal(err)
	}
	var input bytes.Buffer
	if err := WriteBootstrap(&input, b); err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(ServerOptions{Identity: id})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	exit := make(chan error, 1)
	go func() { exit <- server.Serve(ctx, &input) }()
	for {
		fi, err := os.Stat(address)
		if err == nil && fi.Mode().Perm() == 0o600 {
			break
		}
		select {
		case err := <-exit:
			t.Fatalf("serve exited before creating private socket: %v", err)
		case <-ctx.Done():
			t.Fatal("private socket did not become ready")
		case <-time.After(time.Millisecond):
		}
	}
	opts := b.ClientOptions(id)
	wrong := opts
	wrong.LaunchSecret = make([]byte, LaunchSecretBytes)
	if c, err := Dial(ctx, wrong); !errors.Is(err, ErrHandshake) {
		t.Fatalf("incorrect secret accepted (%v / %v)", c, err)
	}
	c, err := Dial(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-exit; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(address); !os.IsNotExist(err) {
		t.Fatalf("socket remained after exit: %v", err)
	}
}

func TestPinnedTLS(t *testing.T) {
	t.Parallel()
	b, err := NewBootstrap("tcp", "127.0.0.1:12345")
	if err != nil {
		t.Fatal(err)
	}
	cert, err := tlsCertificate(b.TLS)
	if err != nil {
		t.Fatal(err)
	}
	id := Identity{PluginID: "example.driver", Version: "1.0", ProtocolMajor: ProtocolMajor}
	for _, test := range []struct {
		name   string
		badPin bool
	}{
		{name: "valid pin"},
		{name: "wrong leaf", badPin: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			server, err := NewServer(ServerOptions{Identity: id})
			if err != nil {
				t.Fatal(err)
			}
			local, remote := net.Pipe()
			cfg := tlsConfig()
			cfg.Certificates = []tls.Certificate{cert}
			done := make(chan error, 1)
			go func() { done <- server.ServeConn(ctx, tls.Server(remote, cfg), b.LaunchSecret) }()
			pin := sha256.Sum256(b.TLS.CertificateDER)
			if test.badPin {
				pin[0] ^= 0xff
			}
			c, err := NewClient(ctx, tls.Client(local, pinnedTLS(pin)), b.LaunchSecret, id)
			if test.badPin {
				if !errors.Is(err, ErrHandshake) {
					t.Fatalf("wrong pin = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if err := c.Ping(ctx); err != nil {
				t.Fatal(err)
			}
			if err := c.Drain(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBootstrapRejectsPublicAddressesAndUnboundedConfig(t *testing.T) {
	t.Parallel()
	for _, addr := range []string{"example.com:443", "0.0.0.0:8080", "127.0.0.1:0"} {
		if _, err := NewBootstrap("tcp", addr); !errors.Is(err, ErrBootstrap) {
			t.Errorf("address %q accepted: %v", addr, err)
		}
	}
	if _, err := readBootstrap(t.Context(), bytes.NewReader(make([]byte, maxBootstrapBytes+1))); !errors.Is(err, ErrBootstrap) {
		t.Fatalf("oversized bootstrap = %v", err)
	}
	client, peer := net.Pipe()
	defer peer.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewClient(ctx, client, make([]byte, LaunchSecretBytes), Identity{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled handshake = %v", err)
	}
}
