package delivery

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const maxDockerConfigFileMounts = 64

var (
	fileModePattern           = regexp.MustCompile(`^0?[0-7]{3}$`)
	protectedComposeRootFiles = []string{
		".env",
		"compose.yaml",
		"compose.yml",
		"docker-compose.yaml",
		"docker-compose.yml",
	}
)

type ComposeEndpoint struct {
	Name          string `json:"name"`
	URL           string `json:"url"`
	Scope         string `json:"scope"`
	Protocol      string `json:"protocol,omitempty"`
	HostIP        string `json:"hostIp,omitempty"`
	HostPort      int    `json:"hostPort,omitempty"`
	ContainerPort int    `json:"containerPort,omitempty"`
	DomainName    string `json:"domainName,omitempty"`
}

type ComposeContainer struct {
	ID            string            `json:"id"`
	ServiceName   string            `json:"serviceName"`
	ContainerID   string            `json:"containerId,omitempty"`
	Image         string            `json:"image,omitempty"`
	ImageDigest   string            `json:"imageDigest,omitempty"`
	Status        string            `json:"status"`
	HealthStatus  string            `json:"healthStatus,omitempty"`
	RestartCount  int               `json:"restartCount"`
	CPUPercent    float32           `json:"cpuPercent,omitempty"`
	MemoryBytes   int64             `json:"memoryBytes,omitempty"`
	Ports         []ComposeEndpoint `json:"ports,omitempty"`
	LogsStreamURL string            `json:"logsStreamUrl,omitempty"`
	TerminalURL   string            `json:"terminalUrl,omitempty"`
	LastSeenAt    *time.Time        `json:"lastSeenAt,omitempty"`
}

type ComposeProjectRuntime struct {
	HostID         string             `json:"hostId"`
	HostName       string             `json:"hostName,omitempty"`
	HostStatus     string             `json:"hostStatus,omitempty"`
	ProjectID      string             `json:"projectId"`
	ProjectName    string             `json:"projectName"`
	ProjectSlug    string             `json:"projectSlug,omitempty"`
	ProjectStatus  string             `json:"projectStatus"`
	LastDeployedAt *time.Time         `json:"lastDeployedAt,omitempty"`
	Containers     []ComposeContainer `json:"containers"`
	Endpoints      []ComposeEndpoint  `json:"endpoints"`
}

type ComposeRuntime struct {
	ApplicationID            string                          `json:"applicationId"`
	ApplicationEnvironmentID string                          `json:"applicationEnvironmentId"`
	ServiceID                string                          `json:"serviceId"`
	TargetID                 string                          `json:"targetId"`
	HostID                   string                          `json:"hostId"`
	HostName                 string                          `json:"hostName,omitempty"`
	HostStatus               string                          `json:"hostStatus,omitempty"`
	ProjectID                string                          `json:"projectId"`
	ProjectName              string                          `json:"projectName"`
	ProjectSlug              string                          `json:"projectSlug,omitempty"`
	ProjectStatus            string                          `json:"projectStatus"`
	LastDeployedAt           *time.Time                      `json:"lastDeployedAt,omitempty"`
	Containers               []ComposeContainer              `json:"containers"`
	Endpoints                []ComposeEndpoint               `json:"endpoints"`
	ConfigFileMounts         []sohaapi.DockerConfigFileMount `json:"configFileMounts,omitempty"`
	CanViewLogs              bool                            `json:"canViewLogs"`
	CanOpenTerminal          bool                            `json:"canOpenTerminal"`
	CanDeploy                bool                            `json:"canDeploy"`
}

func ValidateDockerConfigFileMounts(mounts []sohaapi.DockerConfigFileMount) ([]sohaapi.DockerConfigFileMount, error) {
	if len(mounts) == 0 {
		return nil, nil
	}
	if len(mounts) > maxDockerConfigFileMounts {
		return nil, fmt.Errorf("%w: configFileMounts exceeds %d entries", apperrors.ErrInvalidArgument, maxDockerConfigFileMounts)
	}
	cleaned := make([]sohaapi.DockerConfigFileMount, 0, len(mounts))
	seenTargets := make(map[string]struct{}, len(mounts))
	for _, mount := range mounts {
		src, err := cleanBoundedRelativePath(mount.ReleaseBundleFilePath)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid releaseBundleFilePath %q: %v", apperrors.ErrInvalidArgument, mount.ReleaseBundleFilePath, err)
		}
		dst, err := cleanBoundedRelativePath(mount.TargetRelativePath)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid targetRelativePath %q: %v", apperrors.ErrInvalidArgument, mount.TargetRelativePath, err)
		}
		if isProtectedComposeTargetPath(dst) {
			return nil, fmt.Errorf("%w: targetRelativePath %q cannot overwrite protected compose or .env files", apperrors.ErrInvalidArgument, dst)
		}
		if _, dup := seenTargets[dst]; dup {
			return nil, fmt.Errorf("%w: duplicate targetRelativePath %q", apperrors.ErrInvalidArgument, dst)
		}
		seenTargets[dst] = struct{}{}
		mode := strings.TrimSpace(mount.Mode)
		if mode != "" && !fileModePattern.MatchString(mode) {
			return nil, fmt.Errorf("%w: invalid file mode %q", apperrors.ErrInvalidArgument, mount.Mode)
		}
		cleaned = append(cleaned, sohaapi.DockerConfigFileMount{
			ReleaseBundleFilePath: src,
			TargetRelativePath:    dst,
			Mode:                  mode,
		})
	}
	return cleaned, nil
}

func cleanBoundedRelativePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 255 || strings.HasPrefix(trimmed, "/") ||
		strings.ContainsRune(trimmed, '\\') || strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("path must be a non-empty relative path")
	}
	firstSegment, _, _ := strings.Cut(trimmed, "/")
	if strings.ContainsRune(firstSegment, ':') {
		return "", fmt.Errorf("path must not include a scheme or drive prefix")
	}
	segments := strings.Split(trimmed, "/")
	if slices.Contains(segments, "..") || slices.Contains(segments, "") {
		return "", fmt.Errorf("path must not contain traversal or empty segments")
	}
	normalized := path.Clean(trimmed)
	if normalized == "." || normalized == ".." || strings.HasPrefix(normalized, "../") || strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("path escapes workspace root")
	}
	return normalized, nil
}

func isProtectedComposeTargetPath(cleanPath string) bool {
	lower := strings.ToLower(cleanPath)
	if slices.Contains(protectedComposeRootFiles, lower) {
		return true
	}
	base := path.Base(lower)
	return base == ".env" || strings.HasPrefix(base, ".env.")
}
