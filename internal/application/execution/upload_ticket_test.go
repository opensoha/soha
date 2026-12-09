package execution

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestIssueUploadTicketLimitsAndPath(t *testing.T) {
	for _, tc := range []struct {
		name, taskKind, kind, status, path, token string
		size, wantBytes                           int64
		wantErr                                   error
	}{
		{"test default", "test_plan", "", "claimed", "./out/report.xml", "callback", 0, 4 << 20, nil},
		{"test limit", "test_plan", "test_report", "dispatching", "out.xml", "callback", 4 << 20, 4 << 20, nil},
		{"build default", "build", "build_artifact", "running", "bin/app", "callback", 0, 2 << 30, nil},
		{"test too large", "test_plan", "test_report", "running", "out.xml", "callback", 4<<20 + 1, 0, apperrors.ErrInvalidArgument},
		{"build too large", "build", "build_artifact", "running", "out", "callback", 2<<30 + 1, 0, apperrors.ErrInvalidArgument},
		{"test kind mismatch", "test_plan", "build_artifact", "running", "out", "callback", 1, 0, apperrors.ErrInvalidArgument},
		{"build kind mismatch", "build", "test_report", "running", "out", "callback", 1, 0, apperrors.ErrInvalidArgument},
		{"unknown task", "release", "build_artifact", "running", "out", "callback", 1, 0, apperrors.ErrInvalidArgument},
		{"negative size", "test_plan", "test_report", "running", "out", "callback", -1, 0, apperrors.ErrInvalidArgument},
		{"queued", "test_plan", "test_report", "queued", "out", "callback", 1, 0, apperrors.ErrConflict},
		{"finished", "test_plan", "test_report", "failed", "out", "callback", 1, 0, apperrors.ErrConflict},
		{"incorrect token", "test_plan", "test_report", "running", "out", "wrong", 1, 0, apperrors.ErrUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, repo := newUploadTicketTestService()
			task := repo.tasks["task"]
			task.TaskKind, task.Status = tc.taskKind, tc.status
			repo.tasks["task"] = task
			ticket, err := service.IssueUploadTicketForTask(t.Context(), task.ID, tc.token, tc.kind, tc.path, "", tc.size)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("issue error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if repo.ticket.ID != "" {
					t.Fatal("rejected ticket was persisted")
				}
				return
			}
			if ticket.MaxBytes != tc.wantBytes || ticket.ExecutionAttempt != 1 || ticket.UploadToken == "" ||
				ticket.UploadURL != "/api/v1/delivery/artifact-uploads/"+ticket.ID || repo.ticket.UploadToken != "" ||
				repo.ticket.TokenHash != uploadTokenHash(ticket.UploadToken) {
				t.Fatalf("unexpected ticket = %+v", ticket)
			}
		})
	}
	for _, relative := range []string{"", ".", "/r", "r/../q", "r\\q", "C:/r", "r\n", "r\x7f", "r\x00"} {
		if _, err := validateUploadRelativePath(relative); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Errorf("path %q error = %v", relative, err)
		}
	}
}

func TestCompleteUploadTicketRejectsBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*uploadTicketRepoFake, *domaindelivery.ArtifactUploadTicket)
		want   error
	}{
		{"wrong token", func(_ *uploadTicketRepoFake, ticket *domaindelivery.ArtifactUploadTicket) {
			ticket.UploadToken = "bad"
		}, apperrors.ErrUnauthorized},
		{"expired", func(repo *uploadTicketRepoFake, _ *domaindelivery.ArtifactUploadTicket) {
			repo.ticket.ExpiresAt = time.Now().Add(-time.Second)
		}, apperrors.ErrUnauthorized},
		{"terminal", func(repo *uploadTicketRepoFake, _ *domaindelivery.ArtifactUploadTicket) {
			task := repo.tasks["task"]
			task.Status = "completed"
			repo.tasks["task"] = task
		}, apperrors.ErrConflict},
		{"stale attempt", func(repo *uploadTicketRepoFake, _ *domaindelivery.ArtifactUploadTicket) {
			task := repo.tasks["task"]
			task.AttemptCount = 2
			repo.tasks["task"] = task
		}, apperrors.ErrConflict},
		{"rotated token", func(repo *uploadTicketRepoFake, _ *domaindelivery.ArtifactUploadTicket) {
			task := repo.tasks["task"]
			task.CallbackToken = "rotated"
			repo.tasks["task"] = task
		}, apperrors.ErrUnauthorized},
		{"legacy large limit", func(repo *uploadTicketRepoFake, _ *domaindelivery.ArtifactUploadTicket) {
			repo.ticket.MaxBytes = 2 << 30
		}, apperrors.ErrInvalidArgument},
		{"unexpected kind", func(repo *uploadTicketRepoFake, _ *domaindelivery.ArtifactUploadTicket) {
			repo.ticket.ArtifactKind = "build_artifact"
		}, apperrors.ErrInvalidArgument},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, repo := newUploadTicketTestService()
			ticket := issueUploadTicketFixture(t, service, 4)
			tc.mutate(repo, &ticket)
			_, _, err := service.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, uploadReaderFunc(func([]byte) (int, error) {
				t.Fatal("invalid ticket caused body read")
				return 0, io.EOF
			}))
			if !errors.Is(err, tc.want) || len(repo.artifacts) != 0 || repo.ticket.Status != domaindelivery.UploadTicketStatusIssued {
				t.Fatalf("complete error = %v, artifacts = %v, ticket = %s", err, repo.artifacts, repo.ticket.Status)
			}
		})
	}
}

func TestCompleteUploadTicketRechecksAttemptAndBodySize(t *testing.T) {
	service, repo := newUploadTicketTestService()
	ticket := issueUploadTicketFixture(t, service, 4)
	_, _, err := service.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, strings.NewReader("large"))
	if !errors.Is(err, apperrors.ErrInvalidArgument) || len(repo.artifacts) != 0 {
		t.Fatalf("oversized body: %v, artifacts: %v", err, repo.artifacts)
	}

	body := strings.NewReader("data")
	_, _, err = service.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, uploadReaderFunc(func(p []byte) (int, error) {
		task := repo.tasks["task"]
		task.AttemptCount = 2
		repo.tasks["task"] = task
		return body.Read(p)
	}))
	if !errors.Is(err, apperrors.ErrConflict) || len(repo.artifacts) != 0 {
		t.Fatalf("attempt changed during upload: %v, artifacts: %v", err, repo.artifacts)
	}
}

func TestReportUploadStreamsWithoutTaskLock(t *testing.T) {
	service, repo := newUploadTicketTestService()
	service.SetUploadTicketStorage(&uploadStorageFake{})
	ticket := issueUploadTicketFixture(t, service, 4)
	body := strings.NewReader("data")
	_, _, err := service.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, uploadReaderFunc(func(p []byte) (int, error) {
		if !repo.taskLock.TryLock() {
			return 0, errors.New("report upload holds the task lock while reading")
		}
		defer repo.taskLock.Unlock()
		return body.Read(p)
	}))
	if err != nil {
		t.Fatal(err)
	}
}

func TestCompleteUploadTicketCleansRollbackAndPreservesCommittedObject(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(fmt.Sprintf("committed=%t", committed), func(t *testing.T) {
			service, repo := newUploadTicketTestService()
			store := &uploadStorageFake{}
			service.SetUploadTicketStorage(store)
			ticket := issueUploadTicketFixture(t, service, 4)
			repo.commitErr = errors.New("commit response failed")
			repo.commitSucceeded = committed
			_, _, err := service.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, strings.NewReader("data"))
			if !errors.Is(err, repo.commitErr) || (store.data != "") != committed {
				t.Fatalf("ambiguous commit: err = %v, object = %q", err, store.data)
			}
			repo.commitErr = nil
			completed, artifact, err := service.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, strings.NewReader("data"))
			if committed {
				if !errors.Is(err, apperrors.ErrConflict) || store.puts != 1 || len(repo.artifacts) != 1 {
					t.Fatalf("committed replay: err = %v, puts = %d, artifacts = %v", err, store.puts, repo.artifacts)
				}
				return
			}
			assertRetriedUploadTicketCommitted(t, ticket.ID, completed, artifact, store, repo, err)
		})
	}
}

func assertRetriedUploadTicketCommitted(t *testing.T, ticketID string, completed domaindelivery.ArtifactUploadTicket, artifact domaindelivery.ExecutionArtifact, store *uploadStorageFake, repo *uploadTicketRepoFake, err error) {
	t.Helper()
	if err != nil || completed.Status != domaindelivery.UploadTicketStatusCompleted || completed.ArtifactID != artifact.ID ||
		completed.ExecutionAttempt != 1 || completed.SHA256 != uploadTokenHash("data") || completed.UploadToken != "" ||
		artifact.ReleaseBundleID != "bundle" || artifact.ExecutionTaskID != "task" ||
		artifact.Metadata["uploadTicketId"] != ticketID || artifact.Metadata["executionAttempt"] != 1 ||
		artifact.Metadata["sha256"] != completed.SHA256 || artifact.Metadata["storageKey"] != store.key ||
		store.deletes != 1 || store.puts != 2 || len(repo.artifacts) != 1 {
		t.Fatalf("retry: completed = %+v, artifact = %+v, store = %+v, err = %v", completed, artifact, store, err)
	}
}

func TestCompleteUploadTicketConcurrentReplay(t *testing.T) {
	service, repo := newUploadTicketTestService()
	ticket := issueUploadTicketFixture(t, service, 4)
	results := make(chan error, 2)
	for _, content := range []string{"<x/>", "<y/>"} {
		go func() {
			_, _, err := service.CompleteUploadTicket(t.Context(), ticket.ID, ticket.UploadToken, strings.NewReader(content))
			results <- err
		}()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, apperrors.ErrConflict) || len(repo.artifacts) != 1 {
		t.Fatalf("concurrent completion: %v, %v, artifacts = %v", first, second, repo.artifacts)
	}
	content, _ := repo.artifacts[0].Metadata["content"].(string)
	if repo.ticket.SHA256 != uploadTokenHash(content) || repo.ticket.ArtifactID != repo.artifacts[0].ID {
		t.Fatal("ticket and artifact disagree on the winning upload")
	}
}

type uploadReaderFunc func([]byte) (int, error)

func (f uploadReaderFunc) Read(p []byte) (int, error) { return f(p) }

type uploadTicketRepoFake struct {
	*executionRepoFake
	taskLock        sync.Mutex
	ticketLock      sync.Mutex
	ticket          domaindelivery.ArtifactUploadTicket
	commitErr       error
	commitSucceeded bool
}

func (r *uploadTicketRepoFake) CreateUploadTicket(_ context.Context, ticket domaindelivery.ArtifactUploadTicket) (domaindelivery.ArtifactUploadTicket, error) {
	r.ticketLock.Lock()
	defer r.ticketLock.Unlock()
	r.ticket = ticket
	return ticket, nil
}

func (r *uploadTicketRepoFake) GetUploadTicket(_ context.Context, id string) (domaindelivery.ArtifactUploadTicket, error) {
	r.ticketLock.Lock()
	defer r.ticketLock.Unlock()
	if r.ticket.ID != id {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrNotFound
	}
	return r.ticket, nil
}

func (r *uploadTicketRepoFake) GetExecutionArtifact(_ context.Context, id string) (domaindelivery.ExecutionArtifact, error) {
	for _, artifact := range r.artifacts {
		if artifact.ID == id {
			return artifact, nil
		}
	}
	return domaindelivery.ExecutionArtifact{}, apperrors.ErrNotFound
}

func (r *uploadTicketRepoFake) CompleteUploadTicket(_ context.Context, ticket domaindelivery.ArtifactUploadTicket) (domaindelivery.ArtifactUploadTicket, error) {
	r.ticketLock.Lock()
	defer r.ticketLock.Unlock()
	if r.ticket.Status != domaindelivery.UploadTicketStatusIssued {
		return domaindelivery.ArtifactUploadTicket{}, apperrors.ErrConflict
	}
	ticket.Status = domaindelivery.UploadTicketStatusCompleted
	r.ticket = ticket
	return ticket, nil
}

func (r *uploadTicketRepoFake) WithExecutionTaskForUpdate(ctx context.Context, id string, apply func(context.Context, domaindelivery.ExecutionTask) error) error {
	r.taskLock.Lock()
	defer r.taskLock.Unlock()
	ticket, _ := r.GetUploadTicket(ctx, r.ticket.ID)
	artifacts := len(r.artifacts)
	if err := r.executionRepoFake.WithExecutionTaskForUpdate(ctx, id, apply); err != nil {
		return err
	}
	if len(r.artifacts) == artifacts {
		return nil
	}
	if r.commitErr != nil && !r.commitSucceeded {
		_, _ = r.CreateUploadTicket(ctx, ticket)
		r.artifacts = r.artifacts[:artifacts]
	}
	return r.commitErr
}

type uploadStorageFake struct {
	key, data     string
	puts, deletes int
}

func (s *uploadStorageFake) Put(_ context.Context, _, key string, body io.Reader) (int64, string, error) {
	var data strings.Builder
	size, err := io.Copy(&data, io.LimitReader(body, 32))
	s.key, s.data = key, data.String()
	s.puts++
	return size, uploadTokenHash(s.data), err
}

func (s *uploadStorageFake) Delete(_ context.Context, _, key string) error {
	if key != s.key {
		return errors.New("wrong object deleted")
	}
	s.data = ""
	s.deletes++
	return nil
}

func newUploadTicketTestService() (*Service, *uploadTicketRepoFake) {
	repo := &uploadTicketRepoFake{executionRepoFake: newExecutionRepoFake()}
	repo.tasks["task"] = domaindelivery.ExecutionTask{
		ID: "task", TaskKind: "test_plan", Status: "running", CallbackToken: "callback",
		ReleaseBundleID: "bundle", ApplicationID: "app", ApplicationEnvironmentID: "env",
	}
	service := New(repo, nil, nil, nil, "", "", "", "", 0, "", nil)
	return service, repo
}

func issueUploadTicketFixture(t *testing.T, service *Service, size int64) domaindelivery.ArtifactUploadTicket {
	t.Helper()
	ticket, err := service.IssueUploadTicketForTask(t.Context(), "task", "callback", "test_report", "reports/out.xml", "application/xml", size)
	if err != nil {
		t.Fatal(err)
	}
	return ticket
}
