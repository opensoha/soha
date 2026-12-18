DO $$
DECLARE
    retired_menus CONSTANT text[] := ARRAY[
        'resource-monitoring', 'resource-monitoring-overview', 'resource-monitoring-cpu',
        'resource-monitoring-memory', 'resource-monitoring-conntrack', 'resource-monitoring-pods'
    ];
    overview_permission CONSTANT text := 'platform.resource-monitoring.overview.view';
    metrics_permission CONSTANT text := 'platform.nodes.metrics.view';
    retired_permissions CONSTANT text[] := ARRAY[
        overview_permission, 'platform.resource-monitoring.cpu.view', 'platform.resource-monitoring.memory.view',
        'platform.resource-monitoring.conntrack.view', 'platform.resource-monitoring.pods.view'
    ];
BEGIN
    -- Preserve custom subtrees when their former parent is deleted by cascade.
    UPDATE public.menus
    SET parent_id = NULL, updated_at = CURRENT_TIMESTAMP
    WHERE parent_id = ANY(retired_menus) AND NOT (id = ANY(retired_menus));

    DELETE FROM public.menus WHERE id = ANY(retired_menus);

    UPDATE public.roles
    SET permission_keys = (
        (permission_keys::jsonb - retired_permissions)
        || CASE
            WHEN permission_keys::jsonb ? overview_permission AND NOT (permission_keys::jsonb ? metrics_permission)
            THEN jsonb_build_array(metrics_permission)
            ELSE '[]'::jsonb
        END
    )::json,
        updated_at = CURRENT_TIMESTAMP
    WHERE permission_keys::jsonb ?| retired_permissions;

    -- A credential's explicit ceiling must stay nonempty if it contained only retired subview permissions.
    UPDATE public.personal_access_tokens
    SET permission_keys = ((permission_keys::jsonb - retired_permissions)
        || CASE
            WHEN permission_keys::jsonb ? overview_permission AND NOT (permission_keys::jsonb ? metrics_permission)
            THEN jsonb_build_array(metrics_permission)
            ELSE '[]'::jsonb
        END)::json,
        updated_at = CURRENT_TIMESTAMP
    WHERE permission_keys::jsonb ?| retired_permissions
        AND (permission_keys::jsonb ? overview_permission OR permission_keys::jsonb - retired_permissions <> '[]'::jsonb);

    UPDATE public.mcp_tool_grants
    SET permission_keys = ((permission_keys::jsonb - overview_permission - metrics_permission)
        || jsonb_build_array(metrics_permission))::json,
        updated_at = CURRENT_TIMESTAMP
    WHERE permission_keys::jsonb ? overview_permission;

    IF EXISTS (
        SELECT 1 FROM public.service_account_tokens
        WHERE permission_keys::jsonb ?| retired_permissions
            AND (permission_keys::jsonb ? overview_permission OR permission_keys::jsonb - retired_permissions <> '[]'::jsonb)
    ) THEN
        -- The equivalent permission rename must preserve unrelated network runtime credentials.
        ALTER TABLE public.service_account_tokens DISABLE TRIGGER revoke_workload_token_credentials;

        UPDATE public.service_account_tokens
        SET permission_keys = ((permission_keys::jsonb - retired_permissions)
            || CASE
                WHEN permission_keys::jsonb ? overview_permission AND NOT (permission_keys::jsonb ? metrics_permission)
                THEN jsonb_build_array(metrics_permission)
                ELSE '[]'::jsonb
            END)::json,
            updated_at = CURRENT_TIMESTAMP
        WHERE permission_keys::jsonb ?| retired_permissions
            AND (permission_keys::jsonb ? overview_permission OR permission_keys::jsonb - retired_permissions <> '[]'::jsonb);

        ALTER TABLE public.service_account_tokens ENABLE TRIGGER revoke_workload_token_credentials;
    END IF;

    UPDATE public.sessions
    SET metadata = jsonb_set(metadata::jsonb, '{cliPermissionKeys}',
        ((metadata::jsonb->'cliPermissionKeys') - retired_permissions)
        || CASE
            WHEN (metadata::jsonb->'cliPermissionKeys') ? overview_permission
                AND NOT ((metadata::jsonb->'cliPermissionKeys') ? metrics_permission)
            THEN jsonb_build_array(metrics_permission)
            ELSE '[]'::jsonb
        END)::json,
        updated_at = CURRENT_TIMESTAMP
    WHERE provider_type = 'cli_v2' AND (metadata::jsonb->'cliPermissionKeys') ?| retired_permissions
        AND ((metadata::jsonb->'cliPermissionKeys') ? overview_permission
            OR (metadata::jsonb->'cliPermissionKeys') - retired_permissions <> '[]'::jsonb);
END;
$$;
