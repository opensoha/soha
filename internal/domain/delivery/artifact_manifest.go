package delivery

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	ArtifactKindOCIImage     = "oci_image"
	ArtifactKindFileArtifact = "file_artifact"
	ArtifactKindAppPackage   = "app_package"

	SignatureStatusUnsigned = "unsigned"
	SignatureStatusVerified = "verified"
	SignatureStatusInvalid  = "invalid"

	SigningAlgorithmEd25519 = "ed25519"
)

type BundlePackageFile struct {
	ArtifactID  string         `json:"artifactId,omitempty"`
	Path        string         `json:"path"`
	Platform    string         `json:"platform,omitempty"`
	Arch        string         `json:"arch,omitempty"`
	AppVersion  string         `json:"appVersion,omitempty"`
	SHA256      string         `json:"sha256"`
	SizeBytes   int64          `json:"sizeBytes"`
	StorageKey  string         `json:"storageKey,omitempty"`
	ContentType string         `json:"contentType,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
}

type SigningKey struct {
	ID            string    `json:"id"`
	KeyID         string    `json:"keyId"`
	Name          string    `json:"name"`
	Algorithm     string    `json:"algorithm"`
	PublicKeyPEM  string    `json:"publicKeyPem"`
	ApplicationID string    `json:"applicationId,omitempty"`
	Enabled       bool      `json:"enabled"`
	CreatedBy     string    `json:"createdBy,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type SigningKeyInput struct {
	KeyID         string `json:"keyId"`
	Name          string `json:"name"`
	Algorithm     string `json:"algorithm,omitempty"`
	PublicKeyPEM  string `json:"publicKeyPem"`
	ApplicationID string `json:"applicationId,omitempty"`
	Enabled       *bool  `json:"enabled,omitempty"`
}

type RunnerIdentity struct {
	ID                    string            `json:"id"`
	AgentID               string            `json:"agentId"`
	DisplayName           string            `json:"displayName,omitempty"`
	TrustedLabels         map[string]string `json:"trustedLabels"`
	AllowSecretLease      bool              `json:"allowSecretLease"`
	AllowedSecretPurposes []string          `json:"allowedSecretPurposes,omitempty"`
	Enabled               bool              `json:"enabled"`
	Notes                 string            `json:"notes,omitempty"`
	CreatedBy             string            `json:"createdBy,omitempty"`
	UpdatedBy             string            `json:"updatedBy,omitempty"`
	CreatedAt             time.Time         `json:"createdAt"`
	UpdatedAt             time.Time         `json:"updatedAt"`
}

type RunnerIdentityInput struct {
	DisplayName           string            `json:"displayName,omitempty"`
	TrustedLabels         map[string]string `json:"trustedLabels,omitempty"`
	AllowSecretLease      bool              `json:"allowSecretLease"`
	AllowedSecretPurposes []string          `json:"allowedSecretPurposes,omitempty"`
	Enabled               *bool             `json:"enabled,omitempty"`
	Notes                 string            `json:"notes,omitempty"`
}

type ReleaseBundlePromoteInput struct {
	TargetApplicationEnvironmentID string `json:"targetApplicationEnvironmentId"`
	Version                        string `json:"version,omitempty"`
	Reason                         string `json:"reason,omitempty"`
}

type ReleaseBundleSignatureInput struct {
	KeyID           string `json:"keyId"`
	Algorithm       string `json:"algorithm,omitempty"`
	SignatureBase64 string `json:"signatureBase64"`
}

type ArtifactTraceBuildSummary struct {
	BuildID         string     `json:"buildId,omitempty"`
	ExecutionTaskID string     `json:"executionTaskId,omitempty"`
	ResolvedCommit  string     `json:"resolvedCommit,omitempty"`
	RefName         string     `json:"refName,omitempty"`
	Status          string     `json:"status,omitempty"`
	FinishedAt      *time.Time `json:"finishedAt,omitempty"`
}

type ArtifactTraceApprovalSummary struct {
	PlanID                   string     `json:"planId"`
	ApplicationEnvironmentID string     `json:"applicationEnvironmentId,omitempty"`
	Status                   string     `json:"status"`
	ApproverID               string     `json:"approverId,omitempty"`
	ApprovedAt               *time.Time `json:"approvedAt,omitempty"`
}

type ArtifactTraceMatch struct {
	Artifact            *ExecutionArtifact             `json:"artifact,omitempty"`
	PackageFile         *BundlePackageFile             `json:"packageFile,omitempty"`
	ReleaseBundle       ReleaseBundle                  `json:"releaseBundle"`
	Build               *ArtifactTraceBuildSummary     `json:"build,omitempty"`
	TestRuns            []any                          `json:"testRuns,omitempty"`
	Approvals           []ArtifactTraceApprovalSummary `json:"approvals,omitempty"`
	ChannelPublications []ChannelPublication           `json:"channelPublications,omitempty"`
}

type ArtifactTraceResponse struct {
	SHA256  string               `json:"sha256"`
	Matches []ArtifactTraceMatch `json:"matches"`
}

var hexSHA256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// NormalizeSHA256Digest accepts either bare 64-hex or "sha256:<64-hex>" and
// returns canonical lowercase "sha256:<64-hex>".
func NormalizeSHA256Digest(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	trimmed = strings.TrimPrefix(trimmed, "sha256:")
	if !hexSHA256Pattern.MatchString(trimmed) {
		return "", fmt.Errorf("%w: invalid sha256 digest", apperrors.ErrInvalidArgument)
	}
	return "sha256:" + trimmed, nil
}

// ComputeManifestDigest deterministically hashes the frozen multi-file manifest
// independent of input order.
func ComputeManifestDigest(files []BundlePackageFile) string {
	type canonicalFile struct {
		Path       string `json:"path"`
		SHA256     string `json:"sha256"`
		SizeBytes  int64  `json:"sizeBytes"`
		Platform   string `json:"platform,omitempty"`
		Arch       string `json:"arch,omitempty"`
		AppVersion string `json:"appVersion,omitempty"`
	}
	entries := make([]canonicalFile, 0, len(files))
	for _, file := range files {
		digest := strings.ToLower(strings.TrimSpace(file.SHA256))
		if digest != "" && !strings.HasPrefix(digest, "sha256:") {
			digest = "sha256:" + digest
		}
		entries = append(entries, canonicalFile{
			Path:       strings.TrimSpace(file.Path),
			SHA256:     digest,
			SizeBytes:  file.SizeBytes,
			Platform:   strings.TrimSpace(file.Platform),
			Arch:       strings.TrimSpace(file.Arch),
			AppVersion: strings.TrimSpace(file.AppVersion),
		})
	}
	slices.SortFunc(entries, func(a, b canonicalFile) int {
		if cmp := strings.Compare(a.Path, b.Path); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.SHA256, b.SHA256); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.Platform, b.Platform); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Arch, b.Arch)
	})
	encoded, _ := json.Marshal(entries)
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func CanonicalBundleSigningPayload(applicationID, immutableDigest string) []byte {
	return []byte(fmt.Sprintf("soha-bundle-v1\napplication=%s\ndigest=%s\n", strings.TrimSpace(applicationID), strings.TrimSpace(immutableDigest)))
}

func ValidateEd25519PublicKeyPEM(pemText string) (ed25519.PublicKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemText)))
	if block == nil || len(block.Bytes) == 0 {
		return nil, fmt.Errorf("%w: signing key must be a valid PEM-encoded Ed25519 public key", apperrors.ErrInvalidArgument)
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: parse Ed25519 public key: %v", apperrors.ErrInvalidArgument, err)
	}
	pub, ok := parsed.(ed25519.PublicKey)
	if !ok || len(pub) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: signing key must be an Ed25519 public key", apperrors.ErrInvalidArgument)
	}
	return pub, nil
}

func VerifyEd25519BundleSignature(publicKeyPEM, applicationID, immutableDigest, signatureBase64 string) error {
	if strings.TrimSpace(applicationID) == "" || strings.TrimSpace(immutableDigest) == "" {
		return fmt.Errorf("%w: bundle applicationId and immutable digest are required for signature verification", apperrors.ErrInvalidArgument)
	}
	pub, err := ValidateEd25519PublicKeyPEM(publicKeyPEM)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signatureBase64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("%w: invalid Ed25519 base64 signature", apperrors.ErrInvalidArgument)
	}
	payload := CanonicalBundleSigningPayload(applicationID, immutableDigest)
	if !ed25519.Verify(pub, payload, sig) {
		return fmt.Errorf("%w: cryptographic Ed25519 signature verification failed", apperrors.ErrInvalidArgument)
	}
	return nil
}

func ValidateRunnerLabelsMap(labels map[string]string) (map[string]string, error) {
	if len(labels) == 0 {
		return map[string]string{}, nil
	}
	if len(labels) > 32 {
		return nil, fmt.Errorf("%w: runner labels exceed 32 entries", apperrors.ErrInvalidArgument)
	}
	cleaned := make(map[string]string, len(labels))
	for rawKey, rawVal := range labels {
		key, val := strings.TrimSpace(rawKey), strings.TrimSpace(rawVal)
		if key == "" || val == "" || len(key) > 64 || len(val) > 128 ||
			strings.IndexFunc(key, unicode.IsControl) >= 0 || strings.IndexFunc(val, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("%w: invalid runner label %q", apperrors.ErrInvalidArgument, rawKey)
		}
		cleaned[key] = val
	}
	return cleaned, nil
}

// RunnerLabelsMatch returns true iff every required key/value pair is present
// with identical value in candidate.
func RunnerLabelsMatch(required, candidate map[string]string) bool {
	for key, want := range required {
		if strings.TrimSpace(candidate[key]) != strings.TrimSpace(want) {
			return false
		}
	}
	return true
}

func (f BundlePackageFile) ToAPIPackageFile() sohaapi.DeliveryBundlePackageFile {
	return sohaapi.DeliveryBundlePackageFile{
		ArtifactID:  f.ArtifactID,
		Path:        f.Path,
		Platform:    f.Platform,
		Arch:        f.Arch,
		AppVersion:  f.AppVersion,
		Sha256:      f.SHA256,
		SizeBytes:   f.SizeBytes,
		StorageKey:  f.StorageKey,
		ContentType: f.ContentType,
	}
}

func (b ReleaseBundle) EffectiveArtifactKind() string {
	switch strings.TrimSpace(b.ArtifactKind) {
	case ArtifactKindFileArtifact, ArtifactKindAppPackage, ArtifactKindOCIImage:
		return strings.TrimSpace(b.ArtifactKind)
	default:
		if len(b.PackageFiles) > 0 {
			return ArtifactKindFileArtifact
		}
		return ArtifactKindOCIImage
	}
}

func (b ReleaseBundle) EffectiveManifestDigest() string {
	if digest := strings.TrimSpace(b.ManifestDigest); digest != "" {
		return digest
	}
	return strings.TrimSpace(b.ArtifactDigest)
}
