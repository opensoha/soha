package runner

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

const (
	vmReleaseDigestFile = ".soha-release.sha256"
	vmPackageMaxBytes   = 2 << 30
	vmExtractMaxBytes   = 8 << 30
	vmExtractMaxEntries = 10000
	vmZipMetadataBytes  = 32 << 20
)

var (
	vmDeployAllowedRoots = []string{"/opt/soha/", "/srv/soha/", "/var/lib/soha/apps/", "/home/"}
	vmPathComponent      = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

type vmPackagePayload struct {
	DeployDir             string
	AgentID               string
	ArtifactID            string
	ArtifactPath          string
	ArtifactURL           string
	ArtifactSHA256        string
	ReleaseDirName        string
	PreviousReleaseDigest string
	KeepReleases          int
	UnpackCommand         string
	PreSwitchCommands     []string
	ReloadCommand         string
	HealthCheck           *sohaapi.VMHealthCheckSpec
}

type vmPackageResult struct {
	Effective, Verification, Previous, Observed, ReleaseDir, Message string
}

func (result vmPackageResult) callbackPayload() map[string]any {
	return map[string]any{
		"targetEffectiveStatus": result.Effective, "verificationStatus": result.Verification,
		"previousReleaseDigest": result.Previous, "observedReleaseDigest": result.Observed, "releaseDir": result.ReleaseDir,
		"errorMessage": result.Message, "logsSummary": result.Message,
	}
}

func (r *Runner) executeVMPackageTask(ctx context.Context, task ExecutionTask) {
	timeout := r.executionTaskTimeout(task)
	if timeout <= 0 || timeout > 30*time.Minute {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	payload, err := r.decodeVMPackageTask(task)
	result := vmPackageResult{Effective: "unchanged", Verification: "failed", Message: "invalid VM package task"}
	if task.TaskKind == "vm_package_probe" {
		result.Effective, result.Verification = "unknown", "unknown"
	}
	if err == nil {
		current, ok := r.callback(ctx, task, "running", nil)
		if !ok || current.CallbackToken != task.CallbackToken {
			return
		}
		switch current.Status {
		case "running":
			result = r.runVMPackageWithHeartbeat(ctx, cancel, task, payload)
		case "cancel_requested":
			result.Message = ""
			cancel()
		default:
			return
		}
	}
	status := "completed"
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		status = "callback_timeout"
	case errors.Is(ctx.Err(), context.Canceled):
		status = "canceled"
	case result.Verification != "passed" && task.TaskKind != "vm_package_probe" || result.Effective == "unknown":
		status = "failed"
	}
	r.finalCallback(ctx, task, status, result.callbackPayload())
	r.metrics.markOutcome(metricScopeExecution, status)
}

func (r *Runner) decodeVMPackageTask(task ExecutionTask) (vmPackagePayload, error) {
	var payload vmPackagePayload
	if task.ProviderKind != "vm_agent" || (task.TaskKind != "vm_package_deploy" && task.TaskKind != "vm_package_probe") {
		return payload, errors.New("unexpected VM package task")
	}
	raw, err := json.Marshal(task.Payload)
	if err != nil {
		return payload, err
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return payload, err
	}
	if payload.AgentID != "" && payload.AgentID != strings.TrimSpace(r.cfg.AgentID) {
		return payload, errors.New("VM package task has a different frozen agent")
	}
	if err := validateVMPackagePath(payload.DeployDir); err != nil {
		return payload, err
	}
	if !validVMPackageHealth(payload.HealthCheck) {
		return payload, errors.New("invalid VM package health check")
	}
	if task.TaskKind == "vm_package_deploy" {
		return payload, validateVMPackageDeploy(&payload)
	}
	payload.ArtifactSHA256 = vmPackageDigest(payload.ArtifactSHA256)
	return payload, nil
}

func validateVMPackageDeploy(payload *vmPackagePayload) error {
	payload.ArtifactSHA256 = vmPackageDigest(payload.ArtifactSHA256)
	if payload.ArtifactSHA256 == "" || !validVMReleaseName(payload.ReleaseDirName) || payload.KeepReleases < 0 || payload.KeepReleases > 50 {
		return errors.New("invalid VM package release identity")
	}
	if len(payload.PreSwitchCommands) > 20 || !validVMCommands(payload) {
		return errors.New("invalid VM package commands")
	}
	return nil
}

func validVMCommands(payload *vmPackagePayload) bool {
	commands := append(slices.Clone(payload.PreSwitchCommands), payload.UnpackCommand, payload.ReloadCommand)
	return !slices.ContainsFunc(commands, func(command string) bool {
		return len(command) > 4096 || strings.ContainsRune(command, 0)
	})
}

func validVMReleaseName(name string) bool {
	return len(name) <= 200 && vmPathComponent.MatchString(name) && !strings.HasPrefix(name, ".")
}

func validateVMPackagePath(dir string) error {
	if len(dir) > 240 || !strings.HasPrefix(dir, "/") || path.Clean(dir) != dir {
		return errors.New("invalid VM deploy directory")
	}
	for _, part := range strings.Split(strings.TrimPrefix(dir, "/"), "/") {
		if !vmPathComponent.MatchString(part) {
			return errors.New("invalid VM deploy directory component")
		}
	}
	for _, root := range vmDeployAllowedRoots {
		if strings.HasPrefix(dir, strings.TrimSuffix(root, "/")+"/") {
			return nil
		}
	}
	return errors.New("VM deploy directory is outside allowed roots")
}

func vmPackageDigest(raw string) string {
	digest := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "sha256:")
	if len(digest) != sha256.Size*2 {
		return ""
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return ""
	}
	return "sha256:" + digest
}

func (r *Runner) runVMPackageWithHeartbeat(ctx context.Context, stop context.CancelFunc, task ExecutionTask, payload vmPackagePayload) vmPackageResult {
	heartbeatCtx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				current, ok := r.callback(heartbeatCtx, task, "running", nil)
				if !ok || current.CallbackToken != task.CallbackToken || current.Status != "running" {
					if heartbeatCtx.Err() == nil {
						stop()
					}
					return
				}
			}
		}
	}()
	defer func() {
		cancel()
		<-stopped
	}()
	return r.runVMPackage(ctx, task.TaskKind, payload)
}

func openVMPackageRoot(dir string, create bool) (*os.Root, error) {
	if err := validateVMPackagePath(dir); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot("/")
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(dir, "/"), "/") {
		next, err := openVMPackageDir(root, part, create)
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

func openVMPackageDir(root *os.Root, part string, create bool) (*os.Root, error) {
	info, err := root.Lstat(part)
	if create && errors.Is(err, os.ErrNotExist) {
		if err := root.Mkdir(part, 0750); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		info, err = root.Lstat(part)
	}
	if err != nil || !info.IsDir() {
		return nil, errors.New("VM deploy directory or a parent is not a real directory")
	}
	next, err := root.OpenRoot(part)
	if err != nil {
		return nil, err
	}
	opened, err := next.Stat(".")
	// Recheck directory identity if the entry changed between Lstat and OpenRoot.
	if err != nil || !os.SameFile(info, opened) {
		_ = next.Close()
		return nil, errors.New("VM deploy directory changed while opening")
	}
	return next, nil
}

func (r *Runner) runVMPackage(ctx context.Context, kind string, payload vmPackagePayload) vmPackageResult {
	deploy := kind == "vm_package_deploy"
	result := vmPackageResult{Effective: "unknown", Verification: "unknown", Message: "current VM release could not be observed"}
	if deploy {
		result = vmPackageResult{Effective: "unchanged", Verification: "failed", Message: "VM deploy directory is unavailable"}
	}
	root, err := openVMPackageRoot(payload.DeployDir, deploy)
	if err != nil {
		return result
	}
	defer func() { _ = root.Close() }()
	previousDir, digest := vmCurrentRelease(root)
	if !deploy {
		if digest == "" {
			return result
		}
		result.Observed, result.ReleaseDir = digest, filepath.Join(payload.DeployDir, previousDir)
		result.Effective = "unchanged"
		if digest == payload.ArtifactSHA256 {
			result.Effective = "switched"
		}
		result.Verification, result.Message = r.verifyVMRelease(ctx, payload.HealthCheck, result.ReleaseDir, "", payload.DeployDir)
		return result
	}
	result.Previous = digest
	return r.deployVMPackage(ctx, root, payload, previousDir, result)
}

func vmCurrentRelease(root *os.Root) (string, string) {
	link, err := root.Readlink("current")
	if err != nil {
		return "", ""
	}
	if filepath.IsAbs(link) {
		link, err = filepath.Rel(root.Name(), link)
		if err != nil {
			return "", ""
		}
	}
	if filepath.Dir(link) != "releases" || !validVMReleaseName(filepath.Base(link)) {
		return "", ""
	}
	return link, vmReadReleaseDigest(root, link)
}

func vmReadReleaseDigest(root *os.Root, release string) string {
	for _, dir := range []string{"releases", release} {
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return ""
		}
	}
	marker := filepath.Join(release, vmReleaseDigestFile)
	info, err := root.Lstat(marker)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 128 {
		return ""
	}
	file, err := root.Open(marker)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, 128))
	if err != nil {
		return ""
	}
	return vmPackageDigest(string(data))
}

func (r *Runner) deployVMPackage(ctx context.Context, root *os.Root, payload vmPackagePayload, previousDir string, result vmPackageResult) vmPackageResult {
	if err := root.Mkdir("releases", 0750); err != nil && !errors.Is(err, os.ErrExist) {
		result.Message = "could not create VM releases directory"
		return result
	}
	info, err := root.Lstat("releases")
	if err != nil || !info.IsDir() {
		result.Message = "VM releases path is not a real directory"
		return result
	}
	stage := filepath.Join("releases", ".stage-"+rand.Text())
	if err := root.Mkdir(stage, 0700); err != nil {
		result.Message = "could not create VM package staging directory"
		return result
	}
	defer func() { _ = root.RemoveAll(stage) }()
	artifact := filepath.Join(stage, "artifact")
	release := filepath.Join("releases", payload.ReleaseDirName)
	if err := r.prepareVMRelease(ctx, root, payload, stage, artifact, release); err != nil {
		result.Message = err.Error()
		return result
	}
	if err := switchVMRelease(ctx, root, release); err != nil {
		result.Message = err.Error()
		return result
	}
	result.Effective, result.Observed = "switched", payload.ArtifactSHA256
	result.ReleaseDir = filepath.Join(payload.DeployDir, release)
	result.Verification, result.Message = r.verifySwitchedVMRelease(ctx, payload, result.ReleaseDir, filepath.Join(root.Name(), artifact))
	pruneVMReleases(root, previousDir, release, payload.KeepReleases)
	return result
}

func switchVMRelease(ctx context.Context, root *os.Root, release string) error {
	tempLink := ".current.tmp." + rand.Text()
	if err := root.Symlink(release, tempLink); err != nil {
		return errors.New("could not stage VM current symlink")
	}
	defer func() { _ = root.Remove(tempLink) }()
	if ctx.Err() != nil {
		return errors.New("VM deployment interrupted before switching")
	}
	if err := root.Rename(tempLink, "current"); err != nil {
		return errors.New("could not atomically replace VM current symlink")
	}
	return nil
}

func (r *Runner) prepareVMRelease(ctx context.Context, root *os.Root, payload vmPackagePayload, stage, artifact, release string) error {
	if err := r.downloadVMPackage(ctx, root, payload, artifact); err != nil {
		return err
	}
	// An existing digest-verified release is immutable and can be used for rollback or replay.
	if _, err := root.Lstat(release); err == nil {
		if vmReadReleaseDigest(root, release) == payload.ArtifactSHA256 {
			return nil
		}
		return errors.New("existing VM release directory has a different or missing digest")
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.New("could not inspect VM release directory")
	}
	content := filepath.Join(stage, "content")
	if err := root.Mkdir(content, 0750); err != nil {
		return errors.New("could not create VM package extraction directory")
	}
	if err := unpackVMPackage(ctx, root, payload, artifact, content); err != nil {
		return err
	}
	if err := prepareVMPackageContent(ctx, root, payload, content, artifact); err != nil {
		return err
	}
	if err := root.Rename(content, release); err != nil {
		return errors.New("could not publish staged VM release directory")
	}
	return nil
}

func prepareVMPackageContent(ctx context.Context, root *os.Root, payload vmPackagePayload, content, artifact string) error {
	dir := filepath.Join(root.Name(), content)
	for _, command := range payload.PreSwitchCommands {
		if ctx.Err() != nil || runVMPackageCommand(ctx, dir, filepath.Join(root.Name(), artifact), payload.DeployDir, command) != nil {
			return errors.New("VM pre-switch command failed; current symlink untouched")
		}
	}
	file, err := root.OpenFile(filepath.Join(content, vmReleaseDigestFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return errors.New("could not record VM release digest")
	}
	_, err = io.WriteString(file, payload.ArtifactSHA256+"\n")
	if errors.Join(err, file.Close()) != nil {
		return errors.New("could not write VM release digest")
	}
	return nil
}

func (r *Runner) vmPackageDownloadRequest(ctx context.Context, payload vmPackagePayload) (*http.Request, bool, error) {
	raw := payload.ArtifactURL
	if raw == "" && payload.ArtifactID != "" {
		raw = "/api/v1/delivery/artifacts/" + url.PathEscape(payload.ArtifactID) + "/download"
	}
	location, err := url.Parse(raw)
	if err != nil || raw == "" || location.User != nil || location.Fragment != "" || location.Opaque != "" {
		return nil, false, errors.New("invalid VM package download URL")
	}
	relative := !location.IsAbs()
	if relative {
		base, err := url.Parse(strings.TrimRight(r.cfg.BaseURL, "/") + "/")
		if err != nil || location.Host != "" || base.User != nil {
			return nil, false, errors.New("invalid VM package control plane URL")
		}
		location = base.ResolveReference(location)
	}
	if location.Hostname() == "" || (location.Scheme != "https" && location.Scheme != "http") {
		return nil, false, errors.New("invalid VM package HTTP source")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location.String(), nil)
	if err == nil && relative && r.cfg.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+r.cfg.BearerToken)
	}
	return req, relative, err
}

func (r *Runner) downloadVMPackage(ctx context.Context, root *os.Root, payload vmPackagePayload, dest string) error {
	req, relative, err := r.vmPackageDownloadRequest(ctx, payload)
	if err != nil {
		return err
	}
	client := *r.httpClient
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || next.URL.User != nil || next.URL.Scheme != req.URL.Scheme || (relative && next.URL.Host != req.URL.Host) {
			return http.ErrUseLastResponse
		}
		next.Header.Del("Referer")
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("VM package download failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("VM package download returned HTTP %d", resp.StatusCode)
	}
	return writeVerifiedVMPackage(root, payload.ArtifactSHA256, dest, resp.Body)
}

func writeVerifiedVMPackage(root *os.Root, digest, dest string, source io.Reader) error {
	file, err := root.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("could not create VM package download file")
	}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(source, vmPackageMaxBytes+1))
	if errors.Join(err, file.Close()) != nil || size > vmPackageMaxBytes {
		return errors.New("could not complete bounded VM package download")
	}
	if "sha256:"+hex.EncodeToString(hash.Sum(nil)) != digest {
		return errors.New("artifact sha256 mismatch; current symlink untouched")
	}
	return nil
}

func unpackVMPackage(ctx context.Context, root *os.Root, payload vmPackagePayload, artifact, content string) error {
	artifactPath := filepath.Join(root.Name(), artifact)
	if strings.TrimSpace(payload.UnpackCommand) != "" {
		if err := runVMPackageCommand(ctx, filepath.Join(root.Name(), content), artifactPath, payload.DeployDir, payload.UnpackCommand); err != nil {
			return errors.New("VM unpack command failed")
		}
		return nil
	}
	target, err := root.OpenRoot(content)
	if err != nil {
		return errors.New("could not open VM package extraction directory")
	}
	defer func() { _ = target.Close() }()
	file, err := root.Open(artifact)
	if err != nil {
		return errors.New("could not open verified VM package")
	}
	defer func() { _ = file.Close() }()
	name := strings.ToLower(payload.ArtifactPath)
	switch {
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		return extractVMTar(ctx, target, file)
	case strings.HasSuffix(name, ".zip"):
		return extractVMZip(ctx, target, file)
	default:
		return writeVMArchiveEntry(ctx, target, path.Base(payload.ArtifactPath), 0755, file, vmPackageMaxBytes)
	}
}

func extractVMTar(ctx context.Context, target *os.Root, source io.Reader) error {
	gz, err := gzip.NewReader(source)
	if err != nil {
		return errors.New("invalid VM gzip archive")
	}
	defer func() { _ = gz.Close() }()
	archive := tar.NewReader(gz)
	var expanded int64
	for count := 0; ; count++ {
		header, err := archive.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil || count >= vmExtractMaxEntries || header.Size < 0 || header.Size > vmExtractMaxBytes-expanded {
			return errors.New("invalid or oversized VM tar archive")
		}
		expanded += header.Size
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeDir {
			return errors.New("VM tar archive contains an unsupported entry type")
		}
		// #nosec G115 -- permission bits masked to 0o7777 before os.FileMode conversion.
		mode := os.FileMode(header.Mode & 0o7777).Perm()
		if header.Typeflag == tar.TypeDir {
			mode |= os.ModeDir
		}
		if err := writeVMArchiveEntry(ctx, target, header.Name, mode, archive, header.Size); err != nil {
			return err
		}
	}
}

func extractVMZip(ctx context.Context, target *os.Root, source *os.File) error {
	info, err := source.Stat()
	if err != nil {
		return errors.New("could not inspect VM zip archive")
	}
	if !validVMZipDirectoryCount(source, info.Size()) {
		return errors.New("invalid or oversized VM zip directory")
	}
	bounded := &vmZipMetadataReader{source: source, remaining: vmZipMetadataBytes}
	archive, err := zip.NewReader(bounded, info.Size())
	if err != nil || len(archive.File) > vmExtractMaxEntries {
		return errors.New("invalid or oversized VM zip archive")
	}
	bounded.ready = true
	var expanded uint64
	for _, entry := range archive.File {
		if entry.UncompressedSize64 > vmPackageMaxBytes || entry.UncompressedSize64 > vmExtractMaxBytes-expanded {
			return errors.New("oversized VM zip archive")
		}
		expanded += entry.UncompressedSize64
	}
	for _, entry := range archive.File {
		if err := extractVMZipEntry(ctx, target, entry); err != nil {
			return err
		}
	}
	return nil
}

func validVMZipDirectoryCount(source io.ReaderAt, size int64) bool {
	const footerSize = 22
	tail := make([]byte, min(size, 65*1024))
	if _, err := source.ReadAt(tail, size-int64(len(tail))); err != nil {
		return false
	}
	// Bound archive/zip's initial allocation before it trusts the directory count.
	for offset := len(tail) - footerSize; offset >= 0; offset-- {
		footer := tail[offset:]
		if string(footer[:4]) != "PK\x05\x06" {
			continue
		}
		le := binary.LittleEndian
		if footerSize+int(le.Uint16(footer[20:])) > len(footer) {
			return false
		}
		count := le.Uint16(footer[10:])
		if count == 0xffff || le.Uint32(footer[12:]) == 0xffffffff || le.Uint32(footer[16:]) == 0xffffffff {
			return validVMZip64DirectoryCount(source, size-int64(len(footer)))
		}
		return count <= vmExtractMaxEntries
	}
	return false
}

func validVMZip64DirectoryCount(source io.ReaderAt, footerOffset int64) bool {
	var locator [20]byte
	if footerOffset < int64(len(locator)) {
		return false
	}
	if _, err := source.ReadAt(locator[:], footerOffset-int64(len(locator))); err != nil || string(locator[:4]) != "PK\x06\x07" {
		return false
	}
	le := binary.LittleEndian
	offset := le.Uint64(locator[8:])
	var footer [56]byte
	if footerOffset < 0 || offset > uint64(footerOffset) {
		return false
	}
	// #nosec G115 -- offset is bounded by non-negative int64 footerOffset above.
	if _, err := source.ReadAt(footer[:], int64(offset)); err != nil || string(footer[:4]) != "PK\x06\x06" {
		return false
	}
	return le.Uint64(footer[32:]) <= vmExtractMaxEntries
}

type vmZipMetadataReader struct {
	source    io.ReaderAt
	remaining int
	ready     bool
}

func (r *vmZipMetadataReader) ReadAt(p []byte, offset int64) (int, error) {
	if !r.ready {
		// The actual central directory can contain more records than its footer declares.
		if len(p) > r.remaining {
			return 0, errors.New("oversized VM zip directory")
		}
		r.remaining -= len(p)
	}
	return r.source.ReadAt(p, offset)
}

func extractVMZipEntry(ctx context.Context, target *os.Root, entry *zip.File) error {
	if entry.UncompressedSize64 > uint64(vmPackageMaxBytes) {
		return errors.New("oversized VM zip entry")
	}
	source, err := entry.Open()
	if err != nil {
		return errors.New("could not open VM zip entry")
	}
	defer func() { _ = source.Close() }()
	// #nosec G115 -- entry.UncompressedSize64 is bounded by vmPackageMaxBytes above.
	return writeVMArchiveEntry(ctx, target, entry.Name, entry.Mode(), source, int64(entry.UncompressedSize64))
}

func writeVMArchiveEntry(ctx context.Context, target *os.Root, name string, mode os.FileMode, source io.Reader, limit int64) error {
	if ctx.Err() != nil {
		return errors.New("VM package extraction interrupted")
	}
	if (name == "." || name == "./") && mode.IsDir() {
		return nil
	}
	name = strings.TrimSuffix(strings.TrimPrefix(name, "./"), "/")
	if !validVMArchivePath(name) {
		return errors.New("unsafe VM archive entry path")
	}
	if mode.IsDir() {
		return target.MkdirAll(name, 0755)
	}
	if !mode.IsRegular() {
		return errors.New("VM archive contains an unsupported entry type")
	}
	if err := target.MkdirAll(path.Dir(name), 0755); err != nil {
		return errors.New("could not create VM archive directory")
	}
	file, err := target.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644|mode.Perm()&0111)
	if err != nil {
		return errors.New("could not create VM archive file")
	}
	n, err := io.Copy(file, io.LimitReader(vmPackageContextReader{ctx, source}, limit+1))
	if errors.Join(err, file.Close()) != nil || n > limit {
		return errors.New("could not extract bounded VM archive file")
	}
	return nil
}

func validVMArchivePath(name string) bool {
	if name == "" || name == "." || path.Clean(name) != name || path.IsAbs(name) || strings.ContainsAny(name, "\\:\x00") {
		return false
	}
	return !slices.Contains(strings.Split(name, "/"), "..") && strings.SplitN(name, "/", 2)[0] != vmReleaseDigestFile
}

type vmPackageContextReader struct {
	ctx context.Context
	src io.Reader
}

func (reader vmPackageContextReader) Read(buf []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.src.Read(buf)
}

func runVMPackageCommand(ctx context.Context, dir, artifact, deployDir, command string) error {
	// #nosec G204 -- Delivery admission authorizes the frozen command configuration.
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	configureCommandCancellation(cmd)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "SOHA_ARTIFACT_PATH="+artifact, "SOHA_RELEASE_DIR="+dir, "SOHA_DEPLOY_DIR="+deployDir)
	return cmd.Run()
}

func validVMPackageHealth(check *sohaapi.VMHealthCheckSpec) bool {
	if check == nil {
		return true
	}
	if check.TimeoutSeconds < 0 || check.TimeoutSeconds > 300 || check.IntervalSeconds < 0 || check.IntervalSeconds > 60 || check.Retries < 0 || check.Retries > 20 {
		return false
	}
	switch string(check.Kind) {
	case "http":
		return validVMHealthHTTP(check)
	case "tcp":
		return check.Port > 0 && check.Port <= 65535
	case "command":
		return strings.TrimSpace(check.Command) != "" && len(check.Command) <= 1024 && !strings.ContainsRune(check.Command, 0)
	default:
		return false
	}
}

func validVMHealthHTTP(check *sohaapi.VMHealthCheckSpec) bool {
	location, err := url.Parse(strings.TrimSpace(check.URL))
	if err != nil || location.User != nil || (location.Scheme != "http" && location.Scheme != "https") {
		return false
	}
	switch strings.ToLower(location.Hostname()) {
	case "127.0.0.1", "::1", "localhost":
		return check.ExpectedStatus == 0 || (check.ExpectedStatus >= 200 && check.ExpectedStatus <= 399)
	}
	return false
}

func (r *Runner) verifySwitchedVMRelease(ctx context.Context, payload vmPackagePayload, dir, artifact string) (string, string) {
	if payload.ReloadCommand != "" && runVMPackageCommand(ctx, dir, artifact, payload.DeployDir, payload.ReloadCommand) != nil {
		return "failed", "VM reload command failed after switching"
	}
	return r.verifyVMRelease(ctx, payload.HealthCheck, dir, artifact, payload.DeployDir)
}

func (r *Runner) verifyVMRelease(ctx context.Context, check *sohaapi.VMHealthCheckSpec, dir, artifact, deployDir string) (string, string) {
	if check == nil {
		return "passed", ""
	}
	timeout := time.Duration(check.TimeoutSeconds) * time.Second
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	for attempt := 0; attempt <= check.Retries; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		passed := r.probeVMRelease(attemptCtx, check, dir, artifact, deployDir)
		cancel()
		if passed {
			return "passed", ""
		}
		if attempt == check.Retries {
			break
		}
		timer := time.NewTimer(time.Duration(max(check.IntervalSeconds, 1)) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "failed", "VM health check interrupted"
		case <-timer.C:
		}
	}
	return "failed", "VM health check failed"
}

func (r *Runner) probeVMRelease(ctx context.Context, check *sohaapi.VMHealthCheckSpec, dir, artifact, deployDir string) bool {
	switch string(check.Kind) {
	case "command":
		return runVMPackageCommand(ctx, dir, artifact, deployDir, check.Command) == nil
	case "tcp":
		var dialer net.Dialer
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(check.Port)))
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	case "http":
		return probeVMHealthHTTP(ctx, check, &http.Transport{DisableKeepAlives: true, DialContext: dialVMHealthLoopback})
	}
	return false
}

func probeVMHealthHTTP(ctx context.Context, check *sohaapi.VMHealthCheckSpec, transport http.RoundTripper) bool {
	if !validVMHealthHTTP(check) {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(check.URL), nil)
	if err != nil {
		return false
	}
	client := http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	expected := check.ExpectedStatus
	if expected == 0 {
		expected = http.StatusOK
	}
	return resp.StatusCode == expected
}

func dialVMHealthLoopback(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	var dialer net.Dialer
	switch strings.ToLower(host) {
	case "localhost":
		if conn, err := dialer.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port)); err == nil {
			return conn, nil
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort("::1", port))
	case "127.0.0.1", "::1":
		return dialer.DialContext(ctx, network, address)
	}
	return nil, errors.New("VM health checks require a loopback host")
}

func pruneVMReleases(root *os.Root, previous, current string, keep int) {
	if keep == 0 {
		keep = 5
	}
	dir, err := root.Open("releases")
	if err != nil {
		return
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return
	}
	releases := make([]os.FileInfo, 0, len(entries))
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.IsDir() && validVMReleaseName(info.Name()) &&
			vmReadReleaseDigest(root, filepath.Join("releases", info.Name())) != "" {
			releases = append(releases, info)
		}
	}
	slices.SortFunc(releases, func(a, b os.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	protected := 1
	if previous != "" && previous != current {
		protected++
	}
	for _, release := range releases {
		name := filepath.Join("releases", release.Name())
		if name == current || name == previous {
			continue
		}
		if protected < keep {
			protected++
			continue
		}
		_ = root.RemoveAll(name)
	}
}
