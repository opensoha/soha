package bootstrap

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	appvirtualization "github.com/opensoha/soha/internal/application/virtualization"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type deliveryVMGatewayAdapter struct {
	service *appvirtualization.Service
}

var _ appdelivery.VMHostExecutionGateway = deliveryVMGatewayAdapter{}

func (a deliveryVMGatewayAdapter) InspectVMHost(ctx context.Context, principal domainidentity.Principal, vmID string, expectedSSHRevision int) (appdelivery.VMHostDescriptor, error) {
	vm, err := a.service.GetVM(ctx, principal, vmID)
	if err != nil {
		return appdelivery.VMHostDescriptor{}, err
	}
	result := appdelivery.VMHostDescriptor{VMID: vm.ID, VMName: vm.Name, Status: vm.Status}
	if len(vm.IPAddresses) > 0 {
		result.HostAddress = vm.IPAddresses[0]
	}
	binding, err := a.service.GetVMAccessBinding(ctx, principal, vmID)
	if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, apperrors.ErrUnsupportedOperation) {
		return result, nil
	}
	if err != nil {
		return appdelivery.VMHostDescriptor{}, err
	}
	if result.HostAddress == "" {
		result.HostAddress = binding.Address
	}
	result.SSHBindingRevision = binding.Revision
	result.ExecutionAgentID = binding.ExecutionAgentID
	if expectedSSHRevision == 0 || expectedSSHRevision == binding.Revision {
		assessment, err := a.service.CheckVMSSHCommandReadiness(ctx, principal, vmID, binding.Revision)
		result.SSHReady = err == nil && assessment.Verdict == "satisfied"
	}
	return result, nil
}

func (a deliveryVMGatewayAdapter) RunVMSSHCommand(ctx context.Context, principal domainidentity.Principal, vmID string, input sohaapi.VirtualMachineSSHCommandInput) (sohaapi.VirtualMachineSSHCommand, error) {
	return a.service.CreateVMSSHCommand(ctx, principal, vmID, input)
}

func (a deliveryVMGatewayAdapter) GetVMSSHCommand(ctx context.Context, principal domainidentity.Principal, commandID string) (sohaapi.VirtualMachineSSHCommand, error) {
	return a.service.GetVMSSHCommand(ctx, principal, commandID)
}

func (a deliveryVMGatewayAdapter) CancelVMSSHCommand(ctx context.Context, principal domainidentity.Principal, commandID string) (sohaapi.VirtualMachineSSHCommand, error) {
	return a.service.CancelVMSSHCommand(ctx, principal, commandID)
}

type deliveryVMResultSink func(context.Context, domaindelivery.ExecutionTask) error

func (record deliveryVMResultSink) RecordExecutionTaskResult(ctx context.Context, task domaindelivery.ExecutionTask) error {
	switch task.Status {
	case "completed", "failed", "canceled", "callback_timeout":
	default:
		return nil
	}
	switch task.TaskKind {
	case "vm_ssh_command", domaindelivery.VMTaskKindDeploy, domaindelivery.VMTaskKindProbe:
		return record(ctx, task)
	}
	return nil
}

type deliveryVMArtifactPresigner interface {
	PresignHostedSource(context.Context, string, string) (string, error)
}

func enrichDeliveryVMClaim(presigner deliveryVMArtifactPresigner) func(context.Context, *domaindelivery.ExecutionTask) error {
	return func(ctx context.Context, task *domaindelivery.ExecutionTask) error {
		key, _ := task.Payload["artifactStorageKey"].(string)
		if presigner == nil || task.TaskKind != domaindelivery.VMTaskKindDeploy || task.ProviderKind != domaindelivery.VMProviderAgent || strings.TrimSpace(key) == "" {
			return nil
		}
		integrationID, _ := task.Payload["artifactStorageIntegrationId"].(string)
		signed, err := presigner.PresignHostedSource(ctx, integrationID, key)
		if errors.Is(err, apperrors.ErrServiceUnavailable) || errors.Is(err, apperrors.ErrUnsupportedOperation) {
			return nil
		}
		if err != nil {
			return apperrors.ErrServiceUnavailable
		}
		location, err := url.Parse(signed)
		if err != nil || (location.Scheme != "https" && location.Scheme != "http") || location.Hostname() == "" || location.User != nil || location.Fragment != "" {
			return apperrors.ErrServiceUnavailable
		}
		task.Payload["artifactUrl"] = signed
		return nil
	}
}
