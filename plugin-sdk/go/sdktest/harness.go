// Package sdktest runs the plugin protocol over an in-memory connection.
package sdktest

import (
	"context"
	"crypto/rand"
	"net"

	pluginsdk "github.com/opensoha/soha/plugin-sdk/go"
)

type Harness struct {
	Client *pluginsdk.Client
	// Done receives the server exit error and then closes. A successful Drain
	// yields nil. A forced Close cancels the server context.
	Done   <-chan error
	cancel context.CancelFunc
}

func Start(ctx context.Context, server *pluginsdk.Server, expected pluginsdk.Identity) (*Harness, error) {
	local, remote := net.Pipe()
	secret := make([]byte, pluginsdk.LaunchSecretBytes)
	rand.Read(secret)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- server.ServeConn(ctx, remote, secret)
		close(done)
	}()
	client, err := pluginsdk.NewClient(ctx, local, secret, expected)
	if err != nil {
		cancel()
		<-done
		return nil, err
	}
	return &Harness{Client: client, Done: done, cancel: cancel}, nil
}

func (h *Harness) Close() error {
	h.cancel()
	return h.Client.Close()
}
