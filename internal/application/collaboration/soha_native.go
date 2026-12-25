package collaboration

import (
	"context"
	"fmt"
	"time"

	domain "github.com/opensoha/soha/internal/domain/collaboration"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// SohaNativeProvider is the always-available built-in fallback. Approvals run
// in portalinbox and messages surface directly inside the Soha web portal.
type SohaNativeProvider struct{}

func NewSohaNativeProvider() *SohaNativeProvider {
	return &SohaNativeProvider{}
}

func (*SohaNativeProvider) Descriptor() domain.ProviderDescriptor {
	return domain.ProviderDescriptor{
		ID:           domain.ProviderSohaNative,
		Name:         "Soha 站内协同（门户待办）",
		Source:       domain.SourceBuiltin,
		Capabilities: []domain.Capability{domain.CapMessaging, domain.CapApproval},
	}
}

func (*SohaNativeProvider) SendUserMessage(_ context.Context, _ domain.BindingContext, msg domain.UserMessage) (domain.MessageReceipt, error) {
	return domain.MessageReceipt{
		ExternalMessageID: "native:" + msg.DedupeKey,
		SentAt:            time.Now().UTC(),
	}, nil
}

func (*SohaNativeProvider) CreateApproval(_ context.Context, _ domain.BindingContext, req domain.CreateApprovalInput) (domain.ExternalApprovalRef, error) {
	return domain.ExternalApprovalRef{
		ExternalInstanceID: "native:" + req.DedupeKey,
		ExternalURL:        req.DetailURL,
	}, nil
}

func (*SohaNativeProvider) CancelApproval(_ context.Context, _ domain.BindingContext, _, _ string) error {
	return nil
}

func (*SohaNativeProvider) GetApprovalStatus(_ context.Context, _ domain.BindingContext, externalInstanceID string) (domain.ApprovalSnapshot, error) {
	return domain.ApprovalSnapshot{
		ExternalInstanceID: externalInstanceID,
		State:              domain.ApprovalPending,
	}, nil
}

func (*SohaNativeProvider) VerifyAndParseWebhook(_ context.Context, _ domain.BindingContext, _ domain.WebhookRawRequest) (domain.WebhookResult, error) {
	return domain.WebhookResult{}, fmt.Errorf("%w: soha_native does not receive external webhooks", apperrors.ErrInvalidArgument)
}

func (*SohaNativeProvider) CheckHealth(_ context.Context, _ domain.BindingContext) (bool, string) {
	return true, "站内协同始终就绪"
}
