package pluginrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	contractsplugins "github.com/opensoha/soha/contracts/plugins"
	domain "github.com/opensoha/soha/internal/domain/collaboration"
)

type stubStream struct {
	*bytes.Reader
	result json.RawMessage
	closed bool
}

func (s *stubStream) Close() error                    { s.closed = true; return nil }
func (s *stubStream) CloseSend() error                { return nil }
func (s *stubStream) Result() (json.RawMessage, error) { return s.result, nil }

type stubClient struct {
	lastAction string
	lastOp     string
}

func (c *stubClient) Open(_ context.Context, action string, meta json.RawMessage) (Stream, error) {
	c.lastAction = action
	var req collaborationWireRequest
	if err := json.Unmarshal(meta, &req); err != nil {
		return nil, err
	}
	c.lastOp = req.Operation
	var res json.RawMessage
	switch req.Operation {
	case "send_user_message":
		res, _ = json.Marshal(domain.MessageReceipt{ExternalMessageID: "wecom-msg-1", SentAt: time.Now().UTC()})
	case "verify_and_parse_webhook":
		res, _ = json.Marshal(domain.WebhookResult{
			Events: []domain.NormalizedWebhookEvent{{
				EventID:            "wecom-ev-1",
				Kind:               domain.EventKindApprovalStatusChanged,
				ExternalInstanceID: "sp-100",
				ApprovalState:      domain.ApprovalApproved,
				OccurredAt:         time.Now().UTC(),
			}},
		})
	default:
		res, _ = json.Marshal(domain.ApprovalSnapshot{ExternalInstanceID: "sp-100", State: domain.ApprovalApproved})
	}
	return &stubStream{Reader: bytes.NewReader(nil), result: res}, nil
}

func TestPluginRPCCollaborationRoundTrip(t *testing.T) {
	t.Parallel()
	client := &stubClient{}
	provider := NewProvider(domain.ProviderDescriptor{
		ID:           "wecom",
		Name:         "企业微信插件",
		Capabilities: []domain.Capability{domain.CapMessaging, domain.CapApproval},
	}, client)
	ctx := context.Background()
	receipt, err := provider.SendUserMessage(ctx, domain.BindingContext{BindingID: "b-wecom"}, domain.UserMessage{
		RecipientExternalID: "zhangsan", Title: "签收通知", DedupeKey: "k1",
	})
	if err != nil || receipt.ExternalMessageID != "wecom-msg-1" {
		t.Fatalf("SendUserMessage = %+v, err=%v", receipt, err)
	}
	if client.lastAction != string(contractsplugins.SlotCollaborationProvider) || client.lastOp != "send_user_message" {
		t.Fatalf("unexpected RPC call: action=%q op=%q", client.lastAction, client.lastOp)
	}
	parsed, err := provider.VerifyAndParseWebhook(ctx, domain.BindingContext{BindingID: "b-wecom"}, domain.WebhookRawRequest{
		Method: "POST", Body: []byte(`{"event":"approved"}`),
	})
	if err != nil || len(parsed.Events) != 1 || parsed.Events[0].ExternalInstanceID != "sp-100" {
		t.Fatalf("VerifyAndParseWebhook = %+v, err=%v", parsed, err)
	}
}
