package release_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReleaseWorkflowUsesPinnedReleaseInputs(t *testing.T) {
	workflow := readReleaseWorkflow(t)

	required := []string{
		"contracts_ref:",
		"RELEASE_VERSION: ${{ inputs.version || github.ref_name }}",
		"- name: Verify release version",
		"if: startsWith(github.ref, 'refs/tags/v')",
		`"$RELEASE_VERSION" != "$GITHUB_REF_NAME"`,
		"Core version must match the exact root release tag.",
		"CONTRACTS_REF: ${{ inputs.contracts_ref }}",
		"npm run build:web",
		"python3 scripts/source-workspace.py check-go",
		".tmp/embedded-web.json",
		"same-source SDK differs from published npm package",
		"go list -m -f '{{.Version}}' github.com/opensoha/soha/contracts",
		"contracts input differs from the reviewed go.mod dependency",
		`[[ "${reviewed_ref}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]`,
		"GOWORK=off go mod download",
		"GOWORK=off go mod verify",
		"published contracts module must not use a replacement",
		"published contracts module requires an unreplaced checksum",
		"published contracts version/checksum mismatch",
		"Qualify Core against the published Go SDK",
		"export GOWORK=off GOFLAGS=-mod=readonly",
		"${RUNNER_TEMP:?}/soha-published-sdk.XXXXXX",
		`CGO_ENABLED=0 go build -tags embedassets -trimpath -o "$qualification_dir/soha-server" ./cmd/server`,
		"go list -m github.com/opensoha/soha/contracts",
		"run: go test ./...",
		"CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build",
		"target: network-gateway-runtime",
		"target: network-relay-runtime",
		"ghcr.io/opensoha/soha-network-relay:${{ github.ref_name }}",
		"target: proxy-runtime-mihomo",
		"ghcr.io/opensoha/soha-proxy-mihomo:${{ github.ref_name }}",
		"target: radius-runtime",
		"ghcr.io/opensoha/soha-radius:${{ github.ref_name }}",
		"ghcr.io/opensoha/soha-network-gateway:${{ github.ref_name }}",
		"soha-web-dist.tar.gz",
		"soha-web-dist.sha256",
		"sha256sum ../soha-web-dist.tar.gz",
		"soha-linux-amd64.sha256",
		"soha-release-manifest.json",
		"gh release download \"${GITHUB_REF_NAME}\"",
		"downloaded-release/soha-linux-amd64.sha256",
		"sha256sum -c soha-linux-amd64.sha256",
		"contractsModule",
		"webSha256",
		"binary_sha256",
	}
	for _, want := range required {
		if !strings.Contains(workflow, want) {
			t.Fatalf("release workflow is missing %q", want)
		}
	}
	for _, retired := range []string{
		"ghcr.io/opensoha/soha-proxy-sing-box",
		"ghcr.io/opensoha/soha-proxy-v2ray",
		"target: proxy-runtime-sing-box",
		"target: proxy-runtime-v2ray",
	} {
		if strings.Contains(workflow, retired) {
			t.Fatalf("release workflow still references retired image %q", retired)
		}
	}
	if strings.Contains(workflow, "ghcr.io/opensoha/soha-network-relay:latest") {
		t.Fatal("network relay must not publish a latest alias")
	}
	if strings.Contains(workflow, "inputs.web_ref") || strings.Contains(workflow, "--repo opensoha/soha-web") || strings.Contains(workflow, "git describe --tags") {
		t.Fatal("release workflow must build Web from its own commit and extract the exact Core version")
	}
}

func TestNetworkRelayReleaseIsGuardedAndNotDeployed(t *testing.T) {
	workflow := readReleaseWorkflow(t)
	marker := "      - name: Publish network relay image to GHCR\n"
	start := strings.Index(workflow, marker)
	if start < 0 {
		t.Fatal("network relay publication step is missing")
	}
	end := strings.Index(workflow[start+len(marker):], "\n      - ")
	if end < 0 {
		end = len(workflow) - start - len(marker)
	}
	step := workflow[start : start+len(marker)+end]
	for _, required := range []string{
		"if: startsWith(github.ref, 'refs/tags/v')",
		"target: network-relay-runtime",
		"platforms: linux/amd64,linux/arm64",
		"push: true",
		"ghcr.io/opensoha/soha-network-relay:${{ github.ref_name }}",
	} {
		if !strings.Contains(step, required) {
			t.Fatalf("network relay publication is missing %q", required)
		}
	}
	for _, disallowed := range []string{"latest", "kubectl", "helm", "deploy/kustomization.yaml"} {
		if strings.Contains(step, disallowed) {
			t.Fatalf("network relay publication must not include %q", disallowed)
		}
	}
}

func TestReleasePolicyListsCurrentCoreImages(t *testing.T) {
	var config struct {
		Components map[string]struct {
			Images []struct {
				Repository string `json:"repository"`
			} `json:"images"`
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(readRepoFile(t, ".github/release-components.json")), &config); err != nil {
		t.Fatalf("parse release components: %v", err)
	}
	var got []string
	for _, image := range config.Components["core"].Images {
		got = append(got, image.Repository)
	}
	want := []string{
		"opensoha/soha",
		"opensoha/soha-network-gateway",
		"opensoha/soha-network-relay",
		"opensoha/soha-proxy-mihomo",
		"opensoha/soha-radius",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("Core release images = %v, want %v", got, want)
	}
}

func TestReleaseWorkflowDoesNotUseSiblingContractsCheckout(t *testing.T) {
	workflow := readReleaseWorkflow(t)

	disallowed := []string{
		// Release images must resolve the checksummed module themselves rather
		// than replace it with staged or sibling source.
		"go list -m -f '{{.Dir}}' github.com/opensoha/soha/contracts",
		"contracts-build-context",
		"contracts=./",
		"go get",
		"go mod tidy",
		"inputs.contracts_ref ||",
		"go env -w GOPRIVATE",
		"repository: opensoha/soha-contracts",
		"path: soha-contracts",
		"../soha-contracts/",
		"go.work <<'EOF'",
		"replace github.com/opensoha/soha/contracts v0.0.0 =>",
		"go mod edit -dropreplace=github.com/opensoha/soha/contracts",
	}
	for _, value := range disallowed {
		if strings.Contains(workflow, value) {
			t.Fatalf("release workflow still contains local contracts wiring %q", value)
		}
	}
}

func TestPublicGoQualificationPrecedesPublication(t *testing.T) {
	workflow := readReleaseWorkflow(t)
	start := strings.Index(workflow, "      - name: Qualify Core against the published Go SDK\n")
	if start < 0 {
		t.Fatal("required independent published Go SDK qualification is missing")
	}
	end := strings.Index(workflow[start:], "\n      - ")
	if end < 0 {
		t.Fatal("release publication steps must remain after public qualification")
	}
	qualification := workflow[start : start+end]
	for _, required := range []string{"export GOWORK=off GOFLAGS=-mod=readonly", "go test ./...", "go build -tags embedassets", "./cmd/server"} {
		if !strings.Contains(qualification, required) {
			t.Fatalf("public qualification is missing %q", required)
		}
	}
	if strings.Contains(qualification, "if:") || strings.Contains(qualification, "continue-on-error:") {
		t.Fatal("public Go qualification must be an unconditional blocking release step")
	}
	if web := strings.Index(workflow, "Build Web and SDK from the same release commit"); web < 0 || web > start {
		t.Fatal("same-source Web must be staged before published SDK embed compilation")
	}
	for _, publication := range []string{"Login to GHCR", "Publish Soha image to GHCR", "Publish GitHub release asset"} {
		if index := strings.Index(workflow, publication); index < start {
			t.Fatalf("%s must follow successful public qualification", publication)
		}
	}
	if strings.Index(workflow, "SDK_IDENTITY") > strings.Index(workflow, "GOWORK=off go mod download") {
		t.Fatal("module replacement must be rejected before download/public qualification")
	}
}

func TestReleaseChecksGoBeforeInstallingNodeDependencies(t *testing.T) {
	workflow := readReleaseWorkflow(t)
	const marker = "      - name: Build Web and SDK from the same release commit\n"
	start := strings.Index(workflow, marker)
	if start < 0 {
		t.Fatal("same-source Web and SDK build step is missing")
	}
	end := strings.Index(workflow[start+len(marker):], "\n      - ")
	if end < 0 {
		t.Fatal("same-source Web and SDK build step must remain bounded")
	}
	step := workflow[start : start+len(marker)+end]
	checkGo := strings.Index(step, "python3 scripts/source-workspace.py check-go")
	install := strings.Index(step, "pnpm install --frozen-lockfile")
	if checkGo < 0 || install < 0 || checkGo > install {
		t.Fatal("Core Go workspace checks must run on the clean checkout before Node dependency installation")
	}
}

func readReleaseWorkflow(t *testing.T) string {
	t.Helper()
	return readRepoFile(t, ".github/workflows/release.yml")
}

func readRepoFile(t *testing.T, relative string) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve test file path")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	content, err := fs.ReadFile(os.DirFS(root), relative)
	if err != nil {
		t.Fatalf("read %s: %v", relative, err)
	}
	return string(content)
}
