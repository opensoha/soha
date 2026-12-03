package backup

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"math"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	envelopeVersion = byte(1)
	saltSize        = 16
	nonceSize       = 12
	derivedKeySize  = 32
	hkdfInfo        = "soha-control-plane-backup-v1"
)

type envelopeHeader struct {
	Magic                  string
	SchemaMigrationVersion int
	KeyFingerprint         string
}

func sealEnvelope(passphrase string, schemaVersion int, fingerprint string, plaintext []byte) ([]byte, error) {
	if passphrase == "" {
		return nil, fmt.Errorf("%w: backup encryption passphrase is required", apperrors.ErrInvalidArgument)
	}
	salt := make([]byte, saltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate backup salt: %w", err)
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate backup nonce: %w", err)
	}
	header, err := encodeEnvelopeHeader(schemaVersion, fingerprint)
	if err != nil {
		return nil, err
	}
	key := deriveBackupKey(passphrase, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("build backup cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("build backup gcm: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, plaintext, header)
	out := make([]byte, 0, len(header)+saltSize+nonceSize+len(sealed))
	out = append(out, header...)
	out = append(out, salt...)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

func openEnvelope(passphrase string, expectedFingerprint string, data []byte) (envelopeHeader, []byte, error) {
	header, salt, nonce, ciphertext, err := parseEnvelope(data)
	if err != nil {
		return envelopeHeader{}, nil, err
	}
	if expectedFingerprint != "" && header.KeyFingerprint != expectedFingerprint {
		return envelopeHeader{}, nil, fmt.Errorf("%w: backup encryption key fingerprint does not match", apperrors.ErrInvalidArgument)
	}
	key := deriveBackupKey(passphrase, salt)
	block, err := aes.NewCipher(key)
	if err != nil {
		return envelopeHeader{}, nil, fmt.Errorf("%w: build backup cipher", apperrors.ErrInvalidArgument)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return envelopeHeader{}, nil, fmt.Errorf("%w: build backup gcm", apperrors.ErrInvalidArgument)
	}
	aad, err := envelopeAAD(data)
	if err != nil {
		return envelopeHeader{}, nil, err
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return envelopeHeader{}, nil, fmt.Errorf("%w: backup encryption authentication failed", apperrors.ErrInvalidArgument)
	}
	return header, plaintext, nil
}

func parseEnvelope(data []byte) (envelopeHeader, []byte, []byte, []byte, error) {
	invalid := fmt.Errorf("%w: backup envelope is malformed", apperrors.ErrInvalidArgument)
	if len(data) < len(domainbackup.SnapshotMagic)+1+4+2+saltSize+nonceSize {
		return envelopeHeader{}, nil, nil, nil, invalid
	}
	offset := len(domainbackup.SnapshotMagic)
	if string(data[:offset]) != domainbackup.SnapshotMagic || data[offset] != envelopeVersion {
		return envelopeHeader{}, nil, nil, nil, invalid
	}
	offset++
	schemaVersion := int(binary.BigEndian.Uint32(data[offset : offset+4]))
	offset += 4
	fingerprintLength := int(binary.BigEndian.Uint16(data[offset : offset+2]))
	offset += 2
	if fingerprintLength < 0 || fingerprintLength > 256 || len(data) < offset+fingerprintLength+saltSize+nonceSize+1 {
		return envelopeHeader{}, nil, nil, nil, invalid
	}
	fingerprint := string(data[offset : offset+fingerprintLength])
	offset += fingerprintLength
	salt := data[offset : offset+saltSize]
	offset += saltSize
	nonce := data[offset : offset+nonceSize]
	offset += nonceSize
	header := envelopeHeader{Magic: domainbackup.SnapshotMagic, SchemaMigrationVersion: schemaVersion, KeyFingerprint: fingerprint}
	return header, salt, nonce, data[offset:], nil
}

func encodeEnvelopeHeader(schemaVersion int, fingerprint string) ([]byte, error) {
	rawFingerprint := []byte(fingerprint)
	fingerprintLength := len(rawFingerprint)
	if schemaVersion < 0 || uint64(schemaVersion) > math.MaxUint32 {
		return nil, fmt.Errorf("%w: backup schema migration version is out of range", apperrors.ErrInvalidArgument)
	}
	if fingerprintLength > math.MaxUint16 {
		return nil, fmt.Errorf("%w: backup key fingerprint is too long", apperrors.ErrInvalidArgument)
	}
	header := make([]byte, 0, len(domainbackup.SnapshotMagic)+1+4+2+len(rawFingerprint))
	header = append(header, []byte(domainbackup.SnapshotMagic)...)
	header = append(header, envelopeVersion)
	header = binary.BigEndian.AppendUint32(header, uint32(schemaVersion))
	header = binary.BigEndian.AppendUint16(header, uint16(fingerprintLength))
	header = append(header, rawFingerprint...)
	return header, nil
}

func envelopeAAD(data []byte) ([]byte, error) {
	header, _, _, _, err := parseEnvelope(data)
	if err != nil {
		return nil, err
	}
	return encodeEnvelopeHeader(header.SchemaMigrationVersion, header.KeyFingerprint)
}

func deriveBackupKey(passphrase string, salt []byte) []byte {
	extract := hmacSHA256(salt, []byte(passphrase))
	expand := hmacSHA256(extract, append([]byte(hkdfInfo), byte(1)))
	key := make([]byte, derivedKeySize)
	copy(key, expand)
	return key
}

func hmacSHA256(key, data []byte) []byte {
	hash := hmac.New(sha256.New, key)
	_, _ = hash.Write(data)
	return hash.Sum(nil)
}

func keyFingerprint(passphrase string) string {
	sum := sha256.Sum256([]byte("soha-control-plane-backup-key:" + passphrase))
	return hex.EncodeToString(sum[:8])
}

func gzipCompress(data []byte) ([]byte, error) {
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write(data); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("compress backup snapshot: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("compress backup snapshot: %w", err)
	}
	return buffer.Bytes(), nil
}

func gzipDecompress(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: backup snapshot compression is invalid", apperrors.ErrInvalidArgument)
	}
	defer func() { _ = reader.Close() }()
	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("%w: backup snapshot decompression failed", apperrors.ErrInvalidArgument)
	}
	return raw, nil
}
