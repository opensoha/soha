package networkrelay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

const defaultPairWaitTimeout = 30 * time.Second

// Server pairs two authenticated streams that present complementary tickets
// for the same relay pair and then forwards opaque frames between them.
type Server struct {
	verifier    *TicketVerifier
	limiter     *PairLimiter
	logger      *slog.Logger
	pairTimeout time.Duration
	mu          sync.Mutex
	waiting     map[string]*pendingPeer
}

type pendingPeer struct {
	conn   net.Conn
	ticket RelayTicket
	ready  chan *pairedSession
}

type pairedSession struct {
	partner       net.Conn
	partnerTicket RelayTicket
	done          chan error
	err           error
}

// NewServer assembles a relay pairing server.
func NewServer(verifier *TicketVerifier, limiter *PairLimiter, logger *slog.Logger) (*Server, error) {
	if verifier == nil || limiter == nil {
		return nil, fmt.Errorf("relay server requires a ticket verifier and pair limiter")
	}
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Server{
		verifier:    verifier,
		limiter:     limiter,
		logger:      logger,
		pairTimeout: defaultPairWaitTimeout,
		waiting:     map[string]*pendingPeer{},
	}, nil
}

// ServeStream authenticates one accepted stream and relays it once its partner
// arrives. It blocks until the session ends.
func (s *Server) ServeStream(ctx context.Context, conn net.Conn) error {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(s.pairTimeout))
	ticket, err := ReadTicket(conn, s.verifier)
	if err != nil {
		_ = WriteAck(conn, err)
		return err
	}
	if err := ticket.requireTransport(TransportTLSTCP); err != nil {
		_ = WriteAck(conn, err)
		return err
	}
	key := ticket.pairKey()
	if err := s.limiter.Admit(key); err != nil {
		_ = WriteAck(conn, err)
		return err
	}
	peer, partner := s.register(key, conn, ticket)
	if partner == nil {
		return s.awaitPartner(ctx, key, peer)
	}
	return s.joinPartner(ctx, partner, conn, ticket)
}

// Serve accepts TLS/plain-TCP streams until the listener closes or the context
// is canceled.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go func() {
			if err := s.ServeStream(ctx, conn); err != nil {
				s.logger.Warn("relay stream ended", "error", err)
			}
		}()
	}
}

func (s *Server) register(key string, conn net.Conn, ticket RelayTicket) (*pendingPeer, *pendingPeer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pending, exists := s.waiting[key]; exists {
		delete(s.waiting, key)
		return nil, pending
	}
	peer := &pendingPeer{conn: conn, ticket: ticket, ready: make(chan *pairedSession, 1)}
	s.waiting[key] = peer
	return peer, nil
}

func (s *Server) unregister(key string, peer *pendingPeer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting[key] == peer {
		delete(s.waiting, key)
	}
}

func (s *Server) awaitPartner(ctx context.Context, key string, peer *pendingPeer) error {
	defer s.unregister(key, peer)
	waitCtx, cancel := context.WithTimeout(ctx, s.pairTimeout)
	defer cancel()
	select {
	case session := <-peer.ready:
		return s.finishFirst(waitCtx, peer.conn, session)
	case <-waitCtx.Done():
		return waitCtx.Err()
	}
}

func (s *Server) finishFirst(ctx context.Context, conn net.Conn, session *pairedSession) error {
	if session.err != nil {
		_ = WriteAck(conn, session.err)
		return session.err
	}
	_ = conn.SetDeadline(time.Time{})
	if err := WriteAck(conn, nil); err != nil {
		return err
	}
	select {
	case err := <-session.done:
		return normalizeRelayError(err)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) joinPartner(ctx context.Context, first *pendingPeer, secondConn net.Conn, secondTicket RelayTicket) error {
	if err := ValidatePair(first.ticket, secondTicket); err != nil {
		first.ready <- &pairedSession{err: err}
		_ = WriteAck(secondConn, err)
		return err
	}
	session := &pairedSession{partner: secondConn, partnerTicket: secondTicket, done: make(chan error, 1)}
	first.ready <- session
	_ = secondConn.SetDeadline(time.Time{})
	if err := WriteAck(secondConn, nil); err != nil {
		session.done <- err
		return err
	}
	relayErr := RelayStreamPair(ctx, first.conn, secondConn, first.ticket.pairKey(), s.limiter)
	session.done <- relayErr
	return normalizeRelayError(relayErr)
}

// HealthHandler serves the relay liveness probe.
func HealthHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
		writer.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(writer, "ok\n")
	})
	return mux
}
