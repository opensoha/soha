package aigateway

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (s *Service) invokeComputeTool(ctx context.Context, principal domainidentity.Principal, toolName string, input map[string]any) (any, map[string]any, error) {
	if s.compute == nil {
		return nil, nil, fmt.Errorf("%w: compute service is not configured", apperrors.ErrUnsupportedOperation)
	}
	switch toolName {
	case "compute.overview.read":
		item, err := s.compute.Overview(ctx, principal)
		return sanitizeComputeToolOutput(item), map[string]any{"scope": "compute"}, err
	case "compute.resources.read":
		var req computeResourceToolInput
		if err := mapInput(input, &req); err != nil {
			return nil, nil, err
		}
		item, err := s.compute.GetResource(ctx, principal, req.Domain, req.Kind, req.ID)
		return sanitizeComputeToolOutput(item), computeResourceRelatedIDs(req), err
	case "compute.resource_relations.list":
		var req computeResourceToolInput
		if err := mapInput(input, &req); err != nil {
			return nil, nil, err
		}
		item, err := s.compute.ListResourceRelations(ctx, principal, req.Domain, req.Kind, req.ID, req.Cursor, computeReadLimit(req.Limit, 50))
		return sanitizeComputeToolOutput(item), computeResourceRelatedIDs(req), err
	default:
		return nil, nil, fmt.Errorf("%w: tool %s is not implemented", apperrors.ErrUnsupportedOperation, toolName)
	}
}

type computeResourceToolInput struct {
	Domain string `json:"domain"`
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

func computeReadLimit(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	if value > 200 {
		return 200
	}
	return value
}

func computeResourceRelatedIDs(input computeResourceToolInput) map[string]any {
	domain, kind, id := strings.TrimSpace(input.Domain), strings.TrimSpace(input.Kind), strings.TrimSpace(input.ID)
	return map[string]any{
		"resourceDomain": domain,
		"resourceKind":   kind,
		"resourceId":     id,
		"resourceUri":    "soha://compute/resources/" + domain + "/" + kind + "/" + id,
	}
}

func sanitizeComputeToolOutput(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return value
	}
	return sanitizeGatewayValue(normalized)
}
