package catalog

import (
	"slices"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func TestParseDeliveryRecipeVersions(t *testing.T) {
	for _, test := range []struct {
		name    string
		version int
		stages  []string
		valid   bool
	}{
		{"v1 complete", 1, []string{"build", "plan", "deploy", "health"}, true},
		{"v1 partial", 1, []string{"build", "deploy"}, false},
		{"v2 fast", 2, []string{"build", "deploy"}, true},
		{"v2 publish", 2, []string{"build", "preflight", "test_plan", "manual_approval", "publish", "health", "notify", "rollback"}, true},
		{"v2 empty", 2, []string{}, false},
		{"v2 duplicates", 2, []string{"deploy", "deploy"}, false},
		{"v2 stage aliases", 2, []string{"plan", "preflight"}, false},
		{"v2 wrong order", 2, []string{"deploy", "manual_approval"}, false},
		{"v2 unknown", 2, []string{"run"}, false},
		{"unknown version", 3, []string{"build"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition := BuiltinDeliveryRecipes()[0].Definition
			definition["schemaVersion"], definition["stages"] = test.version, test.stages
			recipe, err := ParseDeliveryRecipe(definition)
			if (err == nil) != test.valid || test.valid && !slices.Equal(recipe.Stages, test.stages) {
				t.Fatalf("stages = %v, error = %v", recipe.Stages, err)
			}
		})
	}
}

func TestEffectiveFloorPolicyKeepsPlatformMinimum(t *testing.T) {
	platform := &sohaapi.DeliveryFloorPolicy{RequirePreflight: true, RequiredTestPlanIDs: []string{" platform ", "common", ""}}
	channel := &sohaapi.DeliveryFloorPolicy{RequireSignedBundle: true, RequiredTestPlanIDs: []string{"channel", "\tcommon", " "}}
	env := Environment{IsProduction: true, FloorPolicy: platform}
	binding := ApplicationEnvironment{ReleasePolicy: ReleasePolicy{FloorPolicy: channel}}
	got := EffectiveFloorPolicy(env, binding)
	if !got.RequireApproval || !got.RequirePreflight || !got.RequireSignedBundle || !slices.Equal(got.RequiredTestPlanIDs, []string{"channel", "common", "platform"}) {
		t.Fatalf("effective floor = %+v", got)
	}
	if !slices.Equal(platform.RequiredTestPlanIDs, []string{" platform ", "common", ""}) || !slices.Equal(channel.RequiredTestPlanIDs, []string{"channel", "\tcommon", " "}) {
		t.Fatal("merging changed the configured policies")
	}
}
