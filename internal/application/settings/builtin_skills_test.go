package settings

import (
	"context"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	skillscatalog "github.com/opensoha/soha/skills"
)

func TestParseOfficialSkillsIndexLoadsEmbeddedCatalog(t *testing.T) {
	items, err := ParseOfficialSkillsIndex(skillscatalog.IndexJSON)
	if err != nil {
		t.Fatalf("ParseOfficialSkillsIndex failed: %v", err)
	}
	if len(items) < 20 {
		t.Fatalf("expected embedded official skills index, got %d items", len(items))
	}
	foundK8sSRE := false
	for _, item := range items {
		if item.ID == "k8s-sre" {
			foundK8sSRE = true
			if !item.Enabled || item.Source != "builtin" || item.Category != "platform" {
				t.Fatalf("unexpected k8s-sre skill metadata: %#v", item)
			}
			if len(item.CapabilityRefs) == 0 || len(item.Scopes) == 0 {
				t.Fatalf("expected capabilityRefs and scopes for k8s-sre, got %#v", item)
			}
		}
	}
	if !foundK8sSRE {
		t.Fatalf("expected k8s-sre in official skills index")
	}
}

func TestSkillsRegistryMergesBuiltinPluginAndPersistedOverrides(t *testing.T) {
	store := &captureSettingsStore{}
	permissions := appaccess.NewPermissionResolver(fixedSettingsPermissionReader{
		"skills-editor": {
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "view"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "update"),
		},
	})
	service := New(store, permissions, nil, nil)
	service.SetDefaultSkillsProvider(func(context.Context) []domainsettings.AISkillSettings {
		return []domainsettings.AISkillSettings{
			{ID: "k8s-sre", Name: "K8s SRE", Category: "platform", Enabled: true, Source: "builtin"},
			{ID: "delivery-developer", Name: "Delivery Developer", Category: "delivery", Enabled: true, Source: "builtin"},
		}
	})
	service.SetPluginSkillsProvider(func(context.Context) []domainsettings.AISkillSettings {
		return []domainsettings.AISkillSettings{
			{ID: "plugin-pack-1", Name: "Example Skill Pack", Category: "plugin", Enabled: true, Source: "plugin"},
		}
	})

	principal := domainidentity.Principal{UserID: "skills-editor-1", Roles: []string{"skills-editor"}}
	initial, err := service.GetAISkillsRegistry(context.Background(), principal)
	if err != nil {
		t.Fatalf("GetAISkillsRegistry initial failed: %v", err)
	}
	if len(initial) != 3 {
		t.Fatalf("expected 3 merged skills, got %d (%#v)", len(initial), initial)
	}
	if initial[0].Source != "builtin" || !initial[0].Enabled || initial[2].Source != "plugin" {
		t.Fatalf("unexpected initial merged skills: %#v", initial)
	}

	// Disable one built-in skill and add one custom skill; plugin skill should not be persisted in DB.
	nextPayload := append([]domainsettings.AISkillSettings(nil), initial...)
	nextPayload[0].Enabled = false
	nextPayload = append(nextPayload, domainsettings.AISkillSettings{
		ID:       "team-custom",
		Name:     "Team Runbook",
		Category: "platform",
		Enabled:  true,
		Source:   "custom",
	})

	updated, err := service.UpdateAISkillsRegistry(context.Background(), principal, nextPayload)
	if err != nil {
		t.Fatalf("UpdateAISkillsRegistry failed: %v", err)
	}
	if len(updated.SkillsRegistry) != 4 {
		t.Fatalf("expected 4 merged skills after update, got %d (%#v)", len(updated.SkillsRegistry), updated.SkillsRegistry)
	}
	if updated.SkillsRegistry[0].ID != "k8s-sre" || updated.SkillsRegistry[0].Enabled {
		t.Fatalf("expected k8s-sre disabled override, got %#v", updated.SkillsRegistry[0])
	}
	if updated.SkillsRegistry[1].ID != "delivery-developer" || !updated.SkillsRegistry[1].Enabled {
		t.Fatalf("expected delivery-developer still enabled, got %#v", updated.SkillsRegistry[1])
	}
	if updated.SkillsRegistry[2].ID != "team-custom" || updated.SkillsRegistry[2].Source != "custom" {
		t.Fatalf("expected custom skill preserved, got %#v", updated.SkillsRegistry[2])
	}
	if updated.SkillsRegistry[3].ID != "plugin-pack-1" || updated.SkillsRegistry[3].Source != "plugin" {
		t.Fatalf("expected plugin skill appended live, got %#v", updated.SkillsRegistry[3])
	}

	// Verify DB only persisted the disabled builtin override and the custom skill (not enabled default or plugin).
	stored, err := service.storedAISettings(context.Background())
	if err != nil {
		t.Fatalf("storedAISettings failed: %v", err)
	}
	if len(stored.SkillsRegistry) != 2 {
		t.Fatalf("expected only 2 persisted overrides/custom skills in DB, got %d (%#v)", len(stored.SkillsRegistry), stored.SkillsRegistry)
	}
}

func TestParseOfficialSkillsIndexRejectsCorruptedJSON(t *testing.T) {
	if _, err := ParseOfficialSkillsIndex([]byte(`{"skills": [`)); err == nil {
		t.Fatalf("expected error for corrupted skills index JSON")
	}
}

func TestSkillsRegistryPreservesLegacySameIDCustomSkill(t *testing.T) {
	store := &captureSettingsStore{}
	permissions := appaccess.NewPermissionResolver(fixedSettingsPermissionReader{
		"skills-editor": {
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "view"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "update"),
		},
	})
	service := New(store, permissions, nil, nil)
	principal := domainidentity.Principal{UserID: "skills-editor-1", Roles: []string{"skills-editor"}}
	// Save legacy pre-source custom skill colliding with builtin ID k8s-sre before default provider is attached.
	if _, err := service.UpdateAISkillsRegistry(context.Background(), principal, []domainsettings.AISkillSettings{
		{
			ID:             "k8s-sre",
			Name:           "Team Custom K8s SRE",
			Category:       "platform",
			Description:    "Custom runbook",
			CapabilityRefs: []string{"k8s.pods.list"},
			Scopes:         []string{"cluster"},
			Enabled:        true,
		},
	}); err != nil {
		t.Fatalf("seed legacy custom skill failed: %v", err)
	}

	service.SetDefaultSkillsProvider(func(context.Context) []domainsettings.AISkillSettings {
		return []domainsettings.AISkillSettings{
			{
				ID:             "k8s-sre",
				Name:           "K8s SRE",
				Category:       "platform",
				Description:    "Official builtin",
				CapabilityRefs: []string{"k8s.pods.list", "k8s.events.list"},
				Scopes:         []string{"cluster", "namespace"},
				Enabled:        true,
				Source:         "builtin",
			},
		}
	})

	merged, err := service.GetAISkillsRegistry(context.Background(), principal)
	if err != nil {
		t.Fatalf("GetAISkillsRegistry failed: %v", err)
	}
	if len(merged) != 1 || merged[0].Source != "custom" || merged[0].Name != "Team Custom K8s SRE" {
		t.Fatalf("expected legacy same-ID custom skill to be preserved, got %#v", merged)
	}
	// Saving again must keep the custom skill persisted instead of dropping it as an unmodified builtin.
	if _, err := service.UpdateAISkillsRegistry(context.Background(), principal, merged); err != nil {
		t.Fatalf("UpdateAISkillsRegistry re-save failed: %v", err)
	}
	stored, err := service.storedAISettings(context.Background())
	if err != nil {
		t.Fatalf("storedAISettings failed: %v", err)
	}
	if len(stored.SkillsRegistry) != 1 || stored.SkillsRegistry[0].Source != "custom" || stored.SkillsRegistry[0].Name != "Team Custom K8s SRE" {
		t.Fatalf("expected custom skill to stay persisted after save, got %#v", stored.SkillsRegistry)
	}
}
