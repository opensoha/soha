package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
)

func fixtureMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	// #nosec G703 -- Callers inspect fixed paths under their private t.TempDir fixtures.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestWorkspacePermissionsProtectNewAndTightenExistingDirectories(t *testing.T) {
	root := t.TempDir()
	r := &Runner{cfg: cfgpkg.ControlPlaneConfig{WorkspaceRoot: root}}
	workspace, _, _, _, err := r.prepareWorkspace(t.Context(), ExecutionTask{ID: "new", Payload: map[string]any{"workspace": map[string]any{"path": "nested/new"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{workspace, filepath.Dir(workspace)} {
		if got := fixtureMode(t, path); got != 0o700 {
			t.Fatalf("new workspace mode=%04o, want 0700", got)
		}
	}
	existing := filepath.Join(root, "existing")
	// #nosec G301 -- Deliberately broad fixture verifies existing workspace modes are tightened to 0700.
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(existing, "state")
	if err := os.WriteFile(marker, []byte("retained"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := r.prepareWorkspace(t.Context(), ExecutionTask{ID: "existing"}); err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- Fixed sentinel under this test's private temporary workspace.
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "retained" || fixtureMode(t, existing) != 0o700 {
		t.Fatalf("existing workspace state/mode: data=%q mode=%04o err=%v", data, fixtureMode(t, existing), err)
	}
}

func TestAgentRuntimeCreatesPrivateWorkspace(t *testing.T) {
	root := t.TempDir()
	r := &Runner{cfg: cfgpkg.ControlPlaneConfig{AgentRuntime: cfgpkg.AgentRuntimeConfig{WorkspaceRoot: root}}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, _ = r.executeCLIAgentRun(ctx, AgentRun{ID: "new-run"}, agentProviderCommandSpec{Command: "/bin/sh"})
	if got := fixtureMode(t, filepath.Join(root, "new-run")); got != 0o700 {
		t.Fatalf("agent runtime workspace mode=%04o", got)
	}
}

func TestWorkspacePermissionsPreserveConfiguredRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "shared")
	// #nosec G301 -- The fixture represents a configured root shared with another user.
	if err := os.Mkdir(root, 0o750); err != nil {
		t.Fatal(err)
	}
	wantMode := fixtureMode(t, root)
	r := &Runner{cfg: cfgpkg.ControlPlaneConfig{WorkspaceRoot: root}}
	workspace, _, _, _, err := r.prepareWorkspace(t.Context(), ExecutionTask{ID: "."})
	if err != nil || workspace != root {
		t.Fatalf("prepareWorkspace() = %q, %v, want configured root", workspace, err)
	}
	if got := fixtureMode(t, root); got != wantMode {
		t.Errorf("configured root mode = %04o, want %04o", got, wantMode)
	}
}

func TestWorkspacePermissionsRejectSymlinks(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(t.TempDir(), "existing")
	// #nosec G301 -- The fixture mode makes an accidental chmod of the link target observable.
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	wantMode := fixtureMode(t, target)
	if err := os.Symlink(target, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	r := &Runner{cfg: cfgpkg.ControlPlaneConfig{WorkspaceRoot: root}}
	for _, tc := range []struct {
		name, path string
	}{
		{name: "workspace", path: "link"},
		{name: "ancestor", path: "link/nested"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, _, err := r.prepareWorkspace(t.Context(), ExecutionTask{ID: tc.path})
			if err == nil || !strings.Contains(err.Error(), "symbolic link") {
				t.Fatalf("prepareWorkspace() error = %v, want symbolic link rejection", err)
			}
		})
	}
	if got := fixtureMode(t, target); got != wantMode {
		t.Errorf("link target mode = %04o, want %04o", got, wantMode)
	}
	if _, err := os.Lstat(filepath.Join(target, "nested")); !os.IsNotExist(err) {
		t.Errorf("nested link target was accessed for creation, Lstat error = %v", err)
	}
}

type fixtureDirectoryOwner struct {
	os.FileInfo
	uid uint32
}

func (info fixtureDirectoryOwner) Sys() any {
	return &struct{ Uid uint32 }{Uid: info.uid}
}

func TestOwnedByCurrentUIDRejectsForeignOwner(t *testing.T) {
	rawUID := os.Getuid()
	if rawUID < 0 || rawUID > math.MaxUint32 {
		t.Skip("process UID is outside uint32 range")
		return
	}
	// #nosec G115 -- Bounded to [0, math.MaxUint32] by the guard above.
	uid := uint32(rawUID)
	if ownedByCurrentUID(fixtureDirectoryOwner{uid: uid + 1}) {
		t.Fatal("another UID was treated as the current process owner")
	}
}

func TestGitBuildKeepsReadableRepositoryInsidePrivateOperationRoot(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := &Runner{}
	op := DockerOperation{ID: "operation", Payload: map[string]any{"image": "fixture:latest", "gitBuild": map[string]any{"repositoryUrl": "https://example.invalid/fixture.git"}}}
	composeDir := t.TempDir()
	preexisting := filepath.Join(composeDir, ".soha-build", "operation")
	// #nosec G301 -- Deliberately broad fixture verifies existing operation roots are tightened to 0700.
	if err := os.MkdirAll(preexisting, 0o755); err != nil {
		t.Fatal(err)
	}
	_, root, err := r.executeGitDockerfileBuild(ctx, composeDir, op)
	if err == nil || root == "" {
		t.Fatalf("cancelled build must stop before any Git operation: root=%q err=%v", root, err)
	}
	if got := fixtureMode(t, root); got != 0o700 {
		t.Fatalf("operation root mode=%04o, want 0700", got)
	}
	if got := fixtureMode(t, filepath.Join(root, "repository")); got != 0o755 {
		t.Fatalf("repository mode=%04o, want 0755", got)
	}
}

func TestGitBuildRejectsSymlinkOperationRoot(t *testing.T) {
	composeDir := t.TempDir()
	buildParent := filepath.Join(composeDir, ".soha-build")
	if err := os.Mkdir(buildParent, 0o700); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	link := filepath.Join(buildParent, "operation")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	r := &Runner{}
	op := DockerOperation{ID: "operation", Payload: map[string]any{"image": "fixture:latest", "gitBuild": map[string]any{"repositoryUrl": "https://example.invalid/fixture.git"}}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, cleanupPath, err := r.executeGitDockerfileBuild(ctx, composeDir, op)
	if err == nil || !strings.Contains(err.Error(), "symbolic link") || cleanupPath != "" {
		t.Fatalf("build returned cleanup path %q and error %v, want symbolic link rejection with no cleanup path", cleanupPath, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "repository")); !os.IsNotExist(err) {
		t.Errorf("link target was accessed for checkout creation, Lstat error = %v", err)
	}
}

func TestComposeControlFilesRemainPrivate(t *testing.T) {
	r := &Runner{cfg: cfgpkg.ControlPlaneConfig{Docker: cfgpkg.DockerRunnerConfig{ComposeRoot: t.TempDir()}}}
	dir, _, err := r.prepareComposeWorkspace(DockerOperation{ID: "operation", ProjectID: "project", Payload: map[string]any{"composeContent": "services: {}", "envContent": "FIXTURE=value"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"compose.yaml", ".env"} {
		if got := fixtureMode(t, filepath.Join(dir, name)); got != 0o600 {
			t.Fatalf("control file %s mode=%04o, want 0600", name, got)
		}
	}
}
