package portalinbox

import (
	"fmt"
	"strings"
)

const (
	SubKindDeliveryWorkflow     = "delivery_workflow"
	SubKindDeliveryPlan         = "delivery_plan"
	SubKindAppHostingVisibility = "app_hosting_visibility"
	SubKindNetworkAdmission     = "network_admission"
	SubKindHeyaInquiry          = "heya_inquiry"
	SubKindHeyaDelegation       = "heya_delegation"
	SubKindHeyaAssetReview      = "heya_asset_review"
	SubKindHeyaAccess           = "heya_access"
	SubKindAIGatewayApproval    = "ai_gateway_approval"
	SubKindAssetRequestApproval = "asset_request_approval"
	SubKindAssetRequestSignoff  = "asset_request_signoff"
)

var supportedSubKinds = map[string]Category{
	SubKindDeliveryWorkflow:     CategoryDelivery,
	SubKindDeliveryPlan:         CategoryDelivery,
	SubKindAppHostingVisibility: CategoryAppHosting,
	SubKindNetworkAdmission:     CategoryNetworkAccess,
	SubKindHeyaInquiry:          CategoryHeya,
	SubKindHeyaDelegation:       CategoryHeya,
	SubKindHeyaAssetReview:      CategoryHeya,
	SubKindHeyaAccess:           CategoryHeya,
	SubKindAIGatewayApproval:    CategoryAIGateway,
	SubKindAssetRequestApproval: CategoryAsset,
	SubKindAssetRequestSignoff:  CategoryAsset,
}

// ID is the parsed canonical composite inbox identifier.
type ID struct {
	SubKind  string
	SourceID string
}

// String renders the canonical '<subKind>:<sourceId>' representation.
func (id ID) String() string {
	return FormatID(id.SubKind, id.SourceID)
}

// FormatID builds the canonical composite identifier for an item.
func FormatID(subKind, sourceID string) string {
	return strings.TrimSpace(subKind) + ":" + strings.TrimSpace(sourceID)
}

// ParseID validates and splits a canonical composite identifier. Source IDs may
// contain additional colons; only the first separator is structural.
func ParseID(raw string) (ID, error) {
	subKind, sourceID, ok := strings.Cut(strings.TrimSpace(raw), ":")
	if !ok {
		return ID{}, fmt.Errorf("portal inbox item id %q is missing the subKind separator", raw)
	}
	subKind = strings.TrimSpace(subKind)
	sourceID = strings.TrimSpace(sourceID)
	if subKind == "" || sourceID == "" {
		return ID{}, fmt.Errorf("portal inbox item id %q is incomplete", raw)
	}
	if _, supported := supportedSubKinds[subKind]; !supported {
		return ID{}, fmt.Errorf("portal inbox item id %q has unsupported subKind %q", raw, subKind)
	}
	return ID{SubKind: subKind, SourceID: sourceID}, nil
}

// IsSupportedSubKind reports whether subKind belongs to a known source.
func IsSupportedSubKind(subKind string) bool {
	_, ok := supportedSubKinds[strings.TrimSpace(subKind)]
	return ok
}

// CategoryForSubKind maps a source subKind to its owning module category.
func CategoryForSubKind(subKind string) (Category, bool) {
	category, ok := supportedSubKinds[strings.TrimSpace(subKind)]
	return category, ok
}

// DefaultTargetPath returns the console deep link for a source subKind. Sources
// may override it when the destination depends on the caller's role.
func DefaultTargetPath(subKind string) string {
	switch strings.TrimSpace(subKind) {
	case SubKindDeliveryWorkflow:
		return "/delivery/workflows"
	case SubKindDeliveryPlan:
		return "/delivery/plans"
	case SubKindAppHostingVisibility:
		return "/internal-workbench/app-hosting"
	case SubKindNetworkAdmission:
		return "/network-access/endpoint-response"
	case SubKindHeyaInquiry, SubKindHeyaDelegation, SubKindHeyaAssetReview:
		return "/ai/workbench"
	case SubKindHeyaAccess:
		return "/ai/observe/governance"
	case SubKindAIGatewayApproval:
		return "/ai/gateway/approvals"
	case SubKindAssetRequestApproval:
		return "/assets/requests"
	case SubKindAssetRequestSignoff:
		return "/m/assets/signoff"
	default:
		return ""
	}
}
