package bootstrap

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"time"

	accessapp "github.com/opensoha/soha/internal/application/access"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"gorm.io/gorm"
)

const (
	alignmentPermissionsVersionKey = "bootstrap.alignment_permissions_version"
	alignmentPermissionsVersion    = "2026-12-04-v0.1.16-alignment"
	alignmentMenusVersionKey       = "bootstrap.alignment_menus_version"
	alignmentMenusVersion          = "2026-12-04-v0.1.16-alignment-b2"
)

// alignmentUpgradePermissionKeys enumerates active permissions added after
// bootstrapSeedVersion ("2026-09-22-oncall-settings-menu") so existing
// databases receive them additively without overwriting customized older grants.
var alignmentUpgradePermissionKeys = []string{
	accessapp.PermAIEnvironmentsUpdate,
	accessapp.PermSpaceMapLayoutsManage,
	accessapp.PermSpaceMapMachineRoomView,
	accessapp.PermNetworkAccessProxyConnectionsClose,
	accessapp.PermNetworkAccessProxyConnectionsView,
	accessapp.PermNetworkAccessProxyInstancesCreate,
	accessapp.PermNetworkAccessProxyInstancesUpdate,
	accessapp.PermNetworkAccessProxyInstancesView,
	accessapp.PermNetworkAccessNASBindingsView,
	accessapp.PermNetworkAccessNASBindingsCreate,
	accessapp.PermNetworkAccessNASBindingsUpdate,
	accessapp.PermDockerServicesFiles,
	accessapp.PermAccessUsersInheritHeyaAssets,
	accessapp.PermSettingsBackupView,
	accessapp.PermSettingsBackupManage,
	accessapp.PermAppHostingAdminManage,
	accessapp.PermAppHostingAdminView,
	accessapp.PermAppHostingAppsPublish,
	accessapp.PermAppHostingAppsView,
	accessapp.PermDockerDLPPolicyView,
	accessapp.PermDockerDLPPolicyUpdate,
	accessapp.PermDockerDLPPolicyPublish,
	accessapp.PermDockerDLPEventsView,
	accessapp.PermDockerDLPAppealsReview,
	accessapp.PermNetworkDLPLinkageManage,
	"network_access.content_destinations.publish",
	"network_access.content_destinations.update",
	"network_access.content_destinations.view",
	"network_access.content_transfer_appeals.review",
	"network_access.content_transfer_events.view",
	"network_access.content_transfers.create",
	"network_access.content_transfers.delete",
	"network_access.content_transfers.download",
	"network_access.content_transfers.view",
	"network_access.endpoint_controls.publish",
	"network_access.endpoint_controls.update",
	"network_access.endpoint_controls.view",
	"network_access.endpoint_devices.update",
	"network_access.endpoint_devices.view",
	"network_access.endpoint_response_events.maintenance",
	"network_access.endpoint_response_events.restore",
	"network_access.endpoint_response_events.view",
	"network_access.endpoint_response_policies.create",
	"network_access.endpoint_response_policies.delete",
	"network_access.endpoint_response_policies.preview",
	"network_access.endpoint_response_policies.publish",
	"network_access.endpoint_response_policies.update",
	"network_access.endpoint_response_policies.view",
	"network_access.vpn_dashboard.view",
	"network_access.vpn_profiles.create",
	"network_access.vpn_profiles.delete",
	"network_access.vpn_profiles.publish",
	"network_access.vpn_profiles.update",
	"network_access.vpn_profiles.view",
	"network_access.vpn_selection_policies.create",
	"network_access.vpn_selection_policies.delete",
	"network_access.vpn_selection_policies.preview",
	"network_access.vpn_selection_policies.publish",
	"network_access.vpn_selection_policies.update",
	"network_access.vpn_selection_policies.view",
	"network_access.vpn_sessions.release",
	"network_access.vpn_sessions.revoke",
	"network_access.vpn_sessions.view",
}

var alignmentUpgradeMenuIDs = []string{
	"settings-backup",
	"identity-app-hosting",
	"network-access-endpoint-onboarding",
	"network-access-endpoint-response",
	"network-access-content-transfers",
	"network-access-proxy-instances",
}

func upgradeAlignmentSeeds(ctx context.Context, db *gorm.DB, modules cfgpkg.ModulesConfig) error {
	if err := upgradeAlignmentRolePermissions(ctx, db); err != nil {
		return err
	}
	return upgradeAlignmentMenus(ctx, db, modules)
}

func alignmentRolePermissionAdditions() (map[string][]string, error) {
	roleNames := make([]string, 0, len(accessapp.RoleMatrix()))
	for roleName := range accessapp.RoleMatrix() {
		roleNames = append(roleNames, roleName)
	}
	sort.Strings(roleNames)

	additions := make(map[string][]string, len(roleNames))
	for _, roleName := range roleNames {
		canonical, err := accessapp.CanonicalAssignablePermissionKeys(accessapp.DefaultPermissionKeysForRole(roleName))
		if err != nil {
			return nil, err
		}
		var missing []string
		for _, key := range alignmentUpgradePermissionKeys {
			if slices.Contains(canonical, key) && !slices.Contains(missing, key) {
				missing = append(missing, key)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			additions[roleName] = missing
		}
	}
	return additions, nil
}

func upgradeAlignmentRolePermissions(ctx context.Context, db *gorm.DB) error {
	version, err := readSeedVersion(ctx, db, alignmentPermissionsVersionKey)
	if err != nil || version == alignmentPermissionsVersion {
		return err
	}
	additions, err := alignmentRolePermissionAdditions()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	roleNames := make([]string, 0, len(additions))
	for roleName := range additions {
		roleNames = append(roleNames, roleName)
	}
	sort.Strings(roleNames)
	for _, roleName := range roleNames {
		payload, err := json.Marshal(additions[roleName])
		if err != nil {
			return err
		}
		if err := db.WithContext(ctx).Exec(`
			UPDATE roles SET permission_keys = (
				SELECT jsonb_agg(DISTINCT permission ORDER BY permission)
				FROM jsonb_array_elements_text(COALESCE(roles.permission_keys::jsonb, '[]'::jsonb) || ?::jsonb) AS added(permission)
			), updated_at = ?
			WHERE id = ? AND scope = 'system'
		`, string(payload), now, roleName).Error; err != nil {
			return err
		}
	}
	return writeSeedVersion(ctx, db, alignmentPermissionsVersionKey, alignmentPermissionsVersion)
}

func upgradeAlignmentMenus(ctx context.Context, db *gorm.DB, modules cfgpkg.ModulesConfig) error {
	version, err := readSeedVersion(ctx, db, alignmentMenusVersionKey)
	if err != nil || version == alignmentMenusVersion {
		return err
	}
	now := time.Now().UTC()
	seedsByID := make(map[string]menuSeed, len(builtinMenuSeeds))
	for _, item := range defaultMenuSeeds() {
		seedsByID[item.ID] = item
	}
	for _, id := range alignmentUpgradeMenuIDs {
		item, ok := seedsByID[id]
		if !ok {
			continue
		}
		if !modules.Security.Enabled && isSecurityMenuSeed(item) {
			continue
		}
		if err := insertAlignmentMenuIfMissing(ctx, db, item, now); err != nil {
			return err
		}
	}
	if err := syncAlignmentMenuMetadata(ctx, db, now); err != nil {
		return err
	}
	if err := syncPlatformMenuSeedUpgrades(ctx, db, now); err != nil {
		return err
	}
	return writeSeedVersion(ctx, db, alignmentMenusVersionKey, alignmentMenusVersion)
}

func insertAlignmentMenuIfMissing(ctx context.Context, db *gorm.DB, item menuSeed, now time.Time) error {
	if item.ParentID == "" {
		return db.WithContext(ctx).Exec(`
			INSERT INTO menus (id, parent_id, path, label_zh, label_en, icon_key, section, sort_order, enabled, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING
		`, item.ID, item.ParentID, item.Path, item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, item.Enabled, now, now).Error
	}
	return db.WithContext(ctx).Exec(`
		INSERT INTO menus (id, parent_id, path, label_zh, label_en, icon_key, section, sort_order, enabled, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM menus WHERE id = ?
		ON CONFLICT DO NOTHING
	`, item.ID, item.ParentID, item.Path, item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, item.Enabled, now, now, item.ParentID).Error
}

func syncAlignmentMenuMetadata(ctx context.Context, db *gorm.DB, now time.Time) error {
	if err := db.WithContext(ctx).Exec(`
		UPDATE menus
		SET label_zh = '活动连接', label_en = 'Active Connections', icon_key = 'link', updated_at = ?
		WHERE id = 'network-access-proxy-connections'
			AND path = '/network-access/proxy-connections'
			AND label_zh = '用户连接'
			AND icon_key = 'users'
	`, now).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`
		UPDATE menus
		SET sort_order = 10, updated_at = ?
		WHERE id = 'network-topology'
			AND path = '/network/topology'
			AND sort_order = 40
	`, now).Error; err != nil {
		return err
	}
	return db.WithContext(ctx).Exec(`
		UPDATE menus
		SET enabled = false, updated_at = ?
		WHERE id IN ('delivery-onboarding', 'delivery-manifest-library')
			AND enabled = true
	`, now).Error
}
