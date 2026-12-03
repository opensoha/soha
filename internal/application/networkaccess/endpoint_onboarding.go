package networkaccess

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	identity "github.com/opensoha/soha/internal/domain/identity"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

const (
	onboardingPendingTTL     = 24 * time.Hour
	onboardingReservationTTL = 10 * time.Minute
)

type EndpointOnboardingDecision func(*domain.EndpointOnboardingRequest, domain.EndpointOnboardingFacts) error

type EndpointOnboardingHandoff struct {
	RequestID, DeviceID, ServerOrigin, ChallengeDigest string
	UserID, SessionID                                  string
	Now                                                time.Time
}

type EndpointOnboardingStore interface {
	EndpointOnboardingPolicy(context.Context) (domain.EndpointOnboardingPolicy, error)
	PutEndpointOnboardingPolicy(context.Context, domain.EndpointOnboardingPolicy) error
	CreateEndpointOnboardingRequest(context.Context, domain.EndpointOnboardingRequest, EndpointOnboardingDecision) (domain.EndpointOnboardingRequest, error)
	GetEndpointOnboardingRequest(context.Context, string, string, time.Time) (domain.EndpointOnboardingRequest, error)
	ListEndpointOnboardingRequests(ctx context.Context, owner string, limit, offset int, now time.Time) ([]domain.EndpointOnboardingRequest, error)
	ChangeEndpointOnboardingRequest(context.Context, string, string, string, time.Time, EndpointOnboardingDecision) (domain.EndpointOnboardingRequest, error)
	HandoffEndpointOnboardingDevice(context.Context, EndpointOnboardingHandoff) (domain.EndpointOnboardingRequest, error)
}

type EndpointOnboardingService struct {
	base         *Service
	store        EndpointOnboardingStore
	now          func() time.Time
	provisioning EndpointCredentialProvisioning
	issue        EndpointCertificateIssue
}

func NewEndpointOnboardingService(base *Service, store EndpointOnboardingStore) (*EndpointOnboardingService, error) {
	if base == nil || isNilDependency(store) {
		return nil, fmt.Errorf("endpoint onboarding service requires network access and a store")
	}
	return &EndpointOnboardingService{base: base, store: store, now: time.Now}, nil
}

func (s *EndpointOnboardingService) Policy(ctx context.Context, p identity.Principal) (domain.EndpointOnboardingPolicy, error) {
	if err := s.authorizeOperator(ctx, p, appaccess.PermNetworkAccessEnrollmentsView, resourceScope{kind: "EndpointOnboardingPolicy", id: "default"}); err != nil {
		return domain.EndpointOnboardingPolicy{}, err
	}
	return s.store.EndpointOnboardingPolicy(ctx)
}

func (s *EndpointOnboardingService) PutPolicy(ctx context.Context, p identity.Principal, policy domain.EndpointOnboardingPolicy) (domain.EndpointOnboardingPolicy, error) {
	if err := s.authorizeOperator(ctx, p, appaccess.PermNetworkAccessPolicyUpdate, resourceScope{kind: "EndpointOnboardingPolicy", id: "default"}); err != nil {
		return policy, err
	}
	if err := validateEndpointOnboardingPolicy(policy); err != nil {
		return policy, err
	}
	if err := s.store.PutEndpointOnboardingPolicy(ctx, policy); err != nil {
		return policy, err
	}
	s.base.recordMutation(ctx, p, "network_access.endpoint_onboarding.policy_update", "EndpointOnboardingPolicy", "default", "default")
	return policy, nil
}

func (s *EndpointOnboardingService) Request(ctx context.Context, p identity.Principal, access identity.AccessContext, origin string, input domain.EndpointOnboardingInput) (domain.EndpointOnboardingRequest, error) {
	if err := onboardingUser(p, access); err != nil {
		return domain.EndpointOnboardingRequest{}, err
	}
	if err := bindEndpointOnboardingOrigin(origin, &input); err != nil {
		return domain.EndpointOnboardingRequest{}, err
	}
	binding, err := json.Marshal(input)
	if err != nil {
		return domain.EndpointOnboardingRequest{}, err
	}
	now := s.now().UTC()
	item := domain.EndpointOnboardingRequest{
		ID: uuid.NewString(), DeviceID: input.DeviceID, UserID: p.UserID, ServerOrigin: input.ServerOrigin,
		RuntimeID: uuid.NewString(), SessionID: access.SessionID, BindingDigest: fmt.Sprintf("sha256:%x", sha256.Sum256(binding)),
		ChallengeDigest: endpointDigest(input.Challenge), IdempotencyKey: input.IdempotencyKey, ControlKeyFingerprint: input.ControlKeyFingerprint, IngestKeyFingerprint: input.IngestKeyFingerprint,
		Status: domain.OnboardingPending, ExpiresAt: now.Add(onboardingPendingTTL), CreatedAt: now, UpdatedAt: now,
	}
	result, err := s.store.CreateEndpointOnboardingRequest(ctx, item, decideEndpointOnboardingRequest)
	s.audit(ctx, p, "request", result, err)
	return result, err
}

func (s *EndpointOnboardingService) OwnRequest(ctx context.Context, p identity.Principal, access identity.AccessContext, id string) (domain.EndpointOnboardingRequest, error) {
	if err := onboardingUser(p, access); err != nil {
		return domain.EndpointOnboardingRequest{}, err
	}
	if !onboardingRequestID(id) {
		return domain.EndpointOnboardingRequest{}, invalid("requestID must be a UUID")
	}
	return s.store.GetEndpointOnboardingRequest(ctx, p.UserID, id, s.now().UTC())
}

func (s *EndpointOnboardingService) OwnDevices(ctx context.Context, p identity.Principal, access identity.AccessContext, limit int) ([]domain.EndpointOnboardingRequest, error) {
	if err := onboardingUser(p, access); err != nil {
		return nil, err
	}
	if err := validateListFilter("", limit); err != nil {
		return nil, err
	}
	return s.store.ListEndpointOnboardingRequests(ctx, p.UserID, boundedLimit(limit), 0, s.now().UTC())
}

func (s *EndpointOnboardingService) AdminRequests(ctx context.Context, p identity.Principal, limit int) ([]domain.EndpointOnboardingRequest, error) {
	key := appaccess.PermNetworkAccessEnrollmentsView
	if err := s.base.authorize(ctx, p, key); err != nil {
		return nil, err
	}
	if err := validateListFilter("", limit); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	return collectVisible(ctx, boundedLimit(limit), func(limit, offset int) ([]domain.EndpointOnboardingRequest, error) {
		return s.store.ListEndpointOnboardingRequests(ctx, "", limit, offset, now)
	}, func(item domain.EndpointOnboardingRequest) error {
		return s.base.authorizeScope(ctx, p, key, onboardingScope(item))
	})
}

func (s *EndpointOnboardingService) Handoff(ctx context.Context, p identity.Principal, access identity.AccessContext, origin, requestID, deviceID, challenge string) error {
	if err := onboardingUser(p, access); err != nil {
		return err
	}
	if !onboardingRequestID(requestID) || !runtimeIdentifierPattern.MatchString(deviceID) || !validOnboardingOpaqueValue(challenge, 32) {
		return invalid("invalid endpoint onboarding handoff request or proof")
	}
	origin, err := normalizeEndpointOrigin(origin)
	if err != nil {
		return err
	}
	item, err := s.store.HandoffEndpointOnboardingDevice(ctx, EndpointOnboardingHandoff{
		RequestID: requestID, DeviceID: deviceID, ServerOrigin: origin, ChallengeDigest: endpointDigest(challenge),
		UserID: p.UserID, SessionID: access.SessionID, Now: s.now().UTC(),
	})
	if item.ID == "" {
		item = domain.EndpointOnboardingRequest{ID: requestID, DeviceID: deviceID, ServerOrigin: origin}
	}
	s.audit(ctx, p, "handoff", item, err)
	return err
}

func (s *EndpointOnboardingService) Change(ctx context.Context, p identity.Principal, access identity.AccessContext, id, action string) (domain.EndpointOnboardingRequest, error) {
	if !onboardingRequestID(id) {
		return domain.EndpointOnboardingRequest{}, invalid("requestID must be a UUID")
	}
	now := s.now().UTC()
	owner, err := s.authorizeChange(ctx, p, access, id, action, now)
	if err != nil {
		return domain.EndpointOnboardingRequest{}, err
	}
	item, err := s.store.ChangeEndpointOnboardingRequest(ctx, owner, id, action, now, func(item *domain.EndpointOnboardingRequest, facts domain.EndpointOnboardingFacts) error {
		return changeEndpointOnboardingRequest(item, facts, action, now)
	})
	s.audit(ctx, p, action, item, err)
	return item, err
}

func (s *EndpointOnboardingService) authorizeChange(ctx context.Context, p identity.Principal, access identity.AccessContext, id, action string, now time.Time) (string, error) {
	switch action {
	case "remove":
		return p.UserID, onboardingUser(p, access)
	case "approve", "reject", "revoke", "unblock":
		key := appaccess.PermNetworkAccessEnrollmentsRevoke
		if action == "approve" {
			key = appaccess.PermNetworkAccessEnrollmentsCreate
		}
		if err := s.base.authorize(ctx, p, key); err != nil {
			return "", err
		}
		item, err := s.store.GetEndpointOnboardingRequest(ctx, "", id, now)
		if err != nil {
			return "", err
		}
		return "", s.base.authorizeScope(ctx, p, key, onboardingScope(item))
	default:
		return "", invalid("endpoint onboarding action is invalid")
	}
}

func (s *EndpointOnboardingService) authorizeOperator(ctx context.Context, p identity.Principal, key string, scope resourceScope) error {
	if err := s.base.authorize(ctx, p, key); err != nil {
		return err
	}
	return s.base.authorizeScope(ctx, p, key, scope)
}

func onboardingScope(item domain.EndpointOnboardingRequest) resourceScope {
	return resourceScope{kind: "EndpointOnboardingRequest", id: item.ID, deviceID: item.DeviceID, ownerUserID: item.UserID}
}

func onboardingUser(p identity.Principal, access identity.AccessContext) error {
	if p.UserID == "" || access.TokenKind != "session_access" || access.SubjectType != "user" || access.SubjectID != p.UserID || access.SessionID == "" || p.AccessTokenID != "" {
		return onboardingError(apperrors.ErrUnauthorized, "endpoint_onboarding_session_required", "An authenticated user session is required.", "需要有效的用户登录会话。")
	}
	return networkUserSubject(p.UserID)
}

var (
	onboardingSIDPattern         = regexp.MustCompile(`^S-1(-[0-9]+)+$`)
	onboardingFingerprintPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	onboardingOpaqueValuePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func bindEndpointOnboardingOrigin(origin string, input *domain.EndpointOnboardingInput) error {
	if !runtimeIdentifierPattern.MatchString(input.DeviceID) || !validEndpointOnboardingPrincipal(input) ||
		!onboardingFingerprintPattern.MatchString(input.ControlKeyFingerprint) || !onboardingFingerprintPattern.MatchString(input.IngestKeyFingerprint) ||
		input.ControlKeyFingerprint == input.IngestKeyFingerprint ||
		!validOnboardingOpaqueValue(input.Challenge, 32) || !validOnboardingOpaqueValue(input.IdempotencyKey, 16) {
		return invalid("invalid endpoint onboarding device, desktop identity, fingerprints, challenge or idempotency key")
	}
	expected, err := normalizeEndpointOrigin(origin)
	if err != nil {
		return err
	}
	input.ServerOrigin, err = normalizeEndpointOrigin(input.ServerOrigin)
	if err != nil {
		return err
	}
	if input.ServerOrigin != expected {
		return onboardingError(apperrors.ErrAccessDenied, "endpoint_onboarding_origin_mismatch", "The onboarding request belongs to a different server.", "入网申请属于其他服务器。")
	}
	return nil
}

func validEndpointOnboardingPrincipal(input *domain.EndpointOnboardingInput) bool {
	if input.UnixUID != nil {
		return input.WindowsSID == "" && *input.UnixUID > 0 && *input.UnixUID <= 2147483647
	}
	return len(input.WindowsSID) <= 184 && onboardingSIDPattern.MatchString(input.WindowsSID)
}

func validOnboardingOpaqueValue(value string, minimum int) bool {
	return len(value) >= minimum && len(value) <= 128 && onboardingOpaqueValuePattern.MatchString(value)
}

func normalizeEndpointOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 512 || u == nil || u.User != nil || u.Hostname() == "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", invalid("serverOrigin must contain only an HTTP or HTTPS origin")
	}
	scheme, host, port := strings.ToLower(u.Scheme), strings.ToLower(u.Hostname()), u.Port()
	if scheme != "http" && scheme != "https" {
		return "", invalid("serverOrigin must contain only an HTTP or HTTPS origin")
	}
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	switch {
	case port != "":
		host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		host = "[" + host + "]"
	}
	return scheme + "://" + host, nil
}

func validateEndpointOnboardingPolicy(policy domain.EndpointOnboardingPolicy) error {
	switch policy.Mode {
	case domain.OnboardingAutomatic, domain.OnboardingApprovalRequired, domain.OnboardingDisabled:
	default:
		return invalid("endpoint onboarding mode is invalid")
	}
	if policy.MaxDevicesPerUser < 0 || policy.MaxDevicesPerUser > 100 || policy.AutoApproveTeamIDs == nil || len(policy.AutoApproveTeamIDs) > 100 {
		return invalid("invalid endpoint onboarding device limit or automatic approval teams")
	}
	teams := slices.Clone(policy.AutoApproveTeamIDs)
	for _, team := range teams {
		if strings.TrimSpace(team) != team || team == "" || len(team) > 128 {
			return invalid("invalid endpoint onboarding team")
		}
	}
	slices.Sort(teams)
	if len(slices.Compact(teams)) != len(policy.AutoApproveTeamIDs) {
		return invalid("duplicate endpoint onboarding team")
	}
	return nil
}

func decideEndpointOnboardingRequest(item *domain.EndpointOnboardingRequest, facts domain.EndpointOnboardingFacts) error {
	if facts.Policy.Mode == domain.OnboardingDisabled {
		return onboardingError(apperrors.ErrAccessDenied, "endpoint_onboarding_disabled", "Endpoint onboarding is disabled.", "终端入网已关闭。")
	}
	if facts.RequiresApproval || facts.Policy.Mode == domain.OnboardingApprovalRequired ||
		(len(facts.Policy.AutoApproveTeamIDs) != 0 && !slices.ContainsFunc(facts.Teams, func(team string) bool {
			return slices.Contains(facts.Policy.AutoApproveTeamIDs, team)
		})) {
		return nil
	}
	return approveEndpointOnboardingRequest(item, facts, item.CreatedAt)
}

func approveEndpointOnboardingRequest(item *domain.EndpointOnboardingRequest, facts domain.EndpointOnboardingFacts, now time.Time) error {
	if facts.Policy.Mode == domain.OnboardingDisabled {
		return onboardingError(apperrors.ErrAccessDenied, "endpoint_onboarding_disabled", "Endpoint onboarding is disabled.", "终端入网已关闭。")
	}
	if facts.Policy.MaxDevicesPerUser > 0 && facts.ReservedDevices >= facts.Policy.MaxDevicesPerUser {
		return onboardingError(apperrors.ErrConflict, "endpoint_onboarding_device_limit", "The user has reached the endpoint device limit.", "终端设备名额已满。")
	}
	item.Status, item.ExpiresAt = domain.OnboardingApproved, now.Add(onboardingReservationTTL)
	return nil
}

func changeEndpointOnboardingRequest(item *domain.EndpointOnboardingRequest, facts domain.EndpointOnboardingFacts, action string, now time.Time) error {
	switch action {
	case "approve":
		if item.Status == domain.OnboardingApproved {
			return nil
		}
		if item.Status == domain.OnboardingPending {
			return approveEndpointOnboardingRequest(item, facts, now)
		}
	case "reject":
		if item.Status == domain.OnboardingPending || item.Status == domain.OnboardingApproved || item.Status == domain.OnboardingRejected {
			item.Status = domain.OnboardingRejected
			return nil
		}
	case "revoke":
		if item.Status != domain.OnboardingRemoved {
			item.Status, item.Blocked = domain.OnboardingRevoked, true
			return nil
		}
	case "unblock":
		if item.Status == domain.OnboardingRevoked {
			item.Blocked = false
			return nil
		}
	case "remove":
		if !item.Blocked && item.Status != domain.OnboardingRevoked {
			item.Status = domain.OnboardingRemoved
			return nil
		}
	}
	return onboardingError(apperrors.ErrConflict, "endpoint_onboarding_state_conflict", "The endpoint onboarding state no longer permits this action.", "当前终端入网状态不允许此操作。")
}

func onboardingRequestID(id string) bool {
	return uuid.Validate(id) == nil && len(id) == 36
}

func onboardingError(kind error, code, en, zh string) error {
	return apperrors.NewBusiness(kind, code, en, zh)
}

func (s *EndpointOnboardingService) audit(ctx context.Context, p identity.Principal, action string, item domain.EndpointOnboardingRequest, err error) {
	meta := requestctx.FromContext(ctx)
	name := "network_access.endpoint_onboarding." + action
	result := "success"
	if err != nil {
		result = "failure"
	}
	metadata := map[string]any{
		"module": "network_access", "resourceKind": "EndpointOnboardingRequest", "targetId": item.ID, "userId": item.UserID,
		"deviceId": item.DeviceID, "serverOrigin": item.ServerOrigin, "runtimeId": item.RuntimeID, "status": item.Status,
		"controlKeyFingerprint": item.ControlKeyFingerprint, "ingestKeyFingerprint": item.IngestKeyFingerprint,
	}
	_ = s.base.audit.Record(ctx, domainaudit.Entry{
		ActorID: p.UserID, ActorName: p.UserName, Roles: p.Roles, Teams: p.Teams, ResourceKind: "EndpointOnboardingRequest", ResourceName: item.ID,
		Action: name, Result: result, Summary: name, RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP, Metadata: metadata,
	})
	_ = s.base.operations.Record(ctx, operationentry.New(ctx, p, name, metadata, result, name, nil))
}
