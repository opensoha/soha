-- Batch 1 audit hardening: align OIDC consent/grant user_id columns with public.users(id) UUID FK.
DELETE FROM public.identity_oidc_user_grants g
WHERE g.user_id !~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
   OR NOT EXISTS (
       SELECT 1 FROM public.users u WHERE u.id = g.user_id::uuid
   );

DELETE FROM public.identity_oidc_consent_requests r
WHERE r.user_id !~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
   OR NOT EXISTS (
       SELECT 1 FROM public.users u WHERE u.id = r.user_id::uuid
   );

DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM information_schema.columns
        WHERE table_schema = 'public'
          AND table_name = 'identity_oidc_user_grants'
          AND column_name = 'user_id'
          AND data_type = 'text'
    ) THEN
        ALTER TABLE public.identity_oidc_user_grants
            ALTER COLUMN user_id TYPE uuid USING user_id::uuid;
    END IF;

    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'identity_oidc_user_grants_user_id_fkey'
          AND conrelid = 'public.identity_oidc_user_grants'::regclass
    ) THEN
        ALTER TABLE public.identity_oidc_user_grants
            ADD CONSTRAINT identity_oidc_user_grants_user_id_fkey
            FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
    END IF;

    IF EXISTS (
        SELECT 1
        FROM information_schema.columns
        WHERE table_schema = 'public'
          AND table_name = 'identity_oidc_consent_requests'
          AND column_name = 'user_id'
          AND data_type = 'text'
    ) THEN
        ALTER TABLE public.identity_oidc_consent_requests
            ALTER COLUMN user_id TYPE uuid USING user_id::uuid;
    END IF;

    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'identity_oidc_consent_requests_user_id_fkey'
          AND conrelid = 'public.identity_oidc_consent_requests'::regclass
    ) THEN
        ALTER TABLE public.identity_oidc_consent_requests
            ADD CONSTRAINT identity_oidc_consent_requests_user_id_fkey
            FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;
    END IF;
END $$;

-- Batch 3 audit hardening: durable PostgreSQL storage for asset signoff signatures, receipts, and audit photos.
CREATE TABLE IF NOT EXISTS public.asset_evidence_blobs (
    object_key   text PRIMARY KEY,
    content_type text NOT NULL,
    data         bytea NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
