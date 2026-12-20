CREATE TABLE IF NOT EXISTS public.work_devices (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    device_id text NOT NULL,
    hostname text NOT NULL,
    os text NOT NULL,
    arch text NOT NULL,
    app_version text NOT NULL,
    device_fingerprint text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'active',
    last_seen_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT work_devices_status_check CHECK (status IN ('active', 'revoked')),
    CONSTRAINT work_devices_user_device_unique UNIQUE (user_id, device_id)
);

CREATE TABLE IF NOT EXISTS public.work_sync_cursors (
    user_id text NOT NULL,
    device_id text NOT NULL,
    acked_seq bigint NOT NULL DEFAULT 0,
    last_reconciled_at timestamptz,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, device_id)
);

CREATE TABLE IF NOT EXISTS public.work_sync_events (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    device_id text NOT NULL,
    local_seq bigint NOT NULL,
    entity_type text NOT NULL,
    entity_id text NOT NULL,
    session_id text NOT NULL,
    payload_json text NOT NULL,
    content_sha256 text NOT NULL,
    dlp_status text NOT NULL DEFAULT 'clean',
    dlp_data_level text NOT NULL DEFAULT 'unclassified',
    dlp_matched_rules text NOT NULL DEFAULT '[]',
    occurred_at timestamptz NOT NULL,
    ingested_at timestamptz NOT NULL,
    CONSTRAINT work_sync_events_entity_type_check CHECK (entity_type IN ('session', 'message', 'tool_trace', 'feedback', 'artifact')),
    CONSTRAINT work_sync_events_user_device_seq_unique UNIQUE (user_id, device_id, local_seq)
);

CREATE INDEX IF NOT EXISTS idx_work_sync_events_user_session
    ON public.work_sync_events (user_id, session_id, occurred_at DESC);

CREATE TABLE IF NOT EXISTS public.work_sessions (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    device_id text NOT NULL,
    external_session_id text NOT NULL,
    title text NOT NULL DEFAULT '',
    workspace_path text NOT NULL DEFAULT '',
    tags_json text NOT NULL DEFAULT '[]',
    dlp_status text NOT NULL DEFAULT 'clean',
    dlp_data_level text NOT NULL DEFAULT 'unclassified',
    status text NOT NULL DEFAULT 'active',
    message_count integer NOT NULL DEFAULT 0,
    tool_trace_count integer NOT NULL DEFAULT 0,
    last_activity_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT work_sessions_user_external_unique UNIQUE (user_id, external_session_id)
);

CREATE TABLE IF NOT EXISTS public.work_messages (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    device_id text NOT NULL,
    external_session_id text NOT NULL,
    external_message_id text NOT NULL,
    role text NOT NULL DEFAULT '',
    content_preview text NOT NULL DEFAULT '',
    model_id text NOT NULL DEFAULT '',
    feedback_kind text NOT NULL DEFAULT '',
    dlp_status text NOT NULL DEFAULT 'clean',
    dlp_data_level text NOT NULL DEFAULT 'unclassified',
    occurred_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT work_messages_user_external_unique UNIQUE (user_id, external_message_id)
);

CREATE INDEX IF NOT EXISTS idx_work_messages_user_session
    ON public.work_messages (user_id, external_session_id, occurred_at ASC);

CREATE TABLE IF NOT EXISTS public.work_tool_traces (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    device_id text NOT NULL,
    external_session_id text NOT NULL,
    external_trace_id text NOT NULL,
    tool_name text NOT NULL DEFAULT '',
    permission_mode text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT '',
    duration_ms bigint NOT NULL DEFAULT 0,
    dlp_status text NOT NULL DEFAULT 'clean',
    occurred_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    CONSTRAINT work_tool_traces_user_external_unique UNIQUE (user_id, external_trace_id)
);

CREATE INDEX IF NOT EXISTS idx_work_tool_traces_user_session
    ON public.work_tool_traces (user_id, external_session_id, occurred_at DESC);

CREATE TABLE IF NOT EXISTS public.work_artifacts (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    device_id text NOT NULL,
    external_session_id text NOT NULL,
    external_message_id text NOT NULL DEFAULT '',
    file_name text NOT NULL,
    mime_type text NOT NULL,
    size_bytes bigint NOT NULL DEFAULT 0,
    content_sha256 text NOT NULL,
    upload_mode text NOT NULL DEFAULT 'metadata_only',
    storage_key text NOT NULL DEFAULT '',
    dlp_status text NOT NULL DEFAULT 'clean',
    created_at timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_work_artifacts_user_session
    ON public.work_artifacts (user_id, external_session_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.work_feedback_reports (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    device_id text NOT NULL,
    app_version text NOT NULL,
    category text NOT NULL,
    summary text NOT NULL,
    details text NOT NULL DEFAULT '',
    diagnostic_log_excerpt text NOT NULL DEFAULT '',
    session_id text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'received',
    created_at timestamptz NOT NULL,
    CONSTRAINT work_feedback_category_check CHECK (category IN ('bug', 'network', 'model', 'sync', 'other'))
);
