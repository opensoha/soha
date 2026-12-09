package runner

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func TestBuildArtifactStreamsChunkedUploadAndValidatesServerDigest(t *testing.T) {
	oldThreshold, oldPartSize := chunkUploadThreshold, chunkUploadPartSize
	chunkUploadThreshold, chunkUploadPartSize = 4, 3
	t.Cleanup(func() { chunkUploadThreshold, chunkUploadPartSize = oldThreshold, oldPartSize })

	for _, corrupt := range []bool{false, true} {
		t.Run(fmt.Sprintf("server_digest_mismatch=%v", corrupt), func(t *testing.T) {
			const data = "abcdefg"
			workspace := t.TempDir()
			if err := os.WriteFile(filepath.Join(workspace, "app.zip"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(workspace)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			digest := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
			if corrupt {
				digest = strings.Repeat("0", 64)
			}
			client, uploaded := fakeChunkedArtifactClient(t, digest)
			ticket, err := uploadBuildArtifactWithTicket(t.Context(), client, ExecutionTask{ID: "task", CallbackToken: "callback"},
				root, "app.zip", "application/zip", "chosen-storage", map[string]string{"channel": "stable"})
			if corrupt {
				if err == nil || !strings.Contains(err.Error(), "digest, size or completion") {
					t.Fatalf("mismatched result = %+v, error = %v", ticket, err)
				}
			} else if err != nil || ticket.ArtifactID != "artifact" || ticket.SizeBytes != int64(len(data)) {
				t.Fatalf("result = %+v, error = %v", ticket, err)
			}
			if !slices.Equal(*uploaded, []string{"abc", "def", "g"}) {
				t.Fatalf("parts = %q", *uploaded)
			}
		})
	}
}

func fakeChunkedArtifactClient(t *testing.T, completionDigest string) (*sohaapi.Client, *[]string) {
	t.Helper()
	var uploaded []string
	var ticket sohaapi.DeliveryArtifactUploadTicket
	transport := artifactUploadTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/api/v1/delivery/execution-tasks/task/artifact-upload-tickets" && req.Method == http.MethodPost {
			var input sohaapi.DeliveryArtifactUploadTicketRequest
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
				return nil, err
			}
			if input.ArtifactKind != "package_file" || input.UploadMode != "chunked" || input.ExpectedPartCount != 3 ||
				input.MaxBytes != 7 || input.StorageIntegrationID != "chosen-storage" || input.FileMetadata["channel"] != "stable" {
				return nil, fmt.Errorf("chunked issue payload = %+v", input)
			}
			ticket = sohaapi.DeliveryArtifactUploadTicket{
				ID: "ticket", ExecutionTaskID: "task", Status: "issued", RelativePath: input.RelativePath, MaxBytes: input.MaxBytes,
				UploadMode: "chunked", ExpectedPartCount: 3, UploadToken: "short-lived", UploadURL: artifactUploadPath + "ticket",
				StorageIntegrationID: "chosen-storage",
			}
			return artifactUploadResponse(t, http.StatusCreated, ticket), nil
		}
		if req.Header.Get("Authorization") != "Bearer short-lived" {
			return nil, errors.New("invalid upload authentication")
		}
		completion := artifactUploadPath + "ticket/complete"
		if req.URL.Path == completion && req.Method == http.MethodPost {
			final := ticket
			final.Status, final.ArtifactID, final.Sha256, final.SizeBytes = "completed", "artifact", completionDigest, 7
			return artifactUploadResponse(t, http.StatusOK, final), nil
		}
		if req.URL.Path != fmt.Sprintf("%sticket/parts/%d", artifactUploadPath, len(uploaded)+1) || req.Method != http.MethodPut {
			return nil, fmt.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
		}
		data, err := io.ReadAll(req.Body)
		if err != nil || req.ContentLength != int64(len(data)) {
			return nil, fmt.Errorf("read chunk of %d bytes: %v", req.ContentLength, err)
		}
		uploaded = append(uploaded, string(data))
		return artifactUploadResponse(t, http.StatusOK, ticket), nil
	})
	client := sohaapi.NewClient("https://control.invalid/api/v1", sohaapi.WithHTTPClient(&http.Client{Transport: transport}))
	return client, &uploaded
}

func TestBuildArtifactWorkspaceRejectsUnsafeOutputPaths(t *testing.T) {
	workspace := t.TempDir()
	if err := os.Mkdir(filepath.Join(workspace, "dist"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "dist", "app.dmg"), []byte("package"), 0600); err != nil {
		t.Fatal(err)
	}
	external := t.TempDir()
	if err := os.WriteFile(filepath.Join(external, "secret.dmg"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(workspace, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(external, "secret.dmg"), filepath.Join(workspace, "dist", "link.zip")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, path := range []string{"../dist/app.dmg", "/dist/app.dmg", "dist", "dist/link.zip", "linked/*.dmg", "*/*.dmg", "dist/[", "dist/\r*", "missing.*"} {
		if _, err := resolveBuildArtifactPaths(root, []string{path}); err == nil {
			t.Errorf("accepted unsafe or empty pattern %q", path)
		}
	}
	files, err := resolveBuildArtifactPaths(root, []string{"dist/app.dmg", "dist/*.dmg"})
	if err != nil || !slices.Equal(files, []string{"dist/app.dmg"}) {
		t.Fatalf("matches = %v, error = %v", files, err)
	}
}

func TestWorkspaceBuildCompletionReportsUploadedPackageFiles(t *testing.T) {
	const relative, data = "mac-arm64.dmg", "package"
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, relative), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, ".soha-artifact-meta.json"), []byte(`{"files":{"mac-arm64.dmg":{"channel":"stable"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	task := ExecutionTask{
		ID: "task", CallbackToken: "callback", TaskKind: "build",
		Payload: map[string]any{
			"outputKind": "app_package", "imageTag": "v1.2.3",
			"artifactUploadPlan": map[string]any{
				"outputPaths": []string{"*.dmg"}, "storageIntegrationId": "store",
				"maxTotalBytes": 7, "requiredMetadataKeys": []string{"channel"},
			},
		},
	}
	uploaded := false
	var callback callbackRequest
	runner := New(cfgpkg.ControlPlaneConfig{BaseURL: "https://control.invalid/api/v1"}, nil)
	runner.httpClient.Transport = artifactUploadTestTransport(func(req *http.Request) (*http.Response, error) {
		return fakePackageBuildRequest(t, req, task, relative, data, &uploaded, &callback)
	})
	runner.finishWorkspaceBuild(t.Context(), t.Context(), task, nil, "runner", workspace)
	files := mapSliceValue(callback.Payload["packageFiles"])
	if !uploaded || callback.Status != "completed" || callback.Payload["outputKind"] != "app_package" || len(files) != 1 ||
		len(mapSliceValue(callback.Payload["artifacts"])) != 1 || files[0]["artifactId"] != "artifact" || files[0]["appVersion"] != "v1.2.3" {
		t.Fatalf("uploaded = %v, callback = %+v", uploaded, callback)
	}
}

func fakePackageBuildRequest(t *testing.T, req *http.Request, task ExecutionTask, relative, content string, uploaded *bool, callback *callbackRequest) (*http.Response, error) {
	switch req.URL.Path {
	case "/api/v1/delivery/execution-tasks/task/artifact-upload-tickets":
		var input sohaapi.DeliveryArtifactUploadTicketRequest
		if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
			return nil, err
		}
		if input.StorageIntegrationID != "store" || input.RelativePath != relative ||
			input.FileMetadata["channel"] != "stable" || input.FileMetadata["platform"] != "darwin" || input.FileMetadata["arch"] != "arm64" {
			return nil, fmt.Errorf("unexpected ticket input %+v", input)
		}
		ticket := sohaapi.DeliveryArtifactUploadTicket{
			ID: "ticket", ExecutionTaskID: task.ID, RelativePath: relative, MaxBytes: input.MaxBytes, Status: "issued",
			StorageIntegrationID: "store", UploadToken: "upload", UploadURL: artifactUploadPath + "ticket",
		}
		return artifactUploadResponse(t, http.StatusCreated, ticket), nil
	case artifactUploadPath + "ticket":
		data, err := io.ReadAll(req.Body)
		if err != nil || string(data) != content || req.Method != http.MethodPut {
			return nil, fmt.Errorf("unexpected package upload %q, err = %v", data, err)
		}
		*uploaded = true
		ticket := sohaapi.DeliveryArtifactUploadTicket{
			ID: "ticket", ArtifactID: "artifact", Status: "completed", SizeBytes: int64(len(data)),
			Sha256: fmt.Sprintf("%x", sha256.Sum256(data)),
		}
		return artifactUploadResponse(t, http.StatusOK, ticket), nil
	case "/api/v1/delivery/execution-callbacks":
		if err := json.NewDecoder(req.Body).Decode(callback); err != nil {
			return nil, err
		}
		result := `{"data":{"id":"task","status":"completed"}}`
		return &http.Response{StatusCode: http.StatusAccepted, Body: io.NopCloser(strings.NewReader(result))}, nil
	default:
		return nil, fmt.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
	}
}

func TestSigningSecretFilesArePrivateRedactedAndWipedOnCancellation(t *testing.T) {
	const decoded, raw = "private signing value", "raw password"
	values := map[string]string{"SIGNING_KEY": "base64:" + base64.StdEncoding.EncodeToString([]byte(decoded)), "SIGNING_PASSWORD": raw}
	ctx, cancel := context.WithCancel(context.WithValue(t.Context(), secretValuesContextKey{}, values))
	defer cancel()
	signed, dir, err := prepareSigningSecrets(ctx, []string{"SIGNING_KEY", "SIGNING_PASSWORD"})
	if err != nil {
		t.Fatal(err)
	}
	defer secureWipeDir(dir)
	checkSigningFile(t, dir.path, "SIGNING_KEY", decoded)
	checkSigningFile(t, dir.path, "SIGNING_PASSWORD", raw)
	env := secretEnvironment(signed)
	if !slices.Contains(env, "SOHA_SIGNING_DIR="+dir.path) ||
		!slices.Contains(env, "SIGNING_KEY_FILE="+filepath.Join(dir.path, "SIGNING_KEY.secret")) ||
		slices.Contains(env, "SIGNING_PASSWORD="+raw) {
		t.Fatal("unexpected signing environment")
	}
	redacted, ok := redactResolvedSecretValues(signed, []string{decoded, raw}).([]string)
	if !ok || !slices.Equal(redacted, []string{"[REDACTED]", "[REDACTED]"}) {
		t.Fatal("signing material appeared in redacted logs")
	}
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(filepath.Join(dir.path, "SIGNING_KEY.secret"), moved); err != nil {
		t.Fatal(err)
	}
	cancel()
	secureWipeDir(dir)
	remaining, err := os.ReadFile(moved) // #nosec G304 -- temp test file created via t.TempDir.
	if err != nil || string(remaining) != strings.Repeat("\x00", len(decoded)) {
		t.Fatal("renamed signing secret content was not wiped")
	}
	if _, err := os.Stat(dir.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("signing directory remains: %v", err)
	}
}

func checkSigningFile(t *testing.T, dir, alias, expected string) {
	t.Helper()
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("invalid signing directory permissions: %v", err)
	}
	file := filepath.Join(dir, alias+".secret")
	info, err = os.Stat(file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("invalid signing file permissions: %v", err)
	}
	got, err := os.ReadFile(file) // #nosec G304 -- test signing file path inside temp directory.
	if err != nil || string(got) != expected {
		t.Fatalf("signing secret was not written as expected: %v", err)
	}
}
