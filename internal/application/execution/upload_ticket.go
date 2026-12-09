package execution

import (
	"bytes"
	"context"
	"crypto/hmac"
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
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	DefaultUploadTicketTTL = 15 * time.Minute
	maxTestReportBytes     = 4 << 20
	maxBuildArtifactBytes  = 32 << 20
)

type ArtifactUploadTicketRepository interface {
	CreateUploadTicket(context.Context, domaindelivery.ArtifactUploadTicket) (domaindelivery.ArtifactUploadTicket, error)
	GetUploadTicket(context.Context, string) (domaindelivery.ArtifactUploadTicket, error)
	CompleteUploadTicket(context.Context, domaindelivery.ArtifactUploadTicket) (domaindelivery.ArtifactUploadTicket, error)
}

type ArtifactObjectStorage interface {
	Put(ctx context.Context, integrationID, key string, content io.Reader) (int64, string, error)
}

func (s *Service) SetUploadTicketRepository(repo ArtifactUploadTicketRepository) {
	s.uploadTickets = repo
}

func (s *Service) SetUploadTicketStorage(store ArtifactObjectStorage) {
	s.uploadStore = store
}

func (s *Service) IssueUploadTicketForTask(ctx context.Context, taskID, callbackToken, artifactKind, relativePath, contentType string, maxBytes int64) (domaindelivery.ArtifactUploadTicket, error) {
	if callbackToken == "" {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrUnauthorized
	}
	if s.uploadTickets == nil {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrServiceUnavailable
	}
	var ticket domaindelivery.ArtifactUploadTicket
	err := s.repo.WithExecutionTaskForUpdate(ctx, strings.TrimSpace(taskID), func(ctx context.Context, task domaindelivery.ExecutionTask) error {
		if subtle.ConstantTimeCompare([]byte(uploadTokenHash(callbackToken)), []byte(uploadTokenHash(task.CallbackToken))) != 1 {
			return apperrors.ErrUnauthorized
		}
		var err error
		ticket, err = s.issueTaskUploadTicket(ctx, task, artifactKind, relativePath, contentType, maxBytes)
		return err
	})
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, uploadAuthorizationError(err)
	}
	return ticket, nil
}

func (s *Service) issueTaskUploadTicket(ctx context.Context, task domaindelivery.ExecutionTask, kind, relativePath, contentType string, maxBytes int64) (domaindelivery.ArtifactUploadTicket, error) {
	if !activeUploadTask(task.Status) {
		return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("%w: execution task is not active", apperrors.ErrConflict)
	}
	if task.TaskKind == "test_plan" && kind == "" {
		kind = "test_report"
	}
	limit := artifactUploadLimit(task.TaskKind, kind)
	if limit == 0 || maxBytes < 0 || maxBytes > limit {
		return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("%w: unsupported artifact kind or upload size", apperrors.ErrInvalidArgument)
	}
	clean, err := validateUploadRelativePath(relativePath)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, err
	}
	if maxBytes == 0 {
		maxBytes = limit
	}
	var random [32]byte
	rand.Read(random[:])
	token := attemptUploadToken(task.CallbackToken, hex.EncodeToString(random[:]))
	now := time.Now().UTC()
	ticket, err := s.uploadTickets.CreateUploadTicket(ctx, domaindelivery.ArtifactUploadTicket{
		ID: uuid.NewString(), ExecutionTaskID: task.ID, ExecutionAttempt: maxInt(task.AttemptCount, 1),
		ReleaseBundleID: task.ReleaseBundleID, ArtifactKind: kind, RelativePath: clean,
		ContentType: firstNonEmpty(contentType, "application/octet-stream"), MaxBytes: maxBytes,
		TokenHash: uploadTokenHash(token), Status: domaindelivery.UploadTicketStatusIssued,
		ExpiresAt: now.Add(DefaultUploadTicketTTL), CreatedAt: now,
	})
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, err
	}
	ticket.UploadURL = "/api/v1/delivery/artifact-uploads/" + ticket.ID
	ticket.UploadToken = token
	return ticket, nil
}

func (s *Service) CompleteUploadTicket(ctx context.Context, ticketID, uploadToken string, body io.Reader) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	if uploadToken == "" {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrUnauthorized
	}
	if s.uploadTickets == nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrServiceUnavailable
	}
	tokenHash := uploadTokenHash(uploadToken)
	issued, err := s.loadIssuedUploadTicket(ctx, strings.TrimSpace(ticketID), tokenHash)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	task, err := s.repo.GetExecutionTask(ctx, issued.ExecutionTaskID)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, uploadAuthorizationError(err)
	}
	if err := validateUploadTask(task, issued, uploadToken); err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	data, digest, err := readArtifactUpload(body, issued.MaxBytes)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	return s.commitArtifactUpload(ctx, issued, uploadToken, data, digest)
}

func (s *Service) commitArtifactUpload(ctx context.Context, issued domaindelivery.ArtifactUploadTicket, uploadToken string, data []byte, digest string) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	ctx, cancel := context.WithDeadline(ctx, issued.ExpiresAt)
	defer cancel()
	var completed domaindelivery.ArtifactUploadTicket
	var artifact domaindelivery.ExecutionArtifact
	var storedKey string
	err := s.repo.WithExecutionTaskForUpdate(ctx, issued.ExecutionTaskID, func(ctx context.Context, task domaindelivery.ExecutionTask) error {
		ticket, err := s.loadIssuedUploadTicket(ctx, issued.ID, uploadTokenHash(uploadToken))
		if err != nil {
			return err
		}
		if err := validateUploadTask(task, ticket, uploadToken); err != nil {
			return err
		}
		artifact, storedKey, err = s.storeTaskUpload(ctx, task, ticket, data, digest)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		ticket.StorageKey, ticket.SizeBytes, ticket.SHA256 = storedKey, artifact.SizeBytes, digest
		ticket.CompletedAt, ticket.ArtifactID = &now, artifact.ID
		completed, err = s.uploadTickets.CompleteUploadTicket(ctx, ticket)
		return err
	})
	if err != nil {
		err = errors.Join(uploadAuthorizationError(err), s.cleanupTaskUpload(ctx, issued, storedKey))
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	return completed, artifact, nil
}

func (s *Service) storeTaskUpload(ctx context.Context, task domaindelivery.ExecutionTask, ticket domaindelivery.ArtifactUploadTicket, data []byte, digest string) (domaindelivery.ExecutionArtifact, string, error) {
	key := fmt.Sprintf("delivery-artifacts/%s/%s/%s", task.ID, ticket.ID, ticket.RelativePath)
	metadata := map[string]any{
		"sizeBytes": int64(len(data)), "contentType": ticket.ContentType, "uploadTicketId": ticket.ID,
		"executionAttempt": ticket.ExecutionAttempt, "sha256": digest,
	}
	key, err := s.putTaskUpload(ctx, ticket.ArtifactKind, key, data, metadata)
	if err != nil {
		return domaindelivery.ExecutionArtifact{}, key, err
	}
	metadata["storageKey"] = key
	now := time.Now().UTC()
	artifact := executionArtifactForTask(task, domaindelivery.ExecutionArtifact{
		ID: ticket.ID, Kind: ticket.ArtifactKind, Name: ticket.RelativePath, Path: ticket.RelativePath,
		Digest: "sha256:" + digest, Ref: key, Status: "completed", SizeBytes: int64(len(data)),
		Metadata: metadata, CreatedAt: now, UpdatedAt: now,
	})
	artifact.Status = "completed"
	artifact.WorkflowRunID = valueAsString(task.Payload["workflowRunId"])
	artifact.WorkflowNodeID = valueAsString(task.Payload["workflowNodeId"])
	artifact, err = s.repo.UpsertExecutionArtifact(ctx, artifact)
	return artifact, key, err
}

func (s *Service) putTaskUpload(ctx context.Context, kind, key string, data []byte, metadata map[string]any) (string, error) {
	if s.uploadStore != nil {
		reader := bytes.NewReader(data)
		_, _, err := s.uploadStore.Put(ctx, "", key, reader)
		if err == nil {
			if reader.Len() != 0 {
				return key, fmt.Errorf("store artifact upload: %w", io.ErrShortWrite)
			}
			return key, nil
		}
		if !errors.Is(err, apperrors.ErrServiceUnavailable) {
			return "", fmt.Errorf("store artifact upload: %w", err)
		}
	}
	if kind != "test_report" {
		return "", fmt.Errorf("%w: artifact object storage is unavailable", apperrors.ErrServiceUnavailable)
	}
	if utf8.Valid(data) && !bytes.ContainsRune(data, 0) {
		metadata["content"] = string(data)
	} else {
		metadata["content"] = base64.StdEncoding.EncodeToString(data)
		metadata["contentEncoding"] = "base64"
	}
	return "", nil
}

func (s *Service) cleanupTaskUpload(ctx context.Context, ticket domaindelivery.ArtifactUploadTicket, key string) error {
	if key == "" {
		return nil
	}
	store, ok := s.uploadStore.(interface {
		Delete(context.Context, string, string) error
	})
	if !ok {
		// Put-only storage reuses the same ticket key when the transaction is retried.
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	// Hold the task lock again so an ambiguous commit or a concurrent retry keeps its object.
	err := s.repo.WithExecutionTaskForUpdate(ctx, ticket.ExecutionTaskID, func(ctx context.Context, _ domaindelivery.ExecutionTask) error {
		current, err := s.uploadTickets.GetUploadTicket(ctx, ticket.ID)
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return err
		}
		if current.Status == domaindelivery.UploadTicketStatusCompleted && current.StorageKey == key {
			return nil
		}
		return store.Delete(ctx, "", key)
	})
	if err != nil {
		return fmt.Errorf("reconcile failed artifact upload: %w", err)
	}
	return nil
}

func (s *Service) loadIssuedUploadTicket(ctx context.Context, id, tokenHash string) (domaindelivery.ArtifactUploadTicket, error) {
	ticket, err := s.uploadTickets.GetUploadTicket(ctx, id)
	if err != nil {
		return ticket, uploadAuthorizationError(err)
	}
	if subtle.ConstantTimeCompare([]byte(tokenHash), []byte(ticket.TokenHash)) != 1 || !time.Now().Before(ticket.ExpiresAt) {
		return ticket, apperrors.ErrUnauthorized
	}
	if ticket.Status != domaindelivery.UploadTicketStatusIssued {
		return ticket, fmt.Errorf("%w: artifact upload ticket is no longer issued", apperrors.ErrConflict)
	}
	return ticket, nil
}

func uploadAuthorizationError(err error) error {
	if errors.Is(err, apperrors.ErrNotFound) {
		return apperrors.ErrUnauthorized
	}
	return err
}

func uploadTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func attemptUploadToken(callbackToken, nonce string) string {
	mac := hmac.New(sha256.New, []byte(callbackToken))
	_, _ = io.WriteString(mac, nonce)
	return nonce + "." + hex.EncodeToString(mac.Sum(nil))
}

func activeUploadTask(status string) bool {
	switch status {
	case "claimed", "running", "dispatching":
		return true
	default:
		return false
	}
}

func artifactUploadLimit(taskKind, artifactKind string) int64 {
	switch taskKind {
	case "test_plan":
		if artifactKind == "test_report" {
			return maxTestReportBytes
		}
	case "build":
		switch artifactKind {
		case "build_artifact", "workspace_file", "package_file", "sbom", "provenance", "signature":
			return maxBuildArtifactBytes
		}
	}
	return 0
}

func validateUploadTask(task domaindelivery.ExecutionTask, ticket domaindelivery.ArtifactUploadTicket, uploadToken string) error {
	if !activeUploadTask(task.Status) || ticket.ExecutionAttempt != maxInt(task.AttemptCount, 1) || ticket.ReleaseBundleID != task.ReleaseBundleID {
		return fmt.Errorf("%w: artifact upload does not belong to the active execution attempt", apperrors.ErrConflict)
	}
	nonce, _, _ := strings.Cut(uploadToken, ".")
	if subtle.ConstantTimeCompare([]byte(attemptUploadToken(task.CallbackToken, nonce)), []byte(uploadToken)) != 1 {
		return apperrors.ErrUnauthorized
	}
	if limit := artifactUploadLimit(task.TaskKind, ticket.ArtifactKind); ticket.MaxBytes < 1 || ticket.MaxBytes > limit {
		return fmt.Errorf("%w: unsupported artifact kind or upload size", apperrors.ErrInvalidArgument)
	}
	clean, err := validateUploadRelativePath(ticket.RelativePath)
	if err != nil || clean != ticket.RelativePath {
		return fmt.Errorf("%w: invalid ticket artifact path", apperrors.ErrInvalidArgument)
	}
	return nil
}

func validateUploadRelativePath(rel string) (string, error) {
	if strings.TrimSpace(rel) == "" || len(rel) > 256 || !utf8.ValidString(rel) || path.IsAbs(rel) ||
		strings.ContainsRune(rel, '\\') || strings.IndexFunc(rel, unicode.IsControl) >= 0 ||
		len(rel) >= 2 && rel[1] == ':' || slices.Contains(strings.Split(rel, "/"), "..") {
		return "", fmt.Errorf("%w: invalid artifact relative path", apperrors.ErrInvalidArgument)
	}
	clean := path.Clean(rel)
	if clean == "." {
		return "", fmt.Errorf("%w: artifact relative path must name a file", apperrors.ErrInvalidArgument)
	}
	return clean, nil
}

func readArtifactUpload(body io.Reader, maxBytes int64) ([]byte, string, error) {
	if body == nil {
		return nil, "", fmt.Errorf("%w: artifact upload body is required", apperrors.ErrInvalidArgument)
	}
	var data bytes.Buffer
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(&data, hash), io.LimitReader(body, maxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("read artifact upload: %w", err)
	}
	if size > maxBytes {
		return nil, "", fmt.Errorf("%w: artifact exceeds ticket maxBytes", apperrors.ErrInvalidArgument)
	}
	return data.Bytes(), hex.EncodeToString(hash.Sum(nil)), nil
}
