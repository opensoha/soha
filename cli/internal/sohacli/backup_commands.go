package sohacli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

const backupBasePath = "/api/v1/settings/backups"

func backupCommandSpec() commandSpec {
	return commandSpec{
		Name:    "backup",
		Usage:   "soha backup <config|list|get|create|restore|delete> [options]",
		Summary: "Configure, create, inspect, restore, and delete encrypted control-plane backups",
		Examples: []string{
			"soha backup config get --output json --profile local",
			"soha backup config set --enabled --bucket soha-backups --endpoint https://minio.example.com --access-key-id AKIA... --secret-access-key ... --passphrase ... --profile local",
			"soha backup list --limit 20 --output json --profile local",
			"soha backup create --note \"before upgrade\" --profile local",
			"soha backup restore bk_123 --dry-run --confirm bk_123 --profile local",
			"soha backup delete bk_123 --profile local",
		},
		Subcommands: []commandSpec{
			{
				Name:    "config",
				Usage:   "soha backup config <get|set|test> [options]",
				Summary: "Read, update, or test the encrypted control-plane backup destination",
				Subcommands: []commandSpec{
					{Name: "get", Usage: "soha backup config get [--profile NAME] [--output text|json]", Summary: "Read redacted backup configuration"},
					{
						Name:    "set",
						Usage:   "soha backup config set [--enabled] [--schedule-enabled] [--interval-hours N] [--retention-count N] [--endpoint URL] [--bucket NAME] [--prefix PATH] [--region REGION] [--force-path-style] [--access-key-id ID] [--secret-access-key SECRET] [--passphrase SECRET] [--profile NAME] [--output text|json]",
						Summary: "Update backup destination settings; secrets are sealed server-side and never printed",
					},
					{
						Name:    "test",
						Usage:   "soha backup config test [--endpoint URL] [--bucket NAME] [--prefix PATH] [--region REGION] [--force-path-style] [--access-key-id ID] [--secret-access-key SECRET] [--passphrase SECRET] [--profile NAME] [--output text|json]",
						Summary: "Verify destination reachability, write access, and encryption readiness",
					},
				},
			},
			{Name: "list", Usage: "soha backup list [--limit N] [--profile NAME] [--output text|json]", Summary: "List control-plane backups newest first"},
			{Name: "get", Usage: "soha backup get <backup-id> [--profile NAME] [--output text|json]", Summary: "Show one control-plane backup record"},
			{Name: "create", Usage: "soha backup create [--note TEXT] [--profile NAME] [--output text|json]", Summary: "Create an encrypted control-plane snapshot now"},
			{Name: "restore", Usage: "soha backup restore <backup-id> --confirm <backup-id> [--dry-run] [--profile NAME] [--output text|json]", Summary: "Verify or restore a control-plane snapshot; confirmation must match the backup id"},
			{Name: "delete", Usage: "soha backup delete <backup-id> [--profile NAME] [--output text|json]", Summary: "Delete one control-plane backup and its stored object"},
		},
		Handler: runBackup,
	}
}

func runBackup(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "backup requires a subcommand: config, list, get, create, restore, or delete"}
	}
	switch args[0] {
	case "config":
		return runBackupConfig(ctx, args[1:], rt)
	case "list":
		return runBackupList(ctx, args[1:], rt)
	case "get":
		return runBackupGet(ctx, args[1:], rt)
	case "create":
		return runBackupCreate(ctx, args[1:], rt)
	case "restore":
		return runBackupRestore(ctx, args[1:], rt)
	case "delete":
		return runBackupDelete(ctx, args[1:], rt)
	default:
		return usageError{message: fmt.Sprintf("unknown backup command %q", args[0])}
	}
}

func runBackupConfig(ctx context.Context, args []string, rt Runtime) error {
	if len(args) == 0 {
		return usageError{message: "backup config requires get, set, or test"}
	}
	switch args[0] {
	case "get":
		return runBackupConfigGet(ctx, args[1:], rt)
	case "set":
		return runBackupConfigSet(ctx, args[1:], rt)
	case "test":
		return runBackupConfigTest(ctx, args[1:], rt)
	default:
		return usageError{message: fmt.Sprintf("unknown backup config command %q", args[0])}
	}
}

func runBackupConfigGet(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("backup config get", args, rt)
	profile := fs.String("profile", "", "profile name")
	output := fs.String("output", "text", "output format: text or json")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "backup config get does not accept positional arguments"}
	}
	format, err := normalizeOutputFormat(*output, "text", "json")
	if err != nil {
		return usageError{message: err.Error()}
	}
	client, err := loadBackupClient(ctx, rt, *profile)
	if err != nil {
		return err
	}
	var out sohaapi.ControlPlaneBackupConfigEnvelope
	if err := client.doJSON(ctx, http.MethodGet, backupBasePath+"/config", client.Token, nil, nil, &out); err != nil {
		return err
	}
	return writeBackupConfigOutput(rt.Out, format, out.Data)
}

func runBackupConfigSet(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("backup config set", args, rt)
	profile := fs.String("profile", "", "profile name")
	output := fs.String("output", "text", "output format: text or json")
	enabled := fs.Bool("enabled", false, "enable backups")
	scheduleEnabled := fs.Bool("schedule-enabled", false, "enable scheduled backups")
	intervalHours := fs.Int("interval-hours", 0, "scheduled backup interval in hours")
	retentionCount := fs.Int("retention-count", 0, "number of scheduled backups to retain")
	endpoint := fs.String("endpoint", "", "S3/MinIO endpoint URL")
	bucket := fs.String("bucket", "", "bucket name")
	prefix := fs.String("prefix", "", "object key prefix")
	region := fs.String("region", "", "S3 region")
	forcePathStyle := fs.Bool("force-path-style", false, "use path-style bucket addressing")
	accessKeyID := fs.String("access-key-id", "", "S3 access key id")
	secretAccessKey := fs.String("secret-access-key", "", "S3 secret access key")
	passphrase := fs.String("passphrase", "", "backup encryption passphrase")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "backup config set does not accept positional arguments"}
	}
	format, err := normalizeOutputFormat(*output, "text", "json")
	if err != nil {
		return usageError{message: err.Error()}
	}
	client, err := loadBackupClient(ctx, rt, *profile)
	if err != nil {
		return err
	}
	var current sohaapi.ControlPlaneBackupConfigEnvelope
	if err := client.doJSON(ctx, http.MethodGet, backupBasePath+"/config", client.Token, nil, nil, &current); err != nil {
		return err
	}
	input := sohaapi.ControlPlaneBackupConfigInput{
		Enabled:         current.Data.Enabled,
		ScheduleEnabled: current.Data.ScheduleEnabled,
		IntervalHours:   current.Data.IntervalHours,
		RetentionCount:  current.Data.RetentionCount,
		Endpoint:        current.Data.Endpoint,
		Bucket:          current.Data.Bucket,
		Prefix:          current.Data.Prefix,
		Region:          current.Data.Region,
		ForcePathStyle:  current.Data.ForcePathStyle,
	}
	if hostFlagWasSet(fs, "enabled") {
		input.Enabled = *enabled
	}
	if hostFlagWasSet(fs, "schedule-enabled") {
		input.ScheduleEnabled = *scheduleEnabled
	}
	if hostFlagWasSet(fs, "interval-hours") {
		input.IntervalHours = *intervalHours
	}
	if hostFlagWasSet(fs, "retention-count") {
		input.RetentionCount = *retentionCount
	}
	if hostFlagWasSet(fs, "endpoint") {
		input.Endpoint = strings.TrimSpace(*endpoint)
	}
	if hostFlagWasSet(fs, "bucket") {
		input.Bucket = strings.TrimSpace(*bucket)
	}
	if hostFlagWasSet(fs, "prefix") {
		input.Prefix = strings.Trim(strings.TrimSpace(*prefix), "/")
	}
	if hostFlagWasSet(fs, "region") {
		input.Region = strings.TrimSpace(*region)
	}
	if hostFlagWasSet(fs, "force-path-style") {
		input.ForcePathStyle = *forcePathStyle
	}
	if hostFlagWasSet(fs, "access-key-id") {
		input.AccessKeyID = strings.TrimSpace(*accessKeyID)
	}
	if hostFlagWasSet(fs, "secret-access-key") {
		input.SecretAccessKey = strings.TrimSpace(*secretAccessKey)
	}
	if hostFlagWasSet(fs, "passphrase") {
		input.EncryptionPassphrase = *passphrase
	}
	var out sohaapi.ControlPlaneBackupConfigEnvelope
	if err := client.doJSON(ctx, http.MethodPut, backupBasePath+"/config", client.Token, nil, input, &out); err != nil {
		return redactBackupError(err, input.AccessKeyID, input.SecretAccessKey, input.EncryptionPassphrase)
	}
	return writeBackupConfigOutput(rt.Out, format, out.Data)
}

func runBackupConfigTest(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("backup config test", args, rt)
	profile := fs.String("profile", "", "profile name")
	output := fs.String("output", "text", "output format: text or json")
	endpoint := fs.String("endpoint", "", "S3/MinIO endpoint URL")
	bucket := fs.String("bucket", "", "bucket name")
	prefix := fs.String("prefix", "", "object key prefix")
	region := fs.String("region", "", "S3 region")
	forcePathStyle := fs.Bool("force-path-style", false, "use path-style bucket addressing")
	accessKeyID := fs.String("access-key-id", "", "S3 access key id")
	secretAccessKey := fs.String("secret-access-key", "", "S3 secret access key")
	passphrase := fs.String("passphrase", "", "backup encryption passphrase")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "backup config test does not accept positional arguments"}
	}
	format, err := normalizeOutputFormat(*output, "text", "json")
	if err != nil {
		return usageError{message: err.Error()}
	}
	input := sohaapi.ControlPlaneBackupConfigTestInput{}
	if hostFlagWasSet(fs, "endpoint") {
		input.Endpoint = strings.TrimSpace(*endpoint)
	}
	if hostFlagWasSet(fs, "bucket") {
		input.Bucket = strings.TrimSpace(*bucket)
	}
	if hostFlagWasSet(fs, "prefix") {
		input.Prefix = strings.Trim(strings.TrimSpace(*prefix), "/")
	}
	if hostFlagWasSet(fs, "region") {
		input.Region = strings.TrimSpace(*region)
	}
	if hostFlagWasSet(fs, "force-path-style") {
		input.ForcePathStyle = *forcePathStyle
	}
	if hostFlagWasSet(fs, "access-key-id") {
		input.AccessKeyID = strings.TrimSpace(*accessKeyID)
	}
	if hostFlagWasSet(fs, "secret-access-key") {
		input.SecretAccessKey = strings.TrimSpace(*secretAccessKey)
	}
	if hostFlagWasSet(fs, "passphrase") {
		input.EncryptionPassphrase = *passphrase
	}
	client, err := loadBackupClient(ctx, rt, *profile)
	if err != nil {
		return err
	}
	var out sohaapi.ControlPlaneBackupConnectionTestEnvelope
	if err := client.doJSON(ctx, http.MethodPost, backupBasePath+"/config/test", client.Token, nil, input, &out); err != nil {
		return redactBackupError(err, input.AccessKeyID, input.SecretAccessKey, input.EncryptionPassphrase)
	}
	return writeBackupConnectionTestOutput(rt.Out, format, out.Data)
}

func runBackupList(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("backup list", args, rt)
	profile := fs.String("profile", "", "profile name")
	output := fs.String("output", "text", "output format: text or json")
	limit := fs.Int("limit", 50, "maximum records (1..200)")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "backup list does not accept positional arguments"}
	}
	format, err := normalizeOutputFormat(*output, "text", "json")
	if err != nil {
		return usageError{message: err.Error()}
	}
	if *limit < 1 || *limit > 200 {
		return usageError{message: "--limit must be between 1 and 200"}
	}
	client, err := loadBackupClient(ctx, rt, *profile)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("%s?limit=%d", backupBasePath, *limit)
	var out sohaapi.ControlPlaneBackupListEnvelope
	if err := client.doJSON(ctx, http.MethodGet, path, client.Token, nil, nil, &out); err != nil {
		return err
	}
	return writeBackupListOutput(rt.Out, format, out.Items)
}

func runBackupGet(ctx context.Context, args []string, rt Runtime) error {
	return runBackupRecordAction(ctx, "get", args, rt)
}

func runBackupCreate(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("backup create", args, rt)
	profile := fs.String("profile", "", "profile name")
	output := fs.String("output", "text", "output format: text or json")
	note := fs.String("note", "", "backup note")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(positionals) != 0 {
		return usageError{message: "backup create does not accept positional arguments"}
	}
	format, err := normalizeOutputFormat(*output, "text", "json")
	if err != nil {
		return usageError{message: err.Error()}
	}
	client, err := loadBackupClient(ctx, rt, *profile)
	if err != nil {
		return err
	}
	var out sohaapi.ControlPlaneBackupEnvelope
	input := sohaapi.ControlPlaneBackupCreateInput{Note: strings.TrimSpace(*note)}
	if err := client.doJSON(ctx, http.MethodPost, backupBasePath, client.Token, nil, input, &out); err != nil {
		return err
	}
	return writeBackupRecordOutput(rt.Out, format, out.Data)
}

func runBackupDelete(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("backup delete", args, rt)
	profile := fs.String("profile", "", "profile name")
	output := fs.String("output", "text", "output format: text or json")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	id, err := singleBackupID(positionals, "delete")
	if err != nil {
		return err
	}
	format, err := normalizeOutputFormat(*output, "text", "json")
	if err != nil {
		return usageError{message: err.Error()}
	}
	client, err := loadBackupClient(ctx, rt, *profile)
	if err != nil {
		return err
	}
	if err := client.doJSON(ctx, http.MethodDelete, backupRecordPath(id), client.Token, nil, nil, nil); err != nil {
		return err
	}
	return writeBackupDeleteOutput(rt.Out, format, id)
}

func runBackupRestore(ctx context.Context, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("backup restore", args, rt)
	profile := fs.String("profile", "", "profile name")
	output := fs.String("output", "text", "output format: text or json")
	dryRun := fs.Bool("dry-run", false, "verify integrity without applying changes")
	confirm := fs.String("confirm", "", "repeat the backup id to confirm restore")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	id, err := singleBackupID(positionals, "restore")
	if err != nil {
		return err
	}
	if strings.TrimSpace(*confirm) != id {
		return usageError{message: "--confirm must repeat the backup id exactly"}
	}
	format, err := normalizeOutputFormat(*output, "text", "json")
	if err != nil {
		return usageError{message: err.Error()}
	}
	client, err := loadBackupClient(ctx, rt, *profile)
	if err != nil {
		return err
	}
	input := sohaapi.ControlPlaneBackupRestoreInput{ConfirmBackupID: id, DryRun: *dryRun}
	var out sohaapi.ControlPlaneBackupRestoreEnvelope
	if err := client.doJSON(ctx, http.MethodPost, backupRecordPath(id)+"/restore", client.Token, nil, input, &out); err != nil {
		return err
	}
	return writeBackupRestoreOutput(rt.Out, format, out.Data)
}

func runBackupRecordAction(ctx context.Context, action string, args []string, rt Runtime) error {
	fs := newRuntimeFlagSet("backup "+action, args, rt)
	profile := fs.String("profile", "", "profile name")
	output := fs.String("output", "text", "output format: text or json")
	positionals, err := parseHostInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	id, err := singleBackupID(positionals, action)
	if err != nil {
		return err
	}
	format, err := normalizeOutputFormat(*output, "text", "json")
	if err != nil {
		return usageError{message: err.Error()}
	}
	client, err := loadBackupClient(ctx, rt, *profile)
	if err != nil {
		return err
	}
	var out sohaapi.ControlPlaneBackupEnvelope
	if err := client.doJSON(ctx, http.MethodGet, backupRecordPath(id), client.Token, nil, nil, &out); err != nil {
		return err
	}
	return writeBackupRecordOutput(rt.Out, format, out.Data)
}

func loadBackupClient(ctx context.Context, rt Runtime, profile string) (APIClient, error) {
	_, _, resolved, err := loadRuntimeProfile(ctx, rt, profile)
	if err != nil {
		return APIClient{}, err
	}
	return gatewayClient(rt, resolved), nil
}

func backupRecordPath(id string) string {
	return backupBasePath + "/" + url.PathEscape(strings.TrimSpace(id))
}

func singleBackupID(positionals []string, action string) (string, error) {
	if len(positionals) != 1 || strings.TrimSpace(positionals[0]) == "" {
		return "", usageError{message: fmt.Sprintf("backup %s requires exactly one backup id", action)}
	}
	return strings.TrimSpace(positionals[0]), nil
}

type redactedBackupError struct {
	err     error
	message string
}

func (e *redactedBackupError) Error() string { return e.message }

func (e *redactedBackupError) Unwrap() error { return e.err }

func redactBackupError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	redacted := false
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if secret == "" {
			continue
		}
		if strings.Contains(message, secret) {
			message = strings.ReplaceAll(message, secret, "[REDACTED]")
			redacted = true
		}
		if quoted, quoteErr := json.Marshal(secret); quoteErr == nil && len(quoted) > 2 {
			escaped := string(quoted[1 : len(quoted)-1])
			if escaped != secret && strings.Contains(message, escaped) {
				message = strings.ReplaceAll(message, escaped, "[REDACTED]")
				redacted = true
			}
		}
	}
	if !redacted {
		return err
	}
	return &redactedBackupError{err: err, message: message}
}

func writeBackupConfigOutput(out io.Writer, format string, config sohaapi.ControlPlaneBackupConfig) error {
	if format == "json" {
		return writePrettyJSON(out, config)
	}
	writer := newCheckedWriter(out)
	writer.Printf("enabled: %t\n", config.Enabled)
	writer.Printf("scheduleEnabled: %t\n", config.ScheduleEnabled)
	writer.Printf("intervalHours: %d\n", config.IntervalHours)
	writer.Printf("retentionCount: %d\n", config.RetentionCount)
	writer.Printf("endpoint: %s\n", config.Endpoint)
	writer.Printf("bucket: %s\n", config.Bucket)
	writer.Printf("prefix: %s\n", config.Prefix)
	writer.Printf("region: %s\n", config.Region)
	writer.Printf("forcePathStyle: %t\n", config.ForcePathStyle)
	writer.Printf("accessKeyPreview: %s\n", config.AccessKeyPreview)
	writer.Printf("hasCredentials: %t\n", config.HasCredentials)
	writer.Printf("hasEncryptionKey: %t\n", config.HasEncryptionKey)
	writer.Printf("encryptionAlgorithm: %s\n", config.EncryptionAlgorithm)
	writer.Printf("keyFingerprint: %s\n", config.KeyFingerprint)
	writer.Printf("lastScheduledRunAt: %s\n", formatOptionalTime(config.LastScheduledRunAt))
	writer.Printf("nextScheduledRunAt: %s\n", formatOptionalTime(config.NextScheduledRunAt))
	writer.Printf("lastError: %s\n", config.LastError)
	writer.Printf("updatedAt: %s\n", formatOptionalTimeValue(config.UpdatedAt))
	return writer.Err()
}

func writeBackupConnectionTestOutput(out io.Writer, format string, result sohaapi.ControlPlaneBackupConnectionTestResult) error {
	if format == "json" {
		return writePrettyJSON(out, result)
	}
	writer := newCheckedWriter(out)
	writer.Printf("reachable: %t\n", result.Reachable)
	writer.Printf("bucketAccessible: %t\n", result.BucketAccessible)
	writer.Printf("writeVerified: %t\n", result.WriteVerified)
	writer.Printf("encryptionReady: %t\n", result.EncryptionReady)
	writer.Printf("message: %s\n", result.Message)
	writer.Printf("checkedAt: %s\n", formatOptionalTimeValue(result.CheckedAt))
	return writer.Err()
}

func writeBackupListOutput(out io.Writer, format string, items []sohaapi.ControlPlaneBackupRecord) error {
	if format == "json" {
		return writePrettyJSON(out, items)
	}
	writer := newCheckedWriter(out)
	if len(items) == 0 {
		writer.Println("no control-plane backups found")
		return writer.Err()
	}
	writer.Printf("%-28s %-10s %-12s %-20s\n", "ID", "STATUS", "TRIGGER", "STARTED")
	for _, item := range items {
		writer.Printf("%-28s %-10s %-12s %-20s\n", item.ID, item.Status, item.TriggerType, item.StartedAt.UTC().Format(time.RFC3339))
	}
	return writer.Err()
}

func writeBackupRecordOutput(out io.Writer, format string, record sohaapi.ControlPlaneBackupRecord) error {
	if format == "json" {
		return writePrettyJSON(out, record)
	}
	writer := newCheckedWriter(out)
	writer.Printf("id: %s\n", record.ID)
	writer.Printf("status: %s\n", record.Status)
	writer.Printf("triggerType: %s\n", record.TriggerType)
	writer.Printf("sizeBytes: %d\n", record.SizeBytes)
	writer.Printf("sha256Digest: %s\n", record.Sha256Digest)
	writer.Printf("encryptionAlgorithm: %s\n", record.EncryptionAlgorithm)
	writer.Printf("schemaMigrationVersion: %d\n", record.SchemaMigrationVersion)
	writer.Printf("objectKey: %s\n", record.ObjectKey)
	writer.Printf("note: %s\n", record.Note)
	writer.Printf("errorMessage: %s\n", record.ErrorMessage)
	writer.Printf("createdBy: %s\n", record.CreatedBy)
	writer.Printf("startedAt: %s\n", formatOptionalTimeValue(record.StartedAt))
	writer.Printf("completedAt: %s\n", formatOptionalTime(record.CompletedAt))
	writer.Printf("restoredAt: %s\n", formatOptionalTime(record.RestoredAt))
	writer.Printf("tables: %d\n", len(record.TableCounts))
	return writer.Err()
}

func writeBackupRestoreOutput(out io.Writer, format string, result sohaapi.ControlPlaneBackupRestoreResult) error {
	if format == "json" {
		return writePrettyJSON(out, result)
	}
	writer := newCheckedWriter(out)
	writer.Printf("backupId: %s\n", result.BackupID)
	writer.Printf("dryRun: %t\n", result.DryRun)
	writer.Printf("verifiedIntegrity: %t\n", result.VerifiedIntegrity)
	writer.Printf("schemaMigrationVersion: %d\n", result.SchemaMigrationVersion)
	writer.Printf("restoredTables: %s\n", strings.Join(result.RestoredTables, ", "))
	writer.Printf("preRestoreBackupId: %s\n", result.PreRestoreBackupID)
	writer.Printf("message: %s\n", result.Message)
	writer.Printf("completedAt: %s\n", formatOptionalTimeValue(result.CompletedAt))
	return writer.Err()
}

func writeBackupDeleteOutput(out io.Writer, format string, id string) error {
	if format == "json" {
		return writePrettyJSON(out, map[string]string{"id": id, "status": "deleted"})
	}
	_, err := fmt.Fprintf(out, "deleted %s\n", id)
	return err
}

func formatOptionalTime(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func formatOptionalTimeValue(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}
