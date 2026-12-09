package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
	resourceruntime "github.com/opensoha/soha/contracts/resource/runtime"
	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

type deploymentImageUpdaterFunc func(context.Context, string, string, string, string, string) (string, string, error)

func (f deploymentImageUpdaterFunc) UpdateDeploymentImageWithExpectedUID(ctx context.Context, namespace, name, container, image, uid string) (string, string, error) {
	return f(ctx, namespace, name, container, image, uid)
}

func TestDeploymentImageRouteFencesExpectedResourceUID(t *testing.T) {
	for _, tc := range []struct {
		name, uid, wantCode string
		disabled            bool
		updateErr           error
		wantStatus          int
	}{
		{name: "matching UID", uid: "live-uid", wantStatus: http.StatusOK},
		{name: "replaced deployment", uid: "old-uid", updateErr: apierrors.NewConflict(appsv1.Resource("deployments"), "app", errors.New("UID changed")), wantStatus: http.StatusConflict, wantCode: "conflict"},
		{name: "external manager", uid: "live-uid", updateErr: resourceruntime.ErrResourceOwnership, wantStatus: http.StatusConflict, wantCode: "resource_ownership_conflict"},
		{name: "legacy request without UID", wantStatus: http.StatusOK},
		{name: "Agent action denied", uid: "live-uid", disabled: true, wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			client := deploymentImageUpdaterFunc(func(_ context.Context, namespace, workload, container, image, uid string) (string, string, error) {
				called = true
				if namespace != "demo" || workload != "app" || container != "web" || image != "app:v2" || uid != tc.uid {
					t.Fatalf("update = %q/%q/%q %q with UID %q", namespace, workload, container, image, uid)
				}
				return container, "app:v1", tc.updateErr
			})
			cfg := cfgpkg.SecurityConfig{}
			if !tc.disabled {
				cfg.AllowedActions = []string{actionPlatformDeploymentImage}
			}
			router := gin.New()
			registerDeploymentImageRoute(router.Group("/platform"), client, newActionPolicy(cfg, nil, nil))
			payload := `{"namespace":"demo","name":"app","containerName":"web","image":"app:v2"`
			if tc.uid != "" {
				payload += `,"expectedResourceUid":"` + tc.uid + `"`
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/platform/actions/deployments/image", strings.NewReader(payload+"}")))
			if response.Code != tc.wantStatus || tc.wantCode != "" && !strings.Contains(response.Body.String(), `"code":"`+tc.wantCode+`"`) {
				t.Fatalf("response = %d %s, want %d %s", response.Code, response.Body, tc.wantStatus, tc.wantCode)
			}
			if called == tc.disabled {
				t.Fatalf("update called = %t with action disabled = %t", called, tc.disabled)
			}
		})
	}
}
