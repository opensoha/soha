package bootstrap

import (
	"context"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	cr "github.com/opensoha/soha/contracts/resource"
	appaigateway "github.com/opensoha/soha/internal/application/aigateway"
	appmesh "github.com/opensoha/soha/internal/application/assistantmesh"
	appdelivery "github.com/opensoha/soha/internal/application/delivery"
	appnetworkaccess "github.com/opensoha/soha/internal/application/networkaccess"
	appnetworkproxy "github.com/opensoha/soha/internal/application/networkproxy"
	appresource "github.com/opensoha/soha/internal/application/resource"
	apptemplateupdate "github.com/opensoha/soha/internal/application/templateupdate"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainnetworkaccess "github.com/opensoha/soha/internal/domain/networkaccess"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	domaintemplateupdate "github.com/opensoha/soha/internal/domain/templateupdate"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type k8sOpsGatewayAdapter struct {
	resources *appresource.Service
}

func (a k8sOpsGatewayAdapter) ListTLSCertificates(ctx context.Context, principal domainidentity.Principal, input appaigateway.K8sTLSCertificateListInput) (any, error) {
	return a.resources.Network().ListTLSCertificates(ctx, principal, appresource.TLSCertificateQuery{
		ClusterID:  input.ClusterID,
		Namespace:  input.Namespace,
		SourceKind: input.SourceKind,
		SourceName: input.SourceName,
		State:      input.State,
		Cursor:     input.Cursor,
		WindowDays: input.WindowDays,
		Limit:      input.Limit,
	})
}

func (a k8sOpsGatewayAdapter) GetSecretCertificate(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, name string) (domainresource.SecretCertificateView, error) {
	return a.resources.Configuration().GetSecretCertificate(ctx, principal, clusterID, namespace, name)
}

func (a k8sOpsGatewayAdapter) RetryTLSCertificate(ctx context.Context, principal domainidentity.Principal, clusterID string, req cr.TLSCertificateRetryRequest) (cr.TLSCertificateRetryResult, error) {
	return a.resources.Network().RetryTLSCertificate(ctx, principal, clusterID, req)
}

func (a k8sOpsGatewayAdapter) GetWorkloadFinOps(ctx context.Context, principal domainidentity.Principal, clusterID, namespace, kind, name string) (sohaapi.KubernetesWorkloadFinOps, error) {
	return a.resources.Workloads().GetWorkloadFinOps(ctx, principal, clusterID, namespace, kind, name)
}

type networkOpsGatewayAdapter struct {
	vpn        *appnetworkaccess.VPNService
	onboarding *appnetworkaccess.EndpointOnboardingService
	response   *appnetworkaccess.EndpointResponseService
	proxy      *appnetworkproxy.Management
}

func (a networkOpsGatewayAdapter) GetVPNDashboard(ctx context.Context, principal domainidentity.Principal, siteID, gatewayID string) (any, error) {
	if a.vpn == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	return a.vpn.Dashboard(ctx, principal, domainnetworkaccess.VPNDashboardFilter{SiteID: siteID, GatewayID: gatewayID})
}

func (a networkOpsGatewayAdapter) ListVPNProfiles(ctx context.Context, principal domainidentity.Principal, search, _ string) (any, error) {
	if a.vpn == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	items, err := a.vpn.ListProfiles(ctx, principal, domainnetworkaccess.VPNDocumentFilter{Search: search, Limit: 50})
	return map[string]any{"items": items}, err
}

func (a networkOpsGatewayAdapter) ListVPNSelectionPolicies(ctx context.Context, principal domainidentity.Principal, search, _ string) (any, error) {
	if a.vpn == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	items, err := a.vpn.ListSelectionPolicies(ctx, principal, domainnetworkaccess.VPNDocumentFilter{Search: search, Limit: 50})
	return map[string]any{"items": items}, err
}

func (a networkOpsGatewayAdapter) ListEndpointOnboardingRequests(ctx context.Context, principal domainidentity.Principal, limit int) (any, error) {
	if a.onboarding == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	items, err := a.onboarding.AdminRequests(ctx, principal, limit)
	return map[string]any{"items": items}, err
}

func (a networkOpsGatewayAdapter) ListEndpointResponseEvents(ctx context.Context, principal domainidentity.Principal, deviceID, status string, limit int) (any, error) {
	if a.response == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	items, err := a.response.Events(ctx, principal, domainnetworkaccess.EndpointResponseFilter{DeviceID: deviceID, Status: status, Limit: limit})
	return map[string]any{"items": items}, err
}

func (a networkOpsGatewayAdapter) ListProxyInstances(ctx context.Context, principal domainidentity.Principal, search, engine string, limit int) (any, error) {
	if a.proxy == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	items, err := a.proxy.List(ctx, principal, search, engine, limit)
	return map[string]any{"items": items}, err
}

func (a networkOpsGatewayAdapter) ListProxyConnections(ctx context.Context, principal domainidentity.Principal, instanceID string) (any, error) {
	if a.proxy == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	return a.proxy.Connections(ctx, principal, instanceID)
}

type deliveryOpsGatewayAdapter struct {
	delivery        *appdelivery.Service
	templateUpdates *apptemplateupdate.Service
}

func (a deliveryOpsGatewayAdapter) GetApplicationEnvironmentRuntimeSummary(ctx context.Context, principal domainidentity.Principal, applicationID, bindingID string) (domaindelivery.ApplicationEnvironmentRuntimeSummary, error) {
	if a.delivery == nil {
		return domaindelivery.ApplicationEnvironmentRuntimeSummary{}, apperrors.ErrServiceUnavailable
	}
	return a.delivery.GetApplicationEnvironmentRuntimeSummary(ctx, principal, applicationID, bindingID)
}

func (a deliveryOpsGatewayAdapter) GetApplicationServicePods(ctx context.Context, principal domainidentity.Principal, applicationID, bindingID, serviceID string) (domaindelivery.ApplicationServicePods, error) {
	if a.delivery == nil {
		return domaindelivery.ApplicationServicePods{}, apperrors.ErrServiceUnavailable
	}
	return a.delivery.GetApplicationServicePods(ctx, principal, applicationID, bindingID, serviceID)
}

func (a deliveryOpsGatewayAdapter) ListTemplateUpdateTargets(ctx context.Context, principal domainidentity.Principal, templateKind, templateID, applicationID string, page, pageSize int) (sohaapi.TemplateUpdateTargetPage, error) {
	if a.templateUpdates == nil {
		return sohaapi.TemplateUpdateTargetPage{}, apperrors.ErrServiceUnavailable
	}
	return a.templateUpdates.ListTargets(ctx, principal, domaintemplateupdate.Filter{
		Kind:          sohaapi.TemplateUpdateKind(templateKind),
		TemplateID:    templateID,
		ApplicationID: applicationID,
		Page:          page,
		PageSize:      pageSize,
	})
}

type assistantMeshGatewayAdapter struct {
	assets      *appmesh.Service
	reception   *appmesh.Reception
	delegations *appmesh.Delegations
}

func (a assistantMeshGatewayAdapter) ListAssets(ctx context.Context, principal domainidentity.Principal, view, kind string, offset int) (any, error) {
	if a.assets == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	return a.assets.List(ctx, principal, view, kind, offset)
}

func (a assistantMeshGatewayAdapter) ListInquiries(ctx context.Context, principal domainidentity.Principal, direction string) (any, error) {
	if a.reception == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	return a.reception.ListInquiries(ctx, principal, direction)
}

func (a assistantMeshGatewayAdapter) GetInquiry(ctx context.Context, principal domainidentity.Principal, inquiryID string) (any, error) {
	if a.reception == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	return a.reception.Inquiry(ctx, principal, inquiryID)
}

func (a assistantMeshGatewayAdapter) ListDelegations(ctx context.Context, principal domainidentity.Principal, direction string) (any, error) {
	if a.delegations == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	return a.delegations.List(ctx, principal, direction)
}
