package pluginsdk

import (
	"context"
	"encoding/json"
	"io"
	"sync"
)

// Stream is a client call. Read and Write may run concurrently; concurrent
// Read calls or concurrent Write and CloseSend calls are serialized.
type Stream struct {
	*stream
	owner *Client
}

type stream struct {
	ctx    context.Context
	cancel context.CancelFunc
	wire   *wire
	id     uint64

	readMu                                sync.Mutex
	writeMu                               sync.Mutex
	mu                                    sync.Mutex
	incoming                              chan []byte
	credit                                chan struct{}
	readEOF                               chan struct{}
	done                                  chan struct{}
	buffer                                []byte
	received, awaiting, sentEOF, finished bool
	result                                json.RawMessage
	err                                   error
}

func newStream(ctx context.Context, cancel context.CancelFunc, w *wire, id uint64) *stream {
	s := &stream{
		ctx: ctx, cancel: cancel, wire: w, id: id,
		incoming: make(chan []byte, 1), credit: make(chan struct{}, 1),
		readEOF: make(chan struct{}), done: make(chan struct{}),
	}
	s.credit <- struct{}{}
	return s
}

func (s *stream) accept(f frame) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished || s.ctx.Err() != nil {
		return true
	}
	switch f.Kind {
	case "data":
		if s.received {
			return false
		}
		select {
		case <-s.readEOF:
			return false
		default:
		}
		s.received = true
		s.incoming <- f.Data
	case "ack":
		if !s.awaiting {
			return false
		}
		s.awaiting = false
		s.credit <- struct{}{}
	case "half":
		select {
		case <-s.readEOF:
			return false
		default:
			close(s.readEOF)
		}
	}
	return true
}

func (s *stream) finish(meta json.RawMessage, err error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return false
	}
	s.result, s.err, s.finished = meta, err, true
	close(s.done)
	return true
}

func (s *stream) readTerminal() error {
	select {
	case <-s.done:
		if s.err != nil {
			return s.err
		}
		return io.EOF
	default:
		return s.ctx.Err()
	}
}

func (s *stream) nextChunk() ([]byte, error) {
	select {
	case chunk := <-s.incoming:
		return chunk, nil
	default:
	}
	select {
	case chunk := <-s.incoming:
		return chunk, nil
	case <-s.readEOF:
	case <-s.done:
	case <-s.ctx.Done():
	}
	// A data frame may have been delivered immediately before the terminal frame.
	select {
	case chunk := <-s.incoming:
		return chunk, nil
	default:
	}
	if err := s.readTerminal(); err != nil {
		return nil, err
	}
	return nil, io.EOF
}

func (s *stream) Read(p []byte) (int, error) {
	s.readMu.Lock()
	defer s.readMu.Unlock()
	if len(p) == 0 {
		return 0, nil
	}
	if len(s.buffer) == 0 {
		chunk, err := s.nextChunk()
		if err != nil {
			return 0, err
		}
		s.buffer = chunk
		s.mu.Lock()
		s.received = false
		s.mu.Unlock()
		if s.readTerminal() == nil {
			// Data already received remains readable even when the peer has exited.
			_ = s.wire.send(frame{Kind: "ack", ID: s.id})
		}
	}
	n := copy(p, s.buffer)
	s.buffer = s.buffer[n:]
	return n, nil
}

func (s *stream) Write(p []byte) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.sentEOF {
		return 0, io.ErrClosedPipe
	}
	var written int
	for len(p) != 0 {
		select {
		case <-s.ctx.Done():
		case <-s.done:
		case <-s.credit:
		}
		if err := s.readTerminal(); err != nil {
			return written, err
		}
		n := min(len(p), MaxChunkBytes)
		s.mu.Lock()
		s.awaiting = true
		s.mu.Unlock()
		if err := s.wire.send(frame{Kind: "data", ID: s.id, Data: p[:n]}); err != nil {
			return written, err
		}
		written += n
		p = p[n:]
	}
	return written, nil
}

// CloseSend signals EOF to the handler while leaving the response readable.
func (s *Stream) CloseSend() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.sentEOF {
		return nil
	}
	s.sentEOF = true
	if err := s.readTerminal(); err != nil {
		if err == io.EOF {
			return nil
		}
		return err
	}
	return s.wire.send(frame{Kind: "half", ID: s.id})
}

// Result waits for the response metadata and terminal status. Consume streamed
// response bytes first, or concurrently, so the handler can obtain flow credit.
func (s *Stream) Result() (json.RawMessage, error) {
	<-s.done
	return append(json.RawMessage(nil), s.result...), s.err
}

// Close cancels an unfinished call and releases its client resources.
func (s *Stream) Close() error {
	s.owner.cancelStream(s.stream, context.Canceled)
	return nil
}
