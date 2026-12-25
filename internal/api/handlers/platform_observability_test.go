package handlers

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
)

func TestListClusterEventsParsesSelectedNamespaces(t *testing.T) {
	for _, test := range []struct {
		name       string
		query      string
		namespaces string
		status     int
	}{
		{name: "all", status: http.StatusOK},
		{name: "multiple", query: "&namespaces=team-a%2Cteam-b", namespaces: "team-a,team-b", status: http.StatusOK},
		{name: "malformed", query: "&namespaces=team+a", status: http.StatusBadRequest},
		{name: "retired parameter", query: "&namespace=team-a", status: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := &eventQueryStub{}
			handler := &clusterEventResourceHandler{service: service}
			ctx, recorder := newPlatformTestContext(
				http.MethodGet, "/api/v1/clusters/cluster-a/events?limit=7"+test.query, "",
				gin.Params{{Key: "clusterID", Value: "cluster-a"}},
			)
			handler.ListClusterEvents(ctx)
			if recorder.Code != test.status {
				t.Fatalf("status = %d, want %d, body = %s", recorder.Code, test.status, recorder.Body)
			}
			if test.status == http.StatusBadRequest {
				if service.called {
					t.Fatal("queried events after invalid request")
				}
				return
			}
			if !service.called || service.clusterID != "cluster-a" || service.namespaces != test.namespaces || service.limit != 7 {
				t.Fatalf("list received %+v, want cluster-a, namespaces %q, limit 7", service, test.namespaces)
			}
		})
	}
}

type eventQueryStub struct {
	called     bool
	clusterID  string
	namespaces string
	limit      int
}

func (s *eventQueryStub) ListClusterEvents(_ context.Context, _ domainidentity.Principal, clusterID, namespaces string, limit int) ([]domainresource.ClusterEventView, error) {
	s.called, s.clusterID, s.namespaces, s.limit = true, clusterID, namespaces, limit
	return nil, nil
}
