package sohacli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/opensoha/soha/contracts/plugins"
)

const (
	pluginScaffoldModeManifestOnly = "manifest-only"
	pluginScaffoldModeBackendOnly  = "backend-only"
	pluginScaffoldModeWebOnly      = "web-only"
	pluginScaffoldModeFullstack    = "fullstack"
	pluginScaffoldModeAppDynamic   = "app-dynamic"
	pluginScaffoldModeAppBundled   = "app-bundled"
)

var pluginScaffoldModes = []string{
	pluginScaffoldModeManifestOnly,
	pluginScaffoldModeBackendOnly,
	pluginScaffoldModeWebOnly,
	pluginScaffoldModeFullstack,
	pluginScaffoldModeAppDynamic,
	pluginScaffoldModeAppBundled,
}

var pluginScaffoldLegacyModes = map[string]string{
	"manifest": pluginScaffoldModeManifestOnly,
	"go":       pluginScaffoldModeBackendOnly,
	"web":      pluginScaffoldModeWebOnly,
	"go+web":   pluginScaffoldModeFullstack,
}

var pluginScaffoldSlotDefaults = map[string]string{
	pluginScaffoldModeManifestOnly: "",
	pluginScaffoldModeBackendOnly:  plugins.SlotStorageDriver,
	pluginScaffoldModeWebOnly:      "",
	pluginScaffoldModeFullstack:    plugins.SlotStorageDriver,
	pluginScaffoldModeAppDynamic:   "",
	pluginScaffoldModeAppBundled:   "",
}

var pluginScaffoldSlotActions = map[string]string{
	plugins.SlotStorageDriver:            "storage.testConnection",
	plugins.SlotAIAuthProvider:           "ai.authProvider.testConnection",
	plugins.SlotObserveSignalProvider:    "observe.signalProvider.testConnection",
	plugins.SlotIdentityCredentialBroker: "identity.credentialBroker.testConnection",
	plugins.SlotNetworkProxyEngine:       "network.proxyEngine.testConnection",
}

var pluginScaffoldSlotTypes = map[string]string{
	plugins.SlotStorageDriver:            "resource-extension",
	plugins.SlotAIAuthProvider:           "ai-provider-adapter",
	plugins.SlotObserveSignalProvider:    "observability-provider",
	plugins.SlotIdentityCredentialBroker: "identity-template",
	plugins.SlotNetworkProxyEngine:       "gateway-policy-pack",
}

func canonicalPluginScaffoldMode(value string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(value))
	if legacy, ok := pluginScaffoldLegacyModes[mode]; ok {
		mode = legacy
	}
	for _, candidate := range pluginScaffoldModes {
		if mode == candidate {
			return mode, nil
		}
	}
	return "", usageError{message: fmt.Sprintf("unsupported --mode %q; use %s", value, strings.Join(pluginScaffoldModes, ", "))}
}

func runPluginInit(_ context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("plugin init", args, rt)
	idFlag := fs.String("id", "", "plugin id, for example example.my-plugin")
	nameFlag := fs.String("name", "", "plugin display name")
	publisherFlag := fs.String("publisher", "", "publisher id")
	versionFlag := fs.String("version", "0.1.0", "plugin SemVer version")
	modeFlag := fs.String("mode", "", "engineering mode: manifest-only, backend-only, web-only, fullstack, app-dynamic, or app-bundled")
	variantFlag := fs.String("variant", "", "alias for --mode")
	slotFlag := fs.String("slot", "", "standard capability slot for backend modes")
	dirFlag := fs.String("dir", "", "target author directory")
	force := fs.Bool("force", false, "write into an existing non-empty directory")
	jsonOutput := fs.Bool("json", false, "print JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return usageError{message: "plugin init accepts at most one target directory"}
	}
	if *modeFlag != "" && *variantFlag != "" {
		mode, err := canonicalPluginScaffoldMode(*modeFlag)
		if err != nil {
			return err
		}
		variant, err := canonicalPluginScaffoldMode(*variantFlag)
		if err != nil {
			return err
		}
		if mode != variant {
			return usageError{message: "--mode and --variant must agree"}
		}
	}
	modeValue := firstNonEmptyString(*modeFlag, *variantFlag)
	mode := pluginScaffoldModeManifestOnly
	if strings.TrimSpace(modeValue) == "" {
		if terminalInput(rt) {
			selected, err := promptPluginScaffoldMode(rt)
			if err != nil {
				return err
			}
			mode = selected
		}
	} else {
		selected, err := canonicalPluginScaffoldMode(modeValue)
		if err != nil {
			return err
		}
		mode = selected
	}

	pluginID := strings.TrimSpace(*idFlag)
	if pluginID == "" {
		return usageError{message: "--id is required"}
	}
	if len(pluginID) > 255 || !pluginIDPattern.MatchString(pluginID) {
		return usageError{message: fmt.Sprintf("--id %q must match %s", pluginID, pluginIDPattern.String())}
	}
	version := strings.TrimSpace(*versionFlag)
	if version == "" {
		version = "0.1.0"
	}
	if err := validatePluginSemVer(version); err != nil {
		return usageError{message: err.Error()}
	}
	name := strings.TrimSpace(*nameFlag)
	if name == "" {
		name = pluginID
	}
	publisher := strings.TrimSpace(*publisherFlag)
	if publisher == "" {
		publisher = strings.SplitN(pluginID, ".", 2)[0]
	}
	if name == "" || publisher == "" {
		return usageError{message: "--name and --publisher must not be empty"}
	}

	slot := strings.TrimSpace(*slotFlag)
	backendMode := mode == pluginScaffoldModeBackendOnly || mode == pluginScaffoldModeFullstack
	if slot == "" {
		slot = pluginScaffoldSlotDefaults[mode]
	} else {
		if !plugins.IsValidPluginSlot(slot) {
			return usageError{message: fmt.Sprintf("--slot must be one of %s", strings.Join(plugins.ValidPluginSlots(), ", "))}
		}
		if !backendMode {
			return usageError{message: "--slot requires backend-only or fullstack mode"}
		}
	}
	if backendMode && !plugins.IsValidPluginSlot(slot) {
		return usageError{message: "backend modes require a valid --slot"}
	}

	target := strings.TrimSpace(*dirFlag)
	if target == "" && fs.NArg() == 1 {
		target = strings.TrimSpace(fs.Arg(0))
	}
	if target == "" {
		return usageError{message: "--dir is required"}
	}
	if err := validatePluginScaffoldTarget(target); err != nil {
		return err
	}
	if err := preparePluginScaffoldDirectory(target, *force); err != nil {
		return err
	}

	files, err := pluginScaffoldFiles(mode, slot, pluginID, name, publisher, version)
	if err != nil {
		return err
	}
	written := make([]string, 0, len(files))
	for relative, content := range files {
		if err := validatePluginScaffoldRelativePath(relative); err != nil {
			return err
		}
		path := filepath.Join(target, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
		written = append(written, relative)
	}
	sort.Strings(written)
	if *jsonOutput {
		return writePrettyJSON(rt.Out, map[string]any{
			"id":        pluginID,
			"name":      name,
			"publisher": publisher,
			"version":   version,
			"mode":      mode,
			"slot":      slot,
			"dir":       target,
			"files":     written,
		})
	}
	out := newCheckedWriter(rt.Out)
	out.Printf("Created %s plugin %s@%s at %s\n", mode, pluginID, version, target)
	if slot != "" {
		out.Printf("slot: %s\n", slot)
	}
	out.Printf("files: %d\n", len(written))
	return out.Err()
}

func promptPluginScaffoldMode(rt Runtime) (string, error) {
	writer := newCheckedWriter(rt.Err)
	writer.Println("Select a plugin engineering mode:")
	for index, mode := range pluginScaffoldModes {
		writer.Printf("  %d) %s\n", index+1, mode)
	}
	writer.Print("Mode [1]: ")
	if err := writer.Err(); err != nil {
		return "", err
	}
	reader := bufio.NewReader(rt.In)
	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	choice := strings.TrimSpace(line)
	if choice == "" {
		return pluginScaffoldModeManifestOnly, nil
	}
	if index, err := parsePluginScaffoldIndex(choice, len(pluginScaffoldModes)); err == nil {
		return pluginScaffoldModes[index], nil
	}
	return canonicalPluginScaffoldMode(choice)
}

func parsePluginScaffoldIndex(value string, count int) (int, error) {
	number := 0
	for _, char := range value {
		if char < '0' || char > '9' {
			return 0, fmt.Errorf("not a number")
		}
		number = number*10 + int(char-'0')
	}
	if number < 1 || number > count {
		return 0, fmt.Errorf("out of range")
	}
	return number - 1, nil
}

func validatePluginScaffoldTarget(target string) error {
	if strings.ContainsRune(target, '\x00') {
		return usageError{message: "target directory contains an invalid character"}
	}
	cleaned := filepath.Clean(target)
	if cleaned == "." || cleaned == string(filepath.Separator) {
		return usageError{message: "choose an explicit empty or new target directory instead of the current or filesystem root"}
	}
	for _, part := range strings.FieldsFunc(filepath.ToSlash(target), func(char rune) bool { return char == '/' }) {
		if part == ".." {
			return usageError{message: "target directory must not contain path traversal segments"}
		}
	}
	return nil
}

func preparePluginScaffoldDirectory(target string, force bool) error {
	info, err := os.Lstat(target)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return usageError{message: "target must be a directory, not a symlink or file"}
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			return err
		}
		if len(entries) > 0 && !force {
			return usageError{message: "target directory is not empty; choose an empty directory or pass --force"}
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	return os.MkdirAll(target, 0o755)
}

func validatePluginScaffoldRelativePath(relative string) error {
	cleaned := filepath.Clean(filepath.FromSlash(relative))
	if filepath.IsAbs(cleaned) || cleaned == "." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || cleaned == ".." {
		return fmt.Errorf("invalid scaffold path %q", relative)
	}
	for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
		if part == ".." || part == "." || part == "" {
			return fmt.Errorf("invalid scaffold path %q", relative)
		}
	}
	return nil
}

func pluginScaffoldFiles(mode, slot, pluginID, name, publisher, version string) (map[string]string, error) {
	files := map[string]string{
		"plugin.manifest.json":          string(encodePluginJSON(pluginScaffoldManifest(mode, slot, pluginID, name, publisher, version))),
		".gitignore":                    pluginScaffoldGitignore,
		"README.md":                     pluginScaffoldREADME(mode, slot, pluginID, name, version),
		".github/workflows/release.yml": pluginScaffoldReleaseWorkflow,
	}
	switch mode {
	case pluginScaffoldModeManifestOnly:
		files["skills/README.md"] = "# " + name + " skills\n\nAdd declarative skill content referenced by plugin.manifest.json.\n"
		files["mcp-presets/README.md"] = "# " + name + " MCP presets\n\nAdd MCP preset files referenced by plugin.manifest.json.\n"
	case pluginScaffoldModeBackendOnly, pluginScaffoldModeFullstack:
		mainFile, goMod := pluginScaffoldBackend(slot, pluginID)
		files["backend/main.go"] = mainFile
		files["backend/go.mod"] = goMod
		if mode == pluginScaffoldModeFullstack {
			pluginScaffoldAddWeb(files, pluginID, version)
		}
	case pluginScaffoldModeWebOnly:
		pluginScaffoldAddWeb(files, pluginID, version)
	case pluginScaffoldModeAppDynamic:
		pluginScaffoldAddWeb(files, pluginID, version)
		files["desktop/soha-bundle.json"] = pluginScaffoldDesktopDescriptor(pluginID, version, plugins.BundleModeDynamic, "soha-desktop-bundle/v1")
	case pluginScaffoldModeAppBundled:
		files["desktop/soha-app-bundle.json"] = pluginScaffoldDesktopDescriptor(pluginID, version, plugins.BundleModePackaged, "soha-app-bundle/v1")
	default:
		return nil, fmt.Errorf("unsupported scaffold mode %q", mode)
	}
	return files, nil
}

func pluginScaffoldManifest(mode, slot, pluginID, name, publisher, version string) pluginJSON {
	typ := "ui-extension"
	description := "Describe the extensions this executable plugin provides."
	if mode == pluginScaffoldModeManifestOnly {
		typ = "skill-pack"
		description = "Describe the plugin and the extensions it registers."
	} else if slot != "" {
		typ = pluginScaffoldSlotTypes[slot]
	}
	fields := []pluginJSONField{
		pluginJSONFieldValue("id", pluginJSONStringValue(pluginID)),
		pluginJSONFieldValue("name", pluginJSONStringValue(name)),
		pluginJSONFieldValue("version", pluginJSONStringValue(version)),
		pluginJSONFieldValue("publisher", pluginJSONStringValue(publisher)),
		pluginJSONFieldValue("type", pluginJSONStringValue(typ)),
		pluginJSONFieldValue("description", pluginJSONStringValue(description)),
	}
	switch mode {
	case pluginScaffoldModeManifestOnly:
		skillID := pluginID + ".skills"
		mcpID := pluginID + ".mcp"
		fields = append(fields,
			pluginJSONFieldValue("runtime", pluginJSONObjectValue(
				pluginJSONFieldValue("mode", pluginJSONStringValue(pluginRuntimeManifest)),
			)),
			pluginJSONFieldValue("skills", pluginJSONArrayValue(pluginJSONObjectValue(
				pluginJSONFieldValue("id", pluginJSONStringValue(skillID)),
				pluginJSONFieldValue("label", pluginJSONStringValue(name)),
				pluginJSONFieldValue("path", pluginJSONStringValue("skills")),
			))),
			pluginJSONFieldValue("mcpPresets", pluginJSONArrayValue(pluginJSONObjectValue(
				pluginJSONFieldValue("id", pluginJSONStringValue(mcpID)),
				pluginJSONFieldValue("label", pluginJSONStringValue(name)),
				pluginJSONFieldValue("path", pluginJSONStringValue("mcp-presets")),
			))),
			pluginJSONFieldValue("dshHooks", pluginJSONArrayValue(pluginJSONObjectValue(
				pluginJSONFieldValue("id", pluginJSONStringValue(pluginID+".activate")),
				pluginJSONFieldValue("label", pluginJSONStringValue(name)),
				pluginJSONFieldValue("event", pluginJSONStringValue("plugin.activate")),
				pluginJSONFieldValue("actionRef", pluginJSONStringValue("plugin.activate")),
			))),
			pluginJSONFieldValue("extensions", pluginJSONObjectValue(
				pluginJSONFieldValue("ai", pluginJSONObjectValue(
					pluginJSONFieldValue("skills", pluginJSONArrayValue(pluginJSONStringValue(skillID))),
				)),
			)),
		)
	case pluginScaffoldModeBackendOnly, pluginScaffoldModeFullstack:
		fields = append(fields,
			pluginJSONFieldValue("runtime", pluginJSONObjectValue(
				pluginJSONFieldValue("mode", pluginJSONStringValue(pluginRuntimeManifest)),
			)),
			pluginJSONFieldValue("capabilities", pluginJSONObjectValue(
				pluginJSONFieldValue("slots", pluginJSONArrayValue(pluginJSONStringValue(slot))),
			)),
			pluginJSONFieldValue("configSchema", pluginJSONObjectValue(
				pluginJSONFieldValue("type", pluginJSONStringValue("object")),
				pluginJSONFieldValue("description", pluginJSONStringValue("The read-only sample denies connection tests that require read and write access.")),
				pluginJSONFieldValue("x-soha-test-connection-action", pluginJSONStringValue(pluginScaffoldSlotActions[slot])),
			)),
		)
	case pluginScaffoldModeWebOnly:
		fields = append(fields,
			pluginJSONFieldValue("runtime", pluginJSONObjectValue(
				pluginJSONFieldValue("mode", pluginJSONStringValue(pluginRuntimeManifest)),
			)),
		)
	case pluginScaffoldModeAppDynamic, pluginScaffoldModeAppBundled:
		bundleMode := plugins.BundleModeDynamic
		if mode == pluginScaffoldModeAppBundled {
			bundleMode = plugins.BundleModePackaged
		}
		fields = append(fields,
			pluginJSONFieldValue("bundleMode", pluginJSONStringValue(bundleMode)),
			pluginJSONFieldValue("runtime", pluginJSONObjectValue(
				pluginJSONFieldValue("mode", pluginJSONStringValue(pluginRuntimeExecutable)),
				pluginJSONFieldValue("bundleMode", pluginJSONStringValue(bundleMode)),
			)),
			pluginJSONFieldValue("components", pluginJSONObjectValue(
				pluginJSONFieldValue("desktop", pluginJSONObjectValue(
					pluginJSONFieldValue("bundleMode", pluginJSONStringValue(bundleMode)),
					pluginJSONFieldValue("targets", pluginJSONArrayValue(
						pluginJSONStringValue("macos"),
						pluginJSONStringValue("windows"),
						pluginJSONStringValue("linux"),
					)),
				)),
			)),
		)
	}
	return pluginJSONObjectValue(fields...)
}

func pluginScaffoldAddWeb(files map[string]string, pluginID, version string) {
	files["web/package.json"] = "{\n  \"name\": \"soha-plugin-web\",\n  \"private\": true,\n  \"type\": \"module\",\n  \"engines\": { \"node\": \">=22\" },\n  \"dependencies\": { \"@opensoha/plugin-ui-sdk\": \"0.1.0-rc.1\" }\n}\n"
	files["web/public/index.html"] = pluginScaffoldWebIndex
	files["web/public/styles.css"] = pluginScaffoldWebStyles
	files["web/public/app.js"] = strings.NewReplacer("__PLUGIN_ID__", pluginID, "__PLUGIN_VERSION__", version).Replace(pluginScaffoldWebApp)
}

func pluginScaffoldDesktopDescriptor(pluginID, version, bundleMode, schemaVersion string) string {
	descriptor := pluginJSONObjectValue(
		pluginJSONFieldValue("schemaVersion", pluginJSONStringValue(schemaVersion)),
		pluginJSONFieldValue("pluginId", pluginJSONStringValue(pluginID)),
		pluginJSONFieldValue("version", pluginJSONStringValue(version)),
		pluginJSONFieldValue("bundleMode", pluginJSONStringValue(bundleMode)),
	)
	if bundleMode == plugins.BundleModePackaged {
		descriptor = pluginJSONObjectValue(append(descriptor.object,
			pluginJSONFieldValue("targets", pluginJSONArrayValue(
				pluginJSONStringValue("macos"),
				pluginJSONStringValue("windows"),
				pluginJSONStringValue("linux"),
			)),
			pluginJSONFieldValue("platforms", pluginJSONObjectValue(
				pluginJSONFieldValue("macos", pluginJSONArrayValue(pluginJSONStringValue("arm64"), pluginJSONStringValue("amd64"))),
				pluginJSONFieldValue("windows", pluginJSONArrayValue(pluginJSONStringValue("amd64"))),
				pluginJSONFieldValue("linux", pluginJSONArrayValue(pluginJSONStringValue("amd64"))),
			)),
			pluginJSONFieldValue("signing", pluginJSONObjectValue(
				pluginJSONFieldValue("macos", pluginJSONArrayValue(pluginJSONStringValue("codesign"), pluginJSONStringValue("notarization"))),
				pluginJSONFieldValue("windows", pluginJSONArrayValue(pluginJSONStringValue("authenticode"))),
				pluginJSONFieldValue("linux", pluginJSONArrayValue()),
			)),
		)...)
	} else {
		descriptor = pluginJSONObjectValue(append(descriptor.object,
			pluginJSONFieldValue("webEntry", pluginJSONStringValue("web/index.html")),
			pluginJSONFieldValue("targets", pluginJSONArrayValue(
				pluginJSONStringValue("macos"),
				pluginJSONStringValue("windows"),
				pluginJSONStringValue("linux"),
			)),
			pluginJSONFieldValue("hotMount", pluginJSON{kind: jsonBool, flag: true}),
		)...)
	}
	return string(encodePluginJSON(descriptor))
}

func pluginScaffoldBackend(slot, pluginID string) (string, string) {
	goMod := "module example.com/" + pluginID + "\n\ngo 1.27.4\n"
	if slot == plugins.SlotStorageDriver {
		goMod += "\nrequire github.com/opensoha/soha/contracts v0.2.3-rc.1\n"
		return pluginScaffoldStorageBackend, goMod
	}
	preamble := "// Minimal JSON-lines provider scaffold for the " + slot + " slot.\n" +
		"// Replace the placeholder loop with the provider protocol declared in plugin.manifest.json.\n"
	return preamble + pluginScaffoldGenericBackend, goMod
}

func pluginScaffoldREADME(mode, slot, pluginID, name, version string) string {
	var builder strings.Builder
	builder.WriteString("# " + name + "\n\n")
	builder.WriteString("Soha plugin `" + pluginID + "` version `" + version + "`, generated in `" + mode + "` mode.\n\n")
	if slot != "" {
		builder.WriteString("Capability slot: `" + slot + "`.\n\n")
	}
	builder.WriteString("## Layout\n\n")
	switch mode {
	case pluginScaffoldModeManifestOnly:
		builder.WriteString("- `plugin.manifest.json` declares skills, MCP presets, DSH hooks, and extensions.\n")
	case pluginScaffoldModeBackendOnly:
		builder.WriteString("- `backend/` contains the stdio component starter.\n")
	case pluginScaffoldModeWebOnly:
		builder.WriteString("- `web/` contains the sandboxed `@opensoha/plugin-ui-sdk` page.\n")
	case pluginScaffoldModeFullstack:
		builder.WriteString("- `backend/` and `web/` contain the executable components.\n")
	case pluginScaffoldModeAppDynamic:
		builder.WriteString("- `web/` and `desktop/soha-bundle.json` describe the hot-mounted dynamic desktop bundle.\n")
	case pluginScaffoldModeAppBundled:
		builder.WriteString("- `desktop/soha-app-bundle.json` describes the packaged desktop bundle.\n")
	}
	builder.WriteString("\n## Validate and release\n\n")
	builder.WriteString("```sh\n")
	builder.WriteString("soha plugin verify --manifest plugin.manifest.json\n")
	builder.WriteString("soha plugin sign --generate-key --out-dir ../soha-plugin-keys\n")
	builder.WriteString("soha plugin sign --manifest plugin.manifest.json --assets-dir release \\\n")
	builder.WriteString("  --repository https://github.com/example/repository --commit <40-hex-sha> \\\n")
	builder.WriteString("  --private-key ../soha-plugin-keys/soha-plugin-signing-key.pem --out-dir release\n")
	builder.WriteString("soha plugin verify --manifest plugin.manifest.json --assets-dir release \\\n")
	builder.WriteString("  --public-key ../soha-plugin-keys/soha-plugin-publisher.pem\n")
	builder.WriteString("```\n")
	return builder.String()
}

const pluginScaffoldGitignore = `release/
dist/
node_modules/
.venv/
.DS_Store
*.pem
*.key
.env
backend/*.test
backend/soha-plugin
`

const pluginScaffoldReleaseWorkflow = `name: Release

on:
  push:
    tags: ["v*"]

permissions:
  contents: write

jobs:
  release:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: actions/setup-go@v5
        with:
          go-version: "1.27.x"
      - uses: actions/setup-node@v4
        with:
          node-version: "22"
      - name: Build release assets
        run: echo "Build component assets into release/ with the matching toolchain"
      - name: Sign release attestation
        run: |
          soha plugin sign --manifest plugin.manifest.json --assets-dir release \
            --repository "$GITHUB_SERVER_URL/$GITHUB_REPOSITORY" \
            --commit "$GITHUB_SHA" --out-dir release
`

const pluginScaffoldWebIndex = `<!doctype html>
<html lang="en-US">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>Plugin diagnostics</title>
    <link rel="stylesheet" href="./styles.css">
    <script type="module" src="./app.js"></script>
  </head>
  <body>
    <main>
      <h1 id="heading">Plugin diagnostics</h1>
      <button id="probe" type="button" data-action="demo.ping" disabled>Check host connection</button>
      <p id="status" role="status">Waiting for the Soha host...</p>
    </main>
  </body>
</html>
`

const pluginScaffoldWebApp = `import { connectPlugin } from "@opensoha/plugin-ui-sdk";

const identity = { pluginId: "__PLUGIN_ID__", version: "__PLUGIN_VERSION__" };
const root = document.documentElement;
const heading = document.querySelector("#heading");
const button = document.querySelector("#probe");
const status = document.querySelector("#status");
const messages = {
  "en-US": {
    title: "Plugin diagnostics",
    button: "Check host connection",
    standalone: "Open this page in the Soha host to check the connection.",
    ready: "Connected to Soha.",
    success: "The host replied to the diagnostic action.",
    failure: "The host could not run the diagnostic action.",
  },
  "zh-CN": {
    title: "插件诊断",
    button: "检查宿主连接",
    standalone: "请在 Soha 宿主中打开此页面以检查连接。",
    ready: "已连接 Soha。",
    success: "宿主已响应诊断操作。",
    failure: "宿主未能执行诊断操作。",
  },
};
let state = "ready";

function copy() {
  return messages[root.lang] ?? messages[(root.lang || "").startsWith("zh") ? "zh-CN" : "en-US"];
}

function cssTokenName(name) {
  if (name.startsWith("--")) return name;
  return "--soha-" + name.replace(/[A-Z]/g, (letter) => "-" + letter.toLowerCase());
}

function syncContext({ theme, locale, palette, tokens }) {
  if (theme) root.dataset.theme = theme;
  if (locale) root.lang = locale;
  if (palette && typeof palette === "string") root.dataset.palette = palette;
  const values = tokens && typeof tokens === "object" ? tokens : {};
  for (const [name, value] of Object.entries(values)) {
    if (typeof value === "string" || typeof value === "number") {
      root.style.setProperty(cssTokenName(name), String(value));
    }
  }
}

function render() {
  const text = copy();
  document.title = text.title;
  heading.textContent = text.title;
  button.textContent = text.button;
  status.textContent = text[state];
}

let bridge;
try {
  bridge = connectPlugin({
    ...identity,
    onContext(context) {
      syncContext(context);
      button.disabled = false;
      render();
    },
  });
} catch {
  state = "standalone";
  render();
}

if (bridge) {
  button.addEventListener("click", async () => {
    if (button.getAttribute("aria-disabled") === "true") return;
    const action = button.dataset.action ?? "demo.ping";
    if (action !== "demo.ping") return;
    button.setAttribute("aria-disabled", "true");
    try {
      await bridge.invokePluginAction(action, {});
      state = "success";
    } catch {
      state = "failure";
    } finally {
      button.removeAttribute("aria-disabled");
      render();
    }
  });
}
`

const pluginScaffoldWebStyles = `:root {
  font: 1rem/1.5 system-ui, sans-serif;
  color-scheme: light dark;
  --soha-color-primary: #2f6fed;
  --soha-color-background: Canvas;
  --soha-color-text: CanvasText;
  --soha-radius-md: 0.5rem;
}

:root[data-theme="light"] {
  color-scheme: light;
}

:root[data-theme="dark"] {
  color-scheme: dark;
}

body {
  margin: 0;
  background: var(--soha-color-background);
  color: var(--soha-color-text);
}

main {
  max-inline-size: 40rem;
  padding: 1.25rem;
}

h1 {
  margin-block: 0 1rem;
  font-size: 1.25rem;
}

button {
  padding: 0.5rem 0.75rem;
  font: inherit;
  border: 1px solid var(--soha-color-primary);
  border-radius: var(--soha-radius-md);
  background: var(--soha-color-primary);
  color: white;
}
`

const pluginScaffoldGenericBackend = `package main

import (
	"bufio"
	"encoding/json"
	"os"
)

var pluginID, version string

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var request struct {
			ID any ` + "`json:\"id\"`" + `
		}
		_ = json.Unmarshal(scanner.Bytes(), &request)
		_ = encoder.Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      request.ID,
			"error": map[string]any{
				"code":    -32601,
				"message": "provider protocol not implemented in the starter",
			},
		})
	}
}
`

const pluginScaffoldStorageBackend = `package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/opensoha/soha/contracts/plugins/storagedriver"
	"github.com/opensoha/soha/contracts/plugins/storagedriver/sdk"
)

// The release build fills both values from the root manifest.
var pluginID, version string

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := sdk.Serve(ctx, os.Stdin, sdk.ServerOptions{PluginID: pluginID, Version: version}, demoDriver{})
	stop()
	if err != nil {
		slog.Error("storage driver stopped before completing service")
		os.Exit(1)
	}
}

// demoDriver exposes one immutable object through the driver protocol.
type demoDriver struct{}

var _ storagedriver.Driver = demoDriver{}

const (
	demoContainer = "demo"
	demoKey       = "hello.txt"
	demoContent   = "Hello from the Soha storage driver starter.\n"
	demoETag      = "\"soha-starter-1\""
)

func (demoDriver) TestConnection(context.Context, storagedriver.Binding) error {
	// The contract requires read and write access for a successful connection test.
	return storagedriver.RPCError{Code: storagedriver.CodeAccessDenied}
}

func (demoDriver) PutObject(context.Context, storagedriver.PutObjectRequest, io.Reader) (storagedriver.PutObjectResult, error) {
	return storagedriver.PutObjectResult{}, storagedriver.RPCError{Code: storagedriver.CodeAccessDenied}
}

func (demoDriver) OpenObject(_ context.Context, req storagedriver.OpenObjectRequest) (storagedriver.OpenObjectResult, error) {
	if req.Binding.Container != demoContainer || req.Binding.Prefix != "" || req.Key != demoKey {
		return storagedriver.OpenObjectResult{}, storagedriver.RPCError{Code: storagedriver.CodeNotFound}
	}
	if storagedriver.MatchesIfNoneMatch(req.IfNoneMatch, demoETag) {
		return storagedriver.OpenObjectResult{ETag: demoETag, NotModified: true}, nil
	}
	selected, err := storagedriver.ResolveByteRange(req.Range, int64(len(demoContent)))
	if err != nil {
		return storagedriver.OpenObjectResult{}, err
	}
	content := demoContent
	if selected != nil {
		content = content[selected.Start : selected.End+1]
	}
	return storagedriver.OpenObjectResult{
		ETag:          demoETag,
		ContentType:   "text/plain; charset=utf-8",
		ContentLength: int64(len(content)),
		ContentRange:  selected,
		Body:          io.NopCloser(strings.NewReader(content)),
	}, nil
}

func (demoDriver) DeleteKeys(context.Context, storagedriver.DeleteKeysRequest) error {
	return storagedriver.RPCError{Code: storagedriver.CodeAccessDenied}
}

func (demoDriver) ListPrefix(_ context.Context, req storagedriver.ListPrefixRequest) (storagedriver.ListPrefixResult, error) {
	if req.Cursor != "" {
		return storagedriver.ListPrefixResult{}, storagedriver.RPCError{Code: storagedriver.CodeInvalidCursor}
	}
	keys := []string{}
	if req.Binding.Container == demoContainer && req.Binding.Prefix == "" && strings.HasPrefix(demoKey, req.Prefix) {
		keys = append(keys, demoKey)
	}
	return storagedriver.ListPrefixResult{Keys: keys}, nil
}
`
