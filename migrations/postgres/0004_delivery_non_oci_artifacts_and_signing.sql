-- Task149 B3: Non-OCI immutable artifacts, multi-file ReleaseBundle manifests,
-- chunked upload ticket extensions, trusted runner identities, and Ed25519 signing keys.
-- Online-safe on PostgreSQL 11+: additive CREATE TABLE IF NOT EXISTS,
-- constant-default ADD COLUMN IF NOT EXISTS, and additive indexes.

ALTER TABLE public.release_bundles
    ADD COLUMN IF NOT EXISTS artifact_kind text NOT NULL DEFAULT 'oci_image',
    ADD COLUMN IF NOT EXISTS manifest_digest text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS package_files jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS signature_status text NOT NULL DEFAULT 'unsigned',
    ADD COLUMN IF NOT EXISTS signature_key_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS signature_payload text NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_release_bundles_artifact_kind_created
    ON public.release_bundles (application_id, artifact_kind, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_release_bundles_manifest_digest
    ON public.release_bundles (manifest_digest)
    WHERE manifest_digest <> '';

CREATE INDEX IF NOT EXISTS idx_release_bundles_package_files_gin
    ON public.release_bundles USING gin (package_files jsonb_path_ops);

ALTER TABLE public.delivery_artifact_upload_tickets
    ADD COLUMN IF NOT EXISTS storage_integration_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS upload_mode text NOT NULL DEFAULT 'single',
    ADD COLUMN IF NOT EXISTS expected_part_count integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS uploaded_parts jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS file_metadata jsonb NOT NULL DEFAULT '{}'::jsonb;

CREATE INDEX IF NOT EXISTS idx_execution_artifacts_digest
    ON public.execution_artifacts (digest)
    WHERE digest <> '';

CREATE TABLE IF NOT EXISTS public.delivery_runner_identities (
    id text PRIMARY KEY,
    agent_id text NOT NULL,
    display_name text NOT NULL DEFAULT '',
    trusted_labels jsonb NOT NULL DEFAULT '{}'::jsonb,
    allow_secret_lease boolean NOT NULL DEFAULT false,
    allowed_secret_purposes jsonb NOT NULL DEFAULT '[]'::jsonb,
    enabled boolean NOT NULL DEFAULT true,
    notes text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    updated_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_delivery_runner_identities_agent_id UNIQUE (agent_id)
);

CREATE INDEX IF NOT EXISTS idx_delivery_runner_identities_enabled
    ON public.delivery_runner_identities (enabled, agent_id);

CREATE TABLE IF NOT EXISTS public.delivery_signing_keys (
    id text PRIMARY KEY,
    key_id text NOT NULL,
    name text NOT NULL,
    algorithm text NOT NULL DEFAULT 'ed25519',
    public_key_pem text NOT NULL,
    application_id text NOT NULL DEFAULT '',
    enabled boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_delivery_signing_keys_key_id UNIQUE (key_id)
);

CREATE INDEX IF NOT EXISTS idx_delivery_signing_keys_scope
    ON public.delivery_signing_keys (application_id, enabled);
