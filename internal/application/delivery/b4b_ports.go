package delivery

import (
	"context"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type VMHostDescriptor struct {
	VMID               string
	VMName             string
	HostAddress        string
	Status             string
	SSHReady           bool
	SSHBindingRevision int
	ExecutionAgentID   string
}

// VMHostExecutionGateway bridges delivery VM deployments to virtualization VM
// inventory and controlled ssh_relay execution without bypassing VM RBAC.
type VMHostExecutionGateway interface {
	InspectVMHost(ctx context.Context, principal domainidentity.Principal, vmID string, expectedSSHRevision int) (VMHostDescriptor, error)
	RunVMSSHCommand(ctx context.Context, principal domainidentity.Principal, vmID string, input sohaapi.VirtualMachineSSHCommandInput) (sohaapi.VirtualMachineSSHCommand, error)
	GetVMSSHCommand(ctx context.Context, principal domainidentity.Principal, commandID string) (sohaapi.VirtualMachineSSHCommand, error)
	CancelVMSSHCommand(ctx context.Context, principal domainidentity.Principal, commandID string) (sohaapi.VirtualMachineSSHCommand, error)
}

// VMRunnerIdentityReader inspects admin-registered trusted runner identities
// to detect whether a VM has an enrolled vm_agent for auto-transport freezing.
type VMRunnerIdentityReader interface {
	ListRunnerIdentities(ctx context.Context) ([]domaindelivery.RunnerIdentity, error)
}

func (s *Service) SetVMHostExecutionGateway(gateway VMHostExecutionGateway) {
	s.vmGateway = gateway
}

func (s *Service) SetVMRunnerIdentityReader(reader VMRunnerIdentityReader) {
	s.vmRunners = reader
}
