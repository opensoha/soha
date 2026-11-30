package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type fakeService struct {
	config  domainbackup.Config
	record  domainbackup.Record
	items   []domainbackup.Record
	restore domainbackup.RestoreResult
	err     error
	gotID   string
	gotIn   domainbackup.RestoreInput
}

func (f *fakeService) GetConfig(context.Context, domainidentity.Principal) (domainbackup.Config, error) {
	return f.config, f.err
}

func (f *fakeService) UpdateConfig(context.Context, domainidentity.Principal, domainbackup.ConfigInput) (domainbackup.Config, error) {
	return f.config, f.err
}

func (f *fakeService) TestConfig(context.Context, domainidentity.Principal, domainbackup.ConfigTestInput) (domainbackup.ConnectionTestResult, error) {
	return domainbackup.ConnectionTestResult{Reachable: true, CheckedAt: time.Now().UTC()}, f.err
}

func (f *fakeService) ListBackups(context.Context, domainidentity.Principal, int) ([]domainbackup.Record, error) {
	return f.items, f.err
}

func (f *fakeService) CreateBackup(context.Context, domainidentity.Principal, string) (domainbackup.Record, error) {
	return f.record, f.err
}

func (f *fakeService) GetBackup(context.Context, domainidentity.Principal, string) (domainbackup.Record, error) {
	return f.record, f.err
}

func (f *fakeService) RestoreBackup(_ context.Context, _ domainidentity.Principal, id string, input domainbackup.RestoreInput) (domainbackup.RestoreResult, error) {
	f.gotID = id
	f.gotIn = input
	return f.restore, f.err
}

func (f *fakeService) DeleteBackup(_ context.Context, _ domainidentity.Principal, id string) error {
	f.gotID = id
	return f.err
}

func newTestContext(t *testing.T, method, path, body, backupID string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	context.Request = request
	if backupID != "" {
		context.Params = gin.Params{{Key: "backupId", Value: backupID}}
	}
	return context, recorder
}

func decodeBody(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response body %q: %v", recorder.Body.String(), err)
	}
	return payload
}

func TestGetConfigMapsEncryptionAlgorithm(t *testing.T) {
	handler := New(&fakeService{config: domainbackup.Config{
		Enabled: true, Bucket: "backups", IntervalHours: 24, RetentionCount: 7,
		AccessKeyPreview: "AKIA****ABCD", HasCredentials: true, HasEncryptionKey: true,
	}})
	context, recorder := newTestContext(t, http.MethodGet, "/api/v1/settings/backups/config", "", "")
	handler.GetConfig(context)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	data, _ := decodeBody(t, recorder)["data"].(map[string]any)
	if data["encryptionAlgorithm"] != "AES-256-GCM" {
		t.Fatalf("encryptionAlgorithm = %v", data["encryptionAlgorithm"])
	}
	if _, leaked := data["accessKeyId"]; leaked {
		t.Fatal("config response must not expose raw credentials")
	}
}

func TestDeleteBackupReturnsNoContent(t *testing.T) {
	service := &fakeService{}
	handler := New(service)
	context, recorder := newTestContext(t, http.MethodDelete, "/api/v1/settings/backups/bk_1", "", "bk_1")
	handler.DeleteBackup(context)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if service.gotID != "bk_1" {
		t.Fatalf("gotID = %q", service.gotID)
	}
}

func TestRestoreBackupMapsValidationErrorToBadRequest(t *testing.T) {
	handler := New(&fakeService{err: fmt.Errorf("%w: confirmation id must match the backup id", apperrors.ErrInvalidArgument)})
	context, recorder := newTestContext(t, http.MethodPost, "/api/v1/settings/backups/bk_1/restore", `{"confirmBackupId":"other","dryRun":false}`, "bk_1")
	handler.RestoreBackup(context)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestRestoreBackupMapsInput(t *testing.T) {
	service := &fakeService{restore: domainbackup.RestoreResult{BackupID: "bk_1", DryRun: true, VerifiedIntegrity: true}}
	handler := New(service)
	context, recorder := newTestContext(t, http.MethodPost, "/api/v1/settings/backups/bk_1/restore", `{"confirmBackupId":"bk_1","dryRun":true}`, "bk_1")
	handler.RestoreBackup(context)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if service.gotID != "bk_1" || !service.gotIn.DryRun || service.gotIn.ConfirmBackupID != "bk_1" {
		t.Fatalf("unexpected restore input: id=%q in=%+v", service.gotID, service.gotIn)
	}
}

func TestListBackupsRejectsInvalidLimit(t *testing.T) {
	handler := New(&fakeService{})
	context, recorder := newTestContext(t, http.MethodGet, "/api/v1/settings/backups?limit=0", "", "")
	handler.ListBackups(context)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
}
