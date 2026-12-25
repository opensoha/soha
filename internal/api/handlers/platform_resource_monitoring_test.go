package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	cr "github.com/opensoha/soha/contracts/resource"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

func TestNodeMetricsQueryRejectsRetiredViewAndUnsupportedParameters(t *testing.T) {
	for _, query := range []string{"namespace=team", "query=up", "view=overview", "node=n&node=m", "stepSeconds=bad", "node=%2X"} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)
		if _, err := parseNodeMetricsQuery(c); err == nil {
			t.Fatalf("accepted %s", query)
		}
	}
}

func TestNodeMetricsHandlerPassesAuthorizedPrincipalAndQuery(t *testing.T) {
	reader := &nodeMetricsReaderStub{}
	handler := &nodeResourceHandler{reader: reader}
	c, recorder := newPlatformTestContext(http.MethodGet,
		"/api/v1/clusters/c/infrastructure/node-metrics?node=n&rangeMinutes=60&stepSeconds=30",
		"", gin.Params{{Key: "clusterID", Value: "c"}})
	handler.GetNodeMetrics(c)
	want := cr.NodeMetricsQuery{Node: "n", RangeMinutes: 60, StepSeconds: 30}
	if recorder.Code != http.StatusOK || reader.input != want || reader.clusterID != "c" || reader.userID != "u-1" {
		t.Fatalf("status %d, reader %+v, body %s", recorder.Code, reader, recorder.Body)
	}
}

type nodeMetricsReaderStub struct {
	NodeReader
	clusterID string
	userID    string
	input     cr.NodeMetricsQuery
}

func (s *nodeMetricsReaderStub) GetNodeMetrics(_ context.Context, principal domainidentity.Principal, clusterID string, input cr.NodeMetricsQuery) (cr.NodeMetricsView, error) {
	s.userID, s.clusterID, s.input = principal.UserID, clusterID, input
	return cr.NodeMetricsView{ClusterID: clusterID, Node: input.Node}, nil
}
