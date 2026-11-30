package sohacli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func backupHTTPResponse(request *http.Request, status int, payload any) (*http.Response, error) {
	var body []byte
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = raw
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    request,
	}, nil
}

func backupTestRuntime(transport roundTripFunc) (Runtime, *bytes.Buffer, *bytes.Buffer) {
	out := &bytes.Buffer{}
	errBuf := &bytes.Buffer{}
	return Runtime{Out: out, Err: errBuf, HTTPClient: &http.Client{Transport: transport}}, out, errBuf
}

func TestBackupConfigGetRendersRedactedConfig(t *testing.T) {
	t.Setenv("SOHA_SERVER", "http://soha.test")
	t.Setenv("SOHA_TOKEN", "token")
	var method, path, auth string
	rt, out, errBuf := backupTestRuntime(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		method, path, auth = request.Method, request.URL.Path, request.Header.Get("Authorization")
		return backupHTTPResponse(request, http.StatusOK, map[string]any{"data": map[string]any{
			"enabled": true, "bucket": "backups", "intervalHours": 24, "retentionCount": 7,
			"encryptionAlgorithm": "AES-256-GCM", "accessKeyPreview": "AKIA****ABCD",
		}})
	}))
	if err := runBackup(context.Background(), []string{"config", "get"}, rt); err != nil {
		t.Fatalf("runBackup returned error: %v stderr=%s", err, errBuf.String())
	}
	if method != http.MethodGet || path != "/api/v1/settings/backups/config" {
		t.Fatalf("request = %s %s", method, path)
	}
	if auth != "Bearer token" {
		t.Fatalf("Authorization = %q", auth)
	}
	if !strings.Contains(out.String(), "enabled: true") || !strings.Contains(out.String(), "AKIA****ABCD") {
		t.Fatalf("unexpected output: %s", out.String())
	}
}

func TestBackupConfigSetMergesExistingValues(t *testing.T) {
	t.Setenv("SOHA_SERVER", "http://soha.test")
	t.Setenv("SOHA_TOKEN", "token")
	var putBody map[string]any
	rt, out, errBuf := backupTestRuntime(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		switch request.Method {
		case http.MethodGet:
			return backupHTTPResponse(request, http.StatusOK, map[string]any{"data": map[string]any{
				"enabled": true, "scheduleEnabled": true, "intervalHours": 24, "retentionCount": 7,
				"endpoint": "http://minio.local:9000", "bucket": "backups", "prefix": "cp", "region": "us-east-1",
				"forcePathStyle": true, "encryptionAlgorithm": "AES-256-GCM",
			}})
		case http.MethodPut:
			if err := json.NewDecoder(request.Body).Decode(&putBody); err != nil {
				return nil, err
			}
			return backupHTTPResponse(request, http.StatusOK, map[string]any{"data": map[string]any{
				"enabled": true, "scheduleEnabled": true, "intervalHours": 6, "retentionCount": 7,
				"endpoint": "http://minio.local:9000", "bucket": "backups", "prefix": "cp", "region": "us-east-1",
				"forcePathStyle": true, "encryptionAlgorithm": "AES-256-GCM",
			}})
		default:
			return backupHTTPResponse(request, http.StatusMethodNotAllowed, nil)
		}
	}))
	args := []string{"config", "set", "--interval-hours", "6", "--passphrase", "super-secret-passphrase"}
	if err := runBackup(context.Background(), args, rt); err != nil {
		t.Fatalf("runBackup returned error: %v stderr=%s", err, errBuf.String())
	}
	if putBody["intervalHours"] != float64(6) || putBody["bucket"] != "backups" || putBody["endpoint"] != "http://minio.local:9000" {
		t.Fatalf("unexpected merged update body: %v", putBody)
	}
	if putBody["encryptionPassphrase"] != "super-secret-passphrase" {
		t.Fatalf("passphrase was not forwarded: %v", putBody)
	}
	if strings.Contains(out.String(), "super-secret-passphrase") {
		t.Fatal("output leaked the encryption passphrase")
	}
}

func TestBackupConfigSetRedactsSecretsFromAPIErrors(t *testing.T) {
	t.Setenv("SOHA_SERVER", "http://soha.test")
	t.Setenv("SOHA_TOKEN", "token")
	const (
		accessKeyID = "AKIAEXAMPLESECRET"
		secretKey   = "secret-access-value"
		passphrase  = "backup-passphrase-value"
	)
	rt, _, _ := backupTestRuntime(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodGet {
			return backupHTTPResponse(request, http.StatusOK, map[string]any{"data": map[string]any{}})
		}
		return backupHTTPResponse(request, http.StatusBadRequest, map[string]any{"error": map[string]any{
			"code":    "invalid_argument",
			"message": "rejected " + accessKeyID + " " + secretKey + " " + passphrase,
		}})
	}))
	err := runBackup(context.Background(), []string{
		"config", "set", "--endpoint", "https://s3.example.com", "--bucket", "backups",
		"--access-key-id", accessKeyID, "--secret-access-key", secretKey, "--passphrase", passphrase,
	}, rt)
	if err == nil {
		t.Fatal("expected API error")
	}
	for _, secret := range []string{accessKeyID, secretKey, passphrase} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked secret %q: %v", secret, err)
		}
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error did not mark redacted values: %v", err)
	}
}

func TestBackupRestoreRequiresMatchingConfirmation(t *testing.T) {
	t.Setenv("SOHA_SERVER", "http://soha.test")
	t.Setenv("SOHA_TOKEN", "token")
	called := false
	rt, _, _ := backupTestRuntime(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		called = true
		return backupHTTPResponse(request, http.StatusOK, nil)
	}))
	err := runBackup(context.Background(), []string{"restore", "bk_1", "--confirm", "other"}, rt)
	if !isUsageError(err) {
		t.Fatalf("error = %v, want usage error", err)
	}
	if called {
		t.Fatal("confirmation mismatch must not call the API")
	}
}

func TestBackupRestoreSendsDryRun(t *testing.T) {
	t.Setenv("SOHA_SERVER", "http://soha.test")
	t.Setenv("SOHA_TOKEN", "token")
	var method, path string
	var body map[string]any
	rt, out, errBuf := backupTestRuntime(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		method, path = request.Method, request.URL.Path
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			return nil, err
		}
		return backupHTTPResponse(request, http.StatusOK, map[string]any{"data": map[string]any{
			"backupId": "bk_1", "dryRun": true, "verifiedIntegrity": true, "restoredTables": []string{"settings", "roles"},
		}})
	}))
	args := []string{"restore", "bk_1", "--confirm", "bk_1", "--dry-run", "--output", "json"}
	if err := runBackup(context.Background(), args, rt); err != nil {
		t.Fatalf("runBackup returned error: %v stderr=%s", err, errBuf.String())
	}
	if method != http.MethodPost || path != "/api/v1/settings/backups/bk_1/restore" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["confirmBackupId"] != "bk_1" || body["dryRun"] != true {
		t.Fatalf("unexpected restore body: %v", body)
	}
	if !strings.Contains(out.String(), `"verifiedIntegrity": true`) {
		t.Fatalf("unexpected output: %s", out.String())
	}
}

func TestBackupDeleteUsesRecordPath(t *testing.T) {
	t.Setenv("SOHA_SERVER", "http://soha.test")
	t.Setenv("SOHA_TOKEN", "token")
	var method, path string
	rt, out, errBuf := backupTestRuntime(roundTripFunc(func(request *http.Request) (*http.Response, error) {
		method, path = request.Method, request.URL.Path
		return backupHTTPResponse(request, http.StatusNoContent, nil)
	}))
	if err := runBackup(context.Background(), []string{"delete", "bk_1"}, rt); err != nil {
		t.Fatalf("runBackup returned error: %v stderr=%s", err, errBuf.String())
	}
	if method != http.MethodDelete || path != "/api/v1/settings/backups/bk_1" {
		t.Fatalf("request = %s %s", method, path)
	}
	if !strings.Contains(out.String(), "deleted bk_1") {
		t.Fatalf("unexpected output: %s", out.String())
	}
}

func TestBackupListValidatesLimit(t *testing.T) {
	rt, _, _ := backupTestRuntime(roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid limit must not call the API")
		return nil, nil
	}))
	if err := runBackup(context.Background(), []string{"list", "--limit", "0"}, rt); !isUsageError(err) {
		t.Fatalf("error = %v, want usage error", err)
	}
}
