package resource

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	cr "github.com/opensoha/soha/contracts/resource"
	da "github.com/opensoha/soha/internal/domain/access"
	dc "github.com/opensoha/soha/internal/domain/cluster"
	di "github.com/opensoha/soha/internal/domain/identity"
	dr "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"golang.org/x/sync/errgroup"
)

const (
	tlsMaxTargets          = 200
	tlsMaxSourcesPerTarget = 64
	tlsMaxNamespaces       = 32
)

var tlsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

func validTLSNamespace(value string) bool { return len(value) <= 63 && tlsLabel.MatchString(value) }
func validTLSName(value string) bool {
	if len(value) > 253 {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if !tlsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

type TLSCertificateQuery struct {
	ClusterID, Namespace, SourceKind, SourceName, State, Cursor string
	WindowDays, Limit                                           int
}

func (q TLSCertificateQuery) validate() error {
	scope, err := parseNamespaceScope(q.Namespace)
	if err != nil {
		return fmt.Errorf("%w: invalid TLS certificate scope, state, window or page", apperrors.ErrInvalidArgument)
	}
	for _, ns := range scope.items {
		if !validTLSNamespace(ns) {
			return fmt.Errorf("%w: invalid TLS certificate scope, state, window or page", apperrors.ErrInvalidArgument)
		}
	}
	if (q.SourceKind != "" && q.SourceKind != "Ingress" && q.SourceKind != "Gateway") ||
		(q.SourceName != "" && (q.SourceKind == "" || len(scope.items) != 1 || !validTLSName(q.SourceName))) ||
		!slices.Contains([]string{"", "failed", "expiring", "unknown", "healthy", "issuing", "issued"}, q.State) ||
		(q.WindowDays != 7 && q.WindowDays != 30) || q.Limit < 1 || q.Limit > 100 || len(q.Cursor) > 1024 {
		return fmt.Errorf("%w: invalid TLS certificate scope, state, window or page", apperrors.ErrInvalidArgument)
	}
	return nil
}

type TLSCertificateSource struct {
	Kind               string   `json:"kind"`
	Namespace          string   `json:"namespace"`
	Name               string   `json:"name"`
	Listener           string   `json:"listener,omitempty"`
	Hosts              []string `json:"hosts,omitempty"`
	ReferenceGrant     string   `json:"referenceGrant"`
	ReferenceGrantName string   `json:"referenceGrantName,omitempty"`
}

type TLSCertificateItem struct {
	Namespace      string                    `json:"namespace"`
	SecretName     string                    `json:"secretName"`
	Sources        []TLSCertificateSource    `json:"sources"`
	SecretReadable bool                      `json:"secretReadable"`
	SecretType     string                    `json:"secretType,omitempty"`
	Certificate    *dr.SecretCertificateView `json:"certificate,omitempty"`
	Manager        *cr.TLSCertificateManager `json:"manager,omitempty"`
	ManagerStatus  string                    `json:"managerStatus,omitempty"`
	State          string                    `json:"state"`
	CanRetry       bool                      `json:"canRetry"`
}

type TLSCertificatePage struct {
	Items                []TLSCertificateItem `json:"items"`
	Total                int                  `json:"total"`
	TotalReferences      int                  `json:"totalReferences"`
	Failed               int                  `json:"failed"`
	Expiring30           int                  `json:"expiring30"`
	Expiring7            int                  `json:"expiring7"`
	CertificateLifecycle bool                 `json:"certificateLifecycle"`
	DegradedReason       string               `json:"degradedReason,omitempty"`
	ObservedAt           time.Time            `json:"observedAt"`
	Partial              bool                 `json:"partial"`
	NextCursor           string               `json:"nextCursor,omitempty"`
}

type tlsLifecycleAgent interface {
	TLSLifecycleCapabilities(context.Context) (bool, bool, error)
	ListTLSCertificateManagers(context.Context, string) (cr.TLSCertificateManagerList, error)
	RetryTLSCertificate(context.Context, cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error)
}

type tlsLifecycleDirect interface {
	ListTLSCertificateManagers(context.Context, string, string) (cr.TLSCertificateManagerList, error)
	RetryTLSCertificate(context.Context, string, cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error)
}

type tlsLifecycleAccess struct {
	available bool
	retry     bool
	managers  func(context.Context, string) (cr.TLSCertificateManagerList, error)
	request   func(context.Context, cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error)
}

func (n *Network) tlsLifecycle(ctx context.Context, c dc.Connection) (tlsLifecycleAccess, error) {
	if c.Summary.ConnectionMode == dc.ConnectionModeAgent {
		agent, err := n.networkAgentClient(c)
		if err != nil {
			return tlsLifecycleAccess{}, err
		}
		capable, ok := agent.(tlsLifecycleAgent)
		if !ok {
			return tlsLifecycleAccess{}, nil
		}
		supported, retry, err := capable.TLSLifecycleCapabilities(ctx)
		return tlsLifecycleAccess{supported, retry, capable.ListTLSCertificateManagers, capable.RetryTLSCertificate}, err
	}
	direct, ok := n.directConfig.(tlsLifecycleDirect)
	if !ok {
		return tlsLifecycleAccess{}, nil
	}
	nsManagers := func(ctx context.Context, namespace string) (cr.TLSCertificateManagerList, error) {
		return direct.ListTLSCertificateManagers(ctx, c.Summary.ID, namespace)
	}
	request := func(ctx context.Context, req cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error) {
		return direct.RetryTLSCertificate(ctx, c.Summary.ID, req)
	}
	return tlsLifecycleAccess{true, true, nsManagers, request}, nil
}

func (n *Network) ListTLSCertificates(ctx context.Context, principal di.Principal, query TLSCertificateQuery) (TLSCertificatePage, error) {
	page := TLSCertificatePage{Items: []TLSCertificateItem{}, ObservedAt: time.Now().UTC()}
	if err := query.validate(); err != nil {
		return page, err
	}
	cursor, err := query.decodeCursor(principal.UserID)
	if err != nil {
		return page, err
	}
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	connection, err := n.loadConnection(ctx, query.ClusterID)
	if err != nil {
		return page, err
	}
	refs, partial, err := n.readTLSSources(ctx, principal, connection, query)
	if err != nil {
		return page, err
	}
	if err := ctx.Err(); err != nil {
		return page, apperrors.ErrClusterUnready
	}
	page.Partial = partial
	access := n.applyTLSPageLifecycle(ctx, connection, &page)
	targets, items, grantNeeded := n.buildTLSItems(ctx, principal, query.ClusterID, refs)
	grants := n.tlsReferenceGrants(ctx, principal, query.ClusterID, grantNeeded)
	allowed, managerNeeded := resolveTLSReferenceGrants(items, targets, grants)
	managers := tlsReadManagers(ctx, access, managerNeeded)
	applyTLSManagerResults(&page, access, managerNeeded, managers)
	readErr := n.readTLSItems(ctx, principal, connection, access, managers, targets, items, allowed)
	page.Partial = readErr != nil || ctx.Err() != nil || len(grantNeeded) > tlsMaxNamespaces || len(managerNeeded) > tlsMaxNamespaces || page.Partial
	query.fillPage(&page, items, cursor, principal.UserID)
	return page, nil
}

func (n *Network) applyTLSPageLifecycle(ctx context.Context, connection dc.Connection, page *TLSCertificatePage) tlsLifecycleAccess {
	access, err := n.tlsLifecycle(ctx, connection)
	if err != nil {
		page.Partial = true
	}
	page.CertificateLifecycle = access.available
	if !access.available {
		page.DegradedReason = "cert_manager_unavailable"
		if connection.Summary.ConnectionMode == dc.ConnectionModeAgent && err == nil {
			page.DegradedReason = "agent_unsupported"
		}
	}
	return access
}

func (n *Network) buildTLSItems(ctx context.Context, principal di.Principal, cluster string, refs map[tlsTarget][]TLSCertificateSource) ([]tlsTarget, []TLSCertificateItem, map[string]bool) {
	targets := make([]tlsTarget, 0, len(refs))
	for target := range refs {
		targets = append(targets, target)
	}
	slices.SortFunc(targets, func(a, b tlsTarget) int { return strings.Compare(a.key(), b.key()) })
	items := make([]TLSCertificateItem, len(targets))
	grantNeeded := map[string]bool{}
	for i, target := range targets {
		sources := refs[target]
		slices.SortFunc(sources, compareTLSSources)
		items[i] = TLSCertificateItem{Namespace: target.Namespace, SecretName: target.Name, Sources: sources, State: "unknown"}
		if !n.tlsAuthorized(ctx, principal, cluster, target.Namespace, "Secret", target.Name, da.ActionView) {
			continue
		}
		items[i].SecretReadable = true
		for _, source := range sources {
			if source.Namespace != target.Namespace {
				grantNeeded[target.Namespace] = true
			}
		}
	}
	return targets, items, grantNeeded
}

func resolveTLSReferenceGrants(items []TLSCertificateItem, targets []tlsTarget, grants map[string]tlsGrantGroup) ([]bool, map[string]bool) {
	managerNeeded := map[string]bool{}
	allowed := make([]bool, len(targets))
	for i, item := range items {
		if !item.SecretReadable {
			continue
		}
		for j, source := range item.Sources {
			if source.ReferenceGrant == "same_namespace" {
				allowed[i] = true
				continue
			}
			group := grants[item.Namespace]
			if group.complete {
				item.Sources[j].ReferenceGrant = "denied"
			}
			for _, grant := range group.items {
				if tlsGrantMatches(grant, source, targets[i]) {
					item.Sources[j].ReferenceGrant, item.Sources[j].ReferenceGrantName = "allowed", grant.Name
					allowed[i] = true
					break
				}
			}
		}
		items[i].SecretReadable = allowed[i]
		if allowed[i] {
			managerNeeded[item.Namespace] = true
		}
	}
	return allowed, managerNeeded
}

func applyTLSManagerResults(page *TLSCertificatePage, access tlsLifecycleAccess, managerNeeded map[string]bool, managers map[string]cr.TLSCertificateManagerList) {
	var availableManagers bool
	for _, result := range managers {
		availableManagers = availableManagers || result.Available
		page.Partial = page.Partial || result.Partial
	}
	if access.available && len(managerNeeded) > 0 && !availableManagers {
		page.CertificateLifecycle, page.DegradedReason = false, "cert_manager_unavailable"
	}
}

func (n *Network) readTLSItems(ctx context.Context, principal di.Principal, connection dc.Connection, access tlsLifecycleAccess, managers map[string]cr.TLSCertificateManagerList, targets []tlsTarget, items []TLSCertificateItem, allowed []bool) error {
	var reads errgroup.Group
	reads.SetLimit(8)
	for i, target := range targets {
		if !allowed[i] {
			continue
		}
		reads.Go(func() error {
			return n.readTLSItem(ctx, principal, connection, access, managers[target.Namespace], target, &items[i])
		})
	}
	return reads.Wait()
}

func (n *Network) readTLSItem(ctx context.Context, p di.Principal, c dc.Connection, access tlsLifecycleAccess, managers cr.TLSCertificateManagerList, target tlsTarget, item *TLSCertificateItem) error {
	summary, _, err := routeModeValue(c, n.configurationAgentClient, func() (DirectConfiguration, error) {
		return requireDirect(n.directConfig, n.directConfig != nil, "configuration reader")
	}, func(a ConfigurationAgent) (dr.SecretCertificateView, error) {
		return a.GetSecretCertificate(ctx, target.Namespace, target.Name)
	}, func(d DirectConfiguration) (dr.SecretCertificateView, error) {
		return d.GetSecretCertificate(ctx, c.Summary.ID, target.Namespace, target.Name)
	})
	if err == nil && summary.Name == target.Name && summary.Namespace == target.Namespace {
		item.Certificate, item.SecretType = &summary, summary.SecretType
		if item.SecretType == "" && slices.Contains([]string{"available", "missing", "invalid"}, summary.Status) {
			item.SecretType = "kubernetes.io/tls"
		}
		_ = n.recordAudit(ctx, p, c.Summary.ID, target.Namespace, "Secret", target.Name, "view", "success", "viewed public certificate metadata")
	} else if err == nil {
		err = apperrors.ErrClusterUnready
	}
	item.Manager, item.ManagerStatus = tlsBinding(managers, target)
	if item.Manager != nil && !n.tlsCertificateViewAllowed(ctx, p, c.Summary.ID, target, item.Manager.Name) {
		item.Manager, item.ManagerStatus, item.CanRetry = nil, "unavailable", false
	}
	item.State = tlsCertificateState(*item)
	if access.retry && item.Manager != nil && cr.RetryableTLSCertificate(*item.Manager) {
		item.CanRetry = n.tlsAuthorized(ctx, p, c.Summary.ID, target.Namespace, "Certificate", item.Manager.Name, da.ActionRetry)
	}
	return err
}

func (n *Network) tlsCertificateViewAllowed(ctx context.Context, p di.Principal, cluster string, target tlsTarget, name string) bool {
	ctx = context.WithValue(ctx, graphNamespacePolicyKey{}, true)
	ctx = graphResourceName(ctx, name)
	_, decision, err := n.decideWithPermission(ctx, p, cluster, target.Namespace, "extensions", "Certificate", da.ActionView,
		resourcePermissionKey("configuration", "Secret", da.ActionView))
	return err == nil && graphNamedReferenceScopeAllowed(target.Namespace, decision)
}

func tlsBinding(managers cr.TLSCertificateManagerList, target tlsTarget) (*cr.TLSCertificateManager, string) {
	if !managers.Available || managers.Partial {
		return nil, "unavailable"
	}
	var manager *cr.TLSCertificateManager
	for _, binding := range managers.Items {
		if binding.SecretName != target.Name || binding.Manager.Namespace != target.Namespace {
			continue
		}
		if manager != nil {
			return nil, "ambiguous"
		}
		if !validTLSName(binding.Manager.Name) || binding.Manager.UID == "" || binding.Manager.ResourceVersion == "" {
			return nil, "unavailable"
		}
		manager = &binding.Manager
	}
	if manager == nil {
		return nil, "unmanaged"
	}
	return manager, "managed"
}

func tlsCertificateState(item TLSCertificateItem) string {
	if item.Manager != nil {
		switch {
		case item.Manager.Issuing == "True":
			return "issuing"
		case cr.TLSCertificateFailed(*item.Manager):
			return "failed"
		}
	}
	if item.Certificate == nil || item.Certificate.Status != "available" {
		return "unknown"
	}
	switch {
	case item.ManagerStatus == "unmanaged":
		return "healthy"
	case item.Manager != nil && item.Manager.Ready == "True":
		return "issued"
	default:
		return "unknown"
	}
}

func tlsReadManagers(ctx context.Context, access tlsLifecycleAccess, needed map[string]bool) map[string]cr.TLSCertificateManagerList {
	out := map[string]cr.TLSCertificateManagerList{}
	if !access.available {
		return out
	}
	var reads errgroup.Group
	reads.SetLimit(8)
	names := tlsNamespaces(needed)
	results := make([]cr.TLSCertificateManagerList, len(names))
	for i, namespace := range names {
		reads.Go(func() error {
			var err error
			results[i], err = access.managers(ctx, namespace)
			if err != nil {
				results[i].Partial = true
			}
			return nil
		})
	}
	_ = reads.Wait()
	for i, namespace := range names {
		out[namespace] = results[i]
	}
	return out
}

type tlsGrantGroup struct {
	items    []dr.ReferenceGrantDetailView
	complete bool
}

func (n *Network) tlsReferenceGrants(ctx context.Context, principal di.Principal, cluster string, needed map[string]bool) map[string]tlsGrantGroup {
	out := map[string]tlsGrantGroup{}
	const tlsMaxGrantDetails = 100
	detailCalls := 0
	ctx = graphResourceName(context.WithValue(ctx, graphNamespacePolicyKey{}, true), "")
	namespaces := tlsNamespaces(needed)
	if len(namespaces) > tlsMaxNamespaces {
		namespaces = namespaces[:tlsMaxNamespaces]
	}
	for _, namespace := range namespaces {
		if !n.tlsAuthorized(ctx, principal, cluster, namespace, "ReferenceGrant", "", da.ActionList) {
			out[namespace] = tlsGrantGroup{complete: false}
			continue
		}
		items, err := n.ListReferenceGrants(ctx, principal, cluster, namespace)
		result := tlsGrantGroup{complete: err == nil && len(items) <= 50}
		for _, item := range items[:min(len(items), 50)] {
			if detailCalls >= tlsMaxGrantDetails {
				result.complete = false
				break
			}
			if item.Namespace != namespace || !n.tlsAuthorized(ctx, principal, cluster, namespace, "ReferenceGrant", item.Name, da.ActionView) {
				result.complete = false
				continue
			}
			detailCalls++
			detail, err := n.GetReferenceGrantDetail(graphResourceName(ctx, item.Name), principal, cluster, namespace, item.Name)
			if err != nil || detail.Namespace != namespace || detail.Name != item.Name {
				result.complete = false
				continue
			}
			result.items = append(result.items, detail)
		}
		out[namespace] = result
	}
	return out
}

func tlsNamespaces(needed map[string]bool) []string {
	names := make([]string, 0, len(needed))
	for name := range needed {
		names = append(names, name)
	}
	slices.Sort(names)
	return names[:min(len(names), tlsMaxNamespaces)]
}

func (target tlsTarget) key() string { return target.Namespace + "/" + target.Name }

func (q TLSCertificateQuery) cursorScope(user string) [32]byte {
	q.Cursor, q.Limit = "", 0
	data, _ := json.Marshal(q)
	return sha256.Sum256(append(data, []byte(user)...))
}

func (q TLSCertificateQuery) decodeCursor(user string) (string, error) {
	if q.Cursor == "" {
		return "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(q.Cursor)
	scope := q.cursorScope(user)
	if err == nil && len(raw) > len(scope) && string(raw[:len(scope)]) == string(scope[:]) {
		key := string(raw[len(scope):])
		namespace, name, found := strings.Cut(key, "/")
		if found && validTLSNamespace(namespace) && validTLSName(name) {
			return key, nil
		}
	}
	return "", fmt.Errorf("%w: invalid TLS certificate cursor", apperrors.ErrInvalidArgument)
}

func (q TLSCertificateQuery) fillPage(page *TLSCertificatePage, items []TLSCertificateItem, cursor, user string) {
	var last string
	for _, item := range items {
		var expires time.Time
		if item.Certificate != nil && item.Certificate.Status == "available" {
			expires, _ = time.Parse(time.RFC3339, item.Certificate.NotAfter)
		}
		expiring := func(days int) bool { return !expires.IsZero() && !expires.After(page.ObservedAt.AddDate(0, 0, days)) }
		matches := q.State == "" || q.State == item.State
		switch q.State {
		case "expiring":
			matches = expiring(q.WindowDays)
		case "healthy":
			matches = (item.State == "healthy" || item.State == "issued") && !expiring(q.WindowDays)
		}
		if !matches {
			continue
		}
		page.Total++
		page.TotalReferences += len(item.Sources)
		if item.State == "failed" {
			page.Failed++
		}
		if expiring(30) {
			page.Expiring30++
		}
		if expiring(7) {
			page.Expiring7++
		}
		key := (tlsTarget{item.Namespace, item.SecretName}).key()
		if key <= cursor {
			continue
		}
		if len(page.Items) == q.Limit {
			scope := q.cursorScope(user)
			page.NextCursor = base64.RawURLEncoding.EncodeToString(append(scope[:], []byte(last)...))
			continue
		}
		page.Items = append(page.Items, item)
		last = key
	}
}

func (n *Network) RetryTLSCertificate(ctx context.Context, principal di.Principal, cluster string, req cr.TLSCertificateRetryRequest) (result cr.TLSCertificateRetryResult, err error) {
	auditResult := "rejected"
	summary := "TLS certificate retry rejected"
	defer func() {
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if validTLSName(req.SecretName) && req.Validate() == nil {
			summary += fmt.Sprintf(" (UID %s, Secret %s)", req.UID, req.SecretName)
		}
		_ = n.recordAudit(auditCtx, principal, cluster, req.Namespace, "Certificate", req.Name, cr.TLSCertificateRetryAction, auditResult, summary)
		if n.operations != nil {
			_ = n.operations.Record(auditCtx, operationentry.New(auditCtx, principal, cr.TLSCertificateRetryAction,
				map[string]any{"module": "platform", "clusterId": cluster, "namespace": req.Namespace, "resourceKind": "Certificate", "targetId": req.Name},
				auditResult, summary, nil))
		}
	}()
	if !tlsRetryRequestValid(req) {
		return result, fmt.Errorf("%w: valid Certificate identity and Secret name are required", apperrors.ErrInvalidArgument)
	}
	connection, err := n.loadConnection(ctx, cluster)
	if err != nil {
		return result, err
	}
	if !n.authorizeTLSCertificateRetry(ctx, principal, cluster, req) {
		return result, apperrors.ErrAccessDenied
	}
	access, err := n.tlsLifecycle(ctx, connection)
	if err != nil {
		auditResult, summary = "failed", "TLS lifecycle capability could not be loaded"
		return result, apperrors.ErrClusterUnready
	}
	if !access.available {
		return result, fmt.Errorf("%w: TLS lifecycle capability unavailable", apperrors.ErrUnsupportedOperation)
	}
	if !access.retry {
		return result, apperrors.ErrAccessDenied
	}
	managers, err := access.managers(ctx, req.Namespace)
	if err != nil {
		auditResult, summary = "failed", "TLS Certificate identity could not be loaded"
		return result, apperrors.ErrClusterUnready
	}
	if !managers.Available {
		return result, fmt.Errorf("%w: cert-manager Certificate API unavailable", apperrors.ErrUnsupportedOperation)
	}
	manager, _ := tlsBinding(managers, tlsTarget{req.Namespace, req.SecretName})
	if !tlsRetryManagerMatches(manager, req) {
		auditResult, summary = "conflict", "TLS Certificate changed; refresh before retrying"
		return result, apperrors.ErrConflict
	}
	result, err = access.request(ctx, req)
	if err != nil {
		auditResult, summary = tlsRetryFailure(err)
		return result, err
	}
	auditResult, summary = result.Outcome, "TLS certificate retry "+result.Outcome
	return result, nil
}

func tlsRetryRequestValid(req cr.TLSCertificateRetryRequest) bool {
	return validTLSNamespace(req.Namespace) && validTLSName(req.Name) && validTLSName(req.SecretName) && req.Validate() == nil
}

func (n *Network) authorizeTLSCertificateRetry(ctx context.Context, principal di.Principal, cluster string, req cr.TLSCertificateRetryRequest) bool {
	return n.tlsAuthorized(ctx, principal, cluster, req.Namespace, "Certificate", req.Name, da.ActionRetry) &&
		n.tlsAuthorized(ctx, principal, cluster, req.Namespace, "Secret", req.SecretName, da.ActionView)
}

func tlsRetryManagerMatches(manager *cr.TLSCertificateManager, req cr.TLSCertificateRetryRequest) bool {
	return manager != nil && manager.Name == req.Name && manager.UID == req.UID && manager.ResourceVersion == req.ResourceVersion
}

func tlsRetryFailure(err error) (string, string) {
	if errors.Is(err, apperrors.ErrConflict) {
		return "conflict", "TLS Certificate changed; refresh before retrying"
	}
	if errors.Is(err, apperrors.ErrAccessDenied) || errors.Is(err, apperrors.ErrUnauthorized) {
		return "rejected", "TLS certificate retry rejected"
	}
	return "failed", "TLS certificate retry failed"
}
