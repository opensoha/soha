CREATE TABLE IF NOT EXISTS public.work_seats (
    id text PRIMARY KEY,
    user_id text NOT NULL UNIQUE,
    display_name text NOT NULL DEFAULT '',
    email text NOT NULL DEFAULT '',
    org_id text NOT NULL DEFAULT 'default',
    role text NOT NULL DEFAULT 'member',
    status text NOT NULL DEFAULT 'active',
    source text NOT NULL DEFAULT 'admin',
    invite_id text NOT NULL DEFAULT '',
    granted_by text NOT NULL DEFAULT '',
    expires_at timestamptz NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT work_seats_role_check CHECK (role IN ('member', 'admin')),
    CONSTRAINT work_seats_status_check CHECK (status IN ('active', 'suspended', 'revoked')),
    CONSTRAINT work_seats_source_check CHECK (source IN ('admin', 'invite', 'sso_auto'))
);

CREATE INDEX IF NOT EXISTS idx_work_seats_status_updated
    ON public.work_seats (status, updated_at DESC);

CREATE TABLE IF NOT EXISTS public.work_invites (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    org_id text NOT NULL DEFAULT 'default',
    role text NOT NULL DEFAULT 'member',
    note text NOT NULL DEFAULT '',
    max_uses integer NOT NULL DEFAULT 1,
    used_count integer NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT 'active',
    expires_at timestamptz NOT NULL,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT work_invites_role_check CHECK (role IN ('member', 'admin')),
    CONSTRAINT work_invites_max_uses_check CHECK (max_uses >= 1),
    CONSTRAINT work_invites_status_check CHECK (status IN ('active', 'exhausted', 'revoked', 'expired'))
);

CREATE INDEX IF NOT EXISTS idx_work_invites_status_created
    ON public.work_invites (status, created_at DESC);

CREATE TABLE IF NOT EXISTS public.work_seat_settings (
    id text PRIMARY KEY,
    enforce_seat_check boolean NOT NULL DEFAULT false,
    seat_limit integer NOT NULL DEFAULT 0,
    auto_provision_sso boolean NOT NULL DEFAULT true,
    updated_by text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL
);
