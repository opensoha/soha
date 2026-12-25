package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const dockerQuickCreateTestCloudInit = "#cloud-config\npackages:\n  - docker.io"

func TestMutationEvidenceRecordsAuditAndDeniedOperation(t *testing.T) {
	repo := newMemoryDockerRepo()
	operations := &captureDockerOperations{}
	audit := &captureDockerAudit{}
	service := New(repo, dockerTestPermissions(), operations, WithAudit(audit))

	service.recordOperation(context.Background(), dockerTestPrincipal(), "docker.test", "host-1", "host-1", "success", "test success", nil)
	deniedPrincipal := domainidentity.Principal{UserID: "viewer", Roles: []string{"viewer"}}
	if _, err := service.CreateHost(context.Background(), deniedPrincipal, domaindocker.HostInput{Name: "host-1"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("CreateHost() error = %v, want access denied", err)
	}
	if len(operations.entries) != 2 || operations.entries[0].Result != "success" || operations.entries[1].Result != "deny" {
		t.Fatalf("operation evidence = %#v", operations.entries)
	}
	if len(audit.entries) != 2 || audit.entries[0].Result != "success" || audit.entries[1].Result != "deny" || audit.entries[1].Metadata["errorCode"] != "access_denied" {
		t.Fatalf("audit evidence = %#v", audit.entries)
	}
}

func TestEmptyOperationClaimDoesNotRecordFailure(t *testing.T) {
	repo := newMemoryDockerRepo()
	operations := &captureDockerOperations{}
	audit := &captureDockerAudit{}
	service := New(repo, dockerTestPermissions(), operations, WithAudit(audit))

	_, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{WorkerID: "worker-1"})
	if !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("ClaimOperation() error = %v, want not found", err)
	}
	if len(operations.entries) != 0 || len(audit.entries) != 0 {
		t.Fatalf("empty claim recorded evidence: operations=%#v audit=%#v", operations.entries, audit.entries)
	}
}

func TestCreatePortMappingSavesWithoutQueueingRuntimeWork(t *testing.T) {
	for _, tc := range []struct {
		name    string
		denied  bool
		port    int
		wantErr error
	}{
		{name: "saved", port: 18080},
		{name: "invalid", port: 70000, wantErr: apperrors.ErrInvalidArgument},
		{name: "denied", denied: true, port: 18080, wantErr: apperrors.ErrAccessDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemoryDockerRepo()
			repo.operations["historical"] = domaindocker.Operation{ID: "historical", OperationKind: OperationKindPortReserve}
			audit := &captureDockerAudit{}
			evidence := &captureDockerOperations{}
			service := New(repo, dockerTestPermissions(), evidence, WithAudit(audit))
			principal := dockerTestPrincipal()
			if tc.denied {
				principal.Roles = []string{"viewer"}
			}
			item, err := service.CreatePortMapping(context.Background(), principal, domaindocker.PortMappingInput{HostID: "host-1", Name: "web", HostPort: tc.port, ContainerPort: 80})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil {
				if item.ID == "" || item.Protocol != "tcp" || len(repo.ports) != 1 {
					t.Fatalf("saved port = %#v", item)
				}
				if len(audit.entries) != 1 || audit.entries[0].Result != "success" || len(evidence.entries) != 1 {
					t.Fatalf("missing creation evidence")
				}
				if _, err := service.CreatePortMapping(context.Background(), principal, domaindocker.PortMappingInput{HostID: "host-1", HostPort: tc.port, ContainerPort: 80}); !errors.Is(err, apperrors.ErrInvalidArgument) {
					t.Fatalf("duplicate error = %v", err)
				}
			} else if len(repo.ports) != 0 {
				t.Fatal("rejected port persisted")
			}
			if len(repo.operations) != 1 || repo.operations["historical"].ID != "historical" {
				t.Fatalf("runtime operations changed: %#v", repo.operations)
			}
		})
	}
}

func TestCreateProjectUpsertsServicesFromCompose(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online"}
	service := New(repo, dockerTestPermissions(), &captureDockerOperations{})

	project, err := service.CreateProject(context.Background(), dockerTestPrincipal(), domaindocker.ProjectInput{
		HostID: "host-1",
		Name:   "demo",
		ComposeContent: `services:
  api:
    image: nginx:alpine
  worker:
    image: alpine:3.20
`,
	})
	if err != nil {
		t.Fatalf("CreateProject() error = %v", err)
	}
	if project.ID == "" {
		t.Fatalf("CreateProject() returned empty project id")
	}
	names := make([]string, 0, len(repo.services))
	for _, item := range repo.services {
		names = append(names, item.Name)
		if item.ProjectID != project.ID {
			t.Fatalf("service %s projectID = %s, want %s", item.Name, item.ProjectID, project.ID)
		}
		if item.Status != "defined" {
			t.Fatalf("service %s status = %s, want defined", item.Name, item.Status)
		}
	}
	slices.Sort(names)
	if got, want := names, []string{"api", "worker"}; !slices.Equal(got, want) {
		t.Fatalf("upserted services = %v, want %v", got, want)
	}
}

func TestCreateProjectRejectsComposeWithoutServices(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online"}
	service := New(repo, dockerTestPermissions(), nil)

	_, err := service.CreateProject(context.Background(), dockerTestPrincipal(), domaindocker.ProjectInput{
		HostID:         "host-1",
		Name:           "invalid",
		ComposeContent: "name: invalid\n",
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("CreateProject() error = %v, want ErrInvalidArgument", err)
	}
	if len(repo.projects) != 0 || len(repo.services) != 0 {
		t.Fatalf("invalid compose created projects=%d services=%d", len(repo.projects), len(repo.services))
	}
}

func TestCreateProjectFetchesRemoteComposeWithLimit(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online"}
	service := New(repo, dockerTestPermissions(), nil, WithComposeSourceFetcher(
		func(_ context.Context, _ string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("services:\n  web:\n    image: nginx:alpine\n")), nil
		},
	))

	project, err := service.CreateProject(context.Background(), dockerTestPrincipal(), domaindocker.ProjectInput{
		HostID: "host-1", Name: "remote", SourceKind: "url", SourceRef: "https://example.com/compose.yaml",
		ComposeContent: "services:\n  stale:\n    image: alpine\n",
	})
	if err != nil || !strings.Contains(project.ComposeContent, "nginx:alpine") {
		t.Fatalf("CreateProject() project = %#v, err = %v", project, err)
	}

	service = New(repo, dockerTestPermissions(), nil, WithComposeSourceFetcher(
		func(_ context.Context, _ string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(strings.Repeat("x", maxRemoteComposeBytes+1))), nil
		},
	))
	_, err = service.CreateProject(context.Background(), dockerTestPrincipal(), domaindocker.ProjectInput{
		HostID: "host-1", Name: "oversized", SourceKind: "url", SourceRef: "https://example.com/compose.yaml",
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("CreateProject() oversized error = %v, want ErrInvalidArgument", err)
	}
}

func TestRunnerClaimAndCallbackCompletesOperation(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online"}
	repo.projects["project-1"] = domaindocker.Project{ID: "project-1", HostID: "host-1", Name: "demo", Slug: "demo", Status: "draft"}
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := service.DeployProject(context.Background(), dockerTestPrincipal(), "project-1", domaindocker.ProjectDeployInput{Action: "deploy"})
	if err != nil {
		t.Fatalf("DeployProject() error = %v", err)
	}

	claimed, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{WorkerID: "worker-1"})
	if err != nil {
		t.Fatalf("ClaimOperation() error = %v", err)
	}
	if claimed.ID != operation.ID || claimed.Status != OperationStatusRunning || claimed.ClaimedByWorkerID != "worker-1" {
		t.Fatalf("claimed operation = %#v, want id=%s running worker-1", claimed, operation.ID)
	}
	if claimed.OperationState == nil || claimed.OperationState.Phase != "running" || !claimed.OperationState.Cancelable || claimed.OperationState.ClaimedByWorkerID != "worker-1" {
		t.Fatalf("claimed operation state = %#v", claimed.OperationState)
	}

	updated, err := service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID:   claimed.ID,
		WorkerID:      "worker-1",
		CallbackToken: claimed.CallbackToken,
		Status:        OperationStatusCompleted,
		Payload: map[string]any{
			"services": []any{
				map[string]any{"name": "web", "image": "nginx:alpine", "status": "running"},
			},
		},
		Logs: []string{"docker compose up completed"},
	})
	if err != nil {
		t.Fatalf("RecordOperationCallback() error = %v", err)
	}
	assertCompletedDockerOperation(t, repo, operation.ID, updated)
}

func TestRunnerRetryRotatesCallbackTokenAndRejectsStaleAttempt(t *testing.T) {
	repo := newMemoryDockerRepo()
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := repo.CreateOperation(context.Background(), domaindocker.OperationInput{OperationKind: OperationKindProjectDeploy, Status: OperationStatusQueued})
	if err != nil {
		t.Fatal(err)
	}
	first, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{WorkerID: "worker-1", CallbackTokenSupported: true})
	if err != nil || len(first.CallbackToken) < 32 {
		t.Fatalf("first claim = %#v, err = %v", first, err)
	}
	if _, err := service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{OperationID: operation.ID, WorkerID: "worker-1", CallbackToken: first.CallbackToken, Status: OperationStatusFailed}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RetryOperation(context.Background(), dockerTestPrincipal(), operation.ID); err != nil {
		t.Fatal(err)
	}
	second, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{WorkerID: "worker-1", CallbackTokenSupported: true})
	if err != nil || second.CallbackToken == "" || second.CallbackToken == first.CallbackToken {
		t.Fatalf("second claim = %#v, first token reused = %t, err = %v", second, second.CallbackToken == first.CallbackToken, err)
	}
	_, err = service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{OperationID: operation.ID, WorkerID: "worker-1", CallbackToken: first.CallbackToken, Status: OperationStatusCompleted})
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("stale callback error = %v, want access denied", err)
	}
	if repo.operations[operation.ID].Status != OperationStatusRunning {
		t.Fatalf("stale callback changed status to %q", repo.operations[operation.ID].Status)
	}
	if _, err := service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{OperationID: operation.ID, WorkerID: "worker-1", CallbackToken: second.CallbackToken, Status: OperationStatusCompleted}); err != nil {
		t.Fatal(err)
	}
}

func TestDirectOperationHistoryCannotBeRetried(t *testing.T) {
	for _, kind := range []string{OperationKindPortReserve, OperationKindServiceAction} {
		for _, status := range []string{OperationStatusFailed, OperationStatusCanceled, OperationStatusTimeout} {
			t.Run(kind+"/"+status, func(t *testing.T) {
				repo := newMemoryDockerRepo()
				service := New(repo, dockerTestPermissions(), nil)
				operation, err := repo.CreateOperation(context.Background(), domaindocker.OperationInput{
					OperationKind: kind, Status: status, Payload: map[string]any{"action": "logs"},
				})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := service.RetryOperation(context.Background(), dockerTestPrincipal(), operation.ID); !errors.Is(err, apperrors.ErrInvalidArgument) {
					t.Fatalf("retry error = %v, want invalid argument", err)
				}
				history, err := service.GetOperation(context.Background(), dockerTestPrincipal(), operation.ID)
				if err != nil || history.Status != status || history.OperationState.Retryable || history.OperationState.RecommendedNextAction != "inspect_result" {
					t.Fatalf("history = %#v, err = %v", history, err)
				}
				if len(repo.operations) != 1 || len(repo.logs[operation.ID]) != 0 {
					t.Fatalf("retry changed history or wrote logs: operations=%d logs=%d", len(repo.operations), len(repo.logs[operation.ID]))
				}
			})
		}
	}
}

func TestServiceLogsCannotEnqueueAnOperation(t *testing.T) {
	repo := newMemoryDockerRepo()
	service := New(repo, dockerTestPermissions(), nil)
	_, err := service.ServiceAction(context.Background(), dockerTestPrincipal(), "service-1", domaindocker.ServiceActionInput{Action: " logs "})
	if !errors.Is(err, apperrors.ErrInvalidArgument) || !strings.Contains(err.Error(), "/logs/query") {
		t.Fatalf("log action error = %v, want direct-query guidance", err)
	}
	if len(repo.operations) != 0 || len(repo.logs) != 0 {
		t.Fatalf("log read created tasks or logs: operations=%d logs=%d", len(repo.operations), len(repo.logs))
	}
}

func TestRetryOperationCountsAttemptsOnClaimAndEnforcesLimit(t *testing.T) {
	repo := newMemoryDockerRepo()
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := repo.CreateOperation(context.Background(), domaindocker.OperationInput{OperationKind: OperationKindProjectDeploy, Status: OperationStatusQueued})
	if err != nil {
		t.Fatal(err)
	}
	first, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{WorkerID: "worker-1"})
	if err != nil || first.AttemptCount != 1 {
		t.Fatalf("first claim = %#v, err = %v", first, err)
	}
	first.Status = OperationStatusFailed
	repo.operations[operation.ID] = first

	retried, err := service.RetryOperation(context.Background(), dockerTestPrincipal(), operation.ID)
	if err != nil || retried.AttemptCount != 1 || retried.MaxRetries != defaultOperationMaxRetries {
		t.Fatalf("first retry = %#v, err = %v", retried, err)
	}
	second, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{WorkerID: "worker-1"})
	if err != nil || second.AttemptCount != 2 {
		t.Fatalf("second claim = %#v, err = %v", second, err)
	}
	second.Status = OperationStatusFailed
	repo.operations[operation.ID] = second

	if _, err := service.RetryOperation(context.Background(), dockerTestPrincipal(), operation.ID); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("retry past limit error = %v, want invalid argument", err)
	}
}

func TestRetryOperationIdempotencyAndReason(t *testing.T) {
	repo := newMemoryDockerRepo()
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := repo.CreateOperation(context.Background(), domaindocker.OperationInput{
		OperationKind: OperationKindProjectDeploy,
		Status:        OperationStatusFailed,
		Payload:       map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	input := OperationMutationInput{IdempotencyKey: "retry-request-1", Reason: "transient failure"}
	first, err := service.RetryOperationIdempotent(context.Background(), dockerTestPrincipal(), operation.ID, input)
	if err != nil || first.Result["retryReason"] != "transient failure" {
		t.Fatalf("first retry = %#v, err=%v", first, err)
	}
	second, err := service.RetryOperationIdempotent(context.Background(), dockerTestPrincipal(), operation.ID, input)
	if err != nil || second.Status != OperationStatusQueued {
		t.Fatalf("replayed retry = %#v, err=%v", second, err)
	}
	_, err = service.RetryOperationIdempotent(context.Background(), dockerTestPrincipal(), operation.ID, OperationMutationInput{IdempotencyKey: "retry-request-1", Reason: "different"})
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("conflicting retry error = %v", err)
	}
}

func TestRunnerCallbackRequiresClaimedOperation(t *testing.T) {
	repo := newMemoryDockerRepo()
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := repo.CreateOperation(context.Background(), domaindocker.OperationInput{
		OperationKind: OperationKindProjectDeploy,
		Status:        OperationStatusQueued,
	})
	if err != nil {
		t.Fatalf("CreateOperation() error = %v", err)
	}

	_, err = service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID: operation.ID,
		WorkerID:    "worker-1",
		Status:      OperationStatusCompleted,
	})
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("RecordOperationCallback() error = %v, want access denied", err)
	}
}

func TestDefaultRunnerClaimIncludesHostProvision(t *testing.T) {
	repo := newMemoryDockerRepo()
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := repo.CreateOperation(context.Background(), domaindocker.OperationInput{
		HostID:        "host-1",
		OperationKind: OperationKindHostProvision,
		Status:        OperationStatusQueued,
	})
	if err != nil {
		t.Fatalf("CreateOperation() error = %v", err)
	}

	claimed, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{WorkerID: "worker-1"})
	if err != nil {
		t.Fatalf("ClaimOperation() error = %v", err)
	}
	if claimed.ID != operation.ID {
		t.Fatalf("claimed operation = %q, want %q", claimed.ID, operation.ID)
	}
}

func TestIdleHostBoundPollRefreshesOnlyItsHeartbeat(t *testing.T) {
	for _, mode := range []string{"bound", "legacy", "wrong-worker", "wrong-host"} {
		t.Run(mode, func(t *testing.T) {
			repo := newMemoryDockerRepo()
			stale := time.Now().Add(-10 * time.Minute)
			repo.hosts["host"] = domaindocker.Host{ID: "host", Status: "pending", LastHeartbeatAt: &stale}
			service := New(repo, dockerTestPermissions(), nil)
			input := domaindocker.OperationClaimInput{WorkerID: "host", AgentID: "agent", HostIDs: []string{"host"}}
			if mode != "legacy" {
				input.Authorization = domaindocker.RunnerAuthorization{HostID: "host", AgentID: "agent"}
			}
			switch mode {
			case "wrong-worker":
				input.WorkerID = "foreign-worker"
			case "wrong-host":
				input.HostIDs = []string{"foreign-host"}
			}
			_, err := service.ClaimOperation(context.Background(), input)
			want := apperrors.ErrNotFound
			if mode == "wrong-worker" || mode == "wrong-host" {
				want = apperrors.ErrAccessDenied
			}
			if !errors.Is(err, want) {
				t.Fatalf("idle claim: %v", err)
			}
			host := repo.hosts["host"]
			if host.LastHeartbeatAt.After(stale) != (mode == "bound") {
				t.Fatalf("heartbeat authentication mismatch: %+v", host)
			}
			if host.Status != "pending" || host.DockerVersion != "" || host.ComposeVersion != "" || len(repo.operations) != 0 {
				t.Fatalf("idle poll fabricated runtime readiness or work: %+v", host)
			}
		})
	}
}

func TestHostSyncRequiresMatchingHostCredential(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "docker-host", Status: "pending"}
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := repo.CreateOperation(context.Background(), domaindocker.OperationInput{
		HostID: "host-1", OperationKind: OperationKindHostSync, Status: OperationStatusQueued,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{
		WorkerID: "legacy-runner", OperationKinds: []string{OperationKindHostSync},
	})
	if !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("legacy runner host sync claim error = %v, want not found", err)
	}
	wrongHost := domaindocker.RunnerAuthorization{HostID: "host-2", AgentID: "agent-2"}
	_, err = service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{
		WorkerID: "host-2", AgentID: "agent-2", HostIDs: []string{"host-1"}, Authorization: wrongHost,
	})
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("cross-host claim error = %v, want access denied", err)
	}

	authorization := domaindocker.RunnerAuthorization{HostID: "host-1", AgentID: "agent-1"}
	claimed, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{
		WorkerID: "host-1", AgentID: "agent-1", Authorization: authorization,
	})
	if err != nil || claimed.ID != operation.ID || claimed.ClaimedByWorkerID != "host-1" {
		t.Fatalf("host-bound claim = %#v, %v", claimed, err)
	}
	if _, err := service.GetOperationForRunner(context.Background(), operation.ID, wrongHost); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("cross-host status error = %v, want access denied", err)
	}
	_, err = service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID: operation.ID, WorkerID: "host-2", Status: OperationStatusCompleted, Authorization: wrongHost,
	})
	if !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("cross-host callback error = %v, want access denied", err)
	}
}

func TestRunnerCallbackRejectsInvalidRuntimeEndpoint(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "docker-host", Status: "online", Endpoint: "http://10.0.0.9:18080"}
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := repo.CreateOperation(context.Background(), domaindocker.OperationInput{
		HostID:        "host-1",
		OperationKind: OperationKindHostSync,
		Status:        OperationStatusQueued,
	})
	if err != nil {
		t.Fatalf("CreateOperation() error = %v", err)
	}
	authorization := domaindocker.RunnerAuthorization{HostID: "host-1", AgentID: "agent-1"}
	claimed, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{
		WorkerID: "host-1", AgentID: "agent-1", Authorization: authorization,
	})
	if err != nil {
		t.Fatalf("ClaimOperation() error = %v", err)
	}

	_, err = service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID:   claimed.ID,
		WorkerID:      "host-1",
		CallbackToken: claimed.CallbackToken,
		Authorization: authorization,
		Status:        OperationStatusCompleted,
		Payload:       map[string]any{"endpoint": "file:///etc/passwd"},
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("RecordOperationCallback() error = %v, want invalid argument", err)
	}
	if got := repo.operations[operation.ID].Status; got != OperationStatusRunning {
		t.Fatalf("operation status = %q, want running", got)
	}
	if got := repo.hosts["host-1"].Endpoint; got != "http://10.0.0.9:18080" {
		t.Fatalf("host endpoint = %q, want unchanged", got)
	}
}

func TestDeployProjectRedeployRestoresSingleContainerSourcePayload(t *testing.T) {
	tests := []struct {
		name       string
		sourceKind string
		config     map[string]any
	}{
		{
			name:       "existing image",
			sourceKind: "single_container",
			config: map[string]any{
				"image":    "nginx:alpine",
				"platform": "linux/amd64",
			},
		},
		{
			name:       "git dockerfile",
			sourceKind: "git_dockerfile",
			config: map[string]any{
				"image":    "preview-api:git-main",
				"platform": "linux/amd64",
				"gitBuild": map[string]any{
					"repositoryUrl": "https://github.com/opensoha/example.git",
					"ref":           "main",
				},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMemoryDockerRepo()
			repo.projects["project-1"] = domaindocker.Project{
				ID:             "project-1",
				HostID:         "host-1",
				Name:           "preview-api",
				Slug:           "preview-api",
				SourceKind:     tc.sourceKind,
				ComposeContent: "services:\n  api:\n    image: preview-api:latest\n",
				Config:         tc.config,
			}
			service := New(repo, dockerTestPermissions(), nil)

			operation, err := service.DeployProject(context.Background(), dockerTestPrincipal(), "project-1", domaindocker.ProjectDeployInput{Action: "redeploy"})
			if err != nil {
				t.Fatalf("DeployProject() error = %v", err)
			}
			if got := operation.Payload["sourceKind"]; got != tc.sourceKind {
				t.Fatalf("sourceKind = %v, want %s", got, tc.sourceKind)
			}
			for _, key := range []string{"image", "platform"} {
				if operation.Payload[key] != tc.config[key] {
					t.Fatalf("%s = %v, want %v", key, operation.Payload[key], tc.config[key])
				}
			}
			if tc.sourceKind == "git_dockerfile" && operation.Payload["gitBuild"] == nil {
				t.Fatal("gitBuild payload is missing")
			}
		})
	}
}

func assertCompletedDockerOperation(t *testing.T, repo *memoryDockerRepo, operationID string, updated domaindocker.Operation) {
	t.Helper()
	if updated.Status != OperationStatusCompleted || updated.FinishedAt == nil {
		t.Fatalf("updated operation status = %s finishedAt=%v, want completed with finishedAt", updated.Status, updated.FinishedAt)
	}
	if updated.OperationState == nil || !updated.OperationState.Terminal || updated.OperationState.Phase != "succeeded" || updated.OperationState.Retryable {
		t.Fatalf("updated operation state = %#v", updated.OperationState)
	}
	if repo.operations[operationID].OperationState != nil {
		t.Fatalf("stored operation should not keep derived operation state: %#v", repo.operations[operationID].OperationState)
	}
	if repo.projects["project-1"].Status != "running" {
		t.Fatalf("project status = %s, want running", repo.projects["project-1"].Status)
	}
	if _, ok := repo.services["project-1:web"]; !ok {
		t.Fatalf("callback did not upsert service web")
	}
	if len(repo.logs[operationID]) == 0 {
		t.Fatalf("callback did not append operation logs")
	}
}

func TestListAndGetOperationsAttachOperationState(t *testing.T) {
	repo := newMemoryDockerRepo()
	finishedAt := time.Date(2026, 6, 12, 9, 0, 0, 0, time.UTC)
	repo.operations["operation-1"] = domaindocker.Operation{
		ID:             "operation-1",
		OperationKind:  OperationKindProjectDeploy,
		Status:         OperationStatusFailed,
		TimeoutSeconds: 300,
		Result:         map[string]any{"error": "docker compose failed"},
		FinishedAt:     &finishedAt,
		CreatedAt:      finishedAt.Add(-time.Minute),
		UpdatedAt:      finishedAt,
	}
	service := New(repo, dockerTestPermissions(), nil)

	page, err := service.ListOperations(context.Background(), dockerTestPrincipal(), domaindocker.OperationFilter{})
	if err != nil {
		t.Fatalf("ListOperations() error = %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].OperationState == nil || page.Items[0].OperationState.Phase != "failed" || !page.Items[0].OperationState.Retryable {
		t.Fatalf("listed operation missing operation state: %#v", page.Items)
	}

	got, err := service.GetOperation(context.Background(), dockerTestPrincipal(), "operation-1")
	if err != nil {
		t.Fatalf("GetOperation() error = %v", err)
	}
	if got.OperationState == nil || got.OperationState.FailureMessage != "docker compose failed" {
		t.Fatalf("got operation missing failure state: %#v", got.OperationState)
	}
	if repo.operations["operation-1"].OperationState != nil {
		t.Fatalf("stored operation should not keep derived operation state: %#v", repo.operations["operation-1"].OperationState)
	}
}

func TestRunnerCallbackDoesNotWriteNilRuntimeFields(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online", AgentID: "agent-1"}
	repo.operations["operation-1"] = domaindocker.Operation{
		ID:                "operation-1",
		HostID:            "host-1",
		OperationKind:     OperationKindHostSync,
		Status:            OperationStatusRunning,
		ClaimedByWorkerID: "host-1",
		CallbackToken:     "test-callback-token",
	}
	service := New(repo, dockerTestPermissions(), nil)

	_, err := service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID:   "operation-1",
		WorkerID:      "host-1",
		CallbackToken: "test-callback-token",
		Authorization: domaindocker.RunnerAuthorization{HostID: "host-1", AgentID: "agent-1"},
		Status:        OperationStatusCompleted,
		Payload: map[string]any{
			"dockerVersion":  "Docker version 29.4.0",
			"composeVersion": "Docker Compose version v5.1.2",
		},
	})
	if err != nil {
		t.Fatalf("RecordOperationCallback() error = %v", err)
	}
	host := repo.hosts["host-1"]
	if host.Endpoint == "<nil>" || host.IPAddress == "<nil>" || host.AgentVersion == "<nil>" {
		t.Fatalf("host runtime fields were polluted by nil payload values: %#v", host)
	}
	if host.Endpoint != "" || host.IPAddress != "" || host.AgentVersion != "" {
		t.Fatalf("host runtime fields = endpoint %q ip %q agentVersion %q, want empty values", host.Endpoint, host.IPAddress, host.AgentVersion)
	}
	if host.AgentID != "agent-1" {
		t.Fatalf("host agentId = %q, want existing agent-1", host.AgentID)
	}
}

func TestUpdateHostPreservesAgentFieldsAndUpdatesVMRelation(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{
		ID:                         "host-1",
		Name:                       "docker-host",
		Status:                     "online",
		Endpoint:                   "http://10.0.0.9:18080",
		AgentID:                    "agent-1",
		AgentVersion:               "0.1.0",
		DockerVersion:              "26.1.0",
		ComposeVersion:             "v2.27.0",
		Architecture:               "amd64",
		VirtualizationConnectionID: "pve-1",
		VMID:                       "vm-1",
		VMName:                     "docker-vm",
		IPAddress:                  "10.0.0.9",
	}
	service := New(repo, dockerTestPermissions(), nil)

	updated, err := service.UpdateHost(context.Background(), dockerTestPrincipal(), "host-1", domaindocker.HostInput{
		Name:                       "docker-host-renamed",
		Endpoint:                   "http://10.0.0.10:18080",
		VirtualizationConnectionID: "pve-2",
		VMID:                       "vm-2",
		VMName:                     "docker-vm-2",
	})
	if err != nil {
		t.Fatalf("UpdateHost() error = %v", err)
	}
	if updated.Name != "docker-host-renamed" || updated.Endpoint != "http://10.0.0.10:18080" {
		t.Fatalf("updated management fields = %#v", updated)
	}
	if updated.Status != "online" || updated.AgentID != "agent-1" || updated.DockerVersion != "26.1.0" || updated.ComposeVersion != "v2.27.0" || updated.Architecture != "amd64" || updated.IPAddress != "10.0.0.9" {
		t.Fatalf("updated runtime fields = %#v", updated)
	}
	if updated.VirtualizationConnectionID != "pve-2" || updated.VMID != "vm-2" || updated.VMName != "docker-vm-2" {
		t.Fatalf("updated VM relation = %#v", updated)
	}
}

func TestStartContainerCreatesSingleContainerProjectAndDomainMapping(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online", IPAddress: "10.0.0.10"}
	service := New(repo, dockerTestPermissions(), nil)

	operation, err := service.StartContainer(context.Background(), dockerTestPrincipal(), domaindocker.ContainerStartInput{
		HostID:           "host-1",
		Name:             "Preview API",
		Image:            "nginx:alpine",
		ContainerPort:    80,
		HostPort:         18080,
		DomainName:       "preview.internal.example.com",
		DomainTLSEnabled: true,
		EnvContent:       "APP_ENV=test",
	})
	if err != nil {
		t.Fatalf("StartContainer() error = %v", err)
	}
	if operation.OperationKind != OperationKindContainerStart || operation.Status != OperationStatusQueued {
		t.Fatalf("operation = %#v, want queued container_start", operation)
	}
	if len(repo.projects) != 1 || len(repo.services) != 1 || len(repo.ports) != 1 {
		t.Fatalf("created projects=%d services=%d ports=%d, want 1 each", len(repo.projects), len(repo.services), len(repo.ports))
	}
	var project domaindocker.Project
	for _, item := range repo.projects {
		project = item
	}
	if project.SourceKind != "single_container" || project.Slug != "preview-api" {
		t.Fatalf("project SourceKind=%s Slug=%s, want single_container preview-api", project.SourceKind, project.Slug)
	}
	if !strings.Contains(project.ComposeContent, "nginx:alpine") || !strings.Contains(project.ComposeContent, "18080:80/tcp") || !strings.Contains(project.ComposeContent, "traefik.http.routers") {
		t.Fatalf("compose content missing generated container settings:\n%s", project.ComposeContent)
	}
	var port domaindocker.PortMapping
	for _, item := range repo.ports {
		port = item
	}
	if port.DomainName != "preview.internal.example.com" || port.DomainScheme != "https" || port.AccessURL != "https://preview.internal.example.com" {
		t.Fatalf("port domain mapping = %#v", port)
	}
	if operation.Payload["portMappingId"] != port.ID {
		t.Fatalf("operation portMappingId = %#v, want %s", operation.Payload["portMappingId"], port.ID)
	}
}

func TestStartContainerQueuesGitDockerfileBuildOnRuntimeHost(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online", Architecture: "amd64", IPAddress: "10.0.0.10"}
	service := New(repo, dockerTestPermissions(), nil)

	operation, err := service.StartContainer(context.Background(), dockerTestPrincipal(), domaindocker.ContainerStartInput{
		HostID:     "host-1",
		Name:       "Git Preview API",
		Image:      "preview-api:git-main",
		SourceKind: "git_dockerfile",
		GitBuild: &domaindocker.ContainerGitBuildInput{
			RepositoryURL:  "https://github.com/opensoha/example.git",
			Ref:            "feature/runtime",
			DockerfilePath: "deploy/Dockerfile",
			ContextDir:     ".",
			Pull:           true,
		},
		ContainerPort: 8080,
		HostPort:      18080,
	})
	if err != nil {
		t.Fatalf("StartContainer() error = %v", err)
	}
	if operation.OperationKind != OperationKindContainerStart || operation.Payload["sourceKind"] != "git_dockerfile" {
		t.Fatalf("operation = %#v, want git_dockerfile container_start", operation)
	}
	gitBuild, ok := operation.Payload["gitBuild"].(map[string]any)
	if !ok || gitBuild["repositoryUrl"] != "https://github.com/opensoha/example.git" || gitBuild["dockerfilePath"] != "deploy/Dockerfile" || gitBuild["ref"] != "feature/runtime" {
		t.Fatalf("operation gitBuild = %#v", operation.Payload["gitBuild"])
	}
	var project domaindocker.Project
	for _, item := range repo.projects {
		project = item
	}
	if project.SourceKind != "git_dockerfile" || !strings.Contains(project.ComposeContent, "pull_policy: never") {
		t.Fatalf("project = %#v compose=%s, want git source with local-only image pull policy", project, project.ComposeContent)
	}
}

func TestValidateContainerStartGitBuildRejectsUnsafeSources(t *testing.T) {
	tests := []struct {
		name     string
		gitBuild *domaindocker.ContainerGitBuildInput
	}{
		{name: "credentials in https URL", gitBuild: &domaindocker.ContainerGitBuildInput{RepositoryURL: "https://token@github.com/opensoha/example.git"}},
		{name: "dockerfile escapes repository", gitBuild: &domaindocker.ContainerGitBuildInput{RepositoryURL: "https://github.com/opensoha/example.git", DockerfilePath: "../Dockerfile"}},
		{name: "context escapes repository", gitBuild: &domaindocker.ContainerGitBuildInput{RepositoryURL: "https://github.com/opensoha/example.git", ContextDir: "../../workspace"}},
		{name: "ref becomes option", gitBuild: &domaindocker.ContainerGitBuildInput{RepositoryURL: "https://github.com/opensoha/example.git", Ref: "--upload-pack=evil"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateContainerStartInput(domaindocker.ContainerStartInput{
				HostID: "host-1", Name: "preview", Image: "preview:git", SourceKind: "git_dockerfile", GitBuild: tt.gitBuild,
				ContainerPort: 8080, HostPort: 18080,
			})
			if err == nil {
				t.Fatalf("validateContainerStartInput() error = nil, want unsafe source rejection")
			}
		})
	}
}

func TestStartContainerCreatesStructuredDockerAppCompose(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online", Architecture: "amd64", IPAddress: "10.0.0.10"}
	service := New(repo, dockerTestPermissions(), nil)

	operation, err := service.StartContainer(context.Background(), dockerTestPrincipal(), domaindocker.ContainerStartInput{
		HostID:          "host-1",
		Name:            "Preview API",
		Image:           "nginx:alpine",
		Architecture:    "arm64",
		ImagePullPolicy: "if-not-present",
		Ports: []domaindocker.ContainerPortInput{
			{Name: "http", HostIP: "0.0.0.0", HostPort: 18080, ContainerPort: 80, Protocol: "tcp", ExposureScope: "internal", DomainName: "preview.internal.example.com", DomainScheme: "https", DomainTLSEnabled: true},
			{Name: "admin", HostIP: "127.0.0.1", HostPort: 18081, ContainerPort: 8080, Protocol: "tcp", ExposureScope: "vpn"},
		},
		Volumes: []domaindocker.ContainerVolumeInput{
			{Name: "content", Type: "bind", Source: "/data/preview", Target: "/usr/share/nginx/html", ReadOnly: true},
		},
		EnvironmentVariables: []domaindocker.ContainerEnvironmentVariableInput{
			{Name: "APP_ENV", Value: "test"},
		},
		Resources: domaindocker.ContainerResourceInput{
			CPUS:        0.5,
			MemoryBytes: 512 * 1024 * 1024,
		},
		EnvContent: "FEATURE_FLAG=true",
	})
	if err != nil {
		t.Fatalf("StartContainer() error = %v", err)
	}
	if operation.Payload["architecture"] != "arm64" || operation.Payload["platform"] != "linux/arm64" {
		t.Fatalf("operation architecture payload = %#v", operation.Payload)
	}
	var project domaindocker.Project
	for _, item := range repo.projects {
		project = item
	}
	for _, want := range []string{
		"platform: linux/arm64",
		"pull_policy: if_not_present",
		"0.0.0.0:18080:80/tcp",
		"127.0.0.1:18081:8080/tcp",
		"/data/preview:/usr/share/nginx/html:ro",
		"APP_ENV: test",
		"mem_limit: 512m",
	} {
		if !strings.Contains(project.ComposeContent, want) {
			t.Fatalf("compose content missing %q:\n%s", want, project.ComposeContent)
		}
	}
	if len(repo.ports) != 2 {
		t.Fatalf("created ports = %d, want 2", len(repo.ports))
	}
	portMappings, ok := operation.Payload["portMappings"].([]map[string]any)
	if !ok || len(portMappings) != 2 {
		t.Fatalf("operation portMappings = %#v, want 2 structured mappings", operation.Payload["portMappings"])
	}
}

func TestContainerStartFailureMarksRuntimeRecordsFailed(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online"}
	service := New(repo, dockerTestPermissions(), nil)

	operation, err := service.StartContainer(context.Background(), dockerTestPrincipal(), domaindocker.ContainerStartInput{
		HostID:        "host-1",
		Name:          "Preview API",
		Image:         "nginx:alpine",
		ContainerPort: 80,
		HostPort:      18080,
	})
	if err != nil {
		t.Fatalf("StartContainer() error = %v", err)
	}
	claimed, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{WorkerID: "worker-1", AgentID: "agent-1"})
	if err != nil {
		t.Fatalf("ClaimOperation() error = %v", err)
	}
	_, err = service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID:   claimed.ID,
		WorkerID:      "worker-1",
		CallbackToken: claimed.CallbackToken,
		Status:        OperationStatusFailed,
		Payload:       map[string]any{"agentId": "agent-1", "error": "compose failed"},
		Logs:          []string{"compose failed"},
	})
	if err != nil {
		t.Fatalf("RecordOperationCallback() error = %v", err)
	}
	if repo.projects[operation.ProjectID].Status != "failed" {
		t.Fatalf("project status = %s, want failed", repo.projects[operation.ProjectID].Status)
	}
	if repo.services[operation.ProjectID+":preview-api"].Status != "failed" {
		t.Fatalf("service status = %s, want failed", repo.services[operation.ProjectID+":preview-api"].Status)
	}
	for _, port := range repo.ports {
		if port.Status != "failed" {
			t.Fatalf("port status = %s, want failed", port.Status)
		}
	}
	if repo.hosts["host-1"].AgentID != "agent-1" {
		t.Fatalf("host agentId = %q, want agent-1", repo.hosts["host-1"].AgentID)
	}
}

func TestStartContainerDoesNotLeavePartialRecordsWhenTransactionalCreateFails(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "dev-docker", Status: "online"}
	repo.failCreateOperation = errors.New("operation insert failed")
	service := New(repo, dockerTestPermissions(), nil)

	_, err := service.StartContainer(context.Background(), dockerTestPrincipal(), domaindocker.ContainerStartInput{
		HostID:        "host-1",
		Name:          "Preview API",
		Image:         "nginx:alpine",
		ContainerPort: 80,
		HostPort:      18080,
	})
	if !errors.Is(err, repo.failCreateOperation) {
		t.Fatalf("StartContainer() error = %v, want injected failure", err)
	}
	if len(repo.projects) != 0 || len(repo.services) != 0 || len(repo.ports) != 0 || len(repo.operations) != 0 {
		t.Fatalf("transactional failure left projects=%d services=%d ports=%d operations=%d", len(repo.projects), len(repo.services), len(repo.ports), len(repo.operations))
	}
}

func TestServiceActionRejectsUnsupportedExec(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.services["service-1"] = domaindocker.Service{ID: "service-1", ProjectID: "project-1", HostID: "host-1", Name: "api"}
	service := New(repo, dockerTestPermissions(), nil)

	_, err := service.ServiceAction(context.Background(), dockerTestPrincipal(), "service-1", domaindocker.ServiceActionInput{Action: "exec"})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("ServiceAction(exec) error = %v, want ErrInvalidArgument", err)
	}
	if len(repo.operations) != 0 {
		t.Fatalf("unsupported exec enqueued %d operations", len(repo.operations))
	}
}

func TestQuickCreateHostEnqueuesVirtualizationVMWhenConnectionProvided(t *testing.T) {
	repo := newMemoryDockerRepo()
	provisioner := &captureHostProvisioner{}
	service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(provisioner))

	operation, err := service.QuickCreateHost(context.Background(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{
		GuestAccess:                &sohaapi.VirtualMachineGuestAccessInput{Username: "soha", PublicKeyRefs: []string{"soha://secrets/key/versions/1"}},
		Name:                       "docker-dev-1",
		Architecture:               "arm64",
		VirtualizationConnectionID: "pve-1",
		ImageID:                    "image-1",
		FlavorID:                   "flavor-1",
		CloudInit:                  "#cloud-config\nwrite_files:\n  - path: /etc/soha-agent.yaml\n    content: |\n      host_ids:\n        - ${SOHA_DOCKER_HOST_ID}\npackages:\n  - docker.io",
		CPUCoreCount:               2,
		MemoryBytes:                4 * 1024 * 1024 * 1024,
		DiskBytes:                  40 * 1024 * 1024 * 1024,
		Network:                    "vmbr0",
		Config:                     map[string]any{"providerParams": map[string]any{"snippetStorage": "local"}},
	})
	if err != nil {
		t.Fatalf("QuickCreateHost() error = %v", err)
	}
	if provisioner.input.ConnectionID != "pve-1" || provisioner.input.Architecture != "arm64" || provisioner.input.MemoryMiB != 4096 || provisioner.input.DiskGiB != 40 {
		t.Fatalf("provisioner input = %#v", provisioner.input)
	}
	if provisioner.input.GuestAccess == nil || provisioner.input.GuestAccess.Username != "soha" {
		t.Fatal("managed guest access was not propagated")
	}
	if provisioner.input.CloudInit == "" {
		t.Fatalf("provisioner cloud-init was not propagated")
	}
	if !strings.Contains(provisioner.input.CloudInit, "host-1") || strings.Contains(provisioner.input.CloudInit, "${SOHA_DOCKER_HOST_ID}") {
		t.Fatalf("provisioner cloud-init host id was not rendered: %s", provisioner.input.CloudInit)
	}
	if provisioner.input.ProviderParams["dockerHostId"] != "host-1" || provisioner.input.ProviderParams["snippetStorage"] != "local" {
		t.Fatalf("provisioner provider params = %#v", provisioner.input.ProviderParams)
	}
	if host := repo.hosts["host-1"]; host.Architecture != "arm64" {
		t.Fatalf("created docker host architecture = %q, want arm64", host.Architecture)
	}
	if operation.Payload["architecture"] != "arm64" {
		t.Fatalf("operation architecture payload = %#v, want arm64", operation.Payload["architecture"])
	}
	if operation.Payload["cloudInitConfigured"] != true || operation.Payload["cloudInit"] != nil {
		t.Fatalf("operation cloud-init payload = %#v", operation.Payload)
	}
	if operation.Status != OperationStatusRunning {
		t.Fatalf("operation status = %s, want running", operation.Status)
	}
	if operation.Payload["virtualizationTaskId"] != "vm-task-1" {
		t.Fatalf("operation payload virtualizationTaskId = %v, want vm-task-1", operation.Payload["virtualizationTaskId"])
	}
}

func TestQuickCreateHostReturnsOperationUpdateConflict(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.failUpdateOperation = apperrors.ErrConflict
	service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(&captureHostProvisioner{}))

	_, err := service.QuickCreateHost(context.Background(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{
		Name:                       "docker-dev-1",
		Architecture:               "amd64",
		VirtualizationConnectionID: "pve-1",
		CloudInit:                  dockerQuickCreateTestCloudInit,
	})
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("QuickCreateHost() error = %v, want conflict", err)
	}
	for _, logEntry := range repo.logs["operation-1"] {
		if logEntry.Message == "virtualization VM creation task enqueued" {
			t.Fatalf("operation success log written after conflict: %#v", logEntry)
		}
	}
}

func TestQuickCreateHostBuildsDefaultDockerReadyCloudInit(t *testing.T) {
	repo := newMemoryDockerRepo()
	provisioner := &captureHostProvisioner{}
	service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(provisioner), WithRuntimeBearerToken("global-runner-token-must-not-be-used"))

	operation, err := service.QuickCreateHost(context.Background(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{
		Name:                       "docker-dev-1",
		VirtualizationConnectionID: "pve-1",
		ImageID:                    "image-1",
		Config: map[string]any{"providerParams": map[string]any{
			"controlPlaneBaseURL": "http://soha.internal:8080/",
			"runnerToken":         "host-bootstrap-token-32-characters",
			"snippetStorage":      "local",
		}},
	})
	if err != nil {
		t.Fatalf("QuickCreateHost() error = %v", err)
	}
	cloudInit := provisioner.input.CloudInit
	if !strings.Contains(cloudInit, "base_url: http://soha.internal:8080") ||
		!strings.Contains(cloudInit, "host-bootstrap-token-32-characters") ||
		strings.Contains(cloudInit, "global-runner-token-must-not-be-used") ||
		!strings.Contains(cloudInit, "host-1") ||
		!strings.Contains(cloudInit, "host_provision") ||
		!strings.Contains(cloudInit, "runtime_endpoint: http://__SOHA_VM_IP__:18080") ||
		strings.Contains(cloudInit, "${SOHA_DOCKER_HOST_ID}") {
		t.Fatalf("default cloud-init = %s", cloudInit)
	}
	if strings.Contains(cloudInit, "\npackages:") || strings.Contains(cloudInit, "\npackage_update:") {
		t.Fatalf("default cloud-init blocks agent startup with top-level package install: %s", cloudInit)
	}
	dockerInstall := strings.Index(cloudInit, "apt-get update")
	agentStart := strings.Index(cloudInit, "systemctl enable --now soha-agent")
	if dockerInstall < 0 || agentStart < 0 || dockerInstall > agentStart {
		t.Fatalf("default cloud-init should attempt docker install before starting agent: %s", cloudInit)
	}
	if !strings.Contains(cloudInit, "apk add --no-cache docker docker-cli-compose") ||
		!strings.Contains(cloudInit, "rc-update add docker default") ||
		!strings.Contains(cloudInit, "rc-service soha-agent start") ||
		!strings.Contains(cloudInit, "kubernetes:\n        enabled: false") {
		t.Fatalf("default cloud-init should support Alpine/OpenRC: %s", cloudInit)
	}
	if operation.Payload["cloudInitConfigured"] != true {
		t.Fatalf("operation payload = %#v", operation.Payload)
	}
}

func TestQuickCreateHostDoesNotPersistBootstrapSources(t *testing.T) {
	for _, field := range []string{"cloudInit", "providerParams"} {
		t.Run(field, func(t *testing.T) {
			repo := newMemoryDockerRepo()
			provisioner := &captureHostProvisioner{}
			service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(provisioner))
			bootstrap := "#cloud-config\nruncmd: [canary-bootstrap]"
			config := map[string]any{"label": "kept", "providerParams": map[string]any{"snippetStorage": "local", "runnerToken": "canary-bootstrap", "agentInstallScript": "canary-bootstrap"}}
			params, ok := config["providerParams"].(map[string]any)
			if !ok {
				t.Fatal("expected test provider parameters")
			}
			if field == "cloudInit" {
				config["cloudInit"] = bootstrap
			} else {
				params["cloudInit"] = bootstrap
			}
			_, err := service.QuickCreateHost(t.Context(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{Name: "credential-host", VirtualizationConnectionID: "pve-1", Config: config})
			if err != nil {
				t.Fatal(err)
			}
			stored, err := json.Marshal(repo.hosts["host-1"].Config)
			if err != nil || strings.Contains(string(stored), "canary-bootstrap") || !strings.Contains(string(stored), "kept") {
				t.Fatal("bootstrap was stored in public Host config or ordinary configuration lost")
			}
			if !strings.Contains(provisioner.input.CloudInit, "canary-bootstrap") || provisioner.input.ProviderParams["runnerToken"] != nil || provisioner.input.ProviderParams["cloudInit"] != nil || provisioner.input.ProviderParams["agentInstallScript"] != nil {
				t.Fatal("bootstrap encryption input or public provider parameters incorrect")
			}
			if params["runnerToken"] != "canary-bootstrap" {
				t.Fatal("caller idempotency input mutated")
			}
		})
	}
}

func TestQuickCreateHostRejectsVirtualizationWithoutBootstrap(t *testing.T) {
	repo := newMemoryDockerRepo()
	service := New(repo, dockerTestPermissions(), nil,
		WithHostProvisioner(&captureHostProvisioner{}),
		WithRuntimeBearerToken("global-runner-token-must-not-bootstrap-hosts"),
	)

	_, err := service.QuickCreateHost(context.Background(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{
		Name:                       "docker-dev-empty",
		VirtualizationConnectionID: "pve-1",
		ImageID:                    "image-1",
	})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("QuickCreateHost() error = %v, want ErrInvalidArgument", err)
	}
	if len(repo.hosts) != 0 {
		t.Fatalf("host created despite missing bootstrap: %#v", repo.hosts)
	}
}

func TestQuickCreateHostReconcilesCompletedVirtualizationTask(t *testing.T) {
	repo := newMemoryDockerRepo()
	provisioner := &captureHostProvisioner{}
	service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(provisioner))

	operation, err := service.QuickCreateHost(context.Background(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{
		Name:                       "docker-dev-1",
		VirtualizationConnectionID: "pve-1",
		ImageID:                    "image-1",
		CloudInit:                  dockerQuickCreateTestCloudInit,
		CPUCoreCount:               2,
		MemoryBytes:                4 * 1024 * 1024 * 1024,
		DiskBytes:                  40 * 1024 * 1024 * 1024,
	})
	if err != nil {
		t.Fatalf("QuickCreateHost() error = %v", err)
	}
	provisioner.tasks["vm-task-1"] = HostProvisionTask{
		ID:           "vm-task-1",
		Provider:     "pve",
		ConnectionID: "pve-1",
		Status:       OperationStatusCompleted,
		VMID:         "vm-1",
		VMName:       "docker-dev-1",
		Result:       map[string]any{"vmId": "vm-1", "name": "docker-dev-1", "ipAddress": "10.0.0.21", "architecture": "arm64"},
	}

	hosts, err := service.ListHosts(context.Background(), dockerTestPrincipal(), domaindocker.HostFilter{})
	if err != nil {
		t.Fatalf("ListHosts() error = %v", err)
	}
	if hosts.Total != 1 {
		t.Fatalf("hosts total = %d, want 1", hosts.Total)
	}
	host := hosts.Items[0]
	if host.Status != "provisioned_waiting_agent" || host.VMID != "vm-1" || host.VMName != "docker-dev-1" || host.IPAddress != "10.0.0.21" || host.Architecture != "arm64" {
		t.Fatalf("host after reconcile = %#v", host)
	}
	updated := repo.operations[operation.ID]
	if updated.Status != OperationStatusRunning || updated.FinishedAt != nil {
		t.Fatalf("operation after reconcile = %#v, want running without finishedAt", updated)
	}
	if updated.Result["virtualizationTaskStatus"] != OperationStatusCompleted || updated.Result["vmId"] != "vm-1" || updated.Result["hostProvisionStage"] != "vm_created" {
		t.Fatalf("operation result after reconcile = %#v", updated.Result)
	}
	if host.Config["hostProvisionStage"] != "vm_created" {
		t.Fatalf("host config after reconcile = %#v", host.Config)
	}
}

func TestQuickCreateHostClaimReconcilesCompletedVirtualizationTask(t *testing.T) {
	repo := newMemoryDockerRepo()
	provisioner := &captureHostProvisioner{}
	service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(provisioner))

	operation, err := service.QuickCreateHost(context.Background(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{
		Name:                       "docker-dev-claim",
		VirtualizationConnectionID: "pve-1",
		ImageID:                    "image-1",
		CloudInit:                  dockerQuickCreateTestCloudInit,
	})
	if err != nil {
		t.Fatalf("QuickCreateHost() error = %v", err)
	}
	provisioner.tasks["vm-task-1"] = HostProvisionTask{
		ID:           "vm-task-1",
		Provider:     "pve",
		ConnectionID: "pve-1",
		Status:       OperationStatusCompleted,
		VMID:         "vm-1",
		VMName:       "docker-dev-claim",
		Result:       map[string]any{"vmId": "vm-1", "name": "docker-dev-claim", "ipAddress": "10.0.0.22"},
	}

	claimed, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{
		WorkerID:       "worker-1",
		AgentID:        "agent-1",
		OperationKinds: []string{OperationKindHostProvision},
	})
	if err != nil {
		t.Fatalf("ClaimOperation() error = %v", err)
	}
	if claimed.ID != operation.ID || claimed.Status != OperationStatusRunning || claimed.ClaimedByWorkerID != "worker-1" {
		t.Fatalf("claimed operation = %#v, want running operation %s claimed by worker-1", claimed, operation.ID)
	}
	if claimed.Result["hostProvisionStage"] != "vm_created" || claimed.Result["vmId"] != "vm-1" {
		t.Fatalf("claimed operation result = %#v", claimed.Result)
	}
	host := repo.hosts["host-1"]
	if host.Status != HostStatusAgentRegistered || host.AgentID != "agent-1" || host.VMID != "vm-1" || host.IPAddress != "10.0.0.22" {
		t.Fatalf("host after claim = %#v", host)
	}
}

func TestHostProvisionRunnerClaimAndCallbackTracksAgentStages(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.hosts["host-1"] = domaindocker.Host{ID: "host-1", Name: "docker-dev-1", Status: "provisioned_waiting_agent", Config: map[string]any{"hostProvisionStage": "vm_created"}}
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := service.enqueueOperation(context.Background(), dockerTestPrincipal(), OperationKindHostProvision, "host-1", "", "", map[string]any{"hostProvisionStage": "vm_created"})
	if err != nil {
		t.Fatalf("enqueueOperation() error = %v", err)
	}

	claimed, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{
		WorkerID:       "worker-1",
		AgentID:        "agent-1",
		HostIDs:        []string{"host-1"},
		OperationKinds: []string{OperationKindHostProvision},
	})
	if err != nil {
		t.Fatalf("ClaimOperation() error = %v", err)
	}
	if claimed.ID != operation.ID || repo.hosts["host-1"].Status != HostStatusAgentRegistered || repo.hosts["host-1"].Config["hostProvisionStage"] != HostStatusAgentRegistered {
		t.Fatalf("claimed operation=%#v host=%#v", claimed, repo.hosts["host-1"])
	}

	running, err := service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID:   claimed.ID,
		WorkerID:      "worker-1",
		CallbackToken: claimed.CallbackToken,
		Status:        OperationStatusRunning,
		Payload:       map[string]any{"agentId": "agent-1", "agentVersion": "0.1.0", "endpoint": "http://10.0.0.21:2375", "ipAddress": "10.0.0.21"},
		Logs:          []string{"installing docker runtime"},
	})
	if err != nil {
		t.Fatalf("RecordOperationCallback(running) error = %v", err)
	}
	if running.Status != OperationStatusRunning || running.Result["hostProvisionStage"] != HostStatusAgentBootstrap {
		t.Fatalf("running callback operation = %#v", running)
	}
	host := repo.hosts["host-1"]
	if host.Status != HostStatusAgentBootstrap || host.Config["hostProvisionStage"] != HostStatusAgentBootstrap || host.Config["hostProvisionStatus"] != HostStatusAgentBootstrap {
		t.Fatalf("host after running callback = %#v", host)
	}

	completed, err := service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID:   claimed.ID,
		WorkerID:      "worker-1",
		CallbackToken: claimed.CallbackToken,
		Status:        OperationStatusCompleted,
		Payload:       map[string]any{"agentId": "agent-1", "dockerVersion": "26.1.0", "composeVersion": "v2.27.0", "architecture": "arm64"},
		Logs:          []string{"docker runtime ready"},
	})
	if err != nil {
		t.Fatalf("RecordOperationCallback(completed) error = %v", err)
	}
	if completed.Status != OperationStatusCompleted || completed.Result["hostProvisionStage"] != HostStatusDockerReady {
		t.Fatalf("completed callback operation = %#v", completed)
	}
	host = repo.hosts["host-1"]
	if host.Status != HostStatusDockerReady || host.Config["hostProvisionStage"] != HostStatusDockerReady || host.Config["hostProvisionStatus"] != HostStatusDockerReady || host.DockerVersion != "26.1.0" {
		t.Fatalf("host after completed callback = %#v", host)
	}
}

func TestQuickCreateHostReconcilesFailedVirtualizationTask(t *testing.T) {
	repo := newMemoryDockerRepo()
	provisioner := &captureHostProvisioner{}
	service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(provisioner))

	operation, err := service.QuickCreateHost(context.Background(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{
		Name:                       "docker-dev-failed",
		VirtualizationConnectionID: "pve-1",
		ImageID:                    "image-1",
		CloudInit:                  dockerQuickCreateTestCloudInit,
	})
	if err != nil {
		t.Fatalf("QuickCreateHost() error = %v", err)
	}
	provisioner.tasks["vm-task-1"] = HostProvisionTask{
		ID:           "vm-task-1",
		Provider:     "pve",
		ConnectionID: "pve-1",
		Status:       OperationStatusFailed,
		Result:       map[string]any{"error": "pve api returned status 400"},
	}

	_, err = service.ListOperations(context.Background(), dockerTestPrincipal(), domaindocker.OperationFilter{})
	if err != nil {
		t.Fatalf("ListOperations() error = %v", err)
	}
	host := repo.hosts["host-1"]
	if host.Status != "degraded" {
		t.Fatalf("host status = %s, want degraded", host.Status)
	}
	updated := repo.operations[operation.ID]
	if updated.Status != OperationStatusFailed || updated.FinishedAt == nil {
		t.Fatalf("operation after reconcile = %#v", updated)
	}
	if updated.Result["message"] != "pve api returned status 400" {
		t.Fatalf("operation result message = %#v", updated.Result)
	}
}

func TestCancelHostProvisionCancelsVirtualizationTask(t *testing.T) {
	repo := newMemoryDockerRepo()
	provisioner := &captureHostProvisioner{}
	service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(provisioner))

	operation, err := service.QuickCreateHost(context.Background(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{
		Name:                       "docker-dev-cancel",
		VirtualizationConnectionID: "pve-1",
		ImageID:                    "image-1",
		CloudInit:                  dockerQuickCreateTestCloudInit,
	})
	if err != nil {
		t.Fatalf("QuickCreateHost() error = %v", err)
	}

	canceled, err := service.CancelOperation(context.Background(), dockerTestPrincipal(), operation.ID)
	if err != nil {
		t.Fatalf("CancelOperation() error = %v", err)
	}
	if canceled.Status != OperationStatusCanceling || canceled.FinishedAt != nil {
		t.Fatalf("canceled operation = %#v", canceled)
	}
	if len(provisioner.canceledIDs) != 1 || provisioner.canceledIDs[0] != "vm-task-1" {
		t.Fatalf("canceled virtualization task ids = %#v", provisioner.canceledIDs)
	}
	if task := provisioner.tasks["vm-task-1"]; task.Status != OperationStatusCanceled {
		t.Fatalf("linked virtualization task after cancel = %#v", task)
	}
	if canceled.Result["virtualizationTaskStatus"] != OperationStatusCanceled {
		t.Fatalf("canceled operation result = %#v", canceled.Result)
	}
	unknown, err := service.GetOperation(context.Background(), dockerTestPrincipal(), operation.ID)
	if err != nil || unknown.Status != OperationStatusCanceling || unknown.Result["cancellationAcknowledged"] == true {
		t.Fatalf("legacy VM cancellation prematurely acknowledged: %+v %v", unknown, err)
	}
	task := provisioner.tasks["vm-task-1"]
	task.VMID = "retained-vm"
	task.Result["cancellationConfirmed"] = true
	provisioner.tasks[task.ID] = task
	confirmed, err := service.GetOperation(context.Background(), dockerTestPrincipal(), operation.ID)
	if err != nil || confirmed.Status != OperationStatusCanceled || confirmed.Result["cancellationAcknowledged"] != true || repo.hosts[operation.HostID].VMID != "retained-vm" {
		t.Fatalf("VM cancellation receipt not propagated: %+v %v", confirmed, err)
	}
}

func TestHostProvisionVMReceiptDoesNotAcknowledgeActiveRunnerCancellation(t *testing.T) {
	repo := newMemoryDockerRepo()
	provisioner := &captureHostProvisioner{tasks: map[string]HostProvisionTask{"vm-task": {ID: "vm-task", Status: OperationStatusCompleted}}}
	service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(provisioner))
	item := domaindocker.Operation{ID: "operation", OperationKind: OperationKindHostProvision, Status: OperationStatusCanceling, ClaimedByWorkerID: "agent", Payload: map[string]any{"virtualizationTaskId": "vm-task"}}
	repo.operations[item.ID] = item
	service.reconcileHostProvisionOperation(context.Background(), provisioner, item)
	if stored := repo.operations[item.ID]; stored.Status != OperationStatusCanceling || stored.Result["cancellationAcknowledged"] == true {
		t.Fatalf("VM completion acknowledged a still-active runner: %+v", stored)
	}
}

func TestRetryHostProvisionRetriesVirtualizationTask(t *testing.T) {
	repo := newMemoryDockerRepo()
	provisioner := &captureHostProvisioner{}
	service := New(repo, dockerTestPermissions(), nil, WithHostProvisioner(provisioner))

	operation, err := service.QuickCreateHost(context.Background(), dockerTestPrincipal(), domaindocker.QuickCreateHostInput{
		Name:                       "docker-dev-retry",
		VirtualizationConnectionID: "pve-1",
		ImageID:                    "image-1",
		CloudInit:                  dockerQuickCreateTestCloudInit,
	})
	if err != nil {
		t.Fatalf("QuickCreateHost() error = %v", err)
	}
	provisioner.tasks["vm-task-1"] = HostProvisionTask{
		ID:           "vm-task-1",
		Provider:     "pve",
		ConnectionID: "pve-1",
		Status:       OperationStatusFailed,
		Result:       map[string]any{"error": "pve api returned status 400"},
	}
	if _, err := service.ListOperations(context.Background(), dockerTestPrincipal(), domaindocker.OperationFilter{}); err != nil {
		t.Fatalf("ListOperations() error = %v", err)
	}
	if failed := repo.operations[operation.ID]; failed.Status != OperationStatusFailed {
		t.Fatalf("operation before retry = %#v", failed)
	}
	provisioner.retryErr = apperrors.ErrConflict
	if _, err := service.RetryOperation(context.Background(), dockerTestPrincipal(), operation.ID); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("VM retry rejection was hidden: %v", err)
	}
	if repo.operations[operation.ID].Status != OperationStatusFailed {
		t.Fatal("parent enqueued despite rejected VM retry")
	}
	provisioner.retryErr = nil

	retried, err := service.RetryOperation(context.Background(), dockerTestPrincipal(), operation.ID)
	if err != nil {
		t.Fatalf("RetryOperation() error = %v", err)
	}
	if retried.Status != OperationStatusQueued || retried.FinishedAt != nil {
		t.Fatalf("retried operation = %#v", retried)
	}
	if len(provisioner.retriedIDs) != 1 || provisioner.retriedIDs[0] != "vm-task-1" {
		t.Fatalf("retried virtualization task ids = %#v", provisioner.retriedIDs)
	}
	if task := provisioner.tasks["vm-task-1"]; task.Status != OperationStatusQueued {
		t.Fatalf("linked virtualization task after retry = %#v", task)
	}
	if retried.Result["virtualizationTaskStatus"] != OperationStatusQueued {
		t.Fatalf("retried operation result = %#v", retried.Result)
	}
}

func dockerTestPermissions() *appaccess.PermissionResolver {
	return appaccess.NewPermissionResolver(dockerTestRoleReader{matrix: map[string][]string{
		"admin": {
			appaccess.PermDockerOverviewView,
			appaccess.PermDockerHostsView,
			appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "delete"),
			appaccess.PermDockerProjectsView,
			appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "delete"),
			appaccess.PermDockerProjectsDeploy,
			appaccess.PermDockerServicesView,
			appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "start"),
			appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "stop"),
			appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "restart"),
			appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "logs"),
			appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "terminal"),
			appaccess.PermDockerPortsView,
			appaccess.ManagedActionPermission(appaccess.PermDockerPortsManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermDockerPortsManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermDockerPortsManage, "delete"),
			appaccess.PermDockerOperationsView,
			appaccess.ManagedActionPermission(appaccess.PermDockerOperationsManage, "cancel"),
			appaccess.ManagedActionPermission(appaccess.PermDockerOperationsManage, "claim"),
			appaccess.ManagedActionPermission(appaccess.PermDockerOperationsManage, "retry"),
		},
	}})
}

func dockerTestPrincipal() domainidentity.Principal {
	return domainidentity.Principal{UserID: "admin", UserName: "Admin", Roles: []string{"admin"}}
}

type dockerTestRoleReader struct {
	matrix map[string][]string
}

func (r dockerTestRoleReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return r.matrix, nil
}

type captureDockerOperations struct {
	entries []domainoperation.Entry
}

type captureDockerAudit struct {
	entries []domainaudit.Entry
}

func (c *captureDockerOperations) Record(_ context.Context, entry domainoperation.Entry) error {
	c.entries = append(c.entries, entry)
	return nil
}

func (c *captureDockerAudit) Record(_ context.Context, entry domainaudit.Entry) error {
	c.entries = append(c.entries, entry)
	return nil
}

type captureHostProvisioner struct {
	retryErr    error
	input       HostProvisionInput
	tasks       map[string]HostProvisionTask
	canceledIDs []string
	retriedIDs  []string
}

func (c *captureHostProvisioner) ProvisionDockerHost(_ context.Context, _ domainidentity.Principal, input HostProvisionInput) (HostProvisionTask, error) {
	c.input = input
	task := HostProvisionTask{ID: "vm-task-1", Provider: "pve", ConnectionID: input.ConnectionID, Status: OperationStatusQueued}
	if c.tasks == nil {
		c.tasks = map[string]HostProvisionTask{}
	}
	c.tasks[task.ID] = task
	return task, nil
}

func (c *captureHostProvisioner) GetProvisionTask(_ context.Context, taskID string) (HostProvisionTask, error) {
	if c.tasks == nil {
		return HostProvisionTask{}, apperrors.ErrNotFound
	}
	task, ok := c.tasks[taskID]
	if !ok {
		return HostProvisionTask{}, apperrors.ErrNotFound
	}
	return task, nil
}

func (c *captureHostProvisioner) CancelProvisionTask(_ context.Context, _ domainidentity.Principal, taskID string) (HostProvisionTask, error) {
	task, err := c.GetProvisionTask(context.Background(), taskID)
	if err != nil {
		return HostProvisionTask{}, err
	}
	task.Status = OperationStatusCanceled
	task.Result = mergeMap(task.Result, map[string]any{"message": "operation canceled"})
	c.tasks[taskID] = task
	c.canceledIDs = append(c.canceledIDs, taskID)
	return task, nil
}

func (c *captureHostProvisioner) RetryProvisionTask(_ context.Context, _ domainidentity.Principal, taskID string) (HostProvisionTask, error) {
	if c.retryErr != nil {
		return HostProvisionTask{}, c.retryErr
	}
	task, err := c.GetProvisionTask(context.Background(), taskID)
	if err != nil {
		return HostProvisionTask{}, err
	}
	task.Status = OperationStatusQueued
	task.Result = mergeMap(task.Result, map[string]any{"message": "operation queued for retry"})
	c.tasks[taskID] = task
	c.retriedIDs = append(c.retriedIDs, taskID)
	return task, nil
}

type memoryDockerRepo struct {
	projectReceipts     map[string]domaindocker.Project
	projectDigests      map[string]string
	installMu           sync.Mutex
	hosts               map[string]domaindocker.Host
	projects            map[string]domaindocker.Project
	services            map[string]domaindocker.Service
	ports               map[string]domaindocker.PortMapping
	operations          map[string]domaindocker.Operation
	installations       map[string]domaindocker.HostAgentInstallationState
	logs                map[string][]domaindocker.OperationLog
	failCreateOperation error
	failUpdateOperation error
}

func newMemoryDockerRepo() *memoryDockerRepo {
	return &memoryDockerRepo{
		hosts:         map[string]domaindocker.Host{},
		projects:      map[string]domaindocker.Project{},
		services:      map[string]domaindocker.Service{},
		ports:         map[string]domaindocker.PortMapping{},
		operations:    map[string]domaindocker.Operation{},
		installations: map[string]domaindocker.HostAgentInstallationState{},
		logs:          map[string][]domaindocker.OperationLog{},
	}
}

func (r *memoryDockerRepo) ListHosts(_ context.Context, filter domaindocker.HostFilter) ([]domaindocker.Host, error) {
	items := make([]domaindocker.Host, 0, len(r.hosts))
	for _, item := range r.hosts {
		if filter.Status != "" && item.Status != filter.Status {
			continue
		}
		if filter.Environment != "" && item.Environment != filter.Environment {
			continue
		}
		if filter.Architecture != "" && item.Architecture != filter.Architecture {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryDockerRepo) CountHosts(ctx context.Context, filter domaindocker.HostFilter) (int, error) {
	items, err := r.ListHosts(ctx, filter)
	return len(items), err
}

func (r *memoryDockerRepo) GetHost(_ context.Context, id string) (domaindocker.Host, error) {
	item, ok := r.hosts[id]
	if !ok {
		return domaindocker.Host{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (r *memoryDockerRepo) CreateHost(_ context.Context, input domaindocker.HostInput) (domaindocker.Host, error) {
	item := domaindocker.Host{
		ID:                         nextDockerID("host", len(r.hosts)),
		Name:                       input.Name,
		Status:                     firstNonEmpty(input.Status, "pending"),
		Endpoint:                   input.Endpoint,
		AgentID:                    input.AgentID,
		AgentVersion:               input.AgentVersion,
		DockerVersion:              input.DockerVersion,
		ComposeVersion:             input.ComposeVersion,
		Architecture:               input.Architecture,
		Environment:                input.Environment,
		Owner:                      input.Owner,
		Team:                       input.Team,
		VirtualizationConnectionID: input.VirtualizationConnectionID,
		VMID:                       input.VMID,
		VMName:                     input.VMName,
		IPAddress:                  input.IPAddress,
		CPUCoreCount:               input.CPUCoreCount,
		MemoryBytes:                input.MemoryBytes,
		DiskBytes:                  input.DiskBytes,
		AvailablePortStart:         input.AvailablePortStart,
		AvailablePortEnd:           input.AvailablePortEnd,
		Labels:                     input.Labels,
		Config:                     input.Config,
		CreatedAt:                  time.Now().UTC(),
		UpdatedAt:                  time.Now().UTC(),
	}
	r.hosts[item.ID] = item
	return item, nil
}

func (r *memoryDockerRepo) UpdateHost(_ context.Context, id string, input domaindocker.HostInput) (domaindocker.Host, error) {
	item, ok := r.hosts[id]
	if !ok {
		return domaindocker.Host{}, apperrors.ErrNotFound
	}
	item.Name = input.Name
	item.Status = firstNonEmpty(input.Status, item.Status)
	item.Endpoint = input.Endpoint
	item.AgentID = input.AgentID
	item.DockerVersion = input.DockerVersion
	item.ComposeVersion = input.ComposeVersion
	item.Architecture = input.Architecture
	item.Environment = input.Environment
	item.Owner = input.Owner
	item.Team = input.Team
	item.VirtualizationConnectionID = input.VirtualizationConnectionID
	item.VMID = input.VMID
	item.VMName = input.VMName
	item.IPAddress = input.IPAddress
	item.CPUCoreCount = input.CPUCoreCount
	item.MemoryBytes = input.MemoryBytes
	item.DiskBytes = input.DiskBytes
	item.AvailablePortStart = input.AvailablePortStart
	item.AvailablePortEnd = input.AvailablePortEnd
	r.hosts[id] = item
	return item, nil
}

func (r *memoryDockerRepo) HeartbeatHost(_ context.Context, id, agentID string) error {
	item, ok := r.hosts[id]
	if !ok {
		return apperrors.ErrNotFound
	}
	now := time.Now().UTC()
	item.AgentID, item.LastHeartbeatAt = agentID, &now
	r.hosts[id] = item
	return nil
}

func (r *memoryDockerRepo) TouchHostRuntime(_ context.Context, id string, input domaindocker.HostInput) (domaindocker.Host, error) {
	item, ok := r.hosts[id]
	if !ok {
		return domaindocker.Host{}, apperrors.ErrNotFound
	}
	if input.Status != "" {
		item.Status = input.Status
	}
	if input.AgentID != "" {
		item.AgentID = input.AgentID
	}
	if input.AgentVersion != "" {
		item.AgentVersion = input.AgentVersion
	}
	if input.DockerVersion != "" {
		item.DockerVersion = input.DockerVersion
	}
	if input.ComposeVersion != "" {
		item.ComposeVersion = input.ComposeVersion
	}
	if input.Architecture != "" {
		item.Architecture = input.Architecture
	}
	if input.Endpoint != "" {
		item.Endpoint = input.Endpoint
	}
	if input.IPAddress != "" {
		item.IPAddress = input.IPAddress
	}
	if input.VMID != "" {
		item.VMID = input.VMID
	}
	if input.VMName != "" {
		item.VMName = input.VMName
	}
	if input.Config != nil {
		item.Config = mergeMap(item.Config, input.Config)
	}
	now := time.Now().UTC()
	item.LastHeartbeatAt = &now
	r.hosts[id] = item
	return item, nil
}

func (r *memoryDockerRepo) DeleteHost(_ context.Context, id string) error {
	delete(r.hosts, id)
	return nil
}

func (r *memoryDockerRepo) ListProjects(context.Context, domaindocker.ProjectFilter) ([]domaindocker.Project, error) {
	items := make([]domaindocker.Project, 0, len(r.projects))
	for _, item := range r.projects {
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryDockerRepo) CountProjects(ctx context.Context, filter domaindocker.ProjectFilter) (int, error) {
	items, err := r.ListProjects(ctx, filter)
	return len(items), err
}

func (r *memoryDockerRepo) GetProject(_ context.Context, id string) (domaindocker.Project, error) {
	item, ok := r.projects[id]
	if !ok {
		return domaindocker.Project{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (r *memoryDockerRepo) CreateProject(_ context.Context, input domaindocker.ProjectInput) (domaindocker.Project, error) {
	item := domaindocker.Project{ID: firstNonEmpty(input.ID, nextDockerID("project", len(r.projects))), HostID: input.HostID, Name: input.Name, Slug: firstNonEmpty(input.Slug, input.Name), SourceKind: input.SourceKind, ComposeContent: input.ComposeContent, EnvContent: input.EnvContent, Status: firstNonEmpty(input.Status, "draft"), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	r.projects[item.ID] = item
	return item, nil
}

func (r *memoryDockerRepo) UpdateProject(_ context.Context, id string, input domaindocker.ProjectInput) (domaindocker.Project, error) {
	item, ok := r.projects[id]
	if !ok {
		return domaindocker.Project{}, apperrors.ErrNotFound
	}
	item.HostID = input.HostID
	item.Name = input.Name
	item.ComposeContent = input.ComposeContent
	item.EnvContent = input.EnvContent
	item.Status = firstNonEmpty(input.Status, item.Status)
	r.projects[id] = item
	return item, nil
}

func (r *memoryDockerRepo) UpdateProjectRuntime(_ context.Context, id string, status string, desiredState string, lastDeployedAt *time.Time) (domaindocker.Project, error) {
	item, ok := r.projects[id]
	if !ok {
		return domaindocker.Project{}, apperrors.ErrNotFound
	}
	if status != "" {
		item.Status = status
	}
	if desiredState != "" {
		item.DesiredState = desiredState
	}
	if lastDeployedAt != nil {
		item.LastDeployedAt = lastDeployedAt
	}
	r.projects[id] = item
	return item, nil
}

func (r *memoryDockerRepo) DeleteProject(_ context.Context, id string) error {
	delete(r.projects, id)
	return nil
}

func (r *memoryDockerRepo) ListServices(context.Context, domaindocker.ServiceFilter) ([]domaindocker.Service, error) {
	items := make([]domaindocker.Service, 0, len(r.services))
	for _, item := range r.services {
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryDockerRepo) CountServices(ctx context.Context, filter domaindocker.ServiceFilter) (int, error) {
	items, err := r.ListServices(ctx, filter)
	return len(items), err
}

func (r *memoryDockerRepo) GetService(_ context.Context, id string) (domaindocker.Service, error) {
	item, ok := r.services[id]
	if !ok {
		return domaindocker.Service{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (r *memoryDockerRepo) UpsertService(_ context.Context, input domaindocker.ServiceInput) (domaindocker.Service, error) {
	id := input.ID
	if id == "" {
		id = input.ProjectID + ":" + input.Name
	}
	item := domaindocker.Service{ID: id, ProjectID: input.ProjectID, HostID: input.HostID, Name: input.Name, Image: input.Image, Status: firstNonEmpty(input.Status, "unknown"), CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	r.services[id] = item
	return item, nil
}

func (r *memoryDockerRepo) DeleteService(_ context.Context, id string) error {
	delete(r.services, id)
	return nil
}

func (r *memoryDockerRepo) ListPortMappings(context.Context, domaindocker.PortMappingFilter) ([]domaindocker.PortMapping, error) {
	items := make([]domaindocker.PortMapping, 0, len(r.ports))
	for _, item := range r.ports {
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryDockerRepo) CountPortMappings(ctx context.Context, filter domaindocker.PortMappingFilter) (int, error) {
	items, err := r.ListPortMappings(ctx, filter)
	return len(items), err
}

func (r *memoryDockerRepo) GetPortMapping(_ context.Context, id string) (domaindocker.PortMapping, error) {
	item, ok := r.ports[id]
	if !ok {
		return domaindocker.PortMapping{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (r *memoryDockerRepo) CreatePortMapping(_ context.Context, input domaindocker.PortMappingInput) (domaindocker.PortMapping, error) {
	item := domaindocker.PortMapping{ID: nextDockerID("port", len(r.ports)), HostID: input.HostID, ProjectID: input.ProjectID, ServiceID: input.ServiceID, Name: input.Name, HostIP: input.HostIP, HostPort: input.HostPort, ContainerPort: input.ContainerPort, Protocol: firstNonEmpty(input.Protocol, "tcp"), ExposureScope: firstNonEmpty(input.ExposureScope, "internal"), Status: firstNonEmpty(input.Status, "active"), DomainName: input.DomainName, DomainScheme: input.DomainScheme, DomainTLSEnabled: input.DomainTLSEnabled, AccessURL: input.AccessURL}
	if input.ID != "" {
		item.ID = input.ID
	}
	r.ports[item.ID] = item
	return item, nil
}

func (r *memoryDockerRepo) UpdatePortMapping(_ context.Context, id string, input domaindocker.PortMappingInput) (domaindocker.PortMapping, error) {
	item, ok := r.ports[id]
	if !ok {
		return domaindocker.PortMapping{}, apperrors.ErrNotFound
	}
	item.Name = input.Name
	item.HostID = input.HostID
	item.ProjectID = input.ProjectID
	item.ServiceID = input.ServiceID
	item.HostIP = input.HostIP
	item.HostPort = input.HostPort
	item.ContainerPort = input.ContainerPort
	item.Protocol = firstNonEmpty(input.Protocol, item.Protocol)
	item.ExposureScope = firstNonEmpty(input.ExposureScope, item.ExposureScope)
	item.Status = firstNonEmpty(input.Status, item.Status)
	item.DomainName = input.DomainName
	item.DomainScheme = input.DomainScheme
	item.DomainTLSEnabled = input.DomainTLSEnabled
	item.AccessURL = input.AccessURL
	item.Owner = input.Owner
	item.ExpiresAt = input.ExpiresAt
	item.Config = mergeMap(item.Config, input.Config)
	r.ports[id] = item
	return item, nil
}

func (r *memoryDockerRepo) DeletePortMapping(_ context.Context, id string) error {
	delete(r.ports, id)
	return nil
}

func (r *memoryDockerRepo) CreateContainerStart(ctx context.Context, input domaindocker.ContainerStartCreateInput) (domaindocker.ContainerStartCreateResult, error) {
	snapshotProjects := cloneDockerMap(r.projects)
	snapshotServices := cloneDockerMap(r.services)
	snapshotPorts := cloneDockerMap(r.ports)
	snapshotOperations := cloneDockerMap(r.operations)
	project, err := r.CreateProject(ctx, input.Project)
	if err != nil {
		return domaindocker.ContainerStartCreateResult{}, err
	}
	serviceInput := input.Service
	serviceInput.ProjectID = project.ID
	if serviceInput.HostID == "" {
		serviceInput.HostID = project.HostID
	}
	service, err := r.UpsertService(ctx, serviceInput)
	if err != nil {
		r.projects = snapshotProjects
		r.services = snapshotServices
		r.ports = snapshotPorts
		r.operations = snapshotOperations
		return domaindocker.ContainerStartCreateResult{}, err
	}
	portInputs := append([]domaindocker.PortMappingInput(nil), input.PortMappings...)
	if len(portInputs) == 0 {
		portInputs = append(portInputs, input.PortMapping)
	}
	ports := make([]domaindocker.PortMapping, 0, len(portInputs))
	for _, portInput := range portInputs {
		portInput.ProjectID = project.ID
		portInput.ServiceID = service.ID
		if portInput.HostID == "" {
			portInput.HostID = project.HostID
		}
		port, err := r.CreatePortMapping(ctx, portInput)
		if err != nil {
			r.projects = snapshotProjects
			r.services = snapshotServices
			r.ports = snapshotPorts
			r.operations = snapshotOperations
			return domaindocker.ContainerStartCreateResult{}, err
		}
		ports = append(ports, port)
	}
	operationInput := input.Operation
	operationInput.ProjectID = project.ID
	operationInput.ServiceID = service.ID
	if operationInput.HostID == "" {
		operationInput.HostID = project.HostID
	}
	operation, err := r.CreateOperation(ctx, operationInput)
	if err != nil {
		r.projects = snapshotProjects
		r.services = snapshotServices
		r.ports = snapshotPorts
		r.operations = snapshotOperations
		return domaindocker.ContainerStartCreateResult{}, err
	}
	result := domaindocker.ContainerStartCreateResult{Project: project, Service: service, PortMappings: ports, Operation: operation}
	if len(ports) > 0 {
		result.PortMapping = ports[0]
	}
	return result, nil
}

func (r *memoryDockerRepo) CreateOperation(_ context.Context, input domaindocker.OperationInput) (domaindocker.Operation, error) {
	if r.failCreateOperation != nil {
		return domaindocker.Operation{}, r.failCreateOperation
	}
	item := domaindocker.Operation{ID: firstNonEmpty(input.ID, nextDockerID("operation", len(r.operations))), HostID: input.HostID, ProjectID: input.ProjectID, ServiceID: input.ServiceID, OperationKind: input.OperationKind, Status: firstNonEmpty(input.Status, "queued"), RequestedBy: input.RequestedBy, ExecutionAuthorization: input.ExecutionAuthorization, Payload: input.Payload, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if _, exists := r.operations[item.ID]; exists {
		return domaindocker.Operation{}, apperrors.ErrConflict
	}
	r.operations[item.ID] = item
	return item, nil
}

func (r *memoryDockerRepo) CreateHostAgentInstallation(ctx context.Context, input domaindocker.OperationInput, state domaindocker.HostAgentInstallationState) (domaindocker.Operation, error) {
	r.installMu.Lock()
	defer r.installMu.Unlock()
	operation, err := r.CreateOperation(ctx, input)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	state.OperationID = operation.ID
	state.HostID = operation.HostID
	state.CreatedAt = operation.CreatedAt
	state.UpdatedAt = operation.UpdatedAt
	r.installations[operation.ID] = state
	return operation, nil
}

func (r *memoryDockerRepo) ConsumeHostAgentInstallTicket(_ context.Context, operationID, downloadTokenHash, enrollmentTokenHash string, enrollmentExpiresAt, now time.Time) (domaindocker.HostAgentInstallationState, error) {
	r.installMu.Lock()
	defer r.installMu.Unlock()
	state, ok := r.installations[operationID]
	if !ok || state.DownloadTokenHash != downloadTokenHash {
		return domaindocker.HostAgentInstallationState{}, apperrors.ErrNotFound
	}
	if state.DownloadedAt != nil || !now.Before(state.DownloadExpiresAt) {
		return domaindocker.HostAgentInstallationState{}, domaindocker.ErrHostAgentInstallationExpired
	}
	state.DownloadedAt = timePointer(now)
	state.EnrollmentTokenHash = enrollmentTokenHash
	state.EnrollmentExpiresAt = timePointer(enrollmentExpiresAt)
	state.UpdatedAt = now
	r.installations[operationID] = state
	return state, nil
}

func (r *memoryDockerRepo) ExchangeHostAgentEnrollment(_ context.Context, input domaindocker.HostAgentEnrollmentExchange) (domaindocker.HostAgentInstallationState, error) {
	r.installMu.Lock()
	defer r.installMu.Unlock()
	state, ok := r.installations[input.OperationID]
	if !ok {
		return domaindocker.HostAgentInstallationState{}, apperrors.ErrNotFound
	}
	if state.EnrolledAt != nil {
		return domaindocker.HostAgentInstallationState{}, domaindocker.ErrHostAgentEnrollmentConsumed
	}
	if state.DownloadedAt == nil || state.EnrollmentTokenHash != input.EnrollmentTokenHash {
		return domaindocker.HostAgentInstallationState{}, apperrors.ErrNotFound
	}
	if state.EnrollmentExpiresAt == nil || !input.EnrolledAt.Before(*state.EnrollmentExpiresAt) {
		return domaindocker.HostAgentInstallationState{}, domaindocker.ErrHostAgentInstallationExpired
	}
	for id, candidate := range r.installations {
		if id != input.OperationID && candidate.HostID == state.HostID && candidate.RuntimeTokenHash != "" && candidate.RevokedAt == nil {
			candidate.RevokedAt = timePointer(input.EnrolledAt)
			r.installations[id] = candidate
		}
	}
	state.EnrolledAt = timePointer(input.EnrolledAt)
	state.AgentID = input.AgentID
	state.AgentTokenCiphertext = input.AgentTokenCiphertext
	state.RuntimeTokenHash = input.RuntimeTokenHash
	state.UpdatedAt = input.EnrolledAt
	r.installations[input.OperationID] = state
	return state, nil
}

func (r *memoryDockerRepo) GetHostAgentInstallationByRuntimeTokenHash(_ context.Context, runtimeTokenHash string) (domaindocker.HostAgentInstallationState, error) {
	r.installMu.Lock()
	defer r.installMu.Unlock()
	for _, state := range r.installations {
		if state.RuntimeTokenHash == runtimeTokenHash && state.EnrolledAt != nil && state.RevokedAt == nil {
			return state, nil
		}
	}
	return domaindocker.HostAgentInstallationState{}, apperrors.ErrNotFound
}

func (r *memoryDockerRepo) GetActiveHostAgentInstallation(_ context.Context, hostID string) (domaindocker.HostAgentInstallationState, error) {
	r.installMu.Lock()
	defer r.installMu.Unlock()
	for _, state := range r.installations {
		if state.HostID == hostID && state.EnrolledAt != nil && state.RevokedAt == nil {
			return state, nil
		}
	}
	return domaindocker.HostAgentInstallationState{}, apperrors.ErrNotFound
}

func timePointer(value time.Time) *time.Time {
	return &value
}

func (r *memoryDockerRepo) UpdateOperation(_ context.Context, item domaindocker.Operation) (domaindocker.Operation, error) {
	if r.failUpdateOperation != nil {
		return domaindocker.Operation{}, r.failUpdateOperation
	}
	r.operations[item.ID] = item
	return item, nil
}

func (r *memoryDockerRepo) ClaimOperation(_ context.Context, workerID string, agentID string, hostIDs []string, operationKinds []string, callbackToken string, now time.Time) (domaindocker.Operation, error) {
	for id, item := range r.operations {
		if !containsOrEmpty(hostIDs, item.HostID) || !containsOrEmpty(operationKinds, item.OperationKind) {
			continue
		}
		if !memoryOperationClaimable(item) {
			continue
		}
		item.Status = OperationStatusRunning
		item.ClaimedByWorkerID = workerID
		item.CallbackToken = callbackToken
		item.AttemptCount++
		item.StartedAt = &now
		item.LastHeartbeatAt = &now
		item.Result = mergeMap(item.Result, map[string]any{
			"claimedByWorkerId": workerID,
			"claimedByAgentId":  agentID,
			"claimedAt":         now.Format(time.RFC3339),
		})
		r.operations[id] = item
		return item, nil
	}
	return domaindocker.Operation{}, apperrors.ErrNotFound
}

func memoryOperationClaimable(item domaindocker.Operation) bool {
	if item.Status == OperationStatusQueued {
		return true
	}
	return item.Status == OperationStatusRunning &&
		item.OperationKind == OperationKindHostProvision &&
		item.ClaimedByWorkerID == "" &&
		stringValue(item.Result, "hostProvisionStage") == "vm_created"
}

func containsOrEmpty(values []string, value string) bool {
	if len(values) == 0 {
		return true
	}
	for _, candidate := range values {
		if strings.TrimSpace(candidate) == value {
			return true
		}
	}
	return false
}

func (r *memoryDockerRepo) GetOperation(_ context.Context, id string) (domaindocker.Operation, error) {
	item, ok := r.operations[id]
	if !ok {
		return domaindocker.Operation{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (r *memoryDockerRepo) ListOperations(context.Context, domaindocker.OperationFilter) ([]domaindocker.Operation, error) {
	items := make([]domaindocker.Operation, 0, len(r.operations))
	for _, item := range r.operations {
		items = append(items, item)
	}
	return items, nil
}

func (r *memoryDockerRepo) CountOperations(ctx context.Context, filter domaindocker.OperationFilter) (int, error) {
	items, err := r.ListOperations(ctx, filter)
	return len(items), err
}

func (r *memoryDockerRepo) CreateOperationLog(_ context.Context, item domaindocker.OperationLog) error {
	r.logs[item.OperationID] = append(r.logs[item.OperationID], item)
	return nil
}

func (r *memoryDockerRepo) ListOperationLogs(_ context.Context, operationID string, _ int) ([]domaindocker.OperationLog, error) {
	return r.logs[operationID], nil
}

func nextDockerID(prefix string, current int) string {
	return fmt.Sprintf("%s-%d", prefix, current+1)
}

func cloneDockerMap[T any](items map[string]T) map[string]T {
	out := make(map[string]T, len(items))
	for key, value := range items {
		out[key] = value
	}
	return out
}

func TestDockerCancellationWaitsForAuthenticatedRunnerAcknowledgment(t *testing.T) {
	for _, outcome := range []string{OperationStatusCanceled, OperationStatusCompleted} {
		t.Run(outcome, func(t *testing.T) {
			ctx := context.Background()
			repo := newMemoryDockerRepo()
			service := New(repo, dockerTestPermissions(), nil)
			operation, err := repo.CreateOperation(ctx, domaindocker.OperationInput{OperationKind: OperationKindProjectDeploy, Status: OperationStatusQueued})
			if err != nil {
				t.Fatal(err)
			}
			claimed, err := service.ClaimOperation(ctx, domaindocker.OperationClaimInput{WorkerID: "worker-1", CallbackTokenSupported: true})
			if err != nil {
				t.Fatal(err)
			}
			stopping, err := service.CancelOperation(ctx, dockerTestPrincipal(), operation.ID)
			if err != nil || stopping.Status != OperationStatusCanceling || stopping.FinishedAt != nil || stopping.OperationState.Terminal || stopping.OperationState.Retryable {
				t.Fatalf("cancel completed before runner stopped: %+v %v", stopping.OperationState, err)
			}
			callback := domaindocker.OperationCallbackInput{OperationID: operation.ID, WorkerID: "worker-1", CallbackToken: claimed.CallbackToken, Status: OperationStatusRunning}
			observed, err := service.RecordOperationCallback(ctx, callback)
			if err != nil || observed.Status != OperationStatusCanceling {
				t.Fatalf("heartbeat cleared stop: %s %v", observed.Status, err)
			}
			callback.Status = OperationStatusCanceled
			if _, err := service.RecordOperationCallback(ctx, callback); !errors.Is(err, apperrors.ErrConflict) {
				t.Fatalf("unacknowledged cancellation accepted: %v", err)
			}
			callback.CancellationAcknowledged, callback.CallbackToken = true, "wrong-attempt"
			if _, err := service.RecordOperationCallback(ctx, callback); !errors.Is(err, apperrors.ErrAccessDenied) {
				t.Fatalf("wrong attempt acknowledged cancellation: %v", err)
			}
			callback.Status, callback.CallbackToken = outcome, claimed.CallbackToken
			finished, err := service.RecordOperationCallback(ctx, callback)
			if err != nil || finished.Status != outcome || !finished.OperationState.Terminal || finished.FinishedAt == nil {
				t.Fatalf("runner outcome was not retained: %s %v", finished.Status, err)
			}
			if outcome == OperationStatusCanceled && finished.Result["cancellationAcknowledged"] != true {
				t.Fatal("missing cancellation evidence")
			}
		})
	}
}

func TestDockerUnclaimedCancellationFencesExecution(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryDockerRepo()
	service := New(repo, dockerTestPermissions(), nil)
	operation, err := repo.CreateOperation(ctx, domaindocker.OperationInput{OperationKind: OperationKindProjectDeploy, Status: OperationStatusQueued})
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := service.CancelOperation(ctx, dockerTestPrincipal(), operation.ID)
	if err != nil || stopped.Status != OperationStatusCanceled || stopped.Result["cancellationAcknowledged"] != true {
		t.Fatalf("unclaimed operation did not stop: %s %v", stopped.Status, err)
	}
	if _, err := service.ClaimOperation(ctx, domaindocker.OperationClaimInput{WorkerID: "worker-1"}); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("canceled work was claimed: %v", err)
	}
}

func (r *memoryDockerRepo) FindProjectCreation(_ context.Context, id, digest string) (domaindocker.Project, error) {
	item, ok := r.projectReceipts[id]
	if !ok {
		return item, apperrors.ErrNotFound
	}
	if r.projectDigests[id] != digest {
		return domaindocker.Project{}, apperrors.ErrConflict
	}
	return item, nil
}
func (r *memoryDockerRepo) CreateProjectIdempotent(ctx context.Context, input domaindocker.ProjectInput, digest string, services []string) (domaindocker.Project, error) {
	if item, err := r.FindProjectCreation(ctx, input.ID, digest); !errors.Is(err, apperrors.ErrNotFound) {
		return item, err
	}
	item, err := r.CreateProject(ctx, input)
	if err != nil {
		return item, err
	}
	for _, name := range services {
		if _, err := r.UpsertService(ctx, domaindocker.ServiceInput{ProjectID: item.ID, HostID: item.HostID, Name: name, Status: "defined"}); err != nil {
			return item, err
		}
	}
	if r.projectReceipts == nil {
		r.projectReceipts = map[string]domaindocker.Project{}
		r.projectDigests = map[string]string{}
	}
	receipt := domaindocker.Project{ID: item.ID, HostID: item.HostID, Name: item.Name, Slug: item.Slug, Status: item.Status, SourceKind: item.SourceKind, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt}
	r.projectReceipts[input.ID], r.projectDigests[input.ID] = receipt, digest
	return receipt, nil
}

func TestRecordOperationCallbackEmitsTerminalAuditAndHardwareFingerprint(t *testing.T) {
	repo := newMemoryDockerRepo()
	operations := &captureDockerOperations{}
	service := New(repo, dockerTestPermissions(), operations)
	host, _ := repo.CreateHost(context.Background(), domaindocker.HostInput{
		Name:   "docker-node-1",
		Owner:  "alice",
		Team:   "platform-core",
		Status: "online",
	})
	op, _ := repo.CreateOperation(context.Background(), domaindocker.OperationInput{
		ID:            "op-terminal-1",
		HostID:        host.ID,
		OperationKind: OperationKindProjectDeploy,
		Status:        OperationStatusQueued,
	})
	claimed, err := service.ClaimOperation(context.Background(), domaindocker.OperationClaimInput{
		WorkerID:               "worker-fp-1",
		CallbackTokenSupported: true,
	})
	if err != nil {
		t.Fatalf("ClaimOperation() error = %v", err)
	}

	payload := map[string]any{
		"hardwareFingerprint": map[string]any{
			"productSerial": "SN-12345",
			"productUuid":   "uuid-abc-123",
			"productName":   "PowerEdge R750",
			"sysVendor":     "Dell Inc.",
			"macAddresses":  []any{"AA:BB:CC:DD:EE:02", "aa:bb:cc:dd:ee:01", "aa:bb:cc:dd:ee:01"},
			"ignoredField":  "should-not-persist",
		},
	}
	if _, err := service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID:   op.ID,
		WorkerID:      "worker-fp-1",
		CallbackToken: claimed.CallbackToken,
		Status:        OperationStatusCompleted,
		Payload:       payload,
	}); err != nil {
		t.Fatalf("RecordOperationCallback(completed) error = %v", err)
	}

	terminalCount := 0
	for _, entry := range operations.entries {
		if entry.OperationType == "docker.operation.terminal" {
			terminalCount++
			if entry.Result != "success" || entry.Metadata["operationId"] != op.ID {
				t.Fatalf("unexpected terminal entry: %#v", entry)
			}
		}
	}
	if terminalCount != 1 {
		t.Fatalf("terminal entry count = %d, want 1", terminalCount)
	}

	// Duplicate terminal callback must not emit another terminal record.
	if _, err := service.RecordOperationCallback(context.Background(), domaindocker.OperationCallbackInput{
		OperationID:   op.ID,
		WorkerID:      "worker-fp-1",
		CallbackToken: claimed.CallbackToken,
		Status:        OperationStatusCompleted,
		Payload:       payload,
	}); err != nil {
		t.Fatalf("duplicate RecordOperationCallback error = %v", err)
	}
	terminalCountAfter := 0
	for _, entry := range operations.entries {
		if entry.OperationType == "docker.operation.terminal" {
			terminalCountAfter++
		}
	}
	if terminalCountAfter != 1 {
		t.Fatalf("duplicate callback emitted extra terminal entry: count=%d", terminalCountAfter)
	}

	assertCallbackHardwareFingerprint(t, repo, host.ID)
}

func assertCallbackHardwareFingerprint(t *testing.T, repo *memoryDockerRepo, hostID string) {
	t.Helper()
	hostAfter, err := repo.GetHost(context.Background(), hostID)
	if err != nil {
		t.Fatal(err)
	}
	if hostAfter.Owner != "alice" || hostAfter.Team != "platform-core" {
		t.Fatalf("touchHostFromCallback overwrote ownership: owner=%q team=%q", hostAfter.Owner, hostAfter.Team)
	}
	fp, ok := hostAfter.Config["hardwareFingerprint"].(map[string]any)
	if !ok || fp["productSerial"] != "SN-12345" || fp["observedAt"] == "" {
		t.Fatalf("hardwareFingerprint = %#v", hostAfter.Config["hardwareFingerprint"])
	}
	if _, leaked := fp["ignoredField"]; leaked {
		t.Fatalf("unsanitized field leaked into hardwareFingerprint: %#v", fp)
	}
	macs, _ := fp["macAddresses"].([]string)
	if len(macs) != 2 || macs[0] != "aa:bb:cc:dd:ee:01" || macs[1] != "aa:bb:cc:dd:ee:02" {
		t.Fatalf("macAddresses = %#v", fp["macAddresses"])
	}
}
