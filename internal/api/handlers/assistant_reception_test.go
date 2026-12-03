package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	mesh "github.com/opensoha/soha/internal/application/assistantmesh"
)

func TestAssistantMeshGetInquiryPrivateResponse(t *testing.T) {
	reception := mesh.NewReception(mesh.New(nil, nil, nil, nil, nil, nil, nil), nil, stubIdentityService{}, nil, nil)
	h := &AssistantMeshHandler{reception: reception}
	router := gin.New()
	router.GET("/inquiries/:inquiryId", h.GetInquiry)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/inquiries/c10b7698-ee22-4c2a-96ce-902dbd39bb18", nil))
	if w.Code != http.StatusUnauthorized || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected a private unauthorized response, got %d %v", w.Code, w.Header())
	}
}

func TestAssistantMeshShareReplyModeJSON(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
		want string
	}{
		{name: "legacy omission"},
		{name: "team mode", mode: `,"mode":"team_experience_card"`, want: "team_experience_card"},
		{name: "explicit null", mode: `,"mode":null`},
		{name: "empty string", mode: `,"mode":""`},
		{name: "unsupported", mode: `,"mode":"organization"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"answer":"Use split DNS"`+tc.mode+`}`))
			input, ok := decodeInquiryShareReply(c)
			wantOK := tc.mode == "" || tc.want != ""
			if ok != wantOK || (!ok && w.Code != http.StatusBadRequest) {
				t.Fatalf("decoded=%v status=%d, want decoded=%v", ok, w.Code, wantOK)
			}
			if ok && (input.Mode != tc.want || input.Answer != "Use split DNS") {
				t.Fatalf("unexpected decoded share reply: %+v", input)
			}
		})
	}
}

func TestAssistantMeshReuseFeedbackIndependentJSON(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		badWire    bool
		badOutcome bool
	}{
		{name: "resolved false", body: `{"outcome":"resolved","independent":false}`},
		{name: "not applicable omitted", body: `{"outcome":"not_applicable"}`},
		{name: "resolved omitted", body: `{"outcome":"resolved"}`, badOutcome: true},
		{name: "not applicable false", body: `{"outcome":"not_applicable","independent":false}`, badOutcome: true},
		{name: "explicit null", body: `{"outcome":"not_applicable","independent":null}`, badWire: true},
		{name: "string false", body: `{"outcome":"resolved","independent":"false"}`, badWire: true},
		{name: "null preceding false", body: `{"outcome":"resolved","independent":null,"independent":false}`, badWire: true},
		{name: "unknown field", body: `{"outcome":"not_applicable","unexpected":true}`, badWire: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			input, ok := decodeReuseFeedback(c)
			if ok == tc.badWire || (tc.badWire && w.Code != http.StatusBadRequest) {
				t.Fatalf("decoded=%v status=%d, badWire=%v", ok, w.Code, tc.badWire)
			}
			if !ok {
				return
			}
			feedback, err := input.Validate()
			if (err != nil) != tc.badOutcome {
				t.Fatalf("validation error=%v, badOutcome=%v", err, tc.badOutcome)
			}
			if tc.name == "resolved false" && (feedback.Independent == nil || *feedback.Independent) {
				t.Fatalf("explicit false did not survive: %#v", feedback)
			}
		})
	}
}
