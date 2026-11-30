package backup

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apierrors "github.com/opensoha/soha/internal/api/errors"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type ConfigService interface {
	GetConfig(context.Context, domainidentity.Principal) (domainbackup.Config, error)
	UpdateConfig(context.Context, domainidentity.Principal, domainbackup.ConfigInput) (domainbackup.Config, error)
	TestConfig(context.Context, domainidentity.Principal, domainbackup.ConfigTestInput) (domainbackup.ConnectionTestResult, error)
}

type ArchiveService interface {
	ListBackups(context.Context, domainidentity.Principal, int) ([]domainbackup.Record, error)
	CreateBackup(context.Context, domainidentity.Principal, string) (domainbackup.Record, error)
	GetBackup(context.Context, domainidentity.Principal, string) (domainbackup.Record, error)
	RestoreBackup(context.Context, domainidentity.Principal, string, domainbackup.RestoreInput) (domainbackup.RestoreResult, error)
	DeleteBackup(context.Context, domainidentity.Principal, string) error
}

type Service interface {
	ConfigService
	ArchiveService
}

type Handler struct {
	config  ConfigService
	archive ArchiveService
}

func New(service Service) *Handler {
	return &Handler{config: service, archive: service}
}

func (h *Handler) GetConfig(c *gin.Context) {
	config, err := h.config.GetConfig(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, toAPIConfig(config))
}

func (h *Handler) UpdateConfig(c *gin.Context) {
	var req sohaapi.ControlPlaneBackupConfigInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid backup configuration payload")
		return
	}
	config, err := h.config.UpdateConfig(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), domainbackup.ConfigInput{
		Enabled:              req.Enabled,
		ScheduleEnabled:      req.ScheduleEnabled,
		IntervalHours:        req.IntervalHours,
		RetentionCount:       req.RetentionCount,
		Endpoint:             req.Endpoint,
		Bucket:               req.Bucket,
		Prefix:               req.Prefix,
		Region:               req.Region,
		ForcePathStyle:       req.ForcePathStyle,
		AccessKeyID:          req.AccessKeyID,
		SecretAccessKey:      req.SecretAccessKey,
		EncryptionPassphrase: req.EncryptionPassphrase,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, toAPIConfig(config))
}

func (h *Handler) TestConfig(c *gin.Context) {
	var req sohaapi.ControlPlaneBackupConfigTestInput
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid backup test payload")
		return
	}
	result, err := h.config.TestConfig(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), domainbackup.ConfigTestInput{
		Endpoint:             req.Endpoint,
		Bucket:               req.Bucket,
		Prefix:               req.Prefix,
		Region:               req.Region,
		ForcePathStyle:       req.ForcePathStyle,
		AccessKeyID:          req.AccessKeyID,
		SecretAccessKey:      req.SecretAccessKey,
		EncryptionPassphrase: req.EncryptionPassphrase,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, toAPIConnectionTest(result))
}

func (h *Handler) ListBackups(c *gin.Context) {
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "limit must be between 1 and 200")
			return
		}
		limit = parsed
	}
	items, err := h.archive.ListBackups(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), limit)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, toAPIRecords(items))
}

func (h *Handler) CreateBackup(c *gin.Context) {
	var req sohaapi.ControlPlaneBackupCreateInput
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid backup create payload")
		return
	}
	record, err := h.archive.CreateBackup(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req.Note)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, toAPIRecord(record))
}

func (h *Handler) GetBackup(c *gin.Context) {
	record, err := h.archive.GetBackup(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("backupId"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, toAPIRecord(record))
}

func (h *Handler) RestoreBackup(c *gin.Context) {
	var req sohaapi.ControlPlaneBackupRestoreInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid backup restore payload")
		return
	}
	result, err := h.archive.RestoreBackup(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("backupId"), domainbackup.RestoreInput{
		DryRun:          req.DryRun,
		ConfirmBackupID: req.ConfirmBackupID,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, toAPIRestoreResult(result))
}

func (h *Handler) DeleteBackup(c *gin.Context) {
	if err := h.archive.DeleteBackup(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("backupId")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
	c.Writer.WriteHeaderNow()
}

func writeError(c *gin.Context, err error) {
	if err == nil {
		err = errors.New("handler returned a nil error")
	}
	_ = c.Error(err)
	apiresponse.Error(c, apierrors.StatusCode(err), apierrors.Code(err), apierrors.Message(err, apierrors.RequestLanguage(c.Request)))
}

func toAPIConfig(config domainbackup.Config) sohaapi.ControlPlaneBackupConfig {
	return sohaapi.ControlPlaneBackupConfig{
		AccessKeyPreview:    config.AccessKeyPreview,
		Bucket:              config.Bucket,
		Enabled:             config.Enabled,
		EncryptionAlgorithm: sohaapi.ControlPlaneBackupEncryptionAlgorithmAES256GCM,
		Endpoint:            config.Endpoint,
		ForcePathStyle:      config.ForcePathStyle,
		HasCredentials:      config.HasCredentials,
		HasEncryptionKey:    config.HasEncryptionKey,
		IntervalHours:       config.IntervalHours,
		KeyFingerprint:      config.KeyFingerprint,
		LastError:           config.LastError,
		LastScheduledRunAt:  config.LastScheduledRunAt,
		NextScheduledRunAt:  config.NextScheduledRunAt,
		Prefix:              config.Prefix,
		Region:              config.Region,
		RetentionCount:      config.RetentionCount,
		ScheduleEnabled:     config.ScheduleEnabled,
		UpdatedAt:           config.UpdatedAt,
		UpdatedBy:           config.UpdatedBy,
	}
}

func toAPIConnectionTest(result domainbackup.ConnectionTestResult) sohaapi.ControlPlaneBackupConnectionTestResult {
	return sohaapi.ControlPlaneBackupConnectionTestResult{
		BucketAccessible: result.BucketAccessible,
		CheckedAt:        result.CheckedAt,
		EncryptionReady:  result.EncryptionReady,
		Message:          result.Message,
		Reachable:        result.Reachable,
		WriteVerified:    result.WriteVerified,
	}
}

func toAPIRecords(items []domainbackup.Record) []sohaapi.ControlPlaneBackupRecord {
	records := make([]sohaapi.ControlPlaneBackupRecord, 0, len(items))
	for _, item := range items {
		records = append(records, toAPIRecord(item))
	}
	return records
}

func toAPIRecord(record domainbackup.Record) sohaapi.ControlPlaneBackupRecord {
	return sohaapi.ControlPlaneBackupRecord{
		CompletedAt:            record.CompletedAt,
		CreatedBy:              record.CreatedBy,
		EncryptionAlgorithm:    sohaapi.ControlPlaneBackupEncryptionAlgorithmAES256GCM,
		ErrorMessage:           record.ErrorMessage,
		ID:                     record.ID,
		KeyFingerprint:         record.KeyFingerprint,
		Note:                   record.Note,
		ObjectKey:              record.ObjectKey,
		RestoredAt:             record.RestoredAt,
		SchemaMigrationVersion: record.SchemaMigrationVersion,
		Sha256Digest:           record.SHA256Digest,
		SizeBytes:              record.SizeBytes,
		StartedAt:              record.StartedAt,
		Status:                 sohaapi.ControlPlaneBackupStatus(record.Status),
		TableCounts:            toAPITableCounts(record.TableCounts),
		TriggerType:            sohaapi.ControlPlaneBackupTriggerType(record.TriggerType),
	}
}

func toAPITableCounts(items []domainbackup.TableCount) []sohaapi.ControlPlaneBackupTableCount {
	counts := make([]sohaapi.ControlPlaneBackupTableCount, 0, len(items))
	for _, item := range items {
		counts = append(counts, sohaapi.ControlPlaneBackupTableCount{Rows: item.Rows, Table: item.Table})
	}
	return counts
}

func toAPIRestoreResult(result domainbackup.RestoreResult) sohaapi.ControlPlaneBackupRestoreResult {
	return sohaapi.ControlPlaneBackupRestoreResult{
		BackupID:               result.BackupID,
		CompletedAt:            result.CompletedAt,
		DryRun:                 result.DryRun,
		Message:                result.Message,
		PreRestoreBackupID:     result.PreRestoreBackupID,
		RestoredTables:         result.RestoredTables,
		SchemaMigrationVersion: result.SchemaMigrationVersion,
		VerifiedIntegrity:      result.VerifiedIntegrity,
	}
}
