package work

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	workrepo "github.com/opensoha/soha/internal/repository/work"
)

type fakeRoleReader struct{}

func (fakeRoleReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return map[string][]string{
		"employee":  {appaccess.PermObserveAIChatUse},
		"developer": {appaccess.PermObserveAIChatUse, appaccess.PermAIGatewayView},
		"admin": {
			appaccess.PermObserveAIChatUse,
			appaccess.PermAIOperationsView,
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "delete"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermAIEvaluationsManage, "create"),
		},
	}, nil
}

type fakeEvalPort struct {
	datasets []EvaluationDatasetSpec
}

func (f *fakeEvalPort) PutDataset(_ context.Context, spec EvaluationDatasetSpec) error {
	f.datasets = append(f.datasets, spec)
	return nil
}

type fakeMeshPort struct {
	titles []string
	bodies []string
}

func (f *fakeMeshPort) CreateSkillDraft(_ context.Context, _ domainidentity.Principal, title, body string) (string, error) {
	f.titles = append(f.titles, title)
	f.bodies = append(f.bodies, body)
	return "mesh-skill-1", nil
}

func newTestB3Service(t *testing.T) (*Service, *fakeEvalPort, *fakeMeshPort) {
	t.Helper()
	repo := workrepo.NewMemoryRepository()
	resolver := appaccess.NewPermissionResolver(fakeRoleReader{})
	svc, err := New(repo, resolver, nil, Options{})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	evalPort := &fakeEvalPort{}
	meshPort := &fakeMeshPort{}
	svc.SetEvaluationDatasetPort(evalPort)
	svc.SetSkillMeshPort(meshPort)
	return svc, evalPort, meshPort
}

func TestB3CatalogDepartmentIsolationAndSecretRejection(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newTestB3Service(t)

	alice := domainidentity.Principal{UserID: "alice", Roles: []string{"employee"}, Teams: []string{"sales"}}
	bob := domainidentity.Principal{UserID: "bob", Roles: []string{"employee"}, Teams: []string{"finance"}}

	// Reject publishing raw credentials
	if _, err := svc.PublishCatalogAsset(ctx, alice, domainwork.CatalogAssetPublishRequest{
		Kind:           domainwork.CatalogKindHTTPTool,
		Name:           "Leaky Tool",
		Visibility:     domainwork.VisibilityOrganization,
		DefinitionJSON: `{"url":"https://api.example.com","headers":{"Authorization":"Bearer supersecret123456"}}`,
	}); err == nil {
		t.Fatalf("expected secret rejection when publishing catalog asset")
	}

	asset, err := svc.PublishCatalogAsset(ctx, alice, domainwork.CatalogAssetPublishRequest{
		Kind:           domainwork.CatalogKindAssistant,
		Name:           "Sales SOP Helper",
		Description:    "Helps prepare sales quotes",
		Visibility:     domainwork.VisibilityDepartment,
		TargetTeamIDs:  []string{"sales"},
		DefinitionJSON: `{"prompt":"Be helpful"}`,
	})
	if err != nil {
		t.Fatalf("publish department asset: %v", err)
	}

	// Bob (finance) cannot see or clone sales asset
	bobList, err := svc.ListCatalogAssets(ctx, bob, domainwork.CatalogFilter{})
	if err != nil {
		t.Fatalf("bob list: %v", err)
	}
	if len(bobList) != 0 {
		t.Fatalf("expected bob to see 0 assets, got %d", len(bobList))
	}
	if _, err := svc.CloneCatalogAsset(ctx, bob, asset.ID); err == nil {
		t.Fatalf("expected cross-department clone to fail")
	}

	// Alice (sales) can clone and clone count increments
	cloned, err := svc.CloneCatalogAsset(ctx, alice, asset.ID)
	if err != nil {
		t.Fatalf("alice clone: %v", err)
	}
	if !cloned.IsolatedCopy || cloned.Asset.CloneCount != 1 {
		t.Fatalf("unexpected clone result: %+v", cloned)
	}
}

func TestB3WorkspaceMemoryThreadsAndMaterials(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newTestB3Service(t)
	alice := domainidentity.Principal{UserID: "alice", Roles: []string{"employee"}, Teams: []string{"sales"}}

	// Project memory requires projectId
	if _, err := svc.UpsertMemory(ctx, alice, domainwork.MemoryUpsertRequest{
		Scope: domainwork.MemoryScopeProject, Title: "Missing project", Content: "rule",
	}); err == nil {
		t.Fatalf("expected missing projectId error")
	}

	mem, err := svc.UpsertMemory(ctx, alice, domainwork.MemoryUpsertRequest{
		Scope: domainwork.MemoryScopeGlobal, Title: "Tone", Content: "Respond concisely in Chinese",
	})
	if err != nil {
		t.Fatalf("upsert global memory: %v", err)
	}
	mems, _ := svc.ListMemories(ctx, alice, domainwork.MemoryScopeGlobal, "")
	if len(mems) != 1 || mems[0].ID != mem.ID {
		t.Fatalf("unexpected memories: %+v", mems)
	}

	thread, err := svc.CreateProjectThread(ctx, alice, "proj-1", domainwork.ProjectThreadCreateRequest{
		ParentSessionID: "sess-1", Title: "Check contract clause", Prompt: "Summarize indemnity limits",
	})
	if err != nil {
		t.Fatalf("create thread: %v", err)
	}
	resolved, err := svc.ResolveProjectThread(ctx, alice, "proj-1", thread.ID, domainwork.ProjectThreadResolveRequest{
		Summary: "Cap set to 12 months fees",
	})
	if err != nil || resolved.Status != domainwork.ThreadStatusResolved {
		t.Fatalf("resolve thread failed: %+v err=%v", resolved, err)
	}

	ticket, err := svc.CreateArtifactUploadTicket(ctx, alice, domainwork.ArtifactUploadTicketRequest{
		DeviceID: "dev-1", SessionID: "sess-1", MessageID: "msg-1", FileName: "report.pdf", MimeType: "application/pdf", SizeBytes: 1024, ContentSHA256: "abc123",
	})
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}
	fav, err := svc.SetMaterialFavorite(ctx, alice, ticket.ArtifactID, domainwork.MaterialFavoriteRequest{
		Favorite: true, SpaceName: "Q4-Deal", Category: "report",
	})
	if err != nil || !fav.Favorite || fav.SourceSessionID != "sess-1" {
		t.Fatalf("favorite material failed: %+v err=%v", fav, err)
	}
	listed, err := svc.ListMaterials(ctx, alice, domainwork.MaterialFilter{FavoriteOnly: true, SpaceName: "Q4-Deal"})
	if err != nil || len(listed) != 1 {
		t.Fatalf("list materials failed: %+v err=%v", listed, err)
	}
}

func TestB3GovernanceRedactionSkillExtractAndDatasetPromote(t *testing.T) {
	ctx := context.Background()
	svc, evalPort, meshPort := newTestB3Service(t)

	alice := domainidentity.Principal{UserID: "alice", Roles: []string{"employee"}, Teams: []string{"fde"}}
	admin := domainidentity.Principal{UserID: "admin-1", Roles: []string{"admin"}, Teams: []string{"fde"}}
	now := time.Now().UTC()

	// Seed synced session with secret AWS key and token in message
	_, err := svc.IngestOutbox(ctx, alice, domainwork.OutboxIngestRequest{
		DeviceID: "dev-1",
		Items: []domainwork.OutboxItem{
			{
				LocalSeq: 1, EntityType: domainwork.EntitySession, EntityID: "sess-fde-1", SessionID: "sess-fde-1",
				PayloadJSON: `{"title":"CRM cleanup"}`, ContentSHA256: "sha1", OccurredAt: now, Tags: []string{"customer:acme"},
			},
			{
				LocalSeq: 2, EntityType: domainwork.EntityMessage, EntityID: "msg-1", SessionID: "sess-fde-1",
				PayloadJSON: `{"role":"user","content":"Help clean export using ` + workDLPExample + `"}`, ContentSHA256: "sha2", OccurredAt: now,
			},
			{
				LocalSeq: 3, EntityType: domainwork.EntityMessage, EntityID: "msg-2", SessionID: "sess-fde-1",
				PayloadJSON: `{"role":"assistant","content":"Done with Bearer supersecrettoken123"}`, ContentSHA256: "sha3", OccurredAt: now,
			},
			{
				LocalSeq: 4, EntityType: domainwork.EntityToolTrace, EntityID: "tr-1", SessionID: "sess-fde-1",
				PayloadJSON: `{"toolName":"csv_cleaner","permissionMode":"auto","status":"ok","durationMs":120}`, ContentSHA256: "sha4", OccurredAt: now,
			},
		},
	})
	if err != nil {
		t.Fatalf("ingest outbox: %v", err)
	}

	// Non-admin rejected from governance overview
	if _, err := svc.GetAdminOverview(ctx, alice); err == nil {
		t.Fatalf("expected non-admin to be denied admin overview")
	}

	detail, err := svc.GetAdminSessionDetail(ctx, admin, "sess-fde-1")
	if err != nil {
		t.Fatalf("get detail: %v", err)
	}
	for _, msg := range detail.Messages {
		if strings.Contains(msg.RedactedContent, workDLPExample) || strings.Contains(msg.RedactedContent, "supersecrettoken123") {
			t.Fatalf("raw secret leaked in admin session detail: %q", msg.RedactedContent)
		}
	}

	// Tag update
	tagged, err := svc.UpdateSessionTags(ctx, admin, detail.Session.ID, domainwork.SessionTagsUpdateRequest{
		Tags: []string{"customer:acme", "scenario:cleanup"},
	})
	if err != nil || len(tagged.Tags) != 2 {
		t.Fatalf("update tags failed: %+v err=%v", tagged, err)
	}

	// Extract skill
	skillRec, err := svc.ExtractSessionSkill(ctx, admin, detail.Session.ID, domainwork.SessionExtractSkillRequest{
		Name: "CRM Cleanup SOP", Visibility: domainwork.VisibilityOrganization,
	})
	if err != nil || skillRec.TargetID != "mesh-skill-1" {
		t.Fatalf("extract skill failed: %+v err=%v", skillRec, err)
	}
	if len(meshPort.bodies) != 1 || strings.Contains(meshPort.bodies[0], workDLPExample) {
		t.Fatalf("expected redacted SOP pushed to mesh, got %+v", meshPort.bodies)
	}

	// Promote dataset
	dsRec, err := svc.PromoteSessionDataset(ctx, admin, detail.Session.ID, domainwork.SessionPromoteDatasetRequest{
		Name: "CRM Cleanup SFT", Format: "sft",
	})
	if err != nil || dsRec.Format != "sft" {
		t.Fatalf("promote dataset failed: %+v err=%v", dsRec, err)
	}
	if len(evalPort.datasets) != 1 || strings.Contains(evalPort.datasets[0].Samples[0].Input, workDLPExample) {
		t.Fatalf("expected redacted dataset pushed to aieval, got %+v", evalPort.datasets)
	}

	ov, err := svc.GetAdminOverview(ctx, admin)
	require.NoError(t, err)
	require.Equal(t, 1, ov.TotalSessions)
	require.Equal(t, 1, ov.ExtractedSkills)
	require.Equal(t, 1, ov.PromotedDatasets)

	checkB3GovernanceDeniesReadOnlyDeveloper(t, ctx, svc, detail.Session.ID)
}

func checkB3GovernanceDeniesReadOnlyDeveloper(t *testing.T, ctx context.Context, svc *Service, sessionID string) {
	t.Helper()
	dev := domainidentity.Principal{UserID: "dev-1", Roles: []string{"developer"}, Teams: []string{"fde"}}
	if _, err := svc.GetAdminOverview(ctx, dev); err == nil {
		t.Fatalf("expected developer with ai.gateway.view to be denied admin overview")
	}
	if _, err := svc.ListAdminSessions(ctx, dev, domainwork.AdminSessionFilter{}); err == nil {
		t.Fatalf("expected developer with ai.gateway.view to be denied admin sessions")
	}
	if _, err := svc.UpdateSessionTags(ctx, dev, sessionID, domainwork.SessionTagsUpdateRequest{Tags: []string{"x"}}); err == nil {
		t.Fatalf("expected developer with ai.gateway.view to be denied session tag update")
	}
}

func TestB3UpsertMemoryRejectsCrossUserCollision(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newTestB3Service(t)
	alice := domainidentity.Principal{UserID: "alice", Roles: []string{"employee"}}
	bob := domainidentity.Principal{UserID: "bob", Roles: []string{"employee"}}

	created, err := svc.UpsertMemory(ctx, alice, domainwork.MemoryUpsertRequest{
		ID: "shared-mem-id", Scope: domainwork.MemoryScopeGlobal, Title: "Alice secret", Content: "private note",
	})
	if err != nil {
		t.Fatalf("alice upsert memory: %v", err)
	}
	if _, err := svc.UpsertMemory(ctx, bob, domainwork.MemoryUpsertRequest{
		ID: created.ID, Scope: domainwork.MemoryScopeGlobal, Title: "Overwrite", Content: "pwned",
	}); err == nil {
		t.Fatalf("expected cross-user UpsertMemory collision to fail")
	}
	aliceMems, err := svc.ListMemories(ctx, alice, domainwork.MemoryScopeGlobal, "")
	if err != nil || len(aliceMems) != 1 || aliceMems[0].Content != "private note" {
		t.Fatalf("alice memory corrupted: %+v err=%v", aliceMems, err)
	}
}
