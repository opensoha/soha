package pluginsdk_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	sdk "github.com/opensoha/soha/plugin-sdk/go"
	"github.com/opensoha/soha/plugin-sdk/go/sdktest"
)

func testIdentity() sdk.Identity {
	return sdk.Identity{PluginID: "example.driver", Version: "0.2.0", ProtocolMajor: sdk.ProtocolMajor, Capabilities: []string{"diagnostics", "streaming"}}
}

func newServer(t *testing.T, opts sdk.ServerOptions) *sdk.Server {
	t.Helper()
	server, err := sdk.NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func start(t *testing.T, server *sdk.Server, id sdk.Identity) (*sdktest.Harness, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	h, err := sdktest.Start(ctx, server, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return h, ctx
}

func register(t *testing.T, s *sdk.Server, name string, fn sdk.ActionFunc) {
	t.Helper()
	if err := s.RegisterAction(name, fn); err != nil {
		t.Fatal(err)
	}
}

func TestHandshakeRejectsMismatchedIdentity(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*sdk.Identity){
		"plugin":     func(id *sdk.Identity) { id.PluginID = "other.driver" },
		"version":    func(id *sdk.Identity) { id.Version = "0.3.0" },
		"major":      func(id *sdk.Identity) { id.ProtocolMajor++ },
		"slot":       func(id *sdk.Identity) { id.Slots = []sdk.Slot{sdk.SlotStorageDriver} },
		"capability": func(id *sdk.Identity) { id.Capabilities = []string{"other"} },
	} {
		t.Run(name, func(t *testing.T) {
			id, wrong := testIdentity(), testIdentity()
			change(&wrong)
			s := newServer(t, sdk.ServerOptions{Identity: id})
			if _, err := sdktest.Start(t.Context(), s, wrong); !errors.Is(err, sdk.ErrHandshake) {
				t.Fatalf("handshake error = %v", err)
			}
		})
	}
}

func TestConcurrentStreamingAndGracefulDrain(t *testing.T) {
	t.Parallel()
	id := testIdentity()
	server := newServer(t, sdk.ServerOptions{Identity: id})
	register(t, server, "storage.echo", func(_ context.Context, meta json.RawMessage, body io.ReadWriter) (json.RawMessage, error) {
		_, err := io.Copy(body, body)
		return meta, err
	})
	expected := testIdentity()
	expected.Capabilities[0], expected.Capabilities[1] = expected.Capabilities[1], expected.Capabilities[0]
	h, ctx := start(t, server, expected)
	stream, err := h.Client.Open(ctx, "storage.echo", json.RawMessage(`{"received":true}`))
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("opensoha"), sdk.MaxChunkBytes/2+3)
	send := make(chan error, 1)
	go func() {
		_, err := stream.Write(payload)
		if err == nil {
			err = stream.CloseSend()
		}
		send <- err
	}()

	// The echo handler cannot finish until its response gains flow credit.
	if err := h.Client.HealthCheck(ctx); err != nil {
		t.Fatalf("ping alongside blocked stream: %v", err)
	}
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	if err := h.Client.Drain(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain with active stream = %v", err)
	}
	if _, err := h.Client.Open(ctx, "storage.echo", nil); !errors.Is(err, sdk.ErrDraining) {
		t.Fatalf("late call = %v", err)
	}
	got, err := io.ReadAll(stream)
	if err != nil || !bytes.Equal(payload, got) {
		t.Fatalf("read %d of %d bytes, error %v", len(got), len(payload), err)
	}
	if err := <-send; err != nil {
		t.Fatal(err)
	}
	if meta, err := stream.Result(); err != nil || string(meta) != `{"received":true}` {
		t.Fatalf("result = %s / %v", meta, err)
	}
	if err := h.Client.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-h.Done; err != nil {
		t.Fatalf("server exit = %v", err)
	}
}

func TestCancellationAndDeadlineReachHandler(t *testing.T) {
	t.Parallel()
	server := newServer(t, sdk.ServerOptions{Identity: testIdentity()})
	started := make(chan struct{}, 1)
	stopped := make(chan error, 1)
	register(t, server, "blocking", func(ctx context.Context, _ json.RawMessage, body io.ReadWriter) (json.RawMessage, error) {
		started <- struct{}{}
		_, err := body.Read(make([]byte, 1))
		stopped <- err
		return nil, err
	})
	h, ctx := start(t, server, testIdentity())
	for _, deadline := range []bool{false, true} {
		callCtx, cancel := context.WithCancel(ctx)
		if deadline {
			cancel()
			callCtx, cancel = context.WithTimeout(ctx, 200*time.Millisecond)
		}
		defer cancel()
		stream, err := h.Client.Open(callCtx, "blocking", nil)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("handler did not start")
		}
		want := context.DeadlineExceeded
		if !deadline {
			want = context.Canceled
			cancel()
		}
		if _, err := stream.Result(); !errors.Is(err, want) {
			t.Fatalf("call result = %v, want %v", err, want)
		}
		select {
		case err := <-stopped:
			if !errors.Is(err, want) && !(deadline && errors.Is(err, context.Canceled)) {
				t.Fatalf("handler result = %v, want %v", err, want)
			}
		case <-ctx.Done():
			t.Fatal("handler did not observe cancellation")
		}
	}
	if err := h.Client.Ping(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestDispatchRedactsFailuresAndRejectsUndeclaredActions(t *testing.T) {
	t.Parallel()
	server := newServer(t, sdk.ServerOptions{
		Identity:    testIdentity(),
		HealthCheck: func(context.Context) error { return errors.New("private provider details") },
	})
	register(t, server, "panic", func(context.Context, json.RawMessage, io.ReadWriter) (json.RawMessage, error) {
		panic("private provider details")
	})
	h, ctx := start(t, server, testIdentity())
	for action, want := range map[string]error{"unknown": sdk.ErrActionDenied, "panic": sdk.ErrActionFailed} {
		stream, err := h.Client.Open(ctx, action, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Result(); !errors.Is(err, want) {
			t.Fatalf("%s result = %v", action, err)
		}
	}
	if err := h.Client.Ping(ctx); !errors.Is(err, sdk.ErrActionFailed) {
		t.Fatalf("health result = %v", err)
	}
}
