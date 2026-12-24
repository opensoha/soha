package github

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
)

func testPipelineRequest(taskID string) domainbuild.PipelineRequest {
	return domainbuild.PipelineRequest{
		TaskID:    taskID,
		Image:     "ghcr.io/acme/demo:v1",
		CreatedAt: time.Now(),
		Spec: sohaapi.ExternalPipelineExecutionSpec{
			ProviderProjectID: "101",
			SourceCommit:      strings.Repeat("a", 40),
			PipelineCommit:    strings.Repeat("b", 40),
			Configuration: sohaapi.ExternalPipelineConfiguration{
				Provider:     sohaapi.ExternalPipelineGitHubActions,
				PipelineTag:  "soha-v1",
				ArtifactJob:  "publish",
				RegistryID:   "reg-1",
				WorkflowFile: "build.yml",
			},
		},
	}
}

func makeArtifactZip(t *testing.T, report []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("soha-artifact.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(report); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGitHubActionsPipelineLifecycleAndTagProtection(t *testing.T) {
	pipelineCommit := strings.Repeat("b", 40)
	imageDigest := "sha256:" + strings.Repeat("c", 64)
	taskID := "task-gh-1"
	req := testPipelineRequest(taskID)
	reportBytes, _ := json.Marshal(sohaapi.ExternalPipelineArtifactReport{
		Version:        1,
		TaskID:         taskID,
		PipelineID:     "9001",
		JobID:          "7001",
		SourceCommit:   req.Spec.SourceCommit,
		PipelineCommit: pipelineCommit,
		Image:          req.Image,
		ImageDigest:    imageDigest,
	})
	zipBytes := makeArtifactZip(t, reportBytes)
	var dispatched atomic.Bool
	var canceled atomic.Bool
	var tagProtected atomic.Bool
	tagProtected.Store(true)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repositories/101":
			_, _ = fmt.Fprint(w, `{"id":101,"full_name":"acme/demo","default_branch":"main"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/git/ref/tags/soha-v1":
			_, _ = fmt.Fprintf(w, `{"object":{"type":"commit","sha":"%s"}}`, pipelineCommit)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/tags/protection":
			if tagProtected.Load() {
				_, _ = fmt.Fprint(w, `[{"pattern":"soha-*"}]`)
			} else {
				_, _ = fmt.Fprint(w, `[]`)
			}
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/rulesets":
			_, _ = fmt.Fprint(w, `[]`)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/demo/actions/workflows/build.yml/dispatches":
			dispatched.Store(true)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/actions/workflows/build.yml/runs":
			if !dispatched.Load() {
				_, _ = fmt.Fprint(w, `{"workflow_runs":[]}`)
				return
			}
			_, _ = fmt.Fprintf(w, `{"workflow_runs":[{"id":9001,"name":"CI %s","display_title":"build %s","event":"workflow_dispatch","head_sha":"%s","status":"completed","conclusion":"success","html_url":"https://github.com/acme/demo/actions/runs/9001"}]}`, taskID, taskID, pipelineCommit)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/actions/runs/9001":
			_, _ = fmt.Fprintf(w, `{"id":9001,"name":"CI %s","display_title":"build %s","event":"workflow_dispatch","head_sha":"%s","status":"completed","conclusion":"success","html_url":"https://github.com/acme/demo/actions/runs/9001"}`, taskID, taskID, pipelineCommit)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/actions/runs/9001/jobs":
			_, _ = fmt.Fprint(w, `{"jobs":[{"id":7001,"name":"publish","status":"completed","conclusion":"success"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/actions/runs/9001/artifacts":
			_, _ = fmt.Fprint(w, `{"artifacts":[{"id":55,"name":"soha-artifact"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/actions/artifacts/55/zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipBytes)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/demo/actions/runs/9002/cancel":
			canceled.Store(true)
			w.WriteHeader(http.StatusAccepted)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/actions/runs/9002":
			_, _ = fmt.Fprintf(w, `{"id":9002,"name":"CI %s","event":"workflow_dispatch","head_sha":"%s","status":"in_progress"}`, taskID, pipelineCommit)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/actions/runs/9002/jobs":
			_, _ = fmt.Fprint(w, `{"jobs":[{"id":7002,"name":"publish","status":"in_progress"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewWithOptions(Options{Enabled: true, BaseURL: server.URL, Token: "gh-token"})

	// Unprotected tag must be rejected.
	tagProtected.Store(false)
	if _, err := client.ResolvePipelineTag(context.Background(), "101", "soha-v1"); err == nil {
		t.Fatal("expected unprotected tag rejection")
	}

	tagProtected.Store(true)
	commit, err := client.ResolvePipelineTag(context.Background(), "101", "soha-v1")
	if err != nil || commit != pipelineCommit {
		t.Fatalf("ResolvePipelineTag: %q %v", commit, err)
	}

	run, err := client.StartPipeline(context.Background(), req)
	if err != nil || run.RunID != "9001" || run.Status != "success" {
		t.Fatalf("StartPipeline: %+v %v", run, err)
	}

	inspection, err := client.InspectPipeline(context.Background(), req, "9001", false)
	if err != nil || !inspection.Run.StopConfirmed || inspection.ImageDigest != imageDigest || inspection.Run.ArtifactJobID != "7001" {
		t.Fatalf("InspectPipeline: %+v %v", inspection, err)
	}
	wantDigest := sha256.Sum256(reportBytes)
	if inspection.Run.ArtifactDigest != "sha256:"+hex.EncodeToString(wantDigest[:]) {
		t.Fatalf("unexpected artifact digest: %s", inspection.Run.ArtifactDigest)
	}

	stopInspection, err := client.InspectPipeline(context.Background(), req, "9002", true)
	if err != nil || stopInspection.Run.StopConfirmed || !canceled.Load() {
		t.Fatalf("expected cancel request without premature stop confirmation: %+v canceled=%v err=%v", stopInspection, canceled.Load(), err)
	}
}

func TestGitHubArtifactRedirectDropsAuthAndRejectsUnsafeTargets(t *testing.T) {
	if _, err := validateArtifactRedirectURL("http://blob.example.com/artifact.zip"); err == nil {
		t.Fatal("expected http redirect target to be rejected")
	}
	if _, err := validateArtifactRedirectURL("https://user:pass@blob.example.com/artifact.zip"); err == nil {
		t.Fatal("expected userinfo redirect target to be rejected")
	}
	if _, err := validateArtifactRedirectURL("https://127.0.0.1/artifact.zip"); err == nil {
		t.Fatal("expected private IP redirect target to be rejected")
	}

	var blobSawAuth atomic.Bool
	blobServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-GitHub-Api-Version") != "" {
			blobSawAuth.Store(true)
		}
		_, _ = w.Write([]byte("zip-bytes"))
	}))
	defer blobServer.Close()

	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://objects.githubusercontent.com/signed-zip?token=ok")
		w.WriteHeader(http.StatusFound)
	}))
	defer apiServer.Close()

	client := NewWithOptions(Options{Enabled: true, BaseURL: apiServer.URL, Token: "secret-gh-token"})
	redirectClient := blobServer.Client()
	baseTransport := redirectClient.Transport.(*http.Transport).Clone()
	redirectClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "objects.githubusercontent.com" {
			t.Fatalf("unexpected blob host %s", req.URL.Host)
		}
		req = req.Clone(req.Context())
		req.URL.Scheme = "https"
		req.URL.Host = strings.TrimPrefix(blobServer.URL, "https://")
		return baseTransport.RoundTrip(req)
	})
	client.artifactRedirect = redirectClient

	data, _, err := client.readBoundedRedirect(context.Background(), "/repos/acme/demo/actions/artifacts/55/zip", nil, "application/vnd.github+json", 1<<20)
	if err != nil {
		t.Fatalf("expected redirect download to succeed, got %v", err)
	}
	if string(data) != "zip-bytes" {
		t.Fatalf("unexpected artifact bytes: %q", string(data))
	}
	if blobSawAuth.Load() {
		t.Fatal("GitHub Authorization/API headers leaked to redirect origin")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
