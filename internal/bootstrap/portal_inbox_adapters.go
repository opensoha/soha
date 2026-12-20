package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	portalinboxhandler "github.com/opensoha/soha/internal/api/handlers/portalinbox"
	apiroutes "github.com/opensoha/soha/internal/api/routes"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appaigateway "github.com/opensoha/soha/internal/application/aigateway"
	appapphosting "github.com/opensoha/soha/internal/application/apphosting"
	appasset "github.com/opensoha/soha/internal/application/asset"
	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	appnetworkaccess "github.com/opensoha/soha/internal/application/networkaccess"
	appinbox "github.com/opensoha/soha/internal/application/portalinbox"
	appworkflow "github.com/opensoha/soha/internal/application/workflow"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	identity "github.com/opensoha/soha/internal/domain/identity"
	domainnetworkaccess "github.com/opensoha/soha/internal/domain/networkaccess"
	inbox "github.com/opensoha/soha/internal/domain/portalinbox"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const portalInboxSourceLimit = 200

func wirePortalInbox(deps *apiroutes.Dependencies, modules cfgpkg.ModulesConfig, repos *repositories, core *coreServices, delivery *deliveryServices, gateway *gatewayServices, heya *portalHeyaSource, assetSource *appasset.Service) {
	opts := []appinbox.Option{
		appinbox.WithDeliverySource(portalDeliverySource{delivery.workflowService, repos.workflowRepository, delivery.deliveryService, repos.deliveryRepository}),
		appinbox.WithAppHostingSource(portalAppHostingSource{core.appHostingService, core.permissionResolver}),
		appinbox.WithNetworkAccessSource(portalNetworkSource{core.networkEndpointResponseService}),
		appinbox.WithAIGatewaySource(portalGatewaySource{gateway.aiGatewayService}),
		appinbox.WithModuleEnabledChecker(portalInboxModules(modules)),
		appinbox.WithAuditRecorder(core.auditService),
	}
	if assetSource != nil {
		opts = append(opts, appinbox.WithAssetSource(assetSource))
	}
	if heya != nil {
		opts = append(opts, appinbox.WithHeyaSource(heya), appinbox.WithHeyaDecisionItems(heya.listDecisionItems))
	}
	inboxService := appinbox.New(core.permissionResolver, opts...)
	if gateway != nil && gateway.aiGatewayService != nil {
		if provider, err := appaigateway.NewPortalInboxCapabilityProvider(inboxService); err == nil {
			_ = gateway.aiGatewayService.AddCapabilityProviders(provider)
		}
	}
	deps.PortalInbox = portalinboxhandler.New(inboxService)
}

func portalInboxModules(modules cfgpkg.ModulesConfig) appinbox.ModuleEnabledChecker {
	return func(key string) (bool, string) {
		switch key {
		case appinbox.ModuleKeyDelivery:
			return modules.Delivery.Enabled, ""
		case appinbox.ModuleKeyAppHosting:
			return true, "" // App hosting routes have no module toggle.
		case appinbox.ModuleKeyNetworkAccess:
			return modules.Security.Enabled, ""
		case appinbox.ModuleKeyHeya:
			return modules.AI.Enabled, ""
		case appinbox.ModuleKeyAIGateway:
			return modules.AIGateway.Enabled, ""
		case appinbox.ModuleKeyAsset:
			return modules.Asset.Enabled || modules.CMDB.Enabled, ""
		default:
			return false, ""
		}
	}
}

type portalDeliverySource struct {
	workflows  *appworkflow.Service
	runReader  appworkflow.PendingRunApprovalReader
	plans      *appdelivery.Service
	planReader appdelivery.PendingPlanApprovalReader
}

func (s portalDeliverySource) ListDeliveryItems(ctx context.Context, principal identity.Principal) ([]inbox.Item, error) {
	runs, err := s.workflows.ListPendingRunApprovals(ctx, principal, s.runReader, portalInboxSourceLimit)
	if err != nil {
		return nil, err
	}
	items := make([]inbox.Item, 0, len(runs))
	for _, run := range runs {
		created, _ := time.Parse(time.RFC3339Nano, run.CreatedAt)
		items = append(items, inbox.Item{
			SubKind: inbox.SubKindDeliveryWorkflow, SourceID: run.ID, Title: run.WorkflowName, CreatedAt: created,
			ResourceName: run.DeploymentName, EnvironmentOrScope: run.Namespace, CanApprove: true, CanReject: true,
			TargetPath: "/workflows/" + url.PathEscape(run.ID),
		})
	}
	plans, err := s.plans.ListPendingPlanApprovals(ctx, principal, s.planReader, portalInboxSourceLimit)
	if err != nil {
		return nil, err
	}
	for _, plan := range plans {
		items = append(items, inbox.Item{
			SubKind: inbox.SubKindDeliveryPlan, SourceID: plan.ID, Title: plan.ApplicationName, Summary: plan.TargetSummary,
			ResourceName: plan.ApplicationName, EnvironmentOrScope: plan.EnvironmentKey, RequesterUserID: plan.CreatedBy,
			RiskLevel: inbox.RiskLevel(plan.RiskLevel), CreatedAt: plan.CreatedAt,
			CanApprove: plan.CreatedBy != principal.UserID, CanReject: plan.CreatedBy != principal.UserID,
			TargetPath: "/applications/" + url.PathEscape(plan.ApplicationID),
		})
	}
	return items, nil
}

func (s portalDeliverySource) DecideDelivery(ctx context.Context, principal identity.Principal, kind, id string, input inbox.DecisionInput) (inbox.DecisionResult, error) {
	switch kind {
	case inbox.SubKindDeliveryWorkflow:
		if input.Decision == inbox.DecisionApprove {
			_, err := s.workflows.Approve(ctx, principal, id, input.Reason)
			return inbox.DecisionResult{}, err
		}
		_, err := s.workflows.Reject(ctx, principal, id, input.Reason)
		return inbox.DecisionResult{}, err
	case inbox.SubKindDeliveryPlan:
		_, err := s.plans.DecideDeliveryPlanApproval(ctx, principal, id, domaindelivery.DeliveryPlanApprovalInput{Action: string(input.Decision), Comment: input.Reason})
		return inbox.DecisionResult{}, err
	default:
		return inbox.DecisionResult{}, apperrors.ErrInvalidArgument
	}
}

type portalAppHostingSource struct {
	service     *appapphosting.Service
	permissions *appaccess.PermissionResolver
}

func (s portalAppHostingSource) ListAppHostingItems(ctx context.Context, principal identity.Principal) ([]inbox.Item, error) {
	params := sohaapi.ListHostedAppVisibilityApprovalsParams{
		Scope: sohaapi.HostedAppApprovalListScopeAll, Status: sohaapi.HostedAppVisibilityApprovalStatusPending, Limit: portalInboxSourceLimit,
	}
	page, err := s.service.ListVisibilityApprovals(ctx, principal, params)
	if errors.Is(err, apperrors.ErrAccessDenied) {
		params.Scope = sohaapi.HostedAppApprovalListScopeMine
		mine, mineErr := s.service.ListVisibilityApprovals(ctx, principal, params)
		if mineErr != nil {
			return nil, mineErr
		}
		// Retain the admin denial for decision lookup and include the caller's own submissions.
		return visibilityInboxItems(mine.Items, principal, false), err
	}
	if err != nil {
		return nil, err
	}
	canManage := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermAppHostingAdminManage) == nil
	return visibilityInboxItems(page.Items, principal, canManage), nil
}

func visibilityInboxItems(approvals []sohaapi.HostedAppVisibilityApproval, principal identity.Principal, canManage bool) []inbox.Item {
	items := make([]inbox.Item, 0, len(approvals))
	for _, row := range approvals {
		canDecide := canManage && row.RequesterUserID != principal.UserID
		item := inbox.Item{
			SubKind: inbox.SubKindAppHostingVisibility, SourceID: row.ID, Title: row.AppName, Summary: row.Reason,
			ResourceName: row.AppName, EnvironmentOrScope: string(row.RequestedVisibility.Mode),
			RequesterUserID: row.RequesterUserID, CreatedAt: row.CreatedAt, CanApprove: canDecide, CanReject: canDecide,
			RequiresReasonOnReject: true,
		}
		if row.RequesterProfile != nil {
			item.RequesterName = row.RequesterProfile.DisplayName
			item.RequesterDepartment = strings.Join(row.RequesterProfile.TeamNames, ", ")
		}
		items = append(items, item)
	}
	return items
}

func (s portalAppHostingSource) DecideAppHosting(ctx context.Context, principal identity.Principal, _ string, id string, input inbox.DecisionInput) (inbox.DecisionResult, error) {
	if input.Decision == inbox.DecisionApprove {
		_, err := s.service.ApproveVisibilityApproval(ctx, principal, id, input.Reason)
		return inbox.DecisionResult{}, err
	}
	_, err := s.service.RejectVisibilityApproval(ctx, principal, id, input.Reason)
	return inbox.DecisionResult{}, err
}

type portalNetworkSource struct {
	service *appnetworkaccess.EndpointResponseService
}

func (s portalNetworkSource) ListNetworkAccessItems(ctx context.Context, principal identity.Principal) ([]inbox.Item, error) {
	events, err := s.service.Events(ctx, principal, domainnetworkaccess.EndpointResponseFilter{Limit: portalInboxSourceLimit})
	if err != nil {
		return nil, err
	}
	items := make([]inbox.Item, 0, len(events))
	for _, event := range events {
		switch event.Status {
		case sohaapi.NetworkEndpointResponseEventStatusRestricted, sohaapi.NetworkEndpointResponseEventStatusDisconnected, sohaapi.NetworkEndpointResponseEventStatusRecovering:
		default:
			continue
		}
		if !s.service.CanRestoreEvent(ctx, principal, event) {
			continue
		}
		items = append(items, inbox.Item{
			SubKind: inbox.SubKindNetworkAdmission, SourceID: versionedInboxID(event.ID, int64(event.Revision)),
			Title: "恢复端点网络访问", Summary: event.ReasonCode, ResourceName: event.DeviceID, EnvironmentOrScope: event.SiteID,
			CreatedAt: event.TriggeredAt, Priority: inbox.PriorityHigh, CanApprove: true,
		})
	}
	return items, nil
}

func (s portalNetworkSource) DecideNetworkAccess(ctx context.Context, principal identity.Principal, _ string, sourceID string, input inbox.DecisionInput) (inbox.DecisionResult, error) {
	id, revision, err := parseVersionedInboxID(sourceID)
	if err != nil {
		return inbox.DecisionResult{}, err
	}
	if input.Decision != inbox.DecisionApprove {
		return inbox.DecisionResult{}, apperrors.ErrUnsupportedOperation
	}
	_, err = s.service.Restore(ctx, principal, id, sohaapi.NetworkEndpointResponseRestoreInput{ExpectedRevision: int(revision), Reason: input.Reason})
	return inbox.DecisionResult{}, err
}

func versionedInboxID(id string, version int64) string {
	return id + ":" + strconv.FormatInt(version, 10)
}

func parseVersionedInboxID(id string) (string, int64, error) {
	i := strings.LastIndexByte(id, ':')
	if i <= 0 {
		return "", 0, apperrors.ErrInvalidArgument
	}
	version, err := strconv.ParseInt(id[i+1:], 10, 64)
	if err != nil || version < 1 {
		return "", 0, apperrors.ErrInvalidArgument
	}
	return id[:i], version, nil
}

type portalGatewaySource struct {
	service *appaigateway.Service
}

func (s portalGatewaySource) ListAIGatewayItems(ctx context.Context, principal identity.Principal) ([]inbox.Item, error) {
	requests, err := s.service.ListApprovalRequests(ctx, principal, domainaigateway.ApprovalRequestFilter{Status: "pending", Limit: portalInboxSourceLimit})
	if err != nil {
		return nil, err
	}
	items := make([]inbox.Item, 0, len(requests))
	for _, row := range requests {
		approve, reject := s.service.ApprovalDecisionAvailability(ctx, principal, row)
		requester := ""
		if row.ActorType == "user" {
			requester = row.ActorID
		}
		items = append(items, inbox.Item{
			SubKind: inbox.SubKindAIGatewayApproval, SourceID: row.ID, Title: row.ToolName, Summary: row.Summary,
			ResourceName: row.ToolName, EnvironmentOrScope: gatewayInboxScope(row), RequesterUserID: requester, RequesterName: row.ActorName,
			CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, RiskLevel: gatewayInboxRisk(row.RiskLevel),
			CanApprove: approve && requester != principal.UserID, CanReject: reject && requester != principal.UserID, TargetPath: "/ai-gateway/governance",
		})
	}
	return items, nil
}

func gatewayInboxScope(row domainaigateway.ApprovalRequest) string {
	parts := make([]string, 0, 3)
	scopeStr := func(keys ...string) string {
		for _, key := range keys {
			if raw, ok := row.ResourceScope[key]; ok {
				if value := strings.TrimSpace(fmt.Sprint(raw)); value != "" && value != "<nil>" {
					return value
				}
			}
		}
		return ""
	}
	if env := scopeStr("applicationEnvironmentId", "environmentId", "environment"); env != "" {
		parts = append(parts, env)
	}
	if app := scopeStr("applicationId", "projectId", "clusterId"); app != "" {
		parts = append(parts, app)
	}
	if client := strings.TrimSpace(row.AIClientID); client != "" {
		if skill := strings.TrimSpace(row.SkillID); skill != "" {
			parts = append(parts, client+"/"+skill)
		} else {
			parts = append(parts, client)
		}
	}
	return strings.Join(parts, " · ")
}

func (s portalGatewaySource) DecideAIGateway(ctx context.Context, principal identity.Principal, _ string, id string, input inbox.DecisionInput) (inbox.DecisionResult, error) {
	comment := domainaigateway.ApprovalDecisionInput{Comment: input.Reason}
	decide := s.service.RejectApprovalRequest
	if input.Decision == inbox.DecisionApprove {
		decide = s.service.ApproveApprovalRequest
	}
	result, err := decide(ctx, principal, id, comment)
	return inbox.DecisionResult{Status: inbox.Status(result.Request.Status), Message: result.Request.Summary}, err
}

func gatewayInboxRisk(risk domainaigateway.RiskLevel) inbox.RiskLevel {
	switch risk {
	case domainaigateway.RiskLevelRead, domainaigateway.RiskLevelAnalyze:
		return inbox.RiskLow
	case domainaigateway.RiskLevelMutate:
		return inbox.RiskMedium
	case domainaigateway.RiskLevelExecute, domainaigateway.RiskLevelHigh:
		return inbox.RiskHigh
	default:
		return ""
	}
}

func invalidInboxSource(kind string) error {
	return fmt.Errorf("%w: unknown inbox source %q", apperrors.ErrInvalidArgument, kind)
}
