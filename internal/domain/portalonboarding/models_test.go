package portalonboarding

import "testing"

func TestCanonicalStepDefinitionsAreOrderedAndUnique(t *testing.T) {
	definitions := CanonicalStepDefinitions()
	if len(definitions) != 5 {
		t.Fatalf("len(definitions) = %d, want 5", len(definitions))
	}
	want := []StepKey{
		StepAccountMFA,
		StepDesktopClient,
		StepLaunchFirstApp,
		StepMeetHeya,
		StepWorkspaceHosting,
	}
	seen := make(map[StepKey]bool, len(definitions))
	for index, definition := range definitions {
		if definition.Key != want[index] {
			t.Fatalf("definition[%d].Key = %q, want %q", index, definition.Key, want[index])
		}
		if seen[definition.Key] {
			t.Fatalf("duplicate step key %q", definition.Key)
		}
		seen[definition.Key] = true
		if definition.Title == "" || definition.ActionPath == "" || definition.ActionLabel == "" {
			t.Fatalf("definition %q is incomplete: %#v", definition.Key, definition)
		}
	}
}

func TestOnlyMFAIsSystemVerifiedAndNotManualEligible(t *testing.T) {
	for _, definition := range CanonicalStepDefinitions() {
		if definition.Key == StepAccountMFA {
			if definition.Key.ManualEligible() {
				t.Fatal("account_mfa must not be manually markable")
			}
			continue
		}
		if !definition.Key.ManualEligible() {
			t.Fatalf("%q should be manually markable", definition.Key)
		}
	}
	if StepKey("unknown").ManualEligible() {
		t.Fatal("unknown step should not be manually markable")
	}
}
