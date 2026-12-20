package deliverytrigger

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domain "github.com/opensoha/soha/internal/domain/deliverytrigger"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

var eventCommitPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)

func webhookMatchesRepositoryProvider(webhookProvider, repositoryProvider string) bool {
	switch webhookProvider {
	case "gitlab_standard":
		return repositoryProvider == "gitlab"
	case "github":
		return repositoryProvider == "github"
	case "gitea":
		return repositoryProvider == "gitea"
	case "standard_webhook":
		return repositoryProvider == "gitlab" || repositoryProvider == "github" || repositoryProvider == "gitea"
	default:
		return false
	}
}

func decodeSigningSecret(value string) ([]byte, error) {
	if !strings.HasPrefix(value, "whsec_") || len(value) > 2000 {
		return nil, fmt.Errorf("%w: use a Standard Webhooks signing token", apperrors.ErrInvalidArgument)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "whsec_"))
	if err != nil || len(key) < 32 {
		return nil, fmt.Errorf("%w: signing token must contain at least 32 random bytes", apperrors.ErrInvalidArgument)
	}
	return key, nil
}

func decodeSigningSecretForProvider(provider, value string) ([]byte, error) {
	switch provider {
	case "github", "gitea":
		if strings.HasPrefix(value, "whsec_") {
			return decodeSigningSecret(value)
		}
		if len(value) < 32 || len(value) > 2000 || strings.ContainsFunc(value, unicode.IsControl) {
			return nil, fmt.Errorf("%w: webhook signing secret must be 32..2000 printable characters or whsec_ token", apperrors.ErrInvalidArgument)
		}
		return []byte(value), nil
	default:
		return decodeSigningSecret(value)
	}
}

func verifyWebhook(secret, id, timestamp, signature string, body []byte, now time.Time) (time.Time, error) {
	if id == "" || len(id) > 200 || len(timestamp) > 12 || len(signature) > 2000 || len(body) > 1<<20 || strings.ContainsAny(id, "\x00\r\n") {
		return time.Time{}, apperrors.ErrUnauthorized
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return time.Time{}, apperrors.ErrUnauthorized
	}
	at := time.Unix(seconds, 0).UTC()
	if at.Before(now.Add(-5*time.Minute)) || at.After(now.Add(5*time.Minute)) {
		return at, apperrors.ErrUnauthorized
	}
	key, err := decodeSigningSecret(secret)
	if err != nil {
		return at, apperrors.ErrUnauthorized
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(id + "." + timestamp + "."))
	_, _ = mac.Write(body)
	expected := mac.Sum(nil)
	for _, value := range strings.Fields(signature) {
		version, encoded, ok := strings.Cut(value, ",")
		if !ok || version != "v1" {
			continue
		}
		actual, err := base64.StdEncoding.DecodeString(encoded)
		if err == nil && hmac.Equal(actual, expected) {
			return at, nil
		}
	}
	return at, apperrors.ErrUnauthorized
}

func verifyHMACSHA256Hex(provider, secret, deliveryID, signatureHeader string, body []byte, requirePrefix bool) error {
	if deliveryID == "" || len(deliveryID) > 200 || strings.ContainsFunc(deliveryID, unicode.IsControl) || len(body) > 1<<20 {
		return apperrors.ErrUnauthorized
	}
	rawSig := strings.TrimSpace(signatureHeader)
	if requirePrefix {
		if !strings.HasPrefix(rawSig, "sha256=") {
			return apperrors.ErrUnauthorized
		}
		rawSig = strings.TrimPrefix(rawSig, "sha256=")
	} else {
		rawSig = strings.TrimPrefix(rawSig, "sha256=")
	}
	actual, err := hex.DecodeString(rawSig)
	if err != nil || len(actual) != sha256.Size {
		return apperrors.ErrUnauthorized
	}
	key, err := decodeSigningSecretForProvider(provider, secret)
	if err != nil {
		return apperrors.ErrUnauthorized
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(body)
	if !hmac.Equal(actual, mac.Sum(nil)) {
		return apperrors.ErrUnauthorized
	}
	return nil
}

type gitLabPush struct {
	Kind    string `json:"object_kind"`
	Ref     string `json:"ref"`
	After   string `json:"after"`
	Project struct {
		ID int64 `json:"id"`
	} `json:"project"`
}

type gitHubOrGiteaPayload struct {
	Action     string `json:"action"`
	Ref        string `json:"ref"`
	RefType    string `json:"ref_type"`
	After      string `json:"after"`
	SHA        string `json:"sha"`
	Deleted    bool   `json:"deleted"`
	Repository struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	} `json:"repository"`
	Release struct {
		TagName         string `json:"tag_name"`
		TargetCommitish string `json:"target_commitish"`
	} `json:"release"`
}

type standardWebhookPayload struct {
	Event        string `json:"event"`
	Ref          string `json:"ref"`
	RefType      string `json:"refType"`
	RefName      string `json:"refName"`
	Commit       string `json:"commit"`
	After        string `json:"after"`
	RepositoryID string `json:"repositoryId"`
}

type parsedWebhook struct {
	eventID string
	commit  string
	at      time.Time
	status  string
	reason  string
}

func (s *Service) ReceiveWebhook(ctx context.Context, id, eventID, timestamp, signature string, body []byte) (domain.Event, error) {
	return s.ReceiveProviderWebhook(ctx, id, domain.WebhookHeaders{
		WebhookID:        eventID,
		WebhookTimestamp: timestamp,
		WebhookSignature: signature,
	}, body)
}

func (s *Service) ReceiveProviderWebhook(ctx context.Context, id string, headers domain.WebhookHeaders, body []byte) (domain.Event, error) {
	item, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.Event{}, err
	}
	if !item.Enabled || item.Type != "webhook" || item.Webhook == nil {
		return domain.Event{}, apperrors.ErrAccessDenied
	}
	provider := string(item.Webhook.Provider)
	if headers.Provider != "" && headers.Provider != provider {
		return domain.Event{}, apperrors.ErrUnauthorized
	}
	now := time.Now().UTC()
	executor, err := s.identity.CurrentExecutionPrincipal(ctx, "service_account:"+item.ServiceAccountID, item.ExecutionTokenID)
	if err != nil {
		// Verify signature first when unauthenticated callers send invalid payloads.
		if provider == "github" {
			_ = verifyHMACSHA256Hex("github", item.SigningSecret, headers.GitHubDelivery, headers.GitHubSignature, body, true)
		} else if provider == "gitea" {
			_ = verifyHMACSHA256Hex("gitea", item.SigningSecret, headers.GiteaDelivery, headers.GiteaSignature, body, false)
		} else {
			_, _ = verifyWebhook(item.SigningSecret, headers.WebhookID, headers.WebhookTimestamp, headers.WebhookSignature, body, now)
		}
		return domain.Event{}, err
	}

	var parsed parsedWebhook
	switch provider {
	case "gitlab_standard":
		parsed, err = s.handleGitLabStandardWebhook(ctx, item, executor, headers, body, now)
	case "github":
		parsed, err = s.handleGitHubWebhook(ctx, item, executor, headers, body, now)
	case "gitea":
		parsed, err = s.handleGiteaWebhook(ctx, item, executor, headers, body, now)
	case "standard_webhook":
		parsed, err = s.handleStandardWebhook(ctx, item, executor, headers, body, now)
	default:
		return domain.Event{}, apperrors.ErrUnauthorized
	}
	if err != nil {
		return domain.Event{}, err
	}
	sum := sha256.Sum256(body)
	status := parsed.status
	if status == "" {
		status = "queued"
	}
	event := domain.StoredEvent{
		Event: domain.Event{
			ID:              uuid.NewString(),
			TriggerID:       item.ID,
			TriggerRevision: item.Revision,
			EventID:         parsed.eventID,
			EventType:       "webhook",
			Status:          sohaapi.DeliveryTriggerEventStatus(status),
			Reason:          parsed.reason,
			ResolvedCommit:  parsed.commit,
			OccurredAt:      parsed.at,
			CreatedAt:       now,
			UpdatedAt:       now,
		},
		PayloadDigest: "sha256:" + hex.EncodeToString(sum[:]),
	}
	return s.repo.Enqueue(ctx, event)
}

func (s *Service) handleGitLabStandardWebhook(ctx context.Context, item domain.StoredTrigger, executor domainidentity.Principal, headers domain.WebhookHeaders, body []byte, now time.Time) (parsedWebhook, error) {
	at, err := verifyWebhook(item.SigningSecret, headers.WebhookID, headers.WebhookTimestamp, headers.WebhookSignature, body, now)
	if err != nil {
		return parsedWebhook{}, err
	}
	var payload gitLabPush
	if err := json.Unmarshal(body, &payload); err != nil || payload.Kind != "push" && payload.Kind != "tag_push" || !eventCommitPattern.MatchString(payload.After) || payload.Project.ID < 1 {
		return parsedWebhook{}, apperrors.ErrInvalidArgument
	}
	refPrefix := "refs/heads/"
	kind := "push"
	if item.Webhook.RefType == "tag" {
		refPrefix, kind = "refs/tags/", "tag_push"
	}
	if payload.Kind != kind || payload.Ref != refPrefix+item.Webhook.RefValue {
		return parsedWebhook{}, fmt.Errorf("%w: webhook repository ref does not match", apperrors.ErrInvalidArgument)
	}
	repository, err := s.repositories.GetRepository(ctx, executor, item.Webhook.RepositoryID)
	if err != nil {
		return parsedWebhook{}, err
	}
	if repository.Provider != "gitlab" || repository.ProviderRepositoryID != strconv.FormatInt(payload.Project.ID, 10) {
		return parsedWebhook{}, apperrors.ErrAccessDenied
	}
	result := parsedWebhook{eventID: headers.WebhookID, commit: payload.After, at: at, status: "queued"}
	if strings.Trim(payload.After, "0") == "" {
		result.status, result.reason = "skipped", "ref_deleted"
	}
	return result, nil
}

func (s *Service) handleGitHubWebhook(ctx context.Context, item domain.StoredTrigger, executor domainidentity.Principal, headers domain.WebhookHeaders, body []byte, now time.Time) (parsedWebhook, error) {
	if err := verifyHMACSHA256Hex("github", item.SigningSecret, headers.GitHubDelivery, headers.GitHubSignature, body, true); err != nil {
		return parsedWebhook{}, err
	}
	eventName := strings.ToLower(strings.TrimSpace(headers.GitHubEvent))
	var payload gitHubOrGiteaPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return parsedWebhook{}, apperrors.ErrInvalidArgument
	}
	repository, err := s.repositories.GetRepository(ctx, executor, item.Webhook.RepositoryID)
	if err != nil {
		return parsedWebhook{}, err
	}
	if repository.Provider != "github" || !repoMatchesPayload(repository, payload.Repository.ID, payload.Repository.FullName) {
		return parsedWebhook{}, apperrors.ErrAccessDenied
	}
	return s.parseGitEventPayload(ctx, item, repository, eventName, headers.GitHubDelivery, payload, now, true)
}

func (s *Service) handleGiteaWebhook(ctx context.Context, item domain.StoredTrigger, executor domainidentity.Principal, headers domain.WebhookHeaders, body []byte, now time.Time) (parsedWebhook, error) {
	if err := verifyHMACSHA256Hex("gitea", item.SigningSecret, headers.GiteaDelivery, headers.GiteaSignature, body, false); err != nil {
		return parsedWebhook{}, err
	}
	eventName := strings.ToLower(strings.TrimSpace(headers.GiteaEvent))
	var payload gitHubOrGiteaPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return parsedWebhook{}, apperrors.ErrInvalidArgument
	}
	repository, err := s.repositories.GetRepository(ctx, executor, item.Webhook.RepositoryID)
	if err != nil {
		return parsedWebhook{}, err
	}
	if repository.Provider != "gitea" || !repoMatchesPayload(repository, payload.Repository.ID, payload.Repository.FullName) {
		return parsedWebhook{}, apperrors.ErrAccessDenied
	}
	return s.parseGitEventPayload(ctx, item, repository, eventName, headers.GiteaDelivery, payload, now, false)
}

func (s *Service) parseGitEventPayload(ctx context.Context, item domain.StoredTrigger, repository domainapp.SourceRepository, eventName, eventID string, payload gitHubOrGiteaPayload, now time.Time, allowReleased bool) (parsedWebhook, error) {
	result := parsedWebhook{eventID: eventID, at: now, status: "queued"}
	refPrefix := "refs/heads/"
	if item.Webhook.RefType == "tag" {
		refPrefix = "refs/tags/"
	}
	switch eventName {
	case "push":
		if payload.Ref != refPrefix+item.Webhook.RefValue {
			return parsedWebhook{}, fmt.Errorf("%w: webhook repository ref does not match", apperrors.ErrInvalidArgument)
		}
		if payload.Deleted || strings.Trim(payload.After, "0") == "" {
			if payload.After != "" && !eventCommitPattern.MatchString(payload.After) {
				return parsedWebhook{}, apperrors.ErrInvalidArgument
			}
			result.commit, result.status, result.reason = payload.After, "skipped", "ref_deleted"
			return result, nil
		}
		if !eventCommitPattern.MatchString(payload.After) {
			return parsedWebhook{}, apperrors.ErrInvalidArgument
		}
		result.commit = payload.After
		return result, nil
	case "create":
		if payload.RefType != string(item.Webhook.RefType) || payload.Ref != item.Webhook.RefValue {
			return parsedWebhook{}, fmt.Errorf("%w: webhook repository ref does not match", apperrors.ErrInvalidArgument)
		}
		if eventCommitPattern.MatchString(payload.SHA) {
			result.commit = payload.SHA
			return result, nil
		}
		if s.git == nil {
			return parsedWebhook{}, apperrors.ErrClusterUnready
		}
		commit, err := s.git.ResolveDeliveryCommit(ctx, repository, string(item.Webhook.RefType), item.Webhook.RefValue)
		if err != nil || !eventCommitPattern.MatchString(commit) {
			return parsedWebhook{}, apperrors.ErrInvalidArgument
		}
		result.commit = commit
		return result, nil
	case "release":
		action := strings.ToLower(strings.TrimSpace(payload.Action))
		validAction := action == "published" || (allowReleased && action == "released")
		if item.Webhook.RefType != "tag" || !validAction || payload.Release.TagName != item.Webhook.RefValue {
			return parsedWebhook{}, fmt.Errorf("%w: webhook release does not match trigger", apperrors.ErrInvalidArgument)
		}
		if eventCommitPattern.MatchString(payload.Release.TargetCommitish) {
			result.commit = payload.Release.TargetCommitish
			return result, nil
		}
		if s.git == nil {
			return parsedWebhook{}, apperrors.ErrClusterUnready
		}
		commit, err := s.git.ResolveDeliveryCommit(ctx, repository, "tag", item.Webhook.RefValue)
		if err != nil || !eventCommitPattern.MatchString(commit) {
			return parsedWebhook{}, apperrors.ErrInvalidArgument
		}
		result.commit = commit
		return result, nil
	default:
		return parsedWebhook{}, apperrors.ErrInvalidArgument
	}
}

func (s *Service) handleStandardWebhook(ctx context.Context, item domain.StoredTrigger, executor domainidentity.Principal, headers domain.WebhookHeaders, body []byte, now time.Time) (parsedWebhook, error) {
	at, err := verifyWebhook(item.SigningSecret, headers.WebhookID, headers.WebhookTimestamp, headers.WebhookSignature, body, now)
	if err != nil {
		return parsedWebhook{}, err
	}
	var payload standardWebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return parsedWebhook{}, apperrors.ErrInvalidArgument
	}
	if payload.RepositoryID == "" {
		return parsedWebhook{}, apperrors.ErrInvalidArgument
	}
	repository, err := s.repositories.GetRepository(ctx, executor, item.Webhook.RepositoryID)
	if err != nil {
		return parsedWebhook{}, err
	}
	if !webhookMatchesRepositoryProvider("standard_webhook", repository.Provider) {
		return parsedWebhook{}, apperrors.ErrAccessDenied
	}
	if payload.RepositoryID != repository.ID && payload.RepositoryID != repository.ProviderRepositoryID {
		return parsedWebhook{}, apperrors.ErrAccessDenied
	}
	refPrefix := "refs/heads/"
	if item.Webhook.RefType == "tag" {
		refPrefix = "refs/tags/"
	}
	refMatched := (payload.RefType == string(item.Webhook.RefType) && payload.RefName == item.Webhook.RefValue) ||
		(payload.Ref != "" && payload.Ref == refPrefix+item.Webhook.RefValue)
	if !refMatched {
		return parsedWebhook{}, fmt.Errorf("%w: webhook repository ref does not match", apperrors.ErrInvalidArgument)
	}
	commit := payload.Commit
	if commit == "" {
		commit = payload.After
	}
	if !eventCommitPattern.MatchString(commit) {
		return parsedWebhook{}, apperrors.ErrInvalidArgument
	}
	result := parsedWebhook{eventID: headers.WebhookID, commit: commit, at: at, status: "queued"}
	if strings.Trim(commit, "0") == "" {
		result.status, result.reason = "skipped", "ref_deleted"
	}
	return result, nil
}

func repoMatchesPayload(repository domainapp.SourceRepository, id int64, fullName string) bool {
	if id > 0 && repository.ProviderRepositoryID == strconv.FormatInt(id, 10) {
		return true
	}
	if fullName != "" && strings.EqualFold(repository.ProviderRepositoryID, fullName) {
		return true
	}
	return false
}
