package virtualization

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainvirtualization "github.com/opensoha/soha/internal/domain/virtualization"
	infravirtualization "github.com/opensoha/soha/internal/infrastructure/virtualization"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestWorkerAssetSyncUpdatesTaskAndRecordsOperation(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider: ProviderKubeVirt,
		Name:     "kv",
		Enabled:  true,
		Config:   map[string]any{},
	})
	task, err := repo.CreateTask(context.Background(), domainvirtualization.Task{
		Provider:     conn.Provider,
		ConnectionID: conn.ID,
		TaskKind:     TaskKindAssetSync,
		Status:       TaskStatusQueued,
	})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	ops := &captureOperations{}
	service := newTestService(repo, ops, fakeAdapter{
		syncResult: infravirtualization.AssetSyncResult{
			Health: infravirtualization.AssetHealth{Status: "healthy"},
			Assets: []infravirtualization.Asset{
				{Type: "virtualmachine", Name: "vm-a", Namespace: "default", Status: "running", Metadata: map[string]string{
					"uid": "vm-a", "disk": "24Gi", "hostname": "vm-a", "ipAddress": "10.244.0.18",
				}},
				{Type: "datasource", Name: "ubuntu", Status: "ready", Metadata: map[string]string{"uid": "img-a"}},
			},
		},
	})

	service.runOnce(context.Background())

	updated, err := repo.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask() error = %v", err)
	}
	if updated.Status != TaskStatusSucceeded {
		t.Fatalf("task status = %q, want %q", updated.Status, TaskStatusSucceeded)
	}
	if len(repo.vms) != 1 || len(repo.images) != 1 {
		t.Fatalf("synced assets vms=%d images=%d, want 1 and 1", len(repo.vms), len(repo.images))
	}
	for _, vm := range repo.vms {
		if vm.Config["diskGiB"] != 24 || vm.Config["hostname"] != "vm-a" || len(vm.IPAddresses) != 1 || vm.IPAddresses[0] != "10.244.0.18" {
			t.Fatalf("synced VM = %#v", vm)
		}
	}
	if !ops.has("virtualization.worker.asset_sync") {
		t.Fatalf("operation log missing worker asset sync entry: %#v", ops.entries)
	}
}

func TestMutationEvidenceRecordsAuditAndDeniedOperation(t *testing.T) {
	repo := newMemoryRepo()
	operations := &captureOperations{}
	audit := &captureAudit{}
	service := MustNew(testDependencies(repo), nil, appaccess.NewPermissionResolver(testRoleReader{}), operations, Options{Audit: audit})

	service.recordOperation(context.Background(), testPrincipal(), "virtualization.test", "vm-1", "vm-1", "success", "test success", nil)
	deniedPrincipal := domainidentity.Principal{UserID: "viewer", Roles: []string{"viewer"}}
	if _, err := service.CreateVM(context.Background(), deniedPrincipal, CreateVMInput{ConnectionID: "conn-1", Name: "vm-1"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("CreateVM() error = %v, want access denied", err)
	}
	if len(operations.entries) != 2 || operations.entries[0].Result != "success" || operations.entries[1].Result != "deny" {
		t.Fatalf("operation evidence = %#v", operations.entries)
	}
	if len(audit.entries) != 2 || audit.entries[0].Result != "success" || audit.entries[1].Result != "deny" || audit.entries[1].Metadata["errorCode"] != "access_denied" {
		t.Fatalf("audit evidence = %#v", audit.entries)
	}
}

func TestWorkerVMDeleteMarksLinkedDockerHostUnavailable(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider: ProviderPVE,
		Name:     "pve",
		Enabled:  true,
		Config:   map[string]any{},
	})
	vm := domainvirtualization.VM{
		ID:           "vm-1",
		Provider:     ProviderPVE,
		ConnectionID: conn.ID,
		ExternalID:   "109",
		Name:         "docker-dev",
		Status:       "running",
		PowerState:   "running",
	}
	repo.vms[vm.ID] = vm
	repo.dockerHosts["host-1"] = memoryDockerHost{
		Status:    "docker_ready",
		Endpoint:  "http://10.0.0.9:18080",
		AgentID:   "agent-1",
		IPAddress: "10.0.0.9",
		VMID:      vm.ID,
		VMName:    vm.Name,
		Config:    map[string]any{"hostProvisionStatus": "docker_ready"},
	}
	repo.dockerOperations["op-1"] = memoryDockerOperation{
		HostID:        "host-1",
		OperationKind: "host_provision",
		Status:        TaskStatusRunning,
		Result:        map[string]any{"hostProvisionStage": "vm_created"},
	}
	task, err := repo.CreateTask(context.Background(), domainvirtualization.Task{
		Provider:     conn.Provider,
		ConnectionID: conn.ID,
		VMID:         vm.ID,
		TaskKind:     TaskKindVMAction,
		Status:       TaskStatusQueued,
		Payload:      map[string]any{"action": "delete"},
	})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	service.runOnce(context.Background())

	updatedTask, err := repo.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask() error = %v", err)
	}
	if updatedTask.Status != TaskStatusSucceeded {
		t.Fatalf("task status = %q, want %q", updatedTask.Status, TaskStatusSucceeded)
	}
	updatedVM, err := repo.GetVM(context.Background(), vm.ID)
	if err != nil {
		t.Fatalf("GetVM() error = %v", err)
	}
	if updatedVM.Status != "deleted" {
		t.Fatalf("vm status = %q, want deleted", updatedVM.Status)
	}
	if updatedVM.PowerState != "deleted" {
		t.Fatalf("vm power state = %q, want deleted", updatedVM.PowerState)
	}
	host := repo.dockerHosts["host-1"]
	if host.Status != "unavailable" || host.Endpoint != "" || host.AgentID != "" || host.IPAddress != "" || host.VMID != "" || host.VMName != "" {
		t.Fatalf("docker host after delete = %#v", host)
	}
	if host.Config["hostProvisionStatus"] != "vm_deleted" || host.Config["hostProvisionStage"] != "vm_deleted" || host.Config["vmDeletedAt"] == "" {
		t.Fatalf("docker host config after delete = %#v", host.Config)
	}
	operation := repo.dockerOperations["op-1"]
	if operation.Status != TaskStatusCanceled || operation.Result["hostProvisionStatus"] != "vm_deleted" || operation.Result["hostProvisionStage"] != "vm_deleted" {
		t.Fatalf("docker operation after delete = %#v", operation)
	}
}

func TestWorkerAssetSyncPersistsKubeVirtProvisioningAssetsAndVMIIP(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider: ProviderKubeVirt,
		Name:     "kv",
		Enabled:  true,
		Config:   map[string]any{},
	})
	task, err := repo.CreateTask(context.Background(), domainvirtualization.Task{
		Provider:     conn.Provider,
		ConnectionID: conn.ID,
		TaskKind:     TaskKindAssetSync,
		Status:       TaskStatusQueued,
	})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	service := newTestService(repo, &captureOperations{}, fakeAdapter{
		syncResult: infravirtualization.AssetSyncResult{
			Health: infravirtualization.AssetHealth{Status: "healthy"},
			Assets: []infravirtualization.Asset{
				{Type: "virtualmachineinstance", Name: "vm-a", Namespace: "apps", Status: "Running", Metadata: map[string]string{"uid": "vm-uid", "ipAddress": "10.1.2.3", "ipAddresses": "10.1.2.3,10.1.2.4"}},
				{Type: "datavolume", Name: "vm-a-rootdisk", Namespace: "apps", Status: "ImportInProgress", Metadata: map[string]string{"uid": "dv-uid", "phase": "ImportInProgress", "progress": "45.0%"}},
				{Type: "persistentvolumeclaim", Name: "vm-a-rootdisk", Namespace: "apps", Status: "Bound", Metadata: map[string]string{"uid": "pvc-uid", "phase": "Bound"}},
				{Type: "networkattachmentdefinition", Name: "docker-net", Namespace: "apps", Status: "active", Metadata: map[string]string{"uid": "nad-uid", "networkAttachmentDefinition": "apps/docker-net"}},
			},
		},
	})

	service.runOnce(context.Background())

	updated, err := repo.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask() error = %v", err)
	}
	if updated.Status != TaskStatusSucceeded {
		t.Fatalf("task status = %q, want %q", updated.Status, TaskStatusSucceeded)
	}
	if len(repo.vms) != 1 {
		t.Fatalf("synced vms = %d, want 1", len(repo.vms))
	}
	for _, vm := range repo.vms {
		if len(vm.IPAddresses) != 2 || vm.IPAddresses[0] != "10.1.2.3" || vm.IPAddresses[1] != "10.1.2.4" {
			t.Fatalf("vm IPAddresses = %#v", vm.IPAddresses)
		}
	}
	if len(repo.images) != 3 {
		t.Fatalf("synced provisioning/capability images = %d, want 3", len(repo.images))
	}
}

func TestMapNotFoundPreservesAppNotFoundSentinel(t *testing.T) {
	input := apperrors.ErrNotFound
	got := mapNotFound(input)
	if !errors.Is(got, apperrors.ErrNotFound) {
		t.Fatalf("mapNotFound() = %v, want apperrors.ErrNotFound sentinel", got)
	}
	if got != input {
		t.Fatalf("mapNotFound should preserve structured not found errors, got %v", got)
	}
}

func TestMapNotFoundDoesNotInterpretAdapterErrors(t *testing.T) {
	input := errors.New("adapter-specific record not found")
	if got := mapNotFound(input); got != input {
		t.Fatalf("mapNotFound() = %v, want original adapter error", got)
	}
}

func TestNewRejectsMissingDependencies(t *testing.T) {
	service, err := New(Dependencies{}, nil, testPermissions(), nil, Options{})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("New() error = %v, want invalid argument", err)
	}
	if service != nil {
		t.Fatalf("New() service = %#v, want nil", service)
	}
}

func TestNewRejectsTypedNilDependency(t *testing.T) {
	var repo *memoryRepo
	deps := testDependencies(newMemoryRepo())
	deps.Connections = repo
	service, err := New(deps, nil, testPermissions(), nil, Options{})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("New() error = %v, want invalid argument", err)
	}
	if service != nil {
		t.Fatalf("New() service = %#v, want nil", service)
	}
}

func TestCreateConnectionEncryptsAndSanitizesCredential(t *testing.T) {
	repo := newMemoryRepo()
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	item, err := service.CreateConnection(context.Background(), testPrincipal(), ConnectionInput{
		Provider: ProviderPVE,
		Name:     "pve",
		Endpoint: "https://pve.example",
		Credential: map[string]any{
			"tokenID":     "root@pam!api",
			"tokenSecret": "secret",
		},
	})
	if err != nil {
		t.Fatalf("CreateConnection() error = %v", err)
	}
	if !item.CredentialConfigured {
		t.Fatalf("CredentialConfigured = false, want true")
	}
	if len(item.EncryptedCredential) != 0 {
		t.Fatalf("response contains encrypted credential: %#v", item.EncryptedCredential)
	}
	stored, err := repo.GetConnection(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("GetConnection() error = %v", err)
	}
	if stored.EncryptedCredential["ciphertext"] == "" {
		t.Fatalf("stored credential missing ciphertext")
	}
}

func TestSanitizeConnectionIsIdempotentForCredentialConfigured(t *testing.T) {
	item := domainvirtualization.Connection{
		Provider:             ProviderPVE,
		CredentialConfigured: true,
	}
	once := sanitizeConnection(item)
	twice := sanitizeConnection(once)
	if !twice.CredentialConfigured {
		t.Fatalf("CredentialConfigured = false after second sanitize, want true")
	}
}

func TestCreatePVECredentialRequiresEncryptionKey(t *testing.T) {
	repo := newMemoryRepo()
	service := MustNew(testDependencies(repo), map[string]Adapter{ProviderPVE: fakeAdapter{}}, testPermissions(), nil, Options{})

	_, err := service.CreateConnection(context.Background(), testPrincipal(), ConnectionInput{
		Provider:   ProviderPVE,
		Name:       "pve",
		Credential: map[string]any{"tokenSecret": "secret"},
	})
	if err == nil {
		t.Fatalf("CreateConnection() error = nil, want invalid credential key error")
	}
	if len(repo.connections) != 0 {
		t.Fatalf("connection stored despite credential encryption failure")
	}
}

func TestConnectionHealthAlwaysProbesWithoutCreatingTasks(t *testing.T) {
	repo := newMemoryRepo()
	repo.connections["connection-1"] = domainvirtualization.Connection{ID: "connection-1", Provider: ProviderPVE, Name: "PVE", Enabled: true}
	repo.tasks["historical-check"] = domainvirtualization.Task{ID: "historical-check", TaskKind: TaskKindConnectionTest, Status: TaskStatusSucceeded}
	adapter := &countingAdapter{}
	operations := &captureOperations{}
	service := newTestService(repo, operations, adapter)
	for range 2 {
		if _, err := service.TestConnection(context.Background(), testPrincipal(), "connection-1"); err != nil {
			t.Fatal(err)
		}
	}
	if adapter.testCalls != 2 || len(repo.tasks) != 1 || repo.tasks["historical-check"].ID == "" || len(repo.logs) != 0 {
		t.Fatalf("provider calls=%d tasks=%v logs=%v", adapter.testCalls, repo.tasks, repo.logs)
	}
	if len(operations.entries) != 2 || !operations.has("virtualization.connection.test") {
		t.Fatalf("missing operation history: %v", operations.entries)
	}
}

func TestCreateKubeVirtConnectionEncryptsPrometheusTokenAndSanitizesConfig(t *testing.T) {
	repo := newMemoryRepo()
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	item, err := service.CreateConnection(context.Background(), testPrincipal(), ConnectionInput{
		Provider:            ProviderKubeVirt,
		Name:                "kv",
		KubernetesClusterID: "cluster-a",
		Config: map[string]any{
			"prometheusUrl":         "https://prometheus.example",
			"prometheusBearerToken": "secret-token",
		},
	})
	if err != nil {
		t.Fatalf("CreateConnection() error = %v", err)
	}
	if !item.CredentialConfigured {
		t.Fatalf("CredentialConfigured = false, want true")
	}
	if stringValue(item.Config, "prometheusBearerToken") != "" {
		t.Fatalf("sanitized response leaked token: %#v", item.Config)
	}
	if item.Config["prometheusBearerTokenConfigured"] != true {
		t.Fatalf("token configured flag = %#v", item.Config)
	}
	stored, err := repo.GetConnection(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("GetConnection() error = %v", err)
	}
	if stored.Config["prometheusBearerToken"] != nil {
		t.Fatalf("stored config leaked token: %#v", stored.Config)
	}
	if stored.EncryptedCredential["ciphertext"] == "" {
		t.Fatalf("stored credential missing ciphertext")
	}
	adapterConn, err := service.adapterConnection(context.Background(), stored)
	if err != nil {
		t.Fatalf("adapterConnection() error = %v", err)
	}
	if adapterConn.Credential["prometheusBearerToken"] != "secret-token" {
		t.Fatalf("adapter credential = %#v, want prometheus token", adapterConn.Credential)
	}
}

func TestAdapterConnectionPropagatesCredentialCancellation(t *testing.T) {
	service := MustNew(testDependencies(newMemoryRepo()), map[string]Adapter{}, testPermissions(), nil, Options{
		CredentialProvider: canceledCredentialProvider{},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := service.adapterConnection(ctx, domainvirtualization.Connection{
		Provider: ProviderPVE,
		Config:   map[string]any{"credentialSecretRef": "secret://pve/root"},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("adapterConnection() error = %v, want context.Canceled", err)
	}
}

func TestNewServiceNormalizesWorkerRuntimeOptions(t *testing.T) {
	repo := newMemoryRepo()
	defaultService := MustNew(testDependencies(repo), map[string]Adapter{ProviderPVE: fakeAdapter{}}, testPermissions(), nil, Options{})
	if defaultService.workerInterval != 2*time.Second || defaultService.syncConcurrency != 1 {
		t.Fatalf("default worker options interval=%s concurrency=%d", defaultService.workerInterval, defaultService.syncConcurrency)
	}

	customService := MustNew(testDependencies(repo), map[string]Adapter{ProviderPVE: fakeAdapter{}}, testPermissions(), nil, Options{
		WorkerInterval:  5 * time.Second,
		SyncConcurrency: 3,
	})
	if customService.workerInterval != 5*time.Second || customService.syncConcurrency != 3 {
		t.Fatalf("custom worker options interval=%s concurrency=%d", customService.workerInterval, customService.syncConcurrency)
	}
}

func TestSyncAllEnqueuesEnabledConnections(t *testing.T) {
	repo := newMemoryRepo()
	repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "enabled-a", Enabled: true})
	repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "disabled", Enabled: false})
	repo.addConnection(domainvirtualization.Connection{Provider: ProviderPVE, Name: "enabled-b", Enabled: true})
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	task, err := service.SyncAll(context.Background(), testPrincipal())
	if err != nil {
		t.Fatalf("SyncAll() error = %v", err)
	}
	if task.TaskKind != TaskKindAssetSync {
		t.Fatalf("first task kind = %q, want %q", task.TaskKind, TaskKindAssetSync)
	}
	if len(repo.tasks) != 2 {
		t.Fatalf("tasks = %d, want 2 enabled connection sync tasks", len(repo.tasks))
	}
}

func TestUpdateConnectionPreservesHealth(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider:  ProviderKubeVirt,
		Name:      "kv",
		Enabled:   true,
		VerifyTLS: true,
		Health:    map[string]any{"status": "healthy", "message": "ok"},
		Config:    map[string]any{"region": "cn"},
	})
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	updated, err := service.UpdateConnection(context.Background(), testPrincipal(), conn.ID, ConnectionInput{
		Provider: ProviderKubeVirt,
		Name:     "kv-new",
	})
	if err != nil {
		t.Fatalf("UpdateConnection() error = %v", err)
	}
	if updated.Health["status"] != "healthy" {
		t.Fatalf("health status = %#v, want preserved healthy", updated.Health)
	}
}

func TestGetConnectionDeleteDependenciesSummarizesLinkedResources(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider: ProviderPVE,
		Name:     "pve-a",
		Endpoint: "https://pve.example:8006",
		Enabled:  true,
	})
	repo.vms["vm-1"] = domainvirtualization.VM{ID: "vm-1", Provider: ProviderPVE, ConnectionID: conn.ID, ExternalID: "101", Name: "build-vm", Status: "running", NodeName: "pve-a"}
	repo.images["image-1"] = domainvirtualization.Image{ID: "image-1", Provider: ProviderPVE, ConnectionID: conn.ID, ExternalID: "local:iso/demo.iso", Name: "demo.iso", Status: "active", Config: map[string]any{"assetKind": "iso"}}
	repo.flavors["flavor-1"] = domainvirtualization.Flavor{ID: "flavor-1", Provider: ProviderPVE, ConnectionID: conn.ID, ExternalID: "small", Name: "small", Status: "active"}
	repo.tasks["task-1"] = domainvirtualization.Task{ID: "task-1", Provider: ProviderPVE, ConnectionID: conn.ID, VMID: "vm-1", TaskKind: TaskKindVMCreate, Status: TaskStatusSucceeded}
	repo.tasks["task-2"] = domainvirtualization.Task{ID: "task-2", Provider: ProviderPVE, ConnectionID: conn.ID, TaskKind: TaskKindAssetSync, Status: TaskStatusRunning}
	repo.dockerHostCounts[conn.ID] = 2
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	deps, err := service.GetConnectionDeleteDependencies(context.Background(), testPrincipal(), conn.ID)
	if err != nil {
		t.Fatalf("GetConnectionDeleteDependencies() error = %v", err)
	}
	if deps.Connection.EncryptedCredential != nil {
		t.Fatalf("connection credential was not sanitized: %#v", deps.Connection.EncryptedCredential)
	}
	if deps.VMCount != 1 || deps.ImageCount != 1 || deps.FlavorCount != 1 || deps.TaskCount != 2 || deps.PendingTaskCount != 1 || deps.DockerHostCount != 2 {
		t.Fatalf("deps counts = %#v", deps)
	}
	if !deps.ForceRequired || !deps.Blocking || !slices.Contains(deps.BlockingReasons, "docker_hosts") || !slices.Contains(deps.BlockingReasons, "pending_tasks") {
		t.Fatalf("deps blocking metadata = %#v", deps)
	}
	if len(deps.VMSamples) != 1 || deps.VMSamples[0].ExternalID != "101" {
		t.Fatalf("vm samples = %#v", deps.VMSamples)
	}
}

func TestOperationReadsAreScopedByTaskKindPermission(t *testing.T) {
	repo := newMemoryRepo()
	now := time.Now().UTC()
	repo.tasks["sync-task"] = domainvirtualization.Task{ID: "sync-task", TaskKind: TaskKindAssetSync, Status: TaskStatusRunning, CreatedAt: now}
	repo.tasks["vm-task"] = domainvirtualization.Task{ID: "vm-task", TaskKind: TaskKindVMAction, Status: TaskStatusSucceeded, CreatedAt: now.Add(-time.Second)}
	repo.logs["sync-task"] = []domainvirtualization.TaskLog{{ID: "sync-log", TaskID: "sync-task", Message: "sync"}}
	repo.logs["vm-task"] = []domainvirtualization.TaskLog{{ID: "vm-log", TaskID: "vm-task", Message: "vm"}}

	tests := []struct {
		name       string
		permission string
		visibleID  string
		hiddenID   string
	}{
		{name: "sync viewer", permission: appaccess.PermVirtualizationSyncView, visibleID: "sync-task", hiddenID: "vm-task"},
		{name: "operation viewer", permission: appaccess.PermVirtualizationOperationsView, visibleID: "vm-task", hiddenID: "sync-task"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			principal := domainidentity.Principal{UserID: test.name, Roles: []string{test.name}}
			permissions := appaccess.NewPermissionResolver(testRoleReader{matrix: map[string][]string{test.name: {test.permission}}})
			service := MustNew(testDependencies(repo), map[string]Adapter{ProviderKubeVirt: fakeAdapter{}, ProviderPVE: fakeAdapter{}}, permissions, &captureOperations{}, Options{CredentialEncryptionKey: "test-secret", ExecutionPrincipals: testExecutionPrincipals{}})

			items, err := service.ListOperations(context.Background(), principal, domainvirtualization.TaskFilter{})
			if err != nil || len(items) != 1 || items[0].ID != test.visibleID {
				t.Fatalf("ListOperations() = %#v, %v; want only %s", items, err, test.visibleID)
			}
			page, err := service.ListOperationsPage(context.Background(), principal, domainvirtualization.TaskFilter{Page: 1, PageSize: 15})
			if err != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != test.visibleID {
				t.Fatalf("ListOperationsPage() = %#v, %v; want only %s", page, err, test.visibleID)
			}
			if _, err := service.GetOperation(context.Background(), principal, test.visibleID); err != nil {
				t.Fatalf("GetOperation(%s) error = %v", test.visibleID, err)
			}
			if _, err := service.GetOperation(context.Background(), principal, test.hiddenID); !errors.Is(err, apperrors.ErrAccessDenied) {
				t.Fatalf("GetOperation(%s) error = %v, want access denied", test.hiddenID, err)
			}
			logs, err := service.ListOperationLogs(context.Background(), principal, test.visibleID, 20)
			if err != nil || len(logs) != 1 {
				t.Fatalf("ListOperationLogs(%s) = %#v, %v", test.visibleID, logs, err)
			}
			if _, err := service.ListOperationLogs(context.Background(), principal, test.hiddenID, 20); !errors.Is(err, apperrors.ErrAccessDenied) {
				t.Fatalf("ListOperationLogs(%s) error = %v, want access denied", test.hiddenID, err)
			}
		})
	}
}

func TestDeleteConnectionBlocksDependenciesWithoutForce(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderPVE, Name: "pve-a", Enabled: true})
	repo.vms["vm-1"] = domainvirtualization.VM{ID: "vm-1", Provider: ProviderPVE, ConnectionID: conn.ID, Name: "build-vm"}
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	err := service.DeleteConnection(context.Background(), testPrincipal(), conn.ID, DeleteConnectionOptions{})
	if err == nil {
		t.Fatal("DeleteConnection() error = nil, want dependency block")
	}
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("DeleteConnection() error = %v, want invalid argument", err)
	}
	if _, getErr := repo.GetConnection(context.Background(), conn.ID); getErr != nil {
		t.Fatalf("connection was deleted despite dependency block: %v", getErr)
	}
}

func TestDeleteConnectionForceSnapshotsHistoricalTasks(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider:         ProviderPVE,
		Name:             "pve-a",
		Endpoint:         "https://pve.example:8006",
		DefaultNamespace: "prod",
		Enabled:          true,
		VerifyTLS:        true,
		Config:           map[string]any{"defaultNode": "pve-a"},
	})
	repo.dockerHosts["host-1"] = memoryDockerHost{
		Status:       "docker_ready",
		Endpoint:     "http://10.0.0.12:18080",
		AgentID:      "agent-1",
		IPAddress:    "10.0.0.12",
		ConnectionID: conn.ID,
		VMID:         "vm-1",
		VMName:       "build-vm",
		Config:       map[string]any{"hostProvisionStatus": "docker_ready"},
	}
	repo.dockerOperations["op-1"] = memoryDockerOperation{
		HostID:        "host-1",
		OperationKind: "host_provision",
		Status:        TaskStatusRunning,
		Result:        map[string]any{"hostProvisionStage": "vm_created"},
	}
	repo.vms["vm-1"] = domainvirtualization.VM{
		ID:           "vm-1",
		Provider:     ProviderPVE,
		ConnectionID: conn.ID,
		ExternalID:   "101",
		Name:         "build-vm",
		Status:       "running",
		PowerState:   "running",
		NodeName:     "pve-a",
		IPAddresses:  []string{"10.0.0.12"},
		Raw:          map[string]any{"vmid": "101"},
	}
	repo.tasks["task-1"] = domainvirtualization.Task{
		ID:                "task-1",
		Provider:          ProviderPVE,
		ConnectionID:      conn.ID,
		VMID:              "vm-1",
		TaskKind:          TaskKindVMCreate,
		Status:            TaskStatusSucceeded,
		ClaimedByWorkerID: "worker-1",
		AttemptCount:      1,
		Result:            map[string]any{"existing": "kept"},
	}
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	if err := service.DeleteConnection(context.Background(), testPrincipal(), conn.ID, DeleteConnectionOptions{Force: true}); err != nil {
		t.Fatalf("DeleteConnection(force) error = %v", err)
	}
	assertDeletedConnectionSnapshots(t, repo, conn.ID)
}

func assertDeletedConnectionSnapshots(t *testing.T, repo *memoryRepo, connectionID string) {
	t.Helper()
	if _, err := repo.GetConnection(context.Background(), connectionID); err == nil {
		t.Fatal("connection still exists after force delete")
	}
	task := repo.tasks["task-1"]
	expectVirtualization(t, task.ConnectionID == "", "task connection key = %q", task.ConnectionID)
	expectVirtualization(t, task.VMID == "", "task VM key = %q", task.VMID)
	connectionSnapshot, ok := task.Result["connectionSnapshot"].(map[string]any)
	expectVirtualization(t, ok, "connection snapshot = %#v", task.Result["connectionSnapshot"])
	expectVirtualization(t, connectionSnapshot["endpoint"] == "https://pve.example:8006", "connection snapshot = %#v", connectionSnapshot)
	expectVirtualization(t, connectionSnapshot["name"] == "pve-a", "connection snapshot = %#v", connectionSnapshot)
	vmSnapshot, ok := task.Result["vmSnapshot"].(map[string]any)
	expectVirtualization(t, ok, "vm snapshot = %#v", task.Result["vmSnapshot"])
	expectVirtualization(t, vmSnapshot["externalId"] == "101", "vm snapshot = %#v", vmSnapshot)
	expectVirtualization(t, vmSnapshot["nodeName"] == "pve-a", "vm snapshot = %#v", vmSnapshot)
	expectVirtualization(t, task.Result["existing"] == "kept", "task result metadata = %#v", task.Result)
	expectVirtualization(t, task.Result["connectionDeletedBy"] == testPrincipal().UserID, "task result metadata = %#v", task.Result)
	expectVirtualization(t, task.ClaimedByWorkerID == "worker-1", "task worker changed: %#v", task)
	expectVirtualization(t, task.AttemptCount == 1, "task attempt changed: %#v", task)
	host := repo.dockerHosts["host-1"]
	expectVirtualization(t, host.Status == "unavailable", "docker host after connection delete = %#v", host)
	expectVirtualization(t, host.Endpoint == "", "docker host endpoint remains: %#v", host)
	expectVirtualization(t, host.AgentID == "", "docker host agent remains: %#v", host)
	expectVirtualization(t, host.IPAddress == "", "docker host IP remains: %#v", host)
	expectVirtualization(t, host.ConnectionID == "", "docker host connection remains: %#v", host)
	expectVirtualization(t, host.VMID == "", "docker host VM remains: %#v", host)
	expectVirtualization(t, host.VMName == "", "docker host VM name remains: %#v", host)
	expectVirtualization(t, host.Config["hostProvisionStatus"] == "connection_deleted", "docker host config = %#v", host.Config)
	expectVirtualization(t, host.Config["hostProvisionStage"] == "connection_deleted", "docker host config = %#v", host.Config)
	expectVirtualization(t, host.Config["connectionDeletedAt"] != "", "docker host config = %#v", host.Config)
	op := repo.dockerOperations["op-1"]
	expectVirtualization(t, op.Status == TaskStatusCanceled, "docker operation = %#v", op)
	expectVirtualization(t, op.Result["hostProvisionStatus"] == "connection_deleted", "docker operation = %#v", op)
	expectVirtualization(t, op.Result["hostProvisionStage"] == "connection_deleted", "docker operation = %#v", op)
	expectVirtualization(t, op.Result["connectionDeletedAt"] != "", "docker operation = %#v", op)
}

func expectVirtualization(t *testing.T, condition bool, format string, args ...any) {
	t.Helper()
	if !condition {
		t.Fatalf(format, args...)
	}
}

func TestDeleteConnectionForceBlocksPendingTasks(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderPVE, Name: "pve-a", Enabled: true})
	repo.tasks["task-1"] = domainvirtualization.Task{ID: "task-1", Provider: ProviderPVE, ConnectionID: conn.ID, TaskKind: TaskKindVMCreate, Status: TaskStatusQueued}
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	err := service.DeleteConnection(context.Background(), testPrincipal(), conn.ID, DeleteConnectionOptions{Force: true})
	if err == nil {
		t.Fatal("DeleteConnection(force) error = nil, want pending task block")
	}
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("DeleteConnection(force) error = %v, want invalid argument", err)
	}
	if _, getErr := repo.GetConnection(context.Background(), conn.ID); getErr != nil {
		t.Fatalf("connection was deleted despite pending task: %v", getErr)
	}
}

func TestWorkerAssetSyncPersistsConnectionHealthAndMarksStale(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider: ProviderKubeVirt,
		Name:     "kv",
		Enabled:  true,
		Config:   map[string]any{},
		Health:   map[string]any{"status": "unknown"},
	})
	oldTime := time.Now().Add(-time.Hour)
	repo.vms["stale-vm"] = domainvirtualization.VM{
		ID:           "stale-vm",
		Provider:     conn.Provider,
		ConnectionID: conn.ID,
		ExternalID:   "old",
		Name:         "old",
		Status:       "running",
		LastSeenAt:   &oldTime,
	}
	_, err := repo.CreateTask(context.Background(), domainvirtualization.Task{
		Provider:     conn.Provider,
		ConnectionID: conn.ID,
		TaskKind:     TaskKindAssetSync,
		Status:       TaskStatusQueued,
	})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	service := newTestService(repo, &captureOperations{}, fakeAdapter{
		syncResult: infravirtualization.AssetSyncResult{
			Health: infravirtualization.AssetHealth{Status: "healthy", Message: "ok"},
			Assets: []infravirtualization.Asset{
				{Type: "virtualmachine", Name: "vm-a", Namespace: "default", Status: "running", Metadata: map[string]string{"uid": "vm-a"}},
			},
		},
	})

	service.runOnce(context.Background())

	updatedConn, err := repo.GetConnection(context.Background(), conn.ID)
	if err != nil {
		t.Fatalf("GetConnection() error = %v", err)
	}
	if updatedConn.Health["status"] != "healthy" || updatedConn.LastSyncedAt == nil {
		t.Fatalf("connection health/sync not updated: %#v synced=%v", updatedConn.Health, updatedConn.LastSyncedAt)
	}
	if repo.vms["stale-vm"].Status != "stale" {
		t.Fatalf("stale vm status = %q, want stale", repo.vms["stale-vm"].Status)
	}
}

func TestConnectionCheckHistoryCannotBeRetried(t *testing.T) {
	for _, status := range []string{TaskStatusFailed, TaskStatusCanceled, TaskStatusTimeout} {
		t.Run(status, func(t *testing.T) {
			repo := newMemoryRepo()
			service := newTestService(repo, &captureOperations{}, fakeAdapter{})
			task, err := repo.CreateTask(context.Background(), domainvirtualization.Task{
				Provider: ProviderPVE, TaskKind: TaskKindConnectionTest, Status: status,
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.RetryOperation(context.Background(), testPrincipal(), task.ID); !errors.Is(err, apperrors.ErrInvalidArgument) {
				t.Fatalf("retry error = %v, want invalid argument", err)
			}
			history, err := service.GetOperation(context.Background(), testPrincipal(), task.ID)
			if err != nil || history.Status != status || history.OperationState.Retryable || history.OperationState.RecommendedNextAction != "inspect_result" {
				t.Fatalf("history = %#v, err = %v", history, err)
			}
			if len(repo.tasks) != 1 || len(repo.logs[task.ID]) != 0 {
				t.Fatalf("retry changed history or wrote logs: tasks=%d logs=%d", len(repo.tasks), len(repo.logs[task.ID]))
			}
		})
	}
}

func TestCancelAndRetryOperation(t *testing.T) {
	repo := newMemoryRepo()
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})
	task, err := repo.CreateTask(context.Background(), domainvirtualization.Task{
		Provider:       ProviderKubeVirt,
		TaskKind:       TaskKindAssetSync,
		Status:         TaskStatusQueued,
		MaxRetries:     1,
		TimeoutSeconds: 1800,
	})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	canceled, err := service.CancelOperation(context.Background(), testPrincipal(), task.ID)
	if err != nil {
		t.Fatalf("CancelOperation() error = %v", err)
	}
	if canceled.Status != TaskStatusCanceled {
		t.Fatalf("canceled status = %q", canceled.Status)
	}
	if canceled.OperationState == nil || !canceled.OperationState.Terminal || !canceled.OperationState.Retryable {
		t.Fatalf("canceled operation state = %#v", canceled.OperationState)
	}
	if repo.tasks[task.ID].OperationState != nil {
		t.Fatalf("stored task should not keep derived operation state: %#v", repo.tasks[task.ID].OperationState)
	}
	retried, err := service.RetryOperation(context.Background(), testPrincipal(), task.ID)
	if err != nil {
		t.Fatalf("RetryOperation() error = %v", err)
	}
	if retried.Status != TaskStatusQueued || retried.StartedAt != nil || retried.FinishedAt != nil {
		t.Fatalf("retry did not reset task: %#v", retried)
	}
	if retried.OperationState == nil || retried.OperationState.Phase != "pending" || !retried.OperationState.Cancelable {
		t.Fatalf("retried operation state = %#v", retried.OperationState)
	}
}

func TestCancelOperationIdempotencyAndReason(t *testing.T) {
	repo := newMemoryRepo()
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})
	task, err := repo.CreateTask(context.Background(), domainvirtualization.Task{
		Provider: ProviderKubeVirt, TaskKind: TaskKindAssetSync, Status: TaskStatusQueued,
		Payload: map[string]any{}, MaxRetries: 1, TimeoutSeconds: 1800,
	})
	if err != nil {
		t.Fatal(err)
	}
	input := OperationMutationInput{IdempotencyKey: "cancel-request-1", Reason: "maintenance"}
	first, err := service.CancelOperationIdempotent(context.Background(), testPrincipal(), task.ID, input)
	if err != nil || first.Result["cancelReason"] != "maintenance" {
		t.Fatalf("first cancel = %#v, err=%v", first, err)
	}
	second, err := service.CancelOperationIdempotent(context.Background(), testPrincipal(), task.ID, input)
	if err != nil || second.Status != TaskStatusCanceled {
		t.Fatalf("replayed cancel = %#v, err=%v", second, err)
	}
	_, err = service.CancelOperationIdempotent(context.Background(), testPrincipal(), task.ID, OperationMutationInput{IdempotencyKey: "cancel-request-1", Reason: "different"})
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("conflicting cancel error = %v", err)
	}
}

func TestListAndGetOperationsAttachOperationState(t *testing.T) {
	repo := newMemoryRepo()
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})
	finishedAt := time.Date(2026, 6, 12, 9, 0, 0, 0, time.UTC)
	task, err := repo.CreateTask(context.Background(), domainvirtualization.Task{
		Provider:       ProviderPVE,
		ConnectionID:   "conn-1",
		TaskKind:       TaskKindVMAction,
		Status:         TaskStatusFailed,
		TimeoutSeconds: 300,
		Result:         map[string]any{"error": "pve action failed"},
		FinishedAt:     &finishedAt,
		CreatedAt:      finishedAt.Add(-time.Minute),
		UpdatedAt:      finishedAt,
	})
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}

	items, err := service.ListOperations(context.Background(), testPrincipal(), domainvirtualization.TaskFilter{})
	if err != nil {
		t.Fatalf("ListOperations() error = %v", err)
	}
	if len(items) != 1 || items[0].OperationState == nil || items[0].OperationState.Phase != "failed" || !items[0].OperationState.Retryable {
		t.Fatalf("listed task missing operation state: %#v", items)
	}

	got, err := service.GetOperation(context.Background(), testPrincipal(), task.ID)
	if err != nil {
		t.Fatalf("GetOperation() error = %v", err)
	}
	if got.OperationState == nil || got.OperationState.FailureMessage != "pve action failed" {
		t.Fatalf("got task missing failure state: %#v", got.OperationState)
	}
	if repo.tasks[task.ID].OperationState != nil {
		t.Fatalf("stored task should not keep derived operation state: %#v", repo.tasks[task.ID].OperationState)
	}
}

func TestCreateVMUsesFlavorAndImageSelection(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider: ProviderKubeVirt,
		Name:     "kv",
		Enabled:  true,
		Config:   map[string]any{},
	})
	flavor := domainvirtualization.Flavor{
		ID:           "flavor-1",
		Provider:     ProviderKubeVirt,
		ConnectionID: "",
		ExternalID:   "standard-2c4g",
		Name:         "standard-2c4g",
		Status:       "active",
		CPUCores:     2,
		MemoryMB:     4096,
		DiskGB:       40,
	}
	repo.flavors[flavor.ID] = flavor
	image := domainvirtualization.Image{
		ID:           "image-1",
		Provider:     ProviderKubeVirt,
		ConnectionID: conn.ID,
		ExternalID:   "default/ubuntu",
		Name:         "ubuntu",
		Status:       "active",
		Config:       map[string]any{"sourceRef": "provider/ubuntu"},
	}
	repo.images[image.ID] = image
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	task, err := service.CreateVM(context.Background(), testPrincipal(), CreateVMInput{
		ConnectionID:     conn.ID,
		Name:             "vm-a",
		FlavorID:         flavor.ID,
		BootImageID:      image.ID,
		SourceID:         image.ID,
		StartAfterCreate: true,
	})
	if err != nil {
		t.Fatalf("CreateVM() error = %v", err)
	}
	if task.Payload["flavorId"] != flavor.ID || task.Payload["imageId"] != image.ID {
		t.Fatalf("task payload missing flavor/image: %#v", task.Payload)
	}
	if task.Payload["sourceId"] != image.Config["sourceRef"] {
		t.Fatalf("task payload sourceId = %#v, want provider source ref %q", task.Payload["sourceId"], image.Config["sourceRef"])
	}
	if task.Payload["cpu"] != flavor.CPUCores || task.Payload["memoryMiB"] != flavor.MemoryMB || task.Payload["diskGiB"] != flavor.DiskGB {
		t.Fatalf("task payload did not inherit flavor resources: %#v", task.Payload)
	}
}

func TestPlanVMCreateRejectsKubeVirtDataSourceWithoutDiskSize(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider: ProviderKubeVirt,
		Name:     "kv",
		Enabled:  true,
	})
	image := domainvirtualization.Image{
		ID:           "image-1",
		Provider:     ProviderKubeVirt,
		ConnectionID: conn.ID,
		ExternalID:   "cirros-ds",
		Name:         "cirros",
		Status:       "active",
		Config:       map[string]any{"sourceKind": "datasource", "sourceRef": "cirros-ds"},
	}
	repo.images[image.ID] = image
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	_, err := service.PlanVMCreate(context.Background(), testPrincipal(), CreateVMInput{
		ConnectionID: conn.ID,
		Name:         "vm-a",
		BootImageID:  image.ID,
		SourceMode:   "datasource_clone",
		CPU:          1,
		MemoryMiB:    512,
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) || !strings.Contains(err.Error(), "diskGiB") {
		t.Fatalf("PlanVMCreate() error = %v, want diskGiB invalid argument", err)
	}
}

func TestPlanVMCreateRequiresCatalogPermissionsOnlyForSelections(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	principal := domainidentity.Principal{UserID: "viewer", Roles: []string{"viewer"}}
	service := MustNew(testDependencies(repo), nil, appaccess.NewPermissionResolver(testRoleReader{matrix: map[string][]string{
		"viewer": {appaccess.PermVirtualizationVMsView},
	}}), nil, Options{})

	if _, err := service.PlanVMCreate(context.Background(), principal, CreateVMInput{ConnectionID: conn.ID, Name: "vm-a", DiskGiB: 1}); err != nil {
		t.Fatalf("PlanVMCreate() without catalog selections error = %v, want nil", err)
	}
	if _, err := service.PlanVMCreate(context.Background(), principal, CreateVMInput{ConnectionID: conn.ID, Name: "vm-a", FlavorID: "flavor-1"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("PlanVMCreate() with flavor error = %v, want access denied", err)
	}
	if _, err := service.PlanVMCreate(context.Background(), principal, CreateVMInput{ConnectionID: conn.ID, Name: "vm-a", BootImageID: "image-1"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("PlanVMCreate() with image error = %v, want access denied", err)
	}
}

func TestSourceModeForPVEOrdinaryVM(t *testing.T) {
	image := domainvirtualization.Image{Config: map[string]any{"sourceKind": "qemu"}}
	if got := sourceModeForProvider(ProviderPVE, "", image); got != "vm_clone" {
		t.Fatalf("sourceModeForProvider() = %q, want vm_clone", got)
	}
}

func TestVMExactPermissionsAllowCreateAndResizeButDenyDelete(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, ExternalID: "vm-1", Name: "vm-1", Status: "running"}
	repo.vms[vm.ID] = vm
	permissions := appaccess.NewPermissionResolver(testRoleReader{matrix: map[string][]string{
		"admin": {
			appaccess.PermVirtualizationVMsView,
			appaccess.PermVirtualizationVMsCreate,
			appaccess.PermVirtualizationVMsResize,
		},
	}})
	service := MustNew(testDependencies(repo), map[string]Adapter{ProviderKubeVirt: capabilityAdapter{fakeAdapter{}}}, permissions, nil, Options{})

	if _, err := service.CreateVM(context.Background(), testPrincipal(), CreateVMInput{ConnectionID: conn.ID, Name: "vm-new", SourceMode: "containerdisk"}); err != nil {
		t.Fatalf("CreateVM() error = %v", err)
	}
	if _, err := service.VMAction(context.Background(), testPrincipal(), vm.ID, VMActionInput{Action: "resize", CPU: 2}); err != nil {
		t.Fatalf("VMAction(resize) error = %v", err)
	}
	if _, err := service.VMAction(context.Background(), testPrincipal(), vm.ID, VMActionInput{Action: "delete"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("VMAction(delete) error = %v, want access denied", err)
	}
	item, err := service.GetVM(context.Background(), testPrincipal(), vm.ID)
	if err != nil {
		t.Fatalf("GetVM() error = %v", err)
	}
	if !slices.Contains(item.AllowedActions, "resize") || slices.Contains(item.AllowedActions, "delete") {
		t.Fatalf("AllowedActions = %v, want resize without delete", item.AllowedActions)
	}
}

func TestDeletedVMHasNoAllowedActionsAndRejectsMutations(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderPVE, Name: "pve", Enabled: true})
	vm := domainvirtualization.VM{
		ID:           "vm-1",
		Provider:     ProviderPVE,
		ConnectionID: conn.ID,
		Name:         "deleted-vm",
		Status:       "deleted",
		PowerState:   "deleted",
		Config:       map[string]any{"diskGiB": 40},
	}
	repo.vms[vm.ID] = vm
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	item, err := service.GetVM(context.Background(), testPrincipal(), vm.ID)
	if err != nil {
		t.Fatalf("GetVM() error = %v", err)
	}
	if len(item.AllowedActions) != 0 {
		t.Fatalf("AllowedActions = %v, want none", item.AllowedActions)
	}

	for _, input := range []VMActionInput{
		{Action: "start"},
		{Action: "resize", CPU: 2},
		{Action: "delete"},
	} {
		if _, err := service.VMAction(context.Background(), testPrincipal(), vm.ID, input); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("VMAction(%s) error = %v, want invalid argument", input.Action, err)
		}
	}
}

func TestImageManagementAndVMDetail(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	image, err := service.CreateImage(context.Background(), testPrincipal(), ImageInput{
		ConnectionID: conn.ID,
		Name:         "ubuntu",
		SourceKind:   "datasource",
		ExternalID:   "default/ubuntu",
		SizeGiB:      10,
		Config:       map[string]any{"sourceRef": "default/ubuntu"},
	})
	if err != nil {
		t.Fatalf("CreateImage() error = %v", err)
	}
	if image.SizeBytes != 10*1024*1024*1024 {
		t.Fatalf("SizeBytes = %d, want 10GiB", image.SizeBytes)
	}
	flavor := domainvirtualization.Flavor{ID: "flavor-1", Provider: ProviderKubeVirt, ExternalID: "flavor-1", Name: "small", CPUCores: 1, MemoryMB: 1024, DiskGB: 20}
	repo.flavors[flavor.ID] = flavor
	vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, ExternalID: "vm-1", Name: "vm-1", ImageID: image.ID, FlavorID: flavor.ID, Raw: map[string]any{"kind": "VirtualMachine"}}
	repo.vms[vm.ID] = vm
	_, _ = repo.CreateTask(context.Background(), domainvirtualization.Task{ID: "task-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, VMID: vm.ID, TaskKind: TaskKindVMAction, Status: TaskStatusSucceeded})
	_ = repo.CreateTaskLog(context.Background(), domainvirtualization.TaskLog{TaskID: "task-1", LogLevel: "info", Message: "started"})

	detail, err := service.GetVMDetail(context.Background(), testPrincipal(), vm.ID)
	if err != nil {
		t.Fatalf("GetVMDetail() error = %v", err)
	}
	if detail.Image == nil || detail.Image.ID != image.ID || detail.Flavor == nil || detail.Flavor.ID != flavor.ID {
		t.Fatalf("detail missing image/flavor: %#v", detail)
	}
	if len(detail.Operations) != 1 || len(detail.Logs) != 1 {
		t.Fatalf("detail operations/logs = %d/%d, want 1/1", len(detail.Operations), len(detail.Logs))
	}
}

func TestGetVMDetailRedactsRelatedResourcesWithoutPermissions(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	image := domainvirtualization.Image{ID: "image-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, Name: "ubuntu"}
	flavor := domainvirtualization.Flavor{ID: "flavor-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, Name: "small"}
	repo.images[image.ID] = image
	repo.flavors[flavor.ID] = flavor
	vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, Name: "vm-1", ImageID: image.ID, FlavorID: flavor.ID}
	repo.vms[vm.ID] = vm
	_, _ = repo.CreateTask(context.Background(), domainvirtualization.Task{ID: "task-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, VMID: vm.ID, TaskKind: TaskKindVMAction, Status: TaskStatusSucceeded})
	_ = repo.CreateTaskLog(context.Background(), domainvirtualization.TaskLog{TaskID: "task-1", LogLevel: "info", Message: "started"})
	principal := domainidentity.Principal{UserID: "viewer", Roles: []string{"viewer"}}
	service := MustNew(testDependencies(repo), nil, appaccess.NewPermissionResolver(testRoleReader{matrix: map[string][]string{
		"viewer": {appaccess.PermVirtualizationVMsView},
	}}), nil, Options{})

	detail, err := service.GetVMDetail(context.Background(), principal, vm.ID)
	if err != nil {
		t.Fatalf("GetVMDetail() error = %v", err)
	}
	if detail.Connection != nil || detail.Image != nil || detail.Flavor != nil || len(detail.Operations) != 0 || len(detail.Logs) != 0 {
		t.Fatalf("GetVMDetail() exposed related resources: %#v", detail)
	}
}

func TestCreateImageAcceptsSourceRef(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	image, err := service.CreateImage(context.Background(), testPrincipal(), ImageInput{
		ConnectionID: conn.ID,
		Name:         "cirros-containerdisk",
		SourceKind:   "containerdisk",
		SourceRef:    "quay.io/containerdisks/cirros:latest",
	})
	if err != nil {
		t.Fatalf("CreateImage() error = %v", err)
	}
	if got := image.Config["sourceRef"]; got != "quay.io/containerdisks/cirros:latest" {
		t.Fatalf("sourceRef = %#v, want container disk image reference", got)
	}
	if image.ExternalID != "quay.io/containerdisks/cirros:latest" {
		t.Fatalf("ExternalID = %q, want sourceRef", image.ExternalID)
	}
}

func TestWorkerVMCreateUsesImageSourceRefForProviderBootImage(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	flavor := domainvirtualization.Flavor{ID: "flavor-1", Provider: ProviderKubeVirt, Name: "tiny", CPUCores: 1, MemoryMB: 512, DiskGB: 1}
	repo.flavors[flavor.ID] = flavor
	image := domainvirtualization.Image{
		ID:           "image-1",
		Provider:     ProviderKubeVirt,
		ConnectionID: conn.ID,
		ExternalID:   "quay.io/containerdisks/cirros:latest",
		Name:         "cirros-containerdisk",
		Status:       "active",
		Config:       map[string]any{"sourceKind": "containerdisk", "sourceRef": "quay.io/containerdisks/cirros:latest"},
	}
	repo.images[image.ID] = image
	adapter := &recordingAdapter{}
	service := newTestService(repo, &captureOperations{}, adapter)

	_, err := service.CreateVM(context.Background(), testPrincipal(), CreateVMInput{
		ConnectionID: conn.ID,
		Name:         "vm-a",
		FlavorID:     flavor.ID,
		BootImageID:  image.ID,
		SourceMode:   "containerdisk",
	})
	if err != nil {
		t.Fatalf("CreateVM() error = %v", err)
	}
	service.runOnce(context.Background())

	if adapter.createInput.BootImage != image.ExternalID {
		t.Fatalf("BootImage = %q, want sourceRef %q", adapter.createInput.BootImage, image.ExternalID)
	}
	if adapter.createInput.SourceRef != image.ExternalID {
		t.Fatalf("SourceRef = %q, want sourceRef %q", adapter.createInput.SourceRef, image.ExternalID)
	}
	var stored domainvirtualization.VM
	for _, item := range repo.vms {
		stored = item
		break
	}
	if stored.ImageID != image.ID {
		t.Fatalf("stored ImageID = %q, want original image id %q", stored.ImageID, image.ID)
	}
}

func TestGetVMMetricsReturnsAdapterResult(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, ExternalID: "vm-1", Name: "vm-1", Namespace: "default", Status: "running"}
	repo.vms[vm.ID] = vm

	expected := infravirtualization.VMMetricsResult{
		Series: []infravirtualization.MetricSeries{
			{Key: "cpu", Label: "CPU", Unit: "cores", Points: []infravirtualization.MetricPoint{{Timestamp: 1700000000, Value: 0.42}}},
		},
	}
	service := newTestService(repo, &captureOperations{}, fakeAdapter{metricsResult: expected})

	result, err := service.GetVMMetrics(context.Background(), testPrincipal(), vm.ID, 60, 60)
	if err != nil {
		t.Fatalf("GetVMMetrics() error = %v", err)
	}
	if len(result.Series) != 1 || result.Series[0].Key != "cpu" || len(result.Series[0].Points) != 1 {
		t.Fatalf("metrics series = %#v, want passthrough from adapter", result.Series)
	}
	if result.Series[0].Points[0].Value != 0.42 {
		t.Fatalf("metrics point value = %v, want 0.42", result.Series[0].Points[0].Value)
	}
}

func TestVMResizeAllowsComputeReductionAndQueuesResourceChanges(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderPVE, Name: "pve", Enabled: true})
	vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderPVE, ConnectionID: conn.ID, ExternalID: "101", Name: "vm-1", Config: map[string]any{"cpu": 8, "memoryMiB": 8192, "diskGiB": 40}}
	repo.vms[vm.ID] = vm
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	task, err := service.VMAction(context.Background(), testPrincipal(), vm.ID, VMActionInput{
		Action: "resize", CPU: 4, MemoryMiB: 4096, DiskGiB: 40,
		Disks:    []domainvirtualization.AdapterDiskChange{{ID: "scsi1", Storage: "local-lvm", SizeGiB: 100, Add: true, Serial: "personal-data"}},
		Networks: []domainvirtualization.AdapterNetworkChange{{ID: "net1", Network: "vmbr1", Model: "virtio", Add: true}},
	})
	if err != nil {
		t.Fatalf("VMAction() error = %v", err)
	}
	if task.Payload["cpu"] != 4 || task.Payload["memoryMiB"] != 4096 {
		t.Fatalf("resize payload = %#v", task.Payload)
	}
	disks, disksOK := task.Payload["disks"].([]domainvirtualization.AdapterDiskChange)
	networks, networksOK := task.Payload["networks"].([]domainvirtualization.AdapterNetworkChange)
	if !disksOK || !networksOK || len(disks) != 1 || len(networks) != 1 {
		t.Fatalf("resource payload = %#v", task.Payload)
	}
	if disks[0].Serial != "personal-data" {
		t.Fatal("disk identity was not frozen in the durable operation")
	}
}

func TestVMResizeAcceptsIndependentResourceChanges(t *testing.T) {
	tests := []struct {
		name  string
		input VMActionInput
	}{
		{name: "cpu only", input: VMActionInput{Action: "resize", CPU: 4}},
		{name: "memory only", input: VMActionInput{Action: "resize", MemoryMiB: 4096}},
		{name: "root disk only", input: VMActionInput{Action: "resize", DiskGiB: 80}},
		{name: "disk device only", input: VMActionInput{Action: "resize", Disks: []domainvirtualization.AdapterDiskChange{{ID: "scsi1", SizeGiB: 100, Add: true}}}},
		{name: "network device only", input: VMActionInput{Action: "resize", Networks: []domainvirtualization.AdapterNetworkChange{{ID: "net1", Network: "vmbr1", Add: true}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := newMemoryRepo()
			conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderPVE, Name: "pve", Enabled: true})
			vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderPVE, ConnectionID: conn.ID, Name: "vm-1", Config: map[string]any{"diskGiB": 40}}
			repo.vms[vm.ID] = vm
			service := newTestService(repo, &captureOperations{}, fakeAdapter{})
			if _, err := service.VMAction(context.Background(), testPrincipal(), vm.ID, test.input); err != nil {
				t.Fatalf("VMAction() error = %v", err)
			}
		})
	}
}

func TestVMResizeRejectsMissingOrInvalidChanges(t *testing.T) {
	tests := []struct {
		name  string
		input VMActionInput
	}{
		{name: "no changes", input: VMActionInput{Action: "resize"}},
		{name: "negative cpu", input: VMActionInput{Action: "resize", CPU: -1}},
		{name: "negative memory", input: VMActionInput{Action: "resize", MemoryMiB: -1}},
		{name: "negative disk", input: VMActionInput{Action: "resize", DiskGiB: -1}},
		{name: "invalid device disk", input: VMActionInput{Action: "resize", Disks: []domainvirtualization.AdapterDiskChange{{ID: "scsi1"}}}},
		{name: "serial injection", input: VMActionInput{Action: "resize", Disks: []domainvirtualization.AdapterDiskChange{{ID: "scsi1", SizeGiB: 8, Add: true, Serial: "data,media=cdrom"}}}},
		{name: "changed existing serial", input: VMActionInput{Action: "resize", Disks: []domainvirtualization.AdapterDiskChange{{ID: "scsi1", SizeGiB: 8, Serial: "new-identity"}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := newMemoryRepo()
			conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderPVE, Name: "pve", Enabled: true})
			vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderPVE, ConnectionID: conn.ID, Name: "vm-1", Config: map[string]any{"diskGiB": 40}}
			repo.vms[vm.ID] = vm
			service := newTestService(repo, &captureOperations{}, fakeAdapter{})
			if _, err := service.VMAction(context.Background(), testPrincipal(), vm.ID, test.input); !errors.Is(err, apperrors.ErrInvalidArgument) {
				t.Fatalf("VMAction() error = %v, want invalid argument", err)
			}
		})
	}
}

func TestGetVMMetricsReturnsErrorWhenVMMissing(t *testing.T) {
	repo := newMemoryRepo()
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	_, err := service.GetVMMetrics(context.Background(), testPrincipal(), "missing-vm", 60, 60)
	if err == nil {
		t.Fatalf("GetVMMetrics() expected error for missing VM")
	}
}

func TestGetVMMetricsRequiresDedicatedPermission(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, ExternalID: "vm-1", Name: "vm-1", Namespace: "default", Status: "running"}
	repo.vms[vm.ID] = vm
	service := MustNew(testDependencies(repo), map[string]Adapter{ProviderKubeVirt: fakeAdapter{}}, appaccess.NewPermissionResolver(testRoleReader{matrix: map[string][]string{
		"viewer": {appaccess.PermVirtualizationVMsView},
	}}), nil, Options{})

	_, err := service.GetVMMetrics(context.Background(), domainidentity.Principal{UserID: "viewer", Roles: []string{"viewer"}}, vm.ID, 60, 60)
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("GetVMMetrics() error = %v, want access denied", err)
	}
}

func TestGetConsoleURLReturnsAdapterResult(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, ExternalID: "vm-1", Name: "vm-1", Namespace: "default", Status: "running"}
	repo.vms[vm.ID] = vm

	expected := infravirtualization.ConsoleURLResult{Type: "vnc", URL: "/api/v1/virtualization/vms/vm-1/console/vnc", Token: "secret"}
	service := newTestService(repo, &captureOperations{}, fakeAdapter{consoleResult: expected})

	result, err := service.GetConsoleURL(context.Background(), testPrincipal(), vm.ID)
	if err != nil {
		t.Fatalf("GetConsoleURL() error = %v", err)
	}
	if result.Type != expected.Type || result.URL != expected.URL || result.Token != expected.Token {
		t.Fatalf("console result = %#v, want %#v", result, expected)
	}
}

func TestGetConsoleURLReturnsErrorWhenVMMissing(t *testing.T) {
	repo := newMemoryRepo()
	service := newTestService(repo, &captureOperations{}, fakeAdapter{})

	_, err := service.GetConsoleURL(context.Background(), testPrincipal(), "missing-vm")
	if err == nil {
		t.Fatalf("GetConsoleURL() expected error for missing VM")
	}
}

func TestGetConsoleURLRequiresDedicatedPermission(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{Provider: ProviderKubeVirt, Name: "kv", Enabled: true})
	vm := domainvirtualization.VM{ID: "vm-1", Provider: ProviderKubeVirt, ConnectionID: conn.ID, ExternalID: "vm-1", Name: "vm-1", Namespace: "default", Status: "running"}
	repo.vms[vm.ID] = vm
	service := MustNew(testDependencies(repo), map[string]Adapter{ProviderKubeVirt: fakeAdapter{}}, appaccess.NewPermissionResolver(testRoleReader{matrix: map[string][]string{
		"viewer": {appaccess.PermVirtualizationVMsView},
	}}), nil, Options{})

	_, err := service.GetConsoleURL(context.Background(), domainidentity.Principal{UserID: "viewer", Roles: []string{"viewer"}}, vm.ID)
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("GetConsoleURL() error = %v, want access denied", err)
	}
}

func TestListImagesUsesStoragePermissionForStorageCategory(t *testing.T) {
	repo := newMemoryRepo()
	service := MustNew(testDependencies(repo), nil, appaccess.NewPermissionResolver(testRoleReader{matrix: map[string][]string{
		"image-viewer":   {appaccess.PermVirtualizationImagesView},
		"storage-viewer": {appaccess.PermVirtualizationStorageView},
	}}), nil, Options{})

	_, err := service.ListImages(context.Background(), domainidentity.Principal{Roles: []string{"image-viewer"}}, domainvirtualization.ImageFilter{Category: "storage"})
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("ListImages() error = %v, want access denied", err)
	}

	_, err = service.ListImagesPage(context.Background(), domainidentity.Principal{Roles: []string{"storage-viewer"}}, domainvirtualization.ImageFilter{Category: "storage"})
	if err != nil {
		t.Fatalf("ListImagesPage() error = %v, want nil", err)
	}
}

func newTestService(repo *memoryRepo, ops *captureOperations, adapter Adapter) *Service {
	return MustNew(testDependencies(repo), map[string]Adapter{
		ProviderKubeVirt: adapter,
		ProviderPVE:      adapter,
	}, testPermissions(), ops, Options{CredentialEncryptionKey: "test-secret", ExecutionPrincipals: testExecutionPrincipals{}})
}

func testDependencies(repo *memoryRepo) Dependencies {
	return Dependencies{
		Connections:      repo,
		ConnectionWriter: repo,
		DockerLinks:      repo,
		VMs:              repo,
		Images:           repo,
		Flavors:          repo,
		Tasks:            repo,
		TaskQueue:        repo,
		TaskLogs:         repo,
	}
}

func testPermissions() *appaccess.PermissionResolver {
	return appaccess.NewPermissionResolver(testRoleReader{matrix: map[string][]string{
		"admin": {
			appaccess.PermVirtualizationOverviewView,
			appaccess.PermVirtualizationClustersView,
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "delete"),
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "test"),
			appaccess.PermVirtualizationVMsView,
			appaccess.PermVirtualizationVMsCreate,
			appaccess.PermVirtualizationVMsPower,
			appaccess.PermVirtualizationVMsResize,
			appaccess.PermVirtualizationVMsDelete,
			appaccess.PermVirtualizationImagesView,
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationImagesManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationImagesManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationImagesManage, "delete"),
			appaccess.PermVirtualizationStorageView,
			appaccess.PermVirtualizationFlavorsView,
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationFlavorsManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationFlavorsManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationFlavorsManage, "delete"),
			appaccess.PermVirtualizationOperationsView,
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationOperationsManage, "cancel"),
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationOperationsManage, "retry"),
			appaccess.PermVirtualizationSyncView,
			appaccess.ManagedActionPermission(appaccess.PermVirtualizationSyncManage, "sync"),
			appaccess.PermVirtualizationVMsMetrics,
			appaccess.PermVirtualizationVMsConsole,
		},
	}})
}

func testPrincipal() domainidentity.Principal {
	return domainidentity.Principal{UserID: "admin", UserName: "Admin", Roles: []string{"admin"}}
}

type testRoleReader struct {
	matrix map[string][]string
}

func (r testRoleReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return r.matrix, nil
}

type captureOperations struct {
	entries []domainoperation.Entry
}

type captureAudit struct {
	entries []domainaudit.Entry
}

type canceledCredentialProvider struct{}

func (canceledCredentialProvider) ResolveVirtualizationCredential(ctx context.Context, _ domainvirtualization.Connection) (map[string]any, error) {
	return nil, ctx.Err()
}

func (c *captureOperations) Record(_ context.Context, entry domainoperation.Entry) error {
	c.entries = append(c.entries, entry)
	return nil
}

func (c *captureAudit) Record(_ context.Context, entry domainaudit.Entry) error {
	c.entries = append(c.entries, entry)
	return nil
}

func (c *captureOperations) has(operationType string) bool {
	return slices.ContainsFunc(c.entries, func(entry domainoperation.Entry) bool {
		return entry.OperationType == operationType && entry.TargetScope["module"] == "virtualization"
	})
}

type fakeAdapter struct {
	syncResult    infravirtualization.AssetSyncResult
	metricsResult infravirtualization.VMMetricsResult
	consoleResult infravirtualization.ConsoleURLResult
}

type countingAdapter struct {
	fakeAdapter
	testCalls int
}

func (a *countingAdapter) TestConnection(context.Context, infravirtualization.Connection) (infravirtualization.ConnectionTestResult, error) {
	a.testCalls++
	return infravirtualization.ConnectionTestResult{Healthy: true, Status: "healthy"}, nil
}

type capabilityAdapter struct{ fakeAdapter }

func (capabilityAdapter) VMCapabilities() []string { return []string{"resize_cpu"} }

func (a fakeAdapter) TestConnection(context.Context, infravirtualization.Connection) (infravirtualization.ConnectionTestResult, error) {
	return infravirtualization.ConnectionTestResult{Healthy: true, Status: "healthy"}, nil
}

func (a fakeAdapter) SyncAssets(context.Context, infravirtualization.Connection) (infravirtualization.AssetSyncResult, error) {
	if a.syncResult.Health.Status == "" {
		a.syncResult.Health.Status = "healthy"
	}
	return a.syncResult, nil
}

func (a fakeAdapter) CreateVM(_ context.Context, _ infravirtualization.Connection, input infravirtualization.CreateVMInput) (infravirtualization.VM, error) {
	return infravirtualization.VM{ID: "vm-1", Name: input.Name, Namespace: input.Namespace, Node: input.Node, Status: "running"}, nil
}

func (a fakeAdapter) PowerAction(_ context.Context, _ infravirtualization.Connection, vm infravirtualization.VM, action infravirtualization.PowerAction) (infravirtualization.PowerActionResult, error) {
	return infravirtualization.PowerActionResult{Accepted: true, Action: action}, nil
}

func (a fakeAdapter) GetVMMetrics(_ context.Context, _ infravirtualization.Connection, _ infravirtualization.VM, _, _ int) (infravirtualization.VMMetricsResult, error) {
	if a.metricsResult.Series != nil || a.metricsResult.Message != "" {
		return a.metricsResult, nil
	}
	return infravirtualization.VMMetricsResult{Series: []infravirtualization.MetricSeries{}}, nil
}

func (a fakeAdapter) GetConsoleURL(_ context.Context, _ infravirtualization.Connection, _ infravirtualization.VM) (infravirtualization.ConsoleURLResult, error) {
	if a.consoleResult.Type != "" || a.consoleResult.Message != "" {
		return a.consoleResult, nil
	}
	return infravirtualization.ConsoleURLResult{Type: "vnc", URL: "/console"}, nil
}

type recordingAdapter struct {
	fakeAdapter
	createInput infravirtualization.CreateVMInput
}

func (a *recordingAdapter) CreateVM(_ context.Context, _ infravirtualization.Connection, input infravirtualization.CreateVMInput) (infravirtualization.VM, error) {
	a.createInput = input
	return infravirtualization.VM{ID: "vm-1", Name: input.Name, Namespace: input.Namespace, Node: input.Node, Status: "running"}, nil
}

type memoryRepo struct {
	mu               sync.Mutex
	connections      map[string]domainvirtualization.Connection
	vms              map[string]domainvirtualization.VM
	images           map[string]domainvirtualization.Image
	flavors          map[string]domainvirtualization.Flavor
	tasks            map[string]domainvirtualization.Task
	logs             map[string][]domainvirtualization.TaskLog
	dockerHostCounts map[string]int
	dockerHosts      map[string]memoryDockerHost
	dockerOperations map[string]memoryDockerOperation
}

type memoryDockerHost struct {
	Status       string
	Endpoint     string
	AgentID      string
	IPAddress    string
	ConnectionID string
	VMID         string
	VMName       string
	Config       map[string]any
}

type memoryDockerOperation struct {
	HostID        string
	OperationKind string
	Status        string
	Result        map[string]any
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{
		connections:      map[string]domainvirtualization.Connection{},
		vms:              map[string]domainvirtualization.VM{},
		images:           map[string]domainvirtualization.Image{},
		flavors:          map[string]domainvirtualization.Flavor{},
		tasks:            map[string]domainvirtualization.Task{},
		logs:             map[string][]domainvirtualization.TaskLog{},
		dockerHostCounts: map[string]int{},
		dockerHosts:      map[string]memoryDockerHost{},
		dockerOperations: map[string]memoryDockerOperation{},
	}
}

func (r *memoryRepo) addConnection(item domainvirtualization.Connection) domainvirtualization.Connection {
	r.mu.Lock()
	defer r.mu.Unlock()
	if item.ID == "" {
		item.ID = newID()
	}
	r.connections[item.ID] = item
	return item
}

func (r *memoryRepo) CreateConnection(_ context.Context, input domainvirtualization.ConnectionInput) (domainvirtualization.Connection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item := domainvirtualization.Connection{
		ID:                   firstNonEmpty(input.ID, newID()),
		Provider:             input.Provider,
		Name:                 input.Name,
		Endpoint:             input.Endpoint,
		KubernetesClusterID:  input.KubernetesClusterID,
		DefaultNamespace:     input.DefaultNamespace,
		Enabled:              input.Enabled,
		VerifyTLS:            input.VerifyTLS,
		EncryptedCredential:  input.EncryptedCredential,
		CredentialConfigured: len(input.EncryptedCredential) > 0,
		Config:               input.Config,
		Health:               input.Health,
	}
	r.connections[item.ID] = item
	return item, nil
}

func (r *memoryRepo) UpdateConnection(_ context.Context, id string, input domainvirtualization.ConnectionInput) (domainvirtualization.Connection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item := r.connections[id]
	item.Provider = input.Provider
	item.Name = input.Name
	item.Endpoint = input.Endpoint
	item.KubernetesClusterID = input.KubernetesClusterID
	item.DefaultNamespace = input.DefaultNamespace
	item.Enabled = input.Enabled
	item.VerifyTLS = input.VerifyTLS
	item.EncryptedCredential = input.EncryptedCredential
	item.CredentialConfigured = len(input.EncryptedCredential) > 0
	item.Config = input.Config
	item.Health = input.Health
	r.connections[id] = item
	return item, nil
}

func (r *memoryRepo) DeleteConnection(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.connections, id)
	for vmID, item := range r.vms {
		if item.ConnectionID == id {
			delete(r.vms, vmID)
		}
	}
	for imageID, item := range r.images {
		if item.ConnectionID == id {
			delete(r.images, imageID)
		}
	}
	for flavorID, item := range r.flavors {
		if item.ConnectionID == id {
			delete(r.flavors, flavorID)
		}
	}
	for taskID, item := range r.tasks {
		if item.ConnectionID == id {
			item.ConnectionID = ""
			item.VMID = ""
			r.tasks[taskID] = item
		}
	}
	return nil
}

func (r *memoryRepo) MarkDockerHostsUnavailableByConnection(_ context.Context, connectionID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, item := range r.dockerHosts {
		if item.ConnectionID != connectionID {
			continue
		}
		for operationID, operation := range r.dockerOperations {
			if operation.HostID != id || operation.OperationKind != "host_provision" || taskTerminal(operation.Status) {
				continue
			}
			operation.Status = TaskStatusCanceled
			if operation.Result == nil {
				operation.Result = map[string]any{}
			}
			operation.Result["hostProvisionStatus"] = "connection_deleted"
			operation.Result["hostProvisionStage"] = "connection_deleted"
			operation.Result["connectionDeletedAt"] = time.Now().UTC().Format(time.RFC3339)
			r.dockerOperations[operationID] = operation
		}
		item.Status = "unavailable"
		item.Endpoint = ""
		item.AgentID = ""
		item.IPAddress = ""
		item.ConnectionID = ""
		item.VMID = ""
		item.VMName = ""
		if item.Config == nil {
			item.Config = map[string]any{}
		}
		item.Config["hostProvisionStatus"] = "connection_deleted"
		item.Config["hostProvisionStage"] = "connection_deleted"
		item.Config["connectionDeletedAt"] = time.Now().UTC().Format(time.RFC3339)
		r.dockerHosts[id] = item
	}
	return nil
}

func (r *memoryRepo) GetConnection(_ context.Context, id string) (domainvirtualization.Connection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.connections[id]
	if !ok {
		return domainvirtualization.Connection{}, errMemoryNotFound
	}
	return item, nil
}

func (r *memoryRepo) ListConnections(_ context.Context, filter domainvirtualization.ConnectionFilter) ([]domainvirtualization.Connection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := []domainvirtualization.Connection{}
	for _, item := range r.connections {
		if filter.Provider != "" && item.Provider != filter.Provider {
			continue
		}
		if filter.Enabled != nil && item.Enabled != *filter.Enabled {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryRepo) CountConnections(ctx context.Context, filter domainvirtualization.ConnectionFilter) (int, error) {
	items, err := r.ListConnections(ctx, filter)
	return len(items), err
}

func (r *memoryRepo) CountDockerHostsByConnection(_ context.Context, connectionID string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dockerHostCounts[connectionID], nil
}

func (r *memoryRepo) MarkDockerHostsUnavailableByVM(_ context.Context, vmID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, item := range r.dockerHosts {
		if item.VMID != vmID {
			continue
		}
		for operationID, operation := range r.dockerOperations {
			if operation.HostID != id || operation.OperationKind != "host_provision" || taskTerminal(operation.Status) {
				continue
			}
			operation.Status = TaskStatusCanceled
			if operation.Result == nil {
				operation.Result = map[string]any{}
			}
			operation.Result["hostProvisionStatus"] = "vm_deleted"
			operation.Result["hostProvisionStage"] = "vm_deleted"
			operation.Result["vmDeletedAt"] = time.Now().UTC().Format(time.RFC3339)
			r.dockerOperations[operationID] = operation
		}
		item.Status = "unavailable"
		item.Endpoint = ""
		item.AgentID = ""
		item.IPAddress = ""
		item.VMID = ""
		item.VMName = ""
		if item.Config == nil {
			item.Config = map[string]any{}
		}
		item.Config["hostProvisionStatus"] = "vm_deleted"
		item.Config["hostProvisionStage"] = "vm_deleted"
		item.Config["vmDeletedAt"] = time.Now().UTC().Format(time.RFC3339)
		r.dockerHosts[id] = item
	}
	return nil
}

func (r *memoryRepo) UpsertVM(_ context.Context, item domainvirtualization.VM) (domainvirtualization.VM, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if item.ID == "" {
		item.ID = newID()
	}
	r.vms[item.ID] = item
	return item, nil
}

func (r *memoryRepo) GetVM(_ context.Context, id string) (domainvirtualization.VM, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.vms[id]
	if !ok {
		return domainvirtualization.VM{}, errMemoryNotFound
	}
	return item, nil
}

func (r *memoryRepo) ListVMs(_ context.Context, filter domainvirtualization.VMFilter) ([]domainvirtualization.VM, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := []domainvirtualization.VM{}
	for _, item := range r.vms {
		if filter.ConnectionID != "" && item.ConnectionID != filter.ConnectionID {
			continue
		}
		if filter.Provider != "" && item.Provider != filter.Provider {
			continue
		}
		if filter.Status != "" && item.Status != filter.Status {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryRepo) CountVMs(ctx context.Context, filter domainvirtualization.VMFilter) (int, error) {
	items, err := r.ListVMs(ctx, filter)
	return len(items), err
}

func (r *memoryRepo) UpsertImage(_ context.Context, item domainvirtualization.Image) (domainvirtualization.Image, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if item.ID == "" {
		item.ID = newID()
	}
	r.images[item.ID] = item
	return item, nil
}

func (r *memoryRepo) GetImage(_ context.Context, id string) (domainvirtualization.Image, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.images[id]
	if !ok {
		return domainvirtualization.Image{}, errMemoryNotFound
	}
	return item, nil
}

func (r *memoryRepo) ListImages(_ context.Context, filter domainvirtualization.ImageFilter) ([]domainvirtualization.Image, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := []domainvirtualization.Image{}
	for _, item := range r.images {
		if filter.ConnectionID != "" && item.ConnectionID != filter.ConnectionID {
			continue
		}
		if filter.Provider != "" && item.Provider != filter.Provider {
			continue
		}
		if filter.Status != "" && item.Status != filter.Status {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryRepo) CountImages(ctx context.Context, filter domainvirtualization.ImageFilter) (int, error) {
	items, err := r.ListImages(ctx, filter)
	return len(items), err
}

func (r *memoryRepo) UpsertFlavor(_ context.Context, item domainvirtualization.Flavor) (domainvirtualization.Flavor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if item.ID == "" {
		item.ID = newID()
	}
	if item.ExternalID == "" {
		item.ExternalID = firstNonEmpty(item.ID, item.Name)
	}
	r.flavors[item.ID] = item
	return item, nil
}

func (r *memoryRepo) GetFlavor(_ context.Context, id string) (domainvirtualization.Flavor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.flavors[id]
	if !ok {
		return domainvirtualization.Flavor{}, errMemoryNotFound
	}
	return item, nil
}

func (r *memoryRepo) ListFlavors(_ context.Context, filter domainvirtualization.FlavorFilter) ([]domainvirtualization.Flavor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := []domainvirtualization.Flavor{}
	for _, item := range r.flavors {
		if filter.ConnectionID != "" && item.ConnectionID != filter.ConnectionID {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryRepo) CountFlavors(ctx context.Context, filter domainvirtualization.FlavorFilter) (int, error) {
	items, err := r.ListFlavors(ctx, filter)
	return len(items), err
}

func (r *memoryRepo) CreateTask(_ context.Context, item domainvirtualization.Task) (domainvirtualization.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if item.ID == "" {
		item.ID = newID()
	}
	r.tasks[item.ID] = item
	return item, nil
}

func (r *memoryRepo) UpdateTask(_ context.Context, item domainvirtualization.Task) (domainvirtualization.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item.UpdatedAt = time.Now()
	r.tasks[item.ID] = item
	return item, nil
}

func (r *memoryRepo) CreateTaskWithCapacity(context.Context, domainvirtualization.Task, domainvirtualization.CapacitySnapshot, domainvirtualization.CapacityDemand) (domainvirtualization.Task, error) {
	return domainvirtualization.Task{}, errors.New("capacity reservation tests require the PostgreSQL repository")
}

func (r *memoryRepo) RetryTaskWithCapacity(context.Context, domainvirtualization.Task, domainvirtualization.CapacitySnapshot, domainvirtualization.CapacityDemand) (domainvirtualization.Task, error) {
	return domainvirtualization.Task{}, errors.New("capacity admission requires PostgreSQL")
}

func (r *memoryRepo) RecheckTaskWithCapacity(context.Context, domainvirtualization.Task, domainvirtualization.CapacitySnapshot, domainvirtualization.CapacityDemand) (domainvirtualization.Task, error) {
	return domainvirtualization.Task{}, domainvirtualization.ErrCapacityUnknown
}

func (r *memoryRepo) SelectCapacity(context.Context, domainvirtualization.CapacitySnapshot, domainvirtualization.CapacityDemand) (domainvirtualization.CapacityNode, domainvirtualization.CapacityStorage, error) {
	return domainvirtualization.CapacityNode{}, domainvirtualization.CapacityStorage{}, errors.New("capacity selection requires PostgreSQL")
}

func (r *memoryRepo) UpdateTaskResult(_ context.Context, id string, result map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.tasks[id]
	if !ok {
		return errMemoryNotFound
	}
	item.Result = result
	item.UpdatedAt = time.Now()
	r.tasks[id] = item
	return nil
}

func (r *memoryRepo) ClaimTask(_ context.Context, workerID string, now time.Time) (domainvirtualization.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, item := range r.tasks {
		if item.Status != TaskStatusQueued {
			continue
		}
		item.Status = TaskStatusRunning
		item.ClaimedByWorkerID = workerID
		item.AttemptCount++
		if item.MaxRetries == 0 {
			item.MaxRetries = defaultTaskMaxRetries
		}
		if item.TimeoutSeconds == 0 {
			item.TimeoutSeconds = defaultTaskTimeoutSeconds
		}
		item.StartedAt = &now
		item.LastHeartbeatAt = &now
		r.tasks[id] = item
		return item, nil
	}
	return domainvirtualization.Task{}, errMemoryNotFound
}

func (r *memoryRepo) GetTask(_ context.Context, id string) (domainvirtualization.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.tasks[id]
	if !ok {
		return domainvirtualization.Task{}, errMemoryNotFound
	}
	return item, nil
}

func (r *memoryRepo) ListTasks(_ context.Context, filter domainvirtualization.TaskFilter) ([]domainvirtualization.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := []domainvirtualization.Task{}
	for _, item := range r.tasks {
		if filter.PersonalGuestOwnerID != "" && item.TaskKind == TaskKindPersonalGuest && item.RequestedBy != filter.PersonalGuestOwnerID {
			continue
		}
		if filter.ConnectionID != "" && item.ConnectionID != filter.ConnectionID {
			continue
		}
		if filter.VMID != "" && item.VMID != filter.VMID {
			continue
		}
		if len(filter.Statuses) > 0 {
			if !slices.Contains(filter.Statuses, item.Status) {
				continue
			}
		} else if filter.Status != "" && item.Status != filter.Status {
			continue
		}
		if filter.Abnormal && item.Status != TaskStatusFailed && item.Status != TaskStatusTimeout {
			continue
		}
		if filter.Pending && item.Status != TaskStatusQueued && item.Status != TaskStatusRunning {
			continue
		}
		if filter.TaskKind != "" && item.TaskKind != filter.TaskKind {
			continue
		}
		if len(filter.TaskKinds) > 0 && !slices.Contains(filter.TaskKinds, item.TaskKind) {
			continue
		}
		items = append(items, item)
	}
	slices.SortFunc(items, func(left, right domainvirtualization.Task) int {
		if left.CreatedAt.After(right.CreatedAt) {
			return -1
		}
		if left.CreatedAt.Before(right.CreatedAt) {
			return 1
		}
		return strings.Compare(left.ID, right.ID)
	})
	return items, nil
}

func (r *memoryRepo) CountTasks(ctx context.Context, filter domainvirtualization.TaskFilter) (int, error) {
	items, err := r.ListTasks(ctx, filter)
	return len(items), err
}

func (r *memoryRepo) ListTimedOutTasks(_ context.Context, now time.Time, _ int) ([]domainvirtualization.Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	items := []domainvirtualization.Task{}
	for _, item := range r.tasks {
		if item.Status != TaskStatusRunning {
			continue
		}
		timeout := item.TimeoutSeconds
		if timeout <= 0 {
			timeout = defaultTaskTimeoutSeconds
		}
		reference := item.StartedAt
		if item.LastHeartbeatAt != nil {
			reference = item.LastHeartbeatAt
		}
		if reference != nil && now.After(reference.Add(time.Duration(timeout)*time.Second)) {
			items = append(items, item)
		}
	}
	return items, nil
}

func (r *memoryRepo) HeartbeatTask(_ context.Context, taskID string, workerID string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.tasks[taskID]
	if !ok || item.ClaimedByWorkerID != workerID || item.Status != TaskStatusRunning {
		return errMemoryNotFound
	}
	item.LastHeartbeatAt = &now
	r.tasks[taskID] = item
	return nil
}

func (r *memoryRepo) UpdateConnectionHealth(_ context.Context, id string, health map[string]any, lastSyncedAt *time.Time) (domainvirtualization.Connection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.connections[id]
	if !ok {
		return domainvirtualization.Connection{}, errMemoryNotFound
	}
	item.Health = health
	if lastSyncedAt != nil {
		item.LastSyncedAt = lastSyncedAt
	}
	r.connections[id] = item
	return item, nil
}

func (r *memoryRepo) MarkVMsStale(_ context.Context, provider, connectionID string, seenBefore time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, item := range r.vms {
		if item.Provider == provider && item.ConnectionID == connectionID && item.LastSeenAt != nil && item.LastSeenAt.Before(seenBefore) && item.Status != "deleted" {
			item.Status = "stale"
			r.vms[id] = item
		}
	}
	return nil
}

func (r *memoryRepo) MarkImagesStale(_ context.Context, provider, connectionID string, seenBefore time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, item := range r.images {
		if item.Provider == provider && item.ConnectionID == connectionID && item.LastSeenAt != nil && item.LastSeenAt.Before(seenBefore) && item.Status != "deleted" {
			item.Status = "stale"
			r.images[id] = item
		}
	}
	return nil
}

func (r *memoryRepo) MarkFlavorsStale(_ context.Context, provider, connectionID string, seenBefore time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, item := range r.flavors {
		if item.Provider == provider && item.ConnectionID == connectionID && item.LastSeenAt != nil && item.LastSeenAt.Before(seenBefore) && item.Status != "deleted" {
			item.Status = "stale"
			r.flavors[id] = item
		}
	}
	return nil
}

func (r *memoryRepo) CreateTaskLog(_ context.Context, item domainvirtualization.TaskLog) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs[item.TaskID] = append(r.logs[item.TaskID], item)
	return nil
}

func (r *memoryRepo) ListTaskLogs(_ context.Context, taskID string, _ int) ([]domainvirtualization.TaskLog, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]domainvirtualization.TaskLog{}, r.logs[taskID]...), nil
}

var errMemoryNotFound = fmt.Errorf("%w: not found", apperrors.ErrNotFound)

type testingError string

func (e testingError) Error() string { return string(e) }

type testExecutionPrincipals struct{}

func (testExecutionPrincipals) CurrentExecutionPrincipal(context.Context, string, string) (domainidentity.Principal, error) {
	return testPrincipal(), nil
}

type connectionHealthAdapter struct {
	fakeAdapter
	result infravirtualization.ConnectionTestResult
	err    error
}

func (a connectionHealthAdapter) TestConnection(context.Context, infravirtualization.Connection) (infravirtualization.ConnectionTestResult, error) {
	return a.result, a.err
}
func TestConnectionReturnsHealthWithoutTaskRecords(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result infravirtualization.ConnectionTestResult
		err    error
		status string
	}{
		{name: "healthy", result: infravirtualization.ConnectionTestResult{Healthy: true, Status: "healthy"}, status: "healthy"},
		{name: "degraded without transport error", result: infravirtualization.ConnectionTestResult{Status: "degraded", Message: "CRD unavailable"}, status: "degraded"},
		{name: "transport error", err: errors.New("connection refused"), status: "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemoryRepo()
			repo.connections["connection-1"] = domainvirtualization.Connection{ID: "connection-1", Provider: ProviderPVE, Enabled: true}
			operations := &captureOperations{}
			service := newTestService(repo, operations, connectionHealthAdapter{result: tc.result, err: tc.err})
			result, err := service.TestConnection(context.Background(), testPrincipal(), "connection-1")
			if err != nil || result.Status != tc.status || result.CheckedAt.IsZero() || result.Healthy != (tc.result.Healthy && tc.err == nil) {
				t.Fatalf("result=%#v error=%v", result, err)
			}
			if len(repo.tasks) != 0 || len(repo.logs) != 0 {
				t.Fatalf("check created task records: tasks=%v logs=%v", repo.tasks, repo.logs)
			}
			if repo.connections["connection-1"].Health["healthy"] != result.Healthy || !operations.has("virtualization.connection.test") {
				t.Fatal("missing persisted health or operation log")
			}
			if tc.err != nil && result.Message != tc.err.Error() {
				t.Fatalf("failure reason lost: %q", result.Message)
			}
		})
	}
}

func TestWorkerAssetSyncPreservesSohaAssetLabels(t *testing.T) {
	repo := newMemoryRepo()
	conn := repo.addConnection(domainvirtualization.Connection{
		Provider: ProviderKubeVirt,
		Name:     "kv",
		Enabled:  true,
		Config:   map[string]any{},
	})
	_, _ = repo.UpsertVM(context.Background(), domainvirtualization.VM{
		ID:           "vm-ext-1",
		Provider:     conn.Provider,
		ConnectionID: conn.ID,
		ExternalID:   "uid-vm-1",
		Name:         "vm-one",
		Labels: map[string]any{
			domainvirtualization.LabelAssetOwner: "alice",
			domainvirtualization.LabelAssetTeam:  "infra",
			domainvirtualization.LabelAssetEnv:   "prod",
		},
	})
	_, _ = repo.CreateTask(context.Background(), domainvirtualization.Task{
		Provider:     conn.Provider,
		ConnectionID: conn.ID,
		TaskKind:     TaskKindAssetSync,
		Status:       TaskStatusQueued,
	})
	ops := &captureOperations{}
	service := newTestService(repo, ops, fakeAdapter{
		syncResult: infravirtualization.AssetSyncResult{
			Health: infravirtualization.AssetHealth{Status: "healthy"},
			Assets: []infravirtualization.Asset{
				{Type: "virtualmachine", Name: "vm-one", Namespace: "default", Status: "running", Metadata: map[string]string{"uid": "uid-vm-1"}},
			},
		},
	})
	service.runOnce(context.Background())

	var stored domainvirtualization.VM
	for _, item := range repo.vms {
		if item.ExternalID == "uid-vm-1" {
			stored = item
		}
	}
	if stored.Labels[domainvirtualization.LabelAssetOwner] != "alice" ||
		stored.Labels[domainvirtualization.LabelAssetTeam] != "infra" ||
		stored.Labels[domainvirtualization.LabelAssetEnv] != "prod" {
		t.Fatalf("sync wiped soha.io labels: %#v", stored.Labels)
	}
}
