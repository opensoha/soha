package bootstrap

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"time"

	backuphandler "github.com/opensoha/soha/internal/api/handlers/backup"
	apiroutes "github.com/opensoha/soha/internal/api/routes"
	appbackup "github.com/opensoha/soha/internal/application/backup"
	"github.com/opensoha/soha/internal/infrastructure/backupobjectstore"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	backuprepo "github.com/opensoha/soha/internal/repository/backup"
	"gorm.io/gorm"
)

func newControlPlaneBackup(cfg cfgpkg.Config, db *gorm.DB, core *coreServices) *appbackup.Service {
	client := &http.Client{
		Timeout: 2 * time.Minute,
		// Backup requests are signed for the configured S3 endpoint.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return appbackup.New(appbackup.Options{
		Permissions: core.permissionResolver,
		Repository:  backuprepo.New(db),
		Snapshots:   backuprepo.NewSnapshotData(db),
		ObjectStore: backupobjectstore.New(client),
		Audit:       core.auditService,
		SealKey:     backupSealKey(cfg),
	})
}

func backupSealKey(cfg cfgpkg.Config) string {
	secret := cfg.Security.CredentialEncryptionKeys.Active().Secret()
	if secret == "" {
		secret = cfg.Auth.JWT.Keys.Active().Secret()
	}
	if secret == "" {
		secret = cfg.Auth.JWT.Secret
	}
	if secret == "" {
		return ""
	}
	derive := hmac.New(sha256.New, []byte(secret))
	_, _ = derive.Write([]byte("soha.control-plane-backup.credentials.v1"))
	return base64.StdEncoding.EncodeToString(derive.Sum(nil))
}

func wireControlPlaneBackup(deps *apiroutes.Dependencies, service *appbackup.Service) {
	deps.ControlPlaneBackup = backuphandler.New(service)
}
