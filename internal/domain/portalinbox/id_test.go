package portalinbox

import "testing"

func TestParseID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		raw     string
		want    ID
		wantErr bool
	}{
		{name: "delivery workflow", raw: "delivery_workflow:run-1", want: ID{SubKind: SubKindDeliveryWorkflow, SourceID: "run-1"}},
		{name: "delivery plan", raw: "delivery_plan:plan-1", want: ID{SubKind: SubKindDeliveryPlan, SourceID: "plan-1"}},
		{name: "app hosting visibility", raw: "app_hosting_visibility:appr-1", want: ID{SubKind: SubKindAppHostingVisibility, SourceID: "appr-1"}},
		{name: "network admission", raw: "network_admission:dev-1", want: ID{SubKind: SubKindNetworkAdmission, SourceID: "dev-1"}},
		{name: "heya inquiry", raw: "heya_inquiry:inq-1", want: ID{SubKind: SubKindHeyaInquiry, SourceID: "inq-1"}},
		{name: "heya delegation", raw: "heya_delegation:del-1", want: ID{SubKind: SubKindHeyaDelegation, SourceID: "del-1"}},
		{name: "heya asset review", raw: "heya_asset_review:asset-1", want: ID{SubKind: SubKindHeyaAssetReview, SourceID: "asset-1"}},
		{name: "heya access", raw: "heya_access:user-1", want: ID{SubKind: SubKindHeyaAccess, SourceID: "user-1"}},
		{name: "ai gateway approval", raw: "ai_gateway_approval:req-1", want: ID{SubKind: SubKindAIGatewayApproval, SourceID: "req-1"}},
		{name: "source id with colon", raw: "ai_gateway_approval:req:1", want: ID{SubKind: SubKindAIGatewayApproval, SourceID: "req:1"}},
		{name: "surrounding whitespace", raw: "  heya_inquiry: inq-1  ", want: ID{SubKind: SubKindHeyaInquiry, SourceID: "inq-1"}},
		{name: "unsupported subkind", raw: "unknown:1", wantErr: true},
		{name: "missing separator", raw: "heya_inquiry", wantErr: true},
		{name: "empty subkind", raw: ":1", wantErr: true},
		{name: "empty source", raw: "heya_inquiry:", wantErr: true},
		{name: "blank", raw: "   ", wantErr: true},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseID(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseID(%q) error = nil, want error", tc.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseID(%q) error = %v", tc.raw, err)
			}
			if got != tc.want {
				t.Fatalf("ParseID(%q) = %#v, want %#v", tc.raw, got, tc.want)
			}
			if roundTrip := FormatID(got.SubKind, got.SourceID); roundTrip != tc.want.SubKind+":"+tc.want.SourceID {
				t.Fatalf("FormatID round trip = %q", roundTrip)
			}
		})
	}
}

func TestCategoryForSubKindAndTargetPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		subKind  string
		category Category
		target   string
	}{
		{SubKindDeliveryWorkflow, CategoryDelivery, "/delivery/workflows"},
		{SubKindDeliveryPlan, CategoryDelivery, "/delivery/plans"},
		{SubKindAppHostingVisibility, CategoryAppHosting, "/internal-workbench/app-hosting"},
		{SubKindNetworkAdmission, CategoryNetworkAccess, "/network-access/endpoint-response"},
		{SubKindHeyaInquiry, CategoryHeya, "/ai/workbench"},
		{SubKindHeyaDelegation, CategoryHeya, "/ai/workbench"},
		{SubKindHeyaAssetReview, CategoryHeya, "/ai/workbench"},
		{SubKindHeyaAccess, CategoryHeya, "/ai/observe/governance"},
		{SubKindAIGatewayApproval, CategoryAIGateway, "/ai/gateway/approvals"},
	}
	for _, tc := range tests {
		if got, ok := CategoryForSubKind(tc.subKind); !ok || got != tc.category {
			t.Fatalf("CategoryForSubKind(%q) = %q, %v", tc.subKind, got, ok)
		}
		if got := DefaultTargetPath(tc.subKind); got != tc.target {
			t.Fatalf("DefaultTargetPath(%q) = %q, want %q", tc.subKind, got, tc.target)
		}
	}
	if IsSupportedSubKind("unknown") {
		t.Fatal("IsSupportedSubKind(unknown) = true")
	}
}

func TestItemStateHelpers(t *testing.T) {
	t.Parallel()

	if !(Item{CanReply: true}).Actionable() {
		t.Fatal("reply item is not actionable")
	}
	if (Item{CanApprove: false, CanReject: false, CanReply: false}).Actionable() {
		t.Fatal("inert item is actionable")
	}
	if !(Item{RequesterUserID: "user-1"}).SubmittedBy("user-1") {
		t.Fatal("own pending item is not submitted")
	}
	if (Item{RequesterUserID: "user-1", CanApprove: true}).SubmittedBy("user-1") {
		t.Fatal("actionable own item counted as submitted")
	}
	if (Item{RequesterUserID: "user-2"}).SubmittedBy("user-1") {
		t.Fatal("other user's item counted as submitted")
	}
}
