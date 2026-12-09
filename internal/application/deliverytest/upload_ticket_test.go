package deliverytest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type uploadTicketRepository struct {
	Repository
	mu     sync.Mutex
	ticket domaintest.ArtifactUploadTicket
}

func (r *uploadTicketRepository) CreateUploadTicket(_ context.Context, ticket domaintest.ArtifactUploadTicket) (domaintest.ArtifactUploadTicket, error) {
	r.ticket = ticket
	return ticket, nil
}

func (r *uploadTicketRepository) GetUploadTicket(_ context.Context, id string) (domaintest.ArtifactUploadTicket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ticket.ID != id {
		return domaintest.ArtifactUploadTicket{}, apperrors.ErrNotFound
	}
	return r.ticket, nil
}

func (r *uploadTicketRepository) CompleteUploadTicket(_ context.Context, ticket domaintest.ArtifactUploadTicket) (domaintest.ArtifactUploadTicket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ticket.Status != domaintest.UploadTicketStatusIssued {
		return domaintest.ArtifactUploadTicket{}, apperrors.ErrConflict
	}
	r.ticket = ticket
	return ticket, nil
}

type uploadExecutionReader struct {
	ExecutionReader
	task   domaindelivery.ExecutionTask
	writes int
}

func (e *uploadExecutionReader) GetExecutionTask(context.Context, string) (domaindelivery.ExecutionTask, error) {
	return e.task, nil
}

func (e *uploadExecutionReader) UpsertExecutionArtifact(_ context.Context, artifact domaindelivery.ExecutionArtifact) (domaindelivery.ExecutionArtifact, error) {
	e.writes++
	return artifact, nil
}

type uploadStore struct {
	ObjectStorage
	err  error
	data string
	key  string
}

func (s *uploadStore) Put(_ context.Context, _, key string, content io.Reader) (int64, string, error) {
	if s.err != nil {
		return 0, "", s.err
	}
	data, err := io.ReadAll(io.LimitReader(content, MaxTestReportBytes))
	s.data, s.key = string(data), key
	return int64(len(data)), "storage-supplied-digest", err
}

func TestValidateArtifactRelativePath(t *testing.T) {
	for _, invalid := range []string{"", ".", " ", "/report.xml", "../report.xml", "reports/../report.xml", "a\\report.xml", "C:/report.xml", "report\x00.xml", strings.Repeat("x", 257)} {
		if _, err := ValidateArtifactRelativePath(invalid); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Errorf("path %q error = %v", invalid, err)
		}
	}
	if clean, err := ValidateArtifactRelativePath("./reports//run.xml"); clean != "reports/run.xml" || err != nil {
		t.Fatalf("clean path = %q, error = %v", clean, err)
	}
}

func TestArtifactUploadTicketFlow(t *testing.T) {
	for _, tc := range []struct {
		name   string
		store  *uploadStore
		inline bool
	}{
		{"object storage", &uploadStore{}, false},
		{"unconfigured storage", &uploadStore{err: apperrors.ErrServiceUnavailable}, true},
		{"inline", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, exec, ticket, now := issueTestUploadTicket(t, 1024)
			assertIssuedTestUploadTicket(t, repo, ticket, now)
			const data = "<testsuite/>"
			var store ObjectStorage
			if tc.store != nil {
				store = tc.store
			}
			completed, artifact, err := CompleteUploadByTicket(t.Context(), repo, exec, store, ticket.ID, ticket.UploadToken, strings.NewReader(data), now)
			if err != nil {
				t.Fatal(err)
			}
			assertCompletedTestUploadTicket(t, ticket, completed, artifact, tc.store, tc.inline, data)
			if _, _, err := CompleteUploadByTicket(t.Context(), repo, exec, store, ticket.ID, ticket.UploadToken, strings.NewReader(data), now); !errors.Is(err, apperrors.ErrConflict) || exec.writes != 1 {
				t.Fatalf("replay writes = %d, error = %v", exec.writes, err)
			}
		})
	}
}

func assertIssuedTestUploadTicket(t *testing.T, repo *uploadTicketRepository, ticket domaintest.ArtifactUploadTicket, now time.Time) {
	t.Helper()
	hash := sha256.Sum256([]byte(ticket.UploadToken))
	token, err := hex.DecodeString(ticket.UploadToken)
	if err != nil || len(token) != 32 || repo.ticket.UploadToken != "" || repo.ticket.TokenHash != hex.EncodeToString(hash[:]) ||
		ticket.UploadURL != "/api/v1/delivery/artifact-uploads/"+ticket.ID || !ticket.ExpiresAt.Equal(now.Add(DefaultUploadTicketTTL)) {
		t.Fatal("issued ticket did not store a hash and return a one-time token and URL")
	}
}

func assertCompletedTestUploadTicket(t *testing.T, ticket, completed domaintest.ArtifactUploadTicket, artifact domaindelivery.ExecutionArtifact, store *uploadStore, inline bool, data string) {
	t.Helper()
	wantKey := "delivery-artifacts/task/" + ticket.ID + "/reports/run.xml"
	sum := sha256.Sum256([]byte(data))
	wantDigest := hex.EncodeToString(sum[:])
	if completed.Status != domaintest.UploadTicketStatusCompleted || completed.UploadToken != "" ||
		completed.SHA256 != wantDigest || artifact.Digest != "sha256:"+wantDigest || artifact.Ref != wantKey ||
		artifact.SizeBytes != int64(len(data)) || artifact.ReleaseBundleID != "bundle" ||
		completed.ArtifactID != artifact.ID || artifact.Metadata["uploadTicketId"] != ticket.ID {
		t.Fatalf("completed status, digest, ref and size = %q, %q, %q, %d", completed.Status, artifact.Digest, artifact.Ref, artifact.SizeBytes)
	}
	if inline {
		if artifact.Metadata["content"] != data {
			t.Fatal("inline report data missing")
		}
		return
	}
	if store.key != wantKey || store.data != data || artifact.Metadata["content"] != nil {
		t.Fatal("object bytes, storage key, or artifact metadata did not match")
	}
}

func TestArtifactUploadTicketRejectsInvalidCompletion(t *testing.T) {
	repo, exec, ticket, now := issueTestUploadTicket(t, 4)
	for _, tc := range []struct {
		name, token, data string
		offset            time.Duration
		err               error
	}{
		{"bad token", "wrong", "data", 0, apperrors.ErrUnauthorized},
		{"expired", ticket.UploadToken, "data", DefaultUploadTicketTTL + time.Second, apperrors.ErrUnauthorized},
		{"oversize", ticket.UploadToken, "oversize", 0, apperrors.ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := CompleteUploadByTicket(t.Context(), repo, exec, nil, ticket.ID, tc.token, strings.NewReader(tc.data), now.Add(tc.offset))
			if !errors.Is(err, tc.err) || exec.writes != 0 || repo.ticket.Status != domaintest.UploadTicketStatusIssued {
				t.Fatalf("invalid completion wrote %d artifacts, error = %v", exec.writes, err)
			}
		})
	}
}

func TestConcurrentArtifactUploadCompletesOnce(t *testing.T) {
	repo, exec, ticket, now := issueTestUploadTicket(t, 16)
	results := make(chan error, 2)
	for _, content := range []string{"result A", "result B"} {
		go func() {
			_, _, err := CompleteUploadByTicket(t.Context(), repo, exec, nil, ticket.ID, ticket.UploadToken, strings.NewReader(content), now)
			results <- err
		}()
	}
	a, b := <-results, <-results
	oneSucceededOneConflicted := (a == nil && errors.Is(b, apperrors.ErrConflict)) || (b == nil && errors.Is(a, apperrors.ErrConflict))
	if exec.writes != 1 || !oneSucceededOneConflicted {
		t.Fatalf("concurrent completion wrote %d artifacts, errors = %v and %v", exec.writes, a, b)
	}
}

func issueTestUploadTicket(t *testing.T, maxBytes int64) (*uploadTicketRepository, *uploadExecutionReader, domaintest.ArtifactUploadTicket, time.Time) {
	t.Helper()
	repo := &uploadTicketRepository{}
	exec := &uploadExecutionReader{task: domaindelivery.ExecutionTask{ID: "task", ReleaseBundleID: "bundle", ApplicationID: "app"}}
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	ticket, err := IssueUploadTicket(t.Context(), repo, exec.task, "test_report", "./reports/run.xml", "application/xml", maxBytes, now)
	if err != nil {
		t.Fatal(err)
	}
	return repo, exec, ticket, now
}
