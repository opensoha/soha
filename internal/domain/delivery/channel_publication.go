package delivery

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	ChannelKindSoftwareLibrary           = "soha_software_library"
	ChannelKindObjectStorageOrAppHosting = "object_storage_or_apphosting"
	ChannelKindControlledWebhook         = "controlled_webhook"

	ChannelExecutionQueued    = "queued"
	ChannelExecutionRunning   = "running"
	ChannelExecutionCompleted = "completed"
	ChannelExecutionFailed    = "failed"

	ChannelEffectivePending          = "pending"
	ChannelEffectivePendingAck       = "pending_channel_ack"
	ChannelEffectivePublishedVisible = "published_visible"
	ChannelEffectiveWithdrawn        = "withdrawn"
	ChannelEffectiveFailed           = "failed"

	ChannelVerificationPending = "pending"
	ChannelVerificationPassed  = "passed"
	ChannelVerificationFailed  = "failed"
)

var channelIdentifierPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

type ChannelSelectedFile struct {
	ArtifactID  string `json:"artifactId,omitempty"`
	Path        string `json:"path"`
	Platform    string `json:"platform,omitempty"`
	Arch        string `json:"arch,omitempty"`
	AppVersion  string `json:"appVersion,omitempty"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"sizeBytes"`
	DownloadURL string `json:"downloadUrl,omitempty"`
}

type ChannelPublication struct {
	ID                       string                `json:"id"`
	ApplicationID            string                `json:"applicationId"`
	ApplicationEnvironmentID string                `json:"applicationEnvironmentId"`
	ServiceID                string                `json:"serviceId,omitempty"`
	TargetID                 string                `json:"targetId,omitempty"`
	ReleaseBundleID          string                `json:"releaseBundleId"`
	DeliveryPlanID           string                `json:"deliveryPlanId,omitempty"`
	ExecutionTaskID          string                `json:"executionTaskId,omitempty"`
	ChannelKind              string                `json:"channelKind"`
	ChannelKey               string                `json:"channelKey,omitempty"`
	ChannelName              string                `json:"channelName,omitempty"`
	Version                  string                `json:"version,omitempty"`
	ManifestDigest           string                `json:"manifestDigest,omitempty"`
	SelectedFileDigests      []ChannelSelectedFile `json:"selectedFileDigests,omitempty"`
	ExecutionStatus          string                `json:"executionStatus"`
	TargetEffectiveStatus    string                `json:"targetEffectiveStatus"`
	VerificationStatus       string                `json:"verificationStatus"`
	ExternalReferenceID      string                `json:"externalReferenceId,omitempty"`
	ExternalURL              string                `json:"externalUrl,omitempty"`
	DownloadURL              string                `json:"downloadUrl,omitempty"`
	PreviewURL               string                `json:"previewUrl,omitempty"`
	ProbeURL                 string                `json:"probeUrl,omitempty"`
	AckTokenHash             string                `json:"-"`
	AckSecretRef             string                `json:"-"`
	LastProbeAt              *time.Time            `json:"lastProbeAt,omitempty"`
	PublishedAt              *time.Time            `json:"publishedAt,omitempty"`
	WithdrawnAt              *time.Time            `json:"withdrawnAt,omitempty"`
	ErrorMessage             string                `json:"errorMessage,omitempty"`
	Metadata                 map[string]any        `json:"metadata,omitempty"`
	CreatedBy                string                `json:"createdBy,omitempty"`
	CreatedAt                time.Time             `json:"createdAt"`
	UpdatedAt                time.Time             `json:"updatedAt"`
}

type ChannelPublicationFilter struct {
	ApplicationID            string
	ApplicationEnvironmentID string
	ServiceID                string
	TargetID                 string
	ReleaseBundleID          string
	ChannelKind              string
	ChannelKey               string
	TargetEffectiveStatus    string
	Limit                    int
	Offset                   int
}

type ChannelPublishInput struct {
	ApplicationID            string   `json:"applicationId"`
	ApplicationEnvironmentID string   `json:"applicationEnvironmentId"`
	ServiceID                string   `json:"serviceId,omitempty"`
	TargetID                 string   `json:"targetId,omitempty"`
	ReleaseBundleID          string   `json:"releaseBundleId"`
	Version                  string   `json:"version,omitempty"`
	ReleaseNotes             string   `json:"releaseNotes,omitempty"`
	SelectedFilePaths        []string `json:"selectedFilePaths,omitempty"`
}

type ChannelWithdrawInput struct {
	Reason string `json:"reason,omitempty"`
}

type ChannelAckInput struct {
	Status              string `json:"status"`
	VerificationStatus  string `json:"verificationStatus,omitempty"`
	ExternalReferenceID string `json:"externalReferenceId,omitempty"`
	ExternalURL         string `json:"externalUrl,omitempty"`
	DownloadURL         string `json:"downloadUrl,omitempty"`
	PreviewURL          string `json:"previewUrl,omitempty"`
	ErrorMessage        string `json:"errorMessage,omitempty"`
}

func ValidateArtifactPublishConfiguration(cfg *sohaapi.ArtifactPublishConfiguration) error {
	if cfg == nil {
		return fmt.Errorf("%w: artifactPublish configuration is required", apperrors.ErrInvalidArgument)
	}
	if key := strings.TrimSpace(cfg.ChannelKey); key != "" && !channelIdentifierPattern.MatchString(key) {
		return fmt.Errorf("%w: invalid channelKey %q", apperrors.ErrInvalidArgument, cfg.ChannelKey)
	}
	if err := validateChannelFileSelectors(cfg.FileSelectors); err != nil {
		return err
	}
	switch string(cfg.ChannelKind) {
	case ChannelKindSoftwareLibrary:
		return validateSoftwareLibraryChannel(cfg)
	case ChannelKindObjectStorageOrAppHosting:
		return validateObjectStorageOrAppHostingChannel(cfg)
	case ChannelKindControlledWebhook:
		return validateControlledWebhookChannel(cfg)
	default:
		return fmt.Errorf("%w: unsupported artifactPublish channelKind %q", apperrors.ErrInvalidArgument, cfg.ChannelKind)
	}
}

func validateSoftwareLibraryChannel(cfg *sohaapi.ArtifactPublishConfiguration) error {
	softwareID := strings.TrimSpace(cfg.SoftwareID)
	softwareName := strings.TrimSpace(cfg.SoftwareName)
	if softwareID == "" && softwareName == "" {
		return fmt.Errorf("%w: soha_software_library channel requires softwareId or softwareName", apperrors.ErrInvalidArgument)
	}
	if softwareID != "" && !channelIdentifierPattern.MatchString(softwareID) {
		return fmt.Errorf("%w: invalid softwareId %q", apperrors.ErrInvalidArgument, cfg.SoftwareID)
	}
	return nil
}

func validateObjectStorageOrAppHostingChannel(cfg *sohaapi.ArtifactPublishConfiguration) error {
	appHostingID := strings.TrimSpace(cfg.AppHostingAppID)
	prefix := strings.TrimSpace(cfg.StoragePrefix)
	if appHostingID == "" && prefix == "" {
		return fmt.Errorf("%w: object_storage_or_apphosting channel requires storagePrefix or appHostingAppId", apperrors.ErrInvalidArgument)
	}
	if prefix != "" {
		if _, err := cleanBoundedRelativePath(strings.TrimSuffix(prefix, "/")); err != nil {
			return fmt.Errorf("%w: invalid storagePrefix %q: %v", apperrors.ErrInvalidArgument, cfg.StoragePrefix, err)
		}
	}
	if baseURL := strings.TrimSpace(cfg.PublicBaseURL); baseURL != "" {
		if err := validateChannelHTTPURL(baseURL, false); err != nil {
			return fmt.Errorf("%w: invalid publicBaseUrl: %v", apperrors.ErrInvalidArgument, err)
		}
	}
	return nil
}

func validateControlledWebhookChannel(cfg *sohaapi.ArtifactPublishConfiguration) error {
	if strings.TrimSpace(cfg.WebhookSecretRef) == "" {
		return fmt.Errorf("%w: controlled_webhook requires webhookSecretRef", apperrors.ErrInvalidArgument)
	}
	if err := validateChannelHTTPURL(cfg.WebhookURL, true); err != nil {
		return fmt.Errorf("%w: invalid webhookUrl: %v", apperrors.ErrInvalidArgument, err)
	}
	if probeURL := strings.TrimSpace(cfg.ProbeURL); probeURL != "" {
		if err := validateChannelHTTPURL(probeURL, true); err != nil {
			return fmt.Errorf("%w: invalid probeUrl: %v", apperrors.ErrInvalidArgument, err)
		}
	}
	if withdrawURL := strings.TrimSpace(cfg.WithdrawWebhookURL); withdrawURL != "" {
		if err := validateChannelHTTPURL(withdrawURL, true); err != nil {
			return fmt.Errorf("%w: invalid withdrawWebhookUrl: %v", apperrors.ErrInvalidArgument, err)
		}
	}
	if cfg.ProbeExpectedStatus != 0 && (cfg.ProbeExpectedStatus < 200 || cfg.ProbeExpectedStatus > 299) {
		return fmt.Errorf("%w: probeExpectedStatus must be between 200 and 299", apperrors.ErrInvalidArgument)
	}
	for _, host := range cfg.AllowedWebhookHosts {
		trimmed := strings.ToLower(strings.TrimSpace(host))
		if trimmed == "" || strings.ContainsAny(trimmed, " /\\:@") || strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
			return fmt.Errorf("%w: invalid allowedWebhookHosts entry %q", apperrors.ErrInvalidArgument, host)
		}
	}
	return nil
}

func validateChannelFileSelectors(selectors []sohaapi.ArtifactChannelFileSelector) error {
	if len(selectors) > 32 {
		return fmt.Errorf("%w: fileSelectors exceeds 32 entries", apperrors.ErrInvalidArgument)
	}
	for _, sel := range selectors {
		pattern := strings.TrimSpace(sel.PathPattern)
		if pattern != "" {
			if _, err := path.Match(pattern, "sample"); err != nil {
				return fmt.Errorf("%w: invalid fileSelector pathPattern %q", apperrors.ErrInvalidArgument, pattern)
			}
		}
	}
	return nil
}

func validateChannelHTTPURL(raw string, requireHTTPS bool) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
		return fmt.Errorf("url is empty or contains control characters")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil {
		return fmt.Errorf("url must have a valid host and no embedded credentials")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if requireHTTPS && scheme != "https" {
		return fmt.Errorf("https scheme is required")
	}
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("http or https scheme is required")
	}
	return nil
}

func ValidateChannelAckInput(input ChannelAckInput) error {
	switch strings.TrimSpace(input.Status) {
	case ChannelEffectivePublishedVisible, ChannelEffectiveFailed:
	default:
		return fmt.Errorf("%w: ack status must be published_visible or failed", apperrors.ErrInvalidArgument)
	}
	switch strings.TrimSpace(input.VerificationStatus) {
	case "", ChannelVerificationPending, ChannelVerificationPassed, ChannelVerificationFailed:
	default:
		return fmt.Errorf("%w: invalid verificationStatus %q", apperrors.ErrInvalidArgument, input.VerificationStatus)
	}
	for _, candidate := range []string{input.ExternalURL, input.DownloadURL, input.PreviewURL} {
		if strings.TrimSpace(candidate) != "" {
			if err := validateChannelHTTPURL(candidate, false); err != nil {
				return fmt.Errorf("%w: invalid callback url: %v", apperrors.ErrInvalidArgument, err)
			}
		}
	}
	return nil
}

func SelectBundleFilesForChannel(bundle ReleaseBundle, selectors []sohaapi.ArtifactChannelFileSelector, explicitPaths []string) ([]BundlePackageFile, error) {
	if len(bundle.PackageFiles) == 0 {
		return nil, fmt.Errorf("%w: release bundle has no verified packageFiles to publish", apperrors.ErrInvalidArgument)
	}
	normalized := make([]BundlePackageFile, 0, len(bundle.PackageFiles))
	byPath := make(map[string]BundlePackageFile, len(bundle.PackageFiles))
	for _, file := range bundle.PackageFiles {
		digest, err := NormalizeSHA256Digest(file.SHA256)
		if err != nil {
			return nil, fmt.Errorf("%w: bundle file %q has invalid sha256", apperrors.ErrInvalidArgument, file.Path)
		}
		file.SHA256 = digest
		file.Path = strings.TrimSpace(file.Path)
		normalized = append(normalized, file)
		byPath[file.Path] = file
	}
	if len(explicitPaths) > 0 {
		return selectExplicitBundleFiles(byPath, explicitPaths)
	}
	if len(selectors) == 0 {
		return normalized, nil
	}
	selected := make([]BundlePackageFile, 0, len(normalized))
	for _, file := range normalized {
		if matchesAnyChannelSelector(file, selectors) {
			selected = append(selected, file)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("%w: no bundle packageFiles matched channel fileSelectors", apperrors.ErrInvalidArgument)
	}
	return selected, nil
}

func selectExplicitBundleFiles(byPath map[string]BundlePackageFile, explicitPaths []string) ([]BundlePackageFile, error) {
	selected := make([]BundlePackageFile, 0, len(explicitPaths))
	seen := make(map[string]struct{}, len(explicitPaths))
	for _, raw := range explicitPaths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		file, ok := byPath[p]
		if !ok {
			return nil, fmt.Errorf("%w: selectedFilePath %q does not exist in frozen release bundle", apperrors.ErrInvalidArgument, p)
		}
		seen[p] = struct{}{}
		selected = append(selected, file)
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("%w: selectedFilePaths resolved to zero files", apperrors.ErrInvalidArgument)
	}
	return selected, nil
}

func matchesAnyChannelSelector(file BundlePackageFile, selectors []sohaapi.ArtifactChannelFileSelector) bool {
	for _, sel := range selectors {
		if matchesChannelSelector(file, sel) {
			return true
		}
	}
	return false
}

func matchesChannelSelector(file BundlePackageFile, sel sohaapi.ArtifactChannelFileSelector) bool {
	if p := strings.TrimSpace(sel.Platform); p != "" && !strings.EqualFold(strings.TrimSpace(file.Platform), p) {
		return false
	}
	if a := strings.TrimSpace(sel.Arch); a != "" && !strings.EqualFold(strings.TrimSpace(file.Arch), a) {
		return false
	}
	if pattern := strings.TrimSpace(sel.PathPattern); pattern != "" {
		matched, err := path.Match(pattern, file.Path)
		if err != nil || !matched {
			baseMatched, baseErr := path.Match(pattern, path.Base(file.Path))
			if baseErr != nil || !baseMatched {
				return false
			}
		}
	}
	return true
}
