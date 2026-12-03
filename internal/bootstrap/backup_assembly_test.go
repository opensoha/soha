package bootstrap

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	appbackup "github.com/opensoha/soha/internal/application/backup"
	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"github.com/opensoha/soha/internal/platform/keyring"
	"go.uber.org/zap"
)

func TestBackupSealKeyPrefersCredentialKeyAndFallsBackToJWT(t *testing.T) {
	var cfg cfgpkg.Config
	cfg.Auth.JWT.Secret = "standalone-test-jwt-secret"
	fallback := backupSealKey(cfg)
	raw, err := base64.StdEncoding.DecodeString(fallback)
	if err != nil || len(raw) != 32 || backupSealKey(cfg) != fallback {
		t.Fatalf("seal key is not deterministically derived as 32 bytes: %v", err)
	}
	key, err := keyring.NewKey("test-credentials", "standalone-test-credentials-secret", time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Security.CredentialEncryptionKeys, err = keyring.New(key, nil)
	if err != nil {
		t.Fatal(err)
	}
	preferred := backupSealKey(cfg)
	cfg.Auth.JWT.Secret = "another-standalone-jwt-secret"
	if preferred == fallback || backupSealKey(cfg) != preferred {
		t.Fatal("backup credentials must use the configured credential key when available")
	}
	if backupSealKey(cfgpkg.Config{}) != "" {
		t.Fatal("missing secrets must fail closed")
	}
}

type schedulerLifecycleRepository struct {
	domainbackup.Repository
	started chan struct{}
}

func (r schedulerLifecycleRepository) GetSettings(ctx context.Context) (domainbackup.StoredConfig, error) {
	close(r.started)
	<-ctx.Done()
	return domainbackup.StoredConfig{}, ctx.Err()
}

func TestBackupSchedulerStartsAndStopsWithApp(t *testing.T) {
	lifecycle, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx, deadline := context.WithTimeout(context.Background(), 3*time.Second)
	defer deadline()
	repo := schedulerLifecycleRepository{started: make(chan struct{})}
	service := appbackup.New(appbackup.Options{Repository: repo})
	app := &App{cancel: cancel, backupDone: startBackupScheduler(lifecycle, service, zap.NewNop())}
	select {
	case <-repo.started:
	case <-ctx.Done():
		t.Fatal("backup scheduler did not start")
	}
	if err := app.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown scheduler: %v", err)
	}
	select {
	case <-app.backupDone:
	default:
		t.Fatal("shutdown returned before the scheduler stopped")
	}
}
