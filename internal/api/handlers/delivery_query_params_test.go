package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type deliveryQueryCapture struct {
	boardCalls *int
	board      domaindelivery.ReleaseBoardFilter
	bundle     domaindelivery.ReleaseBundleFilter
	task       domaindelivery.ExecutionTaskFilter
	artifact   domaindelivery.ArtifactFilter
}

func (c *deliveryQueryCapture) ListReleaseBoard(_ context.Context, _ domainidentity.Principal, filter domaindelivery.ReleaseBoardFilter) ([]domaindelivery.ReleaseBoardEntry, error) {
	*c.boardCalls++
	c.board = filter
	return []domaindelivery.ReleaseBoardEntry{}, nil
}

func (c *deliveryQueryCapture) ListReleaseBundles(_ context.Context, _ domainidentity.Principal, filter domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error) {
	c.bundle = filter
	return []domaindelivery.ReleaseBundle{}, nil
}

func (c *deliveryQueryCapture) GetReleaseBundle(context.Context, domainidentity.Principal, string) (domaindelivery.ReleaseBundle, error) {
	return domaindelivery.ReleaseBundle{}, nil
}

func (c *deliveryQueryCapture) ListExecutionTasks(_ context.Context, _ domainidentity.Principal, filter domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	c.task = filter
	return []domaindelivery.ExecutionTask{}, nil
}

func (c *deliveryQueryCapture) GetExecutionTask(context.Context, domainidentity.Principal, string) (domaindelivery.ExecutionTask, error) {
	return domaindelivery.ExecutionTask{}, nil
}

func (c *deliveryQueryCapture) ListExecutionLogs(context.Context, domainidentity.Principal, string, int) ([]domaindelivery.ExecutionLog, error) {
	return nil, nil
}

func (c *deliveryQueryCapture) ListArtifacts(_ context.Context, _ domainidentity.Principal, filter domaindelivery.ArtifactFilter) ([]domaindelivery.ExecutionArtifact, error) {
	c.artifact = filter
	return nil, nil
}

func (c *deliveryQueryCapture) ListExecutionArtifacts(context.Context, domainidentity.Principal, string) ([]domaindelivery.ExecutionArtifact, error) {
	return nil, nil
}

func (c *deliveryQueryCapture) ListReleaseBundleArtifacts(context.Context, domainidentity.Principal, string) ([]domaindelivery.ExecutionArtifact, error) {
	return nil, nil
}

func runDeliveryQueryHandler(t *testing.T, handler gin.HandlerFunc, target string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodGet, target, nil)
	handler(c)
	return response
}

func TestDeliveryListQueryParametersAreWired(t *testing.T) {
	boardCalls := 0
	capture := &deliveryQueryCapture{boardCalls: &boardCalls}
	handler := &DeliveryHandler{releases: capture, executions: capture}

	response := runDeliveryQueryHandler(t, handler.ListReleaseBoard, "/delivery/release-board?applicationId=app-1&environmentId=env-1&limit=5")
	if response.Code != http.StatusOK || boardCalls != 1 || capture.board.ApplicationID != "app-1" || capture.board.EnvironmentID != "env-1" || capture.board.Limit != 5 {
		t.Fatalf("release-board query = %+v, status=%d", capture.board, response.Code)
	}

	response = runDeliveryQueryHandler(t, handler.ListReleaseBundles, "/delivery/release-bundles?applicationId=app-1&applicationEnvironmentId=binding-1&status=succeeded&limit=10&offset=3&artifactKind=file_artifact&manifestDigest=sha256:abcd")
	if response.Code != http.StatusOK || capture.bundle.ApplicationID != "app-1" || capture.bundle.ApplicationEnvironmentID != "binding-1" || capture.bundle.Status != "succeeded" || capture.bundle.Limit != 10 || capture.bundle.Offset != 3 {
		t.Fatalf("release-bundles query = %+v, status=%d", capture.bundle, response.Code)
	}
	if capture.bundle.ArtifactKind != "file_artifact" || capture.bundle.ManifestDigest != "sha256:abcd" {
		t.Fatalf("release-bundles artifact filters = %+v", capture.bundle)
	}

	response = runDeliveryQueryHandler(t, handler.ListArtifacts, "/delivery/artifacts?digest=sha256:1234")
	if response.Code != http.StatusOK || capture.artifact.Digest != "sha256:1234" {
		t.Fatalf("artifacts query = %+v, status=%d", capture.artifact, response.Code)
	}

	response = runDeliveryQueryHandler(t, handler.ListExecutionTasks, "/delivery/execution-tasks?applicationId=app-1&status=running&limit=4&offset=2")
	if response.Code != http.StatusOK || capture.task.ApplicationID != "app-1" || capture.task.Status != "running" || capture.task.Limit != 4 || capture.task.Offset != 2 {
		t.Fatalf("execution-tasks query = %+v, status=%d", capture.task, response.Code)
	}
}

func TestDeliveryListQueryParametersRejectNegativeAndMalformed(t *testing.T) {
	boardCalls := 0
	capture := &deliveryQueryCapture{boardCalls: &boardCalls}
	handler := &DeliveryHandler{releases: capture, executions: capture}
	for _, test := range []struct {
		name    string
		handler gin.HandlerFunc
		target  string
	}{
		{"release board negative limit", handler.ListReleaseBoard, "/delivery/release-board?limit=-1"},
		{"release board malformed limit", handler.ListReleaseBoard, "/delivery/release-board?limit=abc"},
		{"release bundles negative offset", handler.ListReleaseBundles, "/delivery/release-bundles?offset=-2"},
		{"release bundles malformed limit", handler.ListReleaseBundles, "/delivery/release-bundles?limit=x"},
		{"execution tasks negative offset", handler.ListExecutionTasks, "/delivery/execution-tasks?offset=-3"},
		{"execution tasks negative limit", handler.ListExecutionTasks, "/delivery/execution-tasks?limit=-4"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := runDeliveryQueryHandler(t, test.handler, test.target)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", response.Code)
			}
		})
	}
	if boardCalls != 0 {
		t.Fatalf("invalid release-board queries reached the service %d times", boardCalls)
	}
}
