package runner

import (
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"golang.org/x/sys/unix"
)

type secretValuesContextKey struct{}

var secretEnvironmentAliasPattern = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

func validSecretEnvironmentAlias(alias string) bool {
	if !secretEnvironmentAliasPattern.MatchString(alias) {
		return false
	}
	switch alias {
	case "BASH_ENV", "BASHOPTS", "CDPATH", "ENV", "GLOBIGNORE", "HOME", "IFS", "PATH", "SHELL", "SHELLOPTS":
		return false
	}
	return !strings.HasPrefix(alias, "LD_") && !strings.HasPrefix(alias, "DYLD_")
}

func (r *Runner) redeemSecretLease(ctx context.Context, grant *sohaapi.SecretLeaseGrant, agentID string) (context.Context, error) {
	if grant == nil {
		return ctx, nil
	}
	if strings.TrimSpace(grant.ID) == "" || strings.TrimSpace(grant.Token) == "" || strings.TrimSpace(agentID) == "" {
		return ctx, fmt.Errorf("invalid secret lease grant")
	}
	redemption, err := r.apiClient().RedeemSecretLease(ctx, grant.ID, sohaapi.RedeemSecretLeaseParams{
		XSohaSecretLeaseToken: sohaapi.SecretLeaseToken(grant.Token),
		XSohaAgentID:          sohaapi.SecretLeaseAgentID(agentID),
	})
	if err != nil {
		return ctx, fmt.Errorf("redeem secret lease: %w", err)
	}
	if redemption.LeaseID != grant.ID || !redemption.ExpiresAt.After(time.Now().UTC()) {
		return ctx, fmt.Errorf("invalid secret lease redemption")
	}
	values := make(map[string]string, len(redemption.Values))
	for alias, value := range redemption.Values {
		alias = strings.TrimSpace(alias)
		if !validSecretEnvironmentAlias(alias) {
			return ctx, fmt.Errorf("invalid secret lease alias")
		}
		values[alias] = value
	}
	return context.WithValue(ctx, secretValuesContextKey{}, values), nil
}

func secretEnvironment(ctx context.Context) []string {
	values, _ := ctx.Value(secretValuesContextKey{}).(map[string]string)
	if len(values) == 0 {
		return nil
	}
	signing, _ := ctx.Value(signingSecretsContextKey{}).(commandSigningSecrets)
	if len(signing.files) > 0 {
		values = maps.Clone(values)
		for alias, path := range signing.files {
			values[alias+"_FILE"] = path
			values["SOHA_SIGNING_DIR"] = filepath.Dir(path)
			delete(values, alias)
		}
	}
	aliases := make([]string, 0, len(values))
	for alias := range values {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	aliasSet := make(map[string]struct{}, len(aliases))
	for _, alias := range aliases {
		aliasSet[alias] = struct{}{}
	}
	for alias := range signing.files {
		aliasSet[alias] = struct{}{}
	}
	environment := make([]string, 0, len(os.Environ())+len(aliases))
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, overridden := aliasSet[name]; !overridden {
			environment = append(environment, entry)
		}
	}
	for _, alias := range aliases {
		environment = append(environment, alias+"="+values[alias])
	}
	return environment
}

func redactResolvedSecretValues(ctx context.Context, value any) any {
	values, _ := ctx.Value(secretValuesContextKey{}).(map[string]string)
	if len(values) == 0 {
		return value
	}
	signing, _ := ctx.Value(signingSecretsContextKey{}).(commandSigningSecrets)
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = redactResolvedSecretValues(ctx, item)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, 0, len(typed))
		for _, item := range typed {
			redacted, _ := redactResolvedSecretValues(ctx, item).(map[string]any)
			out = append(out, redacted)
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, redactResolvedSecretValues(ctx, item))
		}
		return out
	case []string:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			out = append(out, redactResolvedSecretText(values, item, signing.decoded...))
		}
		return out
	case string:
		return redactResolvedSecretText(values, typed, signing.decoded...)
	default:
		return typed
	}
}

func redactResolvedSecretText(values map[string]string, text string, decoded ...string) string {
	secrets := make([]string, 0, len(values)+len(decoded))
	secrets = append(secrets, decoded...)
	for _, value := range values {
		if value != "" {
			secrets = append(secrets, value)
		}
	}
	// Registry errors can contain individual credentials rather than the full JSON secret.
	for _, value := range buildpacksRegistrySecrets(values["REGISTRY_AUTH"]) {
		if value != "" {
			secrets = append(secrets, value)
		}
	}
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, secret := range secrets {
		text = strings.ReplaceAll(text, secret, "[REDACTED]")
	}
	return text
}

type signingSecretsContextKey struct{}
type signingCleanupContextKey struct{}

type commandSigningSecrets struct {
	files   map[string]string
	decoded []string
}

type signingSecretDirectory struct {
	path    string
	lock    *os.File
	secrets []*os.File
}

const signingDirectoryPrefix = "soha-signing-"

func prepareSigningSecrets(ctx context.Context, rawAliases any) (context.Context, signingSecretDirectory, error) {
	aliases := valueAsStringSlice(rawAliases)
	if len(aliases) == 0 {
		return ctx, signingSecretDirectory{}, nil
	}
	values, _ := ctx.Value(secretValuesContextKey{}).(map[string]string)
	if _, exists := values["SOHA_SIGNING_DIR"]; exists {
		return ctx, signingSecretDirectory{}, fmt.Errorf("signing secret alias conflicts with SOHA_SIGNING_DIR")
	}
	dir, err := os.MkdirTemp("", signingDirectoryPrefix)
	if err != nil {
		return ctx, signingSecretDirectory{}, fmt.Errorf("create signing secret directory: %w", err)
	}
	lock, err := lockSigningDirectory(dir)
	if err != nil {
		_ = os.Remove(dir)
		return ctx, signingSecretDirectory{}, fmt.Errorf("lock signing secret directory: %w", err)
	}
	directory := signingSecretDirectory{path: dir, lock: lock}
	signing := commandSigningSecrets{files: make(map[string]string, len(aliases))}
	for _, alias := range aliases {
		if _, exists := signing.files[alias]; exists {
			continue
		}
		decoded, file, err := writeSigningSecretFile(&directory, values, alias)
		if err != nil {
			secureWipeDir(directory)
			return ctx, signingSecretDirectory{}, err
		}
		signing.files[alias] = file
		if decoded != "" {
			signing.decoded = append(signing.decoded, decoded)
		}
	}
	return context.WithValue(ctx, signingSecretsContextKey{}, signing), directory, nil
}

func writeSigningSecretFile(directory *signingSecretDirectory, values map[string]string, alias string) (string, string, error) {
	value, ok := values[alias]
	if !validSecretEnvironmentAlias(alias) || !ok || value == "" {
		return "", "", fmt.Errorf("requested signing secret is unavailable")
	}
	if _, exists := values[alias+"_FILE"]; exists {
		return "", "", fmt.Errorf("signing file environment name conflicts with a secret alias")
	}
	content := []byte(value)
	var decoded string
	if encoded, ok := strings.CutPrefix(value, "base64:"); ok {
		var err error
		content, err = base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(content) == 0 {
			return "", "", fmt.Errorf("invalid base64 signing secret")
		}
		decoded = string(content)
	}
	defer clear(content)
	path := filepath.Join(directory.path, alias+".secret")
	// #nosec G304 -- directory.path is a private temp directory and alias is validated against validSecretEnvironmentAlias.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", "", fmt.Errorf("create signing secret file: %w", err)
	}
	directory.secrets = append(directory.secrets, file)
	if _, err := file.Write(content); err != nil {
		return "", "", fmt.Errorf("write signing secret file: %w", err)
	}
	return decoded, path, nil
}

func secureWipeDir(directory signingSecretDirectory) {
	if directory.path == "" {
		return
	}
	for _, file := range directory.secrets {
		wipeSigningSecretFile(file)
	}
	_ = os.RemoveAll(directory.path)
	if directory.lock != nil {
		_ = directory.lock.Close()
	}
}

func lockSigningDirectory(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	uid, ok := currentProcessUID()
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil || !ok || info.Uid != uid || info.Mode&0777 != 0700 {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("signing secret directory is not private")
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

func sweepSigningDirectories() {
	tempDir := os.TempDir()
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), signingDirectoryPrefix) {
			sweepSigningDirectory(filepath.Join(tempDir, entry.Name()))
		}
	}
}

func sweepSigningDirectory(path string) {
	lock, err := lockSigningDirectory(path)
	if err != nil {
		return
	}
	directory := signingSecretDirectory{path: path, lock: lock}
	children, _ := lock.ReadDir(-1)
	for _, child := range children {
		alias, ok := strings.CutSuffix(child.Name(), ".secret")
		if !ok || !validSecretEnvironmentAlias(alias) || !child.Type().IsRegular() {
			continue
		}
		file, err := openStaleSigningFile(lock, child.Name())
		if err == nil {
			directory.secrets = append(directory.secrets, file)
		}
	}
	secureWipeDir(directory)
}

func openStaleSigningFile(dir *os.File, name string) (*os.File, error) {
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	uid, ok := currentProcessUID()
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil || !ok || info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 || info.Uid != uid {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("stale signing secret file is not private")
	}
	return os.NewFile(uintptr(fd), name), nil
}

func currentProcessUID() (uint32, bool) {
	uid := os.Getuid()
	if uid < 0 || int64(uid) > int64(^uint32(0)) {
		return 0, false
	}
	return uint32(uid), true // #nosec G115 -- bounded non-negative UID verified above.
}

func wipeSigningSecretFile(file *os.File) {
	// Retain the original descriptor so a renamed or replaced path cannot redirect the wipe.
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return
	}
	var zeros [4096]byte
	for offset := int64(0); offset < info.Size(); {
		n, err := file.WriteAt(zeros[:min(int64(len(zeros)), info.Size()-offset)], offset)
		if err != nil {
			break
		}
		offset += int64(n)
	}
	_ = file.Sync()
}
