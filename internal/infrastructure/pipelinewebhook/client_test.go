package pipelinewebhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
)

func TestWebhookPipelineSignDispatchInspectAndCancel(t *testing.T) {
	secret := strings.Repeat("k", 32)
	sourceCommit := strings.Repeat("a", 40)
	imageDigest := "sha256:" + strings.Repeat("d", 64)
	req := domainbuild.PipelineRequest{
		TaskID:    "task-wh-1",
		Image:     "registry.example/team/app:v1",
		CreatedAt: time.Now(),
		Spec: sohaapi.ExternalPipelineExecutionSpec{
			RepositoryID:       "repo-1",
			RepositoryURL:      "https://git.example/team/app.git",
			SourceConnectionID: "wh-int-1",
			ProviderProjectID:  "repo-1",
			SourceCommit:       sourceCommit,
			PipelineCommit:     sourceCommit,
			Configuration: sohaapi.ExternalPipelineConfiguration{
				Provider:             sohaapi.ExternalPipelineWebhook,
				PipelineTag:          "release",
				ArtifactJob:          "build",
				RegistryID:           "reg-1",
				WebhookIntegrationID: "wh-int-1",
			},
		},
	}
	fixture := &webhookPipelineTestFixture{request: req, secret: secret, imageDigest: imageDigest}
	server := httptest.NewServer(fixture)
	defer server.Close()

	client := NewWithOptions(Options{Enabled: true, BaseURL: server.URL, Token: "tok", SigningSecret: secret})
	if err := client.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}
	run, err := client.StartPipeline(context.Background(), req)
	if err != nil || run.RunID != "wh-run-1" || !fixture.sawValidSig.Load() {
		t.Fatalf("StartPipeline: %+v sig=%v err=%v", run, fixture.sawValidSig.Load(), err)
	}
	found, err := client.FindPipeline(context.Background(), req)
	if err != nil || found.RunID != "wh-run-1" {
		t.Fatalf("FindPipeline: %+v %v", found, err)
	}
	insp, err := client.InspectPipeline(context.Background(), req, "wh-run-1", false)
	if err != nil || !insp.Run.StopConfirmed || insp.ImageDigest != imageDigest || insp.Run.ArtifactJobID != "job-1" {
		t.Fatalf("InspectPipeline: %+v %v", insp, err)
	}
	stopInsp, err := client.InspectPipeline(context.Background(), req, "wh-run-2", true)
	if err != nil || stopInsp.Run.StopConfirmed || !fixture.canceled.Load() {
		t.Fatalf("cancel failed: %+v canceled=%v err=%v", stopInsp, fixture.canceled.Load(), err)
	}
}

type webhookPipelineTestFixture struct {
	request     domainbuild.PipelineRequest
	secret      string
	imageDigest string
	canceled    atomic.Bool
	sawValidSig atomic.Bool
}

func (f *webhookPipelineTestFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "could not read request body", http.StatusBadRequest)
		return
	}
	if ts := r.Header.Get("X-Soha-Timestamp"); ts != "" {
		mac := hmac.New(sha256.New, []byte(f.secret))
		_, _ = mac.Write([]byte(ts + "."))
		_, _ = mac.Write(body)
		want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if r.Header.Get("X-Soha-Signature") == want {
			f.sawValidSig.Store(true)
		}
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /health":
		w.WriteHeader(http.StatusOK)
	case "POST /pipelines":
		_, _ = fmt.Fprint(w, `{"runId":"wh-run-1","status":"queued","url":"https://ci.example/runs/wh-run-1"}`)
	case "GET /pipelines/lookup":
		_, _ = fmt.Fprint(w, `{"found":true,"runId":"wh-run-1","status":"running"}`)
	case "GET /pipelines/wh-run-1":
		_ = json.NewEncoder(w).Encode(runPayload{
			RunID:         "wh-run-1",
			Status:        "success",
			StopConfirmed: true,
			ArtifactJobID: "job-1",
			Artifact: &sohaapi.ExternalPipelineArtifactReport{
				Version:        1,
				TaskID:         f.request.TaskID,
				PipelineID:     "wh-run-1",
				JobID:          "job-1",
				SourceCommit:   f.request.Spec.SourceCommit,
				PipelineCommit: f.request.Spec.PipelineCommit,
				Image:          f.request.Image,
				ImageDigest:    f.imageDigest,
			},
		})
	case "GET /pipelines/wh-run-2":
		_, _ = fmt.Fprint(w, `{"runId":"wh-run-2","status":"running","stopConfirmed":false}`)
	case "POST /pipelines/wh-run-2/cancel":
		f.canceled.Store(true)
		w.WriteHeader(http.StatusAccepted)
	default:
		http.NotFound(w, r)
	}
}
