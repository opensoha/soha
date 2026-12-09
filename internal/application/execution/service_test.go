package execution

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type executionTaskSinkSpy struct {
	tasks []domaindelivery.ExecutionTask
}

func (s *executionTaskSinkSpy) RecordExecutionTaskResult(_ context.Context, task domaindelivery.ExecutionTask) error {
	s.tasks = append(s.tasks, task)
	return nil
}

func TestTaskHeartbeatExpiredUsesHeartbeatStartedAndCreatedAt(t *testing.T) {
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	startedAt := now.Add(-4 * time.Minute)
	lastHeartbeatAt := now.Add(-2 * time.Minute)

	cases := []struct {
		name string
		task domaindelivery.ExecutionTask
		want bool
	}{
		{
			name: "non running status is never expired",
			task: domaindelivery.ExecutionTask{
				Status:         "completed",
				CreatedAt:      now.Add(-10 * time.Minute),
				TimeoutSeconds: 60,
			},
		},
		{
			name: "last heartbeat is preferred",
			task: domaindelivery.ExecutionTask{
				Status:          "running",
				CreatedAt:       now.Add(-10 * time.Minute),
				StartedAt:       &startedAt,
				LastHeartbeatAt: &lastHeartbeatAt,
				TimeoutSeconds:  300,
			},
		},
		{
			name: "started time is used without heartbeat",
			task: domaindelivery.ExecutionTask{
				Status:         "dispatching",
				CreatedAt:      now.Add(-10 * time.Minute),
				StartedAt:      &startedAt,
				TimeoutSeconds: 60,
			},
			want: true,
		},
		{
			name: "created time is fallback",
			task: domaindelivery.ExecutionTask{
				Status:         "running",
				CreatedAt:      now.Add(-10 * time.Minute),
				TimeoutSeconds: 60,
			},
			want: true,
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := taskHeartbeatExpired(tt.task, now); got != tt.want {
				t.Fatalf("taskHeartbeatExpired() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStartReleaseExecutionRejectsUnbuiltBundle(t *testing.T) {
	repo := newExecutionRepoFake()
	repo.bundles["bundle-planned"] = domaindelivery.ReleaseBundle{
		ID: "bundle-planned", ApplicationID: "app-1", Status: "planned",
		ArtifactRef: "registry.example/app:v1", ArtifactDigest: "sha256:" + strings.Repeat("a", 64),
	}
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
	_, _, err := service.StartReleaseExecution(context.Background(), ReleasePlan{ReleaseBundleID: "bundle-planned"})
	if err == nil || !strings.Contains(err.Error(), "not built successfully") {
		t.Fatalf("planned bundle error = %v", err)
	}
	if len(repo.tasks) != 0 {
		t.Fatalf("release task created for planned bundle: %d", len(repo.tasks))
	}
}

func TestStartReleaseExecutionRequiresImmutableDigest(t *testing.T) {
	repo := newExecutionRepoFake()
	repo.bundles["bundle-ready"] = domaindelivery.ReleaseBundle{
		ID: "bundle-ready", ApplicationID: "app-1", Status: "ready", ArtifactRef: "registry.example/app:v1",
	}
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
	_, _, err := service.StartReleaseExecution(context.Background(), ReleasePlan{
		ReleaseBundleID: "bundle-ready",
	})
	if err == nil || !strings.Contains(err.Error(), "immutable artifact digest") {
		t.Fatalf("missing digest error = %v", err)
	}
	if len(repo.tasks) != 0 {
		t.Fatalf("unsafe release created task: %d", len(repo.tasks))
	}
}

func TestStartReleaseExecutionAcceptsCompletedDigest(t *testing.T) {
	repo := newExecutionRepoFake()
	digest := "sha256:" + strings.Repeat("b", 64)
	repo.bundles["bundle-ready"] = domaindelivery.ReleaseBundle{
		ID: "bundle-ready", ApplicationID: "app-1", Status: "ready",
		ArtifactRef: "registry.example/app@" + digest, ArtifactDigest: digest,
	}
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
	bundle, _, err := service.StartReleaseExecution(context.Background(), ReleasePlan{ReleaseBundleID: "bundle-ready"})
	if err != nil {
		t.Fatalf("completed digest release error = %v", err)
	}
	if bundle.ArtifactDigest != "sha256:"+strings.Repeat("b", 64) {
		t.Fatalf("digest = %q", bundle.ArtifactDigest)
	}
}

func TestStartReleaseExecutionLegacyCallFailsClosed(t *testing.T) {
	repo := newExecutionRepoFake()
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
	_, _, err := service.StartReleaseExecution(context.Background(), ReleasePlan{
		ApplicationID: "app-1", ArtifactRef: "registry.example/app@sha256:" + strings.Repeat("c", 64),
	})
	if err == nil || !strings.Contains(err.Error(), "releaseBundleId") {
		t.Fatalf("legacy call error = %v", err)
	}
	if len(repo.bundles) != 0 || len(repo.tasks) != 0 {
		t.Fatalf("legacy call created records: bundles=%d tasks=%d", len(repo.bundles), len(repo.tasks))
	}
}

func TestRecordCallbackIgnoresLateTerminalCallback(t *testing.T) {
	repo := newExecutionRepoFake()
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	repo.tasks["task-1"] = domaindelivery.ExecutionTask{
		ID:            "task-1",
		ApplicationID: "app-1",
		TaskKind:      "build",
		ProviderKind:  "ci_agent_runner",
		Status:        "canceled",
		CallbackToken: "callback-token",
		Result:        map[string]any{},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
	sink := &executionTaskSinkSpy{}
	service.AddExecutionTaskSink(sink)

	updated, err := service.RecordCallback(context.Background(), domaindelivery.ExecutionCallbackInput{
		CallbackToken: " callback-token ",
		Status:        "completed",
		Payload:       map[string]any{"logs": []any{"should not be replayed"}},
	})
	if err != nil {
		t.Fatalf("RecordCallback() error = %v", err)
	}
	if updated.Status != "canceled" {
		t.Fatalf("late callback changed task status to %q", updated.Status)
	}
	if len(repo.callbacks) != 1 {
		t.Fatalf("callbacks recorded = %d, want 1", len(repo.callbacks))
	}
	if len(repo.updates) != 0 {
		t.Fatalf("late terminal callback updated task %d times", len(repo.updates))
	}
	if !repo.hasLogContaining("ignored late callback") {
		t.Fatalf("late callback warning log was not recorded")
	}
	if len(sink.tasks) != 1 || sink.tasks[0].Status != "canceled" {
		t.Fatalf("terminal callback sink tasks = %#v, want canceled task replay", sink.tasks)
	}
}

func TestRecordCallbackRepairsLegacyTerminalProjectionsFromStoredResult(t *testing.T) {
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, bundleStatus, wantBundleStatus string
		bundleModified                       time.Time
		newerTask                            bool
	}{
		{"unfinished bundle", "building", "ready", now.Add(-time.Minute), false},
		{"newer release projection", "deployed", "deployed", now.Add(time.Minute), false},
		{"newer release task", "ready", "ready", now.Add(-time.Minute), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, builds := newExecutionRepoFake(), newBuildRecordRepoFake()
			const image = "registry.example/app:stored"
			digest := "sha256:" + strings.Repeat("a", 64)
			repo.bundles["bundle"] = domaindelivery.ReleaseBundle{ID: "bundle", Status: tc.bundleStatus, UpdatedAt: tc.bundleModified}
			repo.tasks["task"] = domaindelivery.ExecutionTask{
				ID: "task", ReleaseBundleID: "bundle", ApplicationID: "app", TaskKind: "build",
				Status: "completed", CallbackToken: "token", FinishedAt: &now, UpdatedAt: now,
				Result: map[string]any{"image": image, "imageDigest": digest},
				Artifacts: []domaindelivery.ExecutionArtifact{
					{Kind: "image", Ref: image, Digest: digest},
					{Kind: "workspace_file", Path: "report"},
				},
			}
			if tc.newerTask {
				repo.tasks["newer-task"] = domaindelivery.ExecutionTask{
					ID: "newer-task", ReleaseBundleID: "bundle", TaskKind: "release", Status: "running", CreatedAt: now.Add(time.Minute),
				}
			}
			repo.artifacts = []domaindelivery.ExecutionArtifact{{
				ID: "legacy-id", ExecutionTaskID: "task", Kind: "image", Ref: image, Digest: digest,
				Status: "running", UpdatedAt: now.Add(-time.Minute),
			}}
			builds.records["task"] = domainbuild.Record{ID: "build", Status: "running"}
			service := New(repo, builds, nil, nil, "", "", "", "", 0, "", nil)
			for range 2 {
				task, err := service.RecordCallback(t.Context(), domaindelivery.ExecutionCallbackInput{
					CallbackToken: "token", Status: "failed", Payload: map[string]any{"image": "ignored"},
				})
				if err != nil || task.Status != "completed" || task.Result["image"] != image || len(repo.updates) != 0 {
					t.Fatalf("callback replay changed stored task: status=%q result=%v err=%v", task.Status, task.Result, err)
				}
			}
			if bundle := repo.bundles["bundle"]; bundle.Status != tc.wantBundleStatus || tc.newerTask && !bundle.UpdatedAt.Equal(tc.bundleModified) {
				t.Fatalf("bundle status = %q, want %q", bundle.Status, tc.wantBundleStatus)
			}
			if build := builds.records["task"]; build.Status != "completed" || build.FinishedAt == nil {
				t.Fatalf("build projection was not repaired: %+v", build)
			}
			if len(repo.artifacts) != 2 || repo.artifacts[0].ID != "legacy-id" ||
				repo.artifacts[0].Status != "completed" || repo.artifacts[1].Path != "report" {
				t.Fatalf("callback replay did not repair missing artifacts exactly once: %+v", repo.artifacts)
			}
		})
	}
}

func TestRecordCallbackRefreshesHeartbeatAndPersistsLogs(t *testing.T) {
	repo := newExecutionRepoFake()
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	repo.tasks["task-1"] = domaindelivery.ExecutionTask{
		ID:            "task-1",
		ApplicationID: "app-1",
		TaskKind:      "build",
		ProviderKind:  "ci_agent_runner",
		Status:        "queued",
		CallbackToken: "callback-token",
		Result:        map[string]any{},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)

	updated, err := service.RecordCallback(context.Background(), domaindelivery.ExecutionCallbackInput{
		CallbackToken: " callback-token ",
		Status:        "running",
		Payload: map[string]any{
			"logs": []any{"checkout started", "build started"},
		},
	})
	if err != nil {
		t.Fatalf("RecordCallback() error = %v", err)
	}
	if updated.Status != "running" {
		t.Fatalf("status = %q, want running", updated.Status)
	}
	if updated.OperationState == nil || updated.OperationState.Phase != "running" || !updated.OperationState.Cancelable {
		t.Fatalf("operation state was not attached to running callback: %#v", updated.OperationState)
	}
	if updated.StartedAt == nil {
		t.Fatalf("started timestamp was not set")
	}
	if updated.LastHeartbeatAt == nil {
		t.Fatalf("last heartbeat timestamp was not set")
	}
	if len(repo.callbacks) != 1 {
		t.Fatalf("callbacks recorded = %d, want 1", len(repo.callbacks))
	}
	if !repo.hasLogContaining("checkout started") || !repo.hasLogContaining("build started") {
		t.Fatalf("callback logs were not persisted: %#v", repo.logs)
	}
}

func TestRecordCallbackCompletesBuildAndBackfillsBundleAndBuildRecord(t *testing.T) {
	repo := newExecutionRepoFake()
	builds := newBuildRecordRepoFake()
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	repo.bundles["bundle-1"] = domaindelivery.ReleaseBundle{
		ID:            "bundle-1",
		ApplicationID: "app-1",
		Version:       "v1",
		Status:        "building",
		Metadata:      map[string]any{},
		CreatedAt:     now.Add(-time.Minute),
		UpdatedAt:     now.Add(-time.Minute),
	}
	repo.tasks["task-1"] = domaindelivery.ExecutionTask{
		ID:              "task-1",
		ReleaseBundleID: "bundle-1",
		ApplicationID:   "app-1",
		TaskKind:        "build",
		ProviderKind:    "ci_agent_runner",
		Status:          "running",
		CallbackToken:   "callback-token",
		Payload:         map[string]any{},
		Result:          map[string]any{},
		Artifacts: []domaindelivery.ExecutionArtifact{
			{ID: "artifact-1", Kind: "image", Name: "app", Ref: "registry.example/app:v1", Digest: "sha256:" + strings.Repeat("a", 64)},
		},
		CreatedAt: now.Add(-time.Minute),
		UpdatedAt: now.Add(-time.Minute),
	}
	builds.records["task-1"] = domainbuild.Record{
		ID:            "build-1",
		ApplicationID: "app-1",
		Status:        "running",
		Metadata:      map[string]any{},
		CreatedAt:     now.Add(-time.Minute),
	}
	service := New(repo, builds, nil, nil, "", "", "", "", 0, "", nil)

	updated, err := service.RecordCallback(context.Background(), domaindelivery.ExecutionCallbackInput{
		CallbackToken: "callback-token",
		Status:        "completed",
		Payload: map[string]any{
			"image":       "registry.example/app:v1",
			"imageDigest": "sha256:" + strings.Repeat("a", 64),
			"logs":        []any{"build complete"},
		},
	})
	if err != nil {
		t.Fatalf("RecordCallback() error = %v", err)
	}
	if updated.Status != "completed" || updated.FinishedAt == nil {
		t.Fatalf("build task not completed: status=%q finished=%v", updated.Status, updated.FinishedAt)
	}
	bundle := repo.bundles["bundle-1"]
	if bundle.Status != "ready" {
		t.Fatalf("bundle status = %q, want ready", bundle.Status)
	}
	if bundle.ArtifactRef != "registry.example/app:v1" || bundle.ArtifactDigest != "sha256:"+strings.Repeat("a", 64) {
		t.Fatalf("bundle artifact = %q/%q", bundle.ArtifactRef, bundle.ArtifactDigest)
	}
	build := builds.records["task-1"]
	if build.Status != "completed" {
		t.Fatalf("build status = %q, want completed", build.Status)
	}
	if build.FinishedAt == nil {
		t.Fatalf("build finished timestamp was not backfilled")
	}
	if build.Metadata["executionTaskStatus"] != "completed" {
		t.Fatalf("build metadata executionTaskStatus = %#v", build.Metadata["executionTaskStatus"])
	}
	if len(repo.artifacts) != 1 {
		t.Fatalf("artifacts persisted = %d, want 1", len(repo.artifacts))
	}
	if repo.artifacts[0].ReleaseBundleID != "bundle-1" || repo.artifacts[0].ApplicationID != "app-1" {
		t.Fatalf("artifact ownership was not populated: %#v", repo.artifacts[0])
	}
}

func TestRecordCallbackCompletesReleaseAndBackfillsReleaseRecord(t *testing.T) {
	repo := newExecutionRepoFake()
	releases := newReleaseRecordRepoFake()
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	repo.bundles["bundle-1"] = domaindelivery.ReleaseBundle{
		ID:            "bundle-1",
		ApplicationID: "app-1",
		Version:       "v1",
		Status:        "releasing",
		Metadata:      map[string]any{},
		CreatedAt:     now.Add(-time.Minute),
		UpdatedAt:     now.Add(-time.Minute),
	}
	repo.tasks["task-1"] = domaindelivery.ExecutionTask{
		ID:              "task-1",
		ReleaseBundleID: "bundle-1",
		ApplicationID:   "app-1",
		TaskKind:        "release",
		ProviderKind:    "ci_agent_runner",
		Status:          "running",
		CallbackToken:   "callback-token",
		Result:          map[string]any{},
		CreatedAt:       now.Add(-time.Minute),
		UpdatedAt:       now.Add(-time.Minute),
	}
	releases.records["task-1"] = domainrelease.Record{
		ID:            "release-1",
		ApplicationID: "app-1",
		Status:        "running",
		Metadata:      map[string]any{},
		CreatedAt:     now.Add(-time.Minute),
	}
	service := New(repo, nil, releases, nil, "", "", "", "", 0, "", nil)

	updated, err := service.RecordCallback(context.Background(), domaindelivery.ExecutionCallbackInput{
		CallbackToken: "callback-token",
		Status:        "completed",
		Payload:       map[string]any{"releaseName": "prod"},
	})
	if err != nil {
		t.Fatalf("RecordCallback() error = %v", err)
	}
	if updated.Status != "completed" {
		t.Fatalf("release task status = %q, want completed", updated.Status)
	}
	release := releases.records["task-1"]
	if release.Status != "deployed" {
		t.Fatalf("release record status = %q, want deployed", release.Status)
	}
	if release.DeployedAt == nil {
		t.Fatalf("release deployed timestamp was not backfilled")
	}
	if release.Metadata["executionTaskStatus"] != "completed" {
		t.Fatalf("release metadata executionTaskStatus = %#v", release.Metadata["executionTaskStatus"])
	}
}

func TestCancelExecutionTaskBackfillsBuildAndRejectsLateCallback(t *testing.T) {
	repo := newExecutionRepoFake()
	builds := newBuildRecordRepoFake()
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	repo.bundles["bundle-1"] = domaindelivery.ReleaseBundle{
		ID:            "bundle-1",
		ApplicationID: "app-1",
		Version:       "v1",
		Status:        "building",
		Metadata:      map[string]any{},
		CreatedAt:     now.Add(-time.Minute),
		UpdatedAt:     now.Add(-time.Minute),
	}
	repo.tasks["task-1"] = domaindelivery.ExecutionTask{
		ID:              "task-1",
		ReleaseBundleID: "bundle-1",
		ApplicationID:   "app-1",
		TaskKind:        "build",
		ProviderKind:    "ci_agent_runner",
		Status:          "running",
		CallbackToken:   "callback-token",
		Result:          map[string]any{},
		CreatedAt:       now.Add(-time.Minute),
		UpdatedAt:       now.Add(-time.Minute),
	}
	builds.records["task-1"] = domainbuild.Record{
		ID:            "build-1",
		ApplicationID: "app-1",
		Status:        "running",
		Metadata:      map[string]any{},
		CreatedAt:     now.Add(-time.Minute),
	}
	service := New(repo, builds, nil, nil, "", "", "", "", 0, "", nil)

	canceled, err := service.CancelExecutionTask(context.Background(), " task-1 ", domaindelivery.ExecutionTaskActionInput{Reason: "operator stopped it"})
	if err != nil {
		t.Fatalf("CancelExecutionTask() error = %v", err)
	}
	if canceled.Status != "canceled" {
		t.Fatalf("status = %q, want canceled", canceled.Status)
	}
	if canceled.OperationState == nil || !canceled.OperationState.Terminal || !canceled.OperationState.Retryable || canceled.OperationState.FailureMessage != "operator stopped it" {
		t.Fatalf("unexpected canceled operation state: %#v", canceled.OperationState)
	}
	if repo.bundles["bundle-1"].Status != "failed" {
		t.Fatalf("bundle status = %q, want failed", repo.bundles["bundle-1"].Status)
	}
	if builds.records["task-1"].Status != "failed" {
		t.Fatalf("build status = %q, want failed", builds.records["task-1"].Status)
	}
	updatesAfterCancel := len(repo.updates)

	late, err := service.RecordCallback(context.Background(), domaindelivery.ExecutionCallbackInput{
		CallbackToken: "callback-token",
		Status:        "completed",
		Payload:       map[string]any{"logs": []any{"late completion"}},
	})
	if err != nil {
		t.Fatalf("RecordCallback() late error = %v", err)
	}
	if late.Status != "canceled" {
		t.Fatalf("late callback returned status = %q, want canceled", late.Status)
	}
	if len(repo.updates) != updatesAfterCancel {
		t.Fatalf("late callback updated terminal task: updates before=%d after=%d", updatesAfterCancel, len(repo.updates))
	}
	if !repo.hasLogContaining("ignored late callback") {
		t.Fatalf("late callback warning was not recorded")
	}
}

func TestRecoverStaleTasksTimesOutAndBackfillsRelease(t *testing.T) {
	repo := newExecutionRepoFake()
	releases := newReleaseRecordRepoFake()
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	startedAt := now.Add(-10 * time.Minute)
	lastHeartbeatAt := now.Add(-9 * time.Minute)
	repo.bundles["bundle-1"] = domaindelivery.ReleaseBundle{
		ID:            "bundle-1",
		ApplicationID: "app-1",
		Version:       "v1",
		Status:        "releasing",
		Metadata:      map[string]any{},
		CreatedAt:     now.Add(-10 * time.Minute),
		UpdatedAt:     now.Add(-10 * time.Minute),
	}
	repo.tasks["task-1"] = domaindelivery.ExecutionTask{
		ID:              "task-1",
		ReleaseBundleID: "bundle-1",
		ApplicationID:   "app-1",
		TaskKind:        "release",
		ProviderKind:    "ci_agent_runner",
		Status:          "running",
		CallbackToken:   "callback-token",
		Result:          map[string]any{},
		StartedAt:       &startedAt,
		LastHeartbeatAt: &lastHeartbeatAt,
		TimeoutSeconds:  60,
		CreatedAt:       now.Add(-10 * time.Minute),
		UpdatedAt:       now.Add(-9 * time.Minute),
	}
	releases.records["task-1"] = domainrelease.Record{
		ID:            "release-1",
		ApplicationID: "app-1",
		Status:        "running",
		Metadata:      map[string]any{},
		CreatedAt:     now.Add(-time.Minute),
	}
	service := New(repo, nil, releases, nil, "", "", "", "", 0, "", nil)

	if err := service.recoverStaleTasks(context.Background(), now); err != nil {
		t.Fatalf("recoverStaleTasks() error = %v", err)
	}
	task := repo.tasks["task-1"]
	if task.Status != "callback_timeout" {
		t.Fatalf("task status = %q, want callback_timeout", task.Status)
	}
	if task.FinishedAt == nil {
		t.Fatalf("timeout did not set finished timestamp")
	}
	if task.OperationState != nil {
		t.Fatalf("stored repository task should not keep derived operation state: %#v", task.OperationState)
	}
	if repo.bundles["bundle-1"].Status != "failed" {
		t.Fatalf("bundle status = %q, want failed", repo.bundles["bundle-1"].Status)
	}
	release := releases.records["task-1"]
	if release.Status != "failed" {
		t.Fatalf("release record status = %q, want failed", release.Status)
	}
	if release.Metadata["executionTaskStatus"] != "callback_timeout" {
		t.Fatalf("release metadata executionTaskStatus = %#v", release.Metadata["executionTaskStatus"])
	}
	if !repo.hasLogContaining("timed out") {
		t.Fatalf("timeout log was not recorded")
	}
}

func TestListAndGetExecutionTasksAttachOperationState(t *testing.T) {
	repo := newExecutionRepoFake()
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	repo.tasks["task-1"] = domaindelivery.ExecutionTask{
		ID:             "task-1",
		ApplicationID:  "app-1",
		TaskKind:       "build",
		ProviderKind:   "ci_agent_runner",
		Status:         "failed",
		TimeoutSeconds: 300,
		Result:         map[string]any{"error": "build failed"},
		CreatedAt:      now.Add(-time.Minute),
		UpdatedAt:      now,
	}
	permissions := appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"developer": {appaccess.PermDeliveryExecutionTasksView},
		},
	})
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", permissions)
	principal := domainidentity.Principal{Roles: []string{"developer"}}

	listed, err := service.ListExecutionTasks(context.Background(), principal, domaindelivery.ExecutionTaskFilter{})
	if err != nil {
		t.Fatalf("ListExecutionTasks() error = %v", err)
	}
	if len(listed) != 1 || listed[0].OperationState == nil || listed[0].OperationState.Phase != "failed" || !listed[0].OperationState.Retryable {
		t.Fatalf("listed task missing operation state: %#v", listed)
	}

	got, err := service.GetExecutionTask(context.Background(), principal, "task-1")
	if err != nil {
		t.Fatalf("GetExecutionTask() error = %v", err)
	}
	if got.OperationState == nil || got.OperationState.FailureMessage != "build failed" {
		t.Fatalf("got task missing failure operation state: %#v", got.OperationState)
	}
}

func TestResolveArtifactValuesIgnoresMissingFields(t *testing.T) {
	if got := resolveArtifactRef(map[string]any{}, map[string]any{}); got != "" {
		t.Fatalf("resolveArtifactRef() = %q, want empty", got)
	}
	if got := resolveArtifactDigest(map[string]any{"imageDigest": nil}, map[string]any{}); got != "" {
		t.Fatalf("resolveArtifactDigest() = %q, want empty", got)
	}
	clusterID, namespace, jobName := executionJobRef(domaindelivery.ExecutionTask{Result: map[string]any{}})
	if clusterID != "" || namespace != "" || jobName != "" {
		t.Fatalf("executionJobRef() = %q, %q, %q; want empty values", clusterID, namespace, jobName)
	}
	if got := (&Service{}).resolveExecutionJobClusterID(domaindelivery.ExecutionTask{Payload: map[string]any{}}); got != "" {
		t.Fatalf("resolveExecutionJobClusterID() = %q, want empty", got)
	}
}

func TestRetryExecutionTaskRotatesCallbackTokenAndQueuesRunnerTask(t *testing.T) {
	repo := newExecutionRepoFake()
	now := time.Date(2026, 6, 4, 10, 30, 0, 0, time.UTC)
	finishedAt := now.Add(-time.Minute)
	repo.tasks["task-1"] = domaindelivery.ExecutionTask{
		ID:             "task-1",
		ApplicationID:  "app-1",
		TaskKind:       "build",
		ProviderKind:   "ci_agent_runner",
		Status:         "failed",
		MaxRetries:     1,
		AttemptCount:   1,
		TimeoutSeconds: 300,
		CallbackToken:  "old-token",
		Result:         map[string]any{"error": "old failure"},
		FinishedAt:     &finishedAt,
		CreatedAt:      now.Add(-10 * time.Minute),
		UpdatedAt:      now.Add(-time.Minute),
	}
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)

	updated, err := service.RetryExecutionTask(context.Background(), " task-1 ", domaindelivery.ExecutionTaskActionInput{Reason: "manual retry"})
	if err != nil {
		t.Fatalf("RetryExecutionTask() error = %v", err)
	}
	if updated.Status != "queued" {
		t.Fatalf("status = %q, want queued", updated.Status)
	}
	if updated.CallbackToken == "" || updated.CallbackToken == "old-token" {
		t.Fatalf("callback token was not rotated: %q", updated.CallbackToken)
	}
	if updated.StartedAt != nil || updated.LastHeartbeatAt != nil || updated.FinishedAt != nil {
		t.Fatalf("retry did not clear runtime timestamps: started=%v heartbeat=%v finished=%v", updated.StartedAt, updated.LastHeartbeatAt, updated.FinishedAt)
	}
	if updated.MaxRetries < 2 {
		t.Fatalf("max retries = %d, want at least 2", updated.MaxRetries)
	}
	if !repo.hasLogContaining("execution task re-queued") {
		t.Fatalf("retry log was not recorded")
	}
	if !repo.hasLogContaining("waiting for runner claim") {
		t.Fatalf("runner queue log was not recorded")
	}
	if _, err := service.RecordCallback(t.Context(), domaindelivery.ExecutionCallbackInput{CallbackToken: "old-token", Status: "failed"}); err == nil || len(repo.callbacks) != 0 {
		t.Fatalf("rotated callback token reached the new attempt: receipts=%d err=%v", len(repo.callbacks), err)
	}
}

func TestRetryExecutionTaskPreservesDeliveryBatchHistory(t *testing.T) {
	repo := newExecutionRepoFake()
	repo.tasks["batch-task"] = domaindelivery.ExecutionTask{ID: "batch-task", Status: "failed", CallbackToken: "original", Payload: map[string]any{"workflowScope": "delivery_batch"}}
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
	if _, err := service.RetryExecutionTask(context.Background(), "batch-task", domaindelivery.ExecutionTaskActionInput{}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("batch task allowed destructive retry: %v", err)
	}
	if repo.tasks["batch-task"].Status != "failed" || repo.tasks["batch-task"].CallbackToken != "original" {
		t.Fatal("batch task history changed")
	}
}

func TestStartBuildExecutionMarksDisabledK8sJobRunnerFailed(t *testing.T) {
	repo := newExecutionRepoFake()
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)

	bundle, task, err := service.StartBuildExecution(context.Background(), BuildPlan{
		ApplicationID:            "app-1",
		ApplicationEnvironmentID: "env-1",
		Version:                  "v1",
		ProviderKind:             "k8s_job_runner",
		Metadata: map[string]any{
			"commands": []string{"echo build"},
		},
	})
	if err != nil {
		t.Fatalf("StartBuildExecution() error = %v", err)
	}
	if task.Status != "failed" {
		t.Fatalf("task status = %q, want failed", task.Status)
	}
	if task.Result["failureReason"] != "provider_disabled" || task.Result["providerDisabled"] != true {
		t.Fatalf("task disabled metadata = %#v", task.Result)
	}
	if !strings.Contains(fmt.Sprint(task.Result["error"]), "Kubernetes cluster manager is not configured") {
		t.Fatalf("task error = %#v", task.Result["error"])
	}
	if repo.bundles[bundle.ID].Status != "failed" {
		t.Fatalf("bundle status = %q, want failed", repo.bundles[bundle.ID].Status)
	}
	if !repo.hasLogContaining("provider is disabled") {
		t.Fatalf("provider disabled log was not recorded: %#v", repo.logs)
	}
}

func TestBuildExecutionPreservesRunnerBudgetWithLegacyFallback(t *testing.T) {
	for _, test := range []struct {
		provider string
		budget   any
		want     int
	}{
		{"buildpacks_runner.dedicated", float64(900), 900},
		{"buildpacks_runner.dedicated", nil, 300},
		{"buildpacks_runner.dedicated", -1, 300},
		{"buildpacks_runner.dedicated", 3601, 300},
		{"k8s_job_runner", 900, 300},
	} {
		repo := newExecutionRepoFake()
		service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
		_, task, err := service.StartBuildExecution(context.Background(), BuildPlan{ApplicationID: "app", ProviderKind: test.provider, Metadata: map[string]any{"buildTimeoutSeconds": test.budget}})
		if err != nil || task.TimeoutSeconds != test.want || repo.tasks[task.ID].TimeoutSeconds != test.want {
			t.Fatalf("provider %s budget %v: timeout = %d, error = %v", test.provider, test.budget, task.TimeoutSeconds, err)
		}
	}
}

type executionRepoFake struct {
	tasks     map[string]domaindelivery.ExecutionTask
	bundles   map[string]domaindelivery.ReleaseBundle
	artifacts []domaindelivery.ExecutionArtifact
	logs      []domaindelivery.ExecutionLog
	callbacks []domaindelivery.ExecutionCallback
	updates   []domaindelivery.ExecutionTask
}

func newExecutionRepoFake() *executionRepoFake {
	return &executionRepoFake{
		tasks:   map[string]domaindelivery.ExecutionTask{},
		bundles: map[string]domaindelivery.ReleaseBundle{},
	}
}

func (r *executionRepoFake) ListReleaseBundles(context.Context, domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error) {
	items := make([]domaindelivery.ReleaseBundle, 0, len(r.bundles))
	for _, item := range r.bundles {
		items = append(items, item)
	}
	return items, nil
}

func (r *executionRepoFake) GetReleaseBundle(_ context.Context, id string) (domaindelivery.ReleaseBundle, error) {
	item, ok := r.bundles[strings.TrimSpace(id)]
	if !ok {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("release bundle not found")
	}
	return item, nil
}

func (r *executionRepoFake) GetReleaseBundleForUpdate(ctx context.Context, id string) (domaindelivery.ReleaseBundle, error) {
	return r.GetReleaseBundle(ctx, id)
}

func (r *executionRepoFake) CreateReleaseBundle(_ context.Context, item domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error) {
	r.bundles[item.ID] = item
	return item, nil
}

func (r *executionRepoFake) UpdateReleaseBundle(_ context.Context, item domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error) {
	r.bundles[item.ID] = item
	return item, nil
}

func (r *executionRepoFake) ListExecutionTasks(_ context.Context, filter domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	items := make([]domaindelivery.ExecutionTask, 0, len(r.tasks))
	for _, item := range r.tasks {
		if filter.Status != "" && item.Status != filter.Status {
			continue
		}
		if filter.ReleaseBundleID != "" && item.ReleaseBundleID != filter.ReleaseBundleID {
			continue
		}
		if len(filter.TaskKinds) != 0 && !slices.Contains(filter.TaskKinds, item.TaskKind) {
			continue
		}
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b domaindelivery.ExecutionTask) int { return b.CreatedAt.Compare(a.CreatedAt) })
	if filter.Limit > 0 && len(items) > filter.Limit {
		items = items[:filter.Limit]
	}
	return items, nil
}

func (r *executionRepoFake) GetExecutionTask(_ context.Context, id string) (domaindelivery.ExecutionTask, error) {
	item, ok := r.tasks[strings.TrimSpace(id)]
	if !ok {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("execution task not found")
	}
	return item, nil
}

func (r *executionRepoFake) GetExecutionTaskByCallbackToken(_ context.Context, token string) (domaindelivery.ExecutionTask, error) {
	token = strings.TrimSpace(token)
	for _, item := range r.tasks {
		if item.CallbackToken == token {
			return item, nil
		}
	}
	return domaindelivery.ExecutionTask{}, fmt.Errorf("execution task callback token not found")
}

func (r *executionRepoFake) WithExecutionCreation(ctx context.Context, apply func(context.Context) error) error {
	return apply(ctx)
}

func (r *executionRepoFake) WithExecutionTaskForUpdate(ctx context.Context, id string, apply func(context.Context, domaindelivery.ExecutionTask) error) error {
	task, err := r.GetExecutionTask(ctx, id)
	if err != nil {
		return err
	}
	return apply(ctx, task)
}

func (r *executionRepoFake) WithExecutionCallback(ctx context.Context, token string, apply func(context.Context, domaindelivery.ExecutionTask) error) error {
	task, err := r.GetExecutionTaskByCallbackToken(ctx, token)
	if err != nil {
		return err
	}
	return apply(ctx, task)
}

func (r *executionRepoFake) ClaimExecutionTaskWithLabels(context.Context, []string, string, string, map[string]string) (domaindelivery.ExecutionTask, error) {
	return domaindelivery.ExecutionTask{}, fmt.Errorf("not implemented")
}

func (r *executionRepoFake) CreateExecutionTask(_ context.Context, item domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	r.tasks[item.ID] = item
	return item, nil
}

func (r *executionRepoFake) UpdateExecutionTask(_ context.Context, item domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	r.tasks[item.ID] = item
	r.updates = append(r.updates, item)
	return item, nil
}

func (r *executionRepoFake) ListExecutionLogs(context.Context, string, int) ([]domaindelivery.ExecutionLog, error) {
	return append([]domaindelivery.ExecutionLog(nil), r.logs...), nil
}

func (r *executionRepoFake) CreateExecutionLog(_ context.Context, item domaindelivery.ExecutionLog) error {
	r.logs = append(r.logs, item)
	return nil
}

func (r *executionRepoFake) CreateExecutionCallback(_ context.Context, item domaindelivery.ExecutionCallback) error {
	r.callbacks = append(r.callbacks, item)
	return nil
}

func (r *executionRepoFake) ListExecutionArtifacts(context.Context, string) ([]domaindelivery.ExecutionArtifact, error) {
	return append([]domaindelivery.ExecutionArtifact(nil), r.artifacts...), nil
}

func (r *executionRepoFake) ListExecutionArtifactsByBundle(context.Context, string) ([]domaindelivery.ExecutionArtifact, error) {
	return append([]domaindelivery.ExecutionArtifact(nil), r.artifacts...), nil
}

func (r *executionRepoFake) ListArtifacts(context.Context, domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error) {
	return append([]domaindelivery.ExecutionArtifact(nil), r.artifacts...), nil
}

func (r *executionRepoFake) FindExecutionCallbackArtifact(_ context.Context, artifact domaindelivery.ExecutionArtifact) (domaindelivery.ExecutionArtifact, error) {
	for _, item := range r.artifacts {
		if item.ExecutionTaskID != artifact.ExecutionTaskID {
			continue
		}
		if artifact.ID != "" {
			if item.ID == artifact.ID {
				return item, nil
			}
			continue
		}
		if item.Kind == artifact.Kind && item.Name == artifact.Name && item.Ref == artifact.Ref &&
			item.Digest == artifact.Digest && item.Path == artifact.Path {
			return item, nil
		}
	}
	return domaindelivery.ExecutionArtifact{}, apperrors.ErrNotFound
}

func (r *executionRepoFake) UpsertExecutionArtifact(_ context.Context, item domaindelivery.ExecutionArtifact) (domaindelivery.ExecutionArtifact, error) {
	for index := range r.artifacts {
		if r.artifacts[index].ID == item.ID {
			r.artifacts[index] = item
			return item, nil
		}
	}
	r.artifacts = append(r.artifacts, item)
	return item, nil
}

func (r *executionRepoFake) ListDeliveryBlueprints(context.Context) ([]domaindelivery.DeliveryBlueprint, error) {
	return nil, nil
}

func (r *executionRepoFake) GetDeliveryBlueprint(context.Context, string) (domaindelivery.DeliveryBlueprint, error) {
	return domaindelivery.DeliveryBlueprint{}, fmt.Errorf("delivery blueprint not found")
}

func (r *executionRepoFake) CreateDeliveryBlueprint(_ context.Context, input domaindelivery.DeliveryBlueprintInput) (domaindelivery.DeliveryBlueprint, error) {
	return domaindelivery.DeliveryBlueprint{ID: input.ID, Key: input.Key, Name: input.Name}, nil
}

func (r *executionRepoFake) UpdateDeliveryBlueprint(_ context.Context, id string, input domaindelivery.DeliveryBlueprintInput) (domaindelivery.DeliveryBlueprint, error) {
	return domaindelivery.DeliveryBlueprint{ID: strings.TrimSpace(id), Key: input.Key, Name: input.Name}, nil
}

func (r *executionRepoFake) CreateDeliveryDraft(context.Context, domaindelivery.DeliveryDraftInput, string) (domaindelivery.DeliveryDraft, error) {
	return domaindelivery.DeliveryDraft{}, fmt.Errorf("not implemented")
}

func (r *executionRepoFake) GetDeliveryDraft(context.Context, string) (domaindelivery.DeliveryDraft, error) {
	return domaindelivery.DeliveryDraft{}, fmt.Errorf("not implemented")
}

func (r *executionRepoFake) UpdateDeliveryDraft(context.Context, domaindelivery.DeliveryDraft) (domaindelivery.DeliveryDraft, error) {
	return domaindelivery.DeliveryDraft{}, fmt.Errorf("not implemented")
}

func (r *executionRepoFake) CreateDeliveryPlan(context.Context, domaindelivery.DeliveryPlanInput, string) (domaindelivery.DeliveryPlan, error) {
	return domaindelivery.DeliveryPlan{}, fmt.Errorf("not implemented")
}

func (r *executionRepoFake) GetDeliveryPlan(context.Context, string) (domaindelivery.DeliveryPlan, error) {
	return domaindelivery.DeliveryPlan{}, fmt.Errorf("not implemented")
}

func (r *executionRepoFake) UpdateDeliveryPlan(context.Context, domaindelivery.DeliveryPlan) (domaindelivery.DeliveryPlan, error) {
	return domaindelivery.DeliveryPlan{}, fmt.Errorf("not implemented")
}

func (r *executionRepoFake) hasLogContaining(fragment string) bool {
	for _, item := range r.logs {
		if strings.Contains(item.Message, fragment) {
			return true
		}
	}
	return false
}

type buildRecordRepoFake struct {
	records map[string]domainbuild.Record
	updates []domainbuild.Record
}

func newBuildRecordRepoFake() *buildRecordRepoFake {
	return &buildRecordRepoFake{records: map[string]domainbuild.Record{}}
}

func (r *buildRecordRepoFake) GetByExecutionTaskID(_ context.Context, taskID string) (domainbuild.Record, error) {
	item, ok := r.records[strings.TrimSpace(taskID)]
	if !ok {
		return domainbuild.Record{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (r *buildRecordRepoFake) Update(_ context.Context, item domainbuild.Record) (domainbuild.Record, error) {
	for taskID, record := range r.records {
		if record.ID == item.ID {
			r.records[taskID] = item
			break
		}
	}
	r.updates = append(r.updates, item)
	return item, nil
}

type releaseRecordRepoFake struct {
	records map[string]domainrelease.Record
	updates []domainrelease.Record
}

func newReleaseRecordRepoFake() *releaseRecordRepoFake {
	return &releaseRecordRepoFake{records: map[string]domainrelease.Record{}}
}

func (r *releaseRecordRepoFake) GetByExecutionTaskID(_ context.Context, taskID string) (domainrelease.Record, error) {
	item, ok := r.records[strings.TrimSpace(taskID)]
	if !ok {
		return domainrelease.Record{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (r *releaseRecordRepoFake) Update(_ context.Context, item domainrelease.Record) (domainrelease.Record, error) {
	for taskID, record := range r.records {
		if record.ID == item.ID {
			r.records[taskID] = item
			break
		}
	}
	r.updates = append(r.updates, item)
	return item, nil
}

type stubRolePermissionReader struct {
	matrix map[string][]string
}

func (s stubRolePermissionReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return s.matrix, nil
}

func TestInitializationRetryCannotReplayUnknownCreation(t *testing.T) {
	repo := newExecutionRepoFake()
	task := domaindelivery.ExecutionTask{ID: "first", TaskKind: "manifest_apply", Status: "failed", CallbackToken: "original", AttemptCount: 1, Payload: map[string]any{"initializationPlanId": "plan"}}
	repo.tasks[task.ID] = task
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
	if _, err := service.RetryExecutionTask(t.Context(), task.ID, domaindelivery.ExecutionTaskActionInput{}); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("unsafe bootstrap retry accepted: %v", err)
	}
	if repo.tasks[task.ID].CallbackToken != "original" || repo.tasks[task.ID].Status != "failed" {
		t.Fatal("denied bootstrap retry changed history")
	}
	if state := domaindelivery.BuildOperationState(task, time.Now()); state.Retryable || state.RecommendedNextAction != "inspect_status" {
		t.Fatalf("unsafe retry offered: %+v", state)
	}
}

type labeledExecutionClaimRepo struct {
	*executionRepoFake
	agentID, endpoint string
	labels            map[string]string
	committed         bool
}

func (r *labeledExecutionClaimRepo) WithExecutionCreation(ctx context.Context, apply func(context.Context) error) error {
	r.committed = false
	err := apply(ctx)
	r.committed = err == nil
	return err
}

func (r *labeledExecutionClaimRepo) ClaimExecutionTaskWithLabels(_ context.Context, _ []string, agentID, endpoint string, labels map[string]string) (domaindelivery.ExecutionTask, error) {
	r.agentID, r.endpoint, r.labels = agentID, endpoint, labels
	if task, ok := r.tasks["test-task"]; ok {
		return task, nil
	}
	return domaindelivery.ExecutionTask{ID: "test-task", Status: "dispatching"}, nil
}

func TestVMClaimEnrichesOnlyClaimResponse(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "fresh download URL"
		if fail {
			name = "signing failure settles the claim"
		}
		t.Run(name, func(t *testing.T) {
			repo := &labeledExecutionClaimRepo{executionRepoFake: newExecutionRepoFake()}
			repo.tasks["test-task"] = domaindelivery.ExecutionTask{
				ID: "test-task", TaskKind: domaindelivery.VMTaskKindDeploy, Status: "dispatching", AttemptCount: 1,
				CallbackToken: "token", Payload: map[string]any{"artifactUrl": "/controlled/download"},
			}
			service := &Service{repo: repo}
			service.SetClaimPayloadEnricher(func(_ context.Context, task *domaindelivery.ExecutionTask) error {
				if !repo.committed {
					t.Fatal("enricher ran before claim commit")
				}
				task.Payload["artifactUrl"] = "https://store.example/object?signed=1"
				if fail {
					return apperrors.ErrServiceUnavailable
				}
				return nil
			})
			got, err := service.ClaimExecutionTask(t.Context(), []string{domaindelivery.VMProviderAgent}, "runner", "")
			stored := repo.tasks["test-task"]
			if stored.Payload["artifactUrl"] != "/controlled/download" {
				t.Fatal("ephemeral download URL escaped the claim response")
			}
			if fail {
				if !errors.Is(err, apperrors.ErrServiceUnavailable) || got.ID != "" || stored.Status != "failed" {
					t.Fatalf("claim = %+v, stored status = %s, error = %v", got, stored.Status, err)
				}
			} else if err != nil || got.Payload["artifactUrl"] != "https://store.example/object?signed=1" {
				t.Fatalf("claim = %+v, error = %v", got, err)
			}
		})
	}
}

func TestCancelVMPackageTaskRetainsClaimState(t *testing.T) {
	for _, kind := range []string{domaindelivery.VMTaskKindDeploy, domaindelivery.VMTaskKindProbe} {
		for _, state := range []string{"queued", "dispatching", "running"} {
			t.Run(kind+"/"+state, func(t *testing.T) {
				runCancelVMPackageTaskCase(t, kind, state)
			})
		}
	}
}

func runCancelVMPackageTaskCase(t *testing.T, kind, state string) {
	t.Helper()
	repo := newExecutionRepoFake()
	service := &Service{repo: repo}
	sink := &executionTaskSinkSpy{}
	service.AddExecutionTaskSink(sink)
	now := time.Now().UTC()
	task := domaindelivery.ExecutionTask{ID: "vm", TaskKind: kind, Status: state, CallbackToken: "token", TimeoutSeconds: 30, CreatedAt: now}
	if state != "queued" {
		task.AttemptCount = 1
		task.LastHeartbeatAt = &now
	}
	repo.tasks[task.ID] = task
	got, err := service.CancelExecutionTask(t.Context(), task.ID, domaindelivery.ExecutionTaskActionInput{})
	if err != nil || got.AttemptCount != task.AttemptCount {
		t.Fatalf("cancel = %+v, error = %v", got, err)
	}
	if state == "queued" {
		if got.Status != "canceled" || got.FinishedAt == nil || len(sink.tasks) != 1 {
			t.Fatalf("queued cancel = %+v, terminal notifications = %d", got, len(sink.tasks))
		}
		return
	}
	assertClaimedVMPackageCancelSettlement(t, service, repo, sink, task, got, state, now)
}

func assertClaimedVMPackageCancelSettlement(t *testing.T, service *Service, repo *executionRepoFake, sink *executionTaskSinkSpy, task, got domaindelivery.ExecutionTask, state string, now time.Time) {
	t.Helper()
	if got.Status != domaindelivery.VMExecCancelRequested || got.FinishedAt != nil || len(sink.tasks) != 0 {
		t.Fatalf("claimed cancel = %+v, terminal notifications = %d", got, len(sink.tasks))
	}
	heartbeat, err := service.RecordCallback(t.Context(), domaindelivery.ExecutionCallbackInput{CallbackToken: task.CallbackToken, Status: "running"})
	if err != nil || heartbeat.Status != domaindelivery.VMExecCancelRequested {
		t.Fatalf("heartbeat = %+v, error = %v", heartbeat, err)
	}
	if state == "dispatching" {
		if err := service.recoverStaleTasks(t.Context(), now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if stored := repo.tasks[task.ID]; stored.Status != "callback_timeout" || stored.AttemptCount != 1 {
			t.Fatalf("unacknowledged cancellation = %+v", stored)
		}
		return
	}
	ack, err := service.RecordCallback(t.Context(), domaindelivery.ExecutionCallbackInput{CallbackToken: task.CallbackToken, Status: "canceled"})
	if err != nil || ack.Status != "canceled" || ack.FinishedAt == nil {
		t.Fatalf("acknowledgment = %+v, error = %v", ack, err)
	}
}

func TestClaimExecutionTaskWithLabelsPropagatesRunnerCapabilities(t *testing.T) {
	repo := &labeledExecutionClaimRepo{executionRepoFake: newExecutionRepoFake()}
	service := &Service{repo: repo}
	task, err := service.ClaimExecutionTaskWithLabels(t.Context(), []string{"test_runner"}, " runner ", " local ", map[string]string{"browser": "chromium"})
	if err != nil || task.ID != "test-task" || task.OperationState == nil ||
		repo.agentID != "runner" || repo.endpoint != "local" || repo.labels["browser"] != "chromium" {
		t.Fatalf("task = %+v, claim = %+v, error = %v", task, repo, err)
	}
	if _, err := service.ClaimExecutionTask(t.Context(), []string{"test_runner"}, "runner", "local"); err != nil || len(repo.labels) != 0 {
		t.Fatalf("legacy claim labels = %v, error = %v", repo.labels, err)
	}
}

func TestTestPlanCallbackSettlesRunWithoutChangingBundle(t *testing.T) {
	for _, status := range []string{"completed", "failed"} {
		t.Run(status, func(t *testing.T) {
			repo := newExecutionRepoFake()
			repo.bundles["bundle"] = domaindelivery.ReleaseBundle{
				ID: "bundle", Status: "ready", Metadata: map[string]any{"build": "original"},
			}
			repo.tasks["test"] = domaindelivery.ExecutionTask{
				ID: "test", TaskKind: "test_plan", ReleaseBundleID: "bundle", Status: "dispatching",
				CallbackToken: "test-token", ProviderKind: "ci_agent_runner",
				Artifacts: []domaindelivery.ExecutionArtifact{{ID: "unverified", Kind: "test_report"}},
			}
			service := &Service{repo: repo}
			var settled []domaindelivery.ExecutionTask
			service.SetTestRunCallbackHandler(func(_ context.Context, task domaindelivery.ExecutionTask) error {
				settled = append(settled, task)
				return nil
			})
			input := domaindelivery.ExecutionCallbackInput{CallbackToken: "test-token", Status: "running"}
			if _, err := service.RecordCallback(t.Context(), input); err != nil || len(settled) != 0 {
				t.Fatalf("running callback settled a run: %v, %v", settled, err)
			}
			input.Status = status
			input.Payload = map[string]any{"reportUploadTicketId": "ticket", "reportArtifactId": "report"}
			if _, err := service.RecordCallback(t.Context(), input); err != nil {
				t.Fatal(err)
			}
			input.Status, input.Payload = "completed", map[string]any{"reportArtifactId": "late"}
			if _, err := service.RecordCallback(t.Context(), input); err != nil {
				t.Fatal(err)
			}
			if len(settled) != 2 {
				t.Fatalf("terminal callback and replay settled %d times", len(settled))
			}
			for _, task := range settled {
				if task.Status != status || task.Result["reportArtifactId"] != "report" || task.Result["reportUploadTicketId"] != "ticket" {
					t.Fatalf("settled unexpected result: %+v", task)
				}
			}
			bundle := repo.bundles["bundle"]
			if bundle.Status != "ready" || len(bundle.Metadata) != 1 || bundle.Metadata["build"] != "original" || len(repo.artifacts) != 0 {
				t.Fatalf("test callback modified bundle or published an unverified artifact: %+v, %+v", bundle, repo.artifacts)
			}
		})
	}
}
