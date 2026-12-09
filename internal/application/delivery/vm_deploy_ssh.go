package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	dd "github.com/opensoha/soha/internal/domain/delivery"
	di "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const vmSSHCommandLimit = 16384

type vmArtifactURLIssuer interface {
	IssueVMArtifactDownloadURL(context.Context, di.Principal, dd.BundlePackageFile) (string, error)
}

func (s *Service) vmSSHArtifactURL(ctx context.Context, principal di.Principal, file dd.BundlePackageFile) (string, error) {
	var raw string
	var err error
	issuer, ok := s.artifactStorage.(vmArtifactURLIssuer)
	if !ok {
		issuer, ok = s.vmGateway.(vmArtifactURLIssuer)
	}
	if ok {
		raw, err = issuer.IssueVMArtifactDownloadURL(ctx, principal, file)
	} else {
		raw, err = s.presignVMArtifact(ctx, file)
	}
	if err != nil {
		return "", err
	}
	location, err := url.Parse(raw)
	if err != nil || location.Scheme != "https" || location.Hostname() == "" || location.User != nil || location.Fragment != "" || len(raw) > 4096 {
		return "", fmt.Errorf("%w: an authorized HTTPS artifact URL is required for SSH delivery", apperrors.ErrConflict)
	}
	return location.String(), nil
}

type vmArtifactPresigner interface {
	PresignHostedSource(context.Context, string, string) (string, error)
}

func (s *Service) presignVMArtifact(ctx context.Context, file dd.BundlePackageFile) (string, error) {
	presigner, ok := s.artifactStorage.(vmArtifactPresigner)
	if !ok || !validArtifactObjectKey(file.StorageKey) {
		return "", nil
	}
	return presigner.PresignHostedSource(ctx, metadataString(file.Metadata, "storageIntegrationId"), file.StorageKey)
}

func vmAgentArtifactURL(file dd.BundlePackageFile) (string, error) {
	location := vmArtifactDownloadPath(file.ArtifactID)
	if location == "" {
		return "", apperrors.ErrServiceUnavailable
	}
	return location, nil
}

func freezeVMArtifactStorage(payload map[string]any, file dd.BundlePackageFile) {
	if validArtifactObjectKey(file.StorageKey) {
		payload["artifactStorageKey"] = file.StorageKey
		payload["artifactStorageIntegrationId"] = metadataString(file.Metadata, "storageIntegrationId")
	}
}

func (s *Service) dispatchVMSSHHost(ctx context.Context, principal di.Principal, repo vmDeploymentRepository, dep dd.VMDeployment, host dd.VMHostExecution, snapshot vmDeploymentSnapshot, probe bool) (dd.VMHostExecution, error) {
	input, err := s.vmSSHInput(ctx, principal, dep, host, snapshot, probe)
	if err != nil {
		if probe {
			now := time.Now().UTC()
			host.LastProbeAt = &now
			markVMUnknown(&host, "VM SSH probe is unavailable")
		} else {
			markVMFailed(&host, "VM SSH deploy script or authorized artifact URL is unavailable")
		}
		return repo.UpdateVMHostExecution(ctx, host)
	}
	now := time.Now().UTC()
	host.Metadata = cloneMetadata(host.Metadata)
	host.Metadata["sshIdempotencyKey"] = input.IdempotencyKey
	host.Metadata["sshOperation"] = "deploy"
	if probe {
		host.Metadata["sshOperation"] = "probe"
		host.LastProbeAt = &now
	}
	host.SSHCommandID = vmSSHCommandID(principal.UserID, host.VMID, input.IdempotencyKey)
	host.ExecutionTaskID = host.SSHCommandID
	host.ExecutionStatus, host.StartedAt, host.FinishedAt = dd.VMExecRunning, &now, nil
	runCtx, cancel := context.WithTimeout(ctx, 305*time.Second)
	defer cancel()
	if transaction, ok := repo.(vmExecutionCreationTransaction); ok {
		var saved dd.VMHostExecution
		err := transaction.WithExecutionCreation(runCtx, func(txCtx context.Context) error {
			var err error
			saved, err = s.submitVMSSHCommand(txCtx, principal, repo, host, input)
			return err
		})
		return saved, err
	}
	return s.submitVMSSHCommand(runCtx, principal, repo, host, input)
}

func (s *Service) submitVMSSHCommand(ctx context.Context, actor di.Principal, repo vmDeploymentRepository, host dd.VMHostExecution, input sohaapi.VirtualMachineSSHCommandInput) (dd.VMHostExecution, error) {
	host, err := repo.UpdateVMHostExecution(ctx, host)
	if err != nil {
		return host, err
	}
	receipt, runErr := s.vmGateway.RunVMSSHCommand(ctx, actor, host.VMID, input)
	saveCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	receipt, err = s.confirmVMSSHSubmission(saveCtx, actor, host.SSHCommandID, receipt, runErr)
	if err != nil {
		return host, err
	}
	return s.reconcileVMSSHSubmission(saveCtx, actor, repo, host, receipt)
}

func vmSSHCommandID(actorID, vmID, key string) string {
	// This identity matches virtualization's commandRequest so callbacks can find the reservation before submission returns.
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("vm-ssh/"+actorID+"/"+vmID+"/"+key)).String()
}

func (s *Service) confirmVMSSHSubmission(ctx context.Context, actor di.Principal, id string, receipt sohaapi.VirtualMachineSSHCommand, runErr error) (sohaapi.VirtualMachineSSHCommand, error) {
	if receipt.ID != "" && receipt.ID != id {
		_, err := s.vmGateway.CancelVMSSHCommand(ctx, actor, receipt.ID)
		return receipt, errors.Join(fmt.Errorf("%w: unexpected VM SSH command identity", apperrors.ErrConflict), err)
	}
	if runErr == nil && receipt.ID == id {
		return receipt, nil
	}
	receipt, err := s.vmGateway.GetVMSSHCommand(ctx, actor, id)
	if errors.Is(err, apperrors.ErrNotFound) {
		return sohaapi.VirtualMachineSSHCommand{ID: id, Terminal: true, Outcome: "unknown"}, nil
	}
	if err != nil {
		return receipt, errors.Join(err, runErr)
	}
	return receipt, nil
}

func (s *Service) reconcileVMSSHSubmission(ctx context.Context, actor di.Principal, repo vmDeploymentRepository, host dd.VMHostExecution, receipt sohaapi.VirtualMachineSSHCommand) (dd.VMHostExecution, error) {
	for range 5 {
		if !vmHostActive(host) {
			return host, nil
		}
		if !receipt.Terminal && host.ExecutionStatus == dd.VMExecCancelRequested {
			var err error
			receipt, err = s.vmGateway.CancelVMSSHCommand(ctx, actor, host.SSHCommandID)
			if err != nil || !receipt.Terminal {
				return host, err
			}
		}
		next := host
		applyVMSSHReceipt(&next, receipt, metadataString(host.Metadata, "sshOperation") == "probe")
		saved, err := repo.UpdateVMHostExecution(ctx, next)
		if !errors.Is(err, apperrors.ErrConflict) {
			return saved, err
		}
		host, err = repo.GetVMHostExecutionByTaskID(ctx, receipt.ID)
		if err != nil {
			return host, err
		}
	}
	return host, fmt.Errorf("%w: VM SSH submission changed concurrently", apperrors.ErrConflict)
}

func (s *Service) cancelVMSSHHost(ctx context.Context, actor di.Principal, repo vmDeploymentRepository, host dd.VMHostExecution) error {
	if s.vmGateway == nil || host.SSHCommandID == "" {
		return nil
	}
	receipt, err := s.vmGateway.CancelVMSSHCommand(ctx, actor, host.SSHCommandID)
	if errors.Is(err, apperrors.ErrNotFound) {
		// An in-flight submitter can still commit this command ID.
		return nil
	}
	if err != nil || !receipt.Terminal {
		return err
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err = s.reconcileVMSSHSubmission(saveCtx, actor, repo, host, receipt)
	return err
}

func (s *Service) vmSSHInput(ctx context.Context, principal di.Principal, dep dd.VMDeployment, host dd.VMHostExecution, snapshot vmDeploymentSnapshot, probe bool) (sohaapi.VirtualMachineSSHCommandInput, error) {
	if s.vmGateway == nil || host.SSHBindingRevision < 1 {
		return sohaapi.VirtualMachineSSHCommandInput{}, apperrors.ErrClusterUnready
	}
	if _, err := dd.ValidateVMDeployDir(dep.DeployDir); err != nil {
		return sohaapi.VirtualMachineSSHCommandInput{}, err
	}
	input := sohaapi.VirtualMachineSSHCommandInput{BindingRevision: host.SSHBindingRevision, TimeoutSeconds: 300, IdempotencyKey: "vm-deploy:" + host.ID}
	if probe {
		input.IdempotencyKey = "vm-probe:" + host.ID + ":" + strconv.FormatInt(host.UpdatedAt.UnixNano(), 10)
		input.Command = buildVMSSHProbeScript(dep.DeployDir, snapshot.HealthCheck)
	} else {
		location, err := s.vmSSHArtifactURL(ctx, principal, snapshot.File)
		if err != nil {
			return input, err
		}
		input.Command = buildVMSSHDeployScript(dep.DeployDir, location, snapshot)
	}
	if len(input.Command) > vmSSHCommandLimit {
		return input, fmt.Errorf("%w: VM SSH command exceeds the relay limit", apperrors.ErrInvalidArgument)
	}
	return input, nil
}

func cloneMetadata(metadata map[string]any) map[string]any {
	copy := make(map[string]any, len(metadata)+1)
	for k, v := range metadata {
		copy[k] = v
	}
	return copy
}

func vmSSHQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

const vmSSHReadCurrent = `observe_release() {
  [ -L "$dir/current" ] || return 1
  current=$(readlink -f -- "$dir/current") || return 1
  [ "${current%/*}" = "$releases" ] || return 1
  case "${current##*/}" in ''|.*|*[!a-zA-Z0-9._-]*) return 1 ;; esac
  [ -d "$current" ] && [ ! -L "$current" ] || return 1
  marker="$current/.soha-release.sha256"
  [ -f "$marker" ] && [ ! -L "$marker" ] || return 1
  observed=$(head -c 128 -- "$marker") || return 1
  observed=${observed#sha256:}
  case "$observed" in *[!0-9a-fA-F]*) return 1 ;; esac
  [ "${#observed}" -eq 64 ] || return 1
}
`

const vmSSHExtractArchive = `import os, pathlib, stat, sys, tarfile, zipfile
archive, kind = sys.argv[1:]
total = count = 0
def write(name, size, mode, directory, reader):
    global total, count
    p = pathlib.PurePosixPath(name)
    total += size
    count += 1
    if p.is_absolute() or '..' in p.parts or '\\' in name or ':' in name or not 0 <= size <= total <= 8 * 2**30 or count > 10000:
        raise ValueError("unsafe archive entry")
    if not p.parts and directory:
        return
    if not p.parts or p.parts[0] == ".soha-release.sha256":
        raise ValueError("reserved archive entry")
    if directory:
        os.makedirs(p, exist_ok=True)
        return
    os.makedirs(p.parent, exist_ok=True)
    with reader() as source, open(p, 'xb') as target:
        remaining = size
        while remaining:
            data = source.read(min(65536, remaining))
            if not data:
                raise ValueError("truncated archive entry")
            target.write(data)
            remaining -= len(data)
        if source.read(1):
            raise ValueError("oversized archive entry")
    os.chmod(p, 0o644 | (mode & 0o111))
if kind == "zip":
    with zipfile.ZipFile(archive) as package:
        for f in package.infolist():
            mode = f.external_attr >> 16
            if stat.S_IFMT(mode) not in (0, stat.S_IFREG, stat.S_IFDIR):
                raise ValueError("unsupported archive file type")
            write(f.filename, f.file_size, mode, f.is_dir(), lambda: package.open(f))
else:
    with tarfile.open(archive, 'r|gz') as package:
        for f in package:
            if not (f.isfile() or f.isdir()):
                raise ValueError("unsupported archive file type")
            write(f.name, f.size, f.mode, f.isdir(), lambda: package.extractfile(f))
`

func buildVMSSHDeployScript(dir, artifactURL string, snapshot vmDeploymentSnapshot) string {
	var script strings.Builder
	fmt.Fprintf(&script, "set -eu\ndir=%s\nreleases=\"$dir/releases\"\nrelease=\"$releases/\"%s\ndigest=%s\n", vmSSHQuote(dir), vmSSHQuote(snapshot.ReleaseDirName), vmSSHQuote(snapshot.File.SHA256))
	script.WriteString(vmSSHReadCurrent)
	script.WriteString(`stage=
effect=unchanged
finish() {
  rc=$?
  trap - EXIT
  if [ "$effect" = unchanged ]; then printf 'SOHA_VM_UNCHANGED=1\nSOHA_VM_VERIFIED=failed\n'; fi
  if [ -n "$stage" ]; then rm -rf -- "$stage"; fi
  exit "$rc"
}
trap finish EXIT
trap 'exit 1' HUP INT TERM
expected=$(realpath -m -- "$dir")
[ "$expected" = "$dir" ]
mkdir -p -- "$releases"
[ ! -L "$releases" ]
previous=
if observe_release; then
  previous=$current
  printf 'SOHA_VM_PREVIOUS_DIGEST=sha256:%s\n' "$observed"
fi
stage=$(mktemp -d "$releases/.stage.XXXXXXXX")
artifact="$stage/artifact"
content="$stage/content"
`)
	fmt.Fprintf(&script, "curl --fail --silent --proto '=https' --connect-timeout 10 --max-time 240 --max-filesize 2147483648 -o \"$artifact\" -- %s\n", vmSSHQuote(artifactURL))
	script.WriteString(`actual=$(sha256sum -- "$artifact")
[ "sha256:${actual%% *}" = "$digest" ]
if [ -e "$release" ] || [ -L "$release" ]; then
  marker="$release/.soha-release.sha256"
  [ -d "$release" ] && [ ! -L "$release" ] && [ -f "$marker" ] && [ ! -L "$marker" ]
  [ "$(head -c 128 -- "$marker")" = "$digest" ]
else
  mkdir -- "$content"
  (
    cd -- "$content"
    export SOHA_ARTIFACT_PATH="$artifact" SOHA_RELEASE_DIR="$content" SOHA_DEPLOY_DIR="$dir"
`)
	writeVMSSHUnpack(&script, snapshot)
	for _, command := range snapshot.PreSwitchCommands {
		fmt.Fprintf(&script, "    /bin/sh -c %s >/dev/null 2>&1\n", vmSSHQuote(command))
	}
	script.WriteString(`    (set -C; printf '%s\n' "$digest" > .soha-release.sha256)
  )
  mv -T -- "$content" "$release"
fi
ln -sfn -- "$release" "$stage/current"
effect=swapping
mv -Tf -- "$stage/current" "$dir/current"
effect=switched
printf 'SOHA_VM_SWITCHED=%s\nSOHA_VM_RELEASE_DIR=%s\n' "$digest" "$release"
export SOHA_ARTIFACT_PATH="$artifact" SOHA_RELEASE_DIR="$release" SOHA_DEPLOY_DIR="$dir"
verified=passed
(
  cd -- "$release"
`)
	if snapshot.ReloadCommand != "" {
		fmt.Fprintf(&script, "  /bin/sh -c %s >/dev/null 2>&1 || exit 1\n", vmSSHQuote(snapshot.ReloadCommand))
	}
	script.WriteString(vmSSHHealthCheck(snapshot.HealthCheck))
	script.WriteString(") || verified=failed\nprintf 'SOHA_VM_VERIFIED=%s\\n' \"$verified\"\n")
	writeVMSSHPrune(&script, snapshot.KeepReleases)
	script.WriteString("[ \"$verified\" = passed ]\n")
	return script.String()
}

func writeVMSSHUnpack(script *strings.Builder, snapshot vmDeploymentSnapshot) {
	name := strings.ToLower(snapshot.File.Path)
	switch {
	case strings.TrimSpace(snapshot.UnpackCommand) != "":
		fmt.Fprintf(script, "    /bin/sh -c %s >/dev/null 2>&1\n", vmSSHQuote(snapshot.UnpackCommand))
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"), strings.HasSuffix(name, ".zip"):
		kind := "tar"
		if strings.HasSuffix(name, ".zip") {
			kind = "zip"
		}
		fmt.Fprintf(script, "    python3 - \"$artifact\" %s <<'SOHA_VM_EXTRACT'\n%sSOHA_VM_EXTRACT\n", kind, vmSSHExtractArchive)
	default:
		fmt.Fprintf(script, "    cp -- \"$artifact\" %s\n    chmod 0755 -- %s\n", vmSSHQuote("./"+path.Base(snapshot.File.Path)), vmSSHQuote("./"+path.Base(snapshot.File.Path)))
	}
}

func writeVMSSHPrune(script *strings.Builder, keep int) {
	if keep == 0 {
		keep = 5
	}
	fmt.Fprintf(script, "keep=%d\n", keep)
	script.WriteString(`retained=1
if [ -n "$previous" ] && [ "$previous" != "$release" ]; then retained=2; fi
entries=$(ls -1dt -- "$releases"/* 2>/dev/null) || entries=
IFS='
'
set -f
for entry in $entries; do
  [ "${entry%/*}" = "$releases" ] || continue
  case "${entry##*/}" in ''|.*|*[!a-zA-Z0-9._-]*) continue ;; esac
  [ -d "$entry" ] && [ ! -L "$entry" ] && [ -f "$entry/.soha-release.sha256" ] || continue
  [ "$entry" != "$release" ] && [ "$entry" != "$previous" ] || continue
  if [ "$retained" -lt "$keep" ]; then
    retained=$((retained + 1))
  else
    rm -rf -- "$entry" || :
  fi
done
`)
}

func buildVMSSHProbeScript(dir string, check *sohaapi.VMHealthCheckSpec) string {
	return "set -eu\ndir=" + vmSSHQuote(dir) + "\nreleases=\"$dir/releases\"\n" + vmSSHReadCurrent + `
[ "$(realpath -m -- "$dir")" = "$dir" ] && [ ! -L "$releases" ]
observe_release
printf 'SOHA_VM_OBSERVED_DIGEST=sha256:%s\nSOHA_VM_RELEASE_DIR=%s\n' "$observed" "$current"
verified=passed
(
  cd -- "$current"
  export SOHA_ARTIFACT_PATH= SOHA_RELEASE_DIR="$current" SOHA_DEPLOY_DIR="$dir"
` + vmSSHHealthCheck(check) + ") || verified=failed\nprintf 'SOHA_VM_VERIFIED=%s\\n' \"$verified\"\n"
}

func vmSSHHealthCheck(check *sohaapi.VMHealthCheckSpec) string {
	if check == nil {
		return "  exit 0\n"
	}
	timeout := check.TimeoutSeconds
	if timeout == 0 {
		timeout = 10
	}
	var command string
	switch string(check.Kind) {
	case "command":
		command = fmt.Sprintf("timeout %d /bin/sh -c %s >/dev/null 2>&1", timeout, vmSSHQuote(check.Command))
	case "tcp":
		command = fmt.Sprintf("timeout %d nc -z -w %d 127.0.0.1 %d >/dev/null 2>&1", timeout, timeout, check.Port)
	case "http":
		if dd.ValidateVMHealthHTTPURL(check.URL) != nil {
			return "  false\n"
		}
		expected := check.ExpectedStatus
		if expected == 0 {
			expected = 200
		}
		command = fmt.Sprintf("[ \"$(curl --disable --noproxy '*' --globoff --connect-to 'localhost::127.0.0.1:' --silent --proto '=http,https' --max-time %d --output /dev/null --write-out '%%{http_code}' -- %s)\" = %s ]", timeout, vmSSHQuote(strings.TrimSpace(check.URL)), vmSSHQuote(strconv.Itoa(expected)))
	default:
		command = "false"
	}
	return fmt.Sprintf("  attempts=%d\n  while [ \"$attempts\" -gt 0 ]; do\n    if %s; then exit 0; fi\n    attempts=$((attempts - 1))\n    if [ \"$attempts\" -gt 0 ]; then sleep %d; fi\n  done\n  exit 1\n", check.Retries+1, command, max(check.IntervalSeconds, 1))
}

func vmSSHExecutionReceipt(task dd.ExecutionTask) sohaapi.VirtualMachineSSHCommand {
	receipt := sohaapi.VirtualMachineSSHCommand{ID: task.ID, Status: task.Status, Terminal: true, Outcome: "unknown", FinishedAt: task.FinishedAt}
	var result sohaapi.AgentSSHCommandResult
	raw, err := json.Marshal(task.Result["sshCommand"])
	if err == nil && json.Unmarshal(raw, &result) == nil {
		receipt.Stdout, receipt.ExitCode = result.Stdout, result.ExitCode
		if result.Effect == "not_started" || result.Effect == "exited" {
			if task.Status == "completed" && result.ExitCode != nil && *result.ExitCode == 0 {
				receipt.Outcome = "succeeded"
			}
			if task.Status == "failed" {
				receipt.Outcome = "failed"
			}
		}
	}
	if task.Status == "canceled" && task.AttemptCount == 0 {
		receipt.Outcome = "canceled"
	}
	return receipt
}

func applyVMSSHReceipt(host *dd.VMHostExecution, receipt sohaapi.VirtualMachineSSHCommand, probe bool) {
	switch {
	case !receipt.Terminal:
		host.ExecutionStatus = dd.VMExecRunning
	case receipt.Outcome == "canceled" && !probe:
		markVMCanceled(host, "")
	case receipt.Status == "callback_timeout" || receipt.Outcome != "succeeded" && receipt.Outcome != "failed":
		markVMUnknown(host, "VM SSH command did not confirm the deployment outcome")
	default:
		applyVMSSHMarkers(host, receipt, probe)
	}
}

func applyVMSSHMarkers(host *dd.VMHostExecution, receipt sohaapi.VirtualMachineSSHCommand, probe bool) {
	markers := parseVMSSHMarkers(receipt.Stdout)
	verified := vmVerification(markers["SOHA_VM_VERIFIED"])
	host.ReleaseDir = markers["SOHA_VM_RELEASE_DIR"]
	if probe {
		observed, _ := dd.NormalizeSHA256Digest(markers["SOHA_VM_OBSERVED_DIGEST"])
		applyVMProbe(host, observed, verified, "")
		return
	}
	if prev, err := dd.NormalizeSHA256Digest(markers["SOHA_VM_PREVIOUS_DIGEST"]); err == nil {
		host.PreviousReleaseDigest = prev
	}
	switched, err := dd.NormalizeSHA256Digest(markers["SOHA_VM_SWITCHED"])
	switch {
	case err == nil && switched == host.TargetReleaseDigest && markers["SOHA_VM_UNCHANGED"] == "":
		host.ObservedReleaseDigest = switched
		if receipt.Outcome != "succeeded" || verified == dd.VMVerifyFailed {
			finishVMHost(host, dd.VMExecFailed, dd.VMEffectiveSwitched, dd.VMVerifyFailed, "VM reload or health check failed after switching")
			return
		}
		finishVMHost(host, dd.VMExecCompleted, dd.VMEffectiveSwitched, verified, "")
	case markers["SOHA_VM_UNCHANGED"] == "1" && markers["SOHA_VM_SWITCHED"] == "":
		markVMFailed(host, "VM deploy stopped before switching")
	case receipt.Outcome == "failed" && receipt.ExitCode == nil && len(markers) == 0:
		markVMFailed(host, "VM SSH command could not start")
	default:
		markVMUnknown(host, "VM SSH command returned no unambiguous switch receipt")
	}
}

func parseVMSSHMarkers(output string) map[string]string {
	markers := make(map[string]string)
	for line := range strings.SplitSeq(output, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || len(value) > 512 {
			continue
		}
		switch key {
		case "SOHA_VM_SWITCHED", "SOHA_VM_UNCHANGED", "SOHA_VM_VERIFIED", "SOHA_VM_OBSERVED_DIGEST", "SOHA_VM_PREVIOUS_DIGEST", "SOHA_VM_RELEASE_DIR":
			if prior, exists := markers[key]; exists && prior != value {
				markers[key] = "ambiguous"
			} else {
				markers[key] = value
			}
		}
	}
	return markers
}
