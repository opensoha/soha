SELECT pg_catalog.set_config('search_path', '', false);

CREATE TABLE IF NOT EXISTS public.control_plane_backup_settings (
    tenant_id text PRIMARY KEY DEFAULT 'default' CHECK (tenant_id = 'default'),
    enabled boolean NOT NULL DEFAULT false,
    schedule_enabled boolean NOT NULL DEFAULT false,
    interval_hours integer NOT NULL DEFAULT 24 CHECK (interval_hours > 0),
    retention_count integer NOT NULL DEFAULT 7 CHECK (retention_count > 0),
    endpoint text NOT NULL DEFAULT '',
    bucket text NOT NULL DEFAULT '',
    prefix text NOT NULL DEFAULT '',
    region text NOT NULL DEFAULT '',
    force_path_style boolean NOT NULL DEFAULT false,
    access_key_preview text NOT NULL DEFAULT '',
    encrypted_credentials_blob text NOT NULL DEFAULT '',
    encrypted_passphrase_blob text NOT NULL DEFAULT '',
    key_fingerprint text NOT NULL DEFAULT '',
    last_scheduled_run_at timestamptz,
    next_scheduled_run_at timestamptz,
    last_error text NOT NULL DEFAULT '',
    updated_by text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO public.control_plane_backup_settings (tenant_id)
VALUES ('default')
ON CONFLICT (tenant_id) DO NOTHING;

CREATE TABLE IF NOT EXISTS public.control_plane_backup_records (
    id text PRIMARY KEY,
    trigger_type text NOT NULL CHECK (trigger_type IN ('manual', 'scheduled', 'pre_restore')),
    status text NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'restored')),
    object_key text NOT NULL DEFAULT '',
    size_bytes bigint NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    sha256_digest text NOT NULL DEFAULT '',
    encryption_algorithm text NOT NULL DEFAULT 'aes-256-gcm',
    key_fingerprint text NOT NULL DEFAULT '',
    schema_migration_version integer NOT NULL DEFAULT 0 CHECK (schema_migration_version >= 0),
    table_counts_json jsonb NOT NULL DEFAULT '[]'::jsonb,
    note text NOT NULL DEFAULT '',
    error_message text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    started_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    restored_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_control_plane_backup_records_started_at
    ON public.control_plane_backup_records (started_at DESC);

CREATE INDEX IF NOT EXISTS idx_control_plane_backup_records_trigger_type
    ON public.control_plane_backup_records (trigger_type);
