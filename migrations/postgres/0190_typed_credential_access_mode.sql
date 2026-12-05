-- Promote governed AI access mode and bindings from loose JSON metadata to
-- typed immutable columns on PATs, SATs, and CLI sessions, and retire legacy
-- dual-prefix (soha_gpat_ / soha_gsat_) dev credentials.

ALTER TABLE public.personal_access_tokens
    ADD COLUMN IF NOT EXISTS access_mode text NOT NULL DEFAULT 'standard',
    ADD COLUMN IF NOT EXISTS governed_ai_client_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS governed_skill_id text NOT NULL DEFAULT '';

UPDATE public.personal_access_tokens
SET
    access_mode = 'gateway_only',
    governed_ai_client_id = COALESCE(metadata::jsonb -> 'governedAI' ->> 'aiClientId', ''),
    governed_skill_id = COALESCE(metadata::jsonb -> 'governedAI' ->> 'skillId', ''),
    metadata = (metadata::jsonb - 'governedAI')::json
WHERE jsonb_typeof(metadata::jsonb) = 'object'
  AND (metadata::jsonb ? 'governedAI')
  AND COALESCE(metadata::jsonb -> 'governedAI' ->> 'mode', '') = 'gateway_only'
  AND COALESCE(metadata::jsonb -> 'governedAI' ->> 'aiClientId', '') <> ''
  AND COALESCE(metadata::jsonb -> 'governedAI' ->> 'skillId', '') <> '';

UPDATE public.personal_access_tokens
SET metadata = (metadata::jsonb - 'governedAI')::json
WHERE jsonb_typeof(metadata::jsonb) = 'object'
  AND metadata::jsonb ? 'governedAI';

UPDATE public.personal_access_tokens
SET revoked_at = COALESCE(revoked_at, CURRENT_TIMESTAMP),
    updated_at = CURRENT_TIMESTAMP
WHERE token_prefix LIKE 'soha_gpat_%';

ALTER TABLE public.personal_access_tokens
    DROP CONSTRAINT IF EXISTS chk_personal_access_tokens_access_mode;

ALTER TABLE public.personal_access_tokens
    ADD CONSTRAINT chk_personal_access_tokens_access_mode CHECK (
        (access_mode = 'standard' AND governed_ai_client_id = '' AND governed_skill_id = '')
        OR
        (access_mode = 'gateway_only' AND governed_ai_client_id <> '' AND governed_skill_id <> '')
    );

ALTER TABLE public.service_account_tokens
    ADD COLUMN IF NOT EXISTS access_mode text NOT NULL DEFAULT 'standard',
    ADD COLUMN IF NOT EXISTS governed_ai_client_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS governed_skill_id text NOT NULL DEFAULT '';

UPDATE public.service_account_tokens
SET
    access_mode = 'gateway_only',
    governed_ai_client_id = COALESCE(metadata::jsonb -> 'governedAI' ->> 'aiClientId', ''),
    governed_skill_id = COALESCE(metadata::jsonb -> 'governedAI' ->> 'skillId', ''),
    metadata = (metadata::jsonb - 'governedAI')::json
WHERE jsonb_typeof(metadata::jsonb) = 'object'
  AND (metadata::jsonb ? 'governedAI')
  AND COALESCE(metadata::jsonb -> 'governedAI' ->> 'mode', '') = 'gateway_only'
  AND COALESCE(metadata::jsonb -> 'governedAI' ->> 'aiClientId', '') <> ''
  AND COALESCE(metadata::jsonb -> 'governedAI' ->> 'skillId', '') <> '';

UPDATE public.service_account_tokens
SET metadata = (metadata::jsonb - 'governedAI')::json
WHERE jsonb_typeof(metadata::jsonb) = 'object'
  AND metadata::jsonb ? 'governedAI';

UPDATE public.service_account_tokens
SET revoked_at = COALESCE(revoked_at, CURRENT_TIMESTAMP),
    updated_at = CURRENT_TIMESTAMP
WHERE token_prefix LIKE 'soha_gsat_%';

ALTER TABLE public.service_account_tokens
    DROP CONSTRAINT IF EXISTS chk_service_account_tokens_access_mode;

ALTER TABLE public.service_account_tokens
    ADD CONSTRAINT chk_service_account_tokens_access_mode CHECK (
        (access_mode = 'standard' AND governed_ai_client_id = '' AND governed_skill_id = '')
        OR
        (access_mode = 'gateway_only' AND governed_ai_client_id <> '' AND governed_skill_id <> '')
    );

ALTER TABLE public.sessions
    ADD COLUMN IF NOT EXISTS access_mode text NOT NULL DEFAULT 'standard',
    ADD COLUMN IF NOT EXISTS governed_ai_client_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS governed_skill_id text NOT NULL DEFAULT '';

ALTER TABLE public.sessions
    DROP CONSTRAINT IF EXISTS chk_sessions_access_mode;

ALTER TABLE public.sessions
    ADD CONSTRAINT chk_sessions_access_mode CHECK (
        (access_mode = 'standard' AND governed_ai_client_id = '' AND governed_skill_id = '')
        OR
        (access_mode = 'gateway_only' AND governed_ai_client_id <> '' AND governed_skill_id <> '')
    );
