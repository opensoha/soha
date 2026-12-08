package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	domainsettings "github.com/opensoha/soha/internal/domain/settings"
)

type SkillsCatalogProvider func(context.Context) []domainsettings.AISkillSettings

type officialSkillsIndexFile struct {
	Skills []officialSkillIndexEntry `json:"skills"`
}

type officialSkillIndexEntry struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Category       string   `json:"category"`
	Description    string   `json:"description"`
	CapabilityRefs []string `json:"capabilityRefs"`
	RequiredScopes []string `json:"requiredScopes"`
}

// ParseOfficialSkillsIndex decodes skills/skills/index.json into default built-in skills.
func ParseOfficialSkillsIndex(raw []byte) ([]domainsettings.AISkillSettings, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var payload officialSkillsIndexFile
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("parse official skills index: %w", err)
	}
	out := make([]domainsettings.AISkillSettings, 0, len(payload.Skills))
	seen := make(map[string]struct{}, len(payload.Skills))
	for _, entry := range payload.Skills {
		id := strings.TrimSpace(entry.ID)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		name := strings.TrimSpace(entry.Name)
		if name == "" {
			name = id
		}
		out = append(out, domainsettings.AISkillSettings{
			ID:             id,
			Name:           name,
			Category:       strings.TrimSpace(entry.Category),
			OwnerModule:    "official-skills",
			Description:    strings.TrimSpace(entry.Description),
			CapabilityRefs: uniqueNonEmptyStrings(entry.CapabilityRefs),
			Scopes:         uniqueNonEmptyStrings(entry.RequiredScopes),
			Enabled:        true,
			Source:         "builtin",
		})
	}
	return out, nil
}

func (s *Service) SetDefaultSkillsProvider(provider SkillsCatalogProvider) {
	s.defaultSkills = provider
}

func (s *Service) SetPluginSkillsProvider(provider SkillsCatalogProvider) {
	s.pluginSkills = provider
}

func (s *Service) mergeSkillsRegistry(ctx context.Context, persisted []domainsettings.AISkillSettings) []domainsettings.AISkillSettings {
	builtins := s.defaultSkillDefinitions(ctx)
	pluginSkills := s.pluginSkillDefinitions(ctx)
	if len(builtins) == 0 && len(pluginSkills) == 0 {
		return persisted
	}

	persistedByID := make(map[string]domainsettings.AISkillSettings, len(persisted))
	persistedOrder := make([]string, 0, len(persisted))
	for _, item := range persisted {
		id := strings.TrimSpace(item.ID)
		if id == "" || strings.EqualFold(strings.TrimSpace(item.Source), "plugin") {
			continue
		}
		if _, exists := persistedByID[id]; !exists {
			persistedOrder = append(persistedOrder, id)
		}
		persistedByID[id] = item
	}

	merged := make([]domainsettings.AISkillSettings, 0, len(builtins)+len(persisted)+len(pluginSkills))
	usedIDs := make(map[string]struct{}, len(builtins)+len(persisted)+len(pluginSkills))

	for _, builtin := range builtins {
		id, entry := mergeBuiltinSkill(builtin, persistedByID)
		if id == "" {
			continue
		}
		merged = append(merged, entry)
		usedIDs[id] = struct{}{}
	}

	for _, id := range persistedOrder {
		if _, exists := usedIDs[id]; exists {
			continue
		}
		custom := persistedByID[id]
		if strings.EqualFold(strings.TrimSpace(custom.Source), "builtin") {
			continue
		}
		custom.Source = "custom"
		merged = append(merged, custom)
		usedIDs[id] = struct{}{}
	}

	for _, pluginSkill := range pluginSkills {
		id := strings.TrimSpace(pluginSkill.ID)
		if id == "" {
			continue
		}
		if _, exists := usedIDs[id]; exists {
			continue
		}
		entry := pluginSkill
		entry.ID = id
		entry.Source = "plugin"
		entry.Enabled = true
		merged = append(merged, entry)
		usedIDs[id] = struct{}{}
	}

	return merged
}

func (s *Service) filterSkillsForPersistence(ctx context.Context, items []domainsettings.AISkillSettings) []domainsettings.AISkillSettings {
	if s.defaultSkills == nil && s.pluginSkills == nil {
		return items
	}
	builtinsByID := make(map[string]domainsettings.AISkillSettings)
	for _, item := range s.defaultSkillDefinitions(ctx) {
		if id := strings.TrimSpace(item.ID); id != "" {
			builtinsByID[id] = item
		}
	}
	out := make([]domainsettings.AISkillSettings, 0, len(items))
	for _, item := range items {
		id := strings.TrimSpace(item.ID)
		if id == "" || strings.EqualFold(strings.TrimSpace(item.Source), "plugin") {
			continue
		}
		builtin, isBuiltin := builtinsByID[id]
		if isPreservedCustomSkill(item, builtin, isBuiltin) {
			item.Source = "custom"
		} else if isBuiltin {
			item.Source = "builtin"
			if !hasBuiltinOverrides(item) {
				continue
			}
		} else {
			item.Source = "custom"
		}
		out = append(out, item)
	}
	return out
}

func (s *Service) defaultSkillDefinitions(ctx context.Context) []domainsettings.AISkillSettings {
	if s.defaultSkills == nil {
		return nil
	}
	return s.defaultSkills(ctx)
}

func (s *Service) pluginSkillDefinitions(ctx context.Context) []domainsettings.AISkillSettings {
	if s.pluginSkills == nil {
		return nil
	}
	return s.pluginSkills(ctx)
}

func mergeBuiltinSkill(builtin domainsettings.AISkillSettings, persistedByID map[string]domainsettings.AISkillSettings) (string, domainsettings.AISkillSettings) {
	id := strings.TrimSpace(builtin.ID)
	if id == "" {
		return "", domainsettings.AISkillSettings{}
	}
	override, exists := persistedByID[id]
	if exists && isPreservedCustomSkill(override, builtin, true) {
		override.ID = id
		override.Source = "custom"
		return id, override
	}
	entry := builtin
	entry.ID = id
	entry.Source = "builtin"
	if !exists {
		return id, entry
	}
	entry.Enabled = override.Enabled
	if len(override.BlueprintRefs) > 0 {
		entry.BlueprintRefs = override.BlueprintRefs
	}
	if len(override.ScopeRules) > 0 {
		entry.ScopeRules = override.ScopeRules
	}
	if len(override.InputSchema) > 0 {
		entry.InputSchema = override.InputSchema
	}
	if len(override.OutputSchema) > 0 {
		entry.OutputSchema = override.OutputSchema
	}
	return id, entry
}

func isPreservedCustomSkill(item, builtin domainsettings.AISkillSettings, hasBuiltin bool) bool {
	source := strings.TrimSpace(item.Source)
	if strings.EqualFold(source, "custom") {
		return true
	}
	return hasBuiltin && source == "" && skillDefiningFieldsDiffer(item, builtin)
}

func skillDefiningFieldsDiffer(left, right domainsettings.AISkillSettings) bool {
	return strings.TrimSpace(left.Name) != strings.TrimSpace(right.Name) ||
		strings.TrimSpace(left.Description) != strings.TrimSpace(right.Description) ||
		!trimmedStringsEqual(left.CapabilityRefs, right.CapabilityRefs) ||
		!trimmedStringsEqual(left.Scopes, right.Scopes)
}

func trimmedStringsEqual(left, right []string) bool {
	left = slices.Clone(left)
	right = slices.Clone(right)
	for index := range left {
		left[index] = strings.TrimSpace(left[index])
	}
	for index := range right {
		right[index] = strings.TrimSpace(right[index])
	}
	return slices.Equal(left, right)
}

func hasBuiltinOverrides(item domainsettings.AISkillSettings) bool {
	return !item.Enabled ||
		len(item.BlueprintRefs) > 0 ||
		len(item.ScopeRules) > 0 ||
		len(item.InputSchema) > 0 ||
		len(item.OutputSchema) > 0
}

func optionalString(value any) string {
	if value == nil {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}
