package runner

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDockerComposeConfigFileMaterializationSecurity(t *testing.T) {
	dir := t.TempDir()
	content := []byte("listen=8080\n")
	sum := sha256.Sum256(content)
	digest := "sha256:" + hex.EncodeToString(sum[:])

	// Missing configFiles fails closed when digests or mounts are present.
	if _, err := materializeDeliveryConfigFiles(dir, map[string]any{
		"configFileDigests": map[string]string{"config/site.ini": digest},
	}); err == nil {
		t.Fatal("expected error when configFiles missing")
	}
	// Path traversal rejected.
	if _, err := materializeDeliveryConfigFiles(dir, map[string]any{
		"configFiles": []deliveryMaterializedConfigFile{{
			TargetRelativePath: "../escape.ini", SHA256: digest, ContentBase64: base64.StdEncoding.EncodeToString(content),
		}},
	}); err == nil {
		t.Fatal("expected path traversal rejection")
	}
	// Protected file overwrite rejected.
	if _, err := materializeDeliveryConfigFiles(dir, map[string]any{
		"configFiles": []deliveryMaterializedConfigFile{{
			TargetRelativePath: "compose.yaml", SHA256: digest, ContentBase64: base64.StdEncoding.EncodeToString(content),
		}},
	}); err == nil {
		t.Fatal("expected compose.yaml overwrite rejection")
	}
	// Digest mismatch rejected.
	if _, err := materializeDeliveryConfigFiles(dir, map[string]any{
		"configFileDigests": map[string]string{"config/site.ini": "sha256:" + strings.Repeat("b", 64)},
		"configFiles": []deliveryMaterializedConfigFile{{
			TargetRelativePath: "config/site.ini", SHA256: digest, ContentBase64: base64.StdEncoding.EncodeToString(content),
		}},
	}); err == nil {
		t.Fatal("expected digest mismatch rejection")
	}
	// External symlink rejected.
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := materializeDeliveryConfigFiles(dir, map[string]any{
		"configFiles": []deliveryMaterializedConfigFile{{
			TargetRelativePath: "linked/site.ini", SHA256: digest, ContentBase64: base64.StdEncoding.EncodeToString(content),
		}},
	}); err == nil {
		t.Fatal("expected symlink escape rejection")
	}
	// Valid materialization writes atomically with exact bytes and mode.
	logs, err := materializeDeliveryConfigFiles(dir, map[string]any{
		"configFileDigests": map[string]string{"config/site.ini": digest},
		"configFiles": []deliveryMaterializedConfigFile{{
			TargetRelativePath: "config/site.ini", SHA256: digest, Mode: "0640",
			ContentBase64: base64.StdEncoding.EncodeToString(content),
		}},
	})
	if err != nil || len(logs) != 1 {
		t.Fatalf("expected valid materialization, got logs=%v err=%v", logs, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Errorf("close compose workspace: %v", err)
		}
	}()
	got, err := root.ReadFile("config/site.ini")
	if err != nil || string(got) != string(content) {
		t.Fatalf("unexpected file content: %q err=%v", got, err)
	}
	info, err := root.Stat("config/site.ini")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("unexpected mode: %v", info.Mode().Perm())
	}
}

func TestDeliveryComposePreflightDoesNotTouchLiveWorkspace(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	commandLog := filepath.Join(root, "commands")
	t.Setenv("SOHA_TEST_COMMAND_LOG", commandLog)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	// #nosec G306 -- executable fixture in t.TempDir; no Docker daemon is invoked.
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\nprintf '%s:%s\\n' \"$PWD\" \"$*\" >> \"$SOHA_TEST_COMMAND_LOG\"\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(root, "live")
	if err := os.Mkdir(live, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(live, "compose.yaml"), []byte("unchanged"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &Runner{}
	r.cfg.Docker.ComposeRoot = live
	_, err := r.executeComposeAction(context.Background(), DockerOperation{ID: "preflight", ProjectID: "project", OperationKind: "project_deploy", Payload: map[string]any{"action": "validate", "projectSlug": "project", "composeContent": "name: project\nservices:\n  api:\n    image: registry.example/api@sha256:" + strings.Repeat("a", 64), "envContent": "SECRET=value"}})
	if err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- fixed filename under this test's private temporary directory.
	unchanged, _ := os.ReadFile(filepath.Join(live, "compose.yaml"))
	if string(unchanged) != "unchanged" {
		t.Fatal("preflight changed live configuration")
	}
	// #nosec G304 -- command log path is created inside this test's private directory.
	logs, err := os.ReadFile(commandLog)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(logs)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], ":info --format") || !strings.HasSuffix(lines[1], ":compose -f compose.yaml config --quiet") || strings.Contains(string(logs), "SECRET") {
		t.Fatalf("preflight commands: %s", logs)
	}
	workspace, _, _ := strings.Cut(lines[0], ":")
	// #nosec G703 -- The fake Docker process reports its test-owned temporary workspace; this assertion checks cleanup only.
	if _, err := os.Stat(workspace); !os.IsNotExist(err) {
		t.Fatalf("private preflight workspace remains: %v", err)
	}
	if args := composeArgsForAction("delivery_deploy"); !reflect.DeepEqual(args, []string{"compose", "-f", "compose.yaml", "up", "-d", "--no-build", "--pull", "always", "--wait"}) {
		t.Fatalf("delivery command lost artifact/wait controls: %v", args)
	}
}
