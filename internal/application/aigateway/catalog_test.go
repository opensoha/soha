package aigateway

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestDefaultSkillCatalogMatchesIndex(t *testing.T) {
	raw, err := os.ReadFile("../../../skills/skills/index.json")
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		Skills []struct {
			ID             string   `json:"id"`
			CapabilityRefs []string `json:"capabilityRefs"`
		} `json:"skills"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	indexed := make(map[string][]string, len(index.Skills))
	for _, skill := range index.Skills {
		if _, exists := indexed[skill.ID]; exists {
			t.Fatalf("skill index repeats ID %q", skill.ID)
		}
		indexed[skill.ID] = skill.CapabilityRefs
	}
	for _, skill := range defaultSkills() {
		refs, exists := indexed[skill.ID]
		if !exists {
			t.Errorf("catalog skill %q is missing from the index or declared more than once", skill.ID)
			continue
		}
		delete(indexed, skill.ID)
		want, got := slices.Clone(refs), slices.Clone(skill.CapabilityRefs)
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(want, got) {
			t.Errorf("skill %q refs = %v, want %v", skill.ID, got, want)
		}
	}
	for id := range indexed {
		t.Errorf("indexed skill %q is missing from the default catalog", id)
	}
}
