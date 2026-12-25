package feishu

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	domain "github.com/opensoha/soha/internal/domain/collaboration"
)

func TestFeishuProviderLifecycle(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/open-apis/im/v1/messages":
			if auth := r.Header.Get("Authorization"); auth != "Bearer tenant-tok-1" {
				t.Errorf("SendUserMessage authorization = %q", auth)
			}
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"message_id":"om_123"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/open-apis/approval/v4/instances":
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"instance_code":"inst_456"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/open-apis/approval/v4/instances/cancel":
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/open-apis/approval/v4/instances/inst_456":
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"instance_code":"inst_456","status":"APPROVED"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/open-apis/approval/v4/approvals/TPL_CLAIM":
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"approval_name":"SOHA-设备认领","form":"[{\"custom_id\":\"request_no\"},{\"custom_id\":\"reason\"}]"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	provider := NewProvider(func(context.Context, string) (string, error) {
		return "tenant-tok-1", nil
	}, WithBaseURL(srv.URL))
	binding := domain.BindingContext{BindingID: "b1", ProviderID: "feishu", DirectoryConnectionID: "dc-1"}

	if ok, _ := provider.CheckHealth(t.Context(), binding); !ok {
		t.Fatal("expected healthy")
	}
	receipt, err := provider.SendUserMessage(t.Context(), binding, domain.UserMessage{
		RecipientExternalID: "ou_abc",
		Title:               "待签收",
		Subtitle:            "MacBook Pro",
		Fields:              []domain.KeyValue{{Label: "单号", Value: "AR-1"}},
		PrimaryAction:       &domain.ActionLink{Label: "去签收", URL: "https://soha/m/assets/signoff/1?t=abc"},
		DedupeKey:           "msg-1",
	})
	if err != nil || receipt.ExternalMessageID != "om_123" {
		t.Fatalf("SendUserMessage = %+v, err=%v", receipt, err)
	}
	t.Run("approval lifecycle", func(t *testing.T) {
		verifyFeishuApprovalLifecycle(t, provider, binding)
	})
	t.Run("template widgets", func(t *testing.T) {
		verifyFeishuTemplateWidgets(t, provider, binding)
	})
}

func verifyFeishuApprovalLifecycle(t *testing.T, provider *Provider, binding domain.BindingContext) {
	t.Helper()
	ref, err := provider.CreateApproval(t.Context(), binding, domain.CreateApprovalInput{
		TemplateCode:        "TPL_CLAIM",
		RequesterExternalID: "ou_abc",
		Title:               "申请电脑",
		FormFields:          map[string]string{"request_no": "AR-1", "reason": "入职"},
		DedupeKey:           "appr-1",
	})
	if err != nil || ref.ExternalInstanceID != "inst_456" {
		t.Fatalf("CreateApproval = %+v, err=%v", ref, err)
	}
	snap, err := provider.GetApprovalStatus(t.Context(), binding, "inst_456")
	if err != nil || snap.State != domain.ApprovalApproved {
		t.Fatalf("GetApprovalStatus = %+v, err=%v", snap, err)
	}
	if err := provider.CancelApproval(t.Context(), binding, "inst_456", "user canceled"); err != nil {
		t.Fatalf("CancelApproval err=%v", err)
	}
}

func verifyFeishuTemplateWidgets(t *testing.T, provider *Provider, binding domain.BindingContext) {
	t.Helper()
	verified, err := provider.VerifyTemplate(t.Context(), binding, "TPL_CLAIM", map[string]string{"request_no": "request_no", "reason": "reason"})
	if err != nil || !verified.Valid || len(verified.MissingWidgets) != 0 {
		t.Fatalf("VerifyTemplate valid = %+v, err=%v", verified, err)
	}
	missing, err := provider.VerifyTemplate(t.Context(), binding, "TPL_CLAIM", map[string]string{"request_no": "request_no", "detail_url": "detail_url"})
	if err != nil || missing.Valid || len(missing.MissingWidgets) != 1 || missing.MissingWidgets[0] != "detail_url" {
		t.Fatalf("VerifyTemplate missing = %+v, err=%v", missing, err)
	}
}

func TestFeishuWebhookChallengeDecryptAndRejectBadSig(t *testing.T) {
	t.Parallel()
	provider := NewProvider(nil)
	binding := domain.BindingContext{
		BindingID: "b1", ProviderID: "feishu",
		Config:  map[string]string{"verificationToken": "tok-ok"},
		Secrets: map[string]string{"primary": "enc-secret-key"},
	}

	// 1. URL verification challenge (plaintext on token-only binding)
	tokenOnlyBinding := domain.BindingContext{
		BindingID: "b1-tok", ProviderID: "feishu",
		Config: map[string]string{"verificationToken": "tok-ok"},
	}
	chal, err := provider.VerifyAndParseWebhook(t.Context(), tokenOnlyBinding, domain.WebhookRawRequest{
		Method: http.MethodPost,
		Body:   []byte(`{"type":"url_verification","challenge":"hello-123","token":"tok-ok"}`),
	})
	if err != nil || chal.ChallengeStatus != http.StatusOK || !strings.Contains(string(chal.ChallengeBody), "hello-123") {
		t.Fatalf("challenge = %+v, err=%v", chal, err)
	}

	// 2. Encrypted approval_instance event with valid signature
	plain := []byte(`{"header":{"event_id":"ev-99","event_type":"approval_instance","token":"tok-ok"},"event":{"instance_code":"inst_99","status":"APPROVED","open_id":"ou_mgr"}}`)
	enc := encryptForTest(t, plain, "enc-secret-key")
	rawBody, _ := json.Marshal(map[string]string{"encrypt": enc})
	ts, nonce := strconv.FormatInt(time.Now().UTC().Unix(), 10), "nonce-1"
	sum := sha256.Sum256([]byte(ts + nonce + "enc-secret-key" + string(rawBody)))
	sig := hex.EncodeToString(sum[:])

	res, err := provider.VerifyAndParseWebhook(t.Context(), binding, domain.WebhookRawRequest{
		Method: http.MethodPost,
		Headers: map[string][]string{
			"X-Lark-Request-Timestamp": {ts},
			"X-Lark-Request-Nonce":     {nonce},
			"X-Lark-Signature":         {sig},
		},
		Body: rawBody,
	})
	if err != nil || len(res.Events) != 1 || res.Events[0].ApprovalState != domain.ApprovalApproved || res.Events[0].EventID != "ev-99" {
		t.Fatalf("encrypted webhook = %+v, err=%v", res, err)
	}

	// 2b. Reject plaintext event when encryptKey is configured
	if _, err := provider.VerifyAndParseWebhook(t.Context(), binding, domain.WebhookRawRequest{
		Method: http.MethodPost,
		Body:   plain,
	}); err == nil {
		t.Fatal("expected plaintext event rejection when encryptKey configured")
	}

	// 2c. Reject encrypted event with missing signature headers
	if _, err := provider.VerifyAndParseWebhook(t.Context(), binding, domain.WebhookRawRequest{
		Method: http.MethodPost,
		Body:   rawBody,
	}); err == nil {
		t.Fatal("expected missing signature headers rejection")
	}

	// 2d. Reject webhook when neither verificationToken nor encryptKey is configured
	if _, err := provider.VerifyAndParseWebhook(t.Context(), domain.BindingContext{BindingID: "b2", ProviderID: "feishu"}, domain.WebhookRawRequest{
		Method: http.MethodPost,
		Body:   plain,
	}); err == nil {
		t.Fatal("expected unauthenticated webhook rejection")
	}

	// 3. Reject invalid signature
	if _, err := provider.VerifyAndParseWebhook(t.Context(), binding, domain.WebhookRawRequest{
		Method: http.MethodPost,
		Headers: map[string][]string{
			"X-Lark-Request-Timestamp": {ts},
			"X-Lark-Request-Nonce":     {nonce},
			"X-Lark-Signature":         {"deadbeef"},
		},
		Body: rawBody,
	}); err == nil {
		t.Fatal("expected signature rejection")
	}
}

func encryptForTest(t *testing.T, plain []byte, encryptKey string) string {
	t.Helper()
	key := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	pad := aes.BlockSize - (len(plain) % aes.BlockSize)
	padded := append(append([]byte(nil), plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	iv := bytes.Repeat([]byte{1}, aes.BlockSize)
	dst := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(dst, padded)
	return base64.StdEncoding.EncodeToString(append(iv, dst...))
}
