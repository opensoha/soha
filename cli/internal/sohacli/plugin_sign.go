package sohacli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/opensoha/soha/contracts/plugins"
)

const (
	pluginAttestationFile = "soha-plugin-attestation.json"
	pluginSignatureFile   = "soha-plugin-attestation.sig"
	pluginPublisherFile   = "soha-plugin-publisher.pem"

	pluginSigningPrivateKeyFile = "soha-plugin-signing-key.pem"
	pluginSigningPublicKeyFile  = "soha-plugin-publisher.pem"
	pluginSigningPublicB64File  = "soha-plugin-publisher.pub.b64"

	pluginRuntimeExecutable = "executable-package-v1"
	pluginRuntimeManifest   = "manifest-only"
)

var (
	pluginIDPattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*\.[a-z0-9][a-z0-9._-]*$`)
	pluginVersionPattern  = regexp.MustCompile(`^(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)
	pluginArtifactPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	pluginProviderPattern = regexp.MustCompile(`^[a-z][a-z0-9.-]{0,126}$`)
	pluginPlatformPattern = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9]+$`)
	pluginSHA256Pattern   = regexp.MustCompile(`^[a-f0-9]{64}$`)
	pluginCommitPattern   = regexp.MustCompile(`^[a-f0-9]{40}$`)
	pluginRepositoryURL   = regexp.MustCompile(`^https://[a-zA-Z0-9.-]+(?::[0-9]{1,5})?/[A-Za-z0-9_./-]+$`)
)

var pluginSlotProtocols = map[string][]string{
	"storage.driver":             {"object-storage/v1", "plugin-rpc/v1"},
	"ai.auth-provider":           {"ai-auth-provider/v1", "ai.auth-provider/v1"},
	"observe.signal-provider":    {"observe-signal-provider/v1", "observe.signal-provider/v1"},
	"identity.credential-broker": {"identity-credential-broker/v1", "identity.credential-broker/v1"},
	"network.proxy-engine":       {"network-proxy-engine/v1", "network.proxy-engine/v1"},
}

var pluginReleaseProtocols = map[string]bool{
	"object-storage/v1":             true,
	"plugin-rpc/v1":                 true,
	"ai-auth-provider/v1":           true,
	"ai.auth-provider/v1":           true,
	"observe-signal-provider/v1":    true,
	"observe.signal-provider/v1":    true,
	"identity-credential-broker/v1": true,
	"identity.credential-broker/v1": true,
	"network-proxy-engine/v1":       true,
	"network.proxy-engine/v1":       true,
}

var pluginManifestTypes = map[string]bool{
	"skill": true, "skill-pack": true, "mcp-preset": true, "connector": true,
	"ai-provider-adapter": true, "agent-profile": true, "gateway-policy-pack": true,
	"diagnostic": true, "resource-extension": true, "observability-provider": true,
	"metric-extension": true, "notification-channel": true, "identity-template": true,
	"ui-extension": true, "companion-pack": true,
}

// pluginJSON is an order-preserving JSON value so authoring tools can emit the
// same canonical bytes as the Python Template v2 toolchain.
type pluginJSON struct {
	kind   byte
	str    string
	number string
	flag   bool
	array  []pluginJSON
	object []pluginJSONField
}

type pluginJSONField struct {
	key   string
	value pluginJSON
}

const (
	jsonNull byte = iota
	jsonBool
	jsonNumber
	jsonString
	jsonArray
	jsonObject
)

func pluginJSONStringValue(value string) pluginJSON { return pluginJSON{kind: jsonString, str: value} }
func pluginJSONArrayValue(items ...pluginJSON) pluginJSON {
	return pluginJSON{kind: jsonArray, array: items}
}
func pluginJSONObjectValue(fields ...pluginJSONField) pluginJSON {
	return pluginJSON{kind: jsonObject, object: fields}
}
func pluginJSONFieldValue(key string, value pluginJSON) pluginJSONField {
	return pluginJSONField{key: key, value: value}
}
func pluginJSONEmptyObject() pluginJSON { return pluginJSON{kind: jsonObject} }

func (value pluginJSON) isObject() bool { return value.kind == jsonObject }
func (value pluginJSON) isArray() bool  { return value.kind == jsonArray }
func (value pluginJSON) isString() bool { return value.kind == jsonString }

func (value pluginJSON) field(name string) (pluginJSON, bool) {
	for _, field := range value.object {
		if field.key == name {
			return field.value, true
		}
	}
	return pluginJSON{}, false
}

func (value pluginJSON) fieldNames() map[string]bool {
	out := make(map[string]bool, len(value.object))
	for _, field := range value.object {
		out[field.key] = true
	}
	return out
}

func encodePluginJSON(value pluginJSON) []byte {
	var out strings.Builder
	writePluginJSON(&out, value, 0)
	out.WriteByte('\n')
	return []byte(out.String())
}

func writePluginJSON(out *strings.Builder, value pluginJSON, depth int) {
	switch value.kind {
	case jsonNull:
		out.WriteString("null")
	case jsonBool:
		if value.flag {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case jsonNumber:
		out.WriteString(value.number)
	case jsonString:
		writePluginJSONString(out, value.str)
	case jsonArray:
		if len(value.array) == 0 {
			out.WriteString("[]")
			return
		}
		out.WriteString("[\n")
		for index, item := range value.array {
			out.WriteString(strings.Repeat(" ", (depth+1)*2))
			writePluginJSON(out, item, depth+1)
			if index != len(value.array)-1 {
				out.WriteByte(',')
			}
			out.WriteByte('\n')
		}
		out.WriteString(strings.Repeat(" ", depth*2))
		out.WriteByte(']')
	case jsonObject:
		if len(value.object) == 0 {
			out.WriteString("{}")
			return
		}
		out.WriteString("{\n")
		for index, field := range value.object {
			out.WriteString(strings.Repeat(" ", (depth+1)*2))
			writePluginJSONString(out, field.key)
			out.WriteString(": ")
			writePluginJSON(out, field.value, depth+1)
			if index != len(value.object)-1 {
				out.WriteByte(',')
			}
			out.WriteByte('\n')
		}
		out.WriteString(strings.Repeat(" ", depth*2))
		out.WriteByte('}')
	}
}

func writePluginJSONString(out *strings.Builder, value string) {
	out.WriteByte('"')
	for _, char := range value {
		switch char {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if char < 0x20 {
				fmt.Fprintf(out, `\u%04x`, char)
			} else {
				out.WriteRune(char)
			}
		}
	}
	out.WriteByte('"')
}

func decodePluginJSON(raw []byte) (pluginJSON, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	value, err := decodePluginJSONValue(decoder)
	if err != nil {
		return pluginJSON{}, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return pluginJSON{}, fmt.Errorf("unexpected trailing JSON content")
	}
	return value, nil
}

func decodePluginJSONValue(decoder *json.Decoder) (pluginJSON, error) {
	token, err := decoder.Token()
	if err != nil {
		return pluginJSON{}, err
	}
	switch typed := token.(type) {
	case nil:
		return pluginJSON{kind: jsonNull}, nil
	case bool:
		return pluginJSON{kind: jsonBool, flag: typed}, nil
	case json.Number:
		return pluginJSON{kind: jsonNumber, number: typed.String()}, nil
	case string:
		if !utf8.ValidString(typed) {
			return pluginJSON{}, fmt.Errorf("invalid UTF-8 string")
		}
		return pluginJSON{kind: jsonString, str: typed}, nil
	case json.Delim:
		switch typed {
		case '{':
			value := pluginJSON{kind: jsonObject}
			seen := map[string]bool{}
			for decoder.More() {
				keyToken, err := decoder.Token()
				if err != nil {
					return pluginJSON{}, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return pluginJSON{}, fmt.Errorf("invalid JSON object key")
				}
				if seen[key] {
					return pluginJSON{}, fmt.Errorf("duplicate JSON field %q", key)
				}
				seen[key] = true
				item, err := decodePluginJSONValue(decoder)
				if err != nil {
					return pluginJSON{}, err
				}
				value.object = append(value.object, pluginJSONField{key: key, value: item})
			}
			closeToken, err := decoder.Token()
			if err != nil {
				return pluginJSON{}, err
			}
			if closeToken != json.Delim('}') {
				return pluginJSON{}, fmt.Errorf("invalid JSON object")
			}
			return value, nil
		case '[':
			value := pluginJSON{kind: jsonArray}
			for decoder.More() {
				item, err := decodePluginJSONValue(decoder)
				if err != nil {
					return pluginJSON{}, err
				}
				value.array = append(value.array, item)
			}
			closeToken, err := decoder.Token()
			if err != nil {
				return pluginJSON{}, err
			}
			if closeToken != json.Delim(']') {
				return pluginJSON{}, fmt.Errorf("invalid JSON array")
			}
			return value, nil
		}
	}
	return pluginJSON{}, fmt.Errorf("unsupported JSON token")
}

func pluginJSONEqual(left, right pluginJSON) bool {
	if left.kind != right.kind {
		return false
	}
	switch left.kind {
	case jsonNull:
		return true
	case jsonBool:
		return left.flag == right.flag
	case jsonNumber:
		return left.number == right.number
	case jsonString:
		return left.str == right.str
	case jsonArray:
		if len(left.array) != len(right.array) {
			return false
		}
		for index := range left.array {
			if !pluginJSONEqual(left.array[index], right.array[index]) {
				return false
			}
		}
		return true
	case jsonObject:
		if len(left.object) != len(right.object) {
			return false
		}
		rightFields := map[string]pluginJSON{}
		for _, field := range right.object {
			rightFields[field.key] = field.value
		}
		for _, field := range left.object {
			other, ok := rightFields[field.key]
			if !ok || !pluginJSONEqual(field.value, other) {
				return false
			}
		}
		return true
	}
	return false
}

type pluginReleaseArtifact struct {
	Name       string
	ByteLength int64
	Sha256     string
}

type pluginManifestInfo struct {
	raw           []byte
	id            string
	name          string
	publisher     string
	version       string
	typ           string
	runtimeMode   string
	bundleMode    string
	components    pluginJSON
	hasComponents bool
	inventory     []pluginReleaseArtifact
}

func readPluginManifestRaw(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", filepath.Base(path))
	}
	// #nosec G304 -- the manifest path is explicitly supplied through the CLI option.
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func validatePluginManifest(raw []byte, strictInventory bool) (pluginManifestInfo, error) {
	value, err := decodePluginJSON(raw)
	if err != nil {
		return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest JSON: %w", err)
	}
	if !value.isObject() {
		return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: root must be a JSON object")
	}
	info := pluginManifestInfo{raw: raw, components: pluginJSONEmptyObject()}
	if info.id, err = requiredPluginString(value, "id"); err != nil {
		return pluginManifestInfo{}, err
	}
	if len(info.id) > 255 || !pluginIDPattern.MatchString(info.id) {
		return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: id %q must match %s", info.id, pluginIDPattern.String())
	}
	if info.name, err = requiredPluginString(value, "name"); err != nil {
		return pluginManifestInfo{}, err
	}
	if info.publisher, err = requiredPluginString(value, "publisher"); err != nil {
		return pluginManifestInfo{}, err
	}
	if info.version, err = requiredPluginString(value, "version"); err != nil {
		return pluginManifestInfo{}, err
	}
	if err := validatePluginSemVer(info.version); err != nil {
		return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: %w", err)
	}
	if info.typ, err = requiredPluginString(value, "type"); err != nil {
		return pluginManifestInfo{}, err
	}
	if !pluginManifestTypes[info.typ] {
		return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: unsupported type %q", info.typ)
	}

	info.runtimeMode = pluginRuntimeManifest
	if runtime, ok := value.field("runtime"); ok {
		if !runtime.isObject() {
			return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: runtime must be an object")
		}
		mode, err := requiredPluginString(runtime, "mode")
		if err != nil {
			return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: runtime.%w", err)
		}
		switch mode {
		case pluginRuntimeManifest, pluginRuntimeExecutable, "external-http", "managed-container":
			info.runtimeMode = mode
		default:
			return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: unsupported runtime.mode %q", mode)
		}
		if bundle, ok := runtime.field("bundleMode"); ok {
			mode, err := pluginJSONStringValueOf(bundle, "runtime.bundleMode")
			if err != nil {
				return pluginManifestInfo{}, err
			}
			if !plugins.IsValidBundleMode(mode) {
				return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: unsupported runtime.bundleMode %q", mode)
			}
			info.bundleMode = mode
		}
	}
	manifestBundleMode := ""
	if bundle, ok := value.field("bundleMode"); ok {
		mode, err := pluginJSONStringValueOf(bundle, "bundleMode")
		if err != nil {
			return pluginManifestInfo{}, err
		}
		if !plugins.IsValidBundleMode(mode) {
			return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: unsupported bundleMode %q", mode)
		}
		manifestBundleMode = mode
		if info.bundleMode == "" {
			info.bundleMode = mode
		}
	}

	if capabilities, ok := value.field("capabilities"); ok {
		if err := validatePluginCapabilities(capabilities); err != nil {
			return pluginManifestInfo{}, err
		}
	}

	components, hasComponents := value.field("components")
	if hasComponents {
		if !components.isObject() || len(components.object) == 0 {
			return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: components must be a non-empty object")
		}
		if info.runtimeMode == pluginRuntimeManifest {
			return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: manifest-only plugins cannot declare components")
		}
		info.components = components
		info.hasComponents = true
	}
	if info.runtimeMode == pluginRuntimeExecutable && !hasComponents {
		return pluginManifestInfo{}, fmt.Errorf("invalid plugin manifest: runtime.mode %s requires components", pluginRuntimeExecutable)
	}

	inventory, err := validatePluginComponents(components, info.runtimeMode, info.bundleMode, manifestBundleMode, strictInventory, hasComponents)
	if err != nil {
		return pluginManifestInfo{}, err
	}
	info.inventory = inventory
	return info, nil
}

func requiredPluginString(value pluginJSON, name string) (string, error) {
	field, ok := value.field(name)
	if !ok {
		return "", fmt.Errorf("invalid plugin manifest: missing %s", name)
	}
	text, err := pluginJSONStringValueOf(field, name)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("invalid plugin manifest: %s must not be empty", name)
	}
	return text, nil
}

func pluginJSONStringValueOf(value pluginJSON, name string) (string, error) {
	if !value.isString() {
		return "", fmt.Errorf("invalid plugin manifest: %s must be a string", name)
	}
	return value.str, nil
}

func validatePluginSemVer(version string) error {
	if !pluginVersionPattern.MatchString(version) {
		return fmt.Errorf("version %q must be a Semantic Version such as 0.1.0", version)
	}
	prerelease := ""
	if index := strings.Index(version, "+"); index >= 0 {
		version = version[:index]
	}
	if index := strings.Index(version, "-"); index >= 0 {
		prerelease = version[index+1:]
	}
	if prerelease == "" {
		return nil
	}
	for _, part := range strings.Split(prerelease, ".") {
		if len(part) > 1 && part[0] == '0' {
			numeric := true
			for _, char := range part {
				if char < '0' || char > '9' {
					numeric = false
					break
				}
			}
			if numeric {
				return fmt.Errorf("version %q has a numeric pre-release identifier with a leading zero", version)
			}
		}
	}
	return nil
}

func validatePluginCapabilities(value pluginJSON) error {
	if !value.isObject() {
		return fmt.Errorf("invalid plugin manifest: capabilities must be an object")
	}
	for _, field := range value.object {
		if field.key != "slots" {
			continue
		}
		if !field.value.isArray() {
			return fmt.Errorf("invalid plugin manifest: capabilities.slots must be an array")
		}
		seen := map[string]bool{}
		for _, item := range field.value.array {
			if !item.isString() || !plugins.IsValidPluginSlot(item.str) {
				return fmt.Errorf("invalid plugin manifest: unsupported capability slot %q", item.str)
			}
			if seen[item.str] {
				return fmt.Errorf("invalid plugin manifest: duplicate capability slot %q", item.str)
			}
			seen[item.str] = true
		}
	}
	return nil
}

func validatePluginComponents(components pluginJSON, runtimeMode, runtimeBundleMode, manifestBundleMode string, strict bool, declared bool) ([]pluginReleaseArtifact, error) {
	if !declared {
		if runtimeBundleMode != "" || manifestBundleMode != "" {
			return nil, fmt.Errorf("invalid plugin manifest: bundleMode requires a desktop component")
		}
		return nil, nil
	}
	if !components.isObject() {
		return nil, fmt.Errorf("invalid plugin manifest: components must be an object")
	}
	allowed := map[string]bool{"backend": true, "web": true, "desktop": true}
	for _, field := range components.object {
		if !allowed[field.key] {
			return nil, fmt.Errorf("invalid plugin manifest: unsupported component %q", field.key)
		}
	}
	seenNames := map[string]bool{
		pluginAttestationFile:  true,
		pluginSignatureFile:    true,
		pluginPublisherFile:    true,
		"plugin.manifest.json": true,
	}
	var artifacts []pluginReleaseArtifact
	appendArtifact := func(value pluginJSON, path string) error {
		artifact, err := parsePluginReleaseArtifact(value, path)
		if err != nil {
			return err
		}
		key := strings.ToLower(artifact.Name)
		if seenNames[key] {
			return fmt.Errorf("invalid plugin manifest: duplicate or reserved release asset %q", artifact.Name)
		}
		seenNames[key] = true
		artifacts = append(artifacts, artifact)
		return nil
	}

	if backend, ok := components.field("backend"); ok {
		if !backend.isObject() {
			return nil, fmt.Errorf("invalid plugin manifest: components.backend must be an object")
		}
		backendKeys := backend.fieldNames()
		for key := range backendKeys {
			switch key {
			case "slot", "driverId", "providerId", "protocol", "platforms":
			default:
				return nil, fmt.Errorf("invalid plugin manifest: unsupported components.backend field %q", key)
			}
		}
		protocol, err := requiredPluginString(backend, "protocol")
		if err != nil || !pluginReleaseProtocols[protocol] {
			return nil, fmt.Errorf("invalid plugin manifest: components.backend.protocol is unsupported")
		}
		slot := ""
		if rawSlot, ok := backend.field("slot"); ok {
			slot, err = pluginJSONStringValueOf(rawSlot, "components.backend.slot")
			if err != nil {
				return nil, err
			}
			if !plugins.IsValidPluginSlot(slot) {
				return nil, fmt.Errorf("invalid plugin manifest: unsupported backend slot %q", slot)
			}
			matched := false
			for _, expected := range pluginSlotProtocols[slot] {
				if protocol == expected {
					matched = true
					break
				}
			}
			if !matched {
				return nil, fmt.Errorf("invalid plugin manifest: backend protocol %q does not match slot %q", protocol, slot)
			}
		}
		identityCount := 0
		for _, key := range []string{"driverId", "providerId"} {
			if identity, ok := backend.field(key); ok {
				text, err := pluginJSONStringValueOf(identity, "components.backend."+key)
				if err != nil {
					return nil, err
				}
				if !pluginProviderPattern.MatchString(text) {
					return nil, fmt.Errorf("invalid plugin manifest: components.backend.%s is invalid", key)
				}
				identityCount++
			}
		}
		if identityCount == 0 {
			return nil, fmt.Errorf("invalid plugin manifest: components.backend requires driverId or providerId")
		}
		platforms, ok := backend.field("platforms")
		if !ok || !platforms.isObject() || len(platforms.object) == 0 {
			return nil, fmt.Errorf("invalid plugin manifest: components.backend.platforms must be a non-empty object")
		}
		for _, field := range platforms.object {
			if !pluginPlatformPattern.MatchString(field.key) {
				return nil, fmt.Errorf("invalid plugin manifest: invalid backend platform %q", field.key)
			}
			if err := appendArtifact(field.value, "components.backend.platforms."+field.key); err != nil {
				return nil, err
			}
		}
	}

	if web, ok := components.field("web"); ok {
		if err := appendArtifact(web, "components.web"); err != nil {
			return nil, err
		}
	}

	desktop, hasDesktop := components.field("desktop")
	if hasDesktop {
		if !desktop.isObject() {
			return nil, fmt.Errorf("invalid plugin manifest: components.desktop must be an object")
		}
		for key := range desktop.fieldNames() {
			switch key {
			case "bundleMode", "targets", "platforms", "web", "externalRuntime":
			default:
				return nil, fmt.Errorf("invalid plugin manifest: unsupported components.desktop field %q", key)
			}
		}
		mode, err := requiredPluginString(desktop, "bundleMode")
		if err != nil {
			return nil, fmt.Errorf("invalid plugin manifest: %w", err)
		}
		if !plugins.IsValidBundleMode(mode) {
			return nil, fmt.Errorf("invalid plugin manifest: unsupported desktop bundleMode %q", mode)
		}
		if runtimeBundleMode == "" {
			return nil, fmt.Errorf("invalid plugin manifest: desktop components require runtime.bundleMode")
		}
		if runtimeBundleMode != mode {
			return nil, fmt.Errorf("invalid plugin manifest: desktop bundleMode differs from runtime.bundleMode")
		}
		if manifestBundleMode != "" && manifestBundleMode != mode {
			return nil, fmt.Errorf("invalid plugin manifest: manifest bundleMode differs from runtime.bundleMode")
		}
		targets := map[string]bool{}
		if rawTargets, ok := desktop.field("targets"); ok {
			if !rawTargets.isArray() || len(rawTargets.array) == 0 {
				return nil, fmt.Errorf("invalid plugin manifest: components.desktop.targets must be a non-empty array")
			}
			for _, item := range rawTargets.array {
				if !item.isString() || !pluginDesktopTarget(item.str) || targets[item.str] {
					return nil, fmt.Errorf("invalid plugin manifest: components.desktop.targets must contain unique macos, windows, or linux values")
				}
				targets[item.str] = true
			}
		}
		desktopArtifacts := 0
		if web, ok := desktop.field("web"); ok {
			if err := appendArtifact(web, "components.desktop.web"); err != nil {
				return nil, err
			}
			desktopArtifacts++
		}
		if platforms, ok := desktop.field("platforms"); ok {
			if !platforms.isObject() || len(platforms.object) == 0 {
				return nil, fmt.Errorf("invalid plugin manifest: components.desktop.platforms must be a non-empty object")
			}
			for _, field := range platforms.object {
				if !pluginPlatformPattern.MatchString(field.key) {
					return nil, fmt.Errorf("invalid plugin manifest: invalid desktop platform %q", field.key)
				}
				if len(targets) > 0 {
					target := strings.SplitN(field.key, "/", 2)[0]
					if target == "darwin" {
						target = "macos"
					}
					if !targets[target] {
						return nil, fmt.Errorf("invalid plugin manifest: desktop platform %q is outside its declared targets", field.key)
					}
				}
				if err := appendArtifact(field.value, "components.desktop.platforms."+field.key); err != nil {
					return nil, err
				}
				desktopArtifacts++
			}
		}
		if external, ok := desktop.field("externalRuntime"); ok {
			if !external.isObject() {
				return nil, fmt.Errorf("invalid plugin manifest: components.desktop.externalRuntime must be an object")
			}
			if ownership, ok := external.field("ownership"); ok {
				text, err := pluginJSONStringValueOf(ownership, "components.desktop.externalRuntime.ownership")
				if err != nil {
					return nil, err
				}
				if text != "external" && text != "soha_owned" {
					return nil, fmt.Errorf("invalid plugin manifest: unsupported desktop runtime ownership %q", text)
				}
			}
		}
		if strict && desktopArtifacts == 0 {
			return nil, fmt.Errorf("invalid plugin manifest: desktop components need built release artifacts before signing")
		}
	}
	if !hasDesktop && (runtimeBundleMode != "" || manifestBundleMode != "") {
		return nil, fmt.Errorf("invalid plugin manifest: bundleMode requires a desktop component")
	}
	if strict && runtimeMode == pluginRuntimeExecutable && len(artifacts) == 0 {
		return nil, fmt.Errorf("invalid plugin manifest: executable packages need built release artifacts before signing")
	}
	return artifacts, nil
}

func pluginDesktopTarget(value string) bool {
	return value == "macos" || value == "windows" || value == "linux"
}

func parsePluginReleaseArtifact(value pluginJSON, path string) (pluginReleaseArtifact, error) {
	if !value.isObject() {
		return pluginReleaseArtifact{}, fmt.Errorf("invalid plugin manifest: %s must be an object", path)
	}
	for key := range value.fieldNames() {
		if key != "name" && key != "byteLength" && key != "sha256" {
			return pluginReleaseArtifact{}, fmt.Errorf("invalid plugin manifest: unsupported %s field %q", path, key)
		}
	}
	name, err := requiredPluginString(value, "name")
	if err != nil || !pluginArtifactPattern.MatchString(name) {
		return pluginReleaseArtifact{}, fmt.Errorf("invalid plugin manifest: %s.name is invalid", path)
	}
	digest, err := requiredPluginString(value, "sha256")
	if err != nil || !pluginSHA256Pattern.MatchString(digest) {
		return pluginReleaseArtifact{}, fmt.Errorf("invalid plugin manifest: %s.sha256 is invalid", path)
	}
	sizeValue, ok := value.field("byteLength")
	if !ok || sizeValue.kind != jsonNumber {
		return pluginReleaseArtifact{}, fmt.Errorf("invalid plugin manifest: %s.byteLength is required", path)
	}
	size, err := strconv.ParseInt(sizeValue.number, 10, 64)
	if err != nil || size < 1 || size > 9007199254740991 {
		return pluginReleaseArtifact{}, fmt.Errorf("invalid plugin manifest: %s.byteLength is invalid", path)
	}
	return pluginReleaseArtifact{Name: name, ByteLength: size, Sha256: digest}, nil
}

func validatePluginReleaseRepository(value string) error {
	if value == "" || !pluginRepositoryURL.MatchString(value) || strings.Contains(value, "..") || strings.HasSuffix(value, ".git") || strings.ContainsAny(value, "?#") {
		return fmt.Errorf("repository must be a lowercase-compatible HTTPS GitHub, Gitea, GitLab, or HTTPS descriptor URL without credentials, dot segments, query, fragment, or .git suffix")
	}
	path := strings.TrimPrefix(value, "https://")
	segments := strings.Split(path, "/")
	for _, segment := range segments {
		if segment == "." || segment == ".." {
			return fmt.Errorf("repository must not contain dot segments")
		}
	}
	return nil
}

func validatePluginReleaseCommit(value string) error {
	if !pluginCommitPattern.MatchString(value) {
		return fmt.Errorf("commit must be the full lowercase 40-character Git commit SHA")
	}
	return nil
}

func verifyPluginAssetInventory(directory string, inventory []pluginReleaseArtifact) error {
	if len(inventory) == 0 {
		return nil
	}
	if strings.TrimSpace(directory) == "" {
		return fmt.Errorf("--assets-dir is required to verify release artifacts")
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return fmt.Errorf("read assets directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("assets directory is not a directory")
	}
	for _, artifact := range inventory {
		if strings.ContainsAny(artifact.Name, `/\`) || artifact.Name == "." || artifact.Name == ".." {
			return fmt.Errorf("invalid release asset name %q", artifact.Name)
		}
		path := filepath.Join(directory, artifact.Name)
		fileInfo, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("missing release asset %s", artifact.Name)
		}
		if fileInfo.Mode()&os.ModeSymlink != 0 || !fileInfo.Mode().IsRegular() {
			return fmt.Errorf("release asset %s must be a regular file", artifact.Name)
		}
		if fileInfo.Size() != artifact.ByteLength {
			return fmt.Errorf("size mismatch for %s", artifact.Name)
		}
		// #nosec G304 -- the filename is a validated flat manifest asset name.
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read release asset %s: %w", artifact.Name, err)
		}
		digest := sha256.Sum256(raw)
		if hex.EncodeToString(digest[:]) != artifact.Sha256 {
			return fmt.Errorf("sha256 mismatch for %s", artifact.Name)
		}
	}
	return nil
}

func generatePluginSigningKey(rt Runtime, outDir string, jsonOutput bool) error {
	if strings.TrimSpace(outDir) == "" {
		return usageError{message: "--generate-key requires --out-dir"}
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return err
	}
	if err := requirePrivateConfigDirectory(outDir, true); err != nil {
		return err
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return err
	}
	privatePEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	privatePath := filepath.Join(outDir, pluginSigningPrivateKeyFile)
	if err := writePluginFileExclusive(privatePath, privatePEM, 0o600); err != nil {
		return fmt.Errorf("write private key: %w", err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		return err
	}
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})
	publicPath := filepath.Join(outDir, pluginSigningPublicKeyFile)
	if err := writePluginFileExclusive(publicPath, publicPEM, 0o644); err != nil {
		return err
	}
	base64Path := filepath.Join(outDir, pluginSigningPublicB64File)
	if err := writePluginFileExclusive(base64Path, []byte(base64.StdEncoding.EncodeToString(public)+"\n"), 0o644); err != nil {
		return err
	}
	fingerprint := pluginPublicKeyFingerprint(public)
	if jsonOutput {
		return writePrettyJSON(rt.Out, map[string]any{
			"privateKey":              privatePath,
			"publicKey":               publicPath,
			"publicKeyBase64":         base64Path,
			"publisherKeyFingerprint": fingerprint,
		})
	}
	out := newCheckedWriter(rt.Out)
	out.Println("Generated Ed25519 plugin signing key")
	out.Printf("private key: %s (0600, material never printed)\n", privatePath)
	out.Printf("public key: %s\n", publicPath)
	out.Printf("public key base64: %s\n", base64Path)
	out.Printf("publisher key fingerprint: %s\n", fingerprint)
	return out.Err()
}

func writePluginFileExclusive(path string, data []byte, mode os.FileMode) error {
	file, err := openPluginScopedFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func openPluginScopedFile(path string, flag int, mode os.FileMode) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	file, err := root.OpenFile(filepath.Base(path), flag, mode)
	closeErr := root.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		_ = file.Close()
		return nil, closeErr
	}
	return file, nil
}

func pluginPublicKeyFingerprint(public ed25519.PublicKey) string {
	digest := sha256.Sum256(public)
	return "sha256:" + hex.EncodeToString(digest[:])
}

func runPluginSign(_ context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("plugin sign", args, rt)
	generateKey := fs.Bool("generate-key", false, "generate an Ed25519 signing key pair")
	manifestPath := fs.String("manifest", "plugin.manifest.json", "plugin manifest JSON file")
	assetsDir := fs.String("assets-dir", "", "directory containing built release assets")
	repository := fs.String("repository", "", "HTTPS GitHub, Gitea, GitLab, or descriptor repository URL")
	commit := fs.String("commit", "", "full lowercase 40-character Git commit SHA")
	privateKey := fs.String("private-key", "", "Ed25519 private key PEM file; defaults to SOHA_PLUGIN_SIGNING_KEY_FILE")
	outDir := fs.String("out-dir", "", "directory for the attestation and signature")
	jsonOutput := fs.Bool("json", false, "print JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return usageError{message: "plugin sign does not accept positional arguments"}
	}
	if *generateKey {
		if flagWasSet(fs, "manifest") || flagWasSet(fs, "assets-dir") || flagWasSet(fs, "repository") || flagWasSet(fs, "commit") || flagWasSet(fs, "private-key") {
			return usageError{message: "--generate-key cannot be combined with signing options"}
		}
		return generatePluginSigningKey(rt, *outDir, *jsonOutput)
	}
	raw, err := readPluginManifestRaw(*manifestPath)
	if err != nil {
		return err
	}
	info, err := validatePluginManifest(raw, true)
	if err != nil {
		return err
	}
	repositoryURL := strings.TrimSpace(*repository)
	if err := validatePluginReleaseRepository(repositoryURL); err != nil {
		return err
	}
	commitSha := strings.TrimSpace(*commit)
	if err := validatePluginReleaseCommit(commitSha); err != nil {
		return err
	}
	keyPath := strings.TrimSpace(*privateKey)
	if keyPath == "" {
		keyPath = strings.TrimSpace(os.Getenv("SOHA_PLUGIN_SIGNING_KEY_FILE"))
	}
	if keyPath == "" {
		return usageError{message: "--private-key or SOHA_PLUGIN_SIGNING_KEY_FILE is required"}
	}
	if err := verifyPluginAssetInventory(*assetsDir, info.inventory); err != nil {
		return err
	}
	signer, err := loadPluginPrivateKey(keyPath)
	if err != nil {
		return err
	}
	rawDigest := sha256.Sum256(raw)
	attestation := pluginJSONObjectValue(
		pluginJSONFieldValue("schemaVersion", pluginJSONStringValue("1")),
		pluginJSONFieldValue("pluginId", pluginJSONStringValue(info.id)),
		pluginJSONFieldValue("version", pluginJSONStringValue(info.version)),
		pluginJSONFieldValue("repository", pluginJSONStringValue(repositoryURL)),
		pluginJSONFieldValue("commitSha", pluginJSONStringValue(commitSha)),
		pluginJSONFieldValue("rawManifestSha256", pluginJSONStringValue(hex.EncodeToString(rawDigest[:]))),
		pluginJSONFieldValue("components", info.components),
	)
	payload := encodePluginJSON(attestation)
	signature := ed25519.Sign(signer, payload)
	if len(signature) != ed25519.SignatureSize {
		return fmt.Errorf("unexpected Ed25519 signature length")
	}
	if strings.TrimSpace(*outDir) == "" {
		*outDir = filepath.Dir(*manifestPath)
	}
	if err := os.MkdirAll(*outDir, 0o750); err != nil {
		return err
	}
	attestationPath := filepath.Join(*outDir, pluginAttestationFile)
	signaturePath := filepath.Join(*outDir, pluginSignatureFile)
	if err := writePluginFileAtomic(attestationPath, payload, 0o644); err != nil {
		return err
	}
	if err := writePluginFileAtomic(signaturePath, signature, 0o644); err != nil {
		return err
	}
	public, ok := signer.Public().(ed25519.PublicKey)
	if !ok {
		return fmt.Errorf("signing key did not yield an Ed25519 public key")
	}
	result := map[string]any{
		"pluginId":                info.id,
		"version":                 info.version,
		"attestation":             attestationPath,
		"signature":               signaturePath,
		"rawManifestSha256":       hex.EncodeToString(rawDigest[:]),
		"attestationDigest":       "sha256:" + hex.EncodeToString(sha256Bytes(payload)),
		"publisherKeyFingerprint": pluginPublicKeyFingerprint(public),
	}
	if *jsonOutput {
		return writePrettyJSON(rt.Out, result)
	}
	out := newCheckedWriter(rt.Out)
	out.Printf("Signed %s@%s\n", info.id, info.version)
	out.Printf("attestation: %s\n", attestationPath)
	out.Printf("signature: %s\n", signaturePath)
	out.Printf("rawManifestSha256: %s\n", result["rawManifestSha256"])
	out.Printf("attestationDigest: %s\n", result["attestationDigest"])
	out.Printf("publisherKeyFingerprint: %s\n", result["publisherKeyFingerprint"])
	return out.Err()
}

func sha256Bytes(data []byte) []byte {
	digest := sha256.Sum256(data)
	return digest[:]
}

func writePluginFileAtomic(path string, data []byte, mode os.FileMode) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o750); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, ".soha-plugin-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if err := file.Chmod(mode); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

func loadPluginPrivateKey(path string) (ed25519.PrivateKey, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(path)
	info, err := root.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("private key must be a regular file")
	}
	raw, err := root.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("read private key: %w", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("private key must be one PKCS#8 PEM PRIVATE KEY block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok || len(key) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("private key must be Ed25519")
	}
	return key, nil
}

func loadPluginPublicKey(input string) (ed25519.PublicKey, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return nil, fmt.Errorf("--public-key is required to verify a release signature")
	}
	var raw []byte
	if info, err := os.Stat(trimmed); err == nil && info.Mode().IsRegular() {
		// #nosec G304 -- the public key path is explicitly supplied by the operator.
		data, err := os.ReadFile(trimmed)
		if err != nil {
			return nil, fmt.Errorf("read public key: %w", err)
		}
		raw = data
	} else {
		raw = []byte(trimmed)
	}
	if block, _ := pem.Decode(raw); block != nil {
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse public key: %w", err)
		}
		key, ok := parsed.(ed25519.PublicKey)
		if !ok || len(key) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("public key must be Ed25519")
		}
		return key, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(raw)), ""))
	if err != nil || len(decoded) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key must be an Ed25519 PUBLIC KEY PEM, a base64 raw key, or a file containing one")
	}
	return ed25519.PublicKey(decoded), nil
}

type pluginAttestationInfo struct {
	id                string
	version           string
	repository        string
	commitSha         string
	rawManifestSha256 string
	components        pluginJSON
}

func validatePluginAttestation(raw []byte, manifest pluginManifestInfo) (pluginAttestationInfo, error) {
	value, err := decodePluginJSON(raw)
	if err != nil {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation JSON: %w", err)
	}
	if !value.isObject() {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: root must be an object")
	}
	required := map[string]bool{
		"schemaVersion": true, "pluginId": true, "version": true, "repository": true,
		"commitSha": true, "rawManifestSha256": true, "components": true,
	}
	for key := range value.fieldNames() {
		if !required[key] {
			return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: unsupported field %q", key)
		}
	}
	for key := range required {
		if _, ok := value.field(key); !ok {
			return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: missing %s", key)
		}
	}
	var info pluginAttestationInfo
	if version, _ := value.field("schemaVersion"); !version.isString() || version.str != "1" {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: schemaVersion must be \"1\"")
	}
	if info.id, err = requiredPluginString(value, "pluginId"); err != nil || !pluginIDPattern.MatchString(info.id) {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: pluginId is invalid")
	}
	if info.version, err = requiredPluginString(value, "version"); err != nil || !pluginVersionPattern.MatchString(info.version) {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: version is invalid")
	}
	if info.repository, err = requiredPluginString(value, "repository"); err != nil {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: repository is invalid")
	}
	if err := validatePluginReleaseRepository(info.repository); err != nil {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: %w", err)
	}
	if info.commitSha, err = requiredPluginString(value, "commitSha"); err != nil || !pluginCommitPattern.MatchString(info.commitSha) {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: commitSha is invalid")
	}
	if info.rawManifestSha256, err = requiredPluginString(value, "rawManifestSha256"); err != nil || !pluginSHA256Pattern.MatchString(info.rawManifestSha256) {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: rawManifestSha256 is invalid")
	}
	components, _ := value.field("components")
	if !components.isObject() {
		return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: components must be an object")
	}
	if len(components.object) > 0 {
		runtimeBundleMode := ""
		if desktop, ok := components.field("desktop"); ok {
			if bundle, ok := desktop.field("bundleMode"); ok && bundle.isString() {
				runtimeBundleMode = bundle.str
			}
		}
		if _, err := validatePluginComponents(components, pluginRuntimeExecutable, runtimeBundleMode, runtimeBundleMode, false, true); err != nil {
			return pluginAttestationInfo{}, fmt.Errorf("invalid plugin attestation: %w", err)
		}
	}
	info.components = components

	digest := sha256.Sum256(manifest.raw)
	if info.rawManifestSha256 != hex.EncodeToString(digest[:]) {
		return pluginAttestationInfo{}, fmt.Errorf("attestation rawManifestSha256 does not match the manifest")
	}
	if info.id != manifest.id || info.version != manifest.version {
		return pluginAttestationInfo{}, fmt.Errorf("attestation identity does not match the manifest")
	}
	if !pluginJSONEqual(info.components, manifest.components) {
		return pluginAttestationInfo{}, fmt.Errorf("attestation component inventory does not match the manifest")
	}
	return info, nil
}

func runPluginVerify(_ context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("plugin verify", args, rt)
	manifestPath := fs.String("manifest", "plugin.manifest.json", "plugin manifest JSON file")
	assetsDir := fs.String("assets-dir", "", "optional directory containing built release artifacts")
	attestationPath := fs.String("attestation", "", "optional path to soha-plugin-attestation.json")
	signaturePath := fs.String("signature", "", "optional path to soha-plugin-attestation.sig")
	publicKey := fs.String("public-key", "", "Ed25519 public key as base64, PEM, or file path")
	jsonOutput := fs.Bool("json", false, "print JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return usageError{message: "plugin verify does not accept positional arguments"}
	}
	raw, err := readPluginManifestRaw(*manifestPath)
	if err != nil {
		return err
	}
	info, err := validatePluginManifest(raw, false)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*assetsDir) != "" {
		if err := verifyPluginAssetInventory(*assetsDir, info.inventory); err != nil {
			return err
		}
	}
	rawDigest := sha256.Sum256(raw)
	result := map[string]any{
		"valid":             true,
		"pluginId":          info.id,
		"version":           info.version,
		"runtimeMode":       info.runtimeMode,
		"rawManifestSha256": hex.EncodeToString(rawDigest[:]),
	}
	checkSignature := flagWasSet(fs, "attestation") || flagWasSet(fs, "signature") || flagWasSet(fs, "public-key")
	if checkSignature {
		if strings.TrimSpace(*publicKey) == "" {
			return usageError{message: "--public-key is required to verify an attestation signature"}
		}
		resolvedAttestation := strings.TrimSpace(*attestationPath)
		if resolvedAttestation == "" {
			base := strings.TrimSpace(*assetsDir)
			if base == "" {
				base = filepath.Dir(*manifestPath)
			}
			resolvedAttestation = filepath.Join(base, pluginAttestationFile)
		}
		resolvedSignature := strings.TrimSpace(*signaturePath)
		if resolvedSignature == "" {
			resolvedSignature = filepath.Join(filepath.Dir(resolvedAttestation), pluginSignatureFile)
		}
		attestationRaw, err := readPluginRegularFile(resolvedAttestation, "attestation")
		if err != nil {
			return err
		}
		signature, err := readPluginRegularFile(resolvedSignature, "signature")
		if err != nil {
			return err
		}
		key, err := loadPluginPublicKey(*publicKey)
		if err != nil {
			return err
		}
		if len(signature) != ed25519.SignatureSize || !ed25519.Verify(key, attestationRaw, signature) {
			return fmt.Errorf("plugin release signature verification failed")
		}
		attestationInfo, err := validatePluginAttestation(attestationRaw, info)
		if err != nil {
			return err
		}
		fingerprint := pluginPublicKeyFingerprint(key)
		result["attestationVerified"] = true
		result["attestationDigest"] = "sha256:" + hex.EncodeToString(sha256Bytes(attestationRaw))
		result["publisherKeyFingerprint"] = fingerprint
		result["repository"] = attestationInfo.repository
		result["commitSha"] = attestationInfo.commitSha
	}
	if *jsonOutput {
		return writePrettyJSON(rt.Out, result)
	}
	out := newCheckedWriter(rt.Out)
	out.Printf("valid plugin manifest: %s@%s (%s)\n", info.id, info.version, info.runtimeMode)
	out.Printf("rawManifestSha256: %s\n", result["rawManifestSha256"])
	if checkSignature {
		out.Printf("verified release attestation: %s\n", result["attestationDigest"])
		out.Printf("publisherKeyFingerprint: %s\n", result["publisherKeyFingerprint"])
	}
	return out.Err()
}

func readPluginRegularFile(path, label string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", label, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", label)
	}
	// #nosec G304 -- the path is explicitly supplied for offline verification.
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", label, err)
	}
	return raw, nil
}
