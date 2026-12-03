package assistantmesh

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/domain/knowledge"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type memoryStore struct {
	records map[string]domain.Record
}

func newMemoryStore() *memoryStore { return &memoryStore{records: map[string]domain.Record{}} }

func (m *memoryStore) Create(_ context.Context, record domain.Record) error {
	if _, ok := m.records[record.ID]; ok {
		return apperrors.ErrConflict
	}
	m.records[record.ID] = record
	return nil
}

func (m *memoryStore) Get(_ context.Context, id string) (domain.Record, error) {
	record, ok := m.records[id]
	if !ok {
		return domain.Record{}, apperrors.ErrNotFound
	}
	return record, nil
}

func (m *memoryStore) List(_ context.Context, kind, owner string, limit, offset int) ([]domain.Record, error) {
	records := make([]domain.Record, 0, len(m.records))
	for _, record := range m.records {
		if kind != "" && record.Kind != kind || owner != "" && record.OwnerID != owner {
			continue
		}
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	if offset >= len(records) {
		return nil, nil
	}
	records = records[offset:]
	if len(records) > limit {
		records = records[:limit]
	}
	return records, nil
}

func (m *memoryStore) Update(_ context.Context, id string, mutate func(context.Context, domain.Record) (json.RawMessage, error)) error {
	record, ok := m.records[id]
	if !ok {
		return apperrors.ErrNotFound
	}
	raw, err := mutate(context.Background(), record)
	if err != nil {
		return err
	}
	record.Payload = raw
	m.records[id] = record
	return nil
}

type fakeSettings struct {
	value domainsettings.AssistantMeshSettings
}

func (f *fakeSettings) ResolveAssistantMeshSettings(context.Context) (domainsettings.AssistantMeshSettings, error) {
	return f.value, nil
}

type fakeUsers struct {
	users      map[string]domainidentity.User
	principals map[string]domainidentity.Principal
}

func (f *fakeUsers) GetByID(_ context.Context, id string) (domainidentity.User, error) {
	user, ok := f.users[id]
	if !ok {
		return domainidentity.User{}, apperrors.ErrNotFound
	}
	return user, nil
}

func (f *fakeUsers) CurrentPrincipal(ctx context.Context, id string) (domainidentity.Principal, error) {
	user, err := f.GetByID(ctx, id)
	if err != nil || user.Status != "active" {
		return domainidentity.Principal{}, apperrors.ErrUnauthorized
	}
	principal := f.principals[id]
	principal.UserID = user.ID
	return principal, nil
}

type fakeRoles struct{}

func (fakeRoles) ListRolePermissions(context.Context) (map[string][]string, error) {
	return map[string][]string{
		"employee": {appaccess.PermObserveAIChatUse},
		"admin":    {appaccess.PermObserveAIChatUse, appaccess.ManagedActionPermission(appaccess.PermSettingsAIManage, "update")},
	}, nil
}

type fakeRunner struct {
	launches []RunSpec
	status   string
}

func (f *fakeRunner) LaunchMeshSkill(_ context.Context, _ domainidentity.Principal, spec RunSpec) (string, error) {
	f.launches = append(f.launches, spec)
	return "run-1", nil
}

func (f *fakeRunner) MeshRunStatus(context.Context, domainidentity.Principal, string, string, string) (string, error) {
	return f.status, nil
}

type fakeAudit struct{ entries []domainaudit.Entry }

func (f *fakeAudit) Record(_ context.Context, entry domainaudit.Entry) error {
	f.entries = append(f.entries, entry)
	return nil
}

type fixture struct {
	service  *Service
	store    *memoryStore
	runner   *fakeRunner
	audit    *fakeAudit
	settings *fakeSettings
	users    *fakeUsers
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store := newMemoryStore()
	runner := &fakeRunner{status: "completed"}
	audit := &fakeAudit{}
	settings := &fakeSettings{value: domainsettings.AssistantMeshSettings{Enabled: true, DefaultVisibility: "private", ExperienceCardLifetimeDays: 90, AllowPermanentExperienceCards: true}}
	users := &fakeUsers{
		users: map[string]domainidentity.User{
			"user-a": {ID: "user-a", Status: "active"}, "user-b": {ID: "user-b", Status: "active"}, "admin": {ID: "admin", Status: "active"},
		},
		principals: map[string]domainidentity.Principal{},
	}
	service := New(store, settings, runner, users, users, appaccess.NewPermissionResolver(fakeRoles{}), audit)
	return &fixture{service: service, store: store, runner: runner, audit: audit, settings: settings, users: users}
}

func employee(id string, teams ...string) domainidentity.Principal {
	return domainidentity.Principal{UserID: id, UserName: id, Roles: []string{"employee"}, Teams: teams}
}

func admin() domainidentity.Principal {
	return domainidentity.Principal{UserID: "admin", UserName: "admin", Roles: []string{"admin"}}
}

func skillInput(body string) domain.AssetInput {
	return domain.AssetInput{Kind: domain.KindSkill, Title: "排查工具", Body: body}
}

func (f *fixture) trial(t *testing.T, principal domainidentity.Principal, asset Asset) {
	t.Helper()
	if _, err := f.service.Act(context.Background(), principal, asset.ID, "trial", ActionRequest{ExpectedDigest: asset.DraftDigest, SessionID: "session-1", Prompt: "run"}); err != nil {
		t.Fatalf("trial: %v", err)
	}
}

func TestCreateRejectsUnsupportedKindAndInactiveCaller(t *testing.T) {
	f := newFixture(t)
	if _, err := f.service.Create(context.Background(), employee("user-a"), domain.AssetInput{Kind: "mcp", Title: "x", Body: "y"}); !errors.Is(err, apperrors.ErrUnsupportedOperation) {
		t.Fatalf("mcp create err = %v", err)
	}
	if _, err := f.service.Create(context.Background(), employee("user-x"), skillInput("body")); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("inactive create err = %v", err)
	}
}

func TestDraftAllowsFindingsButTrialBlocks(t *testing.T) {
	f := newFixture(t)
	asset, err := f.service.Create(context.Background(), employee("user-a"), skillInput("Authorization: Bearer abcdefghijklmnopqrstuvwxyz123456"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(asset.Findings) == 0 {
		t.Fatal("expected findings on draft")
	}
	_, err = f.service.Act(context.Background(), employee("user-a"), asset.ID, "trial", ActionRequest{ExpectedDigest: asset.DraftDigest, SessionID: "s", Prompt: "p"})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("trial err = %v", err)
	}
}

func TestUpdateClearsTrialAndRejectsStaleDigest(t *testing.T) {
	f := newFixture(t)
	asset, err := f.service.Create(context.Background(), employee("user-a"), skillInput("v1"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	f.trial(t, employee("user-a"), asset)
	if _, err := f.service.Update(context.Background(), employee("user-a"), asset.ID, "deadbeef", skillInput("v2")); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("stale update err = %v", err)
	}
	updated, err := f.service.Update(context.Background(), employee("user-a"), asset.ID, asset.DraftDigest, skillInput("v2"))
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Trial != nil {
		t.Fatal("trial must be cleared on digest change")
	}
}

func TestPublishRequiresTrialAndSharedGetHidesDraft(t *testing.T) {
	f := newFixture(t)
	asset, err := f.service.Create(context.Background(), employee("user-a", "team-1"), skillInput("body"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	_, err = f.service.Act(context.Background(), employee("user-a", "team-1"), asset.ID, "publish", ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-1"}}})
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("publish without trial err = %v", err)
	}
	f.trial(t, employee("user-a", "team-1"), asset)
	result, err := f.service.Act(context.Background(), employee("user-a", "team-1"), asset.ID, "publish", ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-1"}}})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if result.Asset.Published == nil || result.Asset.Published.Version != 1 {
		t.Fatalf("published = %+v", result.Asset.Published)
	}
	shared, err := f.service.Get(context.Background(), employee("user-b", "team-1"), asset.ID)
	if err != nil {
		t.Fatalf("shared get: %v", err)
	}
	if shared.Draft != nil || shared.Trial != nil || len(shared.Findings) > 0 || shared.Published == nil {
		t.Fatalf("shared asset leaked owner fields: %+v", shared)
	}
	if _, err := f.service.Get(context.Background(), employee("user-b", "team-2"), asset.ID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("out-of-scope get err = %v", err)
	}
	if _, err := f.service.Act(context.Background(), employee("user-a", "team-1"), asset.ID, "revoke", ActionRequest{ExpectedDigest: asset.DraftDigest}); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := f.service.Get(context.Background(), employee("user-b", "team-1"), asset.ID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("revoked get err = %v", err)
	}
}

func TestLinkedSkillRequiresCurrentVisiblePublishedVersion(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, reader := employee("user-a", "team-1"), employee("user-b", "team-1")
	asset, err := f.service.Create(ctx, owner, skillInput("body"))
	if err != nil {
		t.Fatal(err)
	}
	f.trial(t, owner, asset)
	publish := ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-1"}}}
	first, err := f.service.Act(ctx, owner, asset.ID, "publish", publish)
	if err != nil || first.Asset.Published == nil {
		t.Fatalf("initial publication = %+v, %v", first.Asset.Published, err)
	}
	ref := domain.SkillReference{AssetID: asset.ID, Version: first.Asset.Published.Version, Digest: first.Asset.Published.Digest}
	for _, principal := range []domainidentity.Principal{owner, reader} {
		assertLinkedSkillVisibility(t, f.service, principal, ref)
	}
	second, err := f.service.Act(ctx, owner, asset.ID, "publish", publish)
	if err != nil || second.Asset.Published == nil || second.Asset.Published.Version == ref.Version || second.Asset.Published.Digest != ref.Digest {
		t.Fatalf("same-digest republish = %+v, %v", second.Asset.Published, err)
	}
	if _, err := f.service.GetLinkedSkill(ctx, owner, ref); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("stale linked version = %v", err)
	}
	ref.Version = second.Asset.Published.Version
	if err := f.store.Update(ctx, asset.ID, func(_ context.Context, record domain.Record) (json.RawMessage, error) {
		value, err := decodePayload(record.Payload)
		if err != nil {
			return nil, err
		}
		expired := nowUTC().Add(-time.Minute)
		value.Published.ExpiresAt = &expired
		return encodePayload(value)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.GetLinkedSkill(ctx, owner, ref); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("expired linked version = %v", err)
	}
	if got, err := f.service.Get(ctx, owner, asset.ID); err != nil || got.Draft == nil || got.Published == nil {
		t.Fatalf("legacy owner management detail = %+v, %v", got, err)
	}
}

func assertLinkedSkillVisibility(t *testing.T, service *Service, principal domainidentity.Principal, ref domain.SkillReference) {
	t.Helper()
	got, err := service.GetLinkedSkill(t.Context(), principal, ref)
	if err != nil || got.ID != ref.AssetID || got.Published == nil || got.Published.Version != ref.Version || got.Published.Digest != ref.Digest ||
		got.Draft != nil || got.DraftDigest != "" || got.Trial != nil || got.Review != nil || len(got.Findings) != 0 {
		t.Fatalf("linked projection for %q = %+v, %v", principal.UserID, got, err)
	}
	if _, err := service.GetLinkedSkill(t.Context(), employee(principal.UserID), ref); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("linked access after %q leaves team = %v", principal.UserID, err)
	}
}

func TestSkillRunRejectsSameDigestRepublishedVersion(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, reader := employee("user-a", "team-1"), employee("user-b", "team-1")
	asset, err := f.service.Create(ctx, owner, skillInput("body"))
	if err != nil {
		t.Fatal(err)
	}
	f.trial(t, owner, asset)
	publish := ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-1"}}}
	first, err := f.service.Act(ctx, owner, asset.ID, "publish", publish)
	if err != nil || first.Asset.Published == nil || first.Asset.Published.Version != 1 {
		t.Fatalf("publish v1 = %#v, %v", first.Asset.Published, err)
	}
	second, err := f.service.Act(ctx, owner, asset.ID, "publish", publish)
	if err != nil || second.Asset.Published == nil || second.Asset.Published.Version != 2 ||
		second.Asset.Published.Digest != first.Asset.Published.Digest {
		t.Fatalf("republish v2 with same digest = %#v, %v", second.Asset.Published, err)
	}
	v1, v2, zero := 1, 2, 0
	for _, tc := range []struct {
		name    string
		version *int
		want    error
	}{
		{"stale same digest", &v1, apperrors.ErrConflict},
		{"zero", &zero, apperrors.ErrInvalidArgument},
		{"current version", &v2, nil},
		{"legacy omission", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := len(f.runner.launches)
			result, err := f.service.Act(ctx, reader, asset.ID, "run", ActionRequest{
				ExpectedDigest: first.Asset.Published.Digest, ExpectedVersion: tc.version, SessionID: "session-1", Prompt: "run",
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("run error = %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				if len(f.runner.launches) != before {
					t.Fatal("rejected request launched a run")
				}
				return
			}
			if len(f.runner.launches) != before+1 || f.runner.launches[before].Version != v2 || result.RunID == "" {
				t.Fatalf("launches = %#v, run ID = %q", f.runner.launches, result.RunID)
			}
		})
	}
}

func TestOrganizationReviewRequiresIndependentReviewer(t *testing.T) {
	f := newFixture(t)
	owner := employee("user-a")
	asset, err := f.service.Create(context.Background(), owner, skillInput("body"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	f.trial(t, owner, asset)
	result, err := f.service.Act(context.Background(), owner, asset.ID, "publish", ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "organization"}})
	if err != nil {
		t.Fatalf("request review: %v", err)
	}
	if result.Asset.Review == nil || result.Asset.Review.Status != "pending" || result.Asset.Published != nil {
		t.Fatalf("review = %+v", result.Asset.Review)
	}
	if _, err := f.service.Get(context.Background(), employee("user-b"), asset.ID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("pending get err = %v", err)
	}
	pending, err := f.service.Get(context.Background(), admin(), asset.ID)
	if err != nil || pending.Review == nil || pending.Draft != nil {
		t.Fatalf("reviewer view err = %v asset = %+v", err, pending)
	}
	if _, err := f.service.Act(context.Background(), owner, asset.ID, "approve", ActionRequest{}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("self approve err = %v", err)
	}
	if _, err := f.service.Act(context.Background(), admin(), asset.ID, "approve", ActionRequest{ExpectedDigest: asset.DraftDigest}); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("draft fingerprint accepted as approval: %v", err)
	}
	if _, err := f.service.Act(context.Background(), admin(), asset.ID, "approve", ActionRequest{ExpectedDigest: result.Asset.Review.Candidate.Digest}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	shared, err := f.service.Get(context.Background(), employee("user-b"), asset.ID)
	if err != nil || shared.Published == nil || shared.Review != nil {
		t.Fatalf("approved get err = %v asset = %+v", err, shared)
	}
}

func TestAssistantMeshExperienceCardPublishesWithoutRun(t *testing.T) {
	f := newFixture(t)
	owner := employee("user-a", "team-1")
	asset, err := f.service.Create(t.Context(), owner, domain.AssetInput{Kind: domain.KindExperienceCard, Title: "Onboarding", Body: "Follow the checklist."})
	if err != nil {
		t.Fatal(err)
	}
	request := ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-1"}}}
	published, err := f.service.Act(t.Context(), owner, asset.ID, "publish", request)
	if err != nil || published.Asset.Published == nil || published.Asset.Published.ExpiresAt == nil {
		t.Fatalf("expected published experience card with default expiry, got %+v, %v", published, err)
	}
	request.SessionID, request.Prompt = "session", "run"
	if _, err := f.service.Act(t.Context(), owner, asset.ID, "run", request); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("experience card entered executable runtime: %v", err)
	}
}

func TestOrganizationCardApprovalUsesCurrentSkillReferenceAccess(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	author := employee("user-a")
	author.Projects = []string{"project-1"}
	publisher := employee("user-b")
	publisher.Projects = author.Projects
	skill, err := f.service.Create(ctx, publisher, skillInput("body"))
	if err != nil {
		t.Fatal(err)
	}
	f.trial(t, publisher, skill)
	published, err := f.service.Act(ctx, publisher, skill.ID, "publish", ActionRequest{
		ExpectedDigest: skill.DraftDigest,
		Audience:       knowledge.AccessScope{Visibility: "projects", Projects: publisher.Projects},
	})
	if err != nil {
		t.Fatal(err)
	}
	if published.Asset.Published == nil {
		t.Fatal("expected published skill")
	}
	version := published.Asset.Published
	card, err := f.service.Create(ctx, author, domain.AssetInput{
		Kind: domain.KindExperienceCard, Title: "Onboarding", Body: "Follow the checklist.",
		SkillRef: &domain.SkillReference{AssetID: skill.ID, Version: version.Version, Digest: version.Digest},
	})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := f.service.Act(ctx, author, card.ID, "publish", ActionRequest{
		ExpectedDigest: card.DraftDigest, Audience: knowledge.AccessScope{Visibility: "organization"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if pending.Asset.Review == nil {
		t.Fatal("expected pending card review")
	}
	approval := ActionRequest{ExpectedDigest: pending.Asset.Review.Candidate.Digest}
	for _, tc := range []struct {
		name      string
		principal domainidentity.Principal
		status    string
		want      error
	}{
		{"disabled owner", author, "disabled", apperrors.ErrNotFound},
		{"revoked role", domainidentity.Principal{Projects: author.Projects}, "active", apperrors.ErrAccessDenied},
		{"revoked membership", employee(author.UserID), "active", apperrors.ErrConflict},
		{"current employee and project member", author, "active", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.users.users[author.UserID] = domainidentity.User{ID: author.UserID, Status: tc.status}
			f.users.principals[author.UserID] = tc.principal
			result, err := f.service.Act(ctx, admin(), card.ID, "approve", approval)
			if !errors.Is(err, tc.want) {
				t.Fatalf("approve error = %v, want %v", err, tc.want)
			}
			if tc.want == nil && (result.Asset.Review == nil || result.Asset.Review.Status != "approved") {
				t.Fatalf("expected approved review, got %#v", result.Asset.Review)
			}
		})
	}
}

func TestWorkPulsePublishesWithBoundedLifetime(t *testing.T) {
	f := newFixture(t)
	owner := employee("user-a", "team-1")
	asset, err := f.service.Create(t.Context(), owner, domain.AssetInput{
		Kind: domain.KindWorkPulse, Title: "网关迁移", Body: "证书轮换中", WorkStatus: "blocked", BlockerReason: "等待运维窗口",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-1"}}}
	result, err := f.service.Act(t.Context(), owner, asset.ID, "publish", request)
	if err != nil || result.Asset.Published == nil || result.Asset.Published.ExpiresAt == nil {
		t.Fatalf("publish work pulse: %+v, %v", result, err)
	}
	published := result.Asset.Published
	if published.Input.WorkStatus != "blocked" || published.Input.BlockerReason != "等待运维窗口" ||
		published.ExpiresAt.Sub(published.PublishedAt) != 24*time.Hour {
		t.Fatalf("work pulse version = %+v", published)
	}
	shared, err := f.service.Get(t.Context(), employee("user-b", "team-1"), asset.ID)
	if err != nil || shared.Published == nil || shared.Published.Input.WorkStatus != "blocked" {
		t.Fatalf("shared work pulse = %+v, %v", shared, err)
	}
}

func TestWorkPulseLifetimeRules(t *testing.T) {
	now := time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)
	settings := domainsettings.DefaultAssistantMeshSettings()
	for _, tc := range []struct {
		name    string
		kind    string
		request ActionRequest
		want    time.Duration
		wantErr bool
	}{
		{"default", domain.KindWorkPulse, ActionRequest{}, 24 * time.Hour, false},
		{"minimum", domain.KindWorkPulse, ActionRequest{LifetimeHours: 1}, time.Hour, false},
		{"maximum", domain.KindWorkPulse, ActionRequest{LifetimeHours: 336}, 336 * time.Hour, false},
		{"too long", domain.KindWorkPulse, ActionRequest{LifetimeHours: 337}, 0, true},
		{"negative", domain.KindWorkPulse, ActionRequest{LifetimeHours: -1}, 0, true},
		{"permanent", domain.KindWorkPulse, ActionRequest{Permanent: true}, 0, true},
		{"days", domain.KindWorkPulse, ActionRequest{LifetimeDays: 1}, 0, true},
		{"hours on card", domain.KindExperienceCard, ActionRequest{LifetimeHours: 1}, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expires, err := expiresAt(settings, tc.kind, tc.request, now)
			if tc.wantErr {
				if !errors.Is(err, apperrors.ErrInvalidArgument) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil || expires == nil || expires.Sub(now) != tc.want {
				t.Fatalf("expires = %v, %v", expires, err)
			}
		})
	}
}

func TestWorkPulseConfiguredLifetimeThroughPublishing(t *testing.T) {
	f := newFixture(t)
	owner := employee("user-a", "team-a")
	policy := f.settings
	policy.value.WorkPulseDefaultLifetimeHours, policy.value.WorkPulseMaxLifetimeDays = 48, 20
	asset, err := f.service.Create(t.Context(), owner, domain.AssetInput{
		Kind: domain.KindWorkPulse, Title: "网关迁移", Body: "证书轮换中", WorkStatus: "in_progress",
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := f.service.List(t.Context(), owner, "mine", domain.KindWorkPulse, 0)
	if err != nil || page.Defaults.WorkPulseDefaultLifetimeHours != 48 || page.Defaults.WorkPulseMaxLifetimeDays != 20 {
		t.Fatalf("publishing defaults = %+v, %v", page.Defaults, err)
	}

	input := ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-a"}}}
	published, err := f.service.Act(t.Context(), owner, asset.ID, "publish", input)
	if version := published.Asset.Published; err != nil || version == nil || version.ExpiresAt == nil ||
		version.ExpiresAt.Sub(version.PublishedAt) != 48*time.Hour {
		t.Fatalf("configured default was not applied: %+v, %v", published, err)
	}
	now := nowUTC()
	for _, hours := range []int{480, 481} {
		expires, err := expiresAt(policy.value, domain.KindWorkPulse, ActionRequest{LifetimeHours: hours}, now)
		if hours == 480 && (err != nil || expires == nil || expires.Sub(now) != 480*time.Hour) ||
			hours == 481 && !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("configured maximum for %d hours: %v, %v", hours, expires, err)
		}
	}
	policy.value.WorkPulseDefaultLifetimeHours, policy.value.WorkPulseMaxLifetimeDays = 12, 1
	got, err := f.service.Get(t.Context(), owner, asset.ID)
	if err != nil || got.Published == nil || got.Published.ExpiresAt == nil ||
		!got.Published.ExpiresAt.Equal(*published.Asset.Published.ExpiresAt) {
		t.Fatalf("settings update changed an existing deadline: %+v, %v", got, err)
	}
}

func TestWorkPulseOrganizationApprovalKeepsOriginalCap(t *testing.T) {
	f := newFixture(t)
	owner := employee("user-a")
	asset, err := f.service.Create(t.Context(), owner, domain.AssetInput{
		Kind: domain.KindWorkPulse, Title: "网关迁移", Body: "证书轮换中", WorkStatus: "in_progress",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "organization"}, LifetimeHours: 2}
	review, err := f.service.Act(t.Context(), owner, asset.ID, "publish", request)
	if err != nil || review.Asset.Review == nil {
		t.Fatalf("request review: %+v, %v", review, err)
	}
	record, err := f.store.Get(t.Context(), asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	value, err := decodePayload(record.Payload)
	if err != nil {
		t.Fatal(err)
	}
	cap := nowUTC().Add(90 * time.Minute)
	observed := value.Review.Candidate.PublishedAt
	value.Review.Candidate.ExpiresAt = &cap
	record.Payload, err = encodePayload(value)
	if err != nil {
		t.Fatal(err)
	}
	f.store.records[asset.ID] = record
	if _, err := f.service.Act(t.Context(), admin(), asset.ID, "approve", ActionRequest{ExpectedDigest: value.Review.Candidate.Digest}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	record, err = f.store.Get(t.Context(), asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	value, err = decodePayload(record.Payload)
	if err != nil || value.Published == nil || value.Published.ExpiresAt == nil || !value.Published.ExpiresAt.Equal(cap) ||
		!value.Published.PublishedAt.Equal(observed) {
		t.Fatalf("approved work pulse = %+v, %v", value.Published, err)
	}
}

func TestWorkPulseApprovalRejectsExpiredCandidate(t *testing.T) {
	f := newFixture(t)
	owner := employee("user-a")
	asset, err := f.service.Create(t.Context(), owner, domain.AssetInput{
		Kind: domain.KindWorkPulse, Title: "网关迁移", Body: "证书轮换中", WorkStatus: "in_progress",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := ActionRequest{ExpectedDigest: asset.DraftDigest, Audience: knowledge.AccessScope{Visibility: "organization"}, LifetimeHours: 1}
	review, err := f.service.Act(t.Context(), owner, asset.ID, "publish", request)
	if err != nil || review.Asset.Review == nil {
		t.Fatalf("request review: %+v, %v", review, err)
	}
	record, err := f.store.Get(t.Context(), asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	value, err := decodePayload(record.Payload)
	if err != nil {
		t.Fatal(err)
	}
	past := nowUTC().Add(-time.Minute)
	value.Review.Candidate.ExpiresAt = &past
	record.Payload, err = encodePayload(value)
	if err != nil {
		t.Fatal(err)
	}
	f.store.records[asset.ID] = record
	if _, err := f.service.Act(t.Context(), admin(), asset.ID, "approve", ActionRequest{ExpectedDigest: value.Review.Candidate.Digest}); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("expired approval err = %v", err)
	}
}

func TestAssistantMeshDLPFindsPrivateAddressInZipAttachment(t *testing.T) {
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	entry, err := archive.Create("notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("example internal endpoint: 10.24.12.45")); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	input := skillInput("Archived notes")
	input.Files = map[string]string{"notes.zip": base64.StdEncoding.EncodeToString(data.Bytes())}
	f := newFixture(t)
	owner := employee("user-a")
	asset, err := f.service.Create(t.Context(), owner, input)
	if err != nil || len(asset.Findings) != 1 || asset.Findings[0] != "internal_ip" {
		t.Fatalf("ZIP attachment findings = %v, %v", asset.Findings, err)
	}
	_, err = f.service.Act(t.Context(), owner, asset.ID, "trial", ActionRequest{ExpectedDigest: asset.DraftDigest, SessionID: "s", Prompt: "p"})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("sensitive archive trial returned %v", err)
	}
}
