package handlers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type deliveryArtifactHTTPService struct {
	deliveryQueryCapture
	promotion      domaindelivery.ReleaseBundlePromoteInput
	signature      domaindelivery.ReleaseBundleSignatureInput
	signingKey     domaindelivery.SigningKeyInput
	runnerIdentity domaindelivery.RunnerIdentityInput
	deletedKey     string
	deletedRunner  string
	artifact       domaindelivery.ExecutionArtifact
	body           *artifactDownloadTestBody
}

func (s *deliveryArtifactHTTPService) PromoteReleaseBundle(_ context.Context, _ domainidentity.Principal, id string, input domaindelivery.ReleaseBundlePromoteInput) (domaindelivery.ReleaseBundle, error) {
	s.promotion = input
	return domaindelivery.ReleaseBundle{ID: id + "-promoted", ApplicationEnvironmentID: input.TargetApplicationEnvironmentID, Version: input.Version}, nil
}

func (s *deliveryArtifactHTTPService) AttachReleaseBundleSignature(_ context.Context, _ domainidentity.Principal, id string, input domaindelivery.ReleaseBundleSignatureInput) (domaindelivery.ReleaseBundle, error) {
	s.signature = input
	return domaindelivery.ReleaseBundle{ID: id}, nil
}

func (*deliveryArtifactHTTPService) TraceArtifactByDigest(_ context.Context, principal domainidentity.Principal, digest, appID string) (domaindelivery.ArtifactTraceResponse, error) {
	if principal.UserID != "authorized" {
		return domaindelivery.ArtifactTraceResponse{}, apperrors.ErrAccessDenied
	}
	return domaindelivery.ArtifactTraceResponse{SHA256: digest, Matches: []domaindelivery.ArtifactTraceMatch{{ReleaseBundle: domaindelivery.ReleaseBundle{ApplicationID: appID}}}}, nil
}

func (s *deliveryArtifactHTTPService) DownloadArtifact(_ context.Context, principal domainidentity.Principal, artifactID string) (domaindelivery.ExecutionArtifact, io.ReadCloser, error) {
	if principal.UserID != "authorized" {
		return domaindelivery.ExecutionArtifact{}, nil, apperrors.ErrAccessDenied
	}
	if artifactID != s.artifact.ID {
		return domaindelivery.ExecutionArtifact{}, nil, apperrors.ErrNotFound
	}
	return s.artifact, s.body, nil
}

func (*deliveryArtifactHTTPService) ListSigningKeys(_ context.Context, _ domainidentity.Principal, appID string) ([]domaindelivery.SigningKey, error) {
	if appID == "" {
		return nil, nil
	}
	return []domaindelivery.SigningKey{{KeyID: "key-1", ApplicationID: appID}}, nil
}

func (s *deliveryArtifactHTTPService) CreateSigningKey(_ context.Context, _ domainidentity.Principal, input domaindelivery.SigningKeyInput) (domaindelivery.SigningKey, error) {
	s.signingKey = input
	return domaindelivery.SigningKey{KeyID: input.KeyID}, nil
}

func (s *deliveryArtifactHTTPService) DeleteSigningKey(_ context.Context, _ domainidentity.Principal, id string) error {
	s.deletedKey = id
	return nil
}

func (*deliveryArtifactHTTPService) ListRunnerIdentities(context.Context, domainidentity.Principal) ([]domaindelivery.RunnerIdentity, error) {
	return []domaindelivery.RunnerIdentity{{AgentID: "runner-1"}}, nil
}

func (s *deliveryArtifactHTTPService) UpsertRunnerIdentity(_ context.Context, _ domainidentity.Principal, id string, input domaindelivery.RunnerIdentityInput) (domaindelivery.RunnerIdentity, error) {
	s.runnerIdentity = input
	return domaindelivery.RunnerIdentity{AgentID: id, TrustedLabels: input.TrustedLabels}, nil
}

func (s *deliveryArtifactHTTPService) DeleteRunnerIdentity(_ context.Context, _ domainidentity.Principal, id string) error {
	s.deletedRunner = id
	return nil
}

type artifactDownloadTestBody struct {
	io.Reader
	closed bool
}

func (b *artifactDownloadTestBody) Close() error {
	b.closed = true
	return nil
}

func newDeliveryArtifactHTTPRouter(principalID string) *gin.Engine {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: principalID})
	})
	return router
}

func serveDeliveryArtifactRequest(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
	return response
}

func TestDeliveryReleaseBundleArtifactHTTP(t *testing.T) {
	service := &deliveryArtifactHTTPService{}
	handler := &DeliveryHandler{releases: service, executions: service}
	router := newDeliveryArtifactHTTPRouter("authorized")
	router.POST("/delivery/release-bundles/:bundleID/promote", handler.PromoteReleaseBundle)
	router.POST("/delivery/release-bundles/:bundleID/signature", handler.AttachReleaseBundleSignature)
	router.GET("/delivery/artifact-traces", handler.TraceArtifactByDigest)

	response := serveDeliveryArtifactRequest(router, http.MethodPost, "/delivery/release-bundles/bundle-1/promote", `{"targetApplicationEnvironmentId":"prod","version":"2","reason":"approved"}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"id":"bundle-1-promoted"`)
	require.Equal(t, domaindelivery.ReleaseBundlePromoteInput{TargetApplicationEnvironmentID: "prod", Version: "2", Reason: "approved"}, service.promotion)

	response = serveDeliveryArtifactRequest(router, http.MethodPost, "/delivery/release-bundles/bundle-1/signature", `{"keyId":"signer","algorithm":"ed25519","signatureBase64":"c2ln"}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"id":"bundle-1"`)
	require.Equal(t, domaindelivery.ReleaseBundleSignatureInput{KeyID: "signer", Algorithm: "ed25519", SignatureBase64: "c2ln"}, service.signature)

	response = serveDeliveryArtifactRequest(router, http.MethodGet, "/delivery/artifact-traces?sha256=abc&applicationId=app-1", "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	require.Contains(t, response.Body.String(), `"sha256":"abc"`)
	require.Contains(t, response.Body.String(), `"applicationId":"app-1"`)
}

func TestDeliveryReleaseBundleArtifactHTTPStrictJSON(t *testing.T) {
	for _, tc := range []struct{ name, action, body string }{
		{"unknown promote field", "promote", `{"targetApplicationEnvironmentId":"prod","unknown":true}`},
		{"duplicate promote field", "promote", `{"targetApplicationEnvironmentId":"prod","targetApplicationEnvironmentId":"staging"}`},
		{"trailing signature JSON", "signature", `{"keyId":"signer","signatureBase64":"c2ln"}{}`},
		{"null signature", "signature", `null`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryArtifactHTTPService{}
			handler := &DeliveryHandler{releases: service}
			router := newDeliveryArtifactHTTPRouter("authorized")
			router.POST("/delivery/release-bundles/:bundleID/promote", handler.PromoteReleaseBundle)
			router.POST("/delivery/release-bundles/:bundleID/signature", handler.AttachReleaseBundleSignature)
			response := serveDeliveryArtifactRequest(router, http.MethodPost, "/delivery/release-bundles/bundle-1/"+tc.action, tc.body)
			require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
			require.Zero(t, service.promotion)
			require.Zero(t, service.signature)
		})
	}
}

func TestDeliveryDownloadArtifactHTTP(t *testing.T) {
	const binary = "\x00\xffartifact"
	for _, tc := range []struct {
		name, user, contentType, wantType string
		status                            int
	}{
		{"binary stream", "authorized", "application/zip", "application/zip", 200},
		{"missing type", "authorized", "", "application/octet-stream", 200},
		{"active HTML", "authorized", "Text/HTML; charset=utf-8", "application/octet-stream", 200},
		{"active SVG", "authorized", "image/svg+xml", "application/octet-stream", 200},
		{"malformed type", "authorized", "image/png\r\nX-Fake: value", "application/octet-stream", 200},
		{"denied", "other-user", "application/zip", "application/json; charset=utf-8", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryArtifactHTTPService{
				artifact: domaindelivery.ExecutionArtifact{
					ID: "artifact-1", Name: "build/windows\\file\"\r\n.zip", Digest: "sha256:abc",
					SizeBytes: int64(len(binary)),
					Metadata:  map[string]any{"contentType": tc.contentType},
				},
				body: &artifactDownloadTestBody{Reader: strings.NewReader(binary)},
			}
			handler := &DeliveryHandler{executions: service}
			router := newDeliveryArtifactHTTPRouter(tc.user)
			router.GET("/delivery/artifacts/:artifactID/download", handler.DownloadArtifact)
			response := serveDeliveryArtifactRequest(router, http.MethodGet, "/delivery/artifacts/artifact-1/download", "")
			require.Equal(t, tc.status, response.Code, response.Body.String())
			require.Equal(t, tc.wantType, response.Header().Get("Content-Type"))
			require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
			require.Equal(t, "nosniff", response.Header().Get("X-Content-Type-Options"))
			if tc.status == http.StatusOK {
				require.Equal(t, strconv.Itoa(len(binary)), response.Header().Get("Content-Length"))
				require.Equal(t, `attachment; filename="file.zip"`, response.Header().Get("Content-Disposition"))
				require.Equal(t, `"sha256:abc"`, response.Header().Get("ETag"))
				require.Equal(t, binary, response.Body.String())
				require.True(t, service.body.closed)
			} else {
				require.Empty(t, response.Header().Get("Content-Disposition"))
				require.Empty(t, response.Header().Get("ETag"))
				require.Contains(t, response.Body.String(), `"code":"access_denied"`)
				require.False(t, service.body.closed)
			}
		})
	}
}

type failingArtifactReader struct{}

func (failingArtifactReader) Read([]byte) (int, error) { return 0, errors.New("storage read failed") }

func TestDownloadArtifactReturnsServiceErrorBeforeHeadersAreSent(t *testing.T) {
	service := &deliveryArtifactHTTPService{
		artifact: domaindelivery.ExecutionArtifact{ID: "artifact-1", SizeBytes: 4},
		body:     &artifactDownloadTestBody{Reader: failingArtifactReader{}},
	}
	handler := &DeliveryHandler{executions: service}
	router := newDeliveryArtifactHTTPRouter("authorized")
	router.GET("/delivery/artifacts/:artifactID/download", handler.DownloadArtifact)
	response := serveDeliveryArtifactRequest(router, http.MethodGet, "/delivery/artifacts/artifact-1/download", "")
	require.Equal(t, http.StatusServiceUnavailable, response.Code)
	require.Empty(t, response.Header().Get("Content-Length"))
	require.Empty(t, response.Header().Get("Content-Disposition"))
	require.True(t, service.body.closed)
}

func TestDeliverySigningKeyHTTP(t *testing.T) {
	service := &deliveryArtifactHTTPService{}
	handler := &DeliveryHandler{releases: service}
	router := newDeliveryArtifactHTTPRouter("authorized")
	router.GET("/delivery/signing-keys", handler.ListSigningKeys)
	router.POST("/delivery/signing-keys", handler.CreateSigningKey)
	router.DELETE("/delivery/signing-keys/:keyID", handler.DeleteSigningKey)

	response := serveDeliveryArtifactRequest(router, http.MethodGet, "/delivery/signing-keys?applicationId=app-1", "")
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"applicationId":"app-1"`)
	response = serveDeliveryArtifactRequest(router, http.MethodGet, "/delivery/signing-keys", "")
	require.JSONEq(t, `{"data":[]}`, response.Body.String())

	response = serveDeliveryArtifactRequest(router, http.MethodPost, "/delivery/signing-keys", `{"keyId":"key-1","name":"Signer","algorithm":"ed25519","publicKeyPem":"public","applicationId":"app-1","enabled":false}`)
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"keyId":"key-1"`)
	disabled := false
	require.Equal(t, domaindelivery.SigningKeyInput{KeyID: "key-1", Name: "Signer", Algorithm: "ed25519", PublicKeyPEM: "public", ApplicationID: "app-1", Enabled: &disabled}, service.signingKey)

	response = serveDeliveryArtifactRequest(router, http.MethodDelete, "/delivery/signing-keys/key-1", "")
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	require.Empty(t, response.Body.String())
	require.Equal(t, "key-1", service.deletedKey)
}

func TestDeliveryRunnerIdentityHTTP(t *testing.T) {
	service := &deliveryArtifactHTTPService{}
	handler := &DeliveryHandler{executions: service}
	router := newDeliveryArtifactHTTPRouter("authorized")
	router.GET("/delivery/runner-identities", handler.ListRunnerIdentities)
	router.PUT("/delivery/runner-identities/:agentID", handler.UpsertRunnerIdentity)
	router.DELETE("/delivery/runner-identities/:agentID", handler.DeleteRunnerIdentity)

	response := serveDeliveryArtifactRequest(router, http.MethodGet, "/delivery/runner-identities", "")
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"agentId":"runner-1"`)

	response = serveDeliveryArtifactRequest(router, http.MethodPut, "/delivery/runner-identities/runner-1", `{"displayName":"Runner","trustedLabels":{"arch":"arm64"},"allowSecretLease":true,"allowedSecretPurposes":["signing"],"notes":"release runner"}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"agentId":"runner-1"`)
	require.Equal(t, domaindelivery.RunnerIdentityInput{
		DisplayName: "Runner", TrustedLabels: map[string]string{"arch": "arm64"}, AllowSecretLease: true,
		AllowedSecretPurposes: []string{"signing"}, Notes: "release runner",
	}, service.runnerIdentity)

	response = serveDeliveryArtifactRequest(router, http.MethodDelete, "/delivery/runner-identities/runner-1", "")
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	require.Empty(t, response.Body.String())
	require.Equal(t, "runner-1", service.deletedRunner)
}

func TestDeliveryClaimExecutionTaskBindsServiceAccountIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, agentID string
		status        int
	}{
		{"matches user ID", "service_account:runner-1", http.StatusAccepted},
		{"matches username", "runner-1", http.StatusForbidden},
		{"wrong runner", "runner-2", http.StatusForbidden},
		{"blank agent ID", "  ", http.StatusForbidden},
		{"padded agent ID", " runner-1 ", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &capturedHelmClaim{}
			handler := &DeliveryHandler{runner: service}
			router := gin.New()
			router.POST("/claim", func(c *gin.Context) {
				c.Set("principal", domainidentity.Principal{
					UserID: "service_account:runner-1", UserName: "runner-1",
					PermissionKeys: []string{appaccess.ManagedActionPermission(appaccess.PermDeliveryExecutionTasksManage, "claim")},
				})
				c.Set("access_context", domainidentity.AccessContext{TokenKind: "service_account_token", SubjectType: "service_account"})
				handler.ClaimExecutionTask(c)
			})
			response := serveDeliveryArtifactRequest(router, http.MethodPost, "/claim", `{"agentId":"`+tc.agentID+`","providerKinds":["ci_agent_runner"]}`)
			require.Equal(t, tc.status, response.Code, response.Body.String())
			if tc.status == http.StatusAccepted {
				require.Contains(t, response.Body.String(), `"id":"claimed"`)
				require.Equal(t, []string{"ci_agent_runner"}, service.providers)
			} else {
				require.Contains(t, response.Body.String(), `"code":"access_denied"`)
				require.Contains(t, response.Body.String(), "authenticated service account does not match claimed agentId")
				require.Empty(t, service.providers)
			}
		})
	}
}
