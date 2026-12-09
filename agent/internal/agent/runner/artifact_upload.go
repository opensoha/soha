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
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

const artifactUploadPath = "/api/v1/delivery/artifact-uploads/"
const maxArtifactUploadBytes = 2 << 30
const maxTestReportUploadBytes = 4 << 20

var chunkUploadThreshold int64 = 16 << 20
var chunkUploadPartSize int64 = 8 << 20

func UploadArtifactWithTicket(ctx context.Context, client *sohaapi.Client, taskID, callbackToken, artifactKind, relPath, contentType, filePath string) (sohaapi.DeliveryArtifactUploadTicket, error) {
	return uploadArtifactWithTicket(ctx, client, taskID, callbackToken, artifactKind, relPath, contentType, filePath, nil)
}

func uploadArtifactWithTicket(ctx context.Context, client *sohaapi.Client, taskID, callbackToken, artifactKind, relPath, contentType, filePath string, root *os.Root) (sohaapi.DeliveryArtifactUploadTicket, error) {
	return uploadFileWithTicket(ctx, client, taskID, filePath, root, sohaapi.DeliveryArtifactUploadTicketRequest{
		CallbackToken: callbackToken, ArtifactKind: artifactKind, RelativePath: relPath, ContentType: contentType,
	})
}

func uploadBuildArtifactWithTicket(ctx context.Context, client *sohaapi.Client, task ExecutionTask, root *os.Root, relativePath, contentType, storageIntegrationID string, fileMetadata map[string]string) (sohaapi.DeliveryArtifactUploadTicket, error) {
	return uploadFileWithTicket(ctx, client, task.ID, relativePath, root, sohaapi.DeliveryArtifactUploadTicketRequest{
		CallbackToken: task.CallbackToken, ArtifactKind: "package_file", RelativePath: relativePath, ContentType: contentType,
		StorageIntegrationID: storageIntegrationID, FileMetadata: fileMetadata,
	})
}

func uploadFileWithTicket(ctx context.Context, client *sohaapi.Client, taskID, filePath string, root *os.Root, input sohaapi.DeliveryArtifactUploadTicketRequest) (sohaapi.DeliveryArtifactUploadTicket, error) {
	var empty sohaapi.DeliveryArtifactUploadTicket
	clean, err := cleanUploadPath(input.RelativePath)
	if err != nil {
		return empty, err
	}
	if client == nil || strings.TrimSpace(taskID) == "" || strings.TrimSpace(input.CallbackToken) == "" {
		return empty, errors.New("artifact upload requires a control plane client, task ID and callback token")
	}
	baseURL, httpClient, err := artifactUploadClient(client)
	if err != nil {
		return empty, err
	}
	limit := int64(maxArtifactUploadBytes)
	if input.ArtifactKind == "test_report" {
		limit = maxTestReportUploadBytes
	}
	file, size, err := openArtifactUploadFile(filePath, root, limit)
	if err != nil {
		return empty, err
	}
	defer func() { _ = file.Close() }()

	input.RelativePath, input.MaxBytes = clean, max(1, size)
	partSize := chunkUploadPartSize
	if input.ArtifactKind != "test_report" && size > chunkUploadThreshold {
		if partSize < 1 || partSize > 64<<20 || size > partSize*1000 {
			return empty, errors.New("artifact cannot be sent within the chunk size or count limit")
		}
		input.UploadMode = "chunked"
		input.ExpectedPartCount = int((size + partSize - 1) / partSize)
	}
	ticket, err := requestArtifactTicket(ctx, httpClient, baseURL, taskID, input)
	if err != nil {
		return empty, err
	}
	if input.StorageIntegrationID != "" && input.StorageIntegrationID != ticket.StorageIntegrationID {
		return empty, errors.New("artifact upload ticket did not use the requested storage integration")
	}
	if input.UploadMode == "chunked" {
		return uploadChunkedArtifactFile(ctx, httpClient, baseURL, taskID, clean, ticket, file, size, partSize, input.ExpectedPartCount)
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

func artifactTicketPath(ticket sohaapi.DeliveryArtifactUploadTicket, taskID, relativePath string, size int64) (string, error) {
	expectedPath := artifactUploadPath + url.PathEscape(ticket.ID)
	if ticket.ID == "" || ticket.ID == "." || ticket.ID == ".." || ticket.UploadURL != expectedPath ||
		ticket.UploadToken == "" || ticket.Status != "issued" || ticket.ExecutionTaskID != taskID ||
		ticket.RelativePath != relativePath || ticket.MaxBytes < size {
		return "", errors.New("control plane returned an invalid artifact upload ticket")
	}
	return expectedPath, nil
}

func uploadArtifactFile(ctx context.Context, client *http.Client, base, taskID, relativePath string, ticket sohaapi.DeliveryArtifactUploadTicket, file io.Reader, size int64) (sohaapi.DeliveryArtifactUploadTicket, error) {
	endpoint, err := artifactTicketPath(ticket, taskID, relativePath, size)
	if err != nil {
		return sohaapi.DeliveryArtifactUploadTicket{}, err
	}
	if ticket.UploadMode != "" && ticket.UploadMode != "single" {
		return sohaapi.DeliveryArtifactUploadTicket{}, errors.New("control plane returned an invalid single artifact upload mode")
	}
	hash := sha256.New()
	completed, err := sendArtifactUploadBody(ctx, client, http.MethodPut, base+endpoint, ticket.UploadToken, io.TeeReader(file, hash), size, 64<<10)
	return verifyArtifactUploadCompletion(ticket, completed, hex.EncodeToString(hash.Sum(nil)), size, err)
}

func uploadChunkedArtifactFile(ctx context.Context, client *http.Client, base, taskID, relativePath string, ticket sohaapi.DeliveryArtifactUploadTicket, file io.Reader, size, partSize int64, count int) (sohaapi.DeliveryArtifactUploadTicket, error) {
	var empty sohaapi.DeliveryArtifactUploadTicket
	endpoint, err := artifactTicketPath(ticket, taskID, relativePath, size)
	if err != nil {
		return empty, err
	}
	if ticket.UploadMode != "chunked" || ticket.ExpectedPartCount != count {
		return empty, errors.New("control plane returned an invalid chunked artifact upload ticket")
	}
	chunkClient := *client
	chunkClient.Timeout = 5 * time.Minute
	// Each response can include all recorded staging parts.
	const maxChunkResponseBytes = 1 << 20
	hash := sha256.New()
	stream := io.TeeReader(file, hash)
	for part, remaining := 1, size; part <= count; part++ {
		length := min(remaining, partSize)
		partURL := fmt.Sprintf("%s%s/parts/%d", base, endpoint, part)
		updated, err := sendArtifactUploadBody(ctx, &chunkClient, http.MethodPut, partURL, ticket.UploadToken, stream, length, maxChunkResponseBytes)
		if err != nil {
			return empty, err
		}
		if updated.ID != ticket.ID || updated.Status != "issued" {
			return empty, errors.New("control plane did not record the artifact upload part")
		}
		remaining -= length
	}
	completed, err := sendArtifactUploadBody(ctx, &chunkClient, http.MethodPost, base+endpoint+"/complete", ticket.UploadToken, nil, 0, maxChunkResponseBytes)
	return verifyArtifactUploadCompletion(ticket, completed, hex.EncodeToString(hash.Sum(nil)), size, err)
}

func sendArtifactUploadBody(ctx context.Context, client *http.Client, method, endpoint, token string, reader io.Reader, size, responseLimit int64) (sohaapi.DeliveryArtifactUploadTicket, error) {
	var body io.ReadCloser = http.NoBody
	var stream *artifactRequestBody
	if size > 0 {
		stream = &artifactRequestBody{reader: io.LimitedReader{R: reader, N: size}}
		body = stream
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return sohaapi.DeliveryArtifactUploadTicket{}, err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	result, err := sendArtifactUploadRequestWithLimit(client, req, responseLimit)
	if stream != nil {
		// HTTP can return an early response while the transport is still reading the file.
		_ = stream.Close()
		if err == nil && stream.reader.N != 0 {
			return result, io.ErrShortWrite
		}
	}
	return result, err
}

type artifactRequestBody struct {
	mu     sync.Mutex
	reader io.LimitedReader
	closed bool
}

func (body *artifactRequestBody) Read(dst []byte) (int, error) {
	body.mu.Lock()
	defer body.mu.Unlock()
	if body.closed {
		return 0, io.ErrClosedPipe
	}
	return body.reader.Read(dst)
}

func (body *artifactRequestBody) Close() error {
	body.mu.Lock()
	defer body.mu.Unlock()
	body.closed = true
	return nil
}

func verifyArtifactUploadCompletion(ticket, completed sohaapi.DeliveryArtifactUploadTicket, digest string, size int64, err error) (sohaapi.DeliveryArtifactUploadTicket, error) {
	var empty sohaapi.DeliveryArtifactUploadTicket
	if err != nil {
		return empty, err
	}
	if completed.ID != ticket.ID || completed.ArtifactID == "" || completed.Status != "completed" || completed.SizeBytes != size || completed.Sha256 != digest {
		return empty, errors.New("artifact upload digest, size or completion status did not match")
	}
	return completed, nil
}

func sendArtifactUploadRequest(client *http.Client, req *http.Request) (sohaapi.DeliveryArtifactUploadTicket, error) {
	return sendArtifactUploadRequestWithLimit(client, req, 64<<10)
}

func sendArtifactUploadRequestWithLimit(client *http.Client, req *http.Request, maxResponseBytes int64) (sohaapi.DeliveryArtifactUploadTicket, error) {
	var result sohaapi.DeliveryArtifactUploadTicketEnvelope
	req.Header.Set("Accept", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return result.Data, fmt.Errorf("send artifact upload request: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return result.Data, fmt.Errorf("artifact upload request returned HTTP %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return result.Data, fmt.Errorf("read artifact upload response: %w", err)
	}
	if int64(len(raw)) > maxResponseBytes {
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
