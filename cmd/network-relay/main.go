package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/opensoha/soha/internal/networkrelay"
)

const (
	defaultHealthListen      = "127.0.0.1:8091"
	defaultMaxPacketsPerSec  = 2000
	defaultMaxBytesPerSecond = 8 << 20
	defaultMaxPairs          = 4096
)

type config struct {
	listenTLSTCP        string
	listenUDP           string
	healthListen        string
	certFile            string
	keyFile             string
	ticketPublicKeyFile string
	maxPacketsPerSecond int
	maxBytesPerSecond   int
	maxPairs            int
}

func main() {
	os.Exit(run())
}

func run() int {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return fail(err)
	}
	if err := serve(cfg, logger); err != nil {
		return fail(err)
	}
	return 0
}

func fail(err error) int {
	_, _ = fmt.Fprintln(os.Stderr, err)
	return 1
}

func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{
		listenTLSTCP:        strings.TrimSpace(getenv("SOHA_NETWORK_RELAY_LISTEN_TLS_TCP")),
		listenUDP:           strings.TrimSpace(getenv("SOHA_NETWORK_RELAY_LISTEN_UDP")),
		healthListen:        strings.TrimSpace(getenv("SOHA_NETWORK_RELAY_HEALTH_LISTEN")),
		certFile:            strings.TrimSpace(getenv("SOHA_NETWORK_RELAY_TLS_CERT_FILE")),
		keyFile:             strings.TrimSpace(getenv("SOHA_NETWORK_RELAY_TLS_KEY_FILE")),
		ticketPublicKeyFile: strings.TrimSpace(getenv("SOHA_NETWORK_RELAY_TICKET_PUBLIC_KEY_FILE")),
	}
	if cfg.listenTLSTCP == "" && cfg.listenUDP == "" {
		return config{}, fmt.Errorf("network relay requires SOHA_NETWORK_RELAY_LISTEN_TLS_TCP or SOHA_NETWORK_RELAY_LISTEN_UDP")
	}
	if cfg.ticketPublicKeyFile == "" {
		return config{}, fmt.Errorf("network relay requires SOHA_NETWORK_RELAY_TICKET_PUBLIC_KEY_FILE")
	}
	if cfg.listenTLSTCP != "" && (cfg.certFile == "" || cfg.keyFile == "") {
		return config{}, fmt.Errorf("TLS relay requires SOHA_NETWORK_RELAY_TLS_CERT_FILE and SOHA_NETWORK_RELAY_TLS_KEY_FILE")
	}
	if cfg.healthListen == "" {
		cfg.healthListen = defaultHealthListen
	}
	limits := []struct {
		name     string
		value    *int
		fallback int
	}{
		{"SOHA_NETWORK_RELAY_RATE_LIMIT_MAX_PACKETS_PER_SECOND", &cfg.maxPacketsPerSecond, defaultMaxPacketsPerSec},
		{"SOHA_NETWORK_RELAY_RATE_LIMIT_MAX_BYTES_PER_SECOND", &cfg.maxBytesPerSecond, defaultMaxBytesPerSecond},
		{"SOHA_NETWORK_RELAY_RATE_LIMIT_MAX_PAIRS", &cfg.maxPairs, defaultMaxPairs},
	}
	for _, limit := range limits {
		value, err := positiveInt(getenv(limit.name), limit.fallback)
		if err != nil {
			return config{}, err
		}
		*limit.value = value
	}
	return cfg, nil
}

func positiveInt(raw string, fallback int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("relay limit %q must be a positive integer", raw)
	}
	return value, nil
}

func loadPublicKey(path string) (ed25519.PublicKey, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- the ticket key path is an operator-controlled environment value.
	if err != nil {
		return nil, fmt.Errorf("read relay ticket public key: %w", err)
	}
	if block, _ := pem.Decode(raw); block != nil {
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse relay ticket public key: %w", err)
		}
		key, ok := parsed.(ed25519.PublicKey)
		if !ok {
			return nil, fmt.Errorf("relay ticket public key is not Ed25519")
		}
		return key, nil
	}
	text := strings.TrimSpace(string(raw))
	encodings := []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding}
	for _, encoding := range encodings {
		decoded, err := encoding.DecodeString(text)
		if err == nil && len(decoded) == ed25519.PublicKeySize {
			return ed25519.PublicKey(decoded), nil
		}
	}
	return nil, fmt.Errorf("relay ticket public key must be a 32-byte Ed25519 key")
}

func serve(cfg config, logger *slog.Logger) error {
	publicKey, err := loadPublicKey(cfg.ticketPublicKeyFile)
	if err != nil {
		return err
	}
	verifier, err := networkrelay.NewTicketVerifier(publicKey)
	if err != nil {
		return err
	}
	limiter := networkrelay.NewPairLimiter(cfg.maxPairs, cfg.maxPacketsPerSecond, cfg.maxBytesPerSecond)
	server, err := networkrelay.NewServer(verifier, limiter, logger)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, 4)
	startHealth(ctx, cfg.healthListen, errs)
	if err := startTLS(ctx, cfg, server, errs); err != nil {
		return err
	}
	if err := startUDP(ctx, cfg.listenUDP, verifier, limiter, errs); err != nil {
		return err
	}
	logger.Info("network relay started",
		"event", "network_relay.started",
		"tlsListen", cfg.listenTLSTCP,
		"udpListen", cfg.listenUDP,
		"healthListen", cfg.healthListen,
	)
	select {
	case <-ctx.Done():
		return nil
	case err := <-errs:
		return err
	}
}

func startHealth(ctx context.Context, address string, errs chan<- error) {
	server := &http.Server{
		Addr:              address,
		Handler:           networkrelay.HealthHandler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		err := server.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errs <- err
	}()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
}

func startTLS(ctx context.Context, cfg config, server *networkrelay.Server, errs chan<- error) error {
	if cfg.listenTLSTCP == "" {
		return nil
	}
	certificate, err := tls.LoadX509KeyPair(cfg.certFile, cfg.keyFile)
	if err != nil {
		return fmt.Errorf("load relay TLS certificate: %w", err)
	}
	listener, err := tls.Listen("tcp", cfg.listenTLSTCP, &tls.Config{
		Certificates: []tls.Certificate{certificate},
		MinVersion:   tls.VersionTLS13,
	})
	if err != nil {
		return fmt.Errorf("listen relay TLS: %w", err)
	}
	go func() {
		err := server.Serve(ctx, listener)
		_ = listener.Close()
		errs <- err
	}()
	go func() {
		<-ctx.Done()
		_ = listener.Close()
	}()
	return nil
}

func startUDP(ctx context.Context, address string, verifier *networkrelay.TicketVerifier, limiter *networkrelay.PairLimiter, errs chan<- error) error {
	if address == "" {
		return nil
	}
	resolved, err := net.ResolveUDPAddr("udp", address)
	if err != nil {
		return fmt.Errorf("resolve relay UDP listen: %w", err)
	}
	conn, err := net.ListenUDP("udp", resolved)
	if err != nil {
		return fmt.Errorf("listen relay UDP: %w", err)
	}
	transport, err := networkrelay.NewUDPTransport(conn)
	if err != nil {
		_ = conn.Close()
		return err
	}
	relay, err := networkrelay.NewPacketRelay(verifier, limiter)
	if err != nil {
		_ = conn.Close()
		return err
	}
	go func() {
		err := transport.Serve(ctx, relay)
		_ = conn.Close()
		errs <- err
	}()
	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()
	return nil
}
