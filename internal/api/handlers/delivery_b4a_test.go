package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type deliveryB4aHandlerService struct {
	DeliveryApplicationPodsService
	DeliveryReleaseService
	operation   string
	principalID string
	publication string
	filter      domaindelivery.ChannelPublicationFilter
	composeIDs  [3]string
	publish     domaindelivery.ChannelPublishInput
	basePath    string
	withdraw    domaindelivery.ChannelWithdrawInput
	ack         domaindelivery.ChannelAckInput
	token       string
	signature   string
	rawBody     []byte
	err         error
}

func (s *deliveryB4aHandlerService) GetServiceComposeRuntime(_ context.Context, p domainidentity.Principal, app, env, service string) (domaindelivery.ComposeRuntime, error) {
	s.operation, s.principalID, s.composeIDs = "compose", p.UserID, [3]string{app, env, service}
	return domaindelivery.ComposeRuntime{ApplicationID: app, ApplicationEnvironmentID: env, ServiceID: service}, s.err
}

func (s *deliveryB4aHandlerService) ListChannelPublications(_ context.Context, p domainidentity.Principal, filter domaindelivery.ChannelPublicationFilter) ([]domaindelivery.ChannelPublication, error) {
	s.operation, s.principalID, s.filter = "list", p.UserID, filter
	return nil, s.err
}

func (s *deliveryB4aHandlerService) PublishChannelArtifact(_ context.Context, p domainidentity.Principal, input domaindelivery.ChannelPublishInput) (domaindelivery.ChannelPublication, error) {
	s.publish = input
	return s.publicationResult("publish", p.UserID, "pub")
}

func (s *deliveryB4aHandlerService) WithChannelAPIBasePath(ctx context.Context, basePath string) context.Context {
	s.basePath = basePath
	return ctx
}

func (s *deliveryB4aHandlerService) GetChannelPublication(_ context.Context, p domainidentity.Principal, id string) (domaindelivery.ChannelPublication, error) {
	return s.publicationResult("get", p.UserID, id)
}

func (s *deliveryB4aHandlerService) ReprobeChannelPublication(_ context.Context, p domainidentity.Principal, id string) (domaindelivery.ChannelPublication, error) {
	return s.publicationResult("reprobe", p.UserID, id)
}

func (s *deliveryB4aHandlerService) WithdrawChannelPublication(_ context.Context, p domainidentity.Principal, id string, input domaindelivery.ChannelWithdrawInput) (domaindelivery.ChannelPublication, error) {
	s.withdraw = input
	return s.publicationResult("withdraw", p.UserID, id)
}

func (s *deliveryB4aHandlerService) AcknowledgeChannelPublication(_ context.Context, id, token, signature string, rawBody []byte, input domaindelivery.ChannelAckInput) (domaindelivery.ChannelPublication, error) {
	s.token, s.signature, s.rawBody, s.ack = token, signature, rawBody, input
	return s.publicationResult("ack", "", id)
}

func (s *deliveryB4aHandlerService) publicationResult(operation, principal, id string) (domaindelivery.ChannelPublication, error) {
	s.operation, s.principalID, s.publication = operation, principal, id
	return domaindelivery.ChannelPublication{ID: id, AckTokenHash: "internal-hash", AckSecretRef: "internal-ref"}, s.err
}

const b4aPublicationPath = "/delivery/channel-publications"

func deliveryB4aTestRouter(service *deliveryB4aHandlerService) *gin.Engine {
	h := &DeliveryHandler{pods: service, releases: service}
	router := gin.New()
	protected := router.Group("", func(c *gin.Context) { c.Set("principal", domainidentity.Principal{UserID: "operator"}) })
	protected.GET("/applications/:applicationID/application-environments/:applicationEnvironmentID/services/:serviceID/compose-runtime", h.GetApplicationServiceComposeRuntime)
	protected.GET(b4aPublicationPath, h.ListChannelPublications)
	protected.POST(b4aPublicationPath, h.PublishChannelArtifact)
	protected.GET(b4aPublicationPath+"/:publicationID", h.GetChannelPublication)
	protected.POST(b4aPublicationPath+"/:publicationID/reprobe", h.ReprobeChannelPublication)
	protected.POST(b4aPublicationPath+"/:publicationID/withdraw", h.WithdrawChannelPublication)
	router.POST(b4aPublicationPath+"/:publicationID/ack", h.AcknowledgeChannelPublication)
	return router
}

func deliveryB4aRequest(router *gin.Engine, method, path string, body io.Reader, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, body)
	if header != nil {
		req.Header = header
	}
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	return out
}

func TestDeliveryB4aComposeRuntime(t *testing.T) {
	const path = "/applications/app/application-environments/env/services/svc/compose-runtime"
	for _, tc := range []struct {
		name string
		err  error
		code int
	}{
		{"projection", nil, http.StatusOK},
		{"forbidden", apperrors.ErrAccessDenied, http.StatusForbidden},
		{"unknown service", apperrors.ErrNotFound, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryB4aHandlerService{err: tc.err}
			out := deliveryB4aRequest(deliveryB4aTestRouter(service), http.MethodGet, path, nil, nil)
			require.Equal(t, tc.code, out.Code, out.Body.String())
			require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
			require.Equal(t, [3]string{"app", "env", "svc"}, service.composeIDs)
			require.Equal(t, "operator", service.principalID)
			if tc.err == nil {
				var envelope struct{ Data domaindelivery.ComposeRuntime }
				require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope))
				require.Equal(t, "svc", envelope.Data.ServiceID)
			}
		})
	}
}

func TestDeliveryB4aListChannelPublications(t *testing.T) {
	service := &deliveryB4aHandlerService{}
	router := deliveryB4aTestRouter(service)
	query := "?applicationId=app&applicationEnvironmentId=env&serviceId=svc&targetId=target&releaseBundleId=bundle" +
		"&channelKind=controlled_webhook&channelKey=desktop&targetEffectiveStatus=pending_channel_ack&limit=10&offset=20"
	out := deliveryB4aRequest(router, http.MethodGet, b4aPublicationPath+query, nil, nil)
	require.Equal(t, http.StatusOK, out.Code)
	require.JSONEq(t, `{"data":[]}`, out.Body.String())
	require.Equal(t, "operator", service.principalID)
	require.Equal(t, domaindelivery.ChannelPublicationFilter{
		ApplicationID: "app", ApplicationEnvironmentID: "env", ServiceID: "svc", TargetID: "target", ReleaseBundleID: "bundle",
		ChannelKind: "controlled_webhook", ChannelKey: "desktop", TargetEffectiveStatus: "pending_channel_ack", Limit: 10, Offset: 20,
	}, service.filter)
	for _, invalid := range []string{"limit=0", "limit=201", "limit=x", "offset=-1", "offset=x"} {
		t.Run(invalid, func(t *testing.T) {
			service.operation = ""
			out := deliveryB4aRequest(router, http.MethodGet, b4aPublicationPath+"?"+invalid, nil, nil)
			require.Equal(t, http.StatusBadRequest, out.Code)
			require.Empty(t, service.operation)
		})
	}
}

func TestDeliveryB4aProtectedPublicationItems(t *testing.T) {
	const publish = `{"applicationId":"app","applicationEnvironmentId":"env","releaseBundleId":"bundle","serviceId":"svc","targetId":"target","version":"v1","releaseNotes":"notes","selectedFilePaths":["app.zip"]}`
	for _, tc := range []struct {
		name, method, path, body, operation string
		err                                 error
		status                              int
	}{
		{"get", http.MethodGet, "/pub", "", "get", nil, http.StatusOK},
		{"unknown publication", http.MethodGet, "/pub", "", "get", apperrors.ErrNotFound, http.StatusNotFound},
		{"publish", http.MethodPost, "", publish, "publish", nil, http.StatusCreated},
		{"publish conflict", http.MethodPost, "", publish, "publish", apperrors.ErrConflict, http.StatusConflict},
		{"reprobe", http.MethodPost, "/pub/reprobe", "", "reprobe", nil, http.StatusOK},
		{"denied reprobe", http.MethodPost, "/pub/reprobe", "", "reprobe", apperrors.ErrAccessDenied, http.StatusForbidden},
		{"empty withdrawal", http.MethodPost, "/pub/withdraw", "", "withdraw", nil, http.StatusOK},
		{"withdrawal with reason", http.MethodPost, "/pub/withdraw", `{"reason":"replaced"}`, "withdraw", nil, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryB4aHandlerService{err: tc.err}
			out := deliveryB4aRequest(deliveryB4aTestRouter(service), tc.method, b4aPublicationPath+tc.path, strings.NewReader(tc.body), nil)
			require.Equal(t, tc.status, out.Code, out.Body.String())
			require.Equal(t, tc.operation, service.operation)
			require.Equal(t, "operator", service.principalID)
			require.Equal(t, "pub", service.publication)
			if tc.err == nil {
				assertB4aPublicationEnvelope(t, out)
			}
			if tc.operation == "publish" {
				require.Equal(t, domaindelivery.ChannelPublishInput{
					ApplicationID: "app", ApplicationEnvironmentID: "env", ReleaseBundleID: "bundle", ServiceID: "svc", TargetID: "target",
					Version: "v1", ReleaseNotes: "notes", SelectedFilePaths: []string{"app.zip"},
				}, service.publish)
			}
			if tc.operation == "withdraw" {
				var expected domaindelivery.ChannelWithdrawInput
				if tc.body != "" {
					expected.Reason = "replaced"
				}
				require.Equal(t, expected, service.withdraw)
			}
		})
	}
}

func TestDeliveryB4aRejectsInvalidPublicationJSON(t *testing.T) {
	for _, endpoint := range []struct{ name, path, duplicate string }{
		{"publish", b4aPublicationPath, `{"applicationId":"app","applicationId":"other"}`},
		{"withdraw", b4aPublicationPath + "/pub/withdraw", `{"reason":"old","reason":"new"}`},
		{"ack", b4aPublicationPath + "/pub/ack", `{"status":"failed","status":"published_visible"}`},
	} {
		t.Run(endpoint.name, func(t *testing.T) {
			service := &deliveryB4aHandlerService{}
			router := deliveryB4aTestRouter(service)
			header := make(http.Header)
			if endpoint.name == "ack" {
				header.Set("X-Soha-Channel-Ack-Token", "fixture-token")
				header.Set("X-Soha-Signature-256", "sha256=fixture")
			}
			for _, tc := range []struct{ name, body string }{
				{"unknown field", `{"unexpected":true}`}, {"trailing value", `{} {}`}, {"duplicate field", endpoint.duplicate},
				{"null", `null`}, {"array", `[]`}, {"malformed", `{`},
			} {
				t.Run(tc.name, func(t *testing.T) {
					out := deliveryB4aRequest(router, http.MethodPost, endpoint.path, strings.NewReader(tc.body), header)
					require.Equal(t, http.StatusBadRequest, out.Code, out.Body.String())
					require.Empty(t, service.operation)
				})
			}
		})
	}
}

func TestDeliveryB4aPublishForwardsMountedAPIBasePath(t *testing.T) {
	service := &deliveryB4aHandlerService{}
	handler := &DeliveryHandler{releases: service}
	router := gin.New()
	router.Group("/control/v2").POST(b4aPublicationPath, handler.PublishChannelArtifact)
	out := deliveryB4aRequest(router, http.MethodPost, "/control/v2"+b4aPublicationPath, strings.NewReader(`{}`), nil)
	require.Equal(t, http.StatusCreated, out.Code)
	require.Equal(t, "/control/v2", service.basePath)
}

func TestDeliveryB4aAcknowledgeChannelPublication(t *testing.T) {
	const body = "{ \n \"status\": \"published_visible\", \"verificationStatus\":\"passed\", " +
		`"externalReferenceId":"ref","externalUrl":"https://receipt.test","downloadUrl":"https://receipt.test/file","previewUrl":"https://preview.test","errorMessage":"message"}` + "\n"
	for _, tc := range []struct {
		name, token, authorization, wantToken string
		err                                   error
		status                                int
	}{
		{"dedicated token takes priority", "dedicated", "Bearer ignored", "dedicated", nil, http.StatusOK},
		{"bearer token", "", "bearer fallback", "fallback", nil, http.StatusOK},
		{"reject non-bearer token", "", "Basic other", "", apperrors.ErrUnauthorized, http.StatusUnauthorized},
		{"terminal publication conflict", "dedicated", "", "dedicated", apperrors.ErrConflict, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryB4aHandlerService{err: tc.err}
			header := make(http.Header)
			header.Set("X-Soha-Channel-Ack-Token", tc.token)
			header.Set("Authorization", tc.authorization)
			header.Set("X-Soha-Signature-256", "sha256=fixture")
			out := deliveryB4aRequest(deliveryB4aTestRouter(service), http.MethodPost, b4aPublicationPath+"/pub/ack", strings.NewReader(body), header)
			require.Equal(t, tc.status, out.Code, out.Body.String())
			require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
			if tc.status == http.StatusUnauthorized {
				require.Empty(t, service.operation)
				return
			}
			require.Equal(t, "pub", service.publication)
			require.Equal(t, tc.wantToken, service.token)
			require.Equal(t, "sha256=fixture", service.signature)
			require.JSONEq(t, body, string(service.rawBody))
			require.Equal(t, domaindelivery.ChannelAckInput{
				Status: "published_visible", VerificationStatus: "passed", ExternalReferenceID: "ref", ExternalURL: "https://receipt.test",
				DownloadURL: "https://receipt.test/file", PreviewURL: "https://preview.test", ErrorMessage: "message",
			}, service.ack)
			if tc.err == nil {
				assertB4aPublicationEnvelope(t, out)
			}
		})
	}
}

func TestDeliveryB4aAcknowledgementBodyLimit(t *testing.T) {
	const payload = `{"status":"published_visible"}`
	for _, tc := range []struct {
		name   string
		size   int
		status int
	}{
		{"at limit", maxChannelPublicationBody, http.StatusOK},
		{"over limit", maxChannelPublicationBody + 1, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &deliveryB4aHandlerService{}
			body := payload + strings.Repeat(" ", tc.size-len(payload))
			header := make(http.Header)
			header.Set("X-Soha-Channel-Ack-Token", "fixture-token")
			header.Set("X-Soha-Signature-256", "sha256=fixture")
			out := deliveryB4aRequest(deliveryB4aTestRouter(service), http.MethodPost, b4aPublicationPath+"/pub/ack", strings.NewReader(body), header)
			require.Equal(t, tc.status, out.Code, out.Body.String())
			if tc.status == http.StatusOK {
				require.Len(t, service.rawBody, tc.size)
			} else {
				require.Empty(t, service.operation)
			}
		})
	}
}

func TestDeliveryB4aAcknowledgementChecksMissingCredentialsBeforeBody(t *testing.T) {
	for _, credential := range []string{"X-Soha-Channel-Ack-Token", "X-Soha-Signature-256"} {
		t.Run(credential, func(t *testing.T) {
			service := &deliveryB4aHandlerService{}
			header := make(http.Header)
			header.Set(credential, "fixture")
			out := deliveryB4aRequest(deliveryB4aTestRouter(service), http.MethodPost, b4aPublicationPath+"/pub/ack", strings.NewReader("invalid JSON"), header)
			require.Equal(t, http.StatusUnauthorized, out.Code)
			require.Empty(t, service.operation)
		})
	}
}

func TestDeliveryB4aAcknowledgementRejectsDuplicateCredentialHeaders(t *testing.T) {
	for _, name := range []string{"Authorization", "X-Soha-Channel-Ack-Token", "X-Soha-Signature-256"} {
		t.Run(name, func(t *testing.T) {
			service := &deliveryB4aHandlerService{}
			header := make(http.Header)
			header.Add(name, "first")
			header.Add(name, "second")
			out := deliveryB4aRequest(deliveryB4aTestRouter(service), http.MethodPost, b4aPublicationPath+"/pub/ack", strings.NewReader(`{"status":"failed"}`), header)
			require.Equal(t, http.StatusUnauthorized, out.Code)
			require.Empty(t, service.operation)
		})
	}
}

func assertB4aPublicationEnvelope(t *testing.T, out *httptest.ResponseRecorder) {
	t.Helper()
	var envelope struct {
		Data domaindelivery.ChannelPublication
	}
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &envelope))
	require.Equal(t, "pub", envelope.Data.ID)
	require.NotContains(t, out.Body.String(), "internal-hash")
	require.NotContains(t, out.Body.String(), "internal-ref")
}
