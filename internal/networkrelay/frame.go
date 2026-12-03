package networkrelay

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
)

const (
	// MaxTicketFrameSize bounds the handshake ticket frame.
	MaxTicketFrameSize = 8 << 10
	// MaxDataFrameSize bounds a single opaque relayed frame.
	MaxDataFrameSize = 64 << 10
)

type ackMessage struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

func writeFrame(w io.Writer, payload []byte) error {
	if len(payload) == 0 || len(payload) > MaxDataFrameSize {
		return fmt.Errorf("relay frame size is invalid")
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(payload))) // #nosec G115 -- payload length is bounded by MaxDataFrameSize.
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readFrame(r io.Reader, limit int) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || int(size) > limit {
		return nil, fmt.Errorf("relay frame size is invalid")
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// ReadTicket reads and verifies the first (ticket) frame from a stream.
func ReadTicket(conn net.Conn, verifier *TicketVerifier) (RelayTicket, error) {
	raw, err := readFrame(conn, MaxTicketFrameSize)
	if err != nil {
		return RelayTicket{}, err
	}
	return verifier.Verify(raw)
}

// WriteAck writes the relay handshake result to a stream.
func WriteAck(conn net.Conn, handshakeErr error) error {
	ack := ackMessage{OK: handshakeErr == nil}
	if handshakeErr != nil {
		ack.Reason = handshakeErr.Error()
	}
	payload, err := json.Marshal(ack)
	if err != nil {
		return err
	}
	return writeFrame(conn, payload)
}

// ReadAck reads and validates a relay handshake ack from a stream.
func ReadAck(conn net.Conn) error {
	payload, err := readFrame(conn, MaxTicketFrameSize)
	if err != nil {
		return err
	}
	var ack ackMessage
	if err := json.Unmarshal(payload, &ack); err != nil {
		return fmt.Errorf("relay ack is invalid: %w", err)
	}
	if !ack.OK {
		return fmt.Errorf("relay rejected handshake: %s", ack.Reason)
	}
	return nil
}

// RelayStreamPair forwards opaque frames in both directions until either side
// closes or the context is canceled. Frame boundaries and ciphertext are never
// interpreted.
func RelayStreamPair(ctx context.Context, a, b net.Conn, pairID string, limiter *PairLimiter) error {
	relayCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan error, 2)
	go func() { results <- relayFrames(relayCtx, a, b, pairID, limiter) }()
	go func() { results <- relayFrames(relayCtx, b, a, pairID, limiter) }()
	first := <-results
	cancel()
	_ = a.Close()
	_ = b.Close()
	<-results
	return normalizeRelayError(first)
}

func relayFrames(ctx context.Context, src, dst net.Conn, pairID string, limiter *PairLimiter) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		payload, err := readFrame(src, MaxDataFrameSize)
		if err != nil {
			return err
		}
		if err := limiter.Take(pairID, len(payload)); err != nil {
			return err
		}
		if err := writeFrame(dst, payload); err != nil {
			return err
		}
	}
}

func normalizeRelayError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, io.EOF), errors.Is(err, net.ErrClosed), errors.Is(err, context.Canceled):
		return nil
	default:
		return err
	}
}
