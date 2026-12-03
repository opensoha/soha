ALTER TABLE public.network_endpoint_onboarding_requests
    ADD COLUMN handoff_user_id uuid,
    ADD CONSTRAINT endpoint_onboarding_handoff_distinct_owner CHECK (handoff_user_id <> user_id);
