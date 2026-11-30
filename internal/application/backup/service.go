package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync/atomic"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

const (
	PermissionView   = appaccess.PermSettingsBackupView
	PermissionManage = appaccess.PermSettingsBackupManage
)

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type Options struct {
	Permissions *appaccess.PermissionResolver
	Repository  domainbackup.Repository
	ObjectStore domainbackup.ObjectStore
	Snapshots   domainbackup.SnapshotDataPort
	Audit       AuditRecorder
	SealKey     string
	Clock       func() time.Time
	NewID       func() string
}

type Service struct {
	permissions   *appaccess.PermissionResolver
	repository    domainbackup.Repository
	objectStore   domainbackup.ObjectStore
	snapshots     domainbackup.SnapshotDataPort
	audit         AuditRecorder
	sealKey       string
	clock         func() time.Time
	newID         func() string
	scheduleGuard atomic.Bool
}

func New(opts Options) *Service {
	service := &Service{
		permissions: opts.Permissions,
		repository:  opts.Repository,
		objectStore: opts.ObjectStore,
		snapshots:   opts.Snapshots,
		audit:       opts.Audit,
		sealKey:     strings.TrimSpace(opts.SealKey),
		clock:       opts.Clock,
		newID:       opts.NewID,
	}
	if service.clock == nil {
		service.clock = func() time.Time { return time.Now().UTC() }
	}
	if service.newID == nil {
		service.newID = newBackupID
	}
	return service
}

func (s *Service) authorize(ctx context.Context, principal domainidentity.Principal, permission string) error {
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permission)
}

func (s *Service) now() time.Time {
	return s.clock().UTC()
}

func (s *Service) recordAudit(ctx context.Context, principal domainidentity.Principal, action, result, resourceName, summary string) {
	if s.audit == nil {
		return
	}
	meta := requestctx.FromContext(ctx)
	_ = s.audit.Record(ctx, domainaudit.Entry{
		ActorID:       principal.UserID,
		ActorName:     principal.UserName,
		Roles:         principal.Roles,
		Teams:         principal.Teams,
		ResourceKind:  "ControlPlaneBackup",
		ResourceName:  resourceName,
		Action:        action,
		Result:        result,
		Summary:       summary,
		RequestPath:   meta.Path,
		RequestMethod: meta.Method,
		RequestID:     meta.RequestID,
		SourceIP:      meta.SourceIP,
	})
}

func newBackupID() string {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "bk_" + hex.EncodeToString([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
	}
	return "bk_" + hex.EncodeToString(random)
}
