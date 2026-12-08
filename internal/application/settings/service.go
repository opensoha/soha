package settings

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/redaction"
	"github.com/opensoha/soha/internal/platform/requestctx"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
	"go.uber.org/zap"
)

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type Service struct {
	store               domainsettings.Store
	permissions         *appaccess.PermissionResolver
	audit               AuditRecorder
	operations          OperationRecorder
	saml                SAMLMetadataPinner
	credentialKeys      keyring.Ring
	accessURL           func() string
	logger              *zap.Logger
	assistantMeshWriter AssistantMeshSettingsWriter
	assistantMeshUsers  AssistantMeshUsers
	defaultSkills       SkillsCatalogProvider
	pluginSkills        SkillsCatalogProvider
}

type SAMLMetadataPinner interface {
	PinMetadata(context.Context, domainsettings.LoginProviderSettings) (domainsettings.LoginProviderSettings, error)
	ValidateMetadata(context.Context, sohaapi.SAMLMetadataInput) (sohaapi.SAMLMetadataValidation, string, error)
}

func New(store domainsettings.Store, permissions *appaccess.PermissionResolver, audit AuditRecorder, operations OperationRecorder) *Service {
	return &Service{store: store, permissions: permissions, audit: audit, operations: operations}
}

func (s *Service) SetSAMLMetadataPinner(pinner SAMLMetadataPinner) { s.saml = pinner }

func (s *Service) SetCredentialEncryptionKeys(keys keyring.Ring) { s.credentialKeys = keys }

func (s *Service) SetAccessURL(fn func() string) { s.accessURL = fn }

func (s *Service) SetInstrumentation(logger *zap.Logger) { s.logger = logger }

func (s *Service) GetIdentitySettings(ctx context.Context, principal domainidentity.Principal) (domainsettings.IdentitySettings, error) {
	if err := s.authorize(ctx, principal, appaccess.PermSettingsIdentityView); err != nil {
		return domainsettings.IdentitySettings{}, err
	}
	return s.identitySettings(ctx)
}

func (s *Service) UpdateLoginProvidersSettings(ctx context.Context, principal domainidentity.Principal, providers []domainsettings.LoginProviderSettings, defaultProviderID string, localPasswordEnabled bool) (domainsettings.IdentitySettings, error) {
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsIdentityManage, "update")); err != nil {
		return domainsettings.IdentitySettings{}, err
	}
	existing, err := s.identitySettings(ctx)
	if err != nil {
		return domainsettings.IdentitySettings{}, err
	}
	existingByID := make(map[string]domainsettings.LoginProviderSettings, len(existing.Providers))
	for _, provider := range existing.Providers {
		existingByID[provider.ID] = provider
	}
	normalized := make([]domainsettings.LoginProviderSettings, 0, len(providers))
	seen := make(map[string]struct{}, len(providers))
	for index, item := range providers {
		current := normalizeLoginProvider(item, index)
		if previous, ok := existingByID[current.ID]; ok {
			current = retainLoginProviderSensitiveFields(current, previous)
		}
		if _, exists := seen[current.ID]; exists {
			return domainsettings.IdentitySettings{}, fmt.Errorf("%w: duplicated login provider id %s", apperrors.ErrInvalidArgument, current.ID)
		}
		seen[current.ID] = struct{}{}
		if current.Type == "saml" {
			if s.saml == nil {
				return domainsettings.IdentitySettings{}, fmt.Errorf("%w: SAML metadata importer is not configured", apperrors.ErrUnsupportedOperation)
			}
			var err error
			current, err = s.saml.PinMetadata(ctx, current)
			if err != nil {
				return domainsettings.IdentitySettings{}, fmt.Errorf("%w: invalid SAML metadata", apperrors.ErrInvalidArgument)
			}
		}
		if err := s.validateLoginProvider(current); err != nil {
			return domainsettings.IdentitySettings{}, err
		}
		normalized = append(normalized, current)
	}
	if len(normalized) > 0 {
		if strings.TrimSpace(defaultProviderID) == "" {
			defaultProviderID = normalized[0].ID
		}
		if !slices.ContainsFunc(normalized, func(item domainsettings.LoginProviderSettings) bool {
			return item.ID == strings.TrimSpace(defaultProviderID)
		}) {
			return domainsettings.IdentitySettings{}, fmt.Errorf("%w: default login provider is invalid", apperrors.ErrInvalidArgument)
		}
	} else {
		defaultProviderID = ""
	}
	if !localPasswordEnabled && !slices.ContainsFunc(normalized, func(item domainsettings.LoginProviderSettings) bool { return item.Enabled }) {
		return domainsettings.IdentitySettings{}, fmt.Errorf("%w: local password login cannot be disabled without an enabled external provider", apperrors.ErrInvalidArgument)
	}
	if err := s.persistLoginProvidersSettings(ctx, principal.UserID, normalized, defaultProviderID, localPasswordEnabled); err != nil {
		return domainsettings.IdentitySettings{}, err
	}
	s.recordMutation(ctx, principal, "settings.identity.update", "IdentitySettings", "identity", "success", "updated identity settings")
	return s.identitySettings(ctx)
}

func retainLoginProviderSensitiveFields(current, previous domainsettings.LoginProviderSettings) domainsettings.LoginProviderSettings {
	if previous.Type != current.Type {
		return current
	}
	if current.ClientSecret == "" {
		current.ClientSecret = previous.ClientSecret
	}
	if current.Certificate == "" {
		current.Certificate = previous.Certificate
	}
	if current.MetadataXML == "" && current.MetadataURL == previous.MetadataURL {
		current.MetadataXML = previous.MetadataXML
	}
	return current
}

func (s *Service) GetAISettings(ctx context.Context, principal domainidentity.Principal) (domainsettings.AISettings, error) {
	if err := s.authorize(ctx, principal, appaccess.PermSettingsAIView); err != nil {
		return domainsettings.AISettings{}, err
	}
	return s.aiSettings(ctx)
}

func (s *Service) GetAISkillsRegistry(ctx context.Context, principal domainidentity.Principal) ([]domainsettings.AISkillSettings, error) {
	if err := s.authorizeAny(
		ctx,
		principal,
		appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "view"),
		appaccess.PermSettingsAIView,
	); err != nil {
		return nil, err
	}
	return s.ResolveAISkillsRegistry(ctx)
}

func (s *Service) GetBrandingSettings(ctx context.Context, principal domainidentity.Principal) (domainsettings.BrandingSettings, error) {
	if err := s.authorize(ctx, principal, appaccess.PermSettingsBrandingView); err != nil {
		return domainsettings.BrandingSettings{}, err
	}
	return s.brandingSettings(ctx)
}

func (s *Service) UpdateBrandingSettings(ctx context.Context, principal domainidentity.Principal, input domainsettings.BrandingSettings) (domainsettings.BrandingSettings, error) {
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsBrandingManage, "update")); err != nil {
		return domainsettings.BrandingSettings{}, err
	}
	input.AppTitle = strings.TrimSpace(input.AppTitle)
	input.SidebarTitle = strings.TrimSpace(input.SidebarTitle)
	input.Slogan = strings.TrimSpace(input.Slogan)
	input.LoginLogoURL = strings.TrimSpace(input.LoginLogoURL)
	input.ExpandedLogoURL = strings.TrimSpace(input.ExpandedLogoURL)
	input.CollapsedLogoURL = strings.TrimSpace(input.CollapsedLogoURL)
	input.DarkExpandedLogoURL = strings.TrimSpace(input.DarkExpandedLogoURL)
	input.DarkCollapsedLogoURL = strings.TrimSpace(input.DarkCollapsedLogoURL)
	input.FaviconURL = strings.TrimSpace(input.FaviconURL)
	value := map[string]any{
		"appTitle":             input.AppTitle,
		"sidebarTitle":         input.SidebarTitle,
		"slogan":               input.Slogan,
		"loginLogoUrl":         input.LoginLogoURL,
		"expandedLogoUrl":      input.ExpandedLogoURL,
		"collapsedLogoUrl":     input.CollapsedLogoURL,
		"darkExpandedLogoUrl":  input.DarkExpandedLogoURL,
		"darkCollapsedLogoUrl": input.DarkCollapsedLogoURL,
		"faviconUrl":           input.FaviconURL,
	}
	if err := s.store.Upsert(ctx, domainsettings.BrandingSettingKey, "branding", value, principal.UserID); err != nil {
		return domainsettings.BrandingSettings{}, err
	}
	s.recordMutation(ctx, principal, "settings.branding.update", "BrandingSettings", "branding", "success", "updated branding settings")
	return s.brandingSettings(ctx)
}

func (s *Service) UpdateAIWorkbenchModelSettings(ctx context.Context, principal domainidentity.Principal, input domainsettings.AIWorkbenchModelSettings) (domainsettings.AISettings, error) {
	if err := s.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermSettingsAIManage, "update")); err != nil {
		return domainsettings.AISettings{}, err
	}
	current, err := s.storedAISettings(ctx)
	if err != nil {
		return domainsettings.AISettings{}, err
	}
	current.WorkbenchModel = normalizeAIWorkbenchModel(input)
	updated, err := s.persistAISettings(ctx, principal.UserID, current.WorkbenchModel, skillsToMaps(current.SkillsRegistry))
	if err == nil {
		s.recordMutation(ctx, principal, "settings.ai.workbench_model.update", "AISettings", "workbenchModel", "success", "updated AI workbench model settings")
	}
	return updated, err
}

func (s *Service) UpdateAISkillsRegistry(ctx context.Context, principal domainidentity.Principal, skills []domainsettings.AISkillSettings) (domainsettings.AISettings, error) {
	if err := s.authorizeAny(
		ctx,
		principal,
		appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "update"),
		appaccess.ManagedActionPermission(appaccess.PermSettingsAIManage, "update"),
	); err != nil {
		return domainsettings.AISettings{}, err
	}
	current, err := s.storedAISettings(ctx)
	if err != nil {
		return domainsettings.AISettings{}, err
	}
	toPersist := s.filterSkillsForPersistence(ctx, skills)
	updated, err := s.persistAISettings(ctx, principal.UserID, current.WorkbenchModel, skillsToMaps(toPersist))
	if err == nil {
		s.recordMutation(ctx, principal, "settings.ai.skills.update", "AISettings", "skillsRegistry", "success", "updated AI skills registry")
	}
	return updated, err
}

func (s *Service) ResolveAISettings(ctx context.Context) (domainsettings.AISettings, error) {
	return s.aiSettings(ctx)
}

func (s *Service) ResolveAIWorkbenchSettings(ctx context.Context) (domainsettings.AIWorkbenchModelSettings, error) {
	settings, err := s.aiSettings(ctx)
	if err != nil {
		return domainsettings.AIWorkbenchModelSettings{}, err
	}
	return settings.WorkbenchModel, nil
}

func (s *Service) ResolveAISkillsRegistry(ctx context.Context) ([]domainsettings.AISkillSettings, error) {
	settings, err := s.aiSettings(ctx)
	if err != nil {
		return nil, err
	}
	return append([]domainsettings.AISkillSettings(nil), settings.SkillsRegistry...), nil
}

func (s *Service) ResolveBrandingSettings(ctx context.Context) (domainsettings.BrandingSettings, error) {
	return s.brandingSettings(ctx)
}

func (s *Service) ResolveLoginProviders(ctx context.Context) ([]domainsettings.LoginProviderSettings, string, error) {
	settings, err := s.identitySettings(ctx)
	if err != nil {
		return nil, "", err
	}
	return append([]domainsettings.LoginProviderSettings(nil), settings.Providers...), settings.DefaultProviderID, nil
}

func (s *Service) LocalPasswordLoginEnabled(ctx context.Context) (bool, error) {
	settings, err := s.identitySettings(ctx)
	return settings.LocalPasswordLoginEnabled, err
}

func (s *Service) ResolveLoginProvider(ctx context.Context, providerID string) (domainsettings.LoginProviderSettings, error) {
	providers, defaultProviderID, err := s.ResolveLoginProviders(ctx)
	if err != nil {
		return domainsettings.LoginProviderSettings{}, err
	}
	targetID := strings.TrimSpace(providerID)
	if targetID == "" {
		targetID = strings.TrimSpace(defaultProviderID)
	}
	if targetID != "" {
		for _, item := range providers {
			if item.ID == targetID {
				return item, nil
			}
		}
	}
	if targetID == "" {
		for _, item := range providers {
			if item.Enabled {
				return item, nil
			}
		}
	}
	return domainsettings.LoginProviderSettings{}, fmt.Errorf("%w: login provider not found", apperrors.ErrNotFound)
}

func (s *Service) identitySettings(ctx context.Context) (domainsettings.IdentitySettings, error) {
	item := domainsettings.IdentitySettings{LocalPasswordLoginEnabled: true}
	if s.store == nil {
		return item, nil
	}
	rawProviders, ok, err := s.store.Get(ctx, domainsettings.IdentityLoginProvidersSettingKey)
	if err != nil {
		return item, err
	}
	if ok {
		if value, exists := rawProviders["localPasswordLoginEnabled"].(bool); exists {
			item.LocalPasswordLoginEnabled = value
		}
		if value, ok := rawProviders["defaultProviderId"].(string); ok {
			item.DefaultProviderID = strings.TrimSpace(value)
		}
		if records := extractProviderRecordMaps(rawProviders["providers"]); len(records) > 0 {
			item.Providers = make([]domainsettings.LoginProviderSettings, 0, len(records))
			for index, record := range records {
				decryptedSecret := s.decryptProviderSecret(settingStringValue(record["clientSecret"]))
				metadataXML := settingStringValue(record["metadataXml"])
				item.Providers = append(item.Providers, normalizeLoginProvider(domainsettings.LoginProviderSettings{
					ID:                  settingStringValue(record["id"]),
					Name:                settingStringValue(record["name"]),
					Type:                settingStringValue(record["type"]),
					IconURL:             settingStringValue(record["iconUrl"]),
					Enabled:             boolValue(record["enabled"]),
					ClientID:            settingStringValue(record["clientId"]),
					ClientSecret:        decryptedSecret,
					HasClientSecret:     decryptedSecret != "",
					AgentID:             settingStringValue(record["agentId"]),
					Issuer:              settingStringValue(record["issuer"]),
					AuthorizeURL:        settingStringValue(record["authorizeUrl"]),
					TokenURL:            settingStringValue(record["tokenUrl"]),
					UserInfoURL:         settingStringValue(record["userInfoUrl"]),
					ProfileURL:          settingStringValue(record["profileUrl"]),
					RedirectURL:         settingStringValue(record["redirectUrl"]),
					FrontendRedirectURL: settingStringValue(record["frontendRedirectUrl"]),
					Scopes:              sliceOfStringsAny(record["scopes"]),
					DefaultRoles:        sliceOfStringsAny(record["defaultRoles"]),
					AllowedSyncRoles:    sliceOfStringsAny(record["allowedSyncRoles"]),
					UserMatchingMode:    settingStringValue(record["userMatchingMode"]),
					UserIDField:         settingStringValue(record["userIdField"]),
					UserNameField:       settingStringValue(record["userNameField"]),
					EmailField:          settingStringValue(record["emailField"]),
					PhoneField:          settingStringValue(record["phoneField"]),
					AvatarField:         settingStringValue(record["avatarField"]),
					RoleField:           settingStringValue(record["roleField"]),
					OrganizationField:   settingStringValue(record["organizationField"]),
					SyncRolesOnLogin:    boolValue(record["syncRolesOnLogin"]),
					SyncOrgsOnLogin:     boolValue(record["syncOrgsOnLogin"]),
					RoleSyncMode:        settingStringValue(record["roleSyncMode"]),
					OrgSyncMode:         settingStringValue(record["orgSyncMode"]),
					MetadataURL:         settingStringValue(record["metadataUrl"]),
					MetadataXML:         metadataXML,
					HasMetadataXML:      metadataXML != "",
					EntityID:            settingStringValue(record["entityId"]),
					Certificate:         settingStringValue(record["certificate"]),
				}, index))
			}
		}
	}
	if item.DefaultProviderID == "" && len(item.Providers) > 0 {
		item.DefaultProviderID = item.Providers[0].ID
	}
	return item, nil
}

func (s *Service) aiSettings(ctx context.Context) (domainsettings.AISettings, error) {
	item, err := s.storedAISettings(ctx)
	if err != nil {
		return item, err
	}
	item.SkillsRegistry = s.mergeSkillsRegistry(ctx, item.SkillsRegistry)
	return item, nil
}

func (s *Service) storedAISettings(ctx context.Context) (domainsettings.AISettings, error) {
	item := defaultAISettings()
	if s.store == nil {
		return item, nil
	}
	raw, ok, err := s.store.Get(ctx, domainsettings.AISettingsKey)
	if err != nil || !ok {
		return item, err
	}
	item.WorkbenchModel = decodeAIWorkbenchModel(raw["workbenchModel"], item.WorkbenchModel)
	item.SkillsRegistry = decodeAISkillRecords(raw["skillsRegistry"])
	item.WorkbenchModel = normalizeAIWorkbenchModel(item.WorkbenchModel)
	return item, nil
}

func defaultAISettings() domainsettings.AISettings {
	return domainsettings.AISettings{
		WorkbenchModel: domainsettings.AIWorkbenchModelSettings{
			DefaultEndpoint: "chat/completions",
			Enabled:         true,
		},
	}
}

func decodeAIWorkbenchModel(raw any, item domainsettings.AIWorkbenchModelSettings) domainsettings.AIWorkbenchModelSettings {
	if values, ok := raw.(map[string]any); ok {
		if value, ok := values["defaultPublicModel"].(string); ok {
			item.DefaultPublicModel = strings.TrimSpace(value)
		}
		if value, ok := values["defaultRouteId"].(string); ok {
			item.DefaultRouteID = strings.TrimSpace(value)
		}
		if value, ok := values["defaultEndpoint"].(string); ok {
			item.DefaultEndpoint = strings.TrimSpace(value)
		}
		if value, ok := values["enabled"].(bool); ok {
			item.Enabled = value
		}
	}
	return item
}

func decodeAISkillRecords(raw any) []domainsettings.AISkillSettings {
	var skillRecords []map[string]any
	switch typed := raw.(type) {
	case []any:
		skillRecords = make([]map[string]any, 0, len(typed))
		for _, current := range typed {
			if record, ok := current.(map[string]any); ok {
				skillRecords = append(skillRecords, record)
			}
		}
	case []map[string]any:
		skillRecords = typed
	}
	if len(skillRecords) == 0 {
		return nil
	}
	items := make([]domainsettings.AISkillSettings, 0, len(skillRecords))
	for _, record := range skillRecords {
		items = append(items, decodeAISkillRecord(record))
	}
	return items
}

func decodeAISkillRecord(record map[string]any) domainsettings.AISkillSettings {
	return domainsettings.AISkillSettings{
		ID:             strings.TrimSpace(fmt.Sprint(record["id"])),
		Name:           strings.TrimSpace(fmt.Sprint(record["name"])),
		Category:       strings.TrimSpace(fmt.Sprint(record["category"])),
		OwnerModule:    strings.TrimSpace(fmt.Sprint(record["ownerModule"])),
		Description:    strings.TrimSpace(fmt.Sprint(record["description"])),
		CapabilityRefs: stringSliceValue(record["capabilityRefs"]),
		BlueprintRefs:  stringSliceValue(record["blueprintRefs"]),
		InputSchema:    mapValue(record["inputSchema"]),
		OutputSchema:   mapValue(record["outputSchema"]),
		ScopeRules:     stringSliceValue(record["scopeRules"]),
		Enabled:        boolValue(record["enabled"]),
		Scopes:         stringSliceValue(record["scopes"]),
		Source:         optionalString(record["source"]),
	}
}

func stringSliceValue(raw any) []string {
	values, ok := raw.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, fmt.Sprint(value))
	}
	return out
}

func normalizeAIWorkbenchModel(input domainsettings.AIWorkbenchModelSettings) domainsettings.AIWorkbenchModelSettings {
	input.DefaultPublicModel = strings.TrimSpace(input.DefaultPublicModel)
	input.DefaultRouteID = strings.TrimSpace(input.DefaultRouteID)
	input.DefaultEndpoint = strings.TrimSpace(input.DefaultEndpoint)
	if input.DefaultEndpoint == "" {
		input.DefaultEndpoint = "chat/completions"
	}
	return input
}

func skillsToMaps(items []domainsettings.AISkillSettings) []map[string]any {
	skills := make([]map[string]any, 0, len(items))
	for _, item := range items {
		skills = append(skills, map[string]any{
			"id":             strings.TrimSpace(item.ID),
			"name":           strings.TrimSpace(item.Name),
			"category":       strings.TrimSpace(item.Category),
			"ownerModule":    strings.TrimSpace(item.OwnerModule),
			"description":    strings.TrimSpace(item.Description),
			"capabilityRefs": item.CapabilityRefs,
			"blueprintRefs":  item.BlueprintRefs,
			"inputSchema":    item.InputSchema,
			"outputSchema":   item.OutputSchema,
			"scopeRules":     item.ScopeRules,
			"enabled":        item.Enabled,
			"scopes":         item.Scopes,
			"source":         strings.TrimSpace(item.Source),
		})
	}
	return skills
}

func uniqueNonEmptyStrings(items []string) []string {
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

func sliceOfStringsAny(raw any) []string {
	switch values := raw.(type) {
	case []string:
		return uniqueNonEmptyStrings(values)
	case []any:
		out := make([]string, 0, len(values))
		for _, value := range values {
			item := strings.TrimSpace(fmt.Sprint(value))
			if item == "" {
				continue
			}
			out = append(out, item)
		}
		return out
	default:
		return []string{}
	}
}

func extractProviderRecordMaps(raw any) []map[string]any {
	switch values := raw.(type) {
	case []map[string]any:
		return values
	case []any:
		out := make([]map[string]any, 0, len(values))
		for _, current := range values {
			if record, ok := current.(map[string]any); ok {
				out = append(out, record)
			}
		}
		return out
	default:
		return nil
	}
}

func (s *Service) loginProvidersToMaps(items []domainsettings.LoginProviderSettings) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		storedSecret, err := s.encryptProviderSecret(item.ClientSecret)
		if err != nil {
			return nil, fmt.Errorf("encrypt login provider secret: %w", err)
		}
		out = append(out, map[string]any{
			"id":                  item.ID,
			"name":                item.Name,
			"type":                item.Type,
			"iconUrl":             item.IconURL,
			"enabled":             item.Enabled,
			"clientId":            item.ClientID,
			"clientSecret":        storedSecret,
			"agentId":             item.AgentID,
			"issuer":              item.Issuer,
			"authorizeUrl":        item.AuthorizeURL,
			"tokenUrl":            item.TokenURL,
			"userInfoUrl":         item.UserInfoURL,
			"profileUrl":          item.ProfileURL,
			"redirectUrl":         item.RedirectURL,
			"frontendRedirectUrl": item.FrontendRedirectURL,
			"scopes":              item.Scopes,
			"defaultRoles":        item.DefaultRoles,
			"allowedSyncRoles":    item.AllowedSyncRoles,
			"userMatchingMode":    item.UserMatchingMode,
			"userIdField":         item.UserIDField,
			"userNameField":       item.UserNameField,
			"emailField":          item.EmailField,
			"phoneField":          item.PhoneField,
			"avatarField":         item.AvatarField,
			"roleField":           item.RoleField,
			"organizationField":   item.OrganizationField,
			"syncRolesOnLogin":    item.SyncRolesOnLogin,
			"syncOrgsOnLogin":     item.SyncOrgsOnLogin,
			"roleSyncMode":        item.RoleSyncMode,
			"orgSyncMode":         item.OrgSyncMode,
			"metadataUrl":         item.MetadataURL,
			"metadataXml":         item.MetadataXML,
			"entityId":            item.EntityID,
			"certificate":         item.Certificate,
		})
	}
	return out, nil
}

func (s *Service) encryptProviderSecret(secret string) (string, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" || s.credentialKeys.Active().ID() == "" {
		return secret, nil
	}
	if secretcrypto.Encrypted(secret) {
		return secret, nil
	}
	return secretcrypto.EncryptStringWithKeyring(s.credentialKeys, secret)
}

func (s *Service) decryptProviderSecret(stored string) string {
	stored = strings.TrimSpace(stored)
	if stored == "" || !secretcrypto.Encrypted(stored) || s.credentialKeys.Active().ID() == "" {
		return stored
	}
	decrypted, err := secretcrypto.DecryptStringWithKeyring(s.credentialKeys, stored)
	if err != nil {
		return ""
	}
	return decrypted
}

func (s *Service) persistLoginProvidersSettings(ctx context.Context, updatedBy string, providers []domainsettings.LoginProviderSettings, defaultProviderID string, localPasswordEnabled bool) error {
	mapped, err := s.loginProvidersToMaps(providers)
	if err != nil {
		return err
	}
	value := map[string]any{
		"defaultProviderId":         strings.TrimSpace(defaultProviderID),
		"providers":                 mapped,
		"localPasswordLoginEnabled": localPasswordEnabled,
	}
	return s.store.Upsert(ctx, domainsettings.IdentityLoginProvidersSettingKey, "identity", value, updatedBy)
}

func (s *Service) persistAISettings(ctx context.Context, updatedBy string, workbenchModel domainsettings.AIWorkbenchModelSettings, skills []map[string]any) (domainsettings.AISettings, error) {
	workbenchModel = normalizeAIWorkbenchModel(workbenchModel)
	value := map[string]any{
		"workbenchModel": map[string]any{
			"defaultPublicModel": workbenchModel.DefaultPublicModel,
			"defaultRouteId":     workbenchModel.DefaultRouteID,
			"defaultEndpoint":    workbenchModel.DefaultEndpoint,
			"enabled":            workbenchModel.Enabled,
		},
		"skillsRegistry": skills,
	}
	if err := s.store.Upsert(ctx, domainsettings.AISettingsKey, "ai", value, updatedBy); err != nil {
		return domainsettings.AISettings{}, err
	}
	return s.aiSettings(ctx)
}

func normalizeLoginProvider(input domainsettings.LoginProviderSettings, index int) domainsettings.LoginProviderSettings {
	input.ID = strings.TrimSpace(input.ID)
	input.Name = strings.TrimSpace(input.Name)
	input.Type = normalizeLoginProviderType(input.Type)
	input.IconURL = strings.TrimSpace(input.IconURL)
	input.ClientID = strings.TrimSpace(input.ClientID)
	input.ClientSecret = strings.TrimSpace(input.ClientSecret)
	input.HasClientSecret = input.HasClientSecret || input.ClientSecret != ""
	input.AgentID = strings.TrimSpace(input.AgentID)
	input.Issuer = strings.TrimSpace(input.Issuer)
	input.AuthorizeURL = strings.TrimSpace(input.AuthorizeURL)
	input.TokenURL = strings.TrimSpace(input.TokenURL)
	input.UserInfoURL = strings.TrimSpace(input.UserInfoURL)
	input.ProfileURL = strings.TrimSpace(input.ProfileURL)
	input.RedirectURL = strings.TrimSpace(input.RedirectURL)
	input.FrontendRedirectURL = strings.TrimSpace(input.FrontendRedirectURL)
	input.MetadataURL = strings.TrimSpace(input.MetadataURL)
	input.HasMetadataXML = input.HasMetadataXML || strings.TrimSpace(input.MetadataXML) != ""
	input.EntityID = strings.TrimSpace(input.EntityID)
	input.Certificate = strings.TrimSpace(input.Certificate)
	input.UserIDField = strings.TrimSpace(input.UserIDField)
	input.UserNameField = strings.TrimSpace(input.UserNameField)
	input.EmailField = strings.TrimSpace(input.EmailField)
	input.PhoneField = strings.TrimSpace(input.PhoneField)
	input.AvatarField = strings.TrimSpace(input.AvatarField)
	input.RoleField = strings.TrimSpace(input.RoleField)
	input.OrganizationField = strings.TrimSpace(input.OrganizationField)
	input.RoleSyncMode = normalizeLoginSyncMode(input.RoleSyncMode)
	input.OrgSyncMode = normalizeLoginSyncMode(input.OrgSyncMode)
	input.UserMatchingMode = normalizeUserMatchingMode(input.UserMatchingMode)
	input.Scopes = uniqueNonEmptyStrings(input.Scopes)
	input.DefaultRoles = uniqueNonEmptyStrings(input.DefaultRoles)
	input.AllowedSyncRoles = uniqueNonEmptyStrings(input.AllowedSyncRoles)
	if input.ID == "" {
		input.ID = fmt.Sprintf("%s-%d", input.Type, index+1)
	}
	if input.Name == "" {
		input.Name = input.ID
	}
	if len(input.Scopes) == 0 && (input.Type == "oidc" || input.Type == "oauth2") {
		input.Scopes = defaultScopesForProviderType(input.Type)
	}
	if input.UserIDField == "" {
		input.UserIDField = defaultUserIDFieldForProviderType(input.Type)
	}
	if input.UserNameField == "" {
		input.UserNameField = defaultUserNameFieldForProviderType(input.Type)
	}
	if input.EmailField == "" {
		input.EmailField = defaultEmailFieldForProviderType(input.Type)
	}
	if input.Type == "oidc" && input.Issuer != "" {
		if input.AuthorizeURL == "" {
			input.AuthorizeURL = strings.TrimRight(input.Issuer, "/") + "/auth"
		}
	}
	return input
}

func normalizeLoginSyncMode(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "replace_external":
		return "replace_external"
	default:
		return "append"
	}
}

func normalizeLoginProviderType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "oidc":
		return "oidc"
	case "oauth2", "feishu", "dingtalk", "wecom":
		return strings.ToLower(strings.TrimSpace(value))
	case "saml", "smal":
		return "saml"
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

func normalizeUserMatchingMode(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case domainsettings.UserMatchingModeEmailVerifiedLink:
		return domainsettings.UserMatchingModeEmailVerifiedLink
	case "", domainsettings.UserMatchingModeIdentifierOnly:
		return domainsettings.UserMatchingModeIdentifierOnly
	default:
		return strings.ToLower(strings.TrimSpace(value))
	}
}

func (s *Service) validateLoginProvider(input domainsettings.LoginProviderSettings) error {
	if err := validateLoginProvider(input); err != nil {
		return err
	}
	if input.UserMatchingMode != "" &&
		input.UserMatchingMode != domainsettings.UserMatchingModeIdentifierOnly &&
		input.UserMatchingMode != domainsettings.UserMatchingModeEmailVerifiedLink {
		return fmt.Errorf("%w: userMatchingMode must be identifier_only or email_verified_link", apperrors.ErrInvalidArgument)
	}
	if input.FrontendRedirectURL != "" {
		accessURL := ""
		if s.accessURL != nil {
			accessURL = strings.TrimSpace(s.accessURL())
		}
		if !validFrontendRedirectURL(input.FrontendRedirectURL, accessURL) {
			return fmt.Errorf("%w: frontendRedirectUrl must be a local path or match the configured AccessURL origin", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func validFrontendRedirectURL(raw, accessURL string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f || r == '\\' {
			return false
		}
	}
	if strings.HasPrefix(trimmed, "/") {
		return !strings.HasPrefix(trimmed, "//")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	if accessURL == "" {
		// Allow loopback dev origins when AccessURL is not explicitly configured.
		host := strings.ToLower(parsed.Hostname())
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	}
	base, err := url.Parse(accessURL)
	if err != nil || base.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Scheme, base.Scheme) && strings.EqualFold(parsed.Host, base.Host)
}

func validateLoginProvider(input domainsettings.LoginProviderSettings) error {
	if input.ID == "" {
		return fmt.Errorf("%w: login provider id is required", apperrors.ErrInvalidArgument)
	}
	if input.Name == "" {
		return fmt.Errorf("%w: login provider name is required", apperrors.ErrInvalidArgument)
	}
	if !input.Enabled {
		return validateLoginProviderType(input.Type)
	}
	switch input.Type {
	case "oidc":
		return validateOIDCLoginProvider(input)
	case "oauth2", "feishu", "dingtalk", "wecom":
		return validateOAuth2LoginProvider(input)
	case "saml":
		return validateSAMLLoginProvider(input)
	default:
		return unsupportedLoginProviderType(input.Type)
	}
}

func validateLoginProviderType(providerType string) error {
	switch providerType {
	case "oidc", "oauth2", "feishu", "dingtalk", "wecom", "saml":
		return nil
	default:
		return unsupportedLoginProviderType(providerType)
	}
}

func validateOIDCLoginProvider(input domainsettings.LoginProviderSettings) error {
	switch {
	case input.Issuer == "":
		return fmt.Errorf("%w: oidc issuer is required", apperrors.ErrInvalidArgument)
	case input.ClientID == "":
		return fmt.Errorf("%w: oidc client id is required", apperrors.ErrInvalidArgument)
	case input.ClientSecret == "":
		return fmt.Errorf("%w: oidc client secret is required", apperrors.ErrInvalidArgument)
	case input.RedirectURL == "":
		return fmt.Errorf("%w: oidc redirect url is required", apperrors.ErrInvalidArgument)
	case input.FrontendRedirectURL == "":
		return fmt.Errorf("%w: oidc frontend redirect url is required", apperrors.ErrInvalidArgument)
	default:
		return nil
	}
}

func validateOAuth2LoginProvider(input domainsettings.LoginProviderSettings) error {
	switch {
	case input.AuthorizeURL == "":
		return fmt.Errorf("%w: login authorize url is required", apperrors.ErrInvalidArgument)
	case input.TokenURL == "":
		return fmt.Errorf("%w: login token url is required", apperrors.ErrInvalidArgument)
	case input.ClientID == "":
		return fmt.Errorf("%w: login client id is required", apperrors.ErrInvalidArgument)
	case input.ClientSecret == "":
		return fmt.Errorf("%w: login client secret is required", apperrors.ErrInvalidArgument)
	case input.RedirectURL == "":
		return fmt.Errorf("%w: login redirect url is required", apperrors.ErrInvalidArgument)
	case input.FrontendRedirectURL == "":
		return fmt.Errorf("%w: login frontend redirect url is required", apperrors.ErrInvalidArgument)
	default:
		return nil
	}
}

func validateSAMLLoginProvider(input domainsettings.LoginProviderSettings) error {
	switch {
	case input.MetadataURL == "" && input.MetadataXML == "":
		return fmt.Errorf("%w: pinned saml metadata is required", apperrors.ErrInvalidArgument)
	case input.EntityID == "":
		return fmt.Errorf("%w: saml service provider entity id is required", apperrors.ErrInvalidArgument)
	case input.RedirectURL == "":
		return fmt.Errorf("%w: saml acs url is required", apperrors.ErrInvalidArgument)
	case input.FrontendRedirectURL == "":
		return fmt.Errorf("%w: saml frontend redirect url is required", apperrors.ErrInvalidArgument)
	default:
		return nil
	}
}

func unsupportedLoginProviderType(providerType string) error {
	return fmt.Errorf("%w: unsupported login provider type %s", apperrors.ErrInvalidArgument, providerType)
}

func defaultScopesForProviderType(providerType string) []string {
	switch providerType {
	case "oidc":
		return []string{"openid", "profile", "email"}
	case "feishu":
		return []string{"contact:user.base:readonly"}
	case "dingtalk":
		return []string{"openid"}
	case "wecom":
		return []string{"snsapi_base"}
	default:
		return []string{}
	}
}

func defaultUserIDFieldForProviderType(providerType string) string {
	switch providerType {
	case "feishu":
		return "open_id"
	case "dingtalk":
		return "unionId"
	case "wecom":
		return "UserId"
	default:
		return "sub"
	}
}

func defaultUserNameFieldForProviderType(providerType string) string {
	switch providerType {
	case "feishu":
		return "name"
	case "dingtalk":
		return "nick"
	case "wecom":
		return "UserId"
	default:
		return "name"
	}
}

func defaultEmailFieldForProviderType(providerType string) string {
	switch providerType {
	case "feishu":
		return "enterprise_email"
	case "dingtalk":
		return "email"
	case "wecom":
		return "email"
	default:
		return "email"
	}
}

func (s *Service) brandingSettings(ctx context.Context) (domainsettings.BrandingSettings, error) {
	item := domainsettings.BrandingSettings{
		AppTitle:         "Soha",
		SidebarTitle:     "Soha",
		Slogan:           "让人手有限的团队，更轻松地管理、维护和保障业务运行。",
		LoginLogoURL:     "/logo.svg",
		ExpandedLogoURL:  "/logo.svg",
		CollapsedLogoURL: "/logo.svg",
		FaviconURL:       "/logo.svg",
	}
	if s.store == nil {
		return item, nil
	}
	raw, ok, err := s.store.Get(ctx, domainsettings.BrandingSettingKey)
	if err != nil || !ok {
		return item, err
	}
	if value, ok := raw["appTitle"].(string); ok && strings.TrimSpace(value) != "" {
		item.AppTitle = strings.TrimSpace(value)
	}
	if value, ok := raw["sidebarTitle"].(string); ok && strings.TrimSpace(value) != "" {
		item.SidebarTitle = strings.TrimSpace(value)
	}
	if value, ok := raw["slogan"].(string); ok && strings.TrimSpace(value) != "" {
		item.Slogan = strings.TrimSpace(value)
	}
	if value, ok := raw["loginLogoUrl"].(string); ok && strings.TrimSpace(value) != "" {
		item.LoginLogoURL = strings.TrimSpace(value)
	}
	if value, ok := raw["expandedLogoUrl"].(string); ok && strings.TrimSpace(value) != "" {
		item.ExpandedLogoURL = strings.TrimSpace(value)
	}
	if value, ok := raw["collapsedLogoUrl"].(string); ok && strings.TrimSpace(value) != "" {
		item.CollapsedLogoURL = strings.TrimSpace(value)
	}
	darkExpanded, _ := raw["darkExpandedLogoUrl"].(string)
	darkCollapsed, _ := raw["darkCollapsedLogoUrl"].(string)
	item.DarkExpandedLogoURL = strings.TrimSpace(darkExpanded)
	item.DarkCollapsedLogoURL = strings.TrimSpace(darkCollapsed)
	if value, ok := raw["faviconUrl"].(string); ok && strings.TrimSpace(value) != "" {
		item.FaviconURL = strings.TrimSpace(value)
	}
	return item, nil
}

func boolValue(value any) bool {
	current, ok := value.(bool)
	return ok && current
}

func settingStringValue(value any) string {
	current := strings.TrimSpace(fmt.Sprint(value))
	if current == "<nil>" {
		return ""
	}
	return current
}

func mapValue(value any) map[string]any {
	current, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return current
}

func intValue(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int32:
		return int(typed), true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	default:
		return 0, false
	}
}

func (s *Service) authorize(ctx context.Context, principal domainidentity.Principal, permissionKey string) error {
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permissionKey)
}

func (s *Service) authorizeAny(ctx context.Context, principal domainidentity.Principal, permissionKeys ...string) error {
	return appaccess.AuthorizeAnyRuntimePermission(ctx, s.permissions, principal, permissionKeys...)
}

func (s *Service) recordMutation(ctx context.Context, principal domainidentity.Principal, operationType, resourceKind, setting, result, summary string) {
	meta := requestctx.FromContext(ctx)
	if s.audit != nil {
		if err := s.audit.Record(ctx, domainaudit.Entry{
			ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams,
			ResourceKind: resourceKind, ResourceName: setting, Action: operationType, Result: result, Summary: summary,
			RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP,
			Metadata: map[string]any{"setting": setting, "source": meta.Source},
		}); err != nil {
			s.logRecordFailure(ctx, "audit", operationType, resourceKind, setting, err)
		}
	}
	if s.operations != nil {
		if err := s.operations.Record(ctx, operationentry.New(ctx, principal, operationType,
			map[string]any{"module": "settings", "resourceKind": resourceKind, "resourceName": setting},
			result, summary, map[string]any{"setting": setting},
		)); err != nil {
			s.logRecordFailure(ctx, "operation", operationType, resourceKind, setting, err)
		}
	}
}

func (s *Service) logRecordFailure(ctx context.Context, recorder, operationType, resourceKind, resourceName string, err error) {
	if s.logger != nil {
		s.logger.Warn("settings evidence record failed", append(requestctx.LoggerFields(requestctx.FromContext(ctx)),
			zap.String("recorder", recorder), zap.String("operation_type", operationType),
			zap.String("resource_kind", resourceKind), zap.String("resource_name", resourceName),
			zap.String("error", redaction.LogText(err.Error(), 2048)),
		)...)
	}
}
