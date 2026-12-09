package runner

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunnerShutdownWaitsForFinalCallbackAfterSigningCleanup(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	r := newClaimTestRunner()
	r.cfg.ProviderKinds = []string{"ci_agent_runner"}
	r.cfg.PollInterval = time.Millisecond
	var claims atomic.Int32
	callback := make(chan []string, 1)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	r.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/execution-tasks/claim"):
			claims.Add(1)
			return runnerJSONResponse(`{"data":{"id":"task","taskKind":"build","providerKind":"ci_agent_runner","callbackToken":"cb","payload":{"signingSecretAliases":["SIGNING_KEY"]},"secretLease":{"id":"sign","token":"lease-token"}}}`), nil
		case strings.HasSuffix(req.URL.Path, "/secret-leases/sign/redeem"):
			return runnerJSONResponse(`{"data":{"leaseId":"sign","expiresAt":"2099-01-01T00:00:00Z","values":{"SIGNING_KEY":"signing-value"}}}`), nil
		case strings.HasSuffix(req.URL.Path, "/execution-callbacks"):
			dirs, _ := filepath.Glob(filepath.Join(os.TempDir(), signingDirectoryPrefix+"*"))
			callback <- dirs
			select {
			case <-release:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			return runnerJSONResponse(`{"data":{"id":"task","status":"failed"}}`), nil
		default:
			return nil, errors.New("unexpected runner request")
		}
	})}
	r.Start(t.Context())
	select {
	case dirs := <-callback:
		if len(dirs) != 0 {
			t.Fatalf("terminal callback saw signing directories %v", dirs)
		}
	case <-time.After(time.Second):
		t.Fatal("runner did not make its terminal callback")
	}
	short, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := r.Shutdown(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shutdown returned before terminal callback finished: %v", err)
	}
	unblock()
	done, cancelWait := context.WithTimeout(t.Context(), time.Second)
	defer cancelWait()
	if err := r.Wait(done); err != nil || claims.Load() != 1 {
		t.Fatalf("runner did not finish shutdown: claims = %d, error = %v", claims.Load(), err)
	}
}

func TestRunnerStartWipesStaleSigningDirectoriesAndKeepsLiveOnes(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	stale, err := os.MkdirTemp("", signingDirectoryPrefix)
	if err != nil {
		t.Fatal(err)
	}
	staleFile := filepath.Join(stale, "SIGNING_KEY.secret")
	if err := os.WriteFile(staleFile, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(staleFile) // #nosec G304 -- synthetic stale secret fixture in t.TempDir.
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	ctx := context.WithValue(t.Context(), secretValuesContextKey{}, map[string]string{"SIGNING_KEY": "live"})
	_, live, err := prepareSigningSecrets(ctx, []string{"SIGNING_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	defer secureWipeDir(live)
	r := newClaimTestRunner()
	r.Start(t.Context())
	defer func() { _ = r.Shutdown(t.Context()) }()
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale signing directory remains: %v", err)
	}
	var value [5]byte
	if _, err := held.Read(value[:]); err != nil || value != ([5]byte{}) {
		t.Fatalf("stale signing material was not wiped: %v", err)
	}
	if value, err := os.ReadFile(filepath.Join(live.path, "SIGNING_KEY.secret")); err != nil || string(value) != "live" {
		t.Fatalf("startup sweep touched a live signing directory: %v", err)
	}
}

func runnerJSONResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}
