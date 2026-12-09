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
	"time"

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
	if !ok || s.uploadStore == nil {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrServiceUnavailable
	}

	var updated domaindelivery.ArtifactUploadTicket
	var writtenKey string
	err = s.withActiveUpload(ctx, issued, uploadToken, func(ctx context.Context, _ domaindelivery.ExecutionTask, ticket domaindelivery.ArtifactUploadTicket) error {
		limit := ticket.MaxBytes
		for _, part := range ticket.UploadedParts {
			if part.PartNumber == partNumber {
				updated = ticket
				return matchRepeatedUploadPart(body, part)
			}
			limit -= part.SizeBytes
		}
		if limit < 1 {
			return fmt.Errorf("%w: artifact parts exceed ticket maxBytes", apperrors.ErrInvalidArgument)
		}
		writtenKey = fmt.Sprintf("delivery-artifact-parts/%s/%s/part-%06d", ticket.ExecutionTaskID, ticket.ID, partNumber)
		stored, err := s.storeArtifactStream(ctx, ticket, writtenKey, body, min(limit, maxChunkPartBytes), false)
		if err != nil {
			return err
		}
		updated, err = recorder.RecordUploadTicketPart(ctx, ticket.ID, domaindelivery.ArtifactUploadPart{
			PartNumber: partNumber, StorageKey: stored.key, SHA256: stored.digest, SizeBytes: stored.size, UploadedAt: time.Now().UTC(),
		})
		return err
	})
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, errors.Join(err, s.cleanupTaskUpload(ctx, issued, writtenKey))
	}
	return updated, nil
}

func matchRepeatedUploadPart(body io.Reader, part domaindelivery.ArtifactUploadPart) error {
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(body, part.SizeBytes+1))
	if err != nil {
		return fmt.Errorf("read repeated artifact upload part: %w", err)
	}
	if size != part.SizeBytes || hex.EncodeToString(hash.Sum(nil)) != part.SHA256 {
		return fmt.Errorf("%w: artifact upload part has already been written with different content", apperrors.ErrConflict)
	}
	return nil
}

func (s *Service) CompleteChunkedUploadTicket(ctx context.Context, ticketID, uploadToken string) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	issued, err := s.authorizeUpload(ctx, ticketID, uploadToken)
	if err != nil {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, err
	}
	if issued.UploadMode != domaindelivery.UploadModeChunked {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, fmt.Errorf("%w: chunked upload ticket is required", apperrors.ErrInvalidArgument)
	}
	store, ok := s.uploadStore.(chunkedArtifactStorage)
	if !ok {
		return domaindelivery.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrServiceUnavailable
	}
	completed, artifact, err := s.commitArtifactUpload(ctx, issued, uploadToken, storedArtifactUpload{}, func(ctx context.Context, ticket domaindelivery.ArtifactUploadTicket) (storedArtifactUpload, error) {
		return s.assembleUploadParts(ctx, store, ticket)
	})
	s.cleanupCompletedUploadParts(ctx, store, issued, completed)
	return completed, artifact, err
}

func (s *Service) assembleUploadParts(ctx context.Context, store chunkedArtifactStorage, ticket domaindelivery.ArtifactUploadTicket) (storedArtifactUpload, error) {
	parts, size, err := orderedUploadParts(ticket)
	if err != nil {
		return storedArtifactUpload{}, err
	}
	reader := &uploadPartsReader{ctx: ctx, storage: store, integrationID: ticket.StorageIntegrationID, remaining: parts}
	defer reader.closePart()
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

func (s *Service) cleanupCompletedUploadParts(ctx context.Context, store chunkedArtifactStorage, issued, completed domaindelivery.ArtifactUploadTicket) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if completed.ID == "" {
		// An error from commit can still mean the transaction reached PostgreSQL.
		current, err := s.uploadTickets.GetUploadTicket(ctx, issued.ID)
		if err != nil || current.Status != domaindelivery.UploadTicketStatusCompleted {
			return
		}
		completed = current
	}
	for _, part := range completed.UploadedParts {
		if err := store.Delete(ctx, completed.StorageIntegrationID, part.StorageKey); err != nil {
			slog.WarnContext(ctx, "artifact upload staging part cleanup failed", "ticketId", completed.ID, "partNumber", part.PartNumber)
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
