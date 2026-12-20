package pluginrpc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	contractsplugins "github.com/opensoha/soha/contracts/plugins"
	domain "github.com/opensoha/soha/internal/domain/collaboration"
)

// Stream mirrors plugin-sdk/go's RPC stream without introducing a cross-module
// dependency from the core Soha server into the standalone plugin SDK module.
type Stream interface {
	io.ReadCloser
	CloseSend() error
	Result() (json.RawMessage, error)
}

// Client abstracts the plugin-sdk RPC session so tests can inject a stub or a
// supervised Unix-socket/TLS1.3 subprocess session.
type Client interface {
	Open(ctx context.Context, action string, meta json.RawMessage) (Stream, error)
}

type collaborationWireRequest struct {
	Operation  string          `json:"operation"`
	BindingID  string          `json:"bindingId"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
}

// Provider proxies collaboration calls and public webhook verification over
// soha.plugin-rpc/v1 so Marketplace IM plugins require zero public ports.
type Provider struct {
	descriptor domain.ProviderDescriptor
	client     Client
}

func NewProvider(desc domain.ProviderDescriptor, client Client) *Provider {
	desc.Source = domain.SourcePlugin
	return &Provider{descriptor: desc, client: client}
}

func (p *Provider) Descriptor() domain.ProviderDescriptor {
	return p.descriptor
}

func (p *Provider) invoke(ctx context.Context, operation, bindingID string, params any, out any) error {
	if p.client == nil {
		return fmt.Errorf("collaboration plugin %q is not connected", p.descriptor.ID)
	}
	rawParams, err := json.Marshal(params)
	if err != nil {
		return err
	}
	meta, err := json.Marshal(collaborationWireRequest{
		Operation:  operation,
		BindingID:  bindingID,
		Parameters: rawParams,
	})
	if err != nil {
		return err
	}
	stream, err := p.client.Open(ctx, string(contractsplugins.SlotCollaborationProvider), meta)
	if err != nil {
		return fmt.Errorf("open collaboration plugin RPC %q: %w", operation, err)
	}
	defer stream.Close()
	if err := stream.CloseSend(); err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, stream)
	result, err := stream.Result()
	if err != nil {
		return fmt.Errorf("collaboration plugin RPC %q failed: %w", operation, err)
	}
	if out != nil && len(result) > 0 {
		if err := json.Unmarshal(result, out); err != nil {
			return fmt.Errorf("decode collaboration plugin RPC %q result: %w", operation, err)
		}
	}
	return nil
}

func (p *Provider) SendUserMessage(ctx context.Context, binding domain.BindingContext, msg domain.UserMessage) (domain.MessageReceipt, error) {
	var receipt domain.MessageReceipt
	err := p.invoke(ctx, "send_user_message", binding.BindingID, map[string]any{
		"binding": binding,
		"message": msg,
	}, &receipt)
	return receipt, err
}

func (p *Provider) CreateApproval(ctx context.Context, binding domain.BindingContext, req domain.CreateApprovalInput) (domain.ExternalApprovalRef, error) {
	var ref domain.ExternalApprovalRef
	err := p.invoke(ctx, "create_approval", binding.BindingID, map[string]any{
		"binding": binding,
		"request": req,
	}, &ref)
	return ref, err
}

func (p *Provider) CancelApproval(ctx context.Context, binding domain.BindingContext, externalInstanceID, reason string) error {
	return p.invoke(ctx, "cancel_approval", binding.BindingID, map[string]any{
		"binding":            binding,
		"externalInstanceId": externalInstanceID,
		"reason":             reason,
	}, nil)
}

func (p *Provider) GetApprovalStatus(ctx context.Context, binding domain.BindingContext, externalInstanceID string) (domain.ApprovalSnapshot, error) {
	var snap domain.ApprovalSnapshot
	err := p.invoke(ctx, "get_approval_status", binding.BindingID, map[string]any{
		"binding":            binding,
		"externalInstanceId": externalInstanceID,
	}, &snap)
	return snap, err
}

func (p *Provider) VerifyAndParseWebhook(ctx context.Context, binding domain.BindingContext, raw domain.WebhookRawRequest) (domain.WebhookResult, error) {
	var res domain.WebhookResult
	err := p.invoke(ctx, "verify_and_parse_webhook", binding.BindingID, map[string]any{
		"binding": binding,
		"webhook": raw,
	}, &res)
	return res, err
}
