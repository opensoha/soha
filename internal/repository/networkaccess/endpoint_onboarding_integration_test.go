package networkaccess_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	access "github.com/opensoha/soha/internal/application/access"
	app "github.com/opensoha/soha/internal/application/networkaccess"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	audit "github.com/opensoha/soha/internal/domain/audit"
	identity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	operation "github.com/opensoha/soha/internal/domain/operation"
	"github.com/opensoha/soha/internal/infrastructure/config"
	dbstore "github.com/opensoha/soha/internal/infrastructure/db"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	repository "github.com/opensoha/soha/internal/repository/networkaccess"
	pgtest "github.com/opensoha/soha/internal/testsupport/postgres"
	"go.uber.org/zap"
)

func TestEndpointOnboardingWithPostgres(t *testing.T) {
	scenario := newOnboardingPostgresScenario(t)
	first, second := scenario.requestPolicyAndOwnership(t)
	scenario.approveRevokeAndResubmit(t, first, second)
}

type onboardingPostgresScenario struct {
	ctx                   context.Context
	store                 *dbstore.Store
	svc                   *app.EndpointOnboardingService
	admin, user, other    identity.Principal
	session, otherSession identity.AccessContext
	input1, input2        domain.EndpointOnboardingInput
}

func newOnboardingPostgresScenario(t *testing.T) *onboardingPostgresScenario {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	store := endpointOnboardingDatabase(ctx, t)
	repo := repository.New(store.DB())
	svc, _ := newOnboardingTestService(t, repo)
	admin := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store), Roles: []string{"endpoint-operator"}}
	user := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store)}
	other := identity.Principal{UserID: seedOnboardingAccount(ctx, t, store)}
	session := seedOnboardingSession(ctx, t, store, user.UserID)
	otherSession := seedOnboardingSession(ctx, t, store, other.UserID)
	input1 := seedOnboardingDevice(ctx, t, store, user.UserID)
	input2 := seedOnboardingDevice(ctx, t, store, user.UserID)
	return &onboardingPostgresScenario{ctx: ctx, store: store, svc: svc, admin: admin, user: user, other: other, session: session, otherSession: otherSession, input1: input1, input2: input2}
}

func (s *onboardingPostgresScenario) requestPolicyAndOwnership(t *testing.T) (domain.EndpointOnboardingRequest, domain.EndpointOnboardingRequest) {
	t.Helper()
	policy, err := s.svc.Policy(s.ctx, s.admin)
	if err != nil || policy.Mode != domain.OnboardingAutomatic || policy.MaxDevicesPerUser != 5 || policy.AutoApproveTeamIDs == nil {
		t.Fatalf("unexpected default policy: %#v, %v", policy, err)
	}
	policy.MaxDevicesPerUser, policy.AutoApproveTeamIDs = 1, []string{"network-team"}
	if _, err := s.svc.PutPolicy(s.ctx, s.admin, policy); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.PutPolicy(s.ctx, s.user, policy); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("employee updated policy: %v", err)
	}
	first := requestOnboarding(s.ctx, t, s.svc, s.user, s.session, s.input1, domain.OnboardingPending)
	second := requestOnboarding(s.ctx, t, s.svc, s.user, s.session, s.input2, domain.OnboardingPending)
	replayed := requestOnboarding(s.ctx, t, s.svc, s.user, s.session, s.input1, domain.OnboardingPending)
	if first.ID != replayed.ID || first.RuntimeID != replayed.RuntimeID {
		t.Fatalf("idempotent retry created a new binding: %s vs %s", first.ID, replayed.ID)
	}
	changed := s.input1
	changed.Challenge = strings.Repeat("c", 32)
	if _, err := s.svc.Request(s.ctx, s.user, s.session, changed.ServerOrigin, changed); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("changed transcript replayed successfully: %v", err)
	}
	if _, err := s.svc.Request(s.ctx, s.other, s.otherSession, s.input1.ServerOrigin, s.input1); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("other employee submitted the owned device: %v", err)
	}
	if _, err := s.svc.OwnRequest(s.ctx, s.other, s.otherSession, first.ID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("other employee read the request: %v", err)
	}
	if _, err := s.svc.Change(s.ctx, s.other, s.otherSession, first.ID, "remove"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("other employee removed the request: %v", err)
	}
	return first, second
}

func (s *onboardingPostgresScenario) approveRevokeAndResubmit(t *testing.T, first, second domain.EndpointOnboardingRequest) {
	t.Helper()
	approved, pending := approveOneOnboardingRequest(s.ctx, t, s.svc, s.admin, first, second)
	removed, err := s.svc.Change(s.ctx, s.user, s.session, approved.ID, "remove")
	if err != nil || removed.Status != domain.OnboardingRemoved {
		t.Fatalf("owner removal did not release the reservation: %#v, %v", removed, err)
	}
	if result, err := s.svc.Change(s.ctx, s.admin, identity.AccessContext{}, pending.ID, "approve"); err != nil || result.Status != domain.OnboardingApproved {
		t.Fatalf("available slot did not transfer: %#v, %v", result, err)
	}
	revoked, err := s.svc.Change(s.ctx, s.admin, identity.AccessContext{}, pending.ID, "revoke")
	if err != nil || revoked.Status != domain.OnboardingRevoked || !revoked.Blocked {
		t.Fatalf("operator revocation did not block: %#v, %v", revoked, err)
	}
	retry := s.input1
	if retry.DeviceID != revoked.DeviceID {
		retry = s.input2
	}
	retry.IdempotencyKey = uuid.NewString()
	if err := s.store.Exec(s.ctx, `INSERT INTO teams(id,name,slug) VALUES('network-team','Network Team','network-team')`); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Exec(s.ctx, `INSERT INTO user_team_bindings(id,user_id,team_id) VALUES($1,$2,'network-team')`, uuid.NewString(), s.user.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Request(s.ctx, s.user, s.session, retry.ServerOrigin, retry); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("revoked device was allowed to submit a fresh request: %v", err)
	}
	if result, err := s.svc.Change(s.ctx, s.admin, identity.AccessContext{}, revoked.ID, "unblock"); err != nil || result.Blocked {
		t.Fatalf("operator unblock failed: %#v, %v", result, err)
	}
	resubmitted := requestOnboarding(s.ctx, t, s.svc, s.user, s.session, retry, domain.OnboardingPending)
	if resubmitted.RuntimeID == revoked.RuntimeID {
		t.Fatal("a new request reused the revoked runtime")
	}
	automatic := seedOnboardingDevice(s.ctx, t, s.store, s.user.UserID)
	requestOnboarding(s.ctx, t, s.svc, s.user, s.session, automatic, domain.OnboardingApproved)
}

func newOnboardingTestService(t *testing.T, repo *repository.Repository) (*app.EndpointOnboardingService, *app.Service) {
	t.Helper()
	key, err := keyring.NewKey("onboarding-test", "isolated-test-key", time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := keyring.New(key, nil)
	if err != nil {
		t.Fatal(err)
	}
	base, err := app.New(repo, access.NewPermissionResolver(onboardingRoles{}), onboardingScope{}, onboardingAudit{}, onboardingOperations{}, keys)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := app.NewEndpointOnboardingService(base, repo)
	if err != nil {
		t.Fatal(err)
	}
	return svc, base
}

func endpointOnboardingDatabase(ctx context.Context, t *testing.T) *dbstore.Store {
	t.Helper()
	portText := os.Getenv("SOHA_ENDPOINT_ONBOARDING_TEST_POSTGRES_PORT")
	if portText == "" {
		t.Skip("set SOHA_ENDPOINT_ONBOARDING_TEST_POSTGRES_PORT for an isolated PostgreSQL test instance")
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	store, err := dbstore.New(pgtest.Configure(t, config.DatabaseConfig{
		Driver: "postgres", Host: "127.0.0.1", Port: port, Name: "soha", User: "pgsql", Password: "test-only", SSLMode: "disable",
		MaxOpenConns: 4, MaxIdleConns: 2, ConnMaxLifetime: time.Minute,
	}), zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	migrations := filepath.Join("..", "..", "..", "migrations", "postgres")
	if err := store.MigrateFromFile(ctx, migrations); err != nil {
		t.Fatal(err)
	}
	return store
}

func seedOnboardingAccount(ctx context.Context, t *testing.T, store *dbstore.Store) string {
	t.Helper()
	id := uuid.NewString()
	if err := store.Exec(ctx, `INSERT INTO users(id, username, email) VALUES($1::uuid,$1::uuid::text,$1::uuid::text || '@example.test')`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func seedOnboardingSession(ctx context.Context, t *testing.T, store *dbstore.Store, user string) identity.AccessContext {
	t.Helper()
	id := uuid.NewString()
	if err := store.Exec(ctx, `INSERT INTO sessions(id,user_id,refresh_token_id,provider_type,expires_at) VALUES($1,$2,$3,'local',$4)`,
		id, user, uuid.NewString(), time.Now().UTC().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return identity.AccessContext{TokenKind: "session_access", SessionID: id, SubjectID: user, SubjectType: "user"}
}

func seedOnboardingDevice(ctx context.Context, t *testing.T, store *dbstore.Store, user string) domain.EndpointOnboardingInput {
	t.Helper()
	id := uuid.NewString()
	if err := store.Exec(ctx, `INSERT INTO network_access_devices(id,owner_user_id,name,platform,status) VALUES($1,$2,$1,'windows','pending')`, id, user); err != nil {
		t.Fatal(err)
	}
	return domain.EndpointOnboardingInput{
		DeviceID: id, ServerOrigin: "https://onboard.example.test", WindowsSID: "S-1-5-21-123",
		ControlKeyFingerprint: "sha256:" + strings.Repeat("a", 64), IngestKeyFingerprint: "sha256:" + strings.Repeat("b", 64),
		IdempotencyKey: uuid.NewString(), Challenge: strings.Repeat("a", 32),
	}
}

func requestOnboarding(ctx context.Context, t *testing.T, svc *app.EndpointOnboardingService, principal identity.Principal, session identity.AccessContext, input domain.EndpointOnboardingInput, expectedStatus string) domain.EndpointOnboardingRequest {
	t.Helper()
	item, err := svc.Request(ctx, principal, session, input.ServerOrigin, input)
	if err != nil || item.Status != expectedStatus {
		t.Fatalf("onboarding request status %q, want %q: %v", item.Status, expectedStatus, err)
	}
	return item
}

func approveOneOnboardingRequest(ctx context.Context, t *testing.T, svc *app.EndpointOnboardingService, admin identity.Principal, first, second domain.EndpointOnboardingRequest) (domain.EndpointOnboardingRequest, domain.EndpointOnboardingRequest) {
	t.Helper()
	type decision struct {
		item domain.EndpointOnboardingRequest
		err  error
	}
	out := make(chan decision, 2)
	for _, request := range []domain.EndpointOnboardingRequest{first, second} {
		go func() {
			item, err := svc.Change(ctx, admin, identity.AccessContext{}, request.ID, "approve")
			out <- decision{item, err}
		}()
	}
	result1, result2 := <-out, <-out
	if result1.err != nil {
		result1, result2 = result2, result1
	}
	if result1.err != nil || result1.item.Status != domain.OnboardingApproved || !errors.Is(result2.err, apperrors.ErrConflict) {
		t.Fatalf("one slot allowed an unexpected combination: %v, %v", result1.err, result2.err)
	}
	return result1.item, result2.item
}

type onboardingRoles struct{}

func (onboardingRoles) ListRolePermissions(context.Context) (map[string][]string, error) {
	return map[string][]string{"endpoint-operator": {access.PermNetworkAccessEnrollmentsView,
		access.PermNetworkAccessPolicyUpdate, access.PermNetworkAccessEnrollmentsCreate, access.PermNetworkAccessEnrollmentsRevoke}}, nil
}

type onboardingScope struct{}

func (onboardingScope) Authorize(context.Context, domainaccess.Request) (domainaccess.Decision, error) {
	return domainaccess.Decision{Allowed: true}, nil
}

type onboardingAudit struct{}

func (onboardingAudit) Record(context.Context, audit.Entry) error { return nil }

type onboardingOperations struct{}

func (onboardingOperations) Record(context.Context, operation.Entry) error { return nil }
