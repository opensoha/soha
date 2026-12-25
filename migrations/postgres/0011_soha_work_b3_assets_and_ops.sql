ALTER TABLE public.work_sessions
    ADD COLUMN IF NOT EXISTS team_ids_json text NOT NULL DEFAULT '[]';

ALTER TABLE public.work_artifacts
    ADD COLUMN IF NOT EXISTS source_message_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS space_name text NOT NULL DEFAULT 'default',
    ADD COLUMN IF NOT EXISTS category text NOT NULL DEFAULT 'document',
    ADD COLUMN IF NOT EXISTS favorite boolean NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS public.work_catalog_assets (
    id text PRIMARY KEY,
    owner_user_id text NOT NULL,
    kind text NOT NULL,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    visibility text NOT NULL DEFAULT 'department',
    target_team_ids_json text NOT NULL DEFAULT '[]',
    tags_json text NOT NULL DEFAULT '[]',
    definition_json text NOT NULL DEFAULT '{}',
    clone_count integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT work_catalog_assets_kind_check CHECK (kind IN ('assistant', 'team', 'skill', 'http_tool')),
    CONSTRAINT work_catalog_assets_visibility_check CHECK (visibility IN ('private', 'department', 'organization'))
);

CREATE INDEX IF NOT EXISTS idx_work_catalog_assets_kind_updated
    ON public.work_catalog_assets (kind, updated_at DESC);

CREATE TABLE IF NOT EXISTS public.work_project_threads (
    id text PRIMARY KEY,
    project_id text NOT NULL,
    user_id text NOT NULL,
    parent_session_id text NOT NULL DEFAULT '',
    parent_message_id text NOT NULL DEFAULT '',
    title text NOT NULL,
    prompt text NOT NULL,
    status text NOT NULL DEFAULT 'open',
    summary text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT work_project_threads_status_check CHECK (status IN ('open', 'resolved', 'archived'))
);

CREATE INDEX IF NOT EXISTS idx_work_project_threads_user_project
    ON public.work_project_threads (user_id, project_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS public.work_memories (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    scope text NOT NULL,
    project_id text NOT NULL DEFAULT '',
    title text NOT NULL,
    content text NOT NULL,
    tags_json text NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT work_memories_scope_check CHECK (scope IN ('global', 'project'))
);

CREATE INDEX IF NOT EXISTS idx_work_memories_user_scope_project
    ON public.work_memories (user_id, scope, project_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS public.work_extraction_records (
    id text PRIMARY KEY,
    session_id text NOT NULL,
    target_kind text NOT NULL,
    target_id text NOT NULL,
    target_version text NOT NULL DEFAULT '',
    format text NOT NULL DEFAULT '',
    created_by text NOT NULL,
    summary text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL,
    CONSTRAINT work_extraction_records_kind_check CHECK (target_kind IN ('skill', 'dataset'))
);

CREATE INDEX IF NOT EXISTS idx_work_extraction_records_session
    ON public.work_extraction_records (session_id, created_at DESC);
