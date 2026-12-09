package docker

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (s *Service) GetDeliveryProjectRuntime(ctx context.Context, principal domainidentity.Principal, hostID, projectID string) (domaindelivery.ComposeProjectRuntime, error) {
	project, err := s.GetProject(ctx, principal, projectID)
	if err != nil {
		return domaindelivery.ComposeProjectRuntime{}, err
	}
	if project.HostID != hostID {
		return domaindelivery.ComposeProjectRuntime{}, apperrors.ErrConflict
	}
	if err := checkProjectScope(ctx, project); err != nil {
		return domaindelivery.ComposeProjectRuntime{}, err
	}
	host, err := s.repo.GetHost(ctx, project.HostID)
	if err != nil && !errors.Is(err, apperrors.ErrNotFound) && !errors.Is(err, apperrors.ErrAccessDenied) {
		return domaindelivery.ComposeProjectRuntime{}, err
	}
	if err != nil {
		host = domaindocker.Host{}
	}
	services, err := listComposeInventory(func(page, limit int) ([]domaindocker.Service, error) {
		return s.repo.ListServices(ctx, domaindocker.ServiceFilter{HostID: hostID, ProjectID: project.ID, Page: page, Limit: limit})
	})
	if err != nil {
		return domaindelivery.ComposeProjectRuntime{}, err
	}
	ports, err := listComposeInventory(func(page, limit int) ([]domaindocker.PortMapping, error) {
		return s.repo.ListPortMappings(ctx, domaindocker.PortMappingFilter{HostID: hostID, ProjectID: project.ID, Page: page, Limit: limit})
	})
	if err != nil {
		return domaindelivery.ComposeProjectRuntime{}, err
	}
	return projectComposeRuntime(project, host, services, ports), nil
}

func listComposeInventory[T any](list func(page, limit int) ([]T, error)) ([]T, error) {
	const limit = 500
	var items []T
	for page := 1; ; page++ {
		batch, err := list(page, limit)
		if err != nil {
			return nil, err
		}
		items = append(items, batch...)
		if len(batch) < limit {
			return items, nil
		}
	}
}

func projectComposeRuntime(project domaindocker.Project, host domaindocker.Host, services []domaindocker.Service, ports []domaindocker.PortMapping) domaindelivery.ComposeProjectRuntime {
	runtime := domaindelivery.ComposeProjectRuntime{
		HostID: project.HostID, HostName: host.Name, HostStatus: host.Status,
		ProjectID: project.ID, ProjectName: project.Name, ProjectSlug: project.Slug, ProjectStatus: project.Status, LastDeployedAt: project.LastDeployedAt,
		Containers: make([]domaindelivery.ComposeContainer, 0, len(services)), Endpoints: []domaindelivery.ComposeEndpoint{},
	}
	projectEndpoints := map[domaindelivery.ComposeEndpoint]struct{}{}
	servicePorts := make(map[string][]domaindelivery.ComposeEndpoint)
	type serviceEndpoint struct {
		serviceID string
		endpoint  domaindelivery.ComposeEndpoint
	}
	serviceEndpoints := map[serviceEndpoint]struct{}{}
	for _, port := range ports {
		if port.HostID != project.HostID || port.ProjectID != project.ID {
			continue
		}
		endpoint := projectComposeEndpoint(port, host.IPAddress)
		key := endpoint
		key.Name = ""
		if _, seen := projectEndpoints[key]; !seen {
			runtime.Endpoints = append(runtime.Endpoints, endpoint)
			projectEndpoints[key] = struct{}{}
		}
		if port.ServiceID != "" {
			key := serviceEndpoint{serviceID: port.ServiceID, endpoint: key}
			if _, seen := serviceEndpoints[key]; !seen {
				servicePorts[port.ServiceID] = append(servicePorts[port.ServiceID], endpoint)
				serviceEndpoints[key] = struct{}{}
			}
		}
	}
	for _, service := range services {
		if service.HostID == project.HostID && service.ProjectID == project.ID {
			runtime.Containers = append(runtime.Containers, projectComposeContainer(service, servicePorts[service.ID]))
		}
	}
	return runtime
}

func projectComposeContainer(service domaindocker.Service, ports []domaindelivery.ComposeEndpoint) domaindelivery.ComposeContainer {
	imageDigest, _ := service.Config["imageDigest"].(string)
	imageDigest, _ = domaindelivery.NormalizeSHA256Digest(imageDigest)
	if imageDigest == "" {
		_, imageDigest, _ = strings.Cut(service.Image, "@")
		imageDigest, _ = domaindelivery.NormalizeSHA256Digest(imageDigest)
	}
	healthStatus, _ := service.Config["healthStatus"].(string)
	if ports == nil {
		ports = []domaindelivery.ComposeEndpoint{}
	}
	return domaindelivery.ComposeContainer{
		ID: service.ID, ServiceName: service.Name, ContainerID: service.ContainerID, Image: service.Image, ImageDigest: imageDigest,
		Status: service.Status, HealthStatus: healthStatus, RestartCount: service.RestartCount, CPUPercent: float32(service.CPUPercent),
		MemoryBytes: service.MemoryBytes, LastSeenAt: service.LastSeenAt, Ports: ports,
	}
}

func projectComposeEndpoint(port domaindocker.PortMapping, hostAddress string) domaindelivery.ComposeEndpoint {
	hostIP, _ := netip.ParseAddr(strings.Trim(strings.TrimSpace(port.HostIP), "[]"))
	scope := strings.ToLower(strings.TrimSpace(port.ExposureScope))
	switch scope {
	case "external", "public":
		scope = "external"
	default:
		scope = "internal"
	}
	protocol := normalizedProtocol(port.Protocol)
	return domaindelivery.ComposeEndpoint{
		Name: port.Name, URL: composeEndpointURL(port, hostIP, hostAddress, protocol),
		Scope: scope, Protocol: protocol, HostIP: port.HostIP, HostPort: port.HostPort,
		ContainerPort: port.ContainerPort, DomainName: port.DomainName,
	}
}

func composeEndpointURL(port domaindocker.PortMapping, hostIP netip.Addr, hostAddress, protocol string) string {
	if recorded, err := url.Parse(port.AccessURL); err == nil && recorded.Hostname() != "" && recorded.User == nil {
		switch recorded.Scheme {
		case "http", "https", "tcp", "udp":
			return recorded.String()
		}
	}
	if port.DomainName != "" {
		scheme := normalizedDomainScheme(port.DomainScheme, port.DomainTLSEnabled)
		if scheme == "http" || scheme == "https" {
			return (&url.URL{Scheme: scheme, Host: port.DomainName}).String()
		}
	}
	if !hostIP.IsValid() || hostIP.IsUnspecified() {
		hostIP, _ = netip.ParseAddr(strings.Trim(strings.TrimSpace(hostAddress), "[]"))
	}
	if !hostIP.IsValid() || hostIP.IsUnspecified() || port.HostPort < 1 || port.HostPort > 65535 {
		return ""
	}
	switch protocol {
	case "tcp":
		return (&url.URL{Scheme: "http", Host: net.JoinHostPort(hostIP.String(), strconv.Itoa(port.HostPort))}).String()
	case "udp":
		return (&url.URL{Scheme: "udp", Host: net.JoinHostPort(hostIP.String(), strconv.Itoa(port.HostPort))}).String()
	default:
		return ""
	}
}
