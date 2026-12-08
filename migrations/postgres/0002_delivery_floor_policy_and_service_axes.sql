ALTER TABLE public.delivery_environments
    ADD COLUMN IF NOT EXISTS floor_policy jsonb DEFAULT '{}'::jsonb NOT NULL;

ALTER TABLE public.application_services
    ADD COLUMN IF NOT EXISTS service_role text;

ALTER TABLE public.application_build_sources
    ADD COLUMN IF NOT EXISTS output_kind text;
