package execution

import (
	"context"
	"errors"
	"fmt"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type RunnerIdentityReader interface {
	GetRunnerIdentityByAgentID(context.Context, string) (domaindelivery.RunnerIdentity, error)
}

type trustedExecutionClaimer interface {
	ClaimExecutionTaskWithTrust(context.Context, []string, string, string, map[string]string, bool, map[string]string) (domaindelivery.ExecutionTask, error)
}

func (s *Service) SetRunnerIdentityReader(reader RunnerIdentityReader) {
	s.runnerIdentities = reader
}

func (s *Service) readRunnerIdentity(ctx context.Context, agentID string) (domaindelivery.RunnerIdentity, bool, error) {
	if s.runnerIdentities == nil {
		return domaindelivery.RunnerIdentity{}, false, nil
	}
	identity, err := s.runnerIdentities.GetRunnerIdentityByAgentID(ctx, agentID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return domaindelivery.RunnerIdentity{}, false, nil
	}
	if err != nil {
		return domaindelivery.RunnerIdentity{}, false, fmt.Errorf("read runner identity: %w", err)
	}
	return identity, true, nil
}

func (s *Service) claimExecutionForRunner(ctx context.Context, providerKinds []string, agentID, runtimeEndpoint string, selfLabels map[string]string, trusted bool, trustedLabels map[string]string) (domaindelivery.ExecutionTask, error) {
	if claimer, ok := s.repo.(trustedExecutionClaimer); ok {
		return claimer.ClaimExecutionTaskWithTrust(ctx, providerKinds, agentID, runtimeEndpoint, selfLabels, trusted, trustedLabels)
	}
	return s.repo.ClaimExecutionTaskWithLabels(ctx, providerKinds, agentID, runtimeEndpoint, selfLabels)
}

func taskRequiresTrustedRunner(task domaindelivery.ExecutionTask) bool {
	switch required := task.Payload["requireTrustedRunner"].(type) {
	case bool:
		return required
	case string:
		return required == "true"
	default:
		return false
	}
}
