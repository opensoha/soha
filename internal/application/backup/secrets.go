package backup

import (
	"encoding/json"
	"fmt"
	"strings"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
)

var errSealKeyRequired = fmt.Errorf("%w: control-plane backup seal key is not configured", apperrors.ErrServiceUnavailable)

type storedCredentials struct {
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
}

func (s *Service) sealSecret(value string) (string, error) {
	if s.sealKey == "" {
		return "", errSealKeyRequired
	}
	return secretcrypto.EncryptString(s.sealKey, value)
}

func (s *Service) openSecret(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if s.sealKey == "" {
		return "", errSealKeyRequired
	}
	plain, err := secretcrypto.DecryptString(s.sealKey, value)
	if err != nil {
		return "", fmt.Errorf("%w: control-plane backup secrets cannot be decrypted", apperrors.ErrServiceUnavailable)
	}
	return plain, nil
}

func (s *Service) resolveCredentials(row domainbackup.StoredConfig) (storedCredentials, error) {
	plain, err := s.openSecret(row.EncryptedCredentials)
	if err != nil {
		return storedCredentials{}, err
	}
	if strings.TrimSpace(plain) == "" {
		return storedCredentials{}, nil
	}
	var credentials storedCredentials
	if err := json.Unmarshal([]byte(plain), &credentials); err != nil {
		return storedCredentials{}, fmt.Errorf("%w: stored backup credentials are invalid", apperrors.ErrServiceUnavailable)
	}
	return credentials, nil
}

func (s *Service) resolvePassphrase(row domainbackup.StoredConfig) (string, error) {
	return s.openSecret(row.EncryptedPassphrase)
}

func (s *Service) sealCredentials(credentials storedCredentials) (string, error) {
	raw, err := json.Marshal(credentials)
	if err != nil {
		return "", fmt.Errorf("encode backup credentials: %w", err)
	}
	return s.sealSecret(string(raw))
}

func maskAccessKey(value string) string {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) <= 8 {
		return "****"
	}
	return trimmed[:4] + "****" + trimmed[len(trimmed)-4:]
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
