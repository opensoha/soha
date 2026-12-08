package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/stretchr/testify/require"
)

func readDeliveryHTTPData[T any](t *testing.T, router *gin.Engine, method, path, body string, status int) T {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, status, response.Code, "%s %s: %s", method, path, response.Body.String())
	var envelope struct {
		Data T `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
	return envelope.Data
}

type deliveryFieldsAppStub struct {
	ApplicationCatalogService
	ApplicationComponentService
	app     domainapp.App
	service domainapp.Service
}

func (s *deliveryFieldsAppStub) Create(_ context.Context, _ domainidentity.Principal, input domainapp.UpsertInput) (domainapp.App, error) {
	s.app.BuildSources = nil
	for _, source := range input.BuildSources {
		s.app.BuildSources = append(s.app.BuildSources, domainapp.BuildSource{ID: source.ID, OutputKind: source.OutputKind})
	}
	return s.app, nil
}

func (s *deliveryFieldsAppStub) Update(ctx context.Context, p domainidentity.Principal, _ string, input domainapp.UpsertInput) (domainapp.App, error) {
	return s.Create(ctx, p, input)
}

func (s *deliveryFieldsAppStub) Get(context.Context, domainidentity.Principal, string) (domainapp.App, error) {
	return s.app, nil
}

func (s *deliveryFieldsAppStub) CreateService(_ context.Context, _ domainidentity.Principal, _ string, input domainapp.ServiceInput) (domainapp.Service, error) {
	s.service = domainapp.Service{ServiceKind: input.ServiceKind, ServiceRole: input.ServiceRole}
	return s.service, nil
}

func (s *deliveryFieldsAppStub) UpdateService(ctx context.Context, p domainidentity.Principal, appID, _ string, input domainapp.ServiceInput) (domainapp.Service, error) {
	return s.CreateService(ctx, p, appID, input)
}

func (s *deliveryFieldsAppStub) GetService(context.Context, domainidentity.Principal, string, string) (domainapp.Service, error) {
	return s.service, nil
}

func TestApplicationDeliveryFieldsHTTP(t *testing.T) {
	stub := &deliveryFieldsAppStub{}
	h := &ApplicationHandler{applications: stub, components: stub}
	router := gin.New()
	router.POST("/applications", h.CreateApplication)
	router.PUT("/applications/:applicationID", h.UpdateApplication)
	router.GET("/applications/:applicationID", h.GetApplication)
	router.POST("/applications/:applicationID/services", h.CreateApplicationService)
	router.PUT("/applications/:applicationID/services/:serviceID", h.UpdateApplicationService)
	router.GET("/applications/:applicationID/services/:serviceID", h.GetApplicationService)

	app := readDeliveryHTTPData[sohaapi.Application](t, router, http.MethodPost, "/applications", `{"buildSources":[{"id":"source","outputKind":"file_artifact"}]}`, http.StatusCreated)
	require.Len(t, app.BuildSources, 1)
	require.Equal(t, sohaapi.BuildSourceOutputKindFileArtifact, app.BuildSources[0].OutputKind)
	app = readDeliveryHTTPData[sohaapi.Application](t, router, http.MethodPut, "/applications/app", `{"buildSources":[{"id":"source","outputKind":"app_package"}]}`, http.StatusOK)
	require.Len(t, app.BuildSources, 1)
	require.Equal(t, sohaapi.BuildSourceOutputKindAppPackage, app.BuildSources[0].OutputKind)
	readApp := readDeliveryHTTPData[sohaapi.Application](t, router, http.MethodGet, "/applications/app", "", http.StatusOK)
	require.Equal(t, app.BuildSources, readApp.BuildSources)

	const services = "/applications/app/services"
	service := readDeliveryHTTPData[sohaapi.ApplicationService](t, router, http.MethodPost, services, `{"serviceKind":"kubernetes_workload","serviceRole":"artifact_package"}`, http.StatusCreated)
	require.Equal(t, sohaapi.ApplicationServiceServiceRoleArtifactPackage, service.ServiceRole)
	service = readDeliveryHTTPData[sohaapi.ApplicationService](t, router, http.MethodPut, services+"/worker", `{"serviceKind":"kubernetes_workload","serviceRole":"job"}`, http.StatusOK)
	require.Equal(t, sohaapi.ApplicationServiceServiceRoleJob, service.ServiceRole)
	readService := readDeliveryHTTPData[sohaapi.ApplicationService](t, router, http.MethodGet, services+"/worker", "", http.StatusOK)
	require.Equal(t, service.ServiceRole, readService.ServiceRole)
}

type deliveryFloorStub struct {
	ApplicationEnvironmentService
	binding domaincatalog.ApplicationEnvironment
}

func (s *deliveryFloorStub) CreateApplicationEnvironment(_ context.Context, _ domainidentity.Principal, input domaincatalog.ApplicationEnvironmentInput) (domaincatalog.ApplicationEnvironment, error) {
	s.binding.ReleasePolicy = input.ReleasePolicy
	return s.binding, nil
}

func (s *deliveryFloorStub) UpdateApplicationEnvironment(ctx context.Context, p domainidentity.Principal, _ string, input domaincatalog.ApplicationEnvironmentInput) (domaincatalog.ApplicationEnvironment, error) {
	return s.CreateApplicationEnvironment(ctx, p, input)
}

func (s *deliveryFloorStub) GetApplicationEnvironment(context.Context, domainidentity.Principal, string) (domaincatalog.ApplicationEnvironment, error) {
	return s.binding, nil
}

func (*deliveryFloorStub) ListEnvironments(context.Context, domainidentity.Principal) ([]domaincatalog.Environment, error) {
	return []domaincatalog.Environment{{FloorPolicy: &sohaapi.DeliveryFloorPolicy{RequireApproval: true}}, {ID: "legacy"}}, nil
}

func TestDeliveryFloorPolicyHTTP(t *testing.T) {
	h := &CatalogHandler{environments: &deliveryFloorStub{}}
	router := gin.New()
	router.GET("/delivery/environments", h.ListEnvironments)
	router.POST("/application-environments", h.CreateApplicationEnvironment)
	router.PUT("/application-environments/:applicationEnvironmentID", h.UpdateApplicationEnvironment)
	router.PUT("/application-environments/:applicationEnvironmentID/configuration", h.UpdateApplicationEnvironmentConfiguration)
	router.GET("/application-environments/:applicationEnvironmentID", h.GetApplicationEnvironment)
	envs := readDeliveryHTTPData[[]sohaapi.DeliveryEnvironment](t, router, http.MethodGet, "/delivery/environments", "", http.StatusOK)
	require.Len(t, envs, 2)
	require.Equal(t, &sohaapi.DeliveryFloorPolicy{RequireApproval: true}, envs[0].FloorPolicy)
	require.Nil(t, envs[1].FloorPolicy)

	const channels = "/application-environments"
	channel := readDeliveryHTTPData[sohaapi.ApplicationEnvironment](t, router, http.MethodPost, channels, `{"releasePolicy":{"autoRollback":true,"floorPolicy":{"requiredTestPlanIds":["smoke"]}}}`, http.StatusCreated)
	require.Equal(t, &sohaapi.ReleasePolicy{AutoRollback: true, FloorPolicy: &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"smoke"}}}, channel.ReleasePolicy)
	channel = readDeliveryHTTPData[sohaapi.ApplicationEnvironment](t, router, http.MethodPut, channels+"/dev", `{"releasePolicy":{"floorPolicy":{"requireSignedBundle":true}}}`, http.StatusOK)
	require.Equal(t, &sohaapi.ReleasePolicy{FloorPolicy: &sohaapi.DeliveryFloorPolicy{RequireSignedBundle: true}}, channel.ReleasePolicy)
	channel = readDeliveryHTTPData[sohaapi.ApplicationEnvironment](t, router, http.MethodPut, channels+"/dev/configuration", `{"expectedUpdatedAt":"2026-12-08T00:00:00Z","releasePolicy":{"floorPolicy":{"requirePreflight":true}}}`, http.StatusOK)
	require.Equal(t, &sohaapi.ReleasePolicy{FloorPolicy: &sohaapi.DeliveryFloorPolicy{RequirePreflight: true}}, channel.ReleasePolicy)
	readChannel := readDeliveryHTTPData[sohaapi.ApplicationEnvironment](t, router, http.MethodGet, channels+"/dev", "", http.StatusOK)
	require.Equal(t, channel.ReleasePolicy, readChannel.ReleasePolicy)
}

type deliveryStagesStub struct {
	DeliveryBatchService
	workflow domainworkflow.DeliveryWorkflow
}

func (s *deliveryStagesStub) SaveDeliveryWorkflow(_ context.Context, _ domainidentity.Principal, _ string, input domainworkflow.DeliveryWorkflowInput) (domainworkflow.DeliveryWorkflow, error) {
	s.workflow.Definition = input.Definition
	return s.workflow, nil
}

func (s *deliveryStagesStub) GetDeliveryWorkflow(context.Context, domainidentity.Principal, string) (domainworkflow.DeliveryWorkflow, error) {
	return s.workflow, nil
}

func TestDeliveryWorkflowStagesHTTP(t *testing.T) {
	h := NewDeliveryBatchHandler(&deliveryStagesStub{})
	router := gin.New()
	router.POST("/delivery-workflows", h.CreateWorkflow)
	router.PUT("/delivery-workflows/:deliveryWorkflowID", h.UpdateWorkflow)
	router.GET("/delivery-workflows/:deliveryWorkflowID", h.GetWorkflow)

	const workflows = "/delivery-workflows"
	workflow := readDeliveryHTTPData[sohaapi.DeliveryWorkflow](t, router, http.MethodPost, workflows, `{"definition":{"stages":["build","deploy"]}}`, http.StatusCreated)
	require.Equal(t, []sohaapi.DeliveryWorkflowDefinitionStages{"build", "deploy"}, workflow.Definition.Stages)
	workflow = readDeliveryHTTPData[sohaapi.DeliveryWorkflow](t, router, http.MethodPut, workflows+"/fast", `{"definition":{"stages":["build","deploy","health"]}}`, http.StatusOK)
	require.Equal(t, []sohaapi.DeliveryWorkflowDefinitionStages{"build", "deploy", "health"}, workflow.Definition.Stages)
	readWorkflow := readDeliveryHTTPData[sohaapi.DeliveryWorkflow](t, router, http.MethodGet, workflows+"/fast", "", http.StatusOK)
	require.Equal(t, workflow.Definition.Stages, readWorkflow.Definition.Stages)
}
