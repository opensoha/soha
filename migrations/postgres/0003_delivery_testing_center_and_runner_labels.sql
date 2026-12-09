-- Task149 B2: First-class Testing Center tables plus B2/B3 shared runner capability labels and upload tickets.
-- Online-safe on PostgreSQL 11+: additive CREATE TABLE IF NOT EXISTS and constant-default ADD COLUMN IF NOT EXISTS.

ALTER TABLE public.execution_tasks
    ADD COLUMN IF NOT EXISTS required_runner_labels jsonb NOT NULL DEFAULT '{}'::jsonb;

CREATE TABLE IF NOT EXISTS public.delivery_test_plans (
    id text PRIMARY KEY,
    application_id text NOT NULL,
    service_id text NOT NULL DEFAULT '',
    plan_key text NOT NULL,
    name text NOT NULL,
    description text NOT NULL DEFAULT '',
    test_kind text NOT NULL DEFAULT 'api',
    execution_mode text NOT NULL DEFAULT 'ci_agent_runner',
    runner_labels jsonb NOT NULL DEFAULT '{}'::jsonb,
    repository_id text NOT NULL DEFAULT '',
    default_ref_type text NOT NULL DEFAULT 'branch',
    default_ref_value text NOT NULL DEFAULT '',
    working_dir text NOT NULL DEFAULT '',
    commands jsonb NOT NULL DEFAULT '[]'::jsonb,
    timeout_seconds integer NOT NULL DEFAULT 600,
    env_vars jsonb NOT NULL DEFAULT '{}'::jsonb,
    secret_refs jsonb NOT NULL DEFAULT '[]'::jsonb,
    endpoint_selector text NOT NULL DEFAULT '',
    report_format text NOT NULL DEFAULT 'junit_xml',
    report_paths jsonb NOT NULL DEFAULT '[]'::jsonb,
    pass_threshold jsonb NOT NULL DEFAULT '{}'::jsonb,
    checklist_schema jsonb NOT NULL DEFAULT '[]'::jsonb,
    enabled boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT '',
    updated_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_delivery_test_plans_app_key UNIQUE (application_id, plan_key)
);

CREATE INDEX IF NOT EXISTS idx_delivery_test_plans_app_service
    ON public.delivery_test_plans (application_id, service_id, enabled);

CREATE TABLE IF NOT EXISTS public.delivery_test_runs (
    id text PRIMARY KEY,
    test_plan_id text NOT NULL,
    test_plan_version integer NOT NULL DEFAULT 1,
    application_id text NOT NULL,
    application_environment_id text NOT NULL,
    service_id text NOT NULL DEFAULT '',
    release_bundle_id text NOT NULL DEFAULT '',
    bundle_artifact_digest text NOT NULL DEFAULT '',
    workflow_run_id text NOT NULL DEFAULT '',
    workflow_node_id text NOT NULL DEFAULT '',
    execution_task_id text NOT NULL DEFAULT '',
    execution_attempt integer NOT NULL DEFAULT 0,
    trigger_source text NOT NULL DEFAULT 'manual',
    status text NOT NULL DEFAULT 'queued',
    verdict_scope text NOT NULL DEFAULT 'diagnostic_only',
    observed_target_proof jsonb NOT NULL DEFAULT '{}'::jsonb,
    invalidation_reason text NOT NULL DEFAULT '',
    total_cases integer NOT NULL DEFAULT 0,
    passed_cases integer NOT NULL DEFAULT 0,
    failed_cases integer NOT NULL DEFAULT 0,
    skipped_cases integer NOT NULL DEFAULT 0,
    duration_ms bigint NOT NULL DEFAULT 0,
    failure_samples jsonb NOT NULL DEFAULT '[]'::jsonb,
    checklist_results jsonb NOT NULL DEFAULT '[]'::jsonb,
    report_artifact_id text NOT NULL DEFAULT '',
    report_format text NOT NULL DEFAULT '',
    injected_endpoints_summary jsonb NOT NULL DEFAULT '{}'::jsonb,
    started_at timestamptz,
    finished_at timestamptz,
    created_by text NOT NULL DEFAULT '',
    submitted_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_delivery_test_runs_app_env_created
    ON public.delivery_test_runs (application_id, application_environment_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_delivery_test_runs_plan_bundle_created
    ON public.delivery_test_runs (test_plan_id, release_bundle_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_delivery_test_runs_evidence_lookup
    ON public.delivery_test_runs (application_id, release_bundle_id, test_plan_id, application_environment_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_delivery_test_runs_execution_task
    ON public.delivery_test_runs (execution_task_id)
    WHERE execution_task_id <> '';

CREATE TABLE IF NOT EXISTS public.delivery_artifact_upload_tickets (
    id text PRIMARY KEY,
    execution_task_id text NOT NULL,
    execution_attempt integer NOT NULL DEFAULT 0,
    release_bundle_id text NOT NULL DEFAULT '',
    artifact_kind text NOT NULL DEFAULT 'test_report',
    relative_path text NOT NULL,
    content_type text NOT NULL DEFAULT 'application/octet-stream',
    max_bytes bigint NOT NULL DEFAULT 4194304,
    token_hash text NOT NULL,
    status text NOT NULL DEFAULT 'issued',
    storage_key text NOT NULL DEFAULT '',
    sha256 text NOT NULL DEFAULT '',
    size_bytes bigint NOT NULL DEFAULT 0,
    artifact_id text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL,
    completed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_delivery_artifact_upload_tickets_task
    ON public.delivery_artifact_upload_tickets (execution_task_id, status);
