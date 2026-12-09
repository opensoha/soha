package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	appvirtualization "github.com/opensoha/soha/internal/application/virtualization"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsecret "github.com/opensoha/soha/internal/domain/secret"
	domainvm "github.com/opensoha/soha/internal/domain/virtualization"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type deliveryVMFixture struct {
	appvirtualization.ConnectionReader
	appvirtualization.ConnectionWriter
	appvirtualization.DockerLinkRepository
	appvirtualization.VMRepository
	appvirtualization.ImageRepository
	appvirtualization.FlavorRepository
	appvirtualization.TaskRepository
	appvirtualization.TaskQueueRepository
	appvirtualization.TaskLogRepository
	appvirtualization.Adapter
	appvirtualization.VMAccessRepository
	appvirtualization.SSHCredentialProvider
	appvirtualization.SSHExecutor
	vm              domainvm.VM
	connection      domainvm.Connection
	binding         domainvm.VMAccessBinding
	vmErr           error
	bindingErr      error
	capability      sohaapi.AgentSSHCapability
	capabilityCalls int
	bindingCalls    int
	session         domainvm.VMSSHSession
	command         domaindelivery.ExecutionTask
}

type vmClaimPresignFunc func(context.Context, string, string) (string, error)

func (f vmClaimPresignFunc) PresignHostedSource(ctx context.Context, integrationID, key string) (string, error) {
	return f(ctx, integrationID, key)
}

func TestEnrichDeliveryVMClaimDownloadURL(t *testing.T) {
	const fallback = "/api/v1/delivery/artifacts/artifact/download"
	for _, tc := range []struct {
		name, kind, key, integration, signed string
		signErr, wantErr                     error
	}{
		{name: "frozen integration", kind: domaindelivery.VMTaskKindDeploy, key: "objects/release.zip", integration: "store", signed: "https://s3.example/release.zip?signature=fresh"},
		{name: "default integration", kind: domaindelivery.VMTaskKindDeploy, key: "objects/release.zip", signed: "https://s3.example/release.zip?signature=fresh"},
		{name: "controlled fallback", kind: domaindelivery.VMTaskKindDeploy, key: "objects/release.zip", signErr: apperrors.ErrServiceUnavailable},
		{name: "missing object key", kind: domaindelivery.VMTaskKindDeploy},
		{name: "probe", kind: domaindelivery.VMTaskKindProbe, key: "objects/release.zip"},
		{name: "signing failure", kind: domaindelivery.VMTaskKindDeploy, key: "objects/release.zip", signErr: errors.New("signing details"), wantErr: apperrors.ErrServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := domaindelivery.ExecutionTask{TaskKind: tc.kind, ProviderKind: domaindelivery.VMProviderAgent, Payload: map[string]any{
				"artifactUrl": fallback, "artifactStorageKey": tc.key, "artifactStorageIntegrationId": tc.integration,
			}}
			calls := 0
			enrich := enrichDeliveryVMClaim(vmClaimPresignFunc(func(_ context.Context, integration, key string) (string, error) {
				calls++
				require.Equal(t, tc.integration, integration)
				require.Equal(t, tc.key, key)
				return tc.signed, tc.signErr
			}))
			require.ErrorIs(t, enrich(t.Context(), &task), tc.wantErr)
			if tc.kind == domaindelivery.VMTaskKindDeploy && tc.key != "" {
				require.Equal(t, 1, calls)
			} else {
				require.Zero(t, calls)
			}
			wantURL := fallback
			if tc.signed != "" {
				wantURL = tc.signed
			}
			require.Equal(t, wantURL, task.Payload["artifactUrl"])
		})
	}
}

func newDeliveryVMFixture() *deliveryVMFixture {
	return &deliveryVMFixture{
		vm: domainvm.VM{ID: "vm-1", Name: "delivery-host", ConnectionID: "pve-1", Provider: "pve", ExternalID: "101",
			Status: "running", IPAddresses: []string{"192.0.2.10", "192.0.2.11"}},
		connection: domainvm.Connection{ID: "pve-1", Provider: "pve", Endpoint: "https://pve.test", Enabled: true},
		binding: domainvm.VMAccessBinding{VMID: "vm-1", Revision: 7, ProviderVMID: "101", SourceID: "pve/https://pve.test",
			Generation: "generation-1", Address: "192.0.2.11", CredentialRef: "fixture-ref", ExecutionAgentID: "agent-1", ExecutionClusterID: "cluster-1"},
		capability: sohaapi.AgentSSHCapability{Available: true, CommandsAvailable: true, AgentID: "agent-1", ProtocolVersion: 1},
	}
}

func (f *deliveryVMFixture) gateway(t *testing.T, access appvirtualization.VMAccessRepository) deliveryVMGatewayAdapter {
	t.Helper()
	permissions := appaccess.NewPermissionResolver(connectorRuntimeRoleReader{matrix: map[string][]string{
		"operator": {appaccess.PermVirtualizationVMsView, appaccess.PermVirtualizationVMsConnect},
		"viewer":   {appaccess.PermVirtualizationVMsView},
	}})
	service, err := appvirtualization.New(appvirtualization.Dependencies{
		Connections: f, ConnectionWriter: f, DockerLinks: f, VMs: f, Images: f, Flavors: f, Tasks: f, TaskQueue: f, TaskLogs: f,
	}, map[string]appvirtualization.Adapter{"pve": f}, permissions, nil, appvirtualization.Options{
		CredentialEncryptionKey: "test-encryption-key",
		SSH: appvirtualization.SSHOptions{
			Access: access, Secrets: f, Executor: f, Commands: f,
			ControlPlaneEndpoint:      func() string { return "https://control.test" },
			AuthorizeExecutionCluster: func(context.Context, domainidentity.Principal, string) error { return nil },
			WithinCommand: func(ctx context.Context, _ string, fn func(context.Context) error) error {
				return fn(ctx)
			},
			CancelCommand: f.cancelCommand,
		},
	})
	require.NoError(t, err)
	return deliveryVMGatewayAdapter{service: service}
}

func (f *deliveryVMFixture) GetVM(_ context.Context, id string) (domainvm.VM, error) {
	if id != f.vm.ID {
		return domainvm.VM{}, apperrors.ErrNotFound
	}
	return f.vm, f.vmErr
}

func (f *deliveryVMFixture) GetConnection(_ context.Context, id string) (domainvm.Connection, error) {
	if id != f.connection.ID {
		return domainvm.Connection{}, apperrors.ErrNotFound
	}
	return f.connection, nil
}

func (f *deliveryVMFixture) GetVMAccessBinding(_ context.Context, id string) (domainvm.VMAccessBinding, error) {
	f.bindingCalls++
	if id != f.binding.VMID {
		return domainvm.VMAccessBinding{}, apperrors.ErrNotFound
	}
	return f.binding, f.bindingErr
}

func (f *deliveryVMFixture) ObserveVMIdentity(context.Context, domainvm.AdapterConnection, domainvm.AdapterVM) (domainvm.VMIdentity, error) {
	return domainvm.VMIdentity{ProviderVMID: f.vm.ExternalID, Name: f.vm.Name, Generation: f.binding.Generation,
		Status: f.vm.Status, IPAddresses: []string{f.binding.Address}}, nil
}

func (f *deliveryVMFixture) PinSSHCredential(_ context.Context, _ domainidentity.Principal, uri string, _ domainsecret.Target) (domainsecret.Reference, domainsecret.Kind, error) {
	return domainsecret.Reference{URI: uri}, domainsecret.KindSSHKeypair, nil
}

func (f *deliveryVMFixture) Capability(_ context.Context, id string) (sohaapi.AgentSSHCapability, error) {
	f.capabilityCalls++
	if id != f.binding.ExecutionClusterID {
		return sohaapi.AgentSSHCapability{}, apperrors.ErrNotFound
	}
	return f.capability, nil
}

func (f *deliveryVMFixture) CreateVMSSHSession(_ context.Context, session domainvm.VMSSHSession) error {
	f.session = session
	return nil
}

func (f *deliveryVMFixture) GetVMSSHSession(_ context.Context, id string) (domainvm.VMSSHSession, error) {
	if id != f.session.ID {
		return domainvm.VMSSHSession{}, apperrors.ErrNotFound
	}
	return f.session, nil
}

func (f *deliveryVMFixture) TransitionVMSSHSession(_ context.Context, id string, _ []string, status, reason string) error {
	if id != f.session.ID {
		return apperrors.ErrNotFound
	}
	f.session.Status, f.session.Reason = status, reason
	return nil
}

func (f *deliveryVMFixture) RevokeSubjectLeases(context.Context, string, string) error {
	return nil
}

func (f *deliveryVMFixture) CreateExecutionTask(_ context.Context, task domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	f.command = task
	return task, nil
}

func (f *deliveryVMFixture) GetExecutionTask(_ context.Context, id string) (domaindelivery.ExecutionTask, error) {
	if id != f.command.ID {
		return domaindelivery.ExecutionTask{}, apperrors.ErrNotFound
	}
	return f.command, nil
}

func (f *deliveryVMFixture) cancelCommand(_ context.Context, id string, _ domaindelivery.ExecutionTaskActionInput) (domaindelivery.ExecutionTask, error) {
	if id != f.command.ID {
		return domaindelivery.ExecutionTask{}, apperrors.ErrNotFound
	}
	f.command.Status = "canceled"
	return f.command, nil
}

func TestDeliveryVMGatewayInspectReadiness(t *testing.T) {
	for _, tc := range []struct {
		name, role                string
		expectedRevision, checks  int
		commands, noIP, wantReady bool
	}{
		{name: "no revision fence", role: "operator", commands: true, wantReady: true, checks: 1},
		{name: "matching revision with binding address", role: "operator", expectedRevision: 7, commands: true, noIP: true, wantReady: true, checks: 1},
		{name: "mismatched revision", role: "operator", expectedRevision: 6, commands: true},
		{name: "inconclusive assessment", role: "operator", expectedRevision: 7, checks: 1},
		{name: "readiness permission failure", role: "viewer", expectedRevision: 7, commands: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeliveryVMFixture()
			f.capability.CommandsAvailable = tc.commands
			wantAddress := "192.0.2.10"
			if tc.noIP {
				f.vm.IPAddresses = nil
				wantAddress = f.binding.Address
			}
			principal := domainidentity.Principal{UserID: "alice", Roles: []string{tc.role}}
			got, err := f.gateway(t, f).InspectVMHost(t.Context(), principal, "vm-1", tc.expectedRevision)
			require.NoError(t, err)
			require.Equal(t, appdelivery.VMHostDescriptor{VMID: "vm-1", VMName: "delivery-host", Status: "running", HostAddress: wantAddress,
				SSHBindingRevision: 7, ExecutionAgentID: "agent-1", SSHReady: tc.wantReady}, got)
			require.Equal(t, tc.checks, f.capabilityCalls)
		})
	}
}

func TestDeliveryVMGatewayInspectMissingBinding(t *testing.T) {
	for _, tc := range []struct {
		name       string
		bindingErr error
		disableSSH bool
	}{
		{name: "missing binding", bindingErr: fmt.Errorf("lookup: %w", apperrors.ErrNotFound)},
		{name: "unsupported SSH", disableSSH: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeliveryVMFixture()
			f.bindingErr = tc.bindingErr
			var access appvirtualization.VMAccessRepository = f
			if tc.disableSSH {
				access = nil
			}
			principal := domainidentity.Principal{UserID: "alice", Roles: []string{"operator"}}
			got, err := f.gateway(t, access).InspectVMHost(t.Context(), principal, "vm-1", 0)
			require.NoError(t, err)
			require.Equal(t, appdelivery.VMHostDescriptor{VMID: "vm-1", VMName: "delivery-host", Status: "running", HostAddress: "192.0.2.10"}, got)
			require.Zero(t, f.capabilityCalls)
		})
	}
}

func TestDeliveryVMGatewayInspectPropagatesErrors(t *testing.T) {
	bindingFailure := errors.New("binding repository unavailable")
	for _, tc := range []struct {
		name, role        string
		vmErr, bindingErr error
		denyScope         bool
		wantErr           error
		bindingCalls      int
	}{
		{name: "unauthorized inventory", role: "unprivileged", wantErr: apperrors.ErrAccessDenied},
		{name: "out of scope", role: "operator", denyScope: true, wantErr: apperrors.ErrAccessDenied},
		{name: "missing VM", role: "operator", vmErr: apperrors.ErrNotFound, wantErr: apperrors.ErrNotFound},
		{name: "binding error", role: "operator", bindingErr: bindingFailure, wantErr: bindingFailure, bindingCalls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDeliveryVMFixture()
			f.vmErr, f.bindingErr = tc.vmErr, tc.bindingErr
			ctx := t.Context()
			if tc.denyScope {
				ctx = domainvm.WithScopeCheck(ctx, func(scope map[string]string) error {
					require.Equal(t, "vm-1", scope["vmId"])
					return apperrors.ErrAccessDenied
				})
			}
			principal := domainidentity.Principal{UserID: "alice", Roles: []string{tc.role}}
			got, err := f.gateway(t, f).InspectVMHost(ctx, principal, "vm-1", 0)
			require.ErrorIs(t, err, tc.wantErr)
			require.Empty(t, got)
			require.Equal(t, tc.bindingCalls, f.bindingCalls)
			require.Zero(t, f.capabilityCalls)
		})
	}
}

func TestDeliveryVMGatewaySSHCommandLifecycle(t *testing.T) {
	f := newDeliveryVMFixture()
	gateway := f.gateway(t, f)
	owner := domainidentity.Principal{UserID: "alice", Roles: []string{"operator"}}
	other := domainidentity.Principal{UserID: "bob", Roles: []string{"operator"}}
	input := sohaapi.VirtualMachineSSHCommandInput{Command: "true", BindingRevision: 7, TimeoutSeconds: 30, IdempotencyKey: "deploy-test-key"}
	created, err := gateway.RunVMSSHCommand(t.Context(), owner, "vm-1", input)
	require.NoError(t, err)
	require.NotEmpty(t, created.ID)
	require.Equal(t, "vm-1", created.VMID)
	require.Equal(t, 7, created.BindingRevision)
	require.Equal(t, "queued", created.Status)
	require.Equal(t, 30, f.command.TimeoutSeconds)

	got, err := gateway.GetVMSSHCommand(t.Context(), owner, created.ID)
	require.NoError(t, err)
	require.Equal(t, created, got)
	_, err = gateway.GetVMSSHCommand(t.Context(), other, created.ID)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, err = gateway.CancelVMSSHCommand(t.Context(), other, created.ID)
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	require.Equal(t, "queued", f.command.Status)

	canceled, err := gateway.CancelVMSSHCommand(t.Context(), owner, created.ID)
	require.NoError(t, err)
	require.Equal(t, created.ID, canceled.ID)
	require.Equal(t, "canceled", canceled.Status)
	require.True(t, canceled.Terminal)
	require.Equal(t, "closed", f.session.Status)
}

func TestDeliveryVMResultSink(t *testing.T) {
	ctx := t.Context()
	wantErr := errors.New("projection failed")
	var calls []domaindelivery.ExecutionTask
	sink := deliveryVMResultSink(func(gotCtx context.Context, got domaindelivery.ExecutionTask) error {
		calls = append(calls, got)
		require.Equal(t, ctx, gotCtx)
		return wantErr
	})
	require.NoError(t, sink.RecordExecutionTaskResult(ctx, domaindelivery.ExecutionTask{TaskKind: "release", Status: "completed"}))
	require.NoError(t, sink.RecordExecutionTaskResult(ctx, domaindelivery.ExecutionTask{TaskKind: domaindelivery.VMTaskKindProbe, Status: "running"}))
	require.Empty(t, calls)
	for _, task := range []domaindelivery.ExecutionTask{
		{ID: "relay-command", TaskKind: "vm_ssh_command", Status: "completed"},
		{ID: "agent-deploy", TaskKind: domaindelivery.VMTaskKindDeploy, Status: "callback_timeout"},
		{ID: "agent-probe", TaskKind: domaindelivery.VMTaskKindProbe, Status: "canceled"},
	} {
		require.ErrorIs(t, sink.RecordExecutionTaskResult(ctx, task), wantErr)
		require.Equal(t, task, calls[len(calls)-1])
	}
	require.Len(t, calls, 3)
}
