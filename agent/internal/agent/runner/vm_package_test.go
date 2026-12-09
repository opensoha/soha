package runner

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cfg "github.com/opensoha/soha/agent/internal/agent/config"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"go.uber.org/zap"
)

func vmPackageTestRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	original := vmDeployAllowedRoots
	vmDeployAllowedRoots = append([]string{root}, original...)
	t.Cleanup(func() { vmDeployAllowedRoots = original })
	return filepath.Join(root, "app")
}

func vmPackageTestRunner(roundTrip func(*http.Request) (*http.Response, error)) *Runner {
	r := New(cfg.ControlPlaneConfig{BaseURL: "https://control.example.com", BearerToken: "test-bearer", AgentID: "vm-runner"}, zap.NewNop())
	r.httpClient = &http.Client{Transport: roundTripFunc(roundTrip)}
	return r
}

func vmPackageHTTPResponse(status int, body io.Reader) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(body)}
}

func vmPackageTestDigest(data []byte) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(data))
}

func vmSeedRelease(t *testing.T, dir, name, digest string, current bool) {
	t.Helper()
	rel := filepath.Join("releases", name)
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(full, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(full, vmReleaseDigestFile), []byte(digest+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if current {
		if err := os.Symlink(rel, filepath.Join(dir, "current")); err != nil {
			t.Fatal(err)
		}
	}
}

func vmAssertCurrent(t *testing.T, dir, release string) {
	t.Helper()
	link, err := os.Readlink(filepath.Join(dir, "current"))
	if err != nil || link != filepath.Join("releases", release) {
		t.Fatalf("current link = %q, err = %v", link, err)
	}
}

func TestVMPackageDeployFormatsAndProbe(t *testing.T) {
	for _, format := range []string{"binary", "tar.gz", "tgz", "zip", "custom"} {
		t.Run(format, func(t *testing.T) {
			dir := vmPackageTestRoot(t)
			previous := vmPackageTestDigest([]byte("previous"))
			vmSeedRelease(t, dir, "old", previous, true)
			vmSeedRelease(t, dir, "prune-me", previous, false)
			content := []byte("artifact bytes")
			switch format {
			case "zip":
				content = vmZipArtifact(t, "binary", false)
			case "tgz", "tar.gz":
				content = vmTarArtifact(t, "binary", tar.TypeReg)
			}
			r := vmPackageTestRunner(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != "https://control.example.com/api/v1/delivery/artifacts/artifact/download" || req.Header.Get("Authorization") != "Bearer test-bearer" {
					t.Fatalf("unexpected artifact request %s %v", req.URL, req.Header)
				}
				return vmPackageHTTPResponse(http.StatusOK, bytes.NewReader(content)), nil
			})
			payload := vmPackagePayload{
				DeployDir: dir, ArtifactID: "artifact", ArtifactPath: "binary", ArtifactSHA256: vmPackageTestDigest(content),
				ReleaseDirName: "new-release", KeepReleases: 1,
				PreSwitchCommands: []string{`test "$(readlink "$SOHA_DEPLOY_DIR/current")" = releases/old && test -f binary && touch prepared`},
				ReloadCommand:     `test -f "$SOHA_ARTIFACT_PATH" && test "$(readlink "$SOHA_DEPLOY_DIR/current")" = releases/new-release && printf '%s' "$SOHA_ARTIFACT_PATH" > reloaded`,
				HealthCheck:       &sohaapi.VMHealthCheckSpec{Kind: "command", Command: `test -f prepared && test -f "$SOHA_ARTIFACT_PATH" && test "$(cat reloaded)" = "$SOHA_ARTIFACT_PATH"`},
			}
			if format == "custom" {
				payload.UnpackCommand = `cp "$SOHA_ARTIFACT_PATH" "$SOHA_RELEASE_DIR/binary"`
			}
			if format != "binary" && format != "custom" {
				payload.ArtifactPath = "package." + format
			}
			result := r.runVMPackage(t.Context(), "vm_package_deploy", payload)
			if result.Effective != "switched" || result.Verification != "passed" || result.Previous != previous || result.Observed != payload.ArtifactSHA256 {
				t.Fatalf("deployment result = %+v", result)
			}
			vmAssertCurrent(t, dir, "new-release")
			artifact, err := os.ReadFile(filepath.Join(result.ReleaseDir, "reloaded"))
			if err != nil {
				t.Fatal(err)
			}
			// #nosec G703 -- test asserts staged artifact path recorded by local runner no longer exists.
			if _, err := os.Stat(string(artifact)); !os.IsNotExist(err) {
				t.Fatalf("staged artifact still exists after verification: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "releases", "old")); err != nil {
				t.Fatalf("previous release was pruned: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "releases", "prune-me")); !os.IsNotExist(err) {
				t.Fatalf("obsolete release still exists: %v", err)
			}
			verifyVMProbes(t, r, payload, result)
		})
	}
}

func verifyVMProbes(t *testing.T, r *Runner, payload vmPackagePayload, deployed vmPackageResult) {
	t.Helper()
	payload.HealthCheck.Command = "exit 1"
	probe := r.runVMPackage(t.Context(), "vm_package_probe", payload)
	if probe.Effective != "switched" || probe.Verification != "failed" || probe.Observed != payload.ArtifactSHA256 || probe.ReleaseDir != deployed.ReleaseDir {
		t.Fatalf("probe result = %+v", probe)
	}
	payload.ArtifactSHA256 = deployed.Previous
	payload.HealthCheck.Command = `test -z "$SOHA_ARTIFACT_PATH" && test "$SOHA_DEPLOY_DIR" = "$(dirname "$(dirname "$SOHA_RELEASE_DIR")")"`
	probe = r.runVMPackage(t.Context(), "vm_package_probe", payload)
	if probe.Effective != "unchanged" || probe.Observed != deployed.Observed || probe.Verification != "passed" {
		t.Fatalf("probe for another expected release = %+v", probe)
	}
}

func TestVMPackageRejectsBeforeSwitch(t *testing.T) {
	for _, tc := range []struct {
		name, path          string
		archive             func(*testing.T) []byte
		mismatch, preFailed bool
	}{
		{"sha256 mismatch", "binary", nil, true, false},
		{"pre-switch failure", "binary", nil, false, true},
		{"zip traversal", "package.zip", func(t *testing.T) []byte { return vmZipArtifact(t, "../../escaped", false) }, false, false},
		{"zip absolute path", "package.zip", func(t *testing.T) []byte { return vmZipArtifact(t, "/absolute", false) }, false, false},
		{"zip symlink", "package.zip", func(t *testing.T) []byte { return vmZipArtifact(t, "link", true) }, false, false},
		{"tar traversal", "package.tgz", func(t *testing.T) []byte { return vmTarArtifact(t, "../../escaped", tar.TypeReg) }, false, false},
		{"tar absolute path", "package.tgz", func(t *testing.T) []byte { return vmTarArtifact(t, "/absolute", tar.TypeReg) }, false, false},
		{"tar symlink", "package.tgz", func(t *testing.T) []byte { return vmTarArtifact(t, "link", tar.TypeSymlink) }, false, false},
		{"tar hard link", "package.tgz", func(t *testing.T) []byte { return vmTarArtifact(t, "link", tar.TypeLink) }, false, false},
		{"reserved digest file", "package.zip", func(t *testing.T) []byte { return vmZipArtifact(t, vmReleaseDigestFile, false) }, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := vmPackageTestRoot(t)
			previous := vmPackageTestDigest([]byte("previous"))
			vmSeedRelease(t, dir, "previous", previous, true)
			content := []byte("possibly tampered artifact")
			if tc.archive != nil {
				content = tc.archive(t)
			}
			r := vmPackageTestRunner(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Authorization") != "" {
					t.Fatal("control plane bearer leaked to an external artifact URL")
				}
				return vmPackageHTTPResponse(http.StatusOK, bytes.NewReader(content)), nil
			})
			payload := vmPackagePayload{
				DeployDir: dir, ArtifactPath: tc.path, ArtifactURL: "https://artifact.example.com/file",
				ArtifactSHA256: vmPackageTestDigest(content), ReleaseDirName: "new",
			}
			if tc.mismatch {
				payload.ArtifactSHA256 = vmPackageTestDigest([]byte("expected"))
			}
			if tc.preFailed {
				payload.PreSwitchCommands = []string{"exit 1"}
			}
			result := r.runVMPackage(t.Context(), "vm_package_deploy", payload)
			if result.Effective != "unchanged" || result.Verification != "failed" || result.Previous != previous {
				t.Fatalf("deployment result = %+v", result)
			}
			if tc.mismatch && result.Message != "artifact sha256 mismatch; current symlink untouched" {
				t.Fatalf("unexpected mismatch callback = %+v", result)
			}
			vmAssertCurrent(t, dir, "previous")
			entries, err := os.ReadDir(filepath.Join(dir, "releases"))
			if err != nil || len(entries) != 1 || entries[0].Name() != "previous" {
				t.Fatalf("staging cleanup or extraction boundary failed: %v, %v", entries, err)
			}
		})
	}
}

func TestVMPackageCancellationKeepsCurrent(t *testing.T) {
	dir := vmPackageTestRoot(t)
	vmSeedRelease(t, dir, "old", vmPackageTestDigest([]byte("old")), true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	content := []byte("maybe executable")
	r := vmPackageTestRunner(func(*http.Request) (*http.Response, error) {
		cancel()
		return vmPackageHTTPResponse(http.StatusOK, bytes.NewReader(content)), nil
	})
	payload := vmPackagePayload{
		DeployDir: dir, ArtifactPath: "binary", ArtifactURL: "https://artifact.example.com/binary",
		ArtifactSHA256: vmPackageTestDigest(content), ReleaseDirName: "new",
		PreSwitchCommands: []string{`touch "$SOHA_DEPLOY_DIR/command-ran"`},
	}
	result := r.runVMPackage(ctx, "vm_package_deploy", payload)
	if result.Effective != "unchanged" || result.Verification != "failed" {
		t.Fatalf("canceled result = %+v", result)
	}
	vmAssertCurrent(t, dir, "old")
	if _, err := os.Stat(filepath.Join(dir, "command-ran")); !os.IsNotExist(err) {
		t.Fatalf("pre-switch command ran after cancellation: %v", err)
	}
}

func TestVMPackagePathsAndProbeUnknown(t *testing.T) {
	dir := vmPackageTestRoot(t)
	for _, invalid := range []string{"relative/app", "/etc", "/opt/soha/../other", "/srv/soha//project", "/home", "/var/lib/soha/apps/./project", dir + "/a b"} {
		if err := validateVMPackagePath(invalid); err == nil {
			t.Errorf("accepted invalid deployDir %q", invalid)
		}
	}
	if err := validateVMPackagePath(dir); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, dir); err != nil {
		t.Fatal(err)
	}
	if root, err := openVMPackageRoot(dir, true); err == nil {
		_ = root.Close()
		t.Fatal("symlink escaped the allowlisted deploy directory")
	}
	if root, err := openVMPackageRoot(filepath.Join(dir, "child"), true); err == nil {
		_ = root.Close()
		t.Fatal("symlink in a parent escaped the allowlisted deploy directory")
	}
	r := vmPackageTestRunner(nil)
	result := r.runVMPackage(t.Context(), "vm_package_probe", vmPackagePayload{DeployDir: dir})
	if result.Effective != "unknown" || result.Verification != "unknown" || result.Observed != "" {
		t.Fatalf("unexpected probe state %+v", result)
	}
}

func TestVMPackageZIPLimits(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		entries       int
		entryBytes    uint64
	}{
		{"too many entries", "oversized VM zip directory", vmExtractMaxEntries + 1, 0},
		{"oversized file", "oversized VM zip archive", 1, vmPackageMaxBytes + 1},
		{"oversized expansion", "oversized VM zip archive", vmExtractMaxBytes/vmPackageMaxBytes + 1, vmPackageMaxBytes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			source, err := os.CreateTemp(dir, "zip")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = source.Close() }()
			writer := zip.NewWriter(source)
			for i := range tc.entries {
				header := &zip.FileHeader{Name: fmt.Sprintf("file-%d", i), UncompressedSize64: tc.entryBytes}
				if _, err := writer.CreateRaw(header); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			target, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = target.Close() }()
			if err := extractVMZip(t.Context(), target, source); err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("extractVMZip = %v, want %s", err, tc.message)
			}
		})
	}
}

func TestVMPackageDownloadRejectsCrossOriginRedirect(t *testing.T) {
	dir := vmPackageTestRoot(t)
	var calls int
	r := vmPackageTestRunner(func(req *http.Request) (*http.Response, error) {
		calls++
		resp := vmPackageHTTPResponse(http.StatusFound, strings.NewReader(""))
		resp.Header.Set("Location", "https://control.example.com.attacker.invalid/binary")
		return resp, nil
	})
	content := []byte("artifact")
	result := r.runVMPackage(t.Context(), "vm_package_deploy", vmPackagePayload{
		DeployDir: dir, ArtifactPath: "binary", ArtifactID: "artifact", ReleaseDirName: "new",
		ArtifactSHA256: vmPackageTestDigest(content),
	})
	if calls != 1 || result.Effective != "unchanged" || !strings.Contains(result.Message, "HTTP 302") {
		t.Fatalf("calls = %d, result = %+v", calls, result)
	}
}

func TestVMPackageDispatchAndStructuredCallback(t *testing.T) {
	dir := vmPackageTestRoot(t)
	content := []byte("artifact")
	digest := vmPackageTestDigest(content)
	task := ExecutionTask{
		ID: "package", TaskKind: "vm_package_deploy", ProviderKind: "vm_agent", CallbackToken: "callback-token",
		Payload: map[string]any{
			"deployDir": dir, "agentId": "vm-runner", "releaseDirName": "release-1",
			"artifactUrl": "/artifact", "artifactPath": "binary", "artifactSha256": digest,
			"healthCheck": map[string]any{"kind": "command", "command": "true"},
		},
	}
	var callbacks []callbackRequest
	r := vmPackageTestRunner(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/artifact":
			return vmPackageHTTPResponse(http.StatusOK, bytes.NewReader(content)), nil
		default:
			var callback callbackRequest
			if err := json.NewDecoder(req.Body).Decode(&callback); err != nil {
				return nil, err
			}
			callbacks = append(callbacks, callback)
			task.Status = callback.Status
			data, err := json.Marshal(map[string]any{"data": task})
			if err != nil {
				return nil, err
			}
			return vmPackageHTTPResponse(http.StatusOK, bytes.NewReader(data)), nil
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r.execute(ctx, task)
	if len(callbacks) != 2 || callbacks[0].Status != "running" || callbacks[1].Status != "completed" {
		t.Fatalf("unexpected callbacks: %+v", callbacks)
	}
	result := callbacks[1].Payload
	if result["targetEffectiveStatus"] != "switched" || result["verificationStatus"] != "passed" || result["observedReleaseDigest"] != digest {
		t.Fatalf("unexpected callback payload: %+v", result)
	}
	vmAssertCurrent(t, dir, "release-1")
}

func TestVMHTTPHealthProbeRestrictsHostAndRedirects(t *testing.T) {
	for _, raw := range []string{"http://127.0.0.1:8080", "http://[::1]", "https://localhost"} {
		if !validVMHealthHTTP(&sohaapi.VMHealthCheckSpec{URL: raw}) {
			t.Errorf("loopback health check %q was rejected", raw)
		}
	}
	for _, raw := range []string{"http://10.0.0.1", "http://169.254.169.254", "http://localhost.example.com", "http://user@localhost"} {
		if validVMHealthHTTP(&sohaapi.VMHealthCheckSpec{URL: raw}) {
			t.Errorf("non-loopback or credentialed health check %q was accepted", raw)
		}
	}
	server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "" || req.Method != http.MethodGet {
			t.Errorf("unexpected health request: %s %s", req.Method, req.URL.Path)
		}
		if req.URL.Path == "/redirect" {
			http.Redirect(w, req, "http://10.0.0.1/healthy", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	transport := server.Client().Transport
	if !probeVMHealthHTTP(ctx, &sohaapi.VMHealthCheckSpec{URL: "http://localhost/healthy"}, transport) {
		t.Fatal("loopback health check did not succeed")
	}
	if probeVMHealthHTTP(ctx, &sohaapi.VMHealthCheckSpec{URL: "http://localhost/redirect"}, transport) {
		t.Fatal("probe followed a redirect")
	}
}

func vmZipArtifact(t *testing.T, name string, symlink bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	header := &zip.FileHeader{Name: name, Method: zip.Deflate}
	header.SetMode(0755)
	if symlink {
		header.SetMode(os.ModeSymlink | 0777)
	}
	entry, err := archive.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(entry, "binary content"); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func vmTarArtifact(t *testing.T, name string, typ byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	compressed := gzip.NewWriter(&buf)
	archive := tar.NewWriter(compressed)
	if err := archive.WriteHeader(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0755}); err != nil {
		t.Fatal(err)
	}
	content := "binary content"
	header := &tar.Header{Name: name, Typeflag: typ, Mode: 0755}
	if typ == tar.TypeReg {
		header.Size = int64(len(content))
	} else {
		header.Linkname = "../../escaped"
	}
	if err := archive.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if typ == tar.TypeReg {
		if _, err := io.WriteString(archive, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
