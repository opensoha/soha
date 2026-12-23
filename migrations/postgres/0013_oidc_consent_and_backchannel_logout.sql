ALTER TABLE public.identity_oidc_clients
    ADD COLUMN IF NOT EXISTS consent_policy TEXT NOT NULL DEFAULT 'skip',
    ADD COLUMN IF NOT EXISTS backchannel_logout_uri TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS backchannel_logout_session_required BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS public.identity_oidc_user_grants (
    id TEXT PRIMARY KEY,
    provider_id TEXT NOT NULL REFERENCES public.identity_providers(id) ON DELETE CASCADE,
    client_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    granted_scopes JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_identity_oidc_user_grants_user_client
    ON public.identity_oidc_user_grants (user_id, client_id);

CREATE INDEX IF NOT EXISTS idx_identity_oidc_user_grants_user_active
    ON public.identity_oidc_user_grants (user_id, revoked_at);

CREATE TABLE IF NOT EXISTS public.identity_oidc_consent_requests (
    id TEXT PRIMARY KEY,
    token_hash TEXT NOT NULL UNIQUE,
    provider_id TEXT NOT NULL REFERENCES public.identity_providers(id) ON DELETE CASCADE,
    client_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    platform_session_id TEXT NOT NULL DEFAULT '',
    issuer TEXT NOT NULL,
    redirect_uri TEXT NOT NULL,
    response_mode TEXT NOT NULL DEFAULT 'query',
    scopes JSONB NOT NULL DEFAULT '[]'::jsonb,
    state TEXT NOT NULL DEFAULT '',
    nonce TEXT NOT NULL DEFAULT '',
    code_challenge TEXT NOT NULL DEFAULT '',
    code_challenge_method TEXT NOT NULL DEFAULT '',
    auth_time TIMESTAMPTZ NOT NULL,
    amr JSONB NOT NULL DEFAULT '[]'::jsonb,
    authorization_source_ip TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_identity_oidc_consent_requests_expires_at
    ON public.identity_oidc_consent_requests (expires_at);
