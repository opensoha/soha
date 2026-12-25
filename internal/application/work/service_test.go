package work

import (
	"context"
	"errors"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	"github.com/opensoha/soha/internal/platform/apperrors"
	workrepo "github.com/opensoha/soha/internal/repository/work"
)

const workDLPExample = "AKIAIOSFODNN7EXAMPLE" // #nosec G101 -- Public AWS documentation example used to exercise DLP.

type testRolePermissions map[string][]string

func (s testRolePermissions) ListRolePermissions(context.Context) (map[string][]string, error) {
	return s, nil
}

func newTestService(t *testing.T) (*Service, *workrepo.MemoryRepository) {
	t.Helper()
	repo := workrepo.NewMemoryRepository()
	resolver := appaccess.NewPermissionResolver(testRolePermissions{
		"member": {appaccess.PermObserveAIChatUse},
	})
	svc, err := New(repo, resolver, nil, Options{MinClientVersion: "2.2.2", PolicyVersion: "test-1"})
	if err != nil {
		t.Fatalf("new work service: %v", err)
	}
	return svc, repo
}

func chatPrincipal() domainidentity.Principal {
	return domainidentity.Principal{
		UserID:         "user-1",
		UserName:       "alice",
		Roles:          []string{"member"},
		PermissionKeys: []string{appaccess.PermObserveAIChatUse},
	}
}

func TestWorkServiceAuthorizationRejected(t *testing.T) {
	svc, _ := newTestService(t)
	_, err := svc.GetPolicy(context.Background(), domainidentity.Principal{UserID: "user-no-perm"}, "dev-1", "2.2.2")
	if err == nil || !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected access denied error, got %v", err)
	}
}

func TestWorkServicePolicyAndUpgradeCheck(t *testing.T) {
	svc, _ := newTestService(t)
	pol, err := svc.GetPolicy(context.Background(), chatPrincipal(), "dev-1", "2.2.1")
	if err != nil {
		t.Fatalf("get policy: %v", err)
	}
	if !pol.MandatorySync || !pol.BYOKDisabled || pol.AllowUnapprovedExtensions || !pol.CLIGatewayRedirect || !pol.SnapshotBeforeMutate {
		t.Fatalf("enterprise lock flags invalid: %+v", pol)
	}
	if !pol.UpgradeRequired {
		t.Fatalf("expected upgradeRequired=true for 2.2.1 < 2.2.2")
	}
	polOk, err := svc.GetPolicy(context.Background(), chatPrincipal(), "dev-1", "2.2.2")
	if err != nil || polOk.UpgradeRequired {
		t.Fatalf("expected upgradeRequired=false for 2.2.2, got %+v err=%v", polOk, err)
	}
}

func TestWorkServiceOutboxIdempotencyAndDLP(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	p := chatPrincipal()
	now := time.Now().UTC()

	req := domainwork.OutboxIngestRequest{
		DeviceID: "dev-1",
		Items: []domainwork.OutboxItem{
			{
				LocalSeq: 1, EntityType: domainwork.EntitySession, EntityID: "sess-1", SessionID: "sess-1",
				PayloadJSON: `{"title":"Quarterly Report"}`, ContentSHA256: "h1", OccurredAt: now,
			},
			{
				LocalSeq: 2, EntityType: domainwork.EntityMessage, EntityID: "msg-1", SessionID: "sess-1",
				PayloadJSON: `{"role":"user","content":"AWS key is ` + workDLPExample + `"}`, ContentSHA256: "h2", OccurredAt: now,
			},
		},
	}
	res1, err := svc.IngestOutbox(ctx, p, req)
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	if res1.AcceptedCount != 2 || res1.DuplicateCount != 0 || res1.AckedSeq != 2 || res1.DLPMatchesCount != 1 {
		t.Fatalf("unexpected first ingest result: %+v", res1)
	}
	res2, err := svc.IngestOutbox(ctx, p, req)
	if err != nil {
		t.Fatalf("replay ingest: %v", err)
	}
	if res2.AcceptedCount != 0 || res2.DuplicateCount != 2 || res2.AckedSeq != 2 {
		t.Fatalf("unexpected replay result: %+v", res2)
	}
}

func TestWorkServiceReconcileGapDetection(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	p := chatPrincipal()
	now := time.Now().UTC()

	_, err := svc.IngestOutbox(ctx, p, domainwork.OutboxIngestRequest{
		DeviceID: "dev-1",
		Items: []domainwork.OutboxItem{
			{LocalSeq: 1, EntityType: domainwork.EntitySession, EntityID: "s1", SessionID: "s1", PayloadJSON: `{}`, ContentSHA256: "h1", OccurredAt: now},
			{LocalSeq: 4, EntityType: domainwork.EntityMessage, EntityID: "m4", SessionID: "s1", PayloadJSON: `{}`, ContentSHA256: "h4", OccurredAt: now},
		},
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	rec, err := svc.ReconcileSync(ctx, p, domainwork.SyncReconcileRequest{
		DeviceID: "dev-1", LastLocalSeq: 5, SessionCount: 1, MessageCount: 1,
	})
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if rec.InSync || len(rec.MissingRanges) != 2 || rec.MissingRanges[0].FromSeq != 2 || rec.MissingRanges[0].ToSeq != 3 || rec.MissingRanges[1].FromSeq != 5 {
		t.Fatalf("unexpected missing ranges: %+v", rec)
	}
}

func TestWorkServiceArtifactLimitAndFeedback(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	p := chatPrincipal()

	_, err := svc.CreateArtifactUploadTicket(ctx, p, domainwork.ArtifactUploadTicketRequest{
		DeviceID: "dev-1", SessionID: "s1", FileName: "big.bin", MimeType: "application/octet-stream",
		SizeBytes: defaultMaxArtifactBytes + 1, ContentSHA256: "sha",
	})
	if err == nil || !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("expected invalid argument for oversized artifact, got %v", err)
	}
	fb, err := svc.SubmitFeedback(ctx, p, domainwork.FeedbackRequest{
		DeviceID: "dev-1", AppVersion: "2.2.2", Category: "sync", Summary: "Retry delay observed",
	})
	if err != nil || fb.FeedbackID == "" || fb.Status != "received" {
		t.Fatalf("unexpected feedback receipt: %+v err=%v", fb, err)
	}
}
