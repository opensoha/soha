package backup

import "context"

type Repository interface {
	GetSettings(context.Context) (StoredConfig, error)
	SaveSettings(context.Context, StoredConfig) error
	CreateRecord(context.Context, Record) error
	UpdateRecord(context.Context, Record) error
	GetRecord(context.Context, string) (Record, error)
	ListRecords(context.Context, int) ([]Record, error)
	ListScheduledRecords(context.Context) ([]Record, error)
	DeleteRecord(context.Context, string) error
}

type ObjectStore interface {
	Put(context.Context, ObjectStoreConfig, string, []byte) error
	Get(context.Context, ObjectStoreConfig, string) ([]byte, error)
	Delete(context.Context, ObjectStoreConfig, string) error
	Probe(context.Context, ObjectStoreConfig) (ProbeResult, error)
}

type SnapshotDataPort interface {
	SchemaMigrationVersion(context.Context) (int, error)
	Snapshot(context.Context) ([]TableSnapshot, error)
	Restore(context.Context, Snapshot) ([]string, error)
}
