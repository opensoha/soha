SELECT pg_catalog.set_config('search_path', '', false);

ALTER TABLE public.network_endpoint_onboarding_requests
    ADD COLUMN challenge_digest text CHECK (challenge_digest ~ '^sha256:[0-9a-f]{64}$'),
    ADD COLUMN authorization_digest text CHECK (authorization_digest ~ '^sha256:[0-9a-f]{64}$'),
    ADD COLUMN authorization_expires_at timestamptz;

CREATE TABLE public.network_endpoint_credential_generations (
    runtime_id text NOT NULL REFERENCES public.network_endpoint_onboarding_requests(runtime_id),
    generation integer NOT NULL CHECK (generation > 0),
    status text NOT NULL CHECK (status IN ('issued', 'active', 'overlap', 'retired', 'revoked')),
    enrollment_id text REFERENCES public.network_runtime_enrollments(id),
    credential_id text REFERENCES public.network_runtime_credentials(id),
    request_key text NOT NULL,
    control_fingerprint text NOT NULL UNIQUE CHECK (control_fingerprint ~ '^sha256:[0-9a-f]{64}$'),
    ingest_fingerprint text NOT NULL UNIQUE CHECK (ingest_fingerprint ~ '^sha256:[0-9a-f]{64}$'),
    control_key_fingerprint text NOT NULL CHECK (control_key_fingerprint ~ '^sha256:[0-9a-f]{64}$'),
    ingest_key_fingerprint text NOT NULL CHECK (ingest_key_fingerprint ~ '^sha256:[0-9a-f]{64}$'),
    control_serial text NOT NULL,
    ingest_serial text NOT NULL,
    control_authority_key_id text NOT NULL,
    ingest_authority_key_id text NOT NULL,
    not_before timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at > not_before),
    overlap_expires_at timestamptz,
    control_confirmed_at timestamptz,
    ingest_confirmed_at timestamptz,
    bundle jsonb NOT NULL CHECK (jsonb_typeof(bundle) = 'object'),
    PRIMARY KEY (runtime_id, generation),
    UNIQUE (runtime_id, request_key),
    CHECK (control_key_fingerprint <> ingest_key_fingerprint),
    CHECK (control_serial <> ingest_serial)
);

CREATE UNIQUE INDEX network_endpoint_credential_current
    ON public.network_endpoint_credential_generations(runtime_id) WHERE status = 'active';
CREATE UNIQUE INDEX network_endpoint_credential_rotation
    ON public.network_endpoint_credential_generations(runtime_id) WHERE status = 'overlap';

CREATE FUNCTION public.soha_endpoint_generation_current(runtime text, cert text, listener text, at_time timestamptz)
RETURNS integer LANGUAGE sql STABLE SET search_path = pg_catalog AS $$
    SELECT g.generation
    FROM public.network_endpoint_credential_generations AS g
    JOIN public.network_endpoint_onboarding_requests AS r USING (runtime_id)
    JOIN public.network_runtime_credentials AS c ON c.id = g.credential_id AND c.runtime_id = g.runtime_id
    JOIN public.network_access_devices AS d ON d.id = r.device_id AND d.owner_user_id = r.user_id
    JOIN public.users AS u ON u.id = r.user_id
    WHERE g.runtime_id = runtime
      AND ((listener = 'ingest' AND g.ingest_fingerprint = cert)
        OR (listener = 'control' AND g.control_fingerprint = cert))
      AND r.status = 'enrolled' AND NOT r.blocked AND u.status = 'active'
      AND d.tenant_id = 'default' AND d.workspace_id = 'default' AND d.status IN ('pending', 'active')
      AND c.tenant_id = 'default' AND c.workspace_id = 'default' AND c.runtime_kind = 'endpoint'
      AND c.device_id = d.id AND c.subject_id = u.id::text
      AND c.status = 'active' AND c.revoked_at IS NULL AND c.expires_at > at_time
      AND g.not_before <= at_time AND g.expires_at > at_time
      AND g.status IN ('active', 'overlap')
      AND NOT EXISTS (
          SELECT FROM public.network_endpoint_credential_generations AS pending
          WHERE pending.runtime_id = runtime AND pending.status = 'overlap'
            AND pending.overlap_expires_at <= at_time
      )
$$;
REVOKE ALL ON FUNCTION public.soha_endpoint_generation_current(text, text, text, timestamptz) FROM PUBLIC;

CREATE FUNCTION public.soha_endpoint_generation_confirm(runtime text, cert text, listener text)
RETURNS boolean LANGUAGE plpgsql SET search_path = pg_catalog AS $$
DECLARE
    at_time timestamptz;
    matched_generation integer;
    next_generation public.network_endpoint_credential_generations%ROWTYPE;
BEGIN
    PERFORM pg_advisory_xact_lock(hashtext('network-wireguard-mutations'));
    PERFORM 1 FROM public.network_endpoint_onboarding_requests WHERE runtime_id = runtime FOR UPDATE;
    at_time := clock_timestamp();
    matched_generation := public.soha_endpoint_generation_current(runtime, cert, listener, at_time);
    IF matched_generation IS NULL OR EXISTS (
        SELECT FROM public.network_endpoint_credential_generations
         WHERE runtime_id = runtime AND status = 'overlap' AND generation <> matched_generation
    ) THEN
        RETURN false;
    END IF;

    UPDATE public.network_endpoint_credential_generations
       SET control_confirmed_at = CASE WHEN listener = 'control' THEN COALESCE(control_confirmed_at, at_time) ELSE control_confirmed_at END,
           ingest_confirmed_at = CASE WHEN listener = 'ingest' THEN COALESCE(ingest_confirmed_at, at_time) ELSE ingest_confirmed_at END
     WHERE runtime_id = runtime AND generation = matched_generation AND status = 'overlap'
     RETURNING * INTO next_generation;
    IF next_generation.control_confirmed_at IS NOT NULL AND next_generation.ingest_confirmed_at IS NOT NULL THEN
        UPDATE public.network_endpoint_credential_generations SET status = 'retired'
         WHERE runtime_id = runtime AND status = 'active';
        UPDATE public.network_endpoint_credential_generations SET status = 'active'
         WHERE runtime_id = runtime AND generation = matched_generation;
        UPDATE public.network_runtime_credentials
           SET certificate_fingerprint = next_generation.control_fingerprint,
               public_key_fingerprint = next_generation.control_key_fingerprint,
               certificate_serial = next_generation.control_serial,
               certificate_authority_key_id = next_generation.control_authority_key_id,
               not_before = next_generation.not_before, expires_at = next_generation.expires_at
         WHERE id = next_generation.credential_id AND status = 'active';
    END IF;
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION public.soha_endpoint_generation_confirm(text, text, text) FROM PUBLIC;

CREATE FUNCTION public.soha_endpoint_ingest_check(runtime_id text, fingerprint text)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT public.soha_endpoint_generation_current(runtime_id, fingerprint, 'ingest', clock_timestamp()) IS NOT NULL
$$;
CREATE FUNCTION public.soha_endpoint_ingest_confirm(runtime_id text, fingerprint text)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    SELECT public.soha_endpoint_generation_confirm(runtime_id, fingerprint, 'ingest')
$$;
REVOKE ALL ON FUNCTION public.soha_endpoint_ingest_check(text, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION public.soha_endpoint_ingest_confirm(text, text) FROM PUBLIC;

CREATE FUNCTION public.soha_revoke_endpoint_runtime(runtime text, at_time timestamptz, reason text)
RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    UPDATE public.network_endpoint_credential_generations
       SET status = 'revoked' WHERE runtime_id = runtime AND status IN ('issued', 'active', 'overlap');
    UPDATE public.network_runtime_enrollments SET status = 'revoked', revoked_at = at_time
     WHERE tenant_id = 'default' AND workspace_id = 'default' AND runtime_id = runtime
       AND runtime_kind = 'endpoint' AND status = 'pending';
    UPDATE public.network_runtime_credentials SET status = 'revoked', revoked_at = at_time
     WHERE tenant_id = 'default' AND workspace_id = 'default' AND runtime_id = runtime
       AND runtime_kind = 'endpoint' AND status = 'active';
    UPDATE public.network_eap_credentials SET status = 'revoked', revoked_at = at_time
     WHERE tenant_id = 'default' AND workspace_id = 'default' AND runtime_id = runtime
       AND status IN ('pending', 'active');
    UPDATE public.network_runtime_sessions
       SET status = 'revoked', revoked_at = at_time, revoke_reason = reason, updated_at = at_time
     WHERE tenant_id = 'default' AND workspace_id = 'default' AND runtime_id = runtime
       AND COALESCE(nas_id, '') = '' AND status IN ('pending', 'active', 'restricted', 'quarantine');
    UPDATE public.network_runtime_leases AS l
       SET status = 'revoked', revoked_at = at_time, revoke_reason = reason, updated_at = at_time
      FROM public.network_runtime_sessions AS s
     WHERE s.id = l.session_id AND s.tenant_id = l.tenant_id AND s.workspace_id = l.workspace_id
       AND s.tenant_id = 'default' AND s.workspace_id = 'default' AND s.runtime_id = runtime
       AND s.status = 'revoked' AND l.status IN ('issued', 'active', 'revoking');
    UPDATE public.network_wireguard_peers
       SET status = 'revoked', revoked_at = at_time, revoke_reason = reason, updated_at = at_time
     WHERE tenant_id = 'default' AND workspace_id = 'default' AND runtime_id = runtime AND status = 'active';
    UPDATE public.network_runtime_configurations SET valid_until = LEAST(valid_until, at_time)
     WHERE tenant_id = 'default' AND workspace_id = 'default' AND
       (runtime_id = runtime OR runtime_id IN (
         SELECT gateway.runtime_id FROM public.network_wireguard_peers AS peer
         JOIN public.network_access_gateways AS gateway
           ON gateway.id = peer.gateway_id AND gateway.tenant_id = peer.tenant_id AND gateway.workspace_id = peer.workspace_id
         WHERE peer.tenant_id = 'default' AND peer.workspace_id = 'default' AND peer.runtime_id = runtime
       ));
    -- NAS sessions remain deliverable until the existing NAS admission reconciler
    -- observes the inactive credential, requests disconnect and receives its ACK.
END $$;
REVOKE ALL ON FUNCTION public.soha_revoke_endpoint_runtime(text, timestamptz, text) FROM PUBLIC;
