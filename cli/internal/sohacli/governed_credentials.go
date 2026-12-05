package sohacli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func parseGovernedBindingValue(value any) (*sohaapi.GovernedAITokenBinding, error) {
	if value == nil {
		return nil, nil
	}
	if binding, ok := value.(sohaapi.GovernedAITokenBinding); ok {
		return validateGovernedBinding(&binding)
	}
	if binding, ok := value.(*sohaapi.GovernedAITokenBinding); ok {
		return validateGovernedBinding(binding)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("invalid governed AI binding")
	}
	var binding sohaapi.GovernedAITokenBinding
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&binding) != nil {
		return nil, fmt.Errorf("invalid governed AI binding: gateway_only, aiClientId and skillId are required")
	}
	return validateGovernedBinding(&binding)
}

func validateGovernedBinding(binding *sohaapi.GovernedAITokenBinding) (*sohaapi.GovernedAITokenBinding, error) {
	if binding == nil {
		return nil, nil
	}
	clean := sohaapi.GovernedAITokenBinding{
		Mode:       sohaapi.GovernedAITokenBindingMode(strings.TrimSpace(string(binding.Mode))),
		AIClientID: strings.TrimSpace(binding.AIClientID),
		SkillID:    strings.TrimSpace(binding.SkillID),
	}
	if clean.Mode == "" {
		clean.Mode = "gateway_only"
	}
	if clean.Mode != "gateway_only" || clean.AIClientID == "" || clean.SkillID == "" {
		return nil, fmt.Errorf("invalid governed AI binding: gateway_only, aiClientId and skillId are required")
	}
	return &clean, nil
}

func credentialAccessBindingFromPayload(payload map[string]any) (sohaapi.CredentialAccessMode, *sohaapi.GovernedAITokenBinding, error) {
	if metadata, ok := payload["metadata"].(map[string]any); ok {
		if _, present := metadata["governedAI"]; present {
			return "", nil, fmt.Errorf("metadata.governedAI is no longer supported; pass --governed-ai or top-level accessMode and governedAI")
		}
	}
	var mode string
	switch rawMode := payload["accessMode"].(type) {
	case sohaapi.CredentialAccessMode:
		mode = strings.TrimSpace(string(rawMode))
	case string:
		mode = strings.TrimSpace(rawMode)
	case nil:
	default:
		return "", nil, fmt.Errorf("invalid accessMode")
	}
	binding, err := parseGovernedBindingValue(payload["governedAI"])
	if err != nil {
		return "", nil, err
	}
	if mode == "" {
		if binding != nil {
			mode = string(sohaapi.CredentialAccessModeGatewayOnly)
		} else {
			mode = string(sohaapi.CredentialAccessModeStandard)
		}
	}
	switch sohaapi.CredentialAccessMode(mode) {
	case sohaapi.CredentialAccessModeStandard:
		if binding != nil {
			return "", nil, fmt.Errorf("standard credentials must not specify governedAI binding")
		}
		return sohaapi.CredentialAccessModeStandard, nil, nil
	case sohaapi.CredentialAccessModeGatewayOnly:
		if binding == nil {
			return "", nil, fmt.Errorf("gateway_only credentials require governedAI binding")
		}
		return sohaapi.CredentialAccessModeGatewayOnly, binding, nil
	default:
		return "", nil, fmt.Errorf("invalid accessMode %q", mode)
	}
}

func applyGovernedCredentialInput(payload map[string]any, enabled bool, clientID, skillID string) error {
	if !enabled {
		if clientID != "" || skillID != "" {
			return usageError{message: "--ai-client-id and --skill-id require --governed-ai"}
		}
		return nil
	}
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(skillID) == "" {
		return usageError{message: "--governed-ai requires --ai-client-id and --skill-id"}
	}
	if metadata, ok := payload["metadata"].(map[string]any); ok {
		if _, present := metadata["governedAI"]; present {
			return usageError{message: "metadata.governedAI is no longer supported; pass --governed-ai with --ai-client-id and --skill-id"}
		}
	}
	payload["accessMode"] = sohaapi.CredentialAccessModeGatewayOnly
	payload["governedAI"] = sohaapi.GovernedAITokenBinding{
		Mode:       "gateway_only",
		AIClientID: strings.TrimSpace(clientID),
		SkillID:    strings.TrimSpace(skillID),
	}
	return nil
}

func (c APIClient) requireGovernedAICapability(ctx context.Context, binding *sohaapi.GovernedAITokenBinding) error {
	if binding == nil {
		return nil
	}
	options, err := c.CLIAuthOptions(ctx)
	if err != nil {
		return fmt.Errorf("governed_ai_unsupported: server capability check failed: %w", err)
	}
	if !options.SupportsGovernedAI {
		return fmt.Errorf("governed_ai_unsupported: this server cannot create or rotate governed credentials")
	}
	return nil
}

func (c APIClient) verifyGovernedCredential(ctx context.Context, id, value, prefix string, accessMode sohaapi.CredentialAccessMode, actual *sohaapi.GovernedAITokenBinding, expected *sohaapi.GovernedAITokenBinding, serviceAccount bool) error {
	if expected == nil {
		return nil
	}
	wantPrefix := "soha_pat_"
	if serviceAccount {
		wantPrefix = "soha_sat_"
	}
	cleanActual, err := validateGovernedBinding(actual)
	if err == nil &&
		accessMode == sohaapi.CredentialAccessModeGatewayOnly &&
		cleanActual != nil &&
		*cleanActual == *expected &&
		strings.HasPrefix(value, wantPrefix) &&
		strings.HasPrefix(prefix, wantPrefix) &&
		strings.HasPrefix(value, prefix) &&
		id != "" {
		return nil
	}
	// Never expose an unexpectedly unbound one-time secret. Revoke with the
	// independent management credential, then report only its public identifier.
	cleanup := "revocation_unconfirmed"
	if id != "" {
		var revokeErr error
		if serviceAccount {
			revokeErr = c.RevokeServiceAccountToken(ctx, id, nil)
		} else {
			revokeErr = c.RevokePersonalAccessToken(ctx, id, nil)
		}
		if revokeErr == nil {
			cleanup = "revoked"
		}
	}
	return fmt.Errorf("governed_credential_response_invalid: server did not preserve the required accessMode and binding (%s; review Key %s)", cleanup, terminalLabel(id))
}

func (c APIClient) RotateGatewayCredential(ctx context.Context, kind, id string, input sohaapi.TokenRotationInput) (any, error) {
	var accessMode sohaapi.CredentialAccessMode
	var binding *sohaapi.GovernedAITokenBinding
	path := "/api/v1/ai-gateway/personal-access-tokens/" + url.PathEscape(id) + "/rotate"
	found := false
	serviceAccount := kind == "service_account_token"
	if serviceAccount {
		items, err := c.ListServiceAccountTokens(ctx, nil)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if item.ID == id {
				accessMode, binding, found = item.AccessMode, item.GovernedAI, true
				break
			}
		}
		path = "/api/v1/ai-gateway/service-account-tokens/" + url.PathEscape(id) + "/rotate"
	} else {
		items, err := c.ListPersonalAccessTokens(ctx, nil)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if item.ID == id {
				accessMode, binding, found = item.AccessMode, item.GovernedAI, true
				break
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("key was not found; no rotation was attempted")
	}
	if accessMode == sohaapi.CredentialAccessModeGatewayOnly || binding != nil {
		validated, err := validateGovernedBinding(binding)
		if err != nil || validated == nil {
			return nil, fmt.Errorf("invalid governed AI binding on existing key")
		}
		binding = validated
	}
	if err := c.requireGovernedAICapability(ctx, binding); err != nil {
		return nil, err
	}
	if serviceAccount {
		var out itemResponse[CreatedServiceAccountToken]
		if err := c.doJSON(ctx, http.MethodPost, path, c.Token, nil, input, &out); err != nil {
			return nil, err
		}
		err := c.verifyGovernedCredential(ctx, out.Data.Token.ID, out.Data.Value, out.Data.Token.TokenPrefix, out.Data.Token.AccessMode, out.Data.Token.GovernedAI, binding, true)
		return out.Data, err
	}
	var out itemResponse[CreatedPersonalAccessToken]
	if err := c.doJSON(ctx, http.MethodPost, path, c.Token, nil, input, &out); err != nil {
		return nil, err
	}
	err := c.verifyGovernedCredential(ctx, out.Data.Token.ID, out.Data.Value, out.Data.Token.TokenPrefix, out.Data.Token.AccessMode, out.Data.Token.GovernedAI, binding, false)
	return out.Data, err
}
