package aigatewayconnector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/opensoha/soha/internal/application/aigateway/connectorport"
)

const (
	DefaultTimeout       = 10 * time.Second
	defaultResponseLimit = 1 << 20
)

type HTTPTransport struct {
	client *http.Client
}

func NewHTTPTransport(client *http.Client) *HTTPTransport {
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	return &HTTPTransport{client: client}
}

func (t *HTTPTransport) Execute(ctx context.Context, input connectorport.Request) (connectorport.Response, error) {
	var bodyReader io.Reader
	if len(input.Body) > 0 {
		bodyReader = bytes.NewReader(input.Body)
	}
	req, err := http.NewRequestWithContext(ctx, input.Method, input.URL, bodyReader)
	if err != nil {
		return connectorport.Response{}, err
	}
	for key, values := range input.Headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	client := t.baseClient()
	if input.DisableRedirects {
		cloned := *client
		cloned.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &cloned
	}
	resp, err := client.Do(req)
	if err != nil {
		return connectorport.Response{}, err
	}
	limit := input.MaxResponseBytes
	if limit <= 0 {
		limit = defaultResponseLimit
	}
	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	closeErr := resp.Body.Close()
	if readErr != nil {
		return connectorport.Response{}, errors.Join(readErr, closeErr)
	}
	if closeErr != nil {
		return connectorport.Response{}, fmt.Errorf("close connector runtime response: %w", closeErr)
	}
	truncated := int64(len(payload)) > limit
	if truncated {
		payload = payload[:limit]
	}
	return connectorport.Response{
		StatusCode: resp.StatusCode,
		Body:       payload,
		Truncated:  truncated,
	}, nil
}

func (t *HTTPTransport) baseClient() *http.Client {
	if t != nil && t.client != nil {
		return t.client
	}
	return &http.Client{Timeout: DefaultTimeout}
}
