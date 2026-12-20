package pluginsdk_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	sdk "github.com/opensoha/soha/plugin-sdk/go"
)

type testSlots struct{}

func (*testSlots) Storage(_ context.Context, req sdk.StorageRequest, body io.ReadWriter) (json.RawMessage, error) {
	_, err := io.Copy(body, body)
	return json.Marshal(struct {
		Binding string `json:"binding"`
		OK      bool   `json:"ok"`
	}{req.BindingID, err == nil})
}
func (*testSlots) Authorize(_ context.Context, req sdk.AIAuthRequest, _ io.ReadWriter) (json.RawMessage, error) {
	return json.Marshal(req.Provider)
}
func (*testSlots) QuerySignal(_ context.Context, req sdk.SignalRequest, w io.Writer) (json.RawMessage, error) {
	_, err := io.WriteString(w, req.Signal)
	return nil, err
}
func (*testSlots) BrokerCredential(_ context.Context, req sdk.CredentialRequest) (json.RawMessage, error) {
	return json.Marshal(req.Reference)
}
func (*testSlots) Proxy(_ context.Context, req sdk.ProxyRequest, w io.ReadWriter) (json.RawMessage, error) {
	_, err := io.WriteString(w, req.Address)
	return nil, err
}
func (*testSlots) Collaborate(_ context.Context, req sdk.CollaborationRequest) (json.RawMessage, error) {
	return json.Marshal(struct {
		Operation string `json:"operation"`
		BindingID string `json:"bindingId"`
	}{req.Operation, req.BindingID})
}

func TestTypedSlots(t *testing.T) {
	t.Parallel()
	id := testIdentity()
	id.Slots = []sdk.Slot{sdk.SlotStorageDriver, sdk.SlotAIAuthProvider, sdk.SlotObserveSignalProvider, sdk.SlotIdentityCredentialBroker, sdk.SlotNetworkProxyEngine, sdk.SlotCollaborationProvider}
	server := newServer(t, sdk.ServerOptions{Identity: id})
	var absent *testSlots
	if err := server.RegisterStorageDriver(absent); !errors.Is(err, sdk.ErrInvalidRequest) {
		t.Fatalf("typed nil registration = %v", err)
	}
	h := &testSlots{}
	for _, err := range []error{server.RegisterStorageDriver(h), server.RegisterAIAuthProvider(h),
		server.RegisterObserveSignalProvider(h), server.RegisterIdentityCredentialBroker(h), server.RegisterNetworkProxyEngine(h), server.RegisterCollaborationProvider(h)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	tester, ctx := start(t, server, id)
	for _, tt := range []struct {
		slot                          sdk.Slot
		request, upload, body, result string
	}{
		{sdk.SlotStorageDriver, `{"operation":"read","bindingId":"container"}`, "hi", "hi", `{"binding":"container","ok":true}`},
		{sdk.SlotAIAuthProvider, `{"operation":"refresh","provider":"vendor"}`, "", "", `"vendor"`},
		{sdk.SlotObserveSignalProvider, `{"signal":"logs"}`, "", "logs", ""},
		{sdk.SlotIdentityCredentialBroker, `{"operation":"resolve","reference":"ref-1"}`, "", "", `"ref-1"`},
		{sdk.SlotNetworkProxyEngine, `{"network":"tcp","address":"host:443"}`, "", "host:443", ""},
		{sdk.SlotCollaborationProvider, `{"operation":"verify_and_parse_webhook","bindingId":"bind-1"}`, "", "", `{"operation":"verify_and_parse_webhook","bindingId":"bind-1"}`},
	} {
		t.Run(string(tt.slot), func(t *testing.T) {
			stream, err := tester.Client.Open(ctx, string(tt.slot), json.RawMessage(tt.request))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(stream, tt.upload); err != nil {
				t.Fatal(err)
			}
			if err := stream.CloseSend(); err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(stream)
			if err != nil || string(body) != tt.body {
				t.Fatalf("body = %q / %v", body, err)
			}
			result, err := stream.Result()
			if err != nil || string(result) != tt.result {
				t.Fatalf("result = %q / %v", result, err)
			}
		})
	}
	for _, malformed := range []string{`{"typo":"logs"}`, `"logs"`, `{}`} {
		stream, err := tester.Client.Open(ctx, string(sdk.SlotObserveSignalProvider), json.RawMessage(malformed))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Result(); !errors.Is(err, sdk.ErrInvalidRequest) {
			t.Fatalf("invalid slot request %s = %v", malformed, err)
		}
	}
}
