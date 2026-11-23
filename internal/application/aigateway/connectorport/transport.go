// Package connectorport declares the AI Gateway application's outbound HTTP
// contract for standalone connector runtimes without coupling application code
// to concrete net/http clients.
package connectorport

import (
	"context"
	"net/http"
)

type Request struct {
	Method           string
	URL              string
	Headers          http.Header
	Body             []byte
	DisableRedirects bool
	MaxResponseBytes int64
}

type Response struct {
	StatusCode int
	Body       []byte
	Truncated  bool
}

type Transport interface {
	Execute(context.Context, Request) (Response, error)
}
