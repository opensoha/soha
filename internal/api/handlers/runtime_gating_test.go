package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
)

func TestAIAdvancedHandlerDynamicFeatureChecker(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	h, _, _, _ := newAdvancedHandlerForTest(t)
	var memoryEnabled atomic.Bool
	h.WithFeatureChecker(func(feature string) bool {
		return feature == "memory.long_term" && memoryEnabled.Load()
	})

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "u-1"})
		c.Next()
	})
	RegisterAIAdvancedRoutes(router, h)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ai/memory/policies", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled status = %d, want %d (%s)", rec.Code, http.StatusNotFound, rec.Body.String())
	}

	memoryEnabled.Store(true)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ai/memory/policies", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("enabled status = %d, want %d (%s)", rec.Code, http.StatusOK, rec.Body.String())
	}
}

func TestAIProductionHandlerDynamicFeatureChecker(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	var rolloutEnabled atomic.Bool
	h := NewAIProductionHandler(nil, nil).WithFeatureChecker(func(feature string) bool {
		return feature == "agent.fleet_rollout" && rolloutEnabled.Load()
	})

	router := gin.New()
	RegisterAIProductionRoutes(router, h)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ai/agent-providers/rollouts", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled status = %d, want %d (%s)", rec.Code, http.StatusNotFound, rec.Body.String())
	}

	rolloutEnabled.Store(true)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ai/agent-providers/rollouts", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("enabled status = %d, want %d (%s)", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
}

func TestAuthHandlerWithRuntimeAuthConfig(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	var sliderEnabled atomic.Bool
	sliderEnabled.Store(true)

	handler := NewAuthHandler(
		stubIdentityService{},
		nil,
		stubAuthBootstrapSettingsService{branding: domainsettings.BrandingSettings{Slogan: "test"}},
		cfgpkg.AuthConfig{LoginVerification: cfgpkg.LoginVerificationConfig{SliderEnabled: true}},
	).WithRuntimeAuthConfig(func() cfgpkg.AuthConfig {
		return cfgpkg.AuthConfig{
			LoginVerification: cfgpkg.LoginVerificationConfig{SliderEnabled: sliderEnabled.Load()},
		}
	})

	readSlider := func() bool {
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/login-options", nil)
		handler.LoginOptions(ctx)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		var payload struct {
			Data struct {
				Verification struct {
					SliderEnabled bool `json:"sliderEnabled"`
				} `json:"verification"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return payload.Data.Verification.SliderEnabled
	}

	if !readSlider() {
		t.Fatal("initial sliderEnabled = false, want true")
	}
	sliderEnabled.Store(false)
	if readSlider() {
		t.Fatal("updated sliderEnabled = true, want false")
	}
}
