package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type applicationSummaryCatalogStub struct {
	ApplicationCatalogService
	item domainapp.App
}

func (s *applicationSummaryCatalogStub) List(context.Context, domainidentity.Principal, domainapp.Filter) ([]domainapp.App, error) {
	return []domainapp.App{s.item}, nil
}

func (s *applicationSummaryCatalogStub) Get(context.Context, domainidentity.Principal, string) (domainapp.App, error) {
	return s.item, nil
}

func TestApplicationSummarySerializationDistinguishesAuthorizedEmptyFromOmitted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	count := 0
	for _, endpoint := range []struct {
		name, path, route string
		list              bool
	}{
		{name: "list", path: "/applications", route: "/applications", list: true},
		{name: "get", path: "/applications/app-1", route: "/applications/:applicationID"},
	} {
		for _, authorized := range []bool{false, true} {
			t.Run(endpoint.name+"/"+map[bool]string{true: "authorized", false: "unauthorized"}[authorized], func(t *testing.T) {
				stub := &applicationSummaryCatalogStub{item: domainapp.App{ID: "app-1", Name: "Example", Key: "example"}}
				if authorized {
					stub.item.ServiceCount = &count
					stub.item.ServiceKinds = []string{}
				}
				handler := &ApplicationHandler{applications: stub}
				router := gin.New()
				router.Use(func(c *gin.Context) {
					c.Set("principal", domainidentity.Principal{UserID: "reader"})
					c.Next()
				})
				if endpoint.list {
					router.GET(endpoint.route, handler.ListApplications)
				} else {
					router.GET(endpoint.route, handler.GetApplication)
				}
				response := httptest.NewRecorder()
				router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, endpoint.path, nil))
				if response.Code != http.StatusOK {
					t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
				}
				body := response.Body.String()
				hasCount := strings.Contains(body, `"serviceCount":0`)
				hasKinds := strings.Contains(body, `"serviceKinds":[]`)
				if hasCount != authorized || hasKinds != authorized {
					t.Fatalf("summary presence = count:%v kinds:%v, want authorized=%v: %s", hasCount, hasKinds, authorized, body)
				}
			})
		}
	}
}
