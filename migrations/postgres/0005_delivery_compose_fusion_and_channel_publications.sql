-- Task149 B4a: Docker Compose runtime fusion, controlled config-file artifact mounts,
-- and App/artifact multi-channel distribution (artifact_publish) with pending_channel_ack
-- and per-file sha256 reverse traceability.
-- Online-safe on PostgreSQL 11+: nullable ADD COLUMN IF NOT EXISTS and additive CREATE TABLE IF NOT EXISTS.

ALTER TABLE public.release_targets
    ADD COLUMN IF NOT EXISTS artifact_publish_config jsonb;

ALTER TABLE public.release_targets
    DROP CONSTRAINT IF EXISTS release_targets_runtime_identity;

ALTER TABLE public.release_targets
    ADD CONSTRAINT release_targets_runtime_identity CHECK (
        (executor_kind = 'docker_compose'::text AND cluster_id IS NULL AND docker_configuration IS NOT NULL AND jsonb_typeof(docker_configuration) = 'object'::text)
        OR (executor_kind = 'artifact_publish'::text AND cluster_id IS NULL AND artifact_publish_config IS NOT NULL AND jsonb_typeof(artifact_publish_config) = 'object'::text)
        OR (executor_kind NOT IN ('docker_compose'::text, 'artifact_publish'::text) AND cluster_id IS NOT NULL)
    );

CREATE TABLE IF NOT EXISTS public.delivery_channel_publications (
    id text PRIMARY KEY,
    application_id text NOT NULL,
    application_environment_id text NOT NULL,
    service_id text NOT NULL DEFAULT '',
    target_id text NOT NULL DEFAULT '',
    release_bundle_id text NOT NULL,
    delivery_plan_id text NOT NULL DEFAULT '',
    execution_task_id text NOT NULL DEFAULT '',
    channel_kind text NOT NULL,
    channel_key text NOT NULL DEFAULT '',
    channel_name text NOT NULL DEFAULT '',
    version text NOT NULL DEFAULT '',
    manifest_digest text NOT NULL DEFAULT '',
    selected_file_digests jsonb NOT NULL DEFAULT '[]'::jsonb,
    execution_status text NOT NULL DEFAULT 'queued',
    target_effective_status text NOT NULL DEFAULT 'pending',
    verification_status text NOT NULL DEFAULT 'pending',
    external_reference_id text NOT NULL DEFAULT '',
    external_url text NOT NULL DEFAULT '',
    download_url text NOT NULL DEFAULT '',
    preview_url text NOT NULL DEFAULT '',
    probe_url text NOT NULL DEFAULT '',
    ack_token_hash text NOT NULL DEFAULT '',
    ack_secret_ref text NOT NULL DEFAULT '',
    last_probe_at timestamptz,
    published_at timestamptz,
    withdrawn_at timestamptz,
    error_message text NOT NULL DEFAULT '',
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_delivery_channel_publications_app_env_created
    ON public.delivery_channel_publications (application_id, application_environment_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_delivery_channel_publications_bundle_created
    ON public.delivery_channel_publications (release_bundle_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_delivery_channel_publications_selected_files_gin
    ON public.delivery_channel_publications USING gin (selected_file_digests jsonb_path_ops);

CREATE INDEX IF NOT EXISTS idx_delivery_channel_publications_manifest_digest
    ON public.delivery_channel_publications (manifest_digest)
    WHERE manifest_digest <> '';
