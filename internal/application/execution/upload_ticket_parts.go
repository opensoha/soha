package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type uploadTicketPartRecorder interface {
	RecordUploadTicketPart(context.Context, string, domaindelivery.ArtifactUploadPart) (domaindelivery.ArtifactUploadTicket, error)
}

type chunkedArtifactStorage interface {
	artifactObjectDeleter
	Open(context.Context, string, string) (io.ReadCloser, error)
}

type completedUploadArtifactReader interface {
	GetExecutionArtifact(context.Context, string) (domaindelivery.ExecutionArtifact, error)
}

func (s *Service) UploadTicketPart(ctx context.Context, ticketID, uploadToken string, partNumber int, body io.Reader) (domaindelivery.ArtifactUploadTicket, error) {
	issued, err := s.authorizeUpload(ctx, ticketID, uploadToken)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, err
	}
	if issued.UploadMode != domaindelivery.UploadModeChunked || body == nil || partNumber < 1 || partNumber > maxChunkParts ||
		(issued.ExpectedPartCount > 0 && partNumber > issued.ExpectedPartCount) {
		return domaindelivery.ArtifactUploadTicket{}, fmt.Errorf("%w: invalid chunked upload part", apperrors.ErrInvalidArgument)
	}
	recorder, ok := s.uploadTickets.(uploadTicketPartRecorder)
	if !ok || s.artifactUploadStorage() == nil {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrServiceUnavailable
	}
	ctx, cancel := context.WithDeadline(ctx, issued.ExpiresAt)
	defer cancel()
	upload, err := s.stageUploadPart(ctx, issued, partNumber, body)
	if err != nil {
		s.cleanupExpiredUploadParts(ctx, issued)
		return domaindelivery.ArtifactUploadTicket{}, errors.Join(err, s.cleanupTaskUpload(ctx, issued, upload.attemptedKey))
	}
	var updated domaindelivery.ArtifactUploadTicket
	repeated := false
	err = s.withActiveUpload(ctx, issued, uploadToken, func(ctx context.Context, _ domaindelivery.ExecutionTask, ticket domaindelivery.ArtifactUploadTicket) error {
		for _, part := range ticket.UploadedParts {
			if part.PartNumber == partNumber {
				updated = ticket
				repeated = true
				if upload.size != part.SizeBytes || upload.digest != part.SHA256 {
					return conflictingUploadPart()
				}
				return nil
			}
		}
		if upload.key == "" {
			return fmt.Errorf("%w: recorded artifact upload part changed", apperrors.ErrConflict)
		}
		var err error
		updated, err = recorder.RecordUploadTicketPart(ctx, ticket.ID, domaindelivery.ArtifactUploadPart{
			PartNumber: partNumber, StorageKey: upload.key, SHA256: upload.digest, SizeBytes: upload.size, UploadedAt: time.Now().UTC(),
		})
		return err
	})
	if err != nil {
		s.cleanupExpiredUploadParts(ctx, issued)
		return domaindelivery.ArtifactUploadTicket{}, errors.Join(err, s.cleanupTaskUpload(ctx, issued, upload.attemptedKey))
	}
	if repeated {
		return updated, s.cleanupTaskUpload(ctx, issued, upload.attemptedKey)
	}
	return updated, nil
}

func (s *Service) stageUploadPart(ctx context.Context, ticket domaindelivery.ArtifactUploadTicket, partNumber int, body io.Reader) (storedArtifactUpload, error) {
	limit := ticket.MaxBytes
	for _, part := range ticket.UploadedParts {
		if part.PartNumber == partNumber {
			return storedArtifactUpload{size: part.SizeBytes, digest: part.SHA256}, matchRepeatedUploadPart(body, part)
		}
		limit -= part.SizeBytes
	}
	if limit < 1 {
		return storedArtifactUpload{}, fmt.Errorf("%w: artifact parts exceed ticket maxBytes", apperrors.ErrInvalidArgument)
	}
	key := fmt.Sprintf("delivery-artifact-parts/%s/%s/part-%06d/%s", ticket.ExecutionTaskID, ticket.ID, partNumber, uuid.NewString())
	return s.storeArtifactStream(ctx, ticket, key, body, min(limit, maxChunkPartBytes), false)
}

func conflictingUploadPart() error {
	return fmt.Errorf("%w: artifact upload part has already been written with different content", apperrors.ErrConflict)
}

func matchRepeatedUploadPart(body io.Reader, part domaindelivery.ArtifactUploadPart) error {
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(body, part.SizeBytes+1))
	if err != nil {
		return fmt.Errorf("read repeated artifact upload part: %w", err)
	}
	if size != part.SizeBytes || hex.EncodeToString(hash.Sum(nil)) != part.SHA256 {
		return conflictingUploadPart()
	}
	return nil
}

func (s *Service) CompleteChunkedUploadTicket(ctx context.Context, ticketID, uploadToken string) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	if uploadToken == "" {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrUnauthorized
	}
	if s.uploadTickets == nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrServiceUnavailable
	}
	tokenHash := uploadTokenHash(uploadToken)
	issued, err := s.loadUploadTicket(ctx, strings.TrimSpace(ticketID), tokenHash)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	if issued.UploadMode != domaindelivery.UploadModeChunked {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, fmt.Errorf("%w: chunked upload ticket is required", apperrors.ErrInvalidArgument)
	}
	if issued.Status == domaindelivery.UploadTicketStatusCompleted {
		return s.completedChunkedUpload(ctx, issued)
	}
	if !time.Now().Before(issued.ExpiresAt) {
		s.cleanupExpiredUploadParts(ctx, issued)
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrUnauthorized
	}
	if issued.Status != domaindelivery.UploadTicketStatusIssued {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrConflict
	}
	store, ok := s.artifactUploadStorage().(chunkedArtifactStorage)
	if !ok {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrServiceUnavailable
	}
	return s.completeIssuedChunkedUpload(ctx, issued, uploadToken, store)
}

func (s *Service) completeIssuedChunkedUpload(ctx context.Context, issued domaindelivery.ArtifactUploadTicket, uploadToken string, store chunkedArtifactStorage) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	task, err := s.repo.GetExecutionTask(ctx, issued.ExecutionTaskID)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, uploadAuthorizationError(err)
	}
	if err := validateUploadTask(task, issued, uploadToken); err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	streamCtx, cancel := context.WithDeadline(ctx, issued.ExpiresAt)
	defer cancel()
	upload, err := s.assembleUploadParts(streamCtx, store, issued)
	if err == nil {
		completed, artifact, err := s.commitArtifactUpload(ctx, issued, uploadToken, upload)
		if err == nil {
			go cleanupStagedUploadParts(context.WithoutCancel(ctx), store, completed)
			return completed, artifact, nil
		}
		return s.recoverChunkedUpload(ctx, issued, err)
	}
	err = errors.Join(err, s.cleanupTaskUpload(ctx, issued, upload.attemptedKey))
	return s.recoverChunkedUpload(ctx, issued, err)
}

func (s *Service) recoverChunkedUpload(ctx context.Context, issued domaindelivery.ArtifactUploadTicket, err error) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	current, readErr := s.uploadTickets.GetUploadTicket(readCtx, issued.ID)
	if readErr == nil && current.Status == domaindelivery.UploadTicketStatusCompleted {
		if store, ok := s.artifactUploadStorage().(artifactObjectDeleter); ok {
			go cleanupStagedUploadParts(context.WithoutCancel(ctx), store, current)
		}
		return s.completedChunkedUpload(readCtx, current)
	}
	s.cleanupExpiredUploadParts(ctx, current)
	return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
}

func (s *Service) completedChunkedUpload(ctx context.Context, ticket domaindelivery.ArtifactUploadTicket) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	reader, ok := s.repo.(completedUploadArtifactReader)
	if !ok {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrServiceUnavailable
	}
	artifact, err := reader.GetExecutionArtifact(ctx, ticket.ArtifactID)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	if artifact.ID != ticket.ArtifactID || artifact.ExecutionTaskID != ticket.ExecutionTaskID {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, fmt.Errorf("%w: completed upload does not match its artifact", apperrors.ErrConflict)
	}
	return ticket, artifact, nil
}

func (s *Service) assembleUploadParts(ctx context.Context, store chunkedArtifactStorage, ticket domaindelivery.ArtifactUploadTicket) (storedArtifactUpload, error) {
	parts, size, err := orderedUploadParts(ticket)
	if err != nil {
		return storedArtifactUpload{}, err
	}
	reader := &uploadPartsReader{ctx: ctx, storage: store, integrationID: ticket.StorageIntegrationID, remaining: parts}
	defer func() { _ = reader.closePart() }()
	upload, err := s.storeArtifactStream(ctx, ticket, artifactUploadKey(ticket), reader, size, false)
	if err == nil && upload.size != size {
		err = fmt.Errorf("assembled artifact size does not match uploaded parts")
	}
	return upload, err
}

func orderedUploadParts(ticket domaindelivery.ArtifactUploadTicket) ([]domaindelivery.ArtifactUploadPart, int64, error) {
	parts := slices.Clone(ticket.UploadedParts)
	if len(parts) == 0 || len(parts) > maxChunkParts || (ticket.ExpectedPartCount > 0 && len(parts) != ticket.ExpectedPartCount) {
		return nil, 0, fmt.Errorf("%w: chunked upload does not have the required number of parts", apperrors.ErrInvalidArgument)
	}
	slices.SortFunc(parts, func(a, b domaindelivery.ArtifactUploadPart) int {
		return a.PartNumber - b.PartNumber
	})
	var size int64
	for i, part := range parts {
		if part.PartNumber != i+1 || part.StorageKey == "" || part.SizeBytes < 1 || part.SizeBytes > maxChunkPartBytes || part.SizeBytes > ticket.MaxBytes-size {
			return nil, 0, fmt.Errorf("%w: invalid or non-contiguous artifact upload parts", apperrors.ErrInvalidArgument)
		}
		size += part.SizeBytes
	}
	return parts, size, nil
}

func (s *Service) cleanupExpiredUploadParts(ctx context.Context, ticket domaindelivery.ArtifactUploadTicket) {
	if ticket.UploadMode != domaindelivery.UploadModeChunked || ticket.Status != domaindelivery.UploadTicketStatusIssued || time.Now().Before(ticket.ExpiresAt) {
		return
	}
	if store, ok := s.artifactUploadStorage().(artifactObjectDeleter); ok {
		cleanupStagedUploadParts(context.WithoutCancel(ctx), store, ticket)
	}
}

func cleanupStagedUploadParts(ctx context.Context, store artifactObjectDeleter, ticket domaindelivery.ArtifactUploadTicket) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	for _, part := range ticket.UploadedParts {
		if ctx.Err() != nil {
			return
		}
		if err := store.Delete(ctx, ticket.StorageIntegrationID, part.StorageKey); err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			slog.WarnContext(ctx, "artifact upload staging part cleanup failed", "ticketId", ticket.ID, "partNumber", part.PartNumber)
		}
	}
}

type uploadPartsReader struct {
	ctx           context.Context
	storage       chunkedArtifactStorage
	integrationID string
	remaining     []domaindelivery.ArtifactUploadPart
	body          io.ReadCloser
	stream        io.Reader
	hash          hash.Hash
	count         uploadByteCount
}

func (r *uploadPartsReader) Read(dst []byte) (int, error) {
	for len(r.remaining) > 0 {
		part := r.remaining[0]
		if r.body == nil {
			if err := r.openPart(part); err != nil {
				return 0, err
			}
		}
		n, err := r.stream.Read(dst)
		if int64(r.count) > part.SizeBytes {
			return n, fmt.Errorf("staged upload part %d exceeds its recorded size", part.PartNumber)
		}
		if !errors.Is(err, io.EOF) {
			return n, err
		}
		closeErr := r.closePart()
		if int64(r.count) != part.SizeBytes || hex.EncodeToString(r.hash.Sum(nil)) != part.SHA256 {
			return n, fmt.Errorf("staged upload part %d differs from its recorded size or checksum", part.PartNumber)
		}
		r.remaining = r.remaining[1:]
		if n > 0 || closeErr != nil {
			return n, closeErr
		}
	}
	return 0, io.EOF
}

func (r *uploadPartsReader) openPart(part domaindelivery.ArtifactUploadPart) error {
	body, err := r.storage.Open(r.ctx, r.integrationID, part.StorageKey)
	if err != nil {
		return fmt.Errorf("open staged upload part %d: %w", part.PartNumber, err)
	}
	r.body = body
	r.hash = sha256.New()
	r.count = 0
	r.stream = io.TeeReader(io.LimitReader(body, part.SizeBytes+1), io.MultiWriter(r.hash, &r.count))
	return nil
}

func (r *uploadPartsReader) closePart() error {
	if r.body == nil {
		return nil
	}
	err := r.body.Close()
	r.body = nil
	return err
}
