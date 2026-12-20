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
	var canceled atomic.Bool
	var sawValidSig atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if ts := r.Header.Get("X-Soha-Timestamp"); ts != "" {
			mac := hmac.New(sha256.New, []byte(secret))
			_, _ = mac.Write([]byte(ts + "."))
			_, _ = mac.Write(body)
			want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
			if r.Header.Get("X-Soha-Signature") == want {
				sawValidSig.Store(true)
			}
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/pipelines":
			_, _ = fmt.Fprint(w, `{"runId":"wh-run-1","status":"queued","url":"https://ci.example/runs/wh-run-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/pipelines/lookup":
			_, _ = fmt.Fprint(w, `{"found":true,"runId":"wh-run-1","status":"running"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/pipelines/wh-run-1":
			_ = json.NewEncoder(w).Encode(runPayload{
				RunID:         "wh-run-1",
				Status:        "success",
				StopConfirmed: true,
				ArtifactJobID: "job-1",
				Artifact: &sohaapi.ExternalPipelineArtifactReport{
					Version:        1,
					TaskID:         req.TaskID,
					PipelineID:     "wh-run-1",
					JobID:          "job-1",
					SourceCommit:   sourceCommit,
					PipelineCommit: sourceCommit,
					Image:          req.Image,
					ImageDigest:    imageDigest,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/pipelines/wh-run-2":
			_, _ = fmt.Fprint(w, `{"runId":"wh-run-2","status":"running","stopConfirmed":false}`)
		case r.Method == http.MethodPost && r.URL.Path == "/pipelines/wh-run-2/cancel":
			canceled.Store(true)
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWithOptions(Options{Enabled: true, BaseURL: server.URL, Token: "tok", SigningSecret: secret})
	if err := client.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection: %v", err)
	}
	run, err := client.StartPipeline(context.Background(), req)
	if err != nil || run.RunID != "wh-run-1" || !sawValidSig.Load() {
		t.Fatalf("StartPipeline: %+v sig=%v err=%v", run, sawValidSig.Load(), err)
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
	if err != nil || stopInsp.Run.StopConfirmed || !canceled.Load() {
		t.Fatalf("cancel failed: %+v canceled=%v err=%v", stopInsp, canceled.Load(), err)
	}
}
