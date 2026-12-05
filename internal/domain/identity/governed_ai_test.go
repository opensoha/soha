package identity

import "testing"

func TestNormalizeCredentialAccessBinding(t *testing.T) {
	mode, binding, err := NormalizeCredentialAccessBinding("", nil)
	if err != nil || mode != CredentialAccessModeStandard || binding != nil {
		t.Fatalf("empty input = (%q, %+v, %v), want standard", mode, binding, err)
	}
	mode, binding, err = NormalizeCredentialAccessBinding(CredentialAccessModeStandard, nil)
	if err != nil || mode != CredentialAccessModeStandard || binding != nil {
		t.Fatalf("standard input = (%q, %+v, %v), want standard", mode, binding, err)
	}
	mode, binding, err = NormalizeCredentialAccessBinding("", &GovernedAIBinding{AIClientID: "codex", SkillID: "k8s-sre"})
	if err != nil || mode != CredentialAccessModeGatewayOnly || binding == nil || binding.Mode != CredentialAccessModeGatewayOnly || binding.AIClientID != "codex" || binding.SkillID != "k8s-sre" {
		t.Fatalf("inferred gateway_only = (%q, %+v, %v)", mode, binding, err)
	}
	for _, entry := range []struct {
		mode    string
		binding *GovernedAIBinding
	}{
		{CredentialAccessModeStandard, &GovernedAIBinding{Mode: CredentialAccessModeGatewayOnly, AIClientID: "codex", SkillID: "k8s-sre"}},
		{CredentialAccessModeGatewayOnly, nil},
		{CredentialAccessModeGatewayOnly, &GovernedAIBinding{Mode: "native_rest", AIClientID: "codex", SkillID: "k8s-sre"}},
		{CredentialAccessModeGatewayOnly, &GovernedAIBinding{Mode: CredentialAccessModeGatewayOnly, AIClientID: "codex", SkillID: ""}},
		{CredentialAccessModeGatewayOnly, &GovernedAIBinding{Mode: CredentialAccessModeGatewayOnly, AIClientID: "../bad", SkillID: "k8s-sre"}},
		{"unknown", nil},
	} {
		if _, _, err := NormalizeCredentialAccessBinding(entry.mode, entry.binding); err == nil {
			t.Fatalf("invalid binding accepted: mode=%q binding=%+v", entry.mode, entry.binding)
		}
	}
}

func TestStoredCredentialAccessBindingAndColumns(t *testing.T) {
	mode, clientID, skillID, err := CredentialAccessColumns(CredentialAccessModeGatewayOnly, &GovernedAIBinding{AIClientID: "codex", SkillID: "k8s-sre"})
	if err != nil || mode != CredentialAccessModeGatewayOnly || clientID != "codex" || skillID != "k8s-sre" {
		t.Fatalf("CredentialAccessColumns = (%q, %q, %q, %v)", mode, clientID, skillID, err)
	}
	restoredMode, restored, err := StoredCredentialAccessBinding(mode, clientID, skillID)
	if err != nil || restoredMode != CredentialAccessModeGatewayOnly || restored == nil || restored.AIClientID != "codex" || restored.SkillID != "k8s-sre" {
		t.Fatalf("StoredCredentialAccessBinding = (%q, %+v, %v)", restoredMode, restored, err)
	}
	for _, bad := range [][3]string{
		{"", "codex", "k8s-sre"},
		{CredentialAccessModeStandard, "codex", ""},
		{CredentialAccessModeStandard, "", "k8s-sre"},
		{CredentialAccessModeGatewayOnly, "codex", ""},
		{CredentialAccessModeGatewayOnly, "", "k8s-sre"},
		{"invalid", "", ""},
	} {
		if _, _, err := StoredCredentialAccessBinding(bad[0], bad[1], bad[2]); err == nil {
			t.Fatalf("malformed stored columns accepted: %v", bad)
		}
	}
}
