package backupobjectstore

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func response(request *http.Request, status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{},
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    request,
	}
}

func testConfig() domainbackup.ObjectStoreConfig {
	return domainbackup.ObjectStoreConfig{
		Endpoint:        "https://minio.example.com",
		Bucket:          "soha-backups",
		Prefix:          "control-plane",
		Region:          "us-east-1",
		ForcePathStyle:  true,
		AccessKeyID:     "AKIAEXAMPLE123456",
		SecretAccessKey: "secret-access-key",
	}
}

func newTestClient(transport roundTripFunc, now time.Time) *Client {
	return &Client{
		HTTPClient: &http.Client{Transport: transport},
		Now:        func() time.Time { return now },
	}
}

func TestPutSignsRequestAndUploadsObject(t *testing.T) {
	var captured *http.Request
	client := newTestClient(func(request *http.Request) (*http.Response, error) {
		captured = request
		return response(request, http.StatusOK, nil), nil
	}, time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	if err := client.Put(context.Background(), testConfig(), "control-plane/bk_1.sohabkp", []byte("payload")); err != nil {
		t.Fatalf("Put returned error: %v", err)
	}
	if captured == nil {
		t.Fatal("request was not sent")
	}
	if captured.Method != http.MethodPut || captured.URL.Path != "/soha-backups/control-plane/bk_1.sohabkp" {
		t.Fatalf("unexpected request target: %s %s", captured.Method, captured.URL.Path)
	}
	auth := captured.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKIAEXAMPLE123456/20261130/us-east-1/s3/aws4_request") {
		t.Fatalf("unexpected Authorization header: %q", auth)
	}
	if got := captured.Header.Get("x-amz-date"); got != "20261130T120000Z" {
		t.Fatalf("x-amz-date = %q", got)
	}
	if got := captured.Header.Get("x-amz-content-sha256"); got != sha256Hex([]byte("payload")) {
		t.Fatalf("x-amz-content-sha256 = %q", got)
	}
}

func TestGetReturnsObjectBytes(t *testing.T) {
	client := newTestClient(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", request.Method)
		}
		return response(request, http.StatusOK, []byte("backup-bytes")), nil
	}, time.Now().UTC())
	data, err := client.Get(context.Background(), testConfig(), "control-plane/bk_1.sohabkp")
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if string(data) != "backup-bytes" {
		t.Fatalf("data = %q", data)
	}
}

func TestDeleteTreatsNotFoundAsSuccess(t *testing.T) {
	client := newTestClient(func(request *http.Request) (*http.Response, error) {
		return response(request, http.StatusNotFound, nil), nil
	}, time.Now().UTC())
	if err := client.Delete(context.Background(), testConfig(), "control-plane/missing.sohabkp"); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
}

func TestDeleteReportsUnexpectedStatus(t *testing.T) {
	client := newTestClient(func(request *http.Request) (*http.Response, error) {
		return response(request, http.StatusInternalServerError, nil), nil
	}, time.Now().UTC())
	if err := client.Delete(context.Background(), testConfig(), "control-plane/bk_1.sohabkp"); err == nil {
		t.Fatal("expected an error for HTTP 500")
	}
}

func TestProbeVerifiesBucketWritability(t *testing.T) {
	var mu sync.Mutex
	var methods []string
	client := newTestClient(func(request *http.Request) (*http.Response, error) {
		mu.Lock()
		methods = append(methods, request.Method)
		mu.Unlock()
		switch request.Method {
		case http.MethodHead, http.MethodPut:
			return response(request, http.StatusOK, nil), nil
		case http.MethodDelete:
			return response(request, http.StatusNoContent, nil), nil
		default:
			return response(request, http.StatusMethodNotAllowed, nil), nil
		}
	}, time.Now().UTC())
	result, err := client.Probe(context.Background(), testConfig())
	if err != nil {
		t.Fatalf("Probe returned error: %v", err)
	}
	if !result.Reachable || !result.BucketAccessible || !result.WriteVerified {
		t.Fatalf("unexpected probe result: %+v", result)
	}
	if len(methods) != 3 {
		t.Fatalf("methods = %v, want HEAD, PUT, DELETE", methods)
	}
}

func TestProbeReportsUnreachableEndpoint(t *testing.T) {
	client := newTestClient(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	}, time.Now().UTC())
	result, err := client.Probe(context.Background(), testConfig())
	if err != nil {
		t.Fatalf("Probe returned error: %v", err)
	}
	if result.Reachable || result.Message == "" {
		t.Fatalf("unexpected probe result: %+v", result)
	}
}

func TestSignRequestIsDeterministic(t *testing.T) {
	config := testConfig()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	request, err := http.NewRequest(http.MethodGet, "https://minio.example.com/soha-backups/control-plane/bk_1.sohabkp", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Host = "minio.example.com"
	first := signRequest(request, http.MethodGet, "/soha-backups/control-plane/bk_1.sohabkp", emptyPayloadSHA256, config, now)
	second := signRequest(request, http.MethodGet, "/soha-backups/control-plane/bk_1.sohabkp", emptyPayloadSHA256, config, now)
	if first != second {
		t.Fatal("SigV4 signature is not deterministic")
	}
	changed := signRequest(request, http.MethodGet, "/soha-backups/control-plane/bk_1.sohabkp", sha256Hex([]byte("x")), config, now)
	if changed == first {
		t.Fatal("signature must change with the payload hash")
	}
}

func TestObjectURLUsesVirtualHostWhenNotPathStyle(t *testing.T) {
	config := testConfig()
	config.ForcePathStyle = false
	target, canonical, err := objectURL(config, "control-plane/bk 1.sohabkp")
	if err != nil {
		t.Fatalf("objectURL returned error: %v", err)
	}
	if target.Host != "soha-backups.minio.example.com" {
		t.Fatalf("host = %q", target.Host)
	}
	if canonical != "/control-plane/bk%201.sohabkp" {
		t.Fatalf("canonical URI = %q", canonical)
	}
}
