package aigateway

import (
	"context"
	"encoding/json"
	"testing"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type computeReadFake struct{}

func (computeReadFake) Overview(context.Context, domainidentity.Principal) (sohaapi.ComputeOverview, error) {
	return sohaapi.ComputeOverview{Attention: []sohaapi.ComputeAttention{}, ProviderHealth: []sohaapi.ComputeProviderHealth{}, Warnings: []sohaapi.ComputeWarning{}}, nil
}

func (computeReadFake) GetResource(_ context.Context, _ domainidentity.Principal, domain, kind, id string) (map[string]any, error) {
	return map[string]any{"domain": domain, "kind": kind, "id": id}, nil
}

func (computeReadFake) ListResourceRelations(context.Context, domainidentity.Principal, string, string, string, string, int) (sohaapi.ComputeResourceRelations, error) {
	return sohaapi.ComputeResourceRelations{Relations: []sohaapi.ComputeResourceRelation{}}, nil
}

func TestComputeToolsExposeReadEvidence(t *testing.T) {
	service := newTestService(appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"developer": {appaccess.PermAIGatewayInvoke},
	}}), nil)
	service.SetComputeService(computeReadFake{})

	overview, err := service.InvokeTool(context.Background(), testPrincipal("developer"), domainaigateway.ToolInvocationRequest{ToolName: "compute.overview.read", Input: map[string]any{}})
	if err != nil || overview.Result != "success" {
		t.Fatalf("overview result=%#v err=%v", overview, err)
	}
	res, err := service.InvokeTool(context.Background(), testPrincipal("developer"), domainaigateway.ToolInvocationRequest{ToolName: "compute.resources.read", Input: map[string]any{"domain": "virtualization", "kind": "node", "id": "conn-1/node-1"}})
	if err != nil || res.Result != "success" || res.RelatedIDs["resourceKind"] != "node" {
		t.Fatalf("resource read=%#v err=%v", res, err)
	}
}

func toJSONString(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
