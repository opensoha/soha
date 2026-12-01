package pluginsdk

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net"
	"slices"
	"sync"
	"time"
)

// ActionFunc receives request metadata and a bidirectional byte stream. It
// returns optional response metadata. It must stop work when ctx is canceled.
type ActionFunc func(ctx context.Context, metadata json.RawMessage, body io.ReadWriter) (json.RawMessage, error)

type ServerOptions struct {
	Identity    Identity
	HealthCheck func(context.Context) error
}

// Server registers declared actions and serves one supervisor session.
type Server struct {
	id      Identity
	actions map[string]ActionFunc
	slots   map[Slot]bool
	health  func(context.Context) error

	mu                sync.Mutex
	started, draining bool
	idle              chan struct{}
	connections       struct {
		listener net.Listener
		peer     net.Conn
	}
	active map[uint64]*stream
}

func NewServer(opts ServerOptions) (*Server, error) {
	if !opts.Identity.validate() {
		return nil, ErrInvalidRequest
	}
	id := opts.Identity
	id.Slots, id.Capabilities = slices.Clone(id.Slots), slices.Clone(id.Capabilities)
	return &Server{
		id: id, health: opts.HealthCheck, slots: make(map[Slot]bool),
		actions: make(map[string]ActionFunc), active: make(map[uint64]*stream),
		idle: make(chan struct{}),
	}, nil
}

// RegisterAction exposes a single allowlisted action. Complete registration
// before starting the server.
func (s *Server) RegisterAction(name string, fn ActionFunc) error {
	switch Slot(name) {
	case SlotStorageDriver, SlotAIAuthProvider, SlotObserveSignalProvider, SlotIdentityCredentialBroker, SlotNetworkProxyEngine:
		return ErrInvalidRequest
	}
	return s.register("", map[string]ActionFunc{name: fn})
}

func (s *Server) register(slot Slot, actions map[string]ActionFunc) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.draining || slot != "" && (!slices.Contains(s.id.Slots, slot) || s.slots[slot]) {
		return ErrInvalidRequest
	}
	for name, fn := range actions {
		if !namePattern.MatchString(name) || fn == nil || s.actions[name] != nil {
			return ErrInvalidRequest
		}
	}
	for name, fn := range actions {
		s.actions[name] = fn
	}
	if slot != "" {
		s.slots[slot] = true
	}
	return nil
}

func (s *Server) start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.draining || len(s.slots) != len(s.id.Slots) {
		return ErrInvalidRequest
	}
	s.started = true
	return nil
}

// ServeConn serves an already private connection and takes ownership of it.
// Use Serve for a subprocess reading its launch configuration from stdin.
func (s *Server) ServeConn(ctx context.Context, conn net.Conn, secret []byte) error {
	if conn == nil {
		return ErrHandshake
	}
	defer conn.Close()
	if err := s.start(); err != nil {
		return err
	}
	return s.serveConn(ctx, conn, secret)
}

func (s *Server) serveConn(ctx context.Context, conn net.Conn, secret []byte) error {
	s.mu.Lock()
	if s.draining {
		s.mu.Unlock()
		return nil
	}
	s.connections.peer = conn
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.connections.peer = nil
		s.mu.Unlock()
	}()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	w := &wire{conn: conn}
	if err := s.handshake(ctx, w, secret); err != nil {
		return err
	}
	session, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		s.beginDrain()
		_ = conn.Close()
		<-s.idle
	}()
	err := s.dispatch(session, w)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (s *Server) handshake(ctx context.Context, w *wire, secret []byte) error {
	if len(secret) != LaunchSecretBytes || w.conn.SetDeadline(handshakeDeadline(ctx)) != nil {
		return ErrHandshake
	}
	request, err := w.read()
	if err != nil || request.Kind != "hello" {
		return ErrHandshake
	}
	defer clear(request.Secret)
	if subtle.ConstantTimeCompare(secret, request.Secret) != 1 || !s.id.equal(*request.Identity) {
		return ErrHandshake
	}
	if w.send(frame{Kind: "welcome", Protocol: Protocol, Identity: &s.id}) != nil ||
		w.conn.SetDeadline(time.Time{}) != nil {
		return ErrHandshake
	}
	return nil
}

func (s *Server) dispatch(ctx context.Context, w *wire) error {
	var last uint64
	stopped := make(chan struct{})
	defer close(stopped)
	draining := false
	for {
		f, err := w.read()
		if err != nil {
			select {
			case <-s.idle:
				return nil
			default:
			}
			if err == ErrProtocol {
				return err
			}
			return ErrClosed
		}
		switch f.Kind {
		case "open":
			if f.ID <= last {
				return ErrProtocol
			}
			last = f.ID
			if err := s.open(ctx, w, f); err != nil {
				return err
			}
		case "drain":
			if draining {
				return ErrProtocol
			}
			s.beginDrain()
			go s.replyDrained(w, stopped)
			draining = true
		case "data", "ack", "half", "cancel":
			if f.ID > last || !s.deliver(f) {
				return ErrProtocol
			}
		default:
			return ErrProtocol
		}
	}
}

func (s *Server) replyDrained(w *wire, stop <-chan struct{}) {
	select {
	case <-stop:
		return
	case <-s.idle:
	}
	_ = w.send(frame{Kind: "drained"})
	_ = w.conn.Close()
}

func (s *Server) deliver(f frame) bool {
	s.mu.Lock()
	call := s.active[f.ID]
	s.mu.Unlock()
	if call == nil {
		return true // A handler can finish before the last peer frame arrives.
	}
	if f.Kind == "cancel" {
		call.cancel()
		return true
	}
	return call.accept(f)
}

func (s *Server) open(ctx context.Context, w *wire, f frame) error {
	handler := s.actions[f.Name]
	if f.Name == "" {
		handler = s.ping
	}
	s.mu.Lock()
	var code Code
	switch {
	case s.draining:
		code = ErrDraining
	case len(s.active) >= MaxStreams:
		code = ErrBusy
	case handler == nil:
		code = ErrActionDenied
	}
	if code != "" {
		s.mu.Unlock()
		return w.send(frame{Kind: "end", ID: f.ID, Code: code})
	}
	callCtx, cancel := context.WithTimeout(ctx, f.Timeout)
	call := newStream(callCtx, cancel, w, f.ID)
	s.active[f.ID] = call
	s.mu.Unlock()
	go s.run(call, f.Meta, handler)
	return nil
}

func (s *Server) run(call *stream, meta json.RawMessage, handler ActionFunc) {
	defer s.release(call)
	var result json.RawMessage
	var code Code
	func() {
		defer func() {
			if recover() != nil {
				code = ErrActionFailed
			}
		}()
		value, err := handler(call.ctx, meta, call)
		result, code = value, actionCode(err)
	}()
	if call.ctx.Err() != nil {
		code = actionCode(call.ctx.Err())
	}
	if len(result) > MaxMetadataBytes || len(result) != 0 && !json.Valid(result) {
		code = ErrActionFailed
	}
	if code != "" {
		result = nil
	}
	_ = call.wire.send(frame{Kind: "end", ID: call.id, Meta: result, Code: code})
}

func (s *Server) release(call *stream) {
	call.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.active, call.id)
	if s.draining && len(s.active) == 0 {
		close(s.idle)
	}
}

func (s *Server) ping(ctx context.Context, _ json.RawMessage, _ io.ReadWriter) (json.RawMessage, error) {
	if s.health == nil {
		return nil, nil
	}
	return nil, s.health(ctx)
}

func (s *Server) beginDrain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.draining {
		s.draining = true
		if len(s.active) == 0 {
			close(s.idle)
		}
	}
}

// Drain stops admitting calls and waits for active handlers before closing the
// listener and session. If ctx expires, the server stays in draining state.
func (s *Server) Drain(ctx context.Context) error {
	s.beginDrain()
	select {
	case <-s.idle:
	case <-ctx.Done():
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections.listener != nil {
		_ = s.connections.listener.Close()
	}
	if s.connections.peer != nil {
		_ = s.connections.peer.Close()
	}
	return nil
}
