package collaboration

import (
	"context"
	"encoding/json"
	"time"
)

type Capability string

const (
	CapMessaging Capability = "messaging"
	CapApproval  Capability = "approval"
)

type ProviderSource string

const (
	SourceBuiltin ProviderSource = "builtin"
	SourcePlugin  ProviderSource = "plugin"
)

const (
	ProviderSohaNative = "soha_native"
	ProviderFeishu     = "feishu"
)

const (
	EventKindApprovalStatusChanged = "approval.status_changed"
	EventKindCardAction            = "card.action"
)

type ApprovalState string

const (
	ApprovalPending  ApprovalState = "pending"
	ApprovalApproved ApprovalState = "approved"
	ApprovalRejected ApprovalState = "rejected"
	ApprovalCanceled ApprovalState = "canceled"
)

type ProviderDescriptor struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Source       ProviderSource  `json:"source"`
	Capabilities []Capability    `json:"capabilities"`
	ConfigSchema json.RawMessage `json:"configSchema,omitempty"`
}

func (d ProviderDescriptor) Supports(cap Capability) bool {
	for _, item := range d.Capabilities {
		if item == cap {
			return true
		}
	}
	return false
}

// Provider is the single minimal platform interface shared by built-in providers
// (soha_native, feishu) and Marketplace plugins over soha.plugin-rpc/v1.
type Provider interface {
	Descriptor() ProviderDescriptor
	SendUserMessage(ctx context.Context, binding BindingContext, msg UserMessage) (MessageReceipt, error)
	CreateApproval(ctx context.Context, binding BindingContext, req CreateApprovalInput) (ExternalApprovalRef, error)
	CancelApproval(ctx context.Context, binding BindingContext, externalInstanceID, reason string) error
	GetApprovalStatus(ctx context.Context, binding BindingContext, externalInstanceID string) (ApprovalSnapshot, error)
	VerifyAndParseWebhook(ctx context.Context, binding BindingContext, raw WebhookRawRequest) (WebhookResult, error)
}

// TemplateVerifier is optionally implemented by providers that can validate an
// external approval template's widget custom IDs against field_mapping.
type TemplateVerifier interface {
	VerifyTemplate(ctx context.Context, binding BindingContext, templateCode string, fieldMapping map[string]string) (TemplateVerificationResult, error)
}

// HealthChecker is optionally implemented by providers supporting live probes.
type HealthChecker interface {
	CheckHealth(ctx context.Context, binding BindingContext) (bool, string)
}

type Binding struct {
	ID                    string            `json:"id"`
	ProviderID            string            `json:"providerId"`
	DisplayName           string            `json:"displayName"`
	Enabled               bool              `json:"enabled"`
	Capabilities          []Capability      `json:"capabilities"`
	DirectoryConnectionID string            `json:"directoryConnectionId,omitempty"`
	Config                map[string]string `json:"config"`
	SecretRefID           string            `json:"secretRefId,omitempty"`
	WebhookVerifyKeyRef   string            `json:"webhookVerifyKeyRef,omitempty"`
	LastHealthStatus      string            `json:"lastHealthStatus"`
	LastHealthCheckedAt   *time.Time        `json:"lastHealthCheckedAt,omitempty"`
	CreatedAt             time.Time         `json:"createdAt"`
	UpdatedAt             time.Time         `json:"updatedAt"`
}

func (b Binding) WebhookPath() string {
	return "/api/v1/collaboration/webhooks/" + b.ProviderID + "/" + b.ID
}

type BindingInput struct {
	ProviderID            string
	DisplayName           string
	Enabled               *bool
	DirectoryConnectionID string
	Config                map[string]string
	SecretRefID           string
	WebhookVerifyKeyRef   string
}

type BindingContext struct {
	BindingID             string
	ProviderID            string
	DirectoryConnectionID string
	Config                map[string]string
	Secrets               map[string]string
}

type KeyValue struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type ActionLink struct {
	Label     string `json:"label"`
	URL       string `json:"url"`
	Style     string `json:"style,omitempty"`
	ActionKey string `json:"actionKey,omitempty"`
}

type UserMessage struct {
	RecipientExternalID string       `json:"recipientExternalId"`
	Title               string       `json:"title"`
	Subtitle            string       `json:"subtitle,omitempty"`
	Fields              []KeyValue   `json:"fields,omitempty"`
	PrimaryAction       *ActionLink  `json:"primaryAction,omitempty"`
	SecondaryActions    []ActionLink `json:"secondaryActions,omitempty"`
	Urgency             string       `json:"urgency,omitempty"`
	DedupeKey           string       `json:"dedupeKey"`
}

type MessageReceipt struct {
	ExternalMessageID string    `json:"externalMessageId,omitempty"`
	SentAt            time.Time `json:"sentAt"`
}

type CreateApprovalInput struct {
	TemplateCode        string            `json:"templateCode"`
	RequesterExternalID string            `json:"requesterExternalId"`
	Title               string            `json:"title"`
	FormFields          map[string]string `json:"formFields"`
	DetailURL           string            `json:"detailUrl"`
	DedupeKey           string            `json:"dedupeKey"`
}

type ExternalApprovalRef struct {
	ExternalInstanceID string `json:"externalInstanceId"`
	ExternalURL        string `json:"externalUrl,omitempty"`
}

type ApprovalSnapshot struct {
	ExternalInstanceID string        `json:"externalInstanceId"`
	State              ApprovalState `json:"state"`
	ApproverExternalID string        `json:"approverExternalId,omitempty"`
	Comment            string        `json:"comment,omitempty"`
	DecidedAt          *time.Time    `json:"decidedAt,omitempty"`
}

type WebhookRawRequest struct {
	Method  string              `json:"method"`
	Headers map[string][]string `json:"headers"`
	Query   map[string][]string `json:"query"`
	Body    []byte              `json:"body"`
}

type WebhookResult struct {
	ChallengeStatus int                      `json:"challengeStatus,omitempty"`
	ChallengeBody   []byte                   `json:"challengeBody,omitempty"`
	Events          []NormalizedWebhookEvent `json:"events,omitempty"`
}

type NormalizedWebhookEvent struct {
	EventID            string        `json:"eventId"`
	Kind               string        `json:"kind"`
	ExternalInstanceID string        `json:"externalInstanceId,omitempty"`
	ApprovalState      ApprovalState `json:"approvalState,omitempty"`
	ActorExternalID    string        `json:"actorExternalId,omitempty"`
	Comment            string        `json:"comment,omitempty"`
	ActionKey          string        `json:"actionKey,omitempty"`
	OccurredAt         time.Time     `json:"occurredAt"`
}

type HealthResult struct {
	BindingID string `json:"bindingId"`
	Healthy   bool   `json:"healthy"`
	Message   string `json:"message"`
}

type TemplateVerificationResult struct {
	Valid            bool     `json:"valid"`
	TemplateName     string   `json:"templateName,omitempty"`
	MissingWidgets   []string `json:"missingWidgets"`
	AvailableWidgets []string `json:"availableWidgets"`
	Message          string   `json:"message,omitempty"`
}

type ApprovalRule struct {
	ID                   string            `json:"id"`
	RequestKind          string            `json:"requestKind"`
	ApprovalMode         string            `json:"approvalMode"` // none | soha_native | external
	BindingID            string            `json:"bindingId,omitempty"`
	ExternalTemplateCode string            `json:"externalTemplateCode,omitempty"`
	FieldMapping         map[string]string `json:"fieldMapping"`
	RequireSignoff       bool              `json:"requireSignoff"`
	ApproverRoleIDs      []string          `json:"approverRoleIds"`
	UpdatedBy            string            `json:"updatedBy,omitempty"`
	UpdatedAt            time.Time         `json:"updatedAt"`
}

type FeishuTemplateField struct {
	CustomID    string `json:"customId"`
	Label       string `json:"label"`
	WidgetType  string `json:"widgetType"`
	Required    bool   `json:"required"`
	SourceField string `json:"sourceField"`
}

type FeishuTemplateSpec struct {
	TemplateKey         string                `json:"templateKey"`
	SuggestedName       string                `json:"suggestedName"`
	RequestKinds        []string              `json:"requestKinds"`
	ApprovalFlowHint    string                `json:"approvalFlowHint"`
	Fields              []FeishuTemplateField `json:"fields"`
	DefaultFieldMapping map[string]string     `json:"defaultFieldMapping"`
}

// RecommendedFeishuTemplates returns the 3 ready-to-create standard Feishu
// approval templates for enterprises that do not yet have existing templates.
func RecommendedFeishuTemplates() []FeishuTemplateSpec {
	return []FeishuTemplateSpec{
		{
			TemplateKey:      "T1",
			SuggestedName:    "SOHA-设备认领与借用申请",
			RequestKinds:     []string{"claim", "borrow"},
			ApprovalFlowHint: "申请人直属主管 -> IT/行政负责人",
			Fields: []FeishuTemplateField{
				{CustomID: "request_no", Label: "申请单号", WidgetType: "input", Required: true, SourceField: "request_no"},
				{CustomID: "request_kind_label", Label: "申请类型", WidgetType: "input", Required: true, SourceField: "request_kind_label"},
				{CustomID: "asset_category", Label: "设备分类", WidgetType: "input", Required: true, SourceField: "requested_category_name"},
				{CustomID: "expected_return_date", Label: "预计归还日期", WidgetType: "date", Required: false, SourceField: "expected_return_date"},
				{CustomID: "reason", Label: "申请事由", WidgetType: "textarea", Required: true, SourceField: "reason"},
				{CustomID: "detail_url", Label: "Soha 单据链接", WidgetType: "input", Required: false, SourceField: "detail_url"},
			},
			DefaultFieldMapping: map[string]string{
				"request_no":              "request_no",
				"request_kind_label":      "request_kind_label",
				"requested_category_name": "asset_category",
				"expected_return_date":    "expected_return_date",
				"reason":                  "reason",
				"detail_url":              "detail_url",
			},
		},
		{
			TemplateKey:      "T2",
			SuggestedName:    "SOHA-设备更换与报废申请",
			RequestKinds:     []string{"replace", "scrap"},
			ApprovalFlowHint: "直属主管 -> IT 管理员（报废加抄财务）",
			Fields: []FeishuTemplateField{
				{CustomID: "request_no", Label: "申请单号", WidgetType: "input", Required: true, SourceField: "request_no"},
				{CustomID: "request_kind_label", Label: "申请类型", WidgetType: "input", Required: true, SourceField: "request_kind_label"},
				{CustomID: "old_asset_code", Label: "原资产编号", WidgetType: "input", Required: true, SourceField: "old_asset_code"},
				{CustomID: "old_asset_summary", Label: "原设备信息", WidgetType: "input", Required: true, SourceField: "old_asset_summary"},
				{CustomID: "reason", Label: "更换/报废原因", WidgetType: "textarea", Required: true, SourceField: "reason"},
				{CustomID: "detail_url", Label: "Soha 单据链接", WidgetType: "input", Required: false, SourceField: "detail_url"},
			},
			DefaultFieldMapping: map[string]string{
				"request_no":         "request_no",
				"request_kind_label": "request_kind_label",
				"old_asset_code":     "old_asset_code",
				"old_asset_summary":  "old_asset_summary",
				"reason":             "reason",
				"detail_url":         "detail_url",
			},
		},
		{
			TemplateKey:      "T3",
			SuggestedName:    "SOHA-设备维修申请",
			RequestKinds:     []string{"repair"},
			ApprovalFlowHint: "IT 管理员（超额维修加签部门主管）",
			Fields: []FeishuTemplateField{
				{CustomID: "request_no", Label: "申请单号", WidgetType: "input", Required: true, SourceField: "request_no"},
				{CustomID: "old_asset_code", Label: "故障资产编号", WidgetType: "input", Required: true, SourceField: "old_asset_code"},
				{CustomID: "old_asset_summary", Label: "故障设备信息", WidgetType: "input", Required: true, SourceField: "old_asset_summary"},
				{CustomID: "estimated_cost", Label: "预估维修费用", WidgetType: "number", Required: false, SourceField: "estimated_cost"},
				{CustomID: "reason", Label: "故障描述", WidgetType: "textarea", Required: true, SourceField: "reason"},
				{CustomID: "detail_url", Label: "Soha 单据链接", WidgetType: "input", Required: false, SourceField: "detail_url"},
			},
			DefaultFieldMapping: map[string]string{
				"request_no":        "request_no",
				"old_asset_code":    "old_asset_code",
				"old_asset_summary": "old_asset_summary",
				"estimated_cost":    "estimated_cost",
				"reason":            "reason",
				"detail_url":        "detail_url",
			},
		},
	}
}
