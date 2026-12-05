package identity

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	CredentialAccessModeStandard    = "standard"
	CredentialAccessModeGatewayOnly = "gateway_only"
)

// GovernedAIBinding is loaded from typed credential columns, never request headers.
type GovernedAIBinding struct {
	Mode       string `json:"mode"`
	AIClientID string `json:"aiClientId"`
	SkillID    string `json:"skillId"`
}

var governedAIIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func NormalizeCredentialAccessBinding(accessMode string, binding *GovernedAIBinding) (string, *GovernedAIBinding, error) {
	mode := strings.TrimSpace(accessMode)
	if mode == "" {
		if binding != nil {
			mode = CredentialAccessModeGatewayOnly
		} else {
			mode = CredentialAccessModeStandard
		}
	}
	switch mode {
	case CredentialAccessModeStandard:
		if binding != nil {
			return "", nil, fmt.Errorf("standard credentials must not specify governedAI binding")
		}
		return CredentialAccessModeStandard, nil, nil
	case CredentialAccessModeGatewayOnly:
		if binding == nil {
			return "", nil, fmt.Errorf("gateway_only credentials require governedAI binding")
		}
		clean := GovernedAIBinding{
			Mode:       strings.TrimSpace(binding.Mode),
			AIClientID: strings.TrimSpace(binding.AIClientID),
			SkillID:    strings.TrimSpace(binding.SkillID),
		}
		if clean.Mode == "" {
			clean.Mode = CredentialAccessModeGatewayOnly
		}
		if clean.Mode != CredentialAccessModeGatewayOnly || !governedAIIdentifier.MatchString(clean.AIClientID) || !governedAIIdentifier.MatchString(clean.SkillID) {
			return "", nil, fmt.Errorf("invalid governed AI credential binding")
		}
		return CredentialAccessModeGatewayOnly, &clean, nil
	default:
		return "", nil, fmt.Errorf("invalid credential accessMode %q", mode)
	}
}

func StoredCredentialAccessBinding(accessMode, aiClientID, skillID string) (string, *GovernedAIBinding, error) {
	mode := strings.TrimSpace(accessMode)
	clientID := strings.TrimSpace(aiClientID)
	skill := strings.TrimSpace(skillID)
	if mode == "" {
		if clientID == "" && skill == "" {
			return CredentialAccessModeStandard, nil, nil
		}
		return "", nil, fmt.Errorf("invalid stored credential accessMode")
	}
	if mode == CredentialAccessModeStandard {
		if clientID != "" || skill != "" {
			return "", nil, fmt.Errorf("standard credential has unexpected governed AI binding columns")
		}
		return CredentialAccessModeStandard, nil, nil
	}
	if mode == CredentialAccessModeGatewayOnly {
		return NormalizeCredentialAccessBinding(CredentialAccessModeGatewayOnly, &GovernedAIBinding{
			Mode:       CredentialAccessModeGatewayOnly,
			AIClientID: clientID,
			SkillID:    skill,
		})
	}
	return "", nil, fmt.Errorf("invalid stored credential accessMode %q", mode)
}

func CredentialAccessColumns(accessMode string, binding *GovernedAIBinding) (string, string, string, error) {
	mode, clean, err := NormalizeCredentialAccessBinding(accessMode, binding)
	if err != nil {
		return "", "", "", err
	}
	if clean == nil {
		return mode, "", "", nil
	}
	return mode, clean.AIClientID, clean.SkillID, nil
}

func CloneGovernedAIBinding(binding *GovernedAIBinding) *GovernedAIBinding {
	if binding == nil {
		return nil
	}
	copyBinding := *binding
	return &copyBinding
}
