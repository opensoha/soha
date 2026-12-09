-- Task149 B4b: Virtual Machine dual-channel delivery (ssh_relay + vm_agent),
-- per-host three-state partial-success tracking (switched/unchanged/unknown),
-- controlled remote command revision diffing, and exclusive per-host deploy locks.
-- Online-safe on PostgreSQL 11+: nullable ADD COLUMN IF NOT EXISTS, constraint expansion,
-- and additive CREATE TABLE IF NOT EXISTS.

ALTER TABLE public.release_targets
    ADD COLUMN IF NOT EXISTS vm_config jsonb;

ALTER TABLE public.release_targets
    DROP CONSTRAINT IF EXISTS release_targets_runtime_identity;

ALTER TABLE public.release_targets
    ADD CONSTRAINT release_targets_runtime_identity CHECK (
        (executor_kind = 'docker_compose'::text AND cluster_id IS NULL AND docker_configuration IS NOT NULL AND jsonb_typeof(docker_configuration) = 'object'::text)
        OR (executor_kind = 'artifact_publish'::text AND cluster_id IS NULL AND artifact_publish_config IS NOT NULL AND jsonb_typeof(artifact_publish_config) = 'object'::text)
        OR (executor_kind = 'vm_package'::text AND cluster_id IS NULL AND vm_config IS NOT NULL AND jsonb_typeof(vm_config) = 'object'::text)
        OR (executor_kind NOT IN ('docker_compose'::text, 'artifact_publish'::text, 'vm_package'::text) AND cluster_id IS NOT NULL)
    );

CREATE TABLE IF NOT EXISTS public.delivery_vm_deployments (
    id text PRIMARY KEY,
    application_id text NOT NULL,
    application_environment_id text NOT NULL,
    service_id text NOT NULL DEFAULT '',
    target_id text NOT NULL DEFAULT '',
    release_bundle_id text NOT NULL,
    delivery_plan_id text NOT NULL DEFAULT '',
    action text NOT NULL DEFAULT 'deploy',
    source_deployment_id text NOT NULL DEFAULT '',
    manifest_digest text NOT NULL DEFAULT '',
    artifact_path text NOT NULL DEFAULT '',
    artifact_sha256 text NOT NULL DEFAULT '',
    deploy_dir text NOT NULL DEFAULT '',
    command_revision integer NOT NULL DEFAULT 1,
    command_revision_digest text NOT NULL DEFAULT '',
    sanitized_command_diff jsonb NOT NULL DEFAULT '[]'::jsonb,
    status text NOT NULL DEFAULT 'queued',
    wave_size integer NOT NULL DEFAULT 0,
    stop_on_wave_failure boolean NOT NULL DEFAULT true,
    summary jsonb NOT NULL DEFAULT '{}'::jsonb,
    error_message text NOT NULL DEFAULT '',
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

CREATE TABLE IF NOT EXISTS public.delivery_vm_host_executions (
    id text PRIMARY KEY,
    deployment_id text NOT NULL REFERENCES public.delivery_vm_deployments(id) ON DELETE CASCADE,
    application_id text NOT NULL,
    application_environment_id text NOT NULL,
    service_id text NOT NULL DEFAULT '',
    target_id text NOT NULL DEFAULT '',
    vm_id text NOT NULL,
    vm_name text NOT NULL DEFAULT '',
    host_address text NOT NULL DEFAULT '',
    wave_index integer NOT NULL DEFAULT 0,
    group_key text NOT NULL DEFAULT '',
    frozen_transport_mode text NOT NULL,
    agent_id text NOT NULL DEFAULT '',
    ssh_binding_revision integer NOT NULL DEFAULT 0,
    lock_key text NOT NULL DEFAULT '',
    execution_task_id text NOT NULL DEFAULT '',
    ssh_command_id text NOT NULL DEFAULT '',
    execution_status text NOT NULL DEFAULT 'queued',
    target_effective_status text NOT NULL DEFAULT 'unchanged',
    verification_status text NOT NULL DEFAULT 'pending',
    previous_release_digest text NOT NULL DEFAULT '',
    target_release_digest text NOT NULL DEFAULT '',
    observed_release_digest text NOT NULL DEFAULT '',
    release_dir text NOT NULL DEFAULT '',
    last_probe_at timestamptz,
    started_at timestamptz,
    finished_at timestamptz,
    error_message text NOT NULL DEFAULT '',
    logs_summary text NOT NULL DEFAULT '',
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_delivery_vm_deployments_app_env_created
    ON public.delivery_vm_deployments (application_id, application_environment_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_delivery_vm_host_executions_deploy_wave
    ON public.delivery_vm_host_executions (deployment_id, wave_index, vm_id);

CREATE INDEX IF NOT EXISTS idx_delivery_vm_host_executions_vm_updated
    ON public.delivery_vm_host_executions (vm_id, updated_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_delivery_vm_host_active_lock
    ON public.delivery_vm_host_executions (lock_key)
    WHERE lock_key <> '' AND execution_status IN ('queued', 'running', 'cancel_requested');
