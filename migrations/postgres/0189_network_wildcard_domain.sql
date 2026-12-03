SELECT pg_catalog.set_config('search_path', '', false);

ALTER TABLE public.network_access_resources
    DROP CONSTRAINT IF EXISTS network_access_resources_kind_check,
    ADD CONSTRAINT network_access_resources_kind_check
        CHECK (kind IN ('cidr', 'ip', 'fqdn', 'wildcard_domain'));
