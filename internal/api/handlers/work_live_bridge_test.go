package handlers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appaieval "github.com/opensoha/soha/internal/application/aieval"
	appwork "github.com/opensoha/soha/internal/application/work"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	workrepo "github.com/opensoha/soha/internal/repository/work"
	"github.com/stretchr/testify/require"
)

type liveTestRolePerms map[string][]string

func (m liveTestRolePerms) ListRolePermissions(context.Context) (map[string][]string, error) {
	return m, nil
}

type liveTokenParser struct{}

func (liveTokenParser) ParseAccessToken(_ context.Context, token string) (domainidentity.Principal, domainidentity.AccessContext, error) {
	if token == "live-finance-token" {
		return domainidentity.Principal{
			UserID:         "u-finance-1",
			UserName:       "bob-finance",
			Roles:          []string{"member"},
			Teams:          []string{"finance"},
			PermissionKeys: []string{appaccess.PermObserveAIChatUse},
		}, domainidentity.AccessContext{}, nil
	}
	return domainidentity.Principal{
		UserID:   "u-live-1",
		UserName: "fde-alice",
		Roles:    []string{"member", "work-admin"},
		Teams:    []string{"fde"},
		PermissionKeys: []string{
			appaccess.PermObserveAIChatUse,
			appaccess.PermAIOperationsView,
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "delete"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermAIEvaluationsManage, "create"),
		},
	}, domainidentity.AccessContext{}, nil
}

type liveEvalAdapter struct {
	evals *appaieval.Service
}

func (a liveEvalAdapter) PutDataset(ctx context.Context, spec appwork.EvaluationDatasetSpec) error {
	samples := make([]appaieval.DatasetSample, 0, len(spec.Samples))
	for _, s := range spec.Samples {
		samples = append(samples, appaieval.DatasetSample{
			ID: s.ID, Input: s.Input, ExpectedFacts: s.ExpectedFacts, ExpectedSources: s.ExpectedSources,
		})
	}
	return a.evals.PutDataset(ctx, appaieval.Dataset{
		SchemaVersion: "opensoha.dev/evaluation-dataset/v1",
		ID:            spec.ID, Name: spec.Name, Version: spec.Version, Samples: samples, CreatedAt: spec.CreatedAt,
	})
}

func TestWorkLiveEngineBridge(t *testing.T) {
	engineBin := strings.TrimSpace(os.Getenv("SOHA_WORK_ENGINE_BIN"))
	if engineBin == "" {
		t.Skip("SOHA_WORK_ENGINE_BIN not set; skipping live cross-repo engine bridge test")
	}

	coreServer, evalSvc := newLiveWorkCore(t)
	engineURL, workspace := startLiveWorkEngine(t, engineBin)
	httpClient := &http.Client{Timeout: 10 * time.Second}
	engine := liveWorkHTTP{client: httpClient, url: engineURL}
	finance := liveWorkHTTP{client: httpClient, url: coreServer.URL, token: "live-finance-token"}
	admin := liveWorkHTTP{client: httpClient, url: coreServer.URL, token: "live-enterprise-token"}

	checkLiveWorkSync(t, engine, coreServer.URL)
	checkLiveWorkSnapshotsAndFeedback(t, engine, workspace)
	checkLiveWorkCatalog(t, engine, finance)
	checkLiveWorkToolsAndThreads(t, engine)
	checkLiveWorkGovernance(t, admin, evalSvc)
	t.Log("LIVE_ENGINE_CORE_BRIDGE_B2_B3_OK")
}

const liveWorkDLPExample = "AKIAIOSFODNN7EXAMPLE" // #nosec G101 -- Public AWS documentation example used to exercise DLP.

type liveWorkHTTP struct {
	client *http.Client
	url    string
	token  string
}

func (h liveWorkHTTP) request(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, h.url+path, reader)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if h.token != "" {
		req.Header.Set("Authorization", "Bearer "+h.token)
	}
	resp, err := h.client.Do(req)
	require.NoError(t, err, "%s %s", method, path)
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("close response for %s %s: %v", method, path, err)
		}
	}()
	var out map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&out), "%s %s (%d)", method, path, resp.StatusCode)
	return resp.StatusCode, out
}

func liveWorkResponseID(t *testing.T, response map[string]any) string {
	t.Helper()
	id, ok := response["id"].(string)
	require.True(t, ok, "response returned no ID")
	require.NotEmpty(t, id)
	return id
}

func newLiveWorkCore(t *testing.T) (*httptest.Server, *appaieval.Service) {
	t.Helper()
	repo := workrepo.NewMemoryRepository()
	resolver := appaccess.NewPermissionResolver(liveTestRolePerms{
		"member": {appaccess.PermObserveAIChatUse},
		"work-admin": {
			appaccess.PermObserveAIChatUse,
			appaccess.PermAIOperationsView,
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "delete"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermAIEvaluationsManage, "create"),
		},
	})
	svc, err := appwork.New(repo, resolver, nil, appwork.Options{
		MinClientVersion: "0.2.2",
		PolicyVersion:    "live-test-1",
	})
	if err != nil {
		t.Fatalf("new work service: %v", err)
	}
	evalSvc := appaieval.MustNewService(appaieval.NewMemoryStore())
	svc.SetEvaluationDatasetPort(liveEvalAdapter{evals: evalSvc})
	handler := NewWorkHandler(svc)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(apiMiddleware.BuildPrincipalMiddleware(cfgpkg.AuthConfig{}, liveTokenParser{}))
	v1 := r.Group("/api/v1")
	v1.POST("/work/devices/register", handler.RegisterDevice)
	v1.GET("/work/policy", handler.GetPolicy)
	v1.POST("/work/sync/outbox", handler.IngestOutbox)
	v1.POST("/work/sync/reconcile", handler.ReconcileSync)
	v1.POST("/work/artifacts/upload-ticket", handler.CreateArtifactUploadTicket)
	v1.GET("/work/usage/summary", handler.GetUsageSummary)
	v1.POST("/work/feedback", handler.SubmitFeedback)
	v1.GET("/work/catalog/assets", handler.ListCatalogAssets)
	v1.POST("/work/catalog/assets", handler.PublishCatalogAsset)
	v1.POST("/work/catalog/assets/:assetID/clone", handler.CloneCatalogAsset)
	v1.GET("/work/projects/:projectID/threads", handler.ListProjectThreads)
	v1.POST("/work/projects/:projectID/threads", handler.CreateProjectThread)
	v1.POST("/work/projects/:projectID/threads/:threadID/resolve", handler.ResolveProjectThread)
	v1.GET("/work/memories", handler.ListMemories)
	v1.POST("/work/memories", handler.UpsertMemory)
	v1.DELETE("/work/memories/:memoryID", handler.DeleteMemory)
	v1.GET("/work/materials", handler.ListMaterials)
	v1.POST("/work/materials/:artifactID/favorite", handler.SetMaterialFavorite)
	v1.GET("/work/admin/overview", handler.GetAdminOverview)
	v1.GET("/work/admin/sessions", handler.ListAdminSessions)
	v1.GET("/work/admin/sessions/:sessionID", handler.GetAdminSessionDetail)
	v1.POST("/work/admin/sessions/:sessionID/tags", handler.UpdateSessionTags)
	v1.POST("/work/admin/sessions/:sessionID/extract-skill", handler.ExtractSessionSkill)
	v1.POST("/work/admin/sessions/:sessionID/promote-dataset", handler.PromoteSessionDataset)

	coreServer := httptest.NewServer(r)
	t.Cleanup(coreServer.Close)
	return coreServer, evalSvc
}

func startLiveWorkEngine(t *testing.T, engineBin string) (string, string) {
	t.Helper()
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	workDir := filepath.Join(tmp, "work")
	logDir := filepath.Join(tmp, "logs")
	wsDir := filepath.Join(tmp, "workspace")
	for _, d := range []string{dataDir, workDir, logDir, wsDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	cmd := exec.Command(engineBin, "--port", "0", "--data-dir", dataDir, "--local") // #nosec G204 G702 -- The developer explicitly selects the local test binary and the test fixes every argument.
	cmd.Env = append(os.Environ(),
		"SOHA_WORK_WORK_DIR="+workDir,
		"SOHA_WORK_LOG_DIR="+logDir,
		"SOHA_WORK_ENGINE_BOOTSTRAP_SECRET=live-smoke-secret",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start engine: %v", err)
	}
	t.Cleanup(func() { stopLiveWorkEngine(t, cmd) })

	portCh := make(chan int, 1)
	readyCh := make(chan struct{}, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "SOHA_WORK_ENGINE_LISTENING ") {
				var p struct {
					Port int `json:"port"`
				}
				if json.Unmarshal([]byte(strings.TrimPrefix(line, "SOHA_WORK_ENGINE_LISTENING ")), &p) == nil {
					portCh <- p.Port
				}
			}
			if line == "SOHA_WORK_ENGINE_READY" {
				readyCh <- struct{}{}
			}
		}
	}()

	var port int
	select {
	case port = <-portCh:
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for SOHA_WORK_ENGINE_LISTENING")
	}
	select {
	case <-readyCh:
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting for SOHA_WORK_ENGINE_READY")
	}

	return fmt.Sprintf("http://127.0.0.1:%d", port), wsDir
}

func stopLiveWorkEngine(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("terminate work engine: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var waitErr error
	select {
	case waitErr = <-done:
	case <-time.After(5 * time.Second):
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Errorf("kill work engine: %v", err)
		}
		waitErr = <-done
	}
	if waitErr != nil && (cmd.ProcessState == nil || cmd.ProcessState.Exited()) {
		t.Errorf("wait for work engine: %v", waitErr)
	}
}

func checkLiveWorkSync(t *testing.T, engine liveWorkHTTP, coreURL string) {
	t.Helper()
	code, cfgResp := engine.request(t, http.MethodPost, "/api/soha-work/configure", map[string]any{
		"coreBaseUrl": coreURL,
		"bearerToken": "live-enterprise-token",
		"orgId":       "corp-a",
		"userId":      "u-live-1",
		"userName":    "fde-alice",
		"deviceId":    "dev-live-1",
	})
	if code != http.StatusOK {
		t.Fatalf("configure failed (%d): %+v", code, cfgResp)
	}
	pol, ok := cfgResp["policy"].(map[string]any)
	require.True(t, ok, "configure returned no policy")
	if pol["mandatorySync"] != true || pol["byokDisabled"] != true || pol["cliGatewayRedirect"] != true {
		t.Fatalf("unexpected policy from Core: %+v", pol)
	}

	// 4. Enqueue 1 normal session + 1 message containing AWS key -> flush -> verify DLP & ack!
	code, _ = engine.request(t, http.MethodPost, "/api/soha-work/sync/enqueue", map[string]any{
		"entityType":  "session",
		"entityId":    "sess-live-1",
		"sessionId":   "sess-live-1",
		"payloadJson": `{"title":"Monthly Report"}`,
	})
	if code != http.StatusCreated {
		t.Fatalf("enqueue session failed: %d", code)
	}
	code, _ = engine.request(t, http.MethodPost, "/api/soha-work/sync/enqueue", map[string]any{
		"entityType":  "message",
		"entityId":    "msg-live-1",
		"sessionId":   "sess-live-1",
		"payloadJson": `{"role":"user","content":"token ` + liveWorkDLPExample + `"}`,
	})
	if code != http.StatusCreated {
		t.Fatalf("enqueue message failed: %d", code)
	}

	code, flushResp := engine.request(t, http.MethodPost, "/api/soha-work/sync/flush", map[string]any{"maxBatch": 50})
	if code != http.StatusOK {
		t.Fatalf("flush failed (%d): %+v", code, flushResp)
	}
	if flushResp["acceptedCount"] != float64(2) || flushResp["ackedSeq"] != float64(2) || flushResp["dlpMatchesCount"] != float64(1) {
		t.Fatalf("unexpected flush summary: %+v", flushResp)
	}

	// 5. Reconcile sync state against real Core.
	code, recResp := engine.request(t, http.MethodPost, "/api/soha-work/sync/reconcile", nil)
	if code != http.StatusOK || recResp["inSync"] != true || recResp["serverAckedSeq"] != float64(2) {
		t.Fatalf("unexpected reconcile result (%d): %+v", code, recResp)
	}
}

func checkLiveWorkSnapshotsAndFeedback(t *testing.T, engine liveWorkHTTP, wsDir string) {
	t.Helper()
	workspace, err := os.OpenRoot(wsDir)
	require.NoError(t, err)
	defer func() {
		if err := workspace.Close(); err != nil {
			t.Errorf("close workspace: %v", err)
		}
	}()
	require.NoError(t, workspace.WriteFile("notes.txt", []byte("before-turn"), 0o600))
	code, snapResp := engine.request(t, http.MethodPost, "/api/soha-work/snapshots/capture", map[string]any{
		"sessionId":     "sess-live-1",
		"turnId":        "turn-1",
		"workspacePath": wsDir,
		"relativePaths": []string{"notes.txt"},
	})
	if code != http.StatusCreated {
		t.Fatalf("snapshot capture failed (%d): %+v", code, snapResp)
	}
	snapID := liveWorkResponseID(t, snapResp)
	require.NoError(t, workspace.WriteFile("notes.txt", []byte("mutated-by-agent"), 0o600))
	code, rbResp := engine.request(t, http.MethodPost, "/api/soha-work/snapshots/"+snapID+"/rollback", nil)
	if code != http.StatusOK || rbResp["rolledBackAt"] == nil {
		t.Fatalf("rollback failed (%d): %+v", code, rbResp)
	}
	restored, err := workspace.ReadFile("notes.txt")
	require.NoError(t, err)
	if string(restored) != "before-turn" {
		t.Fatalf("expected restored bytes 'before-turn', got %q", string(restored))
	}

	// 7. Submit feedback via engine -> real Core.
	code, fbResp := engine.request(t, http.MethodPost, "/api/soha-work/feedback", map[string]any{
		"category":    "sync",
		"summary":     "Live integration test feedback",
		"includeLogs": true,
	})
	if code != http.StatusCreated || fbResp["data"] == nil {
		t.Fatalf("feedback failed (%d): %+v", code, fbResp)
	}

	// 8. Check guard blocks dangerous command.
	code, guardResp := engine.request(t, http.MethodPost, "/api/soha-work/guard/evaluate", map[string]any{
		"action": "shell_command",
		"target": "rm -rf /",
	})
	if code != http.StatusOK || guardResp["decision"] != "block" {
		t.Fatalf("expected block on rm -rf /, got (%d): %+v", code, guardResp)
	}
}

func checkLiveWorkCatalog(t *testing.T, engine, finance liveWorkHTTP) {
	t.Helper()
	code, pubResp := engine.request(t, http.MethodPost, "/api/soha-work/catalog/assets", map[string]any{
		"kind":           "assistant",
		"name":           "FDE Triage Helper",
		"description":    "Shared inside FDE department only",
		"visibility":     "department",
		"targetTeamIds":  []string{"fde"},
		"definitionJson": `{"prompt":"Help triage issues"}`,
	})
	if code != http.StatusCreated {
		t.Fatalf("publish catalog failed (%d): %+v", code, pubResp)
	}
	assetData, ok := pubResp["data"].(map[string]any)
	require.True(t, ok, "publish returned no asset")
	assetID := liveWorkResponseID(t, assetData)

	code, cloneResp := engine.request(t, http.MethodPost, "/api/soha-work/catalog/assets/"+assetID+"/clone", nil)
	cloneData, ok := cloneResp["data"].(map[string]any)
	if code != http.StatusOK || !ok || cloneData["isolatedCopy"] != true {
		t.Fatalf("clone catalog failed (%d): %+v", code, cloneResp)
	}

	code, finResp := finance.request(t, http.MethodGet, "/api/v1/work/catalog/assets", nil)
	require.Equal(t, http.StatusOK, code)
	require.Empty(t, finResp["data"], "finance user must not see the FDE asset")
}

func checkLiveWorkToolsAndThreads(t *testing.T, engine liveWorkHTTP) {
	t.Helper()
	echoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		err := json.NewEncoder(w).Encode(map[string]any{
			"auth": req.Header.Get("Authorization"), "aws": liveWorkDLPExample, "ok": true,
		})
		if err != nil {
			t.Errorf("encode echo response: %v", err)
		}
	}))
	defer echoSrv.Close()
	parsedEcho, err := url.Parse(echoSrv.URL)
	require.NoError(t, err)
	code, toolResp := engine.request(t, http.MethodPost, "/api/soha-work/http-tools", map[string]any{
		"name":         "Echo Live",
		"method":       "GET",
		"urlTemplate":  echoSrv.URL,
		"headers":      map[string]string{"Authorization": "Bearer live-secret-token-xyz"},
		"allowedHosts": []string{parsedEcho.Host},
	})
	if code != http.StatusOK {
		t.Fatalf("upsert http tool failed (%d): %+v", code, toolResp)
	}
	toolID := liveWorkResponseID(t, toolResp)
	code, execResp := engine.request(t, http.MethodPost, "/api/soha-work/http-tools/"+toolID+"/execute", map[string]any{"sessionId": "sess-live-1"})
	if code != http.StatusOK {
		t.Fatalf("execute http tool failed (%d): %+v", code, execResp)
	}
	execBody, ok := execResp["body"].(string)
	require.True(t, ok, "execution returned no body")
	if strings.Contains(execBody, "live-secret-token-xyz") || strings.Contains(execBody, liveWorkDLPExample) {
		t.Fatalf("credential leaked from HTTP tool execution: %s", execBody)
	}

	// 11. B3: Two-level memory sync & project thread create/resolve.
	code, memResp := engine.request(t, http.MethodPost, "/api/soha-work/memories", map[string]any{
		"scope": "global", "title": "Style", "content": "Prefer concise Chinese output",
	})
	if code != http.StatusOK || memResp["syncedAt"] == nil {
		t.Fatalf("memory sync failed (%d): %+v", code, memResp)
	}
	code, thResp := engine.request(t, http.MethodPost, "/api/soha-work/projects/proj-live/threads", map[string]any{
		"parentSessionId": "sess-live-1", "title": "Sub-thread check", "prompt": "Summarize risk",
	})
	if code != http.StatusCreated {
		t.Fatalf("create thread failed (%d): %+v", code, thResp)
	}
	thID := liveWorkResponseID(t, thResp)
	code, resResp := engine.request(t, http.MethodPost, "/api/soha-work/projects/proj-live/threads/"+thID+"/resolve", map[string]any{
		"summary": "Low risk verified",
	})
	if code != http.StatusOK || resResp["status"] != "resolved" {
		t.Fatalf("resolve thread failed (%d): %+v", code, resResp)
	}
}

func checkLiveWorkGovernance(t *testing.T, admin liveWorkHTTP, evalSvc *appaieval.Service) {
	t.Helper()
	code, detailResp := admin.request(t, http.MethodGet, "/api/v1/work/admin/sessions/sess-live-1", nil)
	if code != http.StatusOK {
		t.Fatalf("admin session detail failed (%d): %+v", code, detailResp)
	}
	detailRaw, err := json.Marshal(detailResp)
	require.NoError(t, err)
	if strings.Contains(string(detailRaw), liveWorkDLPExample) {
		t.Fatalf("AWS key leaked in admin session detail: %s", string(detailRaw))
	}

	code, skillResp := admin.request(t, http.MethodPost, "/api/v1/work/admin/sessions/sess-live-1/extract-skill", map[string]any{
		"name": "Live Extracted SOP", "visibility": "organization",
	})
	if code != http.StatusCreated {
		t.Fatalf("extract skill failed (%d): %+v", code, skillResp)
	}

	code, dsResp := admin.request(t, http.MethodPost, "/api/v1/work/admin/sessions/sess-live-1/promote-dataset", map[string]any{
		"name": "Live SFT Dataset", "format": "sft",
	})
	if code != http.StatusCreated {
		t.Fatalf("promote dataset failed (%d): %+v", code, dsResp)
	}
	datasets, err := evalSvc.ListDatasets(context.Background())
	if err != nil || len(datasets) != 1 {
		t.Fatalf("expected 1 persisted dataset in aieval.Service, got %d err=%v", len(datasets), err)
	}
	code, ovResp := admin.request(t, http.MethodGet, "/api/v1/work/admin/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("admin overview failed (%d): %+v", code, ovResp)
	}
	ovData, ok := ovResp["data"].(map[string]any)
	require.True(t, ok, "overview returned no data")
	if ovData["extractedSkills"] != float64(1) || ovData["promotedDatasets"] != float64(1) {
		t.Fatalf("unexpected overview stats: %+v", ovData)
	}
}
