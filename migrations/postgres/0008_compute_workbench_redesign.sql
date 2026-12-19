CREATE OR REPLACE FUNCTION public.guard_docker_projects_identity() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.resource_uid := gen_random_uuid();
        NEW.configuration_revision := gen_random_uuid();
    ELSE
        IF NEW.resource_uid IS DISTINCT FROM OLD.resource_uid OR
           NEW.configuration_revision IS DISTINCT FROM OLD.configuration_revision THEN
            RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'Docker identity fields are database-owned';
        END IF;
        IF ROW(NEW.id, NEW.host_id, NEW.name, NEW.slug, NEW.description, NEW.environment, NEW.owner, NEW.team, NEW.source_kind, NEW.source_ref, NEW.compose_content, NEW.env_content, NEW.ttl_seconds, NEW.expires_at, NEW.labels, NEW.config)
            IS DISTINCT FROM ROW(OLD.id, OLD.host_id, OLD.name, OLD.slug, OLD.description, OLD.environment, OLD.owner, OLD.team, OLD.source_kind, OLD.source_ref, OLD.compose_content, OLD.env_content, OLD.ttl_seconds, OLD.expires_at, OLD.labels, OLD.config) THEN
            NEW.configuration_revision := gen_random_uuid();
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

ALTER TABLE public.docker_projects DROP COLUMN IF EXISTS template_id;
DROP TABLE IF EXISTS public.docker_templates;

DO $$
DECLARE
    retired_menus CONSTANT text[] := ARRAY[
        'docker-workbench-templates',
        'compute-workbench-tasks-operations'
    ];
    retired_permissions CONSTANT text[] := ARRAY[
        'docker.templates.view',
        'docker.templates.manage',
        'docker.templates.create',
        'docker.templates.update',
        'docker.templates.delete'
    ];
BEGIN
    -- Preserve custom subtrees when their former parent is deleted.
    UPDATE public.menus
    SET parent_id = NULL, updated_at = CURRENT_TIMESTAMP
    WHERE parent_id = ANY(retired_menus) AND NOT (id = ANY(retired_menus));

    DELETE FROM public.menus WHERE id = ANY(retired_menus);

    UPDATE public.menus
    SET label_zh = CASE id
            WHEN 'virtualization-workbench-clusters' THEN '虚拟化平台'
            WHEN 'virtualization-workbench-images' THEN '系统镜像'
            WHEN 'virtualization-workbench-storage' THEN '虚拟化存储'
            WHEN 'virtualization-workbench-flavors' THEN '实例规格'
            WHEN 'docker-workbench' THEN 'Docker'
            WHEN 'docker-workbench-hosts' THEN 'Docker 主机'
            WHEN 'docker-workbench-projects' THEN 'Docker 容器'
            ELSE label_zh
        END,
        label_en = CASE id
            WHEN 'virtualization-workbench-clusters' THEN 'Hypervisors'
            WHEN 'virtualization-workbench-images' THEN 'VM Images'
            WHEN 'virtualization-workbench-storage' THEN 'VM Storage'
            WHEN 'virtualization-workbench-flavors' THEN 'VM Flavors'
            WHEN 'docker-workbench' THEN 'Docker'
            WHEN 'docker-workbench-hosts' THEN 'Docker Hosts'
            WHEN 'docker-workbench-projects' THEN 'Docker Containers'
            ELSE label_en
        END,
        updated_at = CURRENT_TIMESTAMP
    WHERE id IN (
        'virtualization-workbench-clusters',
        'virtualization-workbench-images',
        'virtualization-workbench-storage',
        'virtualization-workbench-flavors',
        'docker-workbench',
        'docker-workbench-hosts',
        'docker-workbench-projects'
    );

    UPDATE public.roles
    SET permission_keys = (permission_keys::jsonb - retired_permissions)::json,
        updated_at = CURRENT_TIMESTAMP
    WHERE permission_keys::jsonb ?| retired_permissions;

    UPDATE public.personal_access_tokens
    SET permission_keys = (permission_keys::jsonb - retired_permissions)::json,
        updated_at = CURRENT_TIMESTAMP
    WHERE permission_keys::jsonb ?| retired_permissions
        AND (permission_keys::jsonb - retired_permissions <> '[]'::jsonb);

    UPDATE public.mcp_tool_grants
    SET permission_keys = (permission_keys::jsonb - retired_permissions)::json,
        updated_at = CURRENT_TIMESTAMP
    WHERE permission_keys::jsonb ?| retired_permissions
        AND (permission_keys::jsonb - retired_permissions <> '[]'::jsonb);

    IF EXISTS (
        SELECT 1 FROM public.service_account_tokens
        WHERE permission_keys::jsonb ?| retired_permissions
            AND (permission_keys::jsonb - retired_permissions <> '[]'::jsonb)
    ) THEN
        ALTER TABLE public.service_account_tokens DISABLE TRIGGER revoke_workload_token_credentials;

        UPDATE public.service_account_tokens
        SET permission_keys = (permission_keys::jsonb - retired_permissions)::json,
            updated_at = CURRENT_TIMESTAMP
        WHERE permission_keys::jsonb ?| retired_permissions
            AND (permission_keys::jsonb - retired_permissions <> '[]'::jsonb);

        ALTER TABLE public.service_account_tokens ENABLE TRIGGER revoke_workload_token_credentials;
    END IF;

    UPDATE public.sessions
    SET metadata = jsonb_set(metadata::jsonb, '{cliPermissionKeys}',
        ((metadata::jsonb->'cliPermissionKeys') - retired_permissions))::json,
        updated_at = CURRENT_TIMESTAMP
    WHERE provider_type = 'cli_v2'
        AND (metadata::jsonb->'cliPermissionKeys') ?| retired_permissions
        AND ((metadata::jsonb->'cliPermissionKeys') - retired_permissions <> '[]'::jsonb);
END;
$$;
