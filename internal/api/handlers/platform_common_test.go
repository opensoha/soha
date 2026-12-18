package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestWriteErrorRedactsInternalServerErrorMessage(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)

	writeError(ctx, errors.New("db connection refused"))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if payload.Error.Code != "internal_error" {
		t.Fatalf("code = %q, want internal_error", payload.Error.Code)
	}
	if payload.Error.Message != "internal server error" {
		t.Fatalf("message = %q, want internal server error", payload.Error.Message)
	}
}

func TestWriteErrorPreservesCapacityConflictWithoutProviderCause(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	pending := apperrors.NewBusiness(apperrors.ErrConflict, "virtualization_capacity_unconfirmed", "Capacity observation is pending; retry the original key.", "容量观测尚未确认。")
	writeError(ctx, fmt.Errorf("%w: %w", pending, errors.New("private-provider-detail")))
	if recorder.Code != http.StatusConflict || !strings.Contains(recorder.Body.String(), "virtualization_capacity_unconfirmed") || !strings.Contains(recorder.Body.String(), "retry the original key") || strings.Contains(recorder.Body.String(), "private-provider-detail") {
		t.Fatalf("capacity error boundary = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestWriteErrorUsesStableClientFacingMessageAndRecordsCause(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	cause := fmt.Errorf("load tenant database path: %w", apperrors.ErrNotFound)

	writeError(ctx, cause)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNotFound)
	}
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if payload.Error.Code != "not_found" {
		t.Fatalf("code = %q, want not_found", payload.Error.Code)
	}
	if payload.Error.Message != "resource not found" {
		t.Fatalf("message = %q, want resource not found", payload.Error.Message)
	}
	if len(ctx.Errors) != 1 || !errors.Is(ctx.Errors[0].Err, apperrors.ErrNotFound) {
		t.Fatalf("recorded errors = %#v, want wrapped not-found cause", ctx.Errors)
	}
	if strings.Contains(recorder.Body.String(), "tenant database") {
		t.Fatal("public response contains internal error details")
	}
}

func TestWriteErrorUsesLocalizedBusinessMessageWithoutLeakingCause(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/docker/hosts/host-1/agent-installation", nil)
	ctx.Request.Header.Set("Accept-Language", "zh-CN")
	cause := fmt.Errorf("private encryption key path: %w", apperrors.NewBusiness(
		apperrors.ErrInvalidArgument,
		"agent_installation_unavailable",
		"Agent installation service is not ready",
		"Agent 安装服务尚未就绪，请检查服务端加密密钥和对外访问地址配置",
	))

	writeError(ctx, cause)

	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if recorder.Code != http.StatusBadRequest || payload.Error.Code != "agent_installation_unavailable" {
		t.Fatalf("response = %d %#v", recorder.Code, payload.Error)
	}
	if payload.Error.Message != "Agent 安装服务尚未就绪，请检查服务端加密密钥和对外访问地址配置" {
		t.Fatalf("message = %q", payload.Error.Message)
	}
	if strings.Contains(recorder.Body.String(), "encryption key path") {
		t.Fatal("public response contains internal error details")
	}
}

func TestParseListNamespaces(t *testing.T) {
	many32 := make([]string, 32)
	for i := range many32 {
		many32[i] = fmt.Sprintf("ns-%d", i)
	}
	cases := []struct {
		name       string
		target     string
		wantScope  string
		wantOK     bool
		wantStatus int
	}{
		{name: "omitted returns empty", target: "/pods", wantScope: "", wantOK: true},
		{name: "singular namespace rejected", target: "/pods?namespace=team-a", wantStatus: http.StatusBadRequest},
		{name: "single namespaces param", target: "/pods?namespaces=default", wantScope: "default", wantOK: true},
		{name: "comma list deduped", target: "/pods?namespaces=a,b,a", wantScope: "a,b", wantOK: true},
		{name: "repeated namespaces params", target: "/pods?namespaces=a&namespaces=b", wantScope: "a,b", wantOK: true},
		{name: "mixed scope rejected", target: "/pods?namespace=legacy&namespaces=a,b", wantStatus: http.StatusBadRequest},
		{name: "empty scope rejected", target: "/pods?namespaces=", wantStatus: http.StatusBadRequest},
		{name: "invalid encoding rejected", target: "/pods?namespaces=%XX", wantStatus: http.StatusBadRequest},
		{name: "oversized scope rejected", target: "/pods?namespaces=" + strings.Repeat("a", 2049), wantStatus: http.StatusBadRequest},
		{name: "comma only returns 400", target: "/pods?namespaces=,,,", wantOK: false, wantStatus: http.StatusBadRequest},
		{name: "32 namespaces allowed", target: "/pods?namespaces=" + strings.Join(many32, ","), wantScope: strings.Join(many32, ","), wantOK: true},
		{name: "33 namespaces returns 400", target: "/pods?namespaces=" + strings.Join(append(many32, "ns-33"), ","), wantOK: false, wantStatus: http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, tc.target, nil)

			got, ok := parseListNamespaces(ctx)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (status=%d body=%s)", ok, tc.wantOK, recorder.Code, recorder.Body.String())
			}
			if !tc.wantOK {
				if recorder.Code != tc.wantStatus {
					t.Fatalf("status = %d, want %d", recorder.Code, tc.wantStatus)
				}
				return
			}
			if got != tc.wantScope {
				t.Fatalf("scope = %q, want %q", got, tc.wantScope)
			}
		})
	}
}
