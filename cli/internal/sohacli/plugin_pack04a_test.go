package sohacli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPluginPack04AInitModes(t *testing.T) {
	type expectation struct {
		mode        string
		runtimeMode string
		bundleMode  string
		backend     bool
		web         bool
		desktop     bool
		descriptor  string
		files       []string
	}
	cases := []expectation{
		{mode: "manifest-only", runtimeMode: "manifest-only", files: []string{"plugin.manifest.json", "skills/README.md", "mcp-presets/README.md"}},
		{mode: "backend-only", runtimeMode: "manifest-only", backend: true},
		{mode: "web-only", runtimeMode: "manifest-only", web: true},
		{mode: "fullstack", runtimeMode: "manifest-only", backend: true, web: true},
		{mode: "app-dynamic", runtimeMode: "executable-package-v1", bundleMode: "dynamic", web: true, desktop: true, descriptor: "desktop/soha-bundle.json"},
		{mode: "app-bundled", runtimeMode: "executable-package-v1", bundleMode: "packaged", desktop: true, descriptor: "desktop/soha-app-bundle.json"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "plugin")
			args := []string{"plugin", "init", "--id", "example.mode", "--name", "Mode Plugin", "--publisher", "example", "--version", "1.2.3", "--mode", tc.mode, "--dir", target}
			if tc.backend {
				args = append(args, "--slot", "storage.driver")
			}
			var out, errOut bytes.Buffer
			if code := Run(context.Background(), args, Runtime{Out: &out, Err: &errOut}); code != 0 {
				t.Fatalf("init %s code=%d stderr=%s", tc.mode, code, errOut.String())
			}
			raw, err := os.ReadFile(filepath.Join(target, "plugin.manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			info, err := validatePluginManifest(raw, false)
			if err != nil {
				t.Fatalf("generated manifest is invalid: %v\n%s", err, raw)
			}
			if info.runtimeMode != tc.runtimeMode || info.bundleMode != tc.bundleMode || info.id != "example.mode" || info.version != "1.2.3" {
				t.Fatalf("manifest info = %+v", info)
			}
			value, err := decodePluginJSON(raw)
			if err != nil {
				t.Fatal(err)
			}
			if tc.backend {
				capabilities, _ := value.field("capabilities")
				slots, _ := capabilities.field("slots")
				if !slots.isArray() || len(slots.array) != 1 || slots.array[0].str != "storage.driver" {
					t.Fatalf("missing backend slot declaration: %s", raw)
				}
			}
			if tc.desktop {
				components, _ := value.field("components")
				desktop, ok := components.field("desktop")
				if !ok {
					t.Fatalf("missing desktop component: %s", raw)
				}
				bundle, _ := desktop.field("bundleMode")
				if bundle.str != tc.bundleMode {
					t.Fatalf("desktop bundleMode = %q, want %q", bundle.str, tc.bundleMode)
				}
			}
			for _, relative := range []string{".gitignore", "README.md", ".github/workflows/release.yml"} {
				if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(relative))); err != nil {
					t.Fatalf("missing %s: %v", relative, err)
				}
			}
			if tc.backend {
				for _, relative := range []string{"backend/main.go", "backend/go.mod"} {
					if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(relative))); err != nil {
						t.Fatalf("missing %s", relative)
					}
				}
			}
			for _, relative := range []string{"web/public/index.html", "web/public/app.js", "web/public/styles.css"} {
				_, err := os.Stat(filepath.Join(target, filepath.FromSlash(relative)))
				if tc.web && err != nil {
					t.Fatalf("missing %s", relative)
				}
				if !tc.web && err == nil {
					t.Fatalf("unexpected %s", relative)
				}
			}
			for _, relative := range []string{"desktop/soha-bundle.json", "desktop/soha-app-bundle.json"} {
				_, err := os.Stat(filepath.Join(target, filepath.FromSlash(relative)))
				if tc.descriptor == relative && err != nil {
					t.Fatalf("missing desktop descriptor %s: %v", relative, err)
				}
				if tc.descriptor != relative && err == nil {
					t.Fatalf("unexpected desktop descriptor %s", relative)
				}
			}
			if tc.web {
				app, err := os.ReadFile(filepath.Join(target, "web", "public", "app.js"))
				if err != nil || !strings.Contains(string(app), "@opensoha/plugin-ui-sdk") {
					t.Fatalf("web starter must use @opensoha/plugin-ui-sdk: %v", err)
				}
			}
		})
	}
}

func TestPluginPack04AInitSlotsAndLegacyAliases(t *testing.T) {
	for _, slot := range []string{"storage.driver", "ai.auth-provider", "observe.signal-provider", "identity.credential-broker", "network.proxy-engine"} {
		t.Run(slot, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "slot")
			var out, errOut bytes.Buffer
			code := Run(context.Background(), []string{"plugin", "init", "--id", "example.slot", "--mode", "backend-only", "--slot", slot, "--dir", target}, Runtime{Out: &out, Err: &errOut})
			if code != 0 {
				t.Fatalf("code=%d stderr=%s", code, errOut.String())
			}
			raw, err := os.ReadFile(filepath.Join(target, "plugin.manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			value, err := decodePluginJSON(raw)
			if err != nil {
				t.Fatal(err)
			}
			capabilities, _ := value.field("capabilities")
			slots, _ := capabilities.field("slots")
			if !slots.isArray() || len(slots.array) != 1 || slots.array[0].str != slot {
				t.Fatalf("slot not written: %s", raw)
			}
		})
	}
	for alias, want := range map[string]string{"manifest": "manifest-only", "go": "backend-only", "web": "web-only", "go+web": "fullstack"} {
		t.Run(alias, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "alias")
			var out, errOut bytes.Buffer
			code := Run(context.Background(), []string{"plugin", "init", "--id", "example.alias", "--mode", alias, "--dir", target}, Runtime{Out: &out, Err: &errOut})
			if code != 0 {
				t.Fatalf("code=%d stderr=%s", code, errOut.String())
			}
			raw, _ := os.ReadFile(filepath.Join(target, "plugin.manifest.json"))
			info, err := validatePluginManifest(raw, false)
			if err != nil {
				t.Fatal(err)
			}
			if want == "backend-only" || want == "fullstack" {
				if _, err := os.Stat(filepath.Join(target, "backend", "main.go")); err != nil {
					t.Fatalf("alias %s did not scaffold backend", alias)
				}
			}
			if want == "web-only" || want == "fullstack" {
				if _, err := os.Stat(filepath.Join(target, "web", "public", "app.js")); err != nil {
					t.Fatalf("alias %s did not scaffold web", alias)
				}
			}
			if info.runtimeMode != "manifest-only" {
				t.Fatalf("alias runtime = %q", info.runtimeMode)
			}
		})
	}
}

func TestPluginPack04AInitSafety(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"plugin", "init", "--id", "example.safe", "--dir", t.TempDir() + "/sub/../escape"}, Runtime{Out: &out, Err: &errOut})
	if code != 2 || !strings.Contains(errOut.String(), "path traversal") {
		t.Fatalf("path traversal code=%d stderr=%s", code, errOut.String())
	}

	target := filepath.Join(t.TempDir(), "occupied")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	code = Run(context.Background(), []string{"plugin", "init", "--id", "example.safe", "--dir", target}, Runtime{Out: &out, Err: &errOut})
	if code != 2 || !strings.Contains(errOut.String(), "--force") {
		t.Fatalf("non-empty code=%d stderr=%s", code, errOut.String())
	}
	if raw, err := os.ReadFile(filepath.Join(target, "keep.txt")); err != nil || string(raw) != "keep" {
		t.Fatalf("existing content changed: %v", err)
	}
	out.Reset()
	errOut.Reset()
	code = Run(context.Background(), []string{"plugin", "init", "--id", "example.safe", "--dir", target, "--force"}, Runtime{Out: &out, Err: &errOut})
	if code != 0 {
		t.Fatalf("force code=%d stderr=%s", code, errOut.String())
	}
	if raw, err := os.ReadFile(filepath.Join(target, "keep.txt")); err != nil || string(raw) != "keep" {
		t.Fatalf("force did not preserve unrelated content: %v", err)
	}
}

func TestPluginPack04AKeygenPermissionsAndNoSecretLeak(t *testing.T) {
	keyDir := filepath.Join(t.TempDir(), "keys")
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"plugin", "sign", "--generate-key", "--out-dir", keyDir}, Runtime{Out: &out, Err: &errOut})
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	privatePath := filepath.Join(keyDir, pluginSigningPrivateKeyFile)
	privateInfo, err := os.Stat(privatePath)
	if err != nil {
		t.Fatal(err)
	}
	if privateInfo.Mode().Perm() != 0o600 {
		t.Fatalf("private key permissions = %o", privateInfo.Mode().Perm())
	}
	publicInfo, err := os.Stat(filepath.Join(keyDir, pluginSigningPublicKeyFile))
	if err != nil || publicInfo.Mode().Perm() != 0o644 {
		t.Fatalf("public key permissions = %v, err=%v", publicInfo, err)
	}
	privateRaw, err := os.ReadFile(privatePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, bodyLine := range strings.Split(string(privateRaw), "\n") {
		bodyLine = strings.TrimSpace(bodyLine)
		if len(bodyLine) < 16 || strings.HasPrefix(bodyLine, "-----") {
			continue
		}
		if strings.Contains(out.String(), bodyLine) || strings.Contains(errOut.String(), bodyLine) {
			t.Fatal("private key material leaked to command output")
		}
	}
	if strings.Contains(out.String()+errOut.String(), "BEGIN PRIVATE KEY") {
		t.Fatal("private key PEM leaked to command output")
	}
	if !regexp.MustCompile(`sha256:[0-9a-f]{64}`).MatchString(out.String()) {
		t.Fatalf("missing publisher fingerprint: %s", out.String())
	}
}

func TestPluginPack04ASignVerifyRoundtripAndTamper(t *testing.T) {
	root := t.TempDir()
	pluginDir := filepath.Join(root, "plugin")
	var out, errOut bytes.Buffer
	if code := Run(context.Background(), []string{"plugin", "init", "--id", "example.signed", "--mode", "manifest-only", "--dir", pluginDir}, Runtime{Out: &out, Err: &errOut}); code != 0 {
		t.Fatalf("init code=%d stderr=%s", code, errOut.String())
	}
	keyDir := filepath.Join(root, "keys")
	out.Reset()
	errOut.Reset()
	if code := Run(context.Background(), []string{"plugin", "sign", "--generate-key", "--out-dir", keyDir}, Runtime{Out: &out, Err: &errOut}); code != 0 {
		t.Fatalf("keygen code=%d stderr=%s", code, errOut.String())
	}
	manifestPath := filepath.Join(pluginDir, "plugin.manifest.json")
	releaseDir := filepath.Join(pluginDir, "release")
	commit := strings.Repeat("a", 40)
	out.Reset()
	errOut.Reset()
	signArgs := []string{"plugin", "sign", "--manifest", manifestPath, "--repository", "https://git.example.com/team/plugin", "--commit", commit, "--private-key", filepath.Join(keyDir, pluginSigningPrivateKeyFile), "--out-dir", releaseDir, "--json"}
	if code := Run(context.Background(), signArgs, Runtime{Out: &out, Err: &errOut}); code != 0 {
		t.Fatalf("sign code=%d stderr=%s", code, errOut.String())
	}
	var signed map[string]any
	if err := json.Unmarshal(out.Bytes(), &signed); err != nil {
		t.Fatalf("sign JSON: %v (%s)", err, out.String())
	}
	rawManifest, _ := os.ReadFile(manifestPath)
	expectedDigest := sha256.Sum256(rawManifest)
	if signed["rawManifestSha256"] != hex.EncodeToString(expectedDigest[:]) {
		t.Fatalf("rawManifestSha256 = %v", signed["rawManifestSha256"])
	}
	attestationDigest, digestOK := signed["attestationDigest"].(string)
	publisherFingerprint, fingerprintOK := signed["publisherKeyFingerprint"].(string)
	if !digestOK || !fingerprintOK || !strings.HasPrefix(attestationDigest, "sha256:") || !strings.HasPrefix(publisherFingerprint, "sha256:") {
		t.Fatalf("unexpected sign metadata: %#v", signed)
	}
	if strings.Contains(out.String(), "BEGIN PRIVATE KEY") {
		t.Fatal("signing leaked private key material")
	}
	attestationPath := filepath.Join(releaseDir, pluginAttestationFile)
	signaturePath := filepath.Join(releaseDir, pluginSignatureFile)
	attestationRaw, err := os.ReadFile(attestationPath)
	if err != nil {
		t.Fatal(err)
	}
	var attestation map[string]any
	if err := json.Unmarshal(attestationRaw, &attestation); err != nil {
		t.Fatal(err)
	}
	components, componentsOK := attestation["components"].(map[string]any)
	if !componentsOK || len(components) != 0 {
		t.Fatalf("manifest-only attestation components = %#v", attestation["components"])
	}

	verify := func(attestationFile, signatureFile, publicKey string) (int, string) {
		var verifyOut, verifyErr bytes.Buffer
		code := Run(context.Background(), []string{"plugin", "verify", "--manifest", manifestPath, "--attestation", attestationFile, "--signature", signatureFile, "--public-key", publicKey, "--json"}, Runtime{Out: &verifyOut, Err: &verifyErr})
		return code, verifyOut.String() + verifyErr.String()
	}
	if code, output := verify(attestationPath, signaturePath, filepath.Join(keyDir, pluginSigningPublicKeyFile)); code != 0 || !strings.Contains(output, `"attestationVerified": true`) {
		t.Fatalf("roundtrip verify code=%d output=%s", code, output)
	}
	base64Key, _ := os.ReadFile(filepath.Join(keyDir, pluginSigningPublicB64File))
	if code, output := verify(attestationPath, signaturePath, strings.TrimSpace(string(base64Key))); code != 0 {
		t.Fatalf("base64 key verify code=%d output=%s", code, output)
	}

	tamperedAttestation := filepath.Join(releaseDir, "tampered.json")
	if err := os.WriteFile(tamperedAttestation, bytes.Replace(attestationRaw, []byte(`"version": "0.1.0"`), []byte(`"version": "0.1.1"`), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, output := verify(tamperedAttestation, signaturePath, filepath.Join(keyDir, pluginSigningPublicKeyFile)); code == 0 || !strings.Contains(output, "signature verification failed") {
		t.Fatalf("tampered attestation code=%d output=%s", code, output)
	}
	signatureRaw, _ := os.ReadFile(signaturePath)
	signatureRaw[0] ^= 0xff
	tamperedSignature := filepath.Join(releaseDir, "tampered.sig")
	if err := os.WriteFile(tamperedSignature, signatureRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, output := verify(attestationPath, tamperedSignature, filepath.Join(keyDir, pluginSigningPublicKeyFile)); code == 0 || !strings.Contains(output, "signature verification failed") {
		t.Fatalf("tampered signature code=%d output=%s", code, output)
	}
}

func TestPluginPack04AInstallGiteaGitLabSources(t *testing.T) {
	for _, tc := range []struct{ name, repository, sourceType string }{
		{"gitea", "https://git.example.com/team/plugin", "gitea"},
		{"gitlab", "https://gitlab.example.com/group/plugin", "gitlab"},
		{"descriptor", "https://plugins.example.com/team/plugin.json", "https-descriptor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previews, installs := 0, 0
			var previewRequest map[string]any
			transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
				switch request.URL.Path {
				case "/api/v1/plugins/repository/preview":
					previews++
					if err := json.NewDecoder(request.Body).Decode(&previewRequest); err != nil {
						t.Fatal(err)
					}
					preview := pluginRepositoryPreviewFixture("preview-token")
					preview["installEligibility"] = "confirmable"
					return fakeJSONResponse(t, request, map[string]any{"data": preview}), nil
				case "/api/v1/plugins/repository/install":
					installs++
					return fakeJSONResponse(t, request, map[string]any{"data": installedPluginFixture("installed")}), nil
				default:
					t.Fatalf("unexpected request %s", request.URL.Path)
					return nil, nil
				}
			})
			var out, errOut bytes.Buffer
			code := Run(context.Background(), []string{"plugin", "install", "--profile", "dev", "--repository", tc.repository, "--source-type", tc.sourceType, "--yes"}, Runtime{Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, "https://soha.test"), HTTPClient: &http.Client{Transport: transport}})
			if code != 0 || previews != 1 || installs != 1 {
				t.Fatalf("code=%d previews=%d installs=%d stderr=%s", code, previews, installs, errOut.String())
			}
			if previewRequest["repositoryUrl"] != tc.repository || previewRequest["sourceType"] != tc.sourceType {
				t.Fatalf("preview request = %#v", previewRequest)
			}
			if !strings.Contains(out.String(), "Installed plugin") {
				t.Fatalf("missing install output: %s", out.String())
			}
		})
	}
}

func TestPluginPack04ARejectsNonHTTPSRepository(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"plugin", "install", "--profile", "dev", "--repository", "http://git.example.com/team/plugin", "--yes"}, Runtime{Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, "https://soha.test")})
	if code != 2 || !strings.Contains(errOut.String(), "HTTPS") {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
}

func TestPluginPack04ASearchSlotAndBundleModeQuery(t *testing.T) {
	var query url.Values
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.Path != "/api/v1/plugins/marketplace" {
			t.Fatalf("unexpected request %s", request.URL.Path)
		}
		query = request.URL.Query()
		return fakeJSONResponse(t, request, map[string]any{"items": []any{}}), nil
	})
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"plugin", "search", "--profile", "dev", "--slot", "storage.driver", "--bundle-mode", "packaged", "--json"}, Runtime{Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, "https://soha.test"), HTTPClient: &http.Client{Transport: transport}})
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, errOut.String())
	}
	if query.Get("slot") != "storage.driver" || query.Get("bundleMode") != "packaged" {
		t.Fatalf("search query = %s", query.Encode())
	}

	for _, args := range [][]string{
		{"plugin", "search", "--slot", "storage"},
		{"plugin", "search", "--bundle-mode", "portable"},
	} {
		out.Reset()
		errOut.Reset()
		if code := Run(context.Background(), args, Runtime{Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, "https://soha.test"), HTTPClient: &http.Client{Transport: transport}}); code != 2 {
			t.Fatalf("%v code=%d stderr=%s", args, code, errOut.String())
		}
	}
}

func TestPluginPack04ACommandMetadata(t *testing.T) {
	spec, ok := findCommandSpec([]string{"plugin"})
	if !ok {
		t.Fatal("missing plugin command spec")
	}
	found := map[string]bool{}
	for _, subcommand := range spec.Subcommands {
		found[subcommand.Name] = true
	}
	for _, name := range []string{"init", "verify", "sign"} {
		if !found[name] {
			t.Fatalf("missing plugin %s metadata", name)
		}
	}
	var help bytes.Buffer
	if !printCommandHelp([]string{"plugin", "init"}, &help) || !strings.Contains(help.String(), "--mode") {
		t.Fatalf("plugin init help = %s", help.String())
	}
}

func fakeJSONResponse(t *testing.T, request *http.Request, value any) *http.Response {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(raw)),
		Request:    request,
	}
}
