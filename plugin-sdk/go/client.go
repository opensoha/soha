package pluginsdk

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"sync"
	"time"
)

// Client owns one authenticated, multiplexed session.
type Client struct {
	wire     *wire
	openMu   sync.Mutex
	mu       sync.Mutex
	next     uint64
	active   map[uint64]*stream
	draining bool
	drained  chan struct{}
	done     chan struct{}
	err      error
}

// NewClient authenticates an already private connection and takes ownership of
// it, including on failure. Use Dial for the subprocess transport.
func NewClient(ctx context.Context, conn net.Conn, secret []byte, expected Identity) (*Client, error) {
	if conn == nil {
		return nil, ErrHandshake
	}
	if ctx.Err() != nil || !expected.validate() || len(secret) != LaunchSecretBytes {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrHandshake
	}
	w := &wire{conn: conn}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err := conn.SetDeadline(handshakeDeadline(ctx)); err != nil {
		_ = conn.Close()
		return nil, ErrHandshake
	}
	if err := w.send(frame{Kind: "hello", Protocol: Protocol, Identity: &expected, Secret: secret}); err != nil {
		_ = conn.Close()
		return nil, ErrHandshake
	}
	reply, err := w.read()
	if err != nil || reply.Kind != "welcome" || !expected.equal(*reply.Identity) {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrHandshake
	}
	if !stop() || conn.SetDeadline(time.Time{}) != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrClosed
	}
	client := &Client{wire: w, active: make(map[uint64]*stream), drained: make(chan struct{}), done: make(chan struct{})}
	go client.readLoop()
	return client, nil
}

func handshakeDeadline(ctx context.Context) time.Time {
	deadline := time.Now().Add(handshakeTimeout)
	if bound, ok := ctx.Deadline(); ok && bound.Before(deadline) {
		return bound
	}
	return deadline
}

// Open starts a streaming action by its registered name. The call context
// governs both directions, including a default deadline when none is supplied.
func (c *Client) Open(ctx context.Context, action string, metadata json.RawMessage) (*Stream, error) {
	if !namePattern.MatchString(action) {
		return nil, ErrInvalidRequest
	}
	return c.open(ctx, action, metadata)
}

func (c *Client) open(ctx context.Context, name string, meta json.RawMessage) (*Stream, error) {
	if len(meta) > MaxMetadataBytes || len(meta) != 0 && !json.Valid(meta) {
		return nil, ErrInvalidRequest
	}
	c.openMu.Lock()
	defer c.openMu.Unlock()
	budget := defaultCallTimeout
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(time.Until(deadline), maxCallTimeout)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if budget <= 0 {
		return nil, context.DeadlineExceeded
	}
	callCtx, cancel := context.WithTimeout(ctx, budget)
	s, err := c.addStream(callCtx, cancel)
	if err != nil {
		cancel()
		return nil, err
	}
	if err := c.wire.send(frame{Kind: "open", ID: s.id, Name: name, Meta: meta, Timeout: budget}); err != nil {
		c.finish(s, nil, err)
		return nil, err
	}
	context.AfterFunc(callCtx, func() { c.cancelStream(s, callCtx.Err()) })
	return &Stream{stream: s, owner: c}, nil
}

func (c *Client) addStream(ctx context.Context, cancel context.CancelFunc) (*stream, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.err != nil:
		return nil, c.err
	case c.draining:
		return nil, ErrDraining
	case len(c.active) >= MaxStreams:
		return nil, ErrBusy
	}
	c.next++
	s := newStream(ctx, cancel, c.wire, c.next)
	c.active[s.id] = s
	return s, nil
}

func (c *Client) finish(s *stream, meta json.RawMessage, err error) bool {
	if !s.finish(meta, err) {
		return false
	}
	c.mu.Lock()
	delete(c.active, s.id)
	c.mu.Unlock()
	s.cancel()
	return true
}

func (c *Client) cancelStream(s *stream, err error) {
	if c.finish(s, nil, err) {
		_ = c.wire.send(frame{Kind: "cancel", ID: s.id})
	}
}

func (c *Client) readLoop() {
	err := ErrClosed
	defer func() { c.shutdown(err) }()
	for {
		f, readErr := c.wire.read()
		if readErr != nil {
			if readErr == ErrProtocol {
				err = ErrProtocol
			}
			return
		}
		if f.Kind == "drained" {
			c.mu.Lock()
			valid := c.draining && len(c.active) == 0
			c.mu.Unlock()
			if valid {
				close(c.drained)
			} else {
				err = ErrProtocol
			}
			return
		}
		switch f.Kind {
		case "data", "ack", "end":
		default:
			err = ErrProtocol
			return
		}
		c.mu.Lock()
		s, known := c.active[f.ID], f.ID <= c.next
		c.mu.Unlock()
		switch {
		case !known:
			err = ErrProtocol
			return
		case s == nil:
			continue // A completed or canceled call can have frames in flight.
		case f.Kind == "end":
			c.finish(s, f.Meta, codeError(f.Code))
		case !s.accept(f):
			err = ErrProtocol
			return
		}
	}
}

func (c *Client) shutdown(err error) {
	_ = c.wire.conn.Close()
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.err = err
	active := c.active
	c.active = make(map[uint64]*stream)
	c.mu.Unlock()
	for _, s := range active {
		if s.finish(nil, err) {
			s.cancel()
		}
	}
	close(c.done)
}

// Ping checks the health of the session and the server's configured handler.
func (c *Client) Ping(ctx context.Context) error {
	s, err := c.open(ctx, "", nil)
	if err != nil {
		return err
	}
	defer s.Close()
	_, err = io.Copy(io.Discard, s)
	if err != nil {
		return err
	}
	_, err = s.Result()
	return err
}

// HealthCheck is an alias for Ping.
func (c *Client) HealthCheck(ctx context.Context) error { return c.Ping(ctx) }

// Drain rejects future calls, then waits for the server to complete its active
// handlers and acknowledge shutdown. A timed-out wait may be resumed.
func (c *Client) Drain(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.openMu.Lock()
	c.mu.Lock()
	first := !c.draining && c.err == nil
	c.draining = true
	c.mu.Unlock()
	if first {
		// The transport bounds this write independently of the drain waiter.
		_ = c.wire.send(frame{Kind: "drain"})
	}
	c.openMu.Unlock()
	select {
	case <-c.drained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		select {
		case <-c.drained:
			return nil
		default:
			return c.err
		}
	}
}

// Close immediately tears down the connection and cancels pending calls.
func (c *Client) Close() error {
	c.shutdown(ErrClosed)
	return nil
}
