package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type stubRolePermissions struct{ matrix map[string][]string }

func (s stubRolePermissions) ListRolePermissions(context.Context) (map[string][]string, error) {
	return s.matrix, nil
}

type fakeRepository struct {
	settings    domainbackup.StoredConfig
	hasSettings bool
	records     map[string]domainbackup.Record
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{records: map[string]domainbackup.Record{}}
}

func (f *fakeRepository) GetSettings(context.Context) (domainbackup.StoredConfig, error) {
	if !f.hasSettings {
		return domainbackup.StoredConfig{}, fmt.Errorf("%w: missing", apperrors.ErrNotFound)
	}
	return f.settings, nil
}

func (f *fakeRepository) SaveSettings(_ context.Context, settings domainbackup.StoredConfig) error {
	f.settings = settings
	f.hasSettings = true
	return nil
}

func (f *fakeRepository) CreateRecord(_ context.Context, record domainbackup.Record) error {
	f.records[record.ID] = record
	return nil
}

func (f *fakeRepository) UpdateRecord(_ context.Context, record domainbackup.Record) error {
	if _, ok := f.records[record.ID]; !ok {
		return fmt.Errorf("%w: missing", apperrors.ErrNotFound)
	}
	f.records[record.ID] = record
	return nil
}

func (f *fakeRepository) GetRecord(_ context.Context, id string) (domainbackup.Record, error) {
	record, ok := f.records[id]
	if !ok {
		return domainbackup.Record{}, fmt.Errorf("%w: missing", apperrors.ErrNotFound)
	}
	return record, nil
}

func (f *fakeRepository) ListRecords(_ context.Context, limit int) ([]domainbackup.Record, error) {
	items := f.sortedRecords()
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (f *fakeRepository) ListScheduledRecords(context.Context) ([]domainbackup.Record, error) {
	items := make([]domainbackup.Record, 0)
	for _, record := range f.sortedRecords() {
		if record.TriggerType == domainbackup.TriggerScheduled {
			items = append(items, record)
		}
	}
	return items, nil
}

func (f *fakeRepository) DeleteRecord(_ context.Context, id string) error {
	if _, ok := f.records[id]; !ok {
		return fmt.Errorf("%w: missing", apperrors.ErrNotFound)
	}
	delete(f.records, id)
	return nil
}

func (f *fakeRepository) sortedRecords() []domainbackup.Record {
	items := make([]domainbackup.Record, 0, len(f.records))
	for _, record := range f.records {
		items = append(items, record)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].StartedAt.Equal(items[j].StartedAt) {
			return items[i].ID < items[j].ID
		}
		return items[i].StartedAt.Before(items[j].StartedAt)
	})
	return items
}

type fakeObjectStore struct {
	objects map[string][]byte
	deleted []string
}

func newFakeObjectStore() *fakeObjectStore {
	return &fakeObjectStore{objects: map[string][]byte{}}
}

func (f *fakeObjectStore) Put(_ context.Context, _ domainbackup.ObjectStoreConfig, key string, data []byte) error {
	f.objects[key] = append([]byte(nil), data...)
	return nil
}

func (f *fakeObjectStore) Get(_ context.Context, _ domainbackup.ObjectStoreConfig, key string) ([]byte, error) {
	data, ok := f.objects[key]
	if !ok {
		return nil, fmt.Errorf("%w: missing object", apperrors.ErrNotFound)
	}
	return append([]byte(nil), data...), nil
}

func (f *fakeObjectStore) Delete(_ context.Context, _ domainbackup.ObjectStoreConfig, key string) error {
	delete(f.objects, key)
	f.deleted = append(f.deleted, key)
	return nil
}

func (f *fakeObjectStore) Probe(context.Context, domainbackup.ObjectStoreConfig) (domainbackup.ProbeResult, error) {
	return domainbackup.ProbeResult{Reachable: true, BucketAccessible: true, WriteVerified: true}, nil
}

type fakeSnapshots struct {
	version       int
	tables        []domainbackup.TableSnapshot
	restoreCalls  int
	lastRestored  domainbackup.Snapshot
	restoreResult []string
}

func (f *fakeSnapshots) SchemaMigrationVersion(context.Context) (int, error) {
	return f.version, nil
}

func (f *fakeSnapshots) Snapshot(context.Context) ([]domainbackup.TableSnapshot, error) {
	return f.tables, nil
}

func (f *fakeSnapshots) Restore(_ context.Context, snapshot domainbackup.Snapshot) ([]string, error) {
	f.restoreCalls++
	f.lastRestored = snapshot
	if f.restoreResult != nil {
		return f.restoreResult, nil
	}
	return snapshot.TableNames(), nil
}

type fakeAudit struct{ entries []domainaudit.Entry }

func (f *fakeAudit) Record(_ context.Context, entry domainaudit.Entry) error {
	f.entries = append(f.entries, entry)
	return nil
}

type testService struct {
	service   *Service
	repo      *fakeRepository
	objects   *fakeObjectStore
	snapshots *fakeSnapshots
	audit     *fakeAudit
	now       time.Time
}

func newTestService(t *testing.T) *testService {
	t.Helper()
	state := &testService{
		repo:      newFakeRepository(),
		objects:   newFakeObjectStore(),
		snapshots: &fakeSnapshots{version: 178, tables: []domainbackup.TableSnapshot{{Name: "settings", RowCount: 2, Rows: json.RawMessage(`[{},{}]`)}}},
		audit:     &fakeAudit{},
		now:       time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
	}
	permissions := appaccess.NewPermissionResolver(stubRolePermissions{matrix: map[string][]string{
		"admin": {PermissionView, PermissionManage},
	}})
	ids := 0
	state.service = New(Options{
		Permissions: permissions,
		Repository:  state.repo,
		ObjectStore: state.objects,
		Snapshots:   state.snapshots,
		Audit:       state.audit,
		SealKey:     "0123456789abcdef0123456789abcdef",
		Clock:       func() time.Time { return state.now },
		NewID: func() string {
			ids++
			return fmt.Sprintf("bk_test_%02d", ids)
		},
	})
	return state
}

func testPrincipal() domainidentity.Principal {
	return domainidentity.Principal{UserID: "user-1", UserName: "admin", Roles: []string{"admin"}}
}

func enabledConfigInput() domainbackup.ConfigInput {
	return domainbackup.ConfigInput{
		Enabled:              true,
		ScheduleEnabled:      true,
		IntervalHours:        24,
		RetentionCount:       2,
		Endpoint:             "http://minio.local:9000",
		Bucket:               "soha-backups",
		Prefix:               "control-plane",
		Region:               "us-east-1",
		ForcePathStyle:       true,
		AccessKeyID:          "AKIA1234567890ABCD",
		SecretAccessKey:      "super-secret-key",
		EncryptionPassphrase: "correct horse battery staple",
	}
}

func configure(t *testing.T, state *testService) domainbackup.Config {
	t.Helper()
	config, err := state.service.UpdateConfig(context.Background(), testPrincipal(), enabledConfigInput())
	if err != nil {
		t.Fatalf("UpdateConfig returned error: %v", err)
	}
	return config
}

func TestUpdateConfigSealsSecretsAndMasksAccessKey(t *testing.T) {
	state := newTestService(t)
	config := configure(t, state)
	if config.AccessKeyPreview != "AKIA****ABCD" {
		t.Fatalf("AccessKeyPreview = %q, want AKIA****ABCD", config.AccessKeyPreview)
	}
	if !config.HasCredentials || !config.HasEncryptionKey {
		t.Fatalf("expected credentials and encryption key flags, got %+v", config)
	}
	stored := state.repo.settings
	if strings.Contains(stored.EncryptedCredentials, "super-secret-key") || strings.Contains(stored.EncryptedCredentials, "AKIA1234567890ABCD") {
		t.Fatal("stored credentials blob leaks plaintext material")
	}
	if strings.Contains(stored.EncryptedPassphrase, "correct horse") {
		t.Fatal("stored passphrase blob leaks plaintext material")
	}
	if len(state.audit.entries) == 0 {
		t.Fatal("expected an audit entry for config update")
	}
}

func TestCreateAndRestoreRoundTrip(t *testing.T) {
	state := newTestService(t)
	configure(t, state)
	record, err := state.service.CreateBackup(context.Background(), testPrincipal(), "manual snapshot")
	if err != nil {
		t.Fatalf("CreateBackup returned error: %v", err)
	}
	if record.Status != domainbackup.StatusSucceeded || record.SizeBytes == 0 {
		t.Fatalf("unexpected record: %+v", record)
	}
	if _, ok := state.objects.objects[record.ObjectKey]; !ok {
		t.Fatalf("backup object %q was not uploaded", record.ObjectKey)
	}

	dryRun, err := state.service.RestoreBackup(context.Background(), testPrincipal(), record.ID, domainbackup.RestoreInput{ConfirmBackupID: record.ID, DryRun: true})
	if err != nil {
		t.Fatalf("dry-run restore returned error: %v", err)
	}
	if !dryRun.VerifiedIntegrity || dryRun.SchemaMigrationVersion != 178 {
		t.Fatalf("unexpected dry-run result: %+v", dryRun)
	}
	if state.snapshots.restoreCalls != 0 {
		t.Fatal("dry-run restore must not mutate the database")
	}

	applied, err := state.service.RestoreBackup(context.Background(), testPrincipal(), record.ID, domainbackup.RestoreInput{ConfirmBackupID: record.ID})
	if err != nil {
		t.Fatalf("restore returned error: %v", err)
	}
	if state.snapshots.restoreCalls != 1 {
		t.Fatalf("restore calls = %d, want 1", state.snapshots.restoreCalls)
	}
	if applied.PreRestoreBackupID == "" {
		t.Fatal("expected a pre-restore backup id")
	}
	if state.repo.records[record.ID].Status != domainbackup.StatusRestored {
		t.Fatalf("record status = %q, want restored", state.repo.records[record.ID].Status)
	}
}

func TestRestoreRequiresMatchingConfirmation(t *testing.T) {
	state := newTestService(t)
	configure(t, state)
	record, err := state.service.CreateBackup(context.Background(), testPrincipal(), "")
	if err != nil {
		t.Fatalf("CreateBackup returned error: %v", err)
	}
	_, err = state.service.RestoreBackup(context.Background(), testPrincipal(), record.ID, domainbackup.RestoreInput{ConfirmBackupID: "bk_other"})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("error = %v, want invalid argument", err)
	}
	if state.snapshots.restoreCalls != 0 {
		t.Fatal("confirmation mismatch must not mutate the database")
	}
}

func TestRestoreFailsClosedOnTamperedDigest(t *testing.T) {
	state := newTestService(t)
	configure(t, state)
	record, err := state.service.CreateBackup(context.Background(), testPrincipal(), "")
	if err != nil {
		t.Fatalf("CreateBackup returned error: %v", err)
	}
	tampered := state.objects.objects[record.ObjectKey]
	tampered[len(tampered)-1] ^= 0xFF
	state.objects.objects[record.ObjectKey] = tampered
	_, err = state.service.RestoreBackup(context.Background(), testPrincipal(), record.ID, domainbackup.RestoreInput{ConfirmBackupID: record.ID})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("error = %v, want invalid argument", err)
	}
	if state.snapshots.restoreCalls != 0 {
		t.Fatal("tampered digest must fail before touching the database")
	}
}

func TestRestoreFailsClosedOnTamperedCiphertext(t *testing.T) {
	state := newTestService(t)
	configure(t, state)
	record, err := state.service.CreateBackup(context.Background(), testPrincipal(), "")
	if err != nil {
		t.Fatalf("CreateBackup returned error: %v", err)
	}
	tampered := state.objects.objects[record.ObjectKey]
	tampered[len(tampered)-1] ^= 0xFF
	state.objects.objects[record.ObjectKey] = tampered
	sum := sha256.Sum256(tampered)
	record.SHA256Digest = hex.EncodeToString(sum[:])
	if err := state.repo.UpdateRecord(context.Background(), record); err != nil {
		t.Fatalf("update record: %v", err)
	}
	_, err = state.service.RestoreBackup(context.Background(), testPrincipal(), record.ID, domainbackup.RestoreInput{ConfirmBackupID: record.ID})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("error = %v, want invalid argument", err)
	}
	if state.snapshots.restoreCalls != 0 {
		t.Fatal("tampered ciphertext must fail before touching the database")
	}
}

func TestRestoreFailsClosedOnWrongPassphrase(t *testing.T) {
	state := newTestService(t)
	configure(t, state)
	record, err := state.service.CreateBackup(context.Background(), testPrincipal(), "")
	if err != nil {
		t.Fatalf("CreateBackup returned error: %v", err)
	}
	input := enabledConfigInput()
	input.EncryptionPassphrase = "a different passphrase"
	if _, err := state.service.UpdateConfig(context.Background(), testPrincipal(), input); err != nil {
		t.Fatalf("UpdateConfig returned error: %v", err)
	}
	_, err = state.service.RestoreBackup(context.Background(), testPrincipal(), record.ID, domainbackup.RestoreInput{ConfirmBackupID: record.ID})
	if !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("error = %v, want invalid argument", err)
	}
	if state.snapshots.restoreCalls != 0 {
		t.Fatal("wrong passphrase must fail before touching the database")
	}
}

func TestEnvelopeRoundTripAndTamperDetection(t *testing.T) {
	sealed, err := sealEnvelope("passphrase", 42, "fingerprint", []byte("payload"))
	if err != nil {
		t.Fatalf("sealEnvelope returned error: %v", err)
	}
	header, plaintext, err := openEnvelope("passphrase", "fingerprint", sealed)
	if err != nil {
		t.Fatalf("openEnvelope returned error: %v", err)
	}
	if header.SchemaMigrationVersion != 42 || string(plaintext) != "payload" {
		t.Fatalf("unexpected envelope round trip: %+v %q", header, plaintext)
	}
	sealed[len(sealed)-1] ^= 0xFF
	if _, _, err := openEnvelope("passphrase", "fingerprint", sealed); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("tampered envelope error = %v, want invalid argument", err)
	}
}

func TestMaskAccessKey(t *testing.T) {
	if got := maskAccessKey("AKIA1234567890ABCD"); got != "AKIA****ABCD" {
		t.Fatalf("maskAccessKey = %q", got)
	}
	if got := maskAccessKey("short"); got != "****" {
		t.Fatalf("maskAccessKey short = %q", got)
	}
}

func TestSchedulerCreatesBackupAndPrunesRetention(t *testing.T) {
	state := newTestService(t)
	config := configure(t, state)
	_ = config
	state.repo.settings.IntervalHours = 1
	state.repo.settings.RetentionCount = 2
	state.repo.settings.NextScheduledRunAt = timePtr(state.now.Add(-time.Minute))
	for i := 0; i < 4; i++ {
		if err := state.service.runScheduledCycle(context.Background()); err != nil {
			t.Fatalf("runScheduledCycle returned error: %v", err)
		}
		state.now = state.now.Add(2 * time.Hour)
	}
	scheduled, err := state.repo.ListScheduledRecords(context.Background())
	if err != nil {
		t.Fatalf("ListScheduledRecords returned error: %v", err)
	}
	if len(scheduled) != 2 {
		t.Fatalf("scheduled records = %d, want 2 after retention", len(scheduled))
	}
	if len(state.objects.deleted) == 0 {
		t.Fatal("expected pruned objects to be deleted from object storage")
	}
	if state.repo.settings.LastScheduledRunAt == nil || state.repo.settings.NextScheduledRunAt == nil {
		t.Fatal("expected scheduler timestamps to be updated")
	}
}

func TestSchedulerSkipsWhenDisabled(t *testing.T) {
	state := newTestService(t)
	configure(t, state)
	state.repo.settings.ScheduleEnabled = false
	state.repo.settings.NextScheduledRunAt = timePtr(state.now.Add(-time.Hour))
	if err := state.service.runScheduledCycle(context.Background()); err != nil {
		t.Fatalf("runScheduledCycle returned error: %v", err)
	}
	if len(state.repo.records) != 0 {
		t.Fatalf("records = %d, want none when scheduling is disabled", len(state.repo.records))
	}
}

func timePtr(value time.Time) *time.Time { return &value }
