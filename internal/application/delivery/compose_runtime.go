package delivery

import (
	"context"
	"net/url"
	"strings"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (s *Service) GetServiceComposeRuntime(ctx context.Context, principal domainidentity.Principal, applicationID, applicationEnvironmentID, serviceID string) (domaindelivery.ComposeRuntime, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationEnvView); err != nil {
		return domaindelivery.ComposeRuntime{}, err
	}
	applicationID = strings.TrimSpace(applicationID)
	applicationEnvironmentID = strings.TrimSpace(applicationEnvironmentID)
	serviceID = strings.TrimSpace(serviceID)
	if applicationID == "" || applicationEnvironmentID == "" || serviceID == "" {
		return domaindelivery.ComposeRuntime{}, apperrors.ErrInvalidArgument
	}
	if err := s.authorizeRuntimeScope(ctx, principal, applicationID, applicationEnvironmentID); err != nil {
		return domaindelivery.ComposeRuntime{}, err
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, applicationEnvironmentID)
	if err != nil {
		return domaindelivery.ComposeRuntime{}, err
	}
	if binding.ApplicationID != applicationID {
		return domaindelivery.ComposeRuntime{}, apperrors.ErrAccessDenied
	}
	target, ok := serviceComposeTarget(binding.Targets, serviceID)
	if !ok {
		return domaindelivery.ComposeRuntime{}, apperrors.ErrNotFound
	}
	reader := s.dockerRuntime
	if reader == nil {
		reader, _ = s.docker.(DockerComposeRuntimeReader)
	}
	if reader == nil {
		return domaindelivery.ComposeRuntime{}, apperrors.ErrServiceUnavailable
	}
	project, err := reader.GetDeliveryProjectRuntime(ctx, principal, target.Docker.HostID, target.Docker.ProjectID)
	if err != nil {
		return domaindelivery.ComposeRuntime{}, err
	}
	return s.projectServiceComposeRuntime(ctx, principal, binding, target, serviceID, project), nil
}

func serviceComposeTarget(targets []domaincatalog.ReleaseTarget, serviceID string) (domaincatalog.ReleaseTarget, bool) {
	for _, target := range targets {
		if target.Enabled && target.ExecutorKind == "docker_compose" && target.Docker != nil &&
			(target.ServiceID == serviceID || target.Metadata["serviceId"] == serviceID) {
			return target, true
		}
	}
	return domaincatalog.ReleaseTarget{}, false
}

func (s *Service) projectServiceComposeRuntime(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, target domaincatalog.ReleaseTarget, serviceID string, project domaindelivery.ComposeProjectRuntime) domaindelivery.ComposeRuntime {
	runtime := domaindelivery.ComposeRuntime{
		ApplicationID: binding.ApplicationID, ApplicationEnvironmentID: binding.ID, ServiceID: serviceID, TargetID: target.ID,
		HostID: project.HostID, HostName: project.HostName, HostStatus: project.HostStatus,
		ProjectID: project.ProjectID, ProjectName: project.ProjectName, ProjectSlug: project.ProjectSlug, ProjectStatus: project.ProjectStatus,
		LastDeployedAt: project.LastDeployedAt, Containers: append([]domaindelivery.ComposeContainer{}, project.Containers...),
		Endpoints: append([]domaindelivery.ComposeEndpoint{}, project.Endpoints...), ConfigFileMounts: target.Docker.ConfigFileMounts,
		CanViewLogs:     appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "logs")) == nil,
		CanOpenTerminal: appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "terminal")) == nil,
		CanDeploy:       s.authorizeApplicationDeliveryAction(ctx, principal, binding.ID, domaindelivery.ApplicationDeliveryActionDeploy) == nil,
	}
	path := "/api/v1/docker/projects/" + url.PathEscape(project.ProjectID)
	for i := range runtime.Containers {
		container := &runtime.Containers[i]
		container.LogsStreamURL, container.TerminalURL = "", ""
		query := "?serviceName=" + url.QueryEscape(container.ServiceName)
		if runtime.CanViewLogs {
			container.LogsStreamURL = path + "/logs/stream" + query
		}
		if runtime.CanOpenTerminal {
			container.TerminalURL = path + "/runtime/terminal" + query
		}
	}
	return runtime
}
