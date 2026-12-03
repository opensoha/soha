package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	domesh "github.com/opensoha/soha/internal/domain/assistantmesh"
)

func TestMeshAssetInputStrictJSONAndSkillReferencePresence(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		wantStatus int
		wantSet    bool
		wantAsset  string
	}{
		{"omitted", `{"title":"card"}`, http.StatusOK, false, ""},
		{"explicit clear", `{"skillRef":null}`, http.StatusOK, true, ""},
		{"reference", `{"skillRef":{"assetId":"skill","version":1,"digest":"hash"}}`, http.StatusOK, true, "skill"},
		{"unknown field", `{"unexpected":true}`, http.StatusBadRequest, false, ""},
		{"nested unknown field", `{"skillRef":{"unexpected":true}}`, http.StatusBadRequest, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, update := range []bool{false, true} {
				body := tc.body
				var request struct {
					Input meshAssetInput `json:"input"`
				}
				var target any = &request.Input
				if update {
					body = `{"input":` + body + `}`
					target = &request
				}
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
				ok := decodeMeshRequest(c, target)
				if w.Code != tc.wantStatus || ok != (tc.wantStatus == http.StatusOK) {
					t.Fatalf("update=%v decoded=%v status=%d, want %d", update, ok, w.Code, tc.wantStatus)
				}
				if ok && (request.Input.SkillRefSet != tc.wantSet ||
					(tc.wantAsset == "" && request.Input.SkillRef != nil) ||
					(tc.wantAsset != "" && (request.Input.SkillRef == nil || request.Input.SkillRef.AssetID != tc.wantAsset))) {
					t.Fatalf("update=%v unexpected decoded input %#v", update, request.Input)
				}
			}
		})
	}
	var saved domesh.AssetInput
	if err := json.Unmarshal([]byte(`{"title":"saved","legacyField":true}`), &saved); err != nil || saved.Title != "saved" {
		t.Fatalf("persisted asset compatibility: %#v, %v", saved, err)
	}
}

func TestMeshActionRequestExpectedVersionJSON(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       int
		bad        bool
	}{
		{"omitted", `{"expectedDigest":"digest"}`, 0, false},
		{"provided", `{"expectedDigest":"digest","expectedVersion":2}`, 2, false},
		{"zero", `{"expectedVersion":0}`, 0, true},
		{"negative", `{"expectedVersion":-1}`, 0, true},
		{"null", `{"expectedVersion":null}`, 0, true},
		{"fraction", `{"expectedVersion":1.5}`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			request, ok := decodeMeshActionRequest(ctx)
			if tc.bad {
				if ok || w.Code != http.StatusBadRequest {
					t.Fatalf("decoded=%v status=%d", ok, w.Code)
				}
				return
			}
			if !ok || request.ExpectedDigest != "digest" ||
				(tc.want == 0 && request.ExpectedVersion != nil) ||
				(tc.want != 0 && (request.ExpectedVersion == nil || *request.ExpectedVersion != tc.want)) {
				t.Fatalf("unexpected request %#v, decoded=%v", request, ok)
			}
		})
	}
}

func TestMeshAssetLookupRequiresExactSkillTuple(t *testing.T) {
	const assetID = "c10b7698-ee22-4c2a-96ce-902dbd39bb18"
	digest := strings.Repeat("a", 64)
	tuple := "expectedVersion=2&expectedDigest=" + digest
	for _, tc := range []struct {
		name, query, kind string
		linked, invalid   bool
	}{
		{name: "legacy asset"},
		{name: "legacy MCP", query: "kind=mcp", kind: "mcp"},
		{name: "paired query", query: tuple, linked: true},
		{name: "version only", query: "expectedVersion=2", invalid: true},
		{name: "digest only", query: "expectedDigest=" + digest, invalid: true},
		{name: "zero version", query: "expectedVersion=0&expectedDigest=" + digest, invalid: true},
		{name: "invalid digest", query: "expectedVersion=2&expectedDigest=invalid", invalid: true},
		{name: "malformed query", query: "expectedVersion=%zz&expectedDigest=%zz", invalid: true},
		{name: "duplicate version", query: tuple + "&expectedVersion=1", invalid: true},
		{name: "paired MCP", query: tuple + "&kind=mcp", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind, ref, err := meshAssetLookup(tc.query, assetID)
			if (err != nil) != tc.invalid || kind != tc.kind || (ref != nil) != tc.linked {
				t.Fatalf("kind=%q, ref=%+v, err=%v", kind, ref, err)
			}
			if ref != nil && (ref.AssetID != assetID || ref.Version != 2 || ref.Digest != digest) {
				t.Fatalf("wrong version tuple: %+v", ref)
			}
		})
	}
}
