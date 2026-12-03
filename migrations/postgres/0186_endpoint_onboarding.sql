CREATE TABLE public.network_endpoint_onboarding_policy (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    mode text NOT NULL CHECK (mode IN ('automatic', 'approval_required', 'disabled')),
    max_devices_per_user integer NOT NULL CHECK (max_devices_per_user BETWEEN 0 AND 100),
    auto_approve_team_ids jsonb NOT NULL CHECK (jsonb_typeof(auto_approve_team_ids) = 'array')
);

INSERT INTO public.network_endpoint_onboarding_policy (mode, max_devices_per_user, auto_approve_team_ids)
VALUES ('automatic', 5, '[]'::jsonb);

CREATE TABLE public.network_endpoint_onboarding_requests (
    id uuid PRIMARY KEY,
    device_id text NOT NULL REFERENCES public.network_access_devices(id),
    user_id uuid NOT NULL REFERENCES public.users(id),
    session_id text NOT NULL,
    server_origin text NOT NULL,
    runtime_id text NOT NULL UNIQUE,
    binding_digest text NOT NULL,
    idempotency_key text NOT NULL,
    control_key_fingerprint text NOT NULL,
    ingest_key_fingerprint text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending','approved','issued','enrolled','rejected','revoked','removed','expired')),
    blocked boolean NOT NULL DEFAULT false CHECK (NOT blocked OR status = 'revoked'),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    UNIQUE (user_id, idempotency_key)
);

CREATE INDEX network_endpoint_onboarding_device ON public.network_endpoint_onboarding_requests (device_id, created_at DESC);
CREATE INDEX network_endpoint_onboarding_user ON public.network_endpoint_onboarding_requests (user_id, created_at DESC);
CREATE UNIQUE INDEX network_endpoint_onboarding_live_device ON public.network_endpoint_onboarding_requests (device_id)
    WHERE status IN ('pending','approved','issued','enrolled') OR blocked;
