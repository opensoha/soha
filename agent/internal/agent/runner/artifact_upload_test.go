package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func TestChunkedArtifactRequestsUseDedicatedTimeout(t *testing.T) {
	const data = "abcdef"
	sum := sha256.Sum256([]byte(data))
	requests := 0
	client := &http.Client{Timeout: 15 * time.Second, Transport: artifactUploadTestTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		deadline, ok := req.Context().Deadline()
		if !ok || time.Until(deadline) < 4*time.Minute || time.Until(deadline) > 5*time.Minute {
			t.Fatalf("chunk request deadline = %v, present = %v", deadline, ok)
		}
		if req.Method == http.MethodPut {
			if _, err := io.Copy(io.Discard, req.Body); err != nil {
				return nil, err
			}
			return artifactUploadResponse(t, http.StatusOK, sohaapi.DeliveryArtifactUploadTicket{ID: "ticket", Status: "issued"}), nil
		}
		return artifactUploadResponse(t, http.StatusOK, sohaapi.DeliveryArtifactUploadTicket{
			ID: "ticket", Status: "completed", ArtifactID: "artifact", SizeBytes: int64(len(data)), Sha256: hex.EncodeToString(sum[:]),
		}), nil
	})}
	ticket := sohaapi.DeliveryArtifactUploadTicket{
		ID: "ticket", ExecutionTaskID: "task", Status: "issued", RelativePath: "file",
		UploadURL: artifactUploadPath + "ticket", UploadToken: "token", MaxBytes: int64(len(data)), UploadMode: "chunked", ExpectedPartCount: 2,
	}
	_, err := uploadChunkedArtifactFile(t.Context(), client, "https://control.invalid", "task", "file", ticket, strings.NewReader(data), int64(len(data)), 3, 2)
	if err != nil || requests != 3 || client.Timeout != 15*time.Second {
		t.Fatalf("requests = %d, shared timeout = %s, error = %v", requests, client.Timeout, err)
	}
}

func TestUploadArtifactWithTicket(t *testing.T) {
	const data = "<testsuite/>"
	file := filepath.Join(t.TempDir(), "report.xml")
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(data))
	digest := hex.EncodeToString(sum[:])
	for _, tc := range []struct {
		name, relPath, uploadPath, resultDigest, wantErr string
		wantRequests                                     int
	}{
		{"ticket round trip", "reports/./report.xml", artifactUploadPath + "ticket", digest, "", 2},
		{"relative traversal", "reports/../report.xml", "", "", "invalid artifact relative path", 0},
		{"absolute path", "/report.xml", "", "", "invalid artifact relative path", 0},
		{"untrusted upload URL", "reports/report.xml", "https://other.invalid/upload", digest, "invalid artifact upload ticket", 1},
		{"digest mismatch", "reports/report.xml", artifactUploadPath + "ticket", strings.Repeat("0", 64), "digest, size or completion", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			transport := artifactUploadTestTransport(func(req *http.Request) (*http.Response, error) {
				requests++
				switch req.Method {
				case http.MethodPost:
					wantPath := "/api/v1/delivery/execution-tasks/task-1/artifact-upload-tickets"
					var input sohaapi.DeliveryArtifactUploadTicketRequest
					if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
						t.Fatal(err)
					}
					if req.URL.Path != wantPath || input.CallbackToken != "callback" || input.RelativePath != "reports/report.xml" ||
						input.ArtifactKind != "test_report" || input.ContentType != "application/xml" || input.MaxBytes != int64(len(data)) {
						t.Fatalf("ticket request path = %q, input = %+v", req.URL.Path, input)
					}
					return artifactUploadResponse(t, http.StatusCreated, sohaapi.DeliveryArtifactUploadTicket{
						ID: "ticket", ExecutionTaskID: "task-1", Status: "issued", RelativePath: input.RelativePath,
						UploadURL: tc.uploadPath, UploadToken: "short-lived", MaxBytes: input.MaxBytes,
					}), nil
				case http.MethodPut:
					raw, err := io.ReadAll(io.LimitReader(req.Body, 1024))
					if err != nil || string(raw) != data || req.URL.Path != artifactUploadPath+"ticket" ||
						req.Header.Get("Authorization") != "Bearer short-lived" || req.ContentLength != int64(len(data)) {
						t.Fatalf("upload path = %q, body = %q, length = %d, error = %v", req.URL.Path, raw, req.ContentLength, err)
					}
					return artifactUploadResponse(t, http.StatusOK, sohaapi.DeliveryArtifactUploadTicket{
						ID: "ticket", Status: "completed", ArtifactID: "artifact", Sha256: tc.resultDigest, SizeBytes: int64(len(raw)),
					}), nil
				default:
					t.Fatalf("unexpected method %s", req.Method)
					return nil, nil
				}
			})
			client := sohaapi.NewClient("https://control.invalid/api/v1", sohaapi.WithHTTPClient(&http.Client{Transport: transport}))
			got, err := UploadArtifactWithTicket(t.Context(), client, "task-1", "callback", "test_report", tc.relPath, "application/xml", file)
			if requests != tc.wantRequests {
				t.Fatalf("requests = %d, want %d", requests, tc.wantRequests)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
			} else if err != nil || got.Sha256 != digest || got.ArtifactID != "artifact" {
				t.Fatalf("completed = %+v, error = %v", got, err)
			}
		})
	}
}

type artifactUploadTestTransport func(*http.Request) (*http.Response, error)

func (f artifactUploadTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func artifactUploadResponse(t *testing.T, status int, ticket sohaapi.DeliveryArtifactUploadTicket) *http.Response {
	t.Helper()
	raw, err := json.Marshal(sohaapi.DeliveryArtifactUploadTicketEnvelope{Data: ticket})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(raw)))}
}

func TestTestPlanReportCannotEscapeWorkspace(t *testing.T) {
	external := t.TempDir()
	if err := os.WriteFile(filepath.Join(external, "report.xml"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	if err := os.Symlink(external, filepath.Join(workspace, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(external, "report.xml"), filepath.Join(workspace, "report.xml")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	client := sohaapi.NewClient("https://control.invalid/api/v1", sohaapi.WithHTTPClient(&http.Client{
		Transport: artifactUploadTestTransport(func(req *http.Request) (*http.Response, error) {
			t.Fatalf("unsafe report triggered a request to %s", req.URL.Path)
			return nil, nil
		}),
	}))
	for _, relative := range []string{"linked/report.xml", "report.xml", "../report.xml", "report\n.xml"} {
		if _, err := uploadArtifactWithTicket(t.Context(), client, "task", "token", "test_report", relative, "application/xml", relative, root); err == nil {
			t.Errorf("unsafe path %q was accepted", relative)
		}
	}
}
