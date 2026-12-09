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
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	DefaultUploadTicketTTL = 15 * time.Minute
	maxTestReportBytes     = 4 << 20
	maxBuildArtifactBytes  = 2 << 30
	maxChunkPartBytes      = 64 << 20
	maxChunkParts          = 1000
)

type ArtifactUploadTicketRepository interface {
	CreateUploadTicket(context.Context, domaindelivery.ArtifactUploadTicket) (domaindelivery.ArtifactUploadTicket, error)
	GetUploadTicket(context.Context, string) (domaindelivery.ArtifactUploadTicket, error)
	CompleteUploadTicket(context.Context, domaindelivery.ArtifactUploadTicket) (domaindelivery.ArtifactUploadTicket, error)
}

type ArtifactObjectStorage interface {
	Put(ctx context.Context, integrationID, key string, content io.Reader) (int64, string, error)
}

type artifactUploadStorageConfig struct {
	ArtifactObjectStorage
	resolveDefault func(context.Context) (string, error)
}

func (s *Service) SetUploadTicketRepository(repo ArtifactUploadTicketRepository) {
	s.uploadTickets = repo
}

func (s *Service) SetUploadTicketStorage(store ArtifactObjectStorage) {
	if config, ok := s.uploadStore.(artifactUploadStorageConfig); ok {
		s.uploadStore = artifactUploadStorageConfig{ArtifactObjectStorage: store, resolveDefault: config.resolveDefault}
	} else {
		s.uploadStore = store
	}
}

func (s *Service) SetDefaultArtifactStorageResolver(resolve func(context.Context) (string, error)) {
	store := s.artifactUploadStorage()
	if resolve == nil {
		s.uploadStore = store
		return
	}
	s.uploadStore = artifactUploadStorageConfig{ArtifactObjectStorage: store, resolveDefault: resolve}
}

func (s *Service) artifactUploadStorage() ArtifactObjectStorage {
	if config, ok := s.uploadStore.(artifactUploadStorageConfig); ok {
		return config.ArtifactObjectStorage
	}
	return s.uploadStore
}

type UploadTicketOptions struct {
	ArtifactKind         string
	RelativePath         string
	ContentType          string
	StorageIntegrationID string
	UploadMode           string
	MaxBytes             int64
	ExpectedPartCount    int
	FileMetadata         map[string]string
}

func (s *Service) IssueUploadTicketForTask(ctx context.Context, taskID, callbackToken, artifactKind, relativePath, contentType string, maxBytes int64) (domaindelivery.ArtifactUploadTicket, error) {
	return s.IssueUploadTicketWithOptions(ctx, taskID, callbackToken, UploadTicketOptions{
		ArtifactKind: artifactKind, RelativePath: relativePath, ContentType: contentType, MaxBytes: maxBytes,
		UploadMode: domaindelivery.UploadModeSingle,
	})
}

func (s *Service) IssueUploadTicketWithOptions(ctx context.Context, taskID, callbackToken string, opts UploadTicketOptions) (domaindelivery.ArtifactUploadTicket, error) {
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
		ticket, err = s.issueTaskUploadTicket(ctx, task, opts)
		return err
	})
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, uploadAuthorizationError(err)
	}
	return ticket, nil
}

func (s *Service) issueTaskUploadTicket(ctx context.Context, task domaindelivery.ExecutionTask, opts UploadTicketOptions) (domaindelivery.ArtifactUploadTicket, error) {
	if !activeUploadTask(task.Status) {
		return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("%w: execution task is not active", apperrors.ErrConflict)
	}
	opts, err := normalizeUploadOptions(task, opts)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, err
	}
	if err := s.checkTaskUploadBudget(ctx, task, opts.MaxBytes); err != nil {
		return domaindelivery.ArtifactUploadTicket{}, err
	}
	if config, ok := s.uploadStore.(artifactUploadStorageConfig); ok && opts.StorageIntegrationID == "" {
		id, err := config.resolveDefault(ctx)
		if err != nil {
			if opts.ArtifactKind != "test_report" || (!errors.Is(err, apperrors.ErrServiceUnavailable) && !errors.Is(err, apperrors.ErrNotFound)) {
				return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("resolve default artifact storage: %w", err)
			}
		} else {
			opts.StorageIntegrationID = strings.TrimSpace(id)
			if opts.StorageIntegrationID == "" && opts.ArtifactKind != "test_report" {
				return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("%w: default artifact storage integration is unspecified", apperrors.ErrServiceUnavailable)
			}
		}
	}
	var random [32]byte
	rand.Read(random[:])
	token := attemptUploadToken(task.CallbackToken, hex.EncodeToString(random[:]))
	now := time.Now().UTC()
	ticket, err := s.uploadTickets.CreateUploadTicket(ctx, domaindelivery.ArtifactUploadTicket{
		ID: uuid.NewString(), ExecutionTaskID: task.ID, ExecutionAttempt: maxInt(task.AttemptCount, 1),
		ReleaseBundleID: task.ReleaseBundleID, ArtifactKind: opts.ArtifactKind, RelativePath: opts.RelativePath,
		ContentType: firstNonEmpty(opts.ContentType, "application/octet-stream"), MaxBytes: opts.MaxBytes,
		StorageIntegrationID: opts.StorageIntegrationID, UploadMode: opts.UploadMode,
		ExpectedPartCount: opts.ExpectedPartCount, FileMetadata: opts.FileMetadata,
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

func (s *Service) checkTaskUploadBudget(ctx context.Context, task domaindelivery.ExecutionTask, requested int64) error {
	outputKind := buildOutputKind(task)
	if task.TaskKind != "build" || !domainapp.IsNonOCIOutputKind(outputKind) || task.Payload["artifactUploadPlan"] == nil {
		return nil
	}
	spec, err := artifactUploadSpec(task, outputKind)
	if err != nil {
		return err
	}
	lister, ok := s.uploadTickets.(buildUploadTicketLister)
	if !ok {
		return fmt.Errorf("%w: build artifact upload quota is unavailable", apperrors.ErrServiceUnavailable)
	}
	tickets, err := lister.ListUploadTicketsByTask(ctx, task.ID, maxInt(task.AttemptCount, 1))
	if err != nil {
		return fmt.Errorf("list artifact uploads for quota: %w", err)
	}
	remaining := spec.MaxTotalBytes - requested
	now := time.Now()
	for _, ticket := range tickets {
		switch ticket.Status {
		case domaindelivery.UploadTicketStatusCompleted:
			remaining -= max(ticket.SizeBytes, 0)
		case domaindelivery.UploadTicketStatusIssued:
			if now.Before(ticket.ExpiresAt) {
				remaining -= max(ticket.MaxBytes, 0)
			}
		}
		if remaining < 0 {
			return fmt.Errorf("%w: artifact uploads exceed the execution attempt maxTotalBytes", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func normalizeUploadOptions(task domaindelivery.ExecutionTask, opts UploadTicketOptions) (UploadTicketOptions, error) {
	if task.TaskKind == "test_plan" && opts.ArtifactKind == "" {
		opts.ArtifactKind = "test_report"
	}
	limit := artifactUploadLimit(task.TaskKind, opts.ArtifactKind)
	if limit == 0 || opts.MaxBytes < 0 || opts.MaxBytes > limit {
		return opts, fmt.Errorf("%w: unsupported artifact kind or upload size", apperrors.ErrInvalidArgument)
	}
	clean, err := validateUploadRelativePath(opts.RelativePath)
	if err != nil {
		return opts, err
	}
	opts.RelativePath = clean
	opts.UploadMode = firstNonEmpty(opts.UploadMode, domaindelivery.UploadModeSingle)
	opts.StorageIntegrationID = strings.TrimSpace(opts.StorageIntegrationID)
	switch opts.UploadMode {
	case domaindelivery.UploadModeSingle:
		if opts.ExpectedPartCount != 0 {
			return opts, fmt.Errorf("%w: single uploads do not accept expectedPartCount", apperrors.ErrInvalidArgument)
		}
	case domaindelivery.UploadModeChunked:
		if opts.ArtifactKind == "test_report" || opts.ExpectedPartCount < 0 || opts.ExpectedPartCount > maxChunkParts {
			return opts, fmt.Errorf("%w: unsupported chunked upload kind or part count", apperrors.ErrInvalidArgument)
		}
	default:
		return opts, fmt.Errorf("%w: unsupported artifact upload mode", apperrors.ErrInvalidArgument)
	}
	if err := constrainBuildUploadOptions(task, &opts, &limit); err != nil {
		return opts, err
	}
	if opts.MaxBytes == 0 {
		opts.MaxBytes = limit
	}
	return opts, nil
}

func constrainBuildUploadOptions(task domaindelivery.ExecutionTask, opts *UploadTicketOptions, limit *int64) error {
	outputKind := buildOutputKind(task)
	if task.TaskKind != "build" || !domainapp.IsNonOCIOutputKind(outputKind) || task.Payload["artifactUploadPlan"] == nil {
		return nil
	}
	spec, err := artifactUploadSpec(task, outputKind)
	if err != nil {
		return err
	}
	if !matchesArtifactOutputPath(spec.OutputPaths, opts.RelativePath) {
		return fmt.Errorf("%w: artifact path does not match artifactUploadPlan.outputPaths", apperrors.ErrInvalidArgument)
	}
	if spec.StorageIntegrationID != "" && opts.StorageIntegrationID != "" && opts.StorageIntegrationID != spec.StorageIntegrationID {
		return fmt.Errorf("%w: artifact storage integration does not match the execution plan", apperrors.ErrInvalidArgument)
	}
	opts.StorageIntegrationID = firstNonEmpty(spec.StorageIntegrationID, opts.StorageIntegrationID)
	*limit = min(*limit, spec.MaxTotalBytes)
	if opts.MaxBytes > *limit {
		return fmt.Errorf("%w: artifact exceeds the build upload limit", apperrors.ErrInvalidArgument)
	}
	return nil
}

type storedArtifactUpload struct {
	key, digest  string
	attemptedKey string
	size         int64
	inline       []byte
}

type artifactObjectDeleter interface {
	Delete(context.Context, string, string) error
}

func (s *Service) CompleteUploadTicket(ctx context.Context, ticketID, uploadToken string, body io.Reader) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	issued, err := s.authorizeUpload(ctx, ticketID, uploadToken)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	if issued.UploadMode == domaindelivery.UploadModeChunked || body == nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, fmt.Errorf("%w: single upload requires a single ticket and body", apperrors.ErrInvalidArgument)
	}
	isReport := issued.ArtifactKind == "test_report"
	if isReport && s.artifactUploadStorage() == nil {
		data, digest, err := readArtifactUpload(body, issued.MaxBytes)
		if err != nil {
			return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
		}
		upload := storedArtifactUpload{digest: digest, size: int64(len(data)), inline: data}
		return s.commitArtifactUpload(ctx, issued, uploadToken, upload)
	}
	ctx, cancel := context.WithDeadline(ctx, issued.ExpiresAt)
	defer cancel()
	upload, err := s.storeArtifactStream(ctx, issued, artifactUploadKey(issued), body, issued.MaxBytes, isReport)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, errors.Join(err, s.cleanupTaskUpload(ctx, issued, upload.attemptedKey))
	}
	return s.commitArtifactUpload(ctx, issued, uploadToken, upload)
}

func (s *Service) authorizeUpload(ctx context.Context, ticketID, uploadToken string) (domaindelivery.ArtifactUploadTicket, error) {
	if uploadToken == "" {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrUnauthorized
	}
	if s.uploadTickets == nil {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrServiceUnavailable
	}
	ticket, err := s.loadIssuedUploadTicket(ctx, strings.TrimSpace(ticketID), uploadTokenHash(uploadToken))
	if err != nil {
		s.cleanupExpiredUploadParts(ctx, ticket)
		return ticket, err
	}
	task, err := s.repo.GetExecutionTask(ctx, ticket.ExecutionTaskID)
	if err != nil {
		return ticket, uploadAuthorizationError(err)
	}
	return ticket, validateUploadTask(task, ticket, uploadToken)
}

func (s *Service) withActiveUpload(ctx context.Context, issued domaindelivery.ArtifactUploadTicket, uploadToken string, apply func(context.Context, domaindelivery.ExecutionTask, domaindelivery.ArtifactUploadTicket) error) error {
	ctx, cancel := context.WithDeadline(ctx, issued.ExpiresAt)
	defer cancel()
	err := s.repo.WithExecutionTaskForUpdate(ctx, issued.ExecutionTaskID, func(ctx context.Context, task domaindelivery.ExecutionTask) error {
		ticket, err := s.loadIssuedUploadTicket(ctx, issued.ID, uploadTokenHash(uploadToken))
		if err != nil {
			return err
		}
		if err := validateUploadTask(task, ticket, uploadToken); err != nil {
			return err
		}
		return apply(ctx, task, ticket)
	})
	return uploadAuthorizationError(err)
}

func (s *Service) commitArtifactUpload(ctx context.Context, issued domaindelivery.ArtifactUploadTicket, uploadToken string, upload storedArtifactUpload) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	var completed domaindelivery.ArtifactUploadTicket
	var artifact domaindelivery.ExecutionArtifact
	err := s.withActiveUpload(ctx, issued, uploadToken, func(ctx context.Context, task domaindelivery.ExecutionTask, ticket domaindelivery.ArtifactUploadTicket) error {
		if !slices.Equal(ticket.UploadedParts, issued.UploadedParts) {
			return fmt.Errorf("%w: artifact upload parts changed during assembly", apperrors.ErrConflict)
		}
		var err error
		artifact, err = s.repo.UpsertExecutionArtifact(ctx, uploadedExecutionArtifact(task, ticket, upload))
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		ticket.StorageKey, ticket.SizeBytes, ticket.SHA256 = upload.key, upload.size, upload.digest
		ticket.CompletedAt, ticket.ArtifactID = &now, artifact.ID
		completed, err = s.uploadTickets.CompleteUploadTicket(ctx, ticket)
		return err
	})
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, errors.Join(err, s.cleanupTaskUpload(ctx, issued, upload.attemptedKey))
	}
	if upload.attemptedKey != "" && completed.StorageKey == "" {
		// The test report was persisted inline after object storage became unavailable.
		_ = s.cleanupTaskUpload(ctx, issued, upload.attemptedKey)
	}
	return completed, artifact, nil
}

func artifactUploadKey(ticket domaindelivery.ArtifactUploadTicket) string {
	return fmt.Sprintf("delivery-artifacts/%s/%s/%s/%s", ticket.ExecutionTaskID, ticket.ID, uuid.NewString(), ticket.RelativePath)
}

func uploadedExecutionArtifact(task domaindelivery.ExecutionTask, ticket domaindelivery.ArtifactUploadTicket, upload storedArtifactUpload) domaindelivery.ExecutionArtifact {
	metadata := map[string]any{
		"sizeBytes": upload.size, "contentType": ticket.ContentType, "uploadTicketId": ticket.ID,
		"executionAttempt": ticket.ExecutionAttempt, "sha256": upload.digest, "storageKey": upload.key,
		"storageIntegrationId": ticket.StorageIntegrationID,
	}
	if upload.key == "" {
		if utf8.Valid(upload.inline) && !bytes.ContainsRune(upload.inline, 0) {
			metadata["content"] = string(upload.inline)
		} else {
			metadata["content"] = base64.StdEncoding.EncodeToString(upload.inline)
			metadata["contentEncoding"] = "base64"
		}
	}
	if len(ticket.FileMetadata) > 0 {
		metadata["fileMetadata"] = ticket.FileMetadata
	}
	now := time.Now().UTC()
	artifact := executionArtifactForTask(task, domaindelivery.ExecutionArtifact{
		ID: ticket.ID, Kind: ticket.ArtifactKind, Name: ticket.RelativePath, Path: ticket.RelativePath,
		Digest: "sha256:" + upload.digest, Ref: upload.key, Status: "completed", SizeBytes: upload.size,
		Metadata: metadata, CreatedAt: now, UpdatedAt: now,
	})
	artifact.Status = "completed"
	artifact.WorkflowRunID = valueAsString(task.Payload["workflowRunId"])
	artifact.WorkflowNodeID = valueAsString(task.Payload["workflowNodeId"])
	return artifact
}

type uploadByteCount int64

func (count *uploadByteCount) Write(data []byte) (int, error) {
	*count += uploadByteCount(len(data))
	return len(data), nil
}

func (s *Service) storeArtifactStream(ctx context.Context, ticket domaindelivery.ArtifactUploadTicket, key string, body io.Reader, limit int64, inlineFallback bool) (storedArtifactUpload, error) {
	store := s.artifactUploadStorage()
	if store == nil {
		return storedArtifactUpload{}, fmt.Errorf("%w: artifact object storage is unavailable", apperrors.ErrServiceUnavailable)
	}
	hash := sha256.New()
	var count uploadByteCount
	var inline bytes.Buffer
	writer := io.MultiWriter(hash, &count)
	if inlineFallback {
		writer = io.MultiWriter(writer, &inline)
	}
	stream := io.TeeReader(io.LimitReader(body, limit+1), writer)
	result := storedArtifactUpload{attemptedKey: key}
	_, _, err := store.Put(ctx, ticket.StorageIntegrationID, key, stream)
	if inlineFallback && errors.Is(err, apperrors.ErrServiceUnavailable) {
		key = ""
		_, err = io.Copy(io.Discard, stream)
	}
	if int64(count) > limit {
		return result, fmt.Errorf("%w: artifact exceeds ticket maxBytes", apperrors.ErrInvalidArgument)
	}
	if err != nil {
		return result, fmt.Errorf("store artifact upload: %w", err)
	}
	if count == 0 {
		return result, fmt.Errorf("%w: artifact body must be non-empty", apperrors.ErrInvalidArgument)
	}
	if key != "" {
		if err := verifyStoredUploadStream(stream, int64(count), limit); err != nil {
			return result, err
		}
	}
	result.key, result.digest, result.size = key, hex.EncodeToString(hash.Sum(nil)), int64(count)
	result.inline = inline.Bytes()
	return result, nil
}

func verifyStoredUploadStream(stream io.Reader, stored, limit int64) error {
	var unread [1]byte
	n, err := io.ReadFull(stream, unread[:])
	switch {
	case stored == 0 || stored+int64(n) > limit:
		return fmt.Errorf("%w: artifact body must be non-empty and within ticket maxBytes", apperrors.ErrInvalidArgument)
	case n != 0:
		return fmt.Errorf("store artifact upload: %w", io.ErrShortWrite)
	case !errors.Is(err, io.EOF):
		return fmt.Errorf("read artifact upload: %w", err)
	default:
		return nil
	}
}

func (s *Service) cleanupTaskUpload(ctx context.Context, ticket domaindelivery.ArtifactUploadTicket, key string) error {
	store, ok := s.artifactUploadStorage().(artifactObjectDeleter)
	if key == "" || !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	// Read under the task lock to settle an ambiguous commit before deleting the private object.
	retained := false
	err := s.repo.WithExecutionTaskForUpdate(ctx, ticket.ExecutionTaskID, func(ctx context.Context, _ domaindelivery.ExecutionTask) error {
		current, err := s.uploadTickets.GetUploadTicket(ctx, ticket.ID)
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return err
		}
		if current.Status == domaindelivery.UploadTicketStatusCompleted && current.StorageKey == key {
			retained = true
			return nil
		}
		for _, part := range current.UploadedParts {
			if part.StorageKey == key {
				retained = true
				return nil
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
		return fmt.Errorf("reconcile failed artifact upload: %w", err)
	}
	if !retained {
		if err := store.Delete(ctx, ticket.StorageIntegrationID, key); err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return fmt.Errorf("delete uncommitted artifact upload: %w", err)
		}
	}
	return nil
}

func (s *Service) loadIssuedUploadTicket(ctx context.Context, id, tokenHash string) (domaindelivery.ArtifactUploadTicket, error) {
	ticket, err := s.loadUploadTicket(ctx, id, tokenHash)
	if err != nil {
		return ticket, err
	}
	if !time.Now().Before(ticket.ExpiresAt) {
		return ticket, apperrors.ErrUnauthorized
	}
	if ticket.Status != domaindelivery.UploadTicketStatusIssued {
		return ticket, fmt.Errorf("%w: artifact upload ticket is no longer issued", apperrors.ErrConflict)
	}
	return ticket, nil
}

func (s *Service) loadUploadTicket(ctx context.Context, id, tokenHash string) (domaindelivery.ArtifactUploadTicket, error) {
	ticket, err := s.uploadTickets.GetUploadTicket(ctx, id)
	if err != nil {
		return ticket, uploadAuthorizationError(err)
	}
	if subtle.ConstantTimeCompare([]byte(tokenHash), []byte(ticket.TokenHash)) != 1 {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrUnauthorized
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
