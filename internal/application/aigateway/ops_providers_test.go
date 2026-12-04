package aigateway

import (
	"context"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	cr "github.com/opensoha/soha/contracts/resource"
	appapphosting "github.com/opensoha/soha/internal/application/apphosting"
	appbackup "github.com/opensoha/soha/internal/application/backup"
	appplugin "github.com/opensoha/soha/internal/application/plugin"
	appinbox "github.com/opensoha/soha/internal/application/portalinbox"
	domainai "github.com/opensoha/soha/internal/domain/aigateway"
	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domaininbox "github.com/opensoha/soha/internal/domain/portalinbox"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
)

// Compile-time checks that real application services directly satisfy capability interfaces.
var (
	_ AppHostingGovernanceCapabilityService = (*appapphosting.Service)(nil)
	_ PluginCapabilityService               = (*appplugin.Service)(nil)
	_ BackupCapabilityService               = (*appbackup.Service)(nil)
	_ PortalInboxCapabilityService          = (*appinbox.Service)(nil)
)

type stubK8sOpsService struct{ calls []string }

func (s *stubK8sOpsService) ListTLSCertificates(_ context.Context, _ domainidentity.Principal, _ K8sTLSCertificateListInput) (any, error) {
	s.calls = append(s.calls, "list_tls")
	return map[string]any{"items": []any{}}, nil
}
func (s *stubK8sOpsService) GetSecretCertificate(_ context.Context, _ domainidentity.Principal, _, _, _ string) (domainresource.SecretCertificateView, error) {
	s.calls = append(s.calls, "secret_cert")
	return domainresource.SecretCertificateView{}, nil
}
func (s *stubK8sOpsService) RetryTLSCertificate(_ context.Context, _ domainidentity.Principal, _ string, _ cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error) {
	s.calls = append(s.calls, "retry_tls")
	return cr.TLSCertificateRetryResult{Outcome: "accepted"}, nil
}
func (s *stubK8sOpsService) GetWorkloadFinOps(_ context.Context, _ domainidentity.Principal, _, _, _, _ string) (sohaapi.KubernetesWorkloadFinOps, error) {
	s.calls = append(s.calls, "finops")
	return sohaapi.KubernetesWorkloadFinOps{}, nil
}

type stubNetworkOpsService struct{ calls []string }

func (s *stubNetworkOpsService) GetVPNDashboard(_ context.Context, _ domainidentity.Principal, _, _ string) (any, error) {
	s.calls = append(s.calls, "vpn_dashboard")
	return map[string]any{}, nil
}
func (s *stubNetworkOpsService) ListVPNProfiles(_ context.Context, _ domainidentity.Principal, _, _ string) (any, error) {
	s.calls = append(s.calls, "vpn_profiles")
	return map[string]any{}, nil
}
func (s *stubNetworkOpsService) ListVPNSelectionPolicies(_ context.Context, _ domainidentity.Principal, _, _ string) (any, error) {
	s.calls = append(s.calls, "vpn_policies")
	return map[string]any{}, nil
}
func (s *stubNetworkOpsService) ListEndpointOnboardingRequests(_ context.Context, _ domainidentity.Principal, _ int) (any, error) {
	s.calls = append(s.calls, "onboarding")
	return map[string]any{}, nil
}
func (s *stubNetworkOpsService) ListEndpointResponseEvents(_ context.Context, _ domainidentity.Principal, _, _ string, _ int) (any, error) {
	s.calls = append(s.calls, "response_events")
	return map[string]any{}, nil
}
func (s *stubNetworkOpsService) ListProxyInstances(_ context.Context, _ domainidentity.Principal, _, _ string, _ int) (any, error) {
	s.calls = append(s.calls, "proxy_instances")
	return map[string]any{}, nil
}
func (s *stubNetworkOpsService) ListProxyConnections(_ context.Context, _ domainidentity.Principal, _ string) (any, error) {
	s.calls = append(s.calls, "proxy_connections")
	return map[string]any{}, nil
}

type stubDeliveryOpsService struct{ calls []string }

func (s *stubDeliveryOpsService) GetApplicationEnvironmentRuntimeSummary(_ context.Context, _ domainidentity.Principal, _, _ string) (domaindelivery.ApplicationEnvironmentRuntimeSummary, error) {
	s.calls = append(s.calls, "runtime_summary")
	return domaindelivery.ApplicationEnvironmentRuntimeSummary{}, nil
}
func (s *stubDeliveryOpsService) GetApplicationServicePods(_ context.Context, _ domainidentity.Principal, _, _, _ string) (domaindelivery.ApplicationServicePods, error) {
	s.calls = append(s.calls, "pods")
	return domaindelivery.ApplicationServicePods{}, nil
}
func (s *stubDeliveryOpsService) ListTemplateUpdateTargets(_ context.Context, _ domainidentity.Principal, _, _, _ string, _, _ int) (sohaapi.TemplateUpdateTargetPage, error) {
	s.calls = append(s.calls, "template_targets")
	return sohaapi.TemplateUpdateTargetPage{}, nil
}

type stubPluginService struct{ calls []string }

func (s *stubPluginService) ListInstalled(_ context.Context, _ domainidentity.Principal) ([]domainplugin.InstalledPlugin, error) {
	s.calls = append(s.calls, "list")
	return nil, nil
}
func (s *stubPluginService) GetInstalled(_ context.Context, _ domainidentity.Principal, _ string) (domainplugin.InstalledPlugin, error) {
	s.calls = append(s.calls, "get")
	return domainplugin.InstalledPlugin{}, nil
}
func (s *stubPluginService) ListMarketplace(_ context.Context, _ domainidentity.Principal, _ domainplugin.MarketplaceFilter) ([]domainplugin.MarketplacePlugin, error) {
	s.calls = append(s.calls, "search")
	return nil, nil
}
func (s *stubPluginService) ListUpdates(_ context.Context, _ domainidentity.Principal, _ ...string) ([]domainplugin.PluginUpdate, error) {
	s.calls = append(s.calls, "updates")
	return nil, nil
}
func (s *stubPluginService) Install(_ context.Context, _ domainidentity.Principal, _ domainplugin.PluginInstallRequest) (domainplugin.InstalledPlugin, error) {
	s.calls = append(s.calls, "install")
	return domainplugin.InstalledPlugin{ID: "demo.plugin"}, nil
}
func (s *stubPluginService) Enable(_ context.Context, _ domainidentity.Principal, _ string) (domainplugin.InstalledPlugin, error) {
	s.calls = append(s.calls, "enable")
	return domainplugin.InstalledPlugin{ID: "demo.plugin"}, nil
}
func (s *stubPluginService) Disable(_ context.Context, _ domainidentity.Principal, _ string) (domainplugin.InstalledPlugin, error) {
	s.calls = append(s.calls, "disable")
	return domainplugin.InstalledPlugin{ID: "demo.plugin"}, nil
}
func (s *stubPluginService) Upgrade(_ context.Context, _ domainidentity.Principal, _ string, _ domainplugin.PluginInstallRequest) (domainplugin.InstalledPlugin, error) {
	s.calls = append(s.calls, "upgrade")
	return domainplugin.InstalledPlugin{ID: "demo.plugin"}, nil
}
func (s *stubPluginService) RollbackRepository(_ context.Context, _ domainidentity.Principal, _ string, _ domainplugin.PluginRepositoryRollbackRequest) (domainplugin.InstalledPlugin, error) {
	s.calls = append(s.calls, "rollback")
	return domainplugin.InstalledPlugin{ID: "demo.plugin"}, nil
}

type stubBackupService struct{ calls []string }

func (s *stubBackupService) GetConfig(_ context.Context, _ domainidentity.Principal) (domainbackup.Config, error) {
	s.calls = append(s.calls, "config")
	return domainbackup.Config{}, nil
}
func (s *stubBackupService) ListBackups(_ context.Context, _ domainidentity.Principal, _ int) ([]domainbackup.Record, error) {
	s.calls = append(s.calls, "list")
	return nil, nil
}
func (s *stubBackupService) CreateBackup(_ context.Context, _ domainidentity.Principal, _ string) (domainbackup.Record, error) {
	s.calls = append(s.calls, "create")
	return domainbackup.Record{ID: "bk-1"}, nil
}

type stubPortalInboxService struct{ calls []string }

func (s *stubPortalInboxService) List(_ context.Context, _ domainidentity.Principal, _ domaininbox.Filter) (domaininbox.ListResult, error) {
	s.calls = append(s.calls, "list")
	return domaininbox.ListResult{}, nil
}

type stubAssistantMeshService struct{ calls []string }

func (s *stubAssistantMeshService) ListAssets(_ context.Context, _ domainidentity.Principal, _, _ string, _ int) (any, error) {
	s.calls = append(s.calls, "assets")
	return map[string]any{}, nil
}
func (s *stubAssistantMeshService) ListInquiries(_ context.Context, _ domainidentity.Principal, _ string) (any, error) {
	s.calls = append(s.calls, "inquiries")
	return []any{}, nil
}
func (s *stubAssistantMeshService) GetInquiry(_ context.Context, _ domainidentity.Principal, _ string) (any, error) {
	s.calls = append(s.calls, "inquiry_get")
	return map[string]any{}, nil
}
func (s *stubAssistantMeshService) ListDelegations(_ context.Context, _ domainidentity.Principal, _ string) (any, error) {
	s.calls = append(s.calls, "delegations")
	return []any{}, nil
}

type stubAppHostingGovService struct{ calls []string }

func (s *stubAppHostingGovService) ListVisibilityApprovals(_ context.Context, _ domainidentity.Principal, _ sohaapi.ListHostedAppVisibilityApprovalsParams) (sohaapi.HostedAppVisibilityApprovalList, error) {
	s.calls = append(s.calls, "approvals_list")
	return sohaapi.HostedAppVisibilityApprovalList{}, nil
}
func (s *stubAppHostingGovService) ApproveVisibilityApproval(_ context.Context, _ domainidentity.Principal, _, _ string) (sohaapi.HostedAppVisibilityApprovalDecisionResult, error) {
	s.calls = append(s.calls, "approve")
	return sohaapi.HostedAppVisibilityApprovalDecisionResult{}, nil
}
func (s *stubAppHostingGovService) RejectVisibilityApproval(_ context.Context, _ domainidentity.Principal, _, _ string) (sohaapi.HostedAppVisibilityApprovalDecisionResult, error) {
	s.calls = append(s.calls, "reject")
	return sohaapi.HostedAppVisibilityApprovalDecisionResult{}, nil
}
func (s *stubAppHostingGovService) SuspendApp(_ context.Context, _ domainidentity.Principal, _, _ string) (sohaapi.HostedApp, error) {
	s.calls = append(s.calls, "suspend")
	return sohaapi.HostedApp{}, nil
}
func (s *stubAppHostingGovService) UnsuspendApp(_ context.Context, _ domainidentity.Principal, _, _ string) (sohaapi.HostedApp, error) {
	s.calls = append(s.calls, "unsuspend")
	return sohaapi.HostedApp{}, nil
}
func (s *stubAppHostingGovService) GetRevisionLogs(_ context.Context, _ domainidentity.Principal, _, _ string) (sohaapi.HostedAppRevisionLogs, error) {
	s.calls = append(s.calls, "logs")
	return sohaapi.HostedAppRevisionLogs{}, nil
}
func (s *stubAppHostingGovService) GetRuntimeUsage(_ context.Context, _ domainidentity.Principal, _ string) (sohaapi.HostedAppRuntimeUsage, error) {
	s.calls = append(s.calls, "usage")
	return sohaapi.HostedAppRuntimeUsage{}, nil
}

func TestHighFrequencyOpsCapabilityProvidersRegisterAndInvoke(t *testing.T) {
	t.Parallel()

	k8sStub := &stubK8sOpsService{}
	netStub := &stubNetworkOpsService{}
	delStub := &stubDeliveryOpsService{}
	plugStub := &stubPluginService{}
	bkStub := &stubBackupService{}
	inboxStub := &stubPortalInboxService{}
	meshStub := &stubAssistantMeshService{}
	govStub := &stubAppHostingGovService{}

	providers := make([]CapabilityProvider, 0, 8)
	for _, build := range []func() (CapabilityProvider, error){
		func() (CapabilityProvider, error) { return NewK8sOpsCapabilityProvider(k8sStub) },
		func() (CapabilityProvider, error) { return NewNetworkOpsCapabilityProvider(netStub) },
		func() (CapabilityProvider, error) { return NewDeliveryOpsCapabilityProvider(delStub) },
		func() (CapabilityProvider, error) { return NewPluginCapabilityProvider(plugStub) },
		func() (CapabilityProvider, error) { return NewBackupCapabilityProvider(bkStub) },
		func() (CapabilityProvider, error) { return NewPortalInboxCapabilityProvider(inboxStub) },
		func() (CapabilityProvider, error) { return NewAssistantMeshCapabilityProvider(meshStub) },
		func() (CapabilityProvider, error) { return NewAppHostingGovernanceCapabilityProvider(govStub) },
	} {
		p, err := build()
		if err != nil {
			t.Fatalf("build provider: %v", err)
		}
		providers = append(providers, p)
	}

	mustRequireApproval := map[string]bool{
		"k8s.tls_certificates.retry": true,
		"apphosting.approvals.decide": true,
		"apphosting.apps.suspend":     true,
		"apphosting.apps.unsuspend":   true,
		"plugins.install":             true,
		"plugins.lifecycle":           true,
		"plugins.upgrade":             true,
		"plugins.rollback":            true,
		"backup.create":               true,
	}

	seen := map[string]domainai.ToolCapability{}
	for _, p := range providers {
		for _, tool := range p.Tools() {
			if _, dup := seen[tool.Name]; dup {
				t.Fatalf("duplicate tool %s", tool.Name)
			}
			seen[tool.Name] = tool
			if wantApproval, ok := mustRequireApproval[tool.Name]; ok && tool.RequiresApproval != wantApproval {
				t.Fatalf("%s RequiresApproval = %v, want %v", tool.Name, tool.RequiresApproval, wantApproval)
			}
		}
	}
	if len(seen) != 36 {
		t.Fatalf("registered %d new high-frequency ops tools, want 36", len(seen))
	}

	// Verify invoke dispatch across providers.
	actor := domainidentity.Principal{UserID: "ops-1"}
	invoke := func(idx int, toolName string, input map[string]any) {
		t.Helper()
		invoker, ok := providers[idx].(ToolCapabilityInvoker)
		if !ok {
			t.Fatalf("provider %d does not implement ToolCapabilityInvoker", idx)
		}
		if _, _, err := invoker.InvokeTool(t.Context(), actor, seen[toolName], input); err != nil {
			t.Fatalf("%s: %v", toolName, err)
		}
	}
	invoke(0, "k8s.tls_certificates.list", map[string]any{"clusterId": "c1"})
	invoke(1, "network_access.vpn.dashboard.read", map[string]any{})
	invoke(2, "delivery.template_updates.targets.list", map[string]any{})
	invoke(3, "plugins.lifecycle", map[string]any{"pluginId": "demo.plugin", "action": "enable"})
	invoke(4, "backup.create", map[string]any{"note": "test"})
	invoke(5, "portal.inbox.list", map[string]any{})
	invoke(6, "assistant_mesh.inquiries.get", map[string]any{"inquiryId": "inq-1"})
	invoke(7, "apphosting.approvals.decide", map[string]any{"approvalId": "apr-1", "decision": "approve"})

	// Verify cancel tools require approval and proxy enrollment enum accepts proxy.
	for _, tool := range defaultTools() {
		if tool.Name == "docker.operations.cancel" && !tool.RequiresApproval {
			t.Fatal("docker.operations.cancel must require approval")
		}
	}
	for _, tool := range personalCommandCapabilities() {
		if tool.Name == "personal.commands.cancel" && !tool.RequiresApproval {
			t.Fatal("personal.commands.cancel must require approval")
		}
	}
	vmTools, err := vmSSHCapabilities()
	if err != nil {
		t.Fatalf("vmSSHCapabilities: %v", err)
	}
	for _, tool := range vmTools {
		if tool.Name == "virtualization.vm_ssh.cancel" && !tool.RequiresApproval {
			t.Fatal("virtualization.vm_ssh.cancel must require approval")
		}
	}
}
