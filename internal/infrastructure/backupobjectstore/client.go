package backupobjectstore

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	s3Service          = "s3"
	defaultRegion      = "us-east-1"
	maxResponseBytes   = 256 << 20
	emptyPayloadSHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
)

var errUnreachable = errors.New("object storage endpoint is unreachable")

var fallbackHTTPClient = &http.Client{Timeout: 2 * time.Minute}

type Client struct {
	HTTPClient *http.Client
	Now        func() time.Time
}

func New(httpClient *http.Client) *Client {
	return &Client{HTTPClient: httpClient}
}

func (c *Client) Put(ctx context.Context, cfg domainbackup.ObjectStoreConfig, key string, data []byte) error {
	status, _, err := c.do(ctx, http.MethodPut, cfg, key, data)
	if err != nil {
		return err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return fmt.Errorf("upload backup object: object storage returned HTTP %d", status)
	}
	return nil
}

func (c *Client) Get(ctx context.Context, cfg domainbackup.ObjectStoreConfig, key string) ([]byte, error) {
	status, body, err := c.do(ctx, http.MethodGet, cfg, key, nil)
	if err != nil {
		return nil, err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("download backup object: object storage returned HTTP %d", status)
	}
	return body, nil
}

func (c *Client) Delete(ctx context.Context, cfg domainbackup.ObjectStoreConfig, key string) error {
	status, _, err := c.do(ctx, http.MethodDelete, cfg, key, nil)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return nil
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return fmt.Errorf("delete backup object: object storage returned HTTP %d", status)
	}
	return nil
}

func (c *Client) Probe(ctx context.Context, cfg domainbackup.ObjectStoreConfig) (domainbackup.ProbeResult, error) {
	result := domainbackup.ProbeResult{}
	status, _, err := c.do(ctx, http.MethodHead, cfg, "", nil)
	if err != nil {
		if errors.Is(err, errUnreachable) {
			result.Message = "object storage endpoint is unreachable"
			return result, nil
		}
		return result, err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		result.Reachable = true
		result.Message = fmt.Sprintf("object storage bucket is not accessible (HTTP %d)", status)
		return result, nil
	}
	result.Reachable = true
	result.BucketAccessible = true

	probeKey := probeObjectKey(cfg.Prefix)
	if err := c.Put(ctx, cfg, probeKey, []byte("soha-backup-probe")); err != nil {
		result.Message = "object storage bucket is readable but not writable"
		return result, nil
	}
	result.WriteVerified = true
	_ = c.Delete(ctx, cfg, probeKey)
	result.Message = "object storage bucket is reachable and writable"
	return result, nil
}

func (c *Client) do(ctx context.Context, method string, cfg domainbackup.ObjectStoreConfig, key string, body []byte) (int, []byte, error) {
	target, canonicalURI, err := objectURL(cfg, key)
	if err != nil {
		return 0, nil, err
	}
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: build object storage request", apperrors.ErrInvalidArgument)
	}
	if len(body) > 0 {
		request.Header.Set("Content-Type", "application/octet-stream")
	}
	request.Host = strings.ToLower(target.Host)
	now := c.now()
	payloadHash := sha256Hex(body)
	authorization := signRequest(request, method, canonicalURI, payloadHash, cfg, now)
	request.Header.Set("x-amz-content-sha256", payloadHash)
	request.Header.Set("x-amz-date", now.UTC().Format(amzDateLayout))
	request.Header.Set("Authorization", authorization)

	client := c.HTTPClient
	if client == nil {
		client = fallbackHTTPClient
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %v", errUnreachable, err)
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return 0, nil, fmt.Errorf("read object storage response: %w", err)
	}
	if int64(len(raw)) > maxResponseBytes {
		return 0, nil, fmt.Errorf("object storage response exceeds %d bytes", maxResponseBytes)
	}
	return response.StatusCode, raw, nil
}

func (c *Client) now() time.Time {
	if c != nil && c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func objectURL(cfg domainbackup.ObjectStoreConfig, key string) (*url.URL, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(cfg.Endpoint))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, "", fmt.Errorf("%w: object storage endpoint must be an HTTP(S) URL", apperrors.ErrInvalidArgument)
	}
	bucket := strings.TrimSpace(cfg.Bucket)
	if bucket == "" {
		return nil, "", fmt.Errorf("%w: object storage bucket is required", apperrors.ErrInvalidArgument)
	}
	cleanKey := strings.TrimLeft(strings.TrimSpace(key), "/")
	host := strings.ToLower(parsed.Host)
	path := strings.TrimRight(parsed.Path, "/")
	if cfg.ForcePathStyle {
		path += "/" + bucket
	} else {
		host = bucket + "." + parsed.Host
	}
	if cleanKey != "" {
		path += "/" + cleanKey
	}
	if path == "" {
		path = "/"
	}
	encoded := encodeS3Path(path)
	target := &url.URL{Scheme: parsed.Scheme, Host: host, Path: path, RawPath: encoded}
	return target, encoded, nil
}

const (
	amzDateLayout   = "20060102T150405Z"
	shortDateLayout = "20060102"
)

func signRequest(request *http.Request, method, canonicalURI, payloadHash string, cfg domainbackup.ObjectStoreConfig, now time.Time) string {
	amzDate := now.UTC().Format(amzDateLayout)
	shortDate := now.UTC().Format(shortDateLayout)
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = defaultRegion
	}
	canonicalHeaders := "host:" + request.Host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		method,
		canonicalURI,
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	scope := shortDate + "/" + region + "/" + s3Service + "/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")
	key := signingKey(cfg.SecretAccessKey, shortDate, region, s3Service)
	signature := hex.EncodeToString(hmacSHA256(key, []byte(stringToSign)))
	return "AWS4-HMAC-SHA256 Credential=" + strings.TrimSpace(cfg.AccessKeyID) + "/" + scope +
		", SignedHeaders=" + signedHeaders + ", Signature=" + signature
}

func signingKey(secret, date, region, service string) []byte {
	key := hmacSHA256([]byte("AWS4"+secret), []byte(date))
	key = hmacSHA256(key, []byte(region))
	key = hmacSHA256(key, []byte(service))
	return hmacSHA256(key, []byte("aws4_request"))
}

func hmacSHA256(key, data []byte) []byte {
	hash := hmac.New(sha256.New, key)
	_, _ = hash.Write(data)
	return hash.Sum(nil)
}

func sha256Hex(data []byte) string {
	if len(data) == 0 {
		return emptyPayloadSHA256
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func encodeS3Path(path string) string {
	var builder strings.Builder
	builder.Grow(len(path) + 8)
	for index := 0; index < len(path); index++ {
		char := path[index]
		if char == '/' || isS3Unreserved(char) {
			builder.WriteByte(char)
			continue
		}
		const hexDigits = "0123456789ABCDEF"
		builder.WriteByte('%')
		builder.WriteByte(hexDigits[char>>4])
		builder.WriteByte(hexDigits[char&0x0f])
	}
	return builder.String()
}

func isS3Unreserved(char byte) bool {
	return (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
		(char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' || char == '~'
}

func probeObjectKey(prefix string) string {
	normalized := strings.Trim(strings.TrimSpace(prefix), "/")
	suffix := make([]byte, 8)
	_, _ = rand.Read(suffix)
	name := ".probe-" + hex.EncodeToString(suffix)
	if normalized == "" {
		return name
	}
	return normalized + "/" + name
}
