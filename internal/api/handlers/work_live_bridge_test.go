package handlers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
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
		ID: spec.ID, Name: spec.Name, Version: spec.Version, Samples: samples, CreatedAt: spec.CreatedAt,
	})
}

func TestWorkLiveEngineBridge(t *testing.T) {
	engineBin := strings.TrimSpace(os.Getenv("SOHA_WORK_ENGINE_BIN"))
	if engineBin == "" {
		t.Skip("SOHA_WORK_ENGINE_BIN not set; skipping live cross-repo engine bridge test")
	}

	// 1. Start real Soha Core WorkHandler backed by real appwork.Service + contentdlp.Inspect.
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
	defer coreServer.Close()

	// 2. Launch real compiled soha-work-engine binary.
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	workDir := filepath.Join(tmp, "work")
	logDir := filepath.Join(tmp, "logs")
	wsDir := filepath.Join(tmp, "workspace")
	for _, d := range []string{dataDir, workDir, logDir, wsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	cmd := exec.Command(engineBin, "--port", "0", "--data-dir", dataDir, "--local")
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
	defer func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}()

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

	engineURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	httpClient := &http.Client{Timeout: 10 * time.Second}
	callJSON := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal %s: %v", path, err)
			}
			reader = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, engineURL+path, reader)
		if err != nil {
			t.Fatalf("new request %s: %v", path, err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		if out == nil {
			t.Logf("raw body for %s %s (%d): %s", method, path, resp.StatusCode, string(raw))
		}
		return resp.StatusCode, out
	}

	// 3. Configure engine -> registers device + fetches policy from real Core.
	code, cfgResp := callJSON(http.MethodPost, "/api/soha-work/configure", map[string]any{
		"coreBaseUrl": coreServer.URL,
		"bearerToken": "live-enterprise-token",
		"orgId":       "corp-a",
		"userId":      "u-live-1",
		"userName":    "fde-alice",
		"deviceId":    "dev-live-1",
	})
	if code != http.StatusOK {
		t.Fatalf("configure failed (%d): %+v", code, cfgResp)
	}
	pol := cfgResp["policy"].(map[string]any)
	if pol["mandatorySync"] != true || pol["byokDisabled"] != true || pol["cliGatewayRedirect"] != true {
		t.Fatalf("unexpected policy from Core: %+v", pol)
	}

	// 4. Enqueue 1 normal session + 1 message containing AWS key -> flush -> verify DLP & ack!
	code, _ = callJSON(http.MethodPost, "/api/soha-work/sync/enqueue", map[string]any{
		"entityType":  "session",
		"entityId":    "sess-live-1",
		"sessionId":   "sess-live-1",
		"payloadJson": `{"title":"Monthly Report"}`,
	})
	if code != http.StatusCreated {
		t.Fatalf("enqueue session failed: %d", code)
	}
	code, _ = callJSON(http.MethodPost, "/api/soha-work/sync/enqueue", map[string]any{
		"entityType":  "message",
		"entityId":    "msg-live-1",
		"sessionId":   "sess-live-1",
		"payloadJson": `{"role":"user","content":"token AKIAIOSFODNN7EXAMPLE"}`,
	})
	if code != http.StatusCreated {
		t.Fatalf("enqueue message failed: %d", code)
	}

	code, flushResp := callJSON(http.MethodPost, "/api/soha-work/sync/flush", map[string]any{"maxBatch": 50})
	if code != http.StatusOK {
		t.Fatalf("flush failed (%d): %+v", code, flushResp)
	}
	if flushResp["acceptedCount"] != float64(2) || flushResp["ackedSeq"] != float64(2) || flushResp["dlpMatchesCount"] != float64(1) {
		t.Fatalf("unexpected flush summary: %+v", flushResp)
	}

	// 5. Reconcile sync state against real Core.
	code, recResp := callJSON(http.MethodPost, "/api/soha-work/sync/reconcile", nil)
	if code != http.StatusOK || recResp["inSync"] != true || recResp["serverAckedSeq"] != float64(2) {
		t.Fatalf("unexpected reconcile result (%d): %+v", code, recResp)
	}

	// 6. Snapshot capture + mutate + rollback real file bytes.
	targetFile := filepath.Join(wsDir, "notes.txt")
	if err := os.WriteFile(targetFile, []byte("before-turn"), 0o644); err != nil {
		t.Fatalf("write target file: %v", err)
	}
	code, snapResp := callJSON(http.MethodPost, "/api/soha-work/snapshots/capture", map[string]any{
		"sessionId":     "sess-live-1",
		"turnId":        "turn-1",
		"workspacePath": wsDir,
		"relativePaths": []string{"notes.txt"},
	})
	if code != http.StatusCreated {
		t.Fatalf("snapshot capture failed (%d): %+v", code, snapResp)
	}
	snapID := snapResp["id"].(string)
	if err := os.WriteFile(targetFile, []byte("mutated-by-agent"), 0o644); err != nil {
		t.Fatalf("mutate target file: %v", err)
	}
	code, rbResp := callJSON(http.MethodPost, "/api/soha-work/snapshots/"+snapID+"/rollback", nil)
	if code != http.StatusOK || rbResp["rolledBackAt"] == nil {
		t.Fatalf("rollback failed (%d): %+v", code, rbResp)
	}
	restored, _ := os.ReadFile(targetFile)
	if string(restored) != "before-turn" {
		t.Fatalf("expected restored bytes 'before-turn', got %q", string(restored))
	}

	// 7. Submit feedback via engine -> real Core.
	code, fbResp := callJSON(http.MethodPost, "/api/soha-work/feedback", map[string]any{
		"category":    "sync",
		"summary":     "Live integration test feedback",
		"includeLogs": true,
	})
	if code != http.StatusCreated || fbResp["data"] == nil {
		t.Fatalf("feedback failed (%d): %+v", code, fbResp)
	}

	// 8. Check guard blocks dangerous command.
	code, guardResp := callJSON(http.MethodPost, "/api/soha-work/guard/evaluate", map[string]any{
		"action": "shell_command",
		"target": "rm -rf /",
	})
	if code != http.StatusOK || guardResp["decision"] != "block" {
		t.Fatalf("expected block on rm -rf /, got (%d): %+v", code, guardResp)
	}

	// 9. B3: Department-scoped catalog publish & clone + cross-department isolation.
	code, pubResp := callJSON(http.MethodPost, "/api/soha-work/catalog/assets", map[string]any{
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
	assetData := pubResp["data"].(map[string]any)
	assetID := assetData["id"].(string)

	code, cloneResp := callJSON(http.MethodPost, "/api/soha-work/catalog/assets/"+assetID+"/clone", nil)
	if code != http.StatusOK || cloneResp["data"].(map[string]any)["isolatedCopy"] != true {
		t.Fatalf("clone catalog failed (%d): %+v", code, cloneResp)
	}

	// Cross-department finance user must not see FDE asset.
	finReq, _ := http.NewRequest(http.MethodGet, coreServer.URL+"/api/v1/work/catalog/assets", nil)
	finReq.Header.Set("Authorization", "Bearer live-finance-token")
	finResp, err := httpClient.Do(finReq)
	if err != nil {
		t.Fatalf("finance catalog list failed: %v", err)
	}
	var finBody struct {
		Data []map[string]any `json:"data"`
	}
	_ = json.NewDecoder(finResp.Body).Decode(&finBody)
	finResp.Body.Close()
	if len(finBody.Data) != 0 {
		t.Fatalf("expected finance user to see 0 FDE assets, got %d", len(finBody.Data))
	}

	// 10. B3: Custom HTTP tool live credential redaction against local echo server.
	echoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"auth":%q,"aws":"AKIAIOSFODNN7EXAMPLE","ok":true}`, req.Header.Get("Authorization"))
	}))
	defer echoSrv.Close()
	parsedEcho, _ := url.Parse(echoSrv.URL)
	code, toolResp := callJSON(http.MethodPost, "/api/soha-work/http-tools", map[string]any{
		"name":         "Echo Live",
		"method":       "GET",
		"urlTemplate":  echoSrv.URL,
		"headers":      map[string]string{"Authorization": "Bearer live-secret-token-xyz"},
		"allowedHosts": []string{parsedEcho.Host},
	})
	if code != http.StatusOK {
		t.Fatalf("upsert http tool failed (%d): %+v", code, toolResp)
	}
	toolID := toolResp["id"].(string)
	code, execResp := callJSON(http.MethodPost, "/api/soha-work/http-tools/"+toolID+"/execute", map[string]any{"sessionId": "sess-live-1"})
	if code != http.StatusOK {
		t.Fatalf("execute http tool failed (%d): %+v", code, execResp)
	}
	execBody := execResp["body"].(string)
	if strings.Contains(execBody, "live-secret-token-xyz") || strings.Contains(execBody, "AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("credential leaked from HTTP tool execution: %s", execBody)
	}

	// 11. B3: Two-level memory sync & project thread create/resolve.
	code, memResp := callJSON(http.MethodPost, "/api/soha-work/memories", map[string]any{
		"scope": "global", "title": "Style", "content": "Prefer concise Chinese output",
	})
	if code != http.StatusOK || memResp["syncedAt"] == nil {
		t.Fatalf("memory sync failed (%d): %+v", code, memResp)
	}
	code, thResp := callJSON(http.MethodPost, "/api/soha-work/projects/proj-live/threads", map[string]any{
		"parentSessionId": "sess-live-1", "title": "Sub-thread check", "prompt": "Summarize risk",
	})
	if code != http.StatusCreated {
		t.Fatalf("create thread failed (%d): %+v", code, thResp)
	}
	thID := thResp["id"].(string)
	code, resResp := callJSON(http.MethodPost, "/api/soha-work/projects/proj-live/threads/"+thID+"/resolve", map[string]any{
		"summary": "Low risk verified",
	})
	if code != http.StatusOK || resResp["status"] != "resolved" {
		t.Fatalf("resolve thread failed (%d): %+v", code, resResp)
	}

	// 12. B3: Console admin governance overview, redacted session detail, skill extract, and dataset promotion into real aieval.Service!
	coreAdminCall := func(method, path string, body any) (int, map[string]any) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, coreServer.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer live-enterprise-token")
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("core %s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	code, detailResp := coreAdminCall(http.MethodGet, "/api/v1/work/admin/sessions/sess-live-1", nil)
	if code != http.StatusOK {
		t.Fatalf("admin session detail failed (%d): %+v", code, detailResp)
	}
	detailRaw, _ := json.Marshal(detailResp)
	if strings.Contains(string(detailRaw), "AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("AWS key leaked in admin session detail: %s", string(detailRaw))
	}

	code, skillResp := coreAdminCall(http.MethodPost, "/api/v1/work/admin/sessions/sess-live-1/extract-skill", map[string]any{
		"name": "Live Extracted SOP", "visibility": "organization",
	})
	if code != http.StatusCreated {
		t.Fatalf("extract skill failed (%d): %+v", code, skillResp)
	}

	code, dsResp := coreAdminCall(http.MethodPost, "/api/v1/work/admin/sessions/sess-live-1/promote-dataset", map[string]any{
		"name": "Live SFT Dataset", "format": "sft",
	})
	if code != http.StatusCreated {
		t.Fatalf("promote dataset failed (%d): %+v", code, dsResp)
	}
	datasets, err := evalSvc.ListDatasets(context.Background())
	if err != nil || len(datasets) != 1 {
		t.Fatalf("expected 1 persisted dataset in aieval.Service, got %d err=%v", len(datasets), err)
	}
	code, ovResp := coreAdminCall(http.MethodGet, "/api/v1/work/admin/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("admin overview failed (%d): %+v", code, ovResp)
	}
	ovData := ovResp["data"].(map[string]any)
	if ovData["extractedSkills"] != float64(1) || ovData["promotedDatasets"] != float64(1) {
		t.Fatalf("unexpected overview stats: %+v", ovData)
	}

	t.Log("LIVE_ENGINE_CORE_BRIDGE_B2_B3_OK")
}
