package pluginsdk

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"unicode"
)

// StorageDriver provides a storage operation over a bidirectional byte stream.
type StorageDriver interface {
	Storage(ctx context.Context, request StorageRequest, body io.ReadWriter) (json.RawMessage, error)
}

type StorageRequest struct {
	Operation  string          `json:"operation"`
	BindingID  string          `json:"bindingId"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
}

type AIAuthProvider interface {
	Authorize(ctx context.Context, request AIAuthRequest, body io.ReadWriter) (json.RawMessage, error)
}

type AIAuthRequest struct {
	Operation  string          `json:"operation"`
	Provider   string          `json:"provider"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
}

type ObserveSignalProvider interface {
	QuerySignal(ctx context.Context, request SignalRequest, response io.Writer) (json.RawMessage, error)
}

type SignalRequest struct {
	Signal string          `json:"signal"`
	Query  json.RawMessage `json:"query,omitempty"`
}

type IdentityCredentialBroker interface {
	BrokerCredential(ctx context.Context, request CredentialRequest) (json.RawMessage, error)
}

type CredentialRequest struct {
	Operation  string          `json:"operation"`
	Reference  string          `json:"reference"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
}

type NetworkProxyEngine interface {
	Proxy(ctx context.Context, request ProxyRequest, body io.ReadWriter) (json.RawMessage, error)
}

type ProxyRequest struct {
	Network    string          `json:"network"`
	Address    string          `json:"address"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
}

// CollaborationProvider handles messaging, approval, and webhook normalization
// over the private subprocess RPC channel so IM plugins require no public port.
type CollaborationProvider interface {
	Collaborate(ctx context.Context, request CollaborationRequest) (json.RawMessage, error)
}

type CollaborationRequest struct {
	Operation  string          `json:"operation"`
	BindingID  string          `json:"bindingId"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
}

func (s *Server) RegisterStorageDriver(h StorageDriver) error {
	if nilHandler(h) {
		return ErrInvalidRequest
	}
	return registerSlot(s, SlotStorageDriver, h.Storage)
}

func (s *Server) RegisterAIAuthProvider(h AIAuthProvider) error {
	if nilHandler(h) {
		return ErrInvalidRequest
	}
	return registerSlot(s, SlotAIAuthProvider, h.Authorize)
}

func (s *Server) RegisterObserveSignalProvider(h ObserveSignalProvider) error {
	if nilHandler(h) {
		return ErrInvalidRequest
	}
	return registerSlot(s, SlotObserveSignalProvider, func(ctx context.Context, req SignalRequest, body io.ReadWriter) (json.RawMessage, error) {
		return h.QuerySignal(ctx, req, body)
	})
}

func (s *Server) RegisterIdentityCredentialBroker(h IdentityCredentialBroker) error {
	if nilHandler(h) {
		return ErrInvalidRequest
	}
	return registerSlot(s, SlotIdentityCredentialBroker, func(ctx context.Context, req CredentialRequest, _ io.ReadWriter) (json.RawMessage, error) {
		return h.BrokerCredential(ctx, req)
	})
}

func (s *Server) RegisterNetworkProxyEngine(h NetworkProxyEngine) error {
	if nilHandler(h) {
		return ErrInvalidRequest
	}
	return registerSlot(s, SlotNetworkProxyEngine, h.Proxy)
}

func (s *Server) RegisterCollaborationProvider(h CollaborationProvider) error {
	if nilHandler(h) {
		return ErrInvalidRequest
	}
	return registerSlot(s, SlotCollaborationProvider, func(ctx context.Context, req CollaborationRequest, _ io.ReadWriter) (json.RawMessage, error) {
		return h.Collaborate(ctx, req)
	})
}

func registerSlot[T interface{ valid() bool }](s *Server, slot Slot, fn func(context.Context, T, io.ReadWriter) (json.RawMessage, error)) error {
	return s.register(slot, map[string]ActionFunc{string(slot): func(ctx context.Context, meta json.RawMessage, body io.ReadWriter) (json.RawMessage, error) {
		var req T
		if err := decodeObject(meta, &req); err != nil || !req.valid() {
			return nil, ErrInvalidRequest
		}
		return fn(ctx, req, body)
	}})
}

func nilHandler(value any) bool {
	switch v := reflect.ValueOf(value); v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func (r StorageRequest) valid() bool {
	return namePattern.MatchString(r.Operation) && validLabel(r.BindingID)
}

func (r AIAuthRequest) valid() bool {
	return namePattern.MatchString(r.Operation) && validLabel(r.Provider)
}

func (r SignalRequest) valid() bool { return namePattern.MatchString(r.Signal) }

func (r CredentialRequest) valid() bool {
	return namePattern.MatchString(r.Operation) && validLabel(r.Reference)
}

func (r ProxyRequest) valid() bool {
	return namePattern.MatchString(r.Network) && validLabel(r.Address)
}

func (r CollaborationRequest) valid() bool {
	return namePattern.MatchString(r.Operation) && validLabel(r.BindingID)
}

func validLabel(value string) bool {
	return value != "" && len(value) <= 1024 && strings.IndexFunc(value, unicode.IsControl) == -1
}
