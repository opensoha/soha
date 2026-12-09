package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

const artifactUploadPath = "/api/v1/delivery/artifact-uploads/"
const maxArtifactUploadBytes = 32 << 20
const maxTestReportUploadBytes = 4 << 20

func UploadArtifactWithTicket(ctx context.Context, client *sohaapi.Client, taskID, callbackToken, artifactKind, relPath, contentType, filePath string) (sohaapi.DeliveryArtifactUploadTicket, error) {
	return uploadArtifactWithTicket(ctx, client, taskID, callbackToken, artifactKind, relPath, contentType, filePath, nil)
}

func uploadArtifactWithTicket(ctx context.Context, client *sohaapi.Client, taskID, callbackToken, artifactKind, relPath, contentType, filePath string, root *os.Root) (sohaapi.DeliveryArtifactUploadTicket, error) {
	var empty sohaapi.DeliveryArtifactUploadTicket
	clean, err := cleanUploadPath(relPath)
	if err != nil {
		return empty, err
	}
	if client == nil || strings.TrimSpace(taskID) == "" || strings.TrimSpace(callbackToken) == "" {
		return empty, errors.New("artifact upload requires a control plane client, task ID and callback token")
	}
	baseURL, httpClient, err := artifactUploadClient(client)
	if err != nil {
		return empty, err
	}
	limit := int64(maxArtifactUploadBytes)
	if artifactKind == "test_report" {
		limit = maxTestReportUploadBytes
	}
	file, size, err := openArtifactUploadFile(filePath, root, limit)
	if err != nil {
		return empty, err
	}
	defer file.Close()

	ticket, err := requestArtifactTicket(ctx, httpClient, baseURL, taskID, sohaapi.DeliveryArtifactUploadTicketRequest{
		CallbackToken: callbackToken, ArtifactKind: artifactKind, RelativePath: clean, ContentType: contentType, MaxBytes: max(1, size),
	})
	if err != nil {
		return empty, err
	}
	return uploadArtifactFile(ctx, httpClient, baseURL, taskID, clean, ticket, file, size)
}

func openArtifactUploadFile(filePath string, root *os.Root, limit int64) (*os.File, int64, error) {
	stat, open := os.Lstat, os.OpenFile
	if root != nil {
		stat, open = root.Lstat, root.OpenFile
	}
	info, err := stat(filePath)
	if err != nil {
		return nil, 0, fmt.Errorf("stat artifact file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("artifact must be a regular file")
	}
	file, err := open(filePath, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, fmt.Errorf("open artifact file: %w", err)
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Size() > limit {
		_ = file.Close()
		return nil, 0, errors.New("artifact file changed or exceeds the upload size limit")
	}
	return file, opened.Size(), nil
}

func cleanUploadPath(rel string) (string, error) {
	if strings.TrimSpace(rel) == "" || len(rel) > 256 || !utf8.ValidString(rel) || path.IsAbs(rel) ||
		strings.ContainsRune(rel, '\\') || strings.IndexFunc(rel, unicode.IsControl) >= 0 ||
		len(rel) >= 2 && rel[1] == ':' ||
		slices.Contains(strings.Split(rel, "/"), "..") {
		return "", errors.New("invalid artifact relative path")
	}
	clean := path.Clean(rel)
	if clean == "." {
		return "", errors.New("artifact relative path must name a file")
	}
	return clean, nil
}

func artifactUploadClient(client *sohaapi.Client) (string, *http.Client, error) {
	baseURL := strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(client.BaseURL), "/"), "/api/v1")
	base, err := url.Parse(baseURL)
	if err != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") ||
		base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return "", nil, errors.New("invalid control plane URL for artifact upload")
	}
	httpClient := http.Client{}
	if client.HTTPClient != nil {
		httpClient = *client.HTTPClient
	}
	if httpClient.Timeout <= 0 {
		httpClient.Timeout = time.Minute
	}
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return baseURL, &httpClient, nil
}

func requestArtifactTicket(ctx context.Context, client *http.Client, base, taskID string, input sohaapi.DeliveryArtifactUploadTicketRequest) (sohaapi.DeliveryArtifactUploadTicket, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return sohaapi.DeliveryArtifactUploadTicket{}, err
	}
	endpoint := base + "/api/v1/delivery/execution-tasks/" + url.PathEscape(taskID) + "/artifact-upload-tickets"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return sohaapi.DeliveryArtifactUploadTicket{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	return sendArtifactUploadRequest(client, req)
}

func uploadArtifactFile(ctx context.Context, client *http.Client, base, taskID, relativePath string, ticket sohaapi.DeliveryArtifactUploadTicket, file io.Reader, size int64) (sohaapi.DeliveryArtifactUploadTicket, error) {
	var empty sohaapi.DeliveryArtifactUploadTicket
	expectedPath := artifactUploadPath + url.PathEscape(ticket.ID)
	if ticket.ID == "" || ticket.UploadURL != expectedPath || ticket.UploadToken == "" || ticket.Status != "issued" ||
		ticket.ExecutionTaskID != taskID || ticket.RelativePath != relativePath || ticket.MaxBytes < size {
		return empty, errors.New("control plane returned an invalid artifact upload ticket")
	}
	hash := sha256.New()
	var body io.Reader = http.NoBody
	if size > 0 {
		body = io.TeeReader(io.LimitReader(file, size), hash)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, base+expectedPath, body)
	if err != nil {
		return empty, err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+ticket.UploadToken)
	completed, err := sendArtifactUploadRequest(client, req)
	if err != nil {
		return empty, err
	}
	if completed.ID != ticket.ID || completed.ArtifactID == "" || completed.Status != "completed" || completed.SizeBytes != size ||
		completed.Sha256 != hex.EncodeToString(hash.Sum(nil)) {
		return empty, errors.New("artifact upload digest, size or completion status did not match")
	}
	return completed, nil
}

func sendArtifactUploadRequest(client *http.Client, req *http.Request) (sohaapi.DeliveryArtifactUploadTicket, error) {
	var result sohaapi.DeliveryArtifactUploadTicketEnvelope
	req.Header.Set("Accept", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return result.Data, fmt.Errorf("send artifact upload request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return result.Data, fmt.Errorf("artifact upload request returned HTTP %d", response.StatusCode)
	}
	const maxResponseBytes = 64 * 1024
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return result.Data, fmt.Errorf("read artifact upload response: %w", err)
	}
	if len(raw) > maxResponseBytes {
		return result.Data, errors.New("artifact upload response exceeds size limit")
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return result.Data, fmt.Errorf("decode artifact upload response: %w", err)
	}
	return result.Data, nil
}

func testPlanReportPaths(raw any) ([]string, error) {
	var paths []string
	switch value := raw.(type) {
	case nil:
		return nil, nil
	case []string:
		paths = value
	case []any:
		for _, item := range value {
			relative, ok := item.(string)
			if !ok {
				return nil, errors.New("test plan reportPaths must contain paths")
			}
			paths = append(paths, relative)
		}
	default:
		return nil, errors.New("test plan reportPaths must be a list")
	}
	cleaned := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, relative := range paths {
		clean, err := cleanUploadPath(relative)
		if err != nil {
			return nil, err
		}
		if !seen[clean] {
			cleaned = append(cleaned, clean)
			seen[clean] = true
		}
	}
	return cleaned, nil
}

func (r *Runner) uploadTestPlanReports(ctx context.Context, task ExecutionTask, workspace taskCommandWorkspace, payload map[string]any) error {
	client := r.apiClient()
	contentType := testReportContentType(stringMapValue(task.Payload, "reportFormat"))
	var uploaded []map[string]any
	var uploadErr error
	for _, relative := range workspace.reportPaths {
		if ctx.Err() != nil {
			break
		}
		ticket, err := uploadArtifactWithTicket(ctx, client, task.ID, task.CallbackToken, "test_report", relative, contentType, relative, workspace.reportRoot)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			uploadErr = errors.Join(uploadErr, fmt.Errorf("upload test report %q: %w", relative, err))
			continue
		}
		if len(uploaded) == 0 {
			payload["reportUploadTicketId"], payload["reportArtifactId"] = ticket.ID, ticket.ArtifactID
			payload["uploadTicketId"] = ticket.ID
		}
		uploaded = append(uploaded, map[string]any{
			"relativePath": relative, "uploadTicketId": ticket.ID, "artifactId": ticket.ArtifactID,
			"sha256": ticket.Sha256, "sizeBytes": ticket.SizeBytes,
		})
	}
	if len(uploaded) != 0 {
		payload["uploadedReports"] = uploaded
	} else if uploadErr == nil && len(workspace.reportPaths) != 0 {
		uploadErr = errors.New("no declared test report files were found")
	}
	return uploadErr
}

func testReportContentType(format string) string {
	switch format {
	case "junit_xml":
		return "application/xml"
	case "soha_json":
		return "application/json"
	case "html_file":
		return "text/html"
	default:
		return "application/octet-stream"
	}
}
