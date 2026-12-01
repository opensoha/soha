package plugin

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/contracts/plugins/storagedriver"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appintegration "github.com/opensoha/soha/internal/application/systemintegration"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

const (
	sandboxSessionPurpose = "soha.plugin.sandbox.session.v1"
	sandboxSessionTTL     = 5 * time.Minute
	maxSandboxSessionSize = 1024
	sandboxEntryAsset     = "index.html"
)

type sandboxSessionClaims struct {
	Purpose  string `json:"purpose"`
	PluginID string `json:"pluginId"`
	Version  string `json:"version"`
	Checksum string `json:"checksum"`
	Expires  int64  `json:"expires"`
}

var sandboxProcessKey = sync.OnceValue(func() []byte {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // crypto/rand either fills the key or terminates the process.
	return key
})

type sandboxWebAssets interface {
	OpenWebAsset(context.Context, domainplugin.PluginRepositoryPreviewSource, domainplugin.PluginManifest, string, string, string) (io.ReadCloser, string, int64, error)
}

type sandboxStorageConnections interface {
	Get(context.Context, domainidentity.Principal, string) (sohaapi.SystemIntegration, error)
	ResolveStorageDriver(context.Context, domainidentity.Principal, string) (storagedriver.Driver, storagedriver.Binding, error)
}

func (s *Service) OpenSandboxAsset(ctx context.Context, actor domainidentity.Principal, pluginID, assetPath string) (io.ReadCloser, string, int64, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, actor, appaccess.PermPluginView); err != nil {
		return nil, "", 0, err
	}
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return nil, "", 0, err
	}
	return s.openVerifiedWebAsset(ctx, item, assetPath)
}

func (s *Service) CreateSandboxSession(ctx context.Context, actor domainidentity.Principal, pluginID string) (sohaapi.PluginSandboxSession, error) {
	var session sohaapi.PluginSandboxSession
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, actor, appaccess.PermPluginView); err != nil {
		return session, err
	}
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return session, err
	}
	entry, _, _, err := s.openSandboxSessionWebAsset(ctx, item, sandboxEntryAsset)
	if err != nil {
		return session, err
	}
	_ = entry.Close()

	expires := time.Now().Add(sandboxSessionTTL).Unix()
	claims := sandboxSessionClaims{
		Purpose: sandboxSessionPurpose, PluginID: item.ID, Version: item.Version,
		Checksum: item.SourceInfo.RawManifestChecksum, Expires: expires,
	}
	raw, err := json.Marshal(claims)
	if err != nil {
		return session, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(s.sandboxSessionMAC(raw))
	if len(token) > maxSandboxSessionSize {
		return session, apperrors.ErrInvalidArgument
	}
	return sohaapi.PluginSandboxSession{
		PluginID: item.ID, Version: item.Version, ExpiresAt: time.Unix(expires, 0).UTC(),
		EntryPath: "/api/v1/plugins/" + url.PathEscape(item.ID) + "/sandbox/sessions/" + token + "/assets/" + sandboxEntryAsset,
	}, nil
}

func (s *Service) OpenSandboxSessionAsset(ctx context.Context, pluginID, sessionToken, assetPath string) (io.ReadCloser, string, int64, error) {
	claims, err := s.verifySandboxSession(pluginID, sessionToken)
	if err != nil {
		return nil, "", 0, err
	}
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return nil, "", 0, err
	}
	if item.Status != statusEnabled || item.Version != claims.Version ||
		item.SourceInfo == nil || item.SourceInfo.RawManifestChecksum != claims.Checksum {
		return nil, "", 0, staleSandboxVersion()
	}
	return s.openSandboxSessionWebAsset(ctx, item, assetPath)
}

func (s *Service) verifySandboxSession(pluginID, token string) (sandboxSessionClaims, error) {
	var claims sandboxSessionClaims
	payload, signature, ok := strings.Cut(token, ".")
	if !ok || len(token) < 16 || len(token) > maxSandboxSessionSize {
		return claims, apperrors.ErrUnauthorized
	}
	raw, rawErr := base64.RawURLEncoding.Strict().DecodeString(payload)
	mac, macErr := base64.RawURLEncoding.Strict().DecodeString(signature)
	if rawErr != nil || macErr != nil || !hmac.Equal(mac, s.sandboxSessionMAC(raw)) ||
		json.Unmarshal(raw, &claims) != nil || claims.Purpose != sandboxSessionPurpose ||
		claims.PluginID != pluginID || time.Now().Unix() >= claims.Expires {
		return sandboxSessionClaims{}, apperrors.ErrUnauthorized
	}
	return claims, nil
}

func (s *Service) sandboxSessionMAC(raw []byte) []byte {
	var key []byte
	if s.repositories != nil {
		key = s.repositories.key
	} else {
		key = sandboxProcessKey()
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(sandboxSessionPurpose + "\x00"))
	_, _ = mac.Write(raw)
	return mac.Sum(nil)
}

func staleSandboxVersion() error {
	return apperrors.NewBusiness(apperrors.ErrConflict, "stale_version",
		"Plugin active version has changed; reopen the page.", "插件当前启用版本已变更，请重新打开页面。")
}

func (s *Service) openSandboxSessionWebAsset(ctx context.Context, item domainplugin.InstalledPlugin, assetPath string) (io.ReadCloser, string, int64, error) {
	reader, contentType, size, err := s.openVerifiedWebAsset(ctx, item, assetPath)
	if errors.Is(err, apperrors.ErrUnsupportedOperation) {
		return nil, "", 0, apperrors.ErrServiceUnavailable
	}
	return reader, contentType, size, err
}

func (s *Service) openVerifiedWebAsset(ctx context.Context, item domainplugin.InstalledPlugin, assetPath string) (io.ReadCloser, string, int64, error) {
	if item.Status != statusEnabled || !executableManifest(item.Manifest) || item.Manifest.Components == nil || item.Manifest.Components.Web == nil {
		return nil, "", 0, apperrors.ErrNotFound
	}
	source, err := s.localReleaseSource(item)
	if err != nil {
		return nil, "", 0, err
	}
	assets, ok := s.executable.assets.(sandboxWebAssets)
	if !ok {
		return nil, "", 0, apperrors.ErrServiceUnavailable
	}
	info := item.SourceInfo
	return assets.OpenWebAsset(ctx, source, item.Manifest, info.PublisherKeyFingerprint, info.ReleaseAttestationDigest, assetPath)
}

func (s *Service) InvokeAction(ctx context.Context, actor domainidentity.Principal, pluginID string, req sohaapi.PluginActionInvokeRequest) (sohaapi.PluginActionInvokeResult, error) {
	var result sohaapi.PluginActionInvokeResult
	keys, err := s.sandboxActionPermissions(ctx, actor, req.ActionID)
	if err != nil {
		return result, err
	}
	defer s.withExecutableMutation()()
	item, err := s.repo.GetInstalled(ctx, pluginID)
	if err != nil {
		return result, err
	}
	if !executableManifest(item.Manifest) {
		return result, apperrors.ErrUnsupportedOperation
	}
	if permissions := item.Manifest.Permissions; permissions != nil {
		for _, key := range permissions.Required {
			if !slices.Contains(keys, strings.TrimSpace(key)) {
				return result, apperrors.ErrAccessDenied
			}
		}
	}
	if item.Status != statusEnabled {
		return result, apperrors.NewBusiness(apperrors.ErrConflict, "plugin_not_enabled",
			"The plugin is not enabled.", "插件尚未启用。")
	}
	if strings.TrimSpace(req.Version) != item.Version {
		return result, staleSandboxVersion()
	}
	if err := s.verifyLocalRelease(ctx, item); err != nil {
		return result, err
	}
	data, err := s.executeSandboxAction(ctx, actor, item, req)
	outcome := "success"
	if err != nil || data["status"] == string(sohaapi.SystemIntegrationTestStatusFailed) {
		outcome = "failed"
	}
	s.recordSandboxAction(ctx, actor, item, req.ActionID, outcome)
	if err != nil {
		return result, err
	}
	return sohaapi.PluginActionInvokeResult{PluginID: item.ID, Version: item.Version, ActionID: req.ActionID, Result: data}, nil
}

func (s *Service) sandboxActionPermissions(ctx context.Context, actor domainidentity.Principal, actionID string) ([]string, error) {
	keys, err := appaccess.RuntimePermissionKeys(ctx, s.permissions, actor)
	if err != nil {
		return keys, err
	}
	readOnly := false
	switch actionID {
	case "plugin.ping", "storage.diagnostics", "storage.listPrefix":
		readOnly = true
		if !slices.Contains(keys, appaccess.PermPluginView) {
			return nil, apperrors.ErrAccessDenied
		}
	case "storage.probe", "storage.testConnection":
	default:
		return nil, apperrors.ErrInvalidArgument
	}
	if slices.Contains(keys, appaccess.PermPluginManage) {
		return keys, nil
	}
	// Role migration replaces plugin.manage with its complete set of exact grants.
	required, err := appaccess.CanonicalAssignablePermissionKeys([]string{appaccess.PermPluginManage})
	if err != nil {
		return nil, err
	}
	if len(required) != 0 && !slices.ContainsFunc(required, func(key string) bool { return !slices.Contains(keys, key) }) {
		return append(keys, appaccess.PermPluginManage), nil
	}
	if !readOnly {
		return nil, apperrors.ErrAccessDenied
	}
	return keys, nil
}

func (s *Service) executeSandboxAction(ctx context.Context, actor domainidentity.Principal, item domainplugin.InstalledPlugin, req sohaapi.PluginActionInvokeRequest) (map[string]any, error) {
	driverID := storageDriverID(item.Manifest)
	ready := s.executable.runtime.Ready(item.ID, item.Version)
	connectionID := strings.TrimSpace(req.ConnectionID)
	data := map[string]any{
		"activeVersion": item.Version, "runtimeReady": ready, "slots": manifestSlotKinds(item.Manifest),
	}
	if driverID != "" {
		count, err := s.executable.references.StorageDriverReferenceCount(ctx, driverID)
		if err != nil {
			return nil, err
		}
		data["driverId"], data["referenceCount"] = driverID, count
	}
	if req.ActionID == "plugin.ping" {
		return data, nil
	}
	if driverID == "" {
		return nil, apperrors.ErrUnsupportedOperation
	}
	if req.ActionID == "storage.diagnostics" && connectionID == "" {
		return data, nil
	}
	if connectionID == "" {
		return nil, apperrors.ErrInvalidArgument
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := s.executable.references.WithStorageDriverReferences(ctx, driverID, func(_ [][]sohaapi.SystemIntegrationConfigurationField) error {
		return s.inspectSandboxStorageConnection(ctx, actor, req, driverID, connectionID, data)
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Service) inspectSandboxStorageConnection(ctx context.Context, actor domainidentity.Principal, req sohaapi.PluginActionInvokeRequest, driverID, id string, data map[string]any) error {
	connections, ok := s.executable.references.(sandboxStorageConnections)
	if scoped, hasScope := s.executable.references.(interface {
		SandboxStorageConnections(string) appintegration.SandboxStorageConnections
	}); hasScope && (req.ActionID == "storage.diagnostics" || req.ActionID == "storage.listPrefix") {
		connections = scoped.SandboxStorageConnections(driverID)
	} else if !ok {
		return apperrors.ErrServiceUnavailable
	}
	item, err := connections.Get(ctx, actor, id)
	if err != nil {
		return err
	}
	if item.Category != "storage" || item.ProviderType != driverID {
		return apperrors.ErrNotFound
	}
	data["connectionId"], data["enabled"], data["healthStatus"] = item.ID, item.Enabled, item.HealthStatus
	if req.ActionID == "storage.diagnostics" {
		return nil
	}
	if !item.Enabled || data["runtimeReady"] != true {
		return apperrors.ErrServiceUnavailable
	}
	if req.ActionID == "storage.listPrefix" {
		return listSandboxStoragePrefix(ctx, connections, actor, id, req.Payload, data)
	}
	tester, ok := connections.(interface {
		Test(context.Context, domainidentity.Principal, string) (sohaapi.SystemIntegrationTestResult, error)
	})
	if !ok {
		return apperrors.ErrServiceUnavailable
	}
	test, err := tester.Test(ctx, actor, id)
	if err != nil {
		return err
	}
	data["status"], data["latencyMs"], data["checkedAt"] = string(test.Status), test.LatencyMs, test.CheckedAt
	switch test.Status {
	case sohaapi.SystemIntegrationTestStatusSucceeded:
		data["healthStatus"] = "healthy"
	case sohaapi.SystemIntegrationTestStatusFailed:
		data["healthStatus"] = "unhealthy"
	}
	return nil
}

func listSandboxStoragePrefix(ctx context.Context, connections sandboxStorageConnections, actor domainidentity.Principal,
	id string, payload, data map[string]any,
) error {
	var req storagedriver.ListPrefixRequest
	if value, exists := payload["prefix"]; exists {
		prefix, ok := value.(string)
		if !ok || len(prefix) > 512 || !utf8.ValidString(prefix) || strings.ContainsFunc(prefix, unicode.IsControl) {
			return apperrors.ErrInvalidArgument
		}
		for segment := range strings.SplitSeq(prefix, "/") {
			if segment == ".." {
				return apperrors.ErrInvalidArgument
			}
		}
		req.Prefix = prefix
	}
	req.Limit = 20
	if value, exists := payload["limit"]; exists {
		limit, err := sandboxListLimit(value)
		if err != nil {
			return err
		}
		req.Limit = limit
	}
	driver, binding, err := connections.ResolveStorageDriver(ctx, actor, id)
	if err != nil {
		return err
	}
	req.Binding = binding
	if err := req.Validate(); err != nil {
		return apperrors.ErrInvalidArgument
	}
	page, err := driver.ListPrefix(ctx, req)
	if err != nil {
		return err
	}
	data["count"], data["hasMore"] = len(page.Keys), page.NextCursor != ""
	return nil
}

func sandboxListLimit(value any) (int, error) {
	var limit float64
	switch number := value.(type) {
	case float64:
		limit = number
	case json.Number:
		parsed, err := number.Int64()
		if err != nil {
			return 0, apperrors.ErrInvalidArgument
		}
		limit = float64(parsed)
	case int:
		limit = float64(number)
	}
	if !(limit >= 1 && limit <= 100) || float64(int(limit)) != limit {
		return 0, apperrors.ErrInvalidArgument
	}
	return int(limit), nil
}

func (s *Service) recordSandboxAction(ctx context.Context, actor domainidentity.Principal, item domainplugin.InstalledPlugin, actionID, outcome string) {
	if s.audit == nil {
		return
	}
	meta := requestctx.FromContext(ctx)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = s.audit.Record(ctx, domainaudit.Entry{
		ActorID: actor.UserID, ActorName: actor.UserName, Roles: actor.Roles, Teams: actor.Teams,
		ResourceKind: "Plugin", ResourceName: item.ID, Action: "plugin.action",
		Result: outcome, Summary: "Invoked controlled plugin action",
		RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP,
		Metadata: map[string]any{"pluginId": item.ID, "pluginVersion": item.Version, "actionId": actionID},
	})
}
