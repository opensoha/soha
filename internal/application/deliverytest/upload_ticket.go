package deliverytest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const DefaultUploadTicketTTL = 15 * time.Minute
const DefaultTestReportMaxBytes = MaxTestReportBytes
const maxUploadTicketBytes = 2 * 1024 * 1024 * 1024

type uploadTaskLocker interface {
	WithExecutionTaskForUpdate(context.Context, string, func(context.Context, domaindelivery.ExecutionTask) error) error
}

var localUploadLocks [256]sync.Mutex

func ValidateArtifactRelativePath(rel string) (string, error) {
	if strings.TrimSpace(rel) == "" || len(rel) > 256 || path.IsAbs(rel) ||
		strings.ContainsAny(rel, "\\\x00") || len(rel) >= 2 && rel[1] == ':' ||
		slices.Contains(strings.Split(rel, "/"), "..") {
		return "", fmt.Errorf("%w: invalid artifact relative path", apperrors.ErrInvalidArgument)
	}
	clean := path.Clean(rel)
	if clean == "." {
		return "", fmt.Errorf("%w: artifact relative path must name a file", apperrors.ErrInvalidArgument)
	}
	return clean, nil
}

func IssueUploadTicket(ctx context.Context, repo Repository, task domaindelivery.ExecutionTask, artifactKind, relativePath, contentType string, maxBytes int64, now time.Time) (domaintest.ArtifactUploadTicket, error) {
	clean, err := ValidateArtifactRelativePath(relativePath)
	if err != nil {
		return domaintest.ArtifactUploadTicket{}, err
	}
	if maxBytes == 0 {
		maxBytes = DefaultTestReportMaxBytes
	}
	if maxBytes < 0 || maxBytes > maxUploadTicketBytes || strings.TrimSpace(task.ID) == "" {
		return domaintest.ArtifactUploadTicket{}, fmt.Errorf("%w: task ID and valid artifact maxBytes are required", apperrors.ErrInvalidArgument)
	}
	if artifactKind == "" {
		artifactKind = "test_report"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	var random [32]byte
	rand.Read(random[:])
	token := hex.EncodeToString(random[:])
	digest := sha256.Sum256([]byte(token))
	ticket, err := repo.CreateUploadTicket(ctx, domaintest.ArtifactUploadTicket{
		ID: uuid.NewString(), ExecutionTaskID: task.ID, ReleaseBundleID: task.ReleaseBundleID,
		ArtifactKind: artifactKind, RelativePath: clean, ContentType: contentType, MaxBytes: maxBytes,
		TokenHash: hex.EncodeToString(digest[:]), Status: domaintest.UploadTicketStatusIssued,
		ExpiresAt: now.Add(DefaultUploadTicketTTL), CreatedAt: now,
	})
	if err != nil {
		return domaintest.ArtifactUploadTicket{}, err
	}
	ticket.UploadURL = "/api/v1/delivery/artifact-uploads/" + ticket.ID
	ticket.UploadToken = token
	return ticket, nil
}

func CompleteUploadByTicket(ctx context.Context, repo Repository, exec ExecutionReader, store ObjectStorage, ticketID, uploadToken string, body io.Reader, now time.Time) (domaintest.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	ticket, err := loadUploadTicket(ctx, repo, ticketID, uploadToken, now)
	if err != nil {
		return domaintest.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	if body == nil || ticket.MaxBytes < 1 || ticket.MaxBytes > maxUploadTicketBytes {
		return domaintest.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, fmt.Errorf("%w: invalid upload body or ticket maxBytes", apperrors.ErrInvalidArgument)
	}
	data, err := io.ReadAll(io.LimitReader(body, ticket.MaxBytes+1))
	if err != nil {
		return domaintest.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, fmt.Errorf("read artifact upload: %w", err)
	}
	if int64(len(data)) > ticket.MaxBytes {
		return domaintest.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, fmt.Errorf("%w: artifact exceeds ticket maxBytes", apperrors.ErrInvalidArgument)
	}

	var completed domaintest.ArtifactUploadTicket
	var artifact domaindelivery.ExecutionArtifact
	// Recheck after locking so duplicate uploads cannot overwrite the winning object.
	err = withUploadTask(ctx, exec, ticket.ExecutionTaskID, func(ctx context.Context, task domaindelivery.ExecutionTask) error {
		issued, err := loadUploadTicket(ctx, repo, ticketID, uploadToken, now)
		if err != nil {
			return err
		}
		completed, artifact, err = persistArtifactUpload(ctx, repo, exec, store, task, issued, data, now)
		return err
	})
	if err != nil {
		return domaintest.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	return completed, artifact, nil
}

func withUploadTask(ctx context.Context, exec ExecutionReader, taskID string, apply func(context.Context, domaindelivery.ExecutionTask) error) error {
	if locker, ok := exec.(uploadTaskLocker); ok {
		return locker.WithExecutionTaskForUpdate(ctx, taskID, apply)
	}
	key := sha256.Sum256([]byte(taskID))
	lock := &localUploadLocks[key[0]]
	lock.Lock()
	defer lock.Unlock()
	task, err := exec.GetExecutionTask(ctx, taskID)
	if err != nil {
		return err
	}
	return apply(ctx, task)
}

func loadUploadTicket(ctx context.Context, repo Repository, id, token string, now time.Time) (domaintest.ArtifactUploadTicket, error) {
	ticket, err := repo.GetUploadTicket(ctx, id)
	if err != nil {
		return ticket, err
	}
	if ticket.Status != domaintest.UploadTicketStatusIssued {
		return ticket, fmt.Errorf("%w: artifact upload ticket has already been used or closed", apperrors.ErrConflict)
	}
	digest := sha256.Sum256([]byte(token))
	if now.After(ticket.ExpiresAt) || subtle.ConstantTimeCompare([]byte(hex.EncodeToString(digest[:])), []byte(ticket.TokenHash)) != 1 {
		return ticket, fmt.Errorf("%w: invalid or expired artifact upload ticket", apperrors.ErrUnauthorized)
	}
	return ticket, nil
}

func persistArtifactUpload(ctx context.Context, repo Repository, exec ExecutionReader, store ObjectStorage, task domaindelivery.ExecutionTask, ticket domaintest.ArtifactUploadTicket, data []byte, now time.Time) (domaintest.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	clean, err := ValidateArtifactRelativePath(ticket.RelativePath)
	if err != nil {
		return ticket, domaindelivery.ExecutionArtifact{}, err
	}
	ticket.StorageKey = fmt.Sprintf("delivery-artifacts/%s/%s/%s", ticket.ExecutionTaskID, ticket.ID, clean)
	sum := sha256.Sum256(data)
	ticket.SHA256, ticket.SizeBytes = hex.EncodeToString(sum[:]), int64(len(data))
	metadata := map[string]any{
		"sizeBytes": ticket.SizeBytes, "contentType": ticket.ContentType, "uploadTicketId": ticket.ID, "storageKey": ticket.StorageKey,
	}
	if err := storeArtifactUpload(ctx, store, ticket.StorageKey, data, metadata); err != nil {
		return ticket, domaindelivery.ExecutionArtifact{}, err
	}
	artifact, err := exec.UpsertExecutionArtifact(ctx, domaindelivery.ExecutionArtifact{
		ID: ticket.ID, ExecutionTaskID: ticket.ExecutionTaskID, ReleaseBundleID: ticket.ReleaseBundleID,
		ApplicationID: task.ApplicationID, ApplicationEnvironmentID: task.ApplicationEnvironmentID,
		Kind: ticket.ArtifactKind, Name: clean, Path: clean, Digest: "sha256:" + ticket.SHA256, Ref: ticket.StorageKey,
		Status: "completed", SizeBytes: ticket.SizeBytes, Metadata: metadata, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return ticket, domaindelivery.ExecutionArtifact{}, err
	}
	ticket.Status, ticket.CompletedAt, ticket.ArtifactID = domaintest.UploadTicketStatusCompleted, &now, artifact.ID
	ticket.UploadToken = ""
	completed, err := repo.CompleteUploadTicket(ctx, ticket)
	return completed, artifact, err
}

func storeArtifactUpload(ctx context.Context, store ObjectStorage, key string, data []byte, metadata map[string]any) error {
	if store != nil {
		_, _, err := store.Put(ctx, "", key, bytes.NewReader(data))
		if err == nil {
			return nil
		}
		if !errors.Is(err, apperrors.ErrServiceUnavailable) {
			return fmt.Errorf("store artifact upload: %w", err)
		}
	}
	if len(data) > MaxTestReportBytes {
		return fmt.Errorf("%w: object storage is required for this artifact size", apperrors.ErrServiceUnavailable)
	}
	if utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
		metadata["content"] = string(data)
	} else {
		metadata["content"] = base64.StdEncoding.EncodeToString(data)
		metadata["contentEncoding"] = "base64"
	}
	return nil
}
