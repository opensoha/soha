-- Consolidated PostgreSQL bootstrap migration.
-- This file contains the full current schema baseline for fresh soha databases.
-- It supersedes the previously split postgres migration files through 0190_typed_credential_access_mode.sql.

-- Schema plus required built-in singleton/default rows. The bootstrap account is seeded
-- by backend startup from auth.dev_principal and menus are reconciled by bootstrap.

BEGIN;

--
-- PostgreSQL database dump
--


SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: pg_stat_statements; Type: EXTENSION; Schema: -; Owner: -
--

DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM unnest(string_to_array(current_setting('shared_preload_libraries'), ',')) AS library(name)
        WHERE btrim(library.name) = 'pg_stat_statements'
    ) AND EXISTS (
        SELECT 1
        FROM pg_roles
        WHERE rolname = current_user AND rolsuper
    ) THEN
        EXECUTE 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements WITH SCHEMA public';
    END IF;
END
$$;


--
-- Name: pg_trgm; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;


--
-- Name: vector; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;


--
-- Name: ai_memory_chat_policy_id(text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ai_memory_chat_policy_id(owner text) RETURNS text
    LANGUAGE sql IMMUTABLE STRICT
    AS $$
 SELECT 'personal-' || encode(sha256(convert_to(owner,'UTF8') || decode('00','hex') || convert_to('chat','UTF8')),'hex')
$$;


--
-- Name: ai_memory_queue_cleanup(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ai_memory_queue_cleanup() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 INSERT INTO ai_memory_sync_outbox(id,record_id,revision,document_id,kind,payload,dependency_id)
 SELECT gen_random_uuid()::text,record_id,revision,document_id,'delete',payload,id
 FROM ai_memory_sync_outbox WHERE record_id=NEW.id AND kind='retain'
 ON CONFLICT(record_id,revision,kind) DO NOTHING;
 RETURN NULL;
END $$;


--
-- Name: ai_memory_record_fence(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ai_memory_record_fence() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF NEW.owner_type<>OLD.owner_type OR NEW.owner_id<>OLD.owner_id OR NEW.scope_hash<>OLD.scope_hash THEN
  RAISE EXCEPTION 'memory ownership and scope are immutable';
 END IF;
 IF (OLD.status IN ('deleted','expired') OR OLD.deleted_at IS NOT NULL OR OLD.expires_at<=now()) AND NEW.status='active' THEN
  RAISE EXCEPTION 'disabled memory cannot be revived';
 END IF;
 RETURN NEW;
END $$;


--
-- Name: ai_memory_require_purge_receipt(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ai_memory_require_purge_receipt() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF NEW.kind='delete' AND NEW.state='done' AND NOT NEW.operation_purged
    AND EXISTS(SELECT 1 FROM ai_memory_sync_outbox o WHERE o.id=NEW.dependency_id AND o.attempted) THEN
  RAISE EXCEPTION 'attempted retain cleanup requires an operation purge receipt';
 END IF;
 RETURN NEW;
END $$;


--
-- Name: ai_memory_revision_fence(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ai_memory_revision_fence() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF TG_OP='UPDATE' THEN
  IF NEW.revision=OLD.revision AND to_jsonb(NEW) IS DISTINCT FROM to_jsonb(OLD) THEN
   RAISE EXCEPTION 'memory write requires a new revision';
  END IF;
  IF NEW.payload=OLD.payload THEN RETURN NULL; END IF;
 END IF;
 IF NEW.status='active' AND EXISTS(SELECT 1 FROM ai_memory_records m WHERE m.id=NEW.id AND m.revision=NEW.revision)
    AND NOT EXISTS(SELECT 1 FROM ai_memory_sync_outbox o WHERE o.record_id=NEW.id AND o.revision=NEW.revision AND o.kind='retain') THEN
  RAISE EXCEPTION 'active memory write requires an outbox job';
 END IF;
 RETURN NULL;
END $$;


--
-- Name: ai_memory_revoke_policy(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ai_memory_revoke_policy() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE body jsonb; previous jsonb; policy_id text; policy_version text;
BEGIN
 IF TG_OP<>'DELETE' THEN body := NEW.payload; END IF;
 IF TG_OP='INSERT' THEN
  previous := NEW.payload;
  policy_id := NEW.id;
  policy_version := NEW.version;
 ELSE
  previous := OLD.payload;
  policy_id := OLD.id;
  policy_version := OLD.version;
 END IF;
 UPDATE ai_memory_records m SET revision=revision+1,
   status=CASE WHEN m.expires_at<=now() THEN 'expired' ELSE m.status END
 WHERE m.status='active'
   AND EXISTS(SELECT 1 FROM ai_memory_sync_outbox o WHERE o.record_id=m.id AND o.revision=m.revision AND o.kind='retain')
   AND (
    (m.payload->>'policyId'=policy_id AND m.payload->>'policyVersion'=policy_version AND (
      body IS NULL OR body->'enabled' IS DISTINCT FROM 'true'::jsonb OR body->'readEnabled'='false'::jsonb
      OR COALESCE(NULLIF(body->>'mode',''),'chat')<>COALESCE(NULLIF(previous->>'mode',''),'chat')
      OR (COALESCE(body->>'ownerId','')<>'' AND body->>'ownerId'<>m.owner_id)
      OR NOT COALESCE((body->'ownerTypes') ? m.owner_type,false)
      OR (body->'explicitWriteOnly'='true'::jsonb AND m.payload->>'sourceType'<>'explicit_user')
      OR (jsonb_typeof(body->'minimumConfidence')='number' AND jsonb_typeof(m.payload->'confidence')='number' AND body->'minimumConfidence'>m.payload->'confidence')
    ))
    OR (previous->>'mode'='chat' AND previous->>'ownerId'=m.owner_id
     AND policy_version='v1' AND policy_id=ai_memory_chat_policy_id(m.owner_id) AND
     body IS NOT NULL AND (body->'enabled' IS DISTINCT FROM 'true'::jsonb OR body->'readEnabled'='false'::jsonb)
     AND EXISTS(SELECT 1 FROM ai_memory_policies p WHERE p.id=m.payload->>'policyId' AND p.version=m.payload->>'policyVersion'
       AND COALESCE(p.payload->>'ownerId','')='' AND COALESCE(p.payload->>'mode','') IN ('','chat')))
   );
 RETURN NULL;
END $$;


--
-- Name: ai_memory_revoke_source(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ai_memory_revoke_source() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE session_prefix text; message_ref text;
BEGIN
 IF TG_TABLE_NAME='ai_sessions' THEN
  IF TG_OP='UPDATE' AND NOT ((OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL)
      OR (COALESCE(OLD.metadata->>'archivedAt','')='' AND COALESCE(NEW.metadata->>'archivedAt','')<>'')) THEN
   RETURN NULL;
  END IF;
  session_prefix := 'soha://session/' || OLD.id || '/message/';
 ELSE
  IF TG_OP='UPDATE' AND OLD.content=NEW.content AND OLD.role=NEW.role THEN RETURN NULL; END IF;
  message_ref := 'soha://session/' || OLD.session_id || '/message/' || OLD.id;
 END IF;
 UPDATE ai_memory_records m SET status='deleted',deleted_at=now(),revision=revision+1,
  payload=payload || jsonb_build_object('status','deleted','deletedAt',now())
 WHERE m.status='active' AND m.owner_type='user'
   AND EXISTS(SELECT 1 FROM jsonb_array_elements_text(
     CASE WHEN jsonb_typeof(m.payload->'sourceRefs')='array' THEN m.payload->'sourceRefs' ELSE '[]'::jsonb END
   ) ref WHERE ref=message_ref OR starts_with(ref,session_prefix));
 RETURN NULL;
END $$;


--
-- Name: ai_memory_timestamp_matches(timestamp with time zone, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ai_memory_timestamp_matches(stored timestamp with time zone, raw text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $_$
 SELECT CASE
   WHEN raw IS NULL THEN stored IS NULL
   WHEN stored IS NULL OR NOT pg_input_is_valid(raw,'timestamptz') THEN false
   ELSE stored=raw::timestamptz OR
        stored=regexp_replace(raw,'([.][0-9]{6})[0-9]+([Zz]|[+-][0-9:]+)$','\1\2')::timestamptz
 END
$_$;


--
-- Name: assistant_mesh_archive_publication(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assistant_mesh_archive_publication() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO assistant_mesh_retired_versions (asset_id, version, snapshot)
    VALUES (OLD.id, (OLD.payload -> 'published' ->> 'version')::integer, OLD.payload -> 'published');
    RETURN NEW;
END;
$$;


--
-- Name: assistant_mesh_effective_inquiry_retention_seconds(integer); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assistant_mesh_effective_inquiry_retention_seconds(fallback_seconds integer) RETURNS integer
    LANGUAGE sql STABLE
    AS $$
    SELECT COALESCE((SELECT assistant_mesh_inquiry_retention_days(value) * 86400
                     FROM app_settings WHERE setting_key = 'assistantMesh.organization'), fallback_seconds)
$$;


--
-- Name: assistant_mesh_freeze_due_inquiry_retention(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assistant_mesh_freeze_due_inquiry_retention() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
    previous_days integer := 7;
    changed_at timestamptz := statement_timestamp();
BEGIN
    IF TG_OP = 'UPDATE' THEN
        previous_days := assistant_mesh_inquiry_retention_days(OLD.value);
    END IF;
    IF previous_days <> assistant_mesh_inquiry_retention_days(NEW.value) THEN
        UPDATE assistant_mesh_inquiries
        SET status = 'expired', closed_at = due_at,
            purge_after = due_at + make_interval(secs => previous_days * 86400)
        WHERE status IN ('pending', 'processing') AND due_at <= changed_at;
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: assistant_mesh_guard_published_asset_owner_delete(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assistant_mesh_guard_published_asset_owner_delete() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM id FROM assistant_mesh_assets
      WHERE owner_id = OLD.id AND kind IN ('skill', 'experience_card')
      ORDER BY id FOR UPDATE;
    IF EXISTS (
        SELECT 1 FROM assistant_mesh_assets
          WHERE owner_id = OLD.id AND kind IN ('skill', 'experience_card')
            AND jsonb_typeof(payload -> 'published') = 'object'
    ) THEN
        RAISE EXCEPTION USING ERRCODE = 'AM001', MESSAGE = 'owner has inheritable Assistant Mesh assets';
    END IF;
    RETURN OLD;
END;
$$;


--
-- Name: assistant_mesh_inquiry_retention_days(json); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assistant_mesh_inquiry_retention_days(settings_value json) RETURNS integer
    LANGUAGE sql IMMUTABLE
    AS $_$
    SELECT CASE WHEN days BETWEEN 1 AND 365 THEN days ELSE 7 END
    FROM (SELECT CASE WHEN json_typeof(settings_value -> 'inquiryRetentionDays') = 'number'
                           AND settings_value ->> 'inquiryRetentionDays' ~ '^[0-9]{1,3}$'
                      THEN (settings_value ->> 'inquiryRetentionDays')::integer END AS days) parsed
$_$;


--
-- Name: assistant_mesh_invalidate_delegations(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assistant_mesh_invalidate_delegations() RETURNS trigger
    LANGUAGE plpgsql
    AS $_$
DECLARE
    participant UUID;
BEGIN
    IF TG_TABLE_NAME = 'users' THEN
        participant := NEW.id;
    ELSIF TG_TABLE_NAME = 'ai_personal_agent_access' THEN
        IF NEW.user_id !~* '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' THEN
            RETURN NEW;
        END IF;
        participant := NEW.user_id::uuid;
    ELSE
        participant := NEW.owner_id;
    END IF;

    WITH invalidated AS (
        UPDATE assistant_mesh_delegations
        SET status = 'invalidated', closed_at = now(),
            ticket_hash = NULL, ticket_expires_at = NULL, result_hash = NULL
        WHERE status IN ('awaiting_owner_approval', 'approved', 'executing', 'awaiting_confirmation')
          AND (caller_id = participant OR owner_id = participant)
        RETURNING id, caller_id, owner_id, capability, input_hash
    )
    INSERT INTO audit_logs (id, actor_id, resource_kind, resource_name, action, result, summary, metadata)
    SELECT gen_random_uuid()::text, 'system', 'AssistantMeshAsset', id::text,
           'delegation.invalidate', 'success', 'Heya Assistant Mesh delegation invalidated',
           json_build_object('callerId', caller_id, 'ownerId', owner_id,
                             'capability', capability, 'inputHash', input_hash,
                             'source', TG_TABLE_NAME, 'participantId', participant)
    FROM invalidated;
    DELETE FROM assistant_mesh_managed_devices WHERE owner_id = participant;
    RETURN NEW;
END;
$_$;


--
-- Name: assistant_mesh_invalidate_reception_access(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assistant_mesh_invalidate_reception_access() RETURNS trigger
    LANGUAGE plpgsql
    AS $_$
DECLARE
    participant UUID;
    body_retention_days integer;
BEGIN
    IF TG_TABLE_NAME = 'users' THEN
        participant := NEW.id;
    ELSE
        IF NEW.user_id !~* '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' THEN
            RETURN NEW;
        END IF;
        participant := NEW.user_id::uuid;
    END IF;

    SELECT assistant_mesh_inquiry_retention_days(value)
      INTO body_retention_days
      FROM app_settings WHERE setting_key = 'assistantMesh.organization';

    UPDATE assistant_mesh_profiles
    SET open = false, updated_at = now()
    WHERE owner_id = participant AND open;

    UPDATE assistant_mesh_inquiries
    SET status = 'invalidated', closed_at = now(),
        purge_after = now() + make_interval(secs => COALESCE(body_retention_days, 7) * 86400)
    WHERE status IN ('pending', 'processing') AND due_at > now()
      AND (caller_id = participant OR owner_id = participant);
    RETURN NEW;
END;
$_$;


--
-- Name: assistant_mesh_retained_citation_versions(jsonb); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assistant_mesh_retained_citation_versions(citations jsonb) RETURNS jsonb
    LANGUAGE sql IMMUTABLE
    AS $$
    SELECT COALESCE(jsonb_agg(jsonb_build_object('assetId', citation->'assetId', 'version', citation->'version')), '[]'::jsonb)
    FROM jsonb_array_elements(citations) AS citation
    WHERE jsonb_typeof(citation) = 'object' AND citation ? 'assetId' AND citation ? 'version'
$$;


--
-- Name: assistant_mesh_seed_profile_default(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.assistant_mesh_seed_profile_default() RETURNS trigger
    LANGUAGE plpgsql
    AS $_$
DECLARE
    participant UUID;
    participant_status TEXT;
    profile_open BOOLEAN := false;
BEGIN
    IF NEW.user_id !~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' THEN
        RETURN NEW;
    END IF;
    participant := NEW.user_id::uuid;
    -- Serialize with status changes so access loss cannot miss a newly seeded profile.
    SELECT status INTO participant_status FROM users WHERE id = participant FOR SHARE;
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;
    IF participant_status = 'active' AND EXISTS (
        SELECT 1 FROM app_settings
        WHERE setting_key = 'assistantMesh.organization'
          AND json_typeof(value -> 'defaultProfileOpen') = 'boolean'
          AND value ->> 'defaultProfileOpen' = 'true'
    ) THEN
        profile_open := true;
    END IF;
    INSERT INTO assistant_mesh_profiles (owner_id, open)
    VALUES (participant, profile_open)
    ON CONFLICT (owner_id) DO NOTHING;
    RETURN NEW;
END;
$_$;


--
-- Name: bump_application_repository_version(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.bump_application_repository_version() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        UPDATE applications SET version = version + 1, updated_at = NOW() WHERE id = OLD.application_id;
    ELSIF TG_OP = 'INSERT' THEN
        UPDATE applications SET version = version + 1, updated_at = NOW() WHERE id = NEW.application_id;
    ELSE
        UPDATE applications SET version = version + 1, updated_at = NOW()
        WHERE id IN (OLD.application_id, NEW.application_id);
    END IF;
    RETURN NULL;
END;
$$;


--
-- Name: bump_network_device_posture_version(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.bump_network_device_posture_version() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF OLD.site_id IS DISTINCT FROM NEW.site_id
       OR OLD.status IS DISTINCT FROM NEW.status
       OR OLD.posture_status IS DISTINCT FROM NEW.posture_status
       OR OLD.management_state IS DISTINCT FROM NEW.management_state THEN
        NEW.posture_version := OLD.posture_version + 1;
    ELSE
        NEW.posture_version := OLD.posture_version;
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: catalog_template_content_digest(jsonb); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.catalog_template_content_digest(snapshot jsonb) RETURNS text
    LANGUAGE sql IMMUTABLE STRICT
    AS $$
    SELECT 'sha256:' || encode(sha256(convert_to((snapshot - ARRAY[
        'revision', 'publishedVersion', 'publicationState', 'contentDigest', 'createdAt', 'updatedAt'
    ])::TEXT, 'UTF8')), 'hex');
$$;


--
-- Name: ensure_manifest_package_source(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.ensure_manifest_package_source() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO public.manifest_sources (id, package_id, mode, sync_policy, auto_publish, generation, created_at, updated_at)
    VALUES ('manifest-source-' || NEW.id, NEW.id, 'soha_managed', 'manual', false, 1, NEW.created_at, NEW.updated_at)
    ON CONFLICT (package_id) DO NOTHING;
    INSERT INTO public.manifest_source_status (source_id)
    SELECT source.id FROM public.manifest_sources source WHERE source.package_id = NEW.id
    ON CONFLICT (source_id) DO NOTHING;
    RETURN NEW;
END;
$$;


--
-- Name: expire_gateway_dns_trust(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.expire_gateway_dns_trust() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE
 affected jsonb;
 affected_sessions text[];
 affected_runtimes text[];
BEGIN
 IF NEW.dns_servers=OLD.dns_servers AND NEW.runtime_id=OLD.runtime_id AND NEW.site_id=OLD.site_id AND NEW.administrative_status=OLD.administrative_status THEN RETURN NEW; END IF;
 SELECT COALESCE(jsonb_agg(resource_id),'[]'::jsonb) INTO affected FROM public.network_site_dns_mappings WHERE runtime_id=OLD.runtime_id AND tenant_id=OLD.tenant_id AND workspace_id=OLD.workspace_id;
 WITH revoked AS (
  UPDATE public.network_runtime_sessions s SET status='revoked',revoked_at=CURRENT_TIMESTAMP,revoke_reason='resource_dns_changed',updated_at=CURRENT_TIMESTAMP
  WHERE s.tenant_id=OLD.tenant_id AND s.workspace_id=OLD.workspace_id AND s.status IN ('pending','active','restricted','quarantine') AND EXISTS
   (SELECT 1 FROM public.network_runtime_leases l WHERE l.session_id=s.id AND l.tenant_id=s.tenant_id AND l.workspace_id=s.workspace_id AND l.lease_kind='resource' AND l.status IN ('issued','active','revoking') AND l.resource_ids ?| ARRAY(SELECT jsonb_array_elements_text(affected)))
  RETURNING s.id,s.runtime_id
 ) SELECT COALESCE(array_agg(id),ARRAY[]::text[]),COALESCE(array_agg(DISTINCT runtime_id),ARRAY[]::text[])
 INTO affected_sessions,affected_runtimes FROM revoked;
 UPDATE public.network_runtime_leases l SET status='revoked',revoked_at=CURRENT_TIMESTAMP,revoke_reason='resource_dns_changed',updated_at=CURRENT_TIMESTAMP
 WHERE l.tenant_id=OLD.tenant_id AND l.workspace_id=OLD.workspace_id AND l.status IN ('issued','active','revoking') AND l.session_id=ANY(affected_sessions);
 UPDATE public.network_wireguard_peers p SET status='revoked',revoked_at=CURRENT_TIMESTAMP,revoke_reason='resource_dns_changed',updated_at=CURRENT_TIMESTAMP
 WHERE p.tenant_id=OLD.tenant_id AND p.workspace_id=OLD.workspace_id AND p.status='active' AND p.session_id=ANY(affected_sessions);
 UPDATE public.network_access_grants SET status='revoked',token_hash=NULL,revoked_at=CURRENT_TIMESTAMP,reason_code='resource_dns_changed',updated_at=CURRENT_TIMESTAMP
 WHERE tenant_id=OLD.tenant_id AND workspace_id=OLD.workspace_id AND status='issued' AND resource_ids ?| ARRAY(SELECT jsonb_array_elements_text(affected));
 UPDATE public.network_vpn_connection_intents i SET status='rejected',token_hash=NULL FROM public.network_vpn_documents p
 WHERE i.tenant_id=OLD.tenant_id AND i.workspace_id=OLD.workspace_id AND i.status='issued' AND p.kind='profile' AND p.id=i.profile_id AND p.tenant_id=i.tenant_id AND p.workspace_id=i.workspace_id AND p.published_configuration->'resourceIds' ?| ARRAY(SELECT jsonb_array_elements_text(affected));
 UPDATE public.network_runtime_configurations c SET valid_until=LEAST(valid_until,CURRENT_TIMESTAMP)
 WHERE c.tenant_id=OLD.tenant_id AND c.workspace_id=OLD.workspace_id AND (c.runtime_id=OLD.runtime_id OR c.runtime_id=ANY(affected_runtimes) OR c.runtime_id IN
  (SELECT g.runtime_id FROM public.network_wireguard_peers p JOIN public.network_access_gateways g ON g.id=p.gateway_id AND g.tenant_id=p.tenant_id AND g.workspace_id=p.workspace_id
   WHERE p.tenant_id=OLD.tenant_id AND p.workspace_id=OLD.workspace_id AND p.session_id=ANY(affected_sessions)));
 DELETE FROM public.network_site_dns_mappings WHERE runtime_id=OLD.runtime_id AND tenant_id=OLD.tenant_id AND workspace_id=OLD.workspace_id;
 RETURN NEW;
END $$;


--
-- Name: guard_docker_hosts_identity(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_docker_hosts_identity() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.resource_uid := gen_random_uuid();
        NEW.configuration_revision := gen_random_uuid();
    ELSE
        IF NEW.resource_uid IS DISTINCT FROM OLD.resource_uid OR
           NEW.configuration_revision IS DISTINCT FROM OLD.configuration_revision THEN
            RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'Docker identity fields are database-owned';
        END IF;
        IF ROW(NEW.id, NEW.name, NEW.endpoint, NEW.environment, NEW.owner, NEW.team, NEW.virtualization_connection_id, NEW.vm_id, NEW.vm_name, NEW.available_port_start, NEW.available_port_end, NEW.labels, NEW.config)
            IS DISTINCT FROM ROW(OLD.id, OLD.name, OLD.endpoint, OLD.environment, OLD.owner, OLD.team, OLD.virtualization_connection_id, OLD.vm_id, OLD.vm_name, OLD.available_port_start, OLD.available_port_end, OLD.labels, OLD.config) THEN
            NEW.configuration_revision := gen_random_uuid();
        END IF;
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: guard_docker_project_dlp_deletion(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_docker_project_dlp_deletion() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF EXISTS (SELECT 1 FROM public.network_security_holds WHERE project_id=OLD.id AND active) THEN
  RAISE EXCEPTION 'active DLP network restrictions must be resolved before project deletion'
   USING ERRCODE='23514',CONSTRAINT='docker_project_active_dlp_hold';
 END IF;
 RETURN OLD;
END $$;


--
-- Name: guard_docker_project_runtime_identity(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_docker_project_runtime_identity() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF NEW.runtime_identity_version IS DISTINCT FROM OLD.runtime_identity_version THEN
        RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'Docker runtime identity cannot be adopted by updating configuration';
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: guard_docker_projects_identity(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_docker_projects_identity() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.resource_uid := gen_random_uuid();
        NEW.configuration_revision := gen_random_uuid();
    ELSE
        IF NEW.resource_uid IS DISTINCT FROM OLD.resource_uid OR
           NEW.configuration_revision IS DISTINCT FROM OLD.configuration_revision THEN
            RAISE EXCEPTION USING ERRCODE = '23514', MESSAGE = 'Docker identity fields are database-owned';
        END IF;
        IF ROW(NEW.id, NEW.host_id, NEW.name, NEW.slug, NEW.description, NEW.environment, NEW.owner, NEW.team, NEW.source_kind, NEW.source_ref, NEW.compose_content, NEW.env_content, NEW.template_id, NEW.ttl_seconds, NEW.expires_at, NEW.labels, NEW.config)
            IS DISTINCT FROM ROW(OLD.id, OLD.host_id, OLD.name, OLD.slug, OLD.description, OLD.environment, OLD.owner, OLD.team, OLD.source_kind, OLD.source_ref, OLD.compose_content, OLD.env_content, OLD.template_id, OLD.ttl_seconds, OLD.expires_at, OLD.labels, OLD.config) THEN
            NEW.configuration_revision := gen_random_uuid();
        END IF;
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: guard_endpoint_channel_device_removal(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_endpoint_channel_device_removal() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF TG_OP='UPDATE' THEN
  IF NEW.owner_user_id IS NOT DISTINCT FROM OLD.owner_user_id AND NEW.platform IS NOT DISTINCT FROM OLD.platform THEN RETURN NEW; END IF;
 END IF;
 IF EXISTS (
  SELECT 1 FROM public.endpoint_channel_policies p WHERE p.device_id=OLD.id AND p.published_version>0 AND
   (p.published->>'usb'='true' OR p.published->>'print'='true' OR p.published->>'clipboard'='true' OR EXISTS (
    SELECT 1 FROM public.endpoint_channel_runtime_owners owner WHERE owner.device_id=p.device_id AND NOT EXISTS (
    SELECT 1 FROM public.endpoint_channel_reports r JOIN public.network_runtime_credentials cred ON cred.id=r.credential_id
    WHERE r.device_id=p.device_id AND r.policy_version=p.published_version AND cred.runtime_id=owner.runtime_id
     AND r.received_at BETWEEN clock_timestamp()-interval '1 minute' AND clock_timestamp()+interval '30 seconds'
     AND cred.device_id=OLD.id AND cred.subject_id=OLD.owner_user_id::text AND cred.status='active' AND cred.revoked_at IS NULL
     AND cred.runtime_kind='endpoint' AND cred.tenant_id=OLD.tenant_id AND cred.workspace_id=OLD.workspace_id AND cred.capabilities @> '["windows-channel-controls-v1"]'::jsonb
     AND cred.not_before<=clock_timestamp() AND cred.expires_at>clock_timestamp()
     AND cred.generation=(SELECT MAX(n.generation) FROM public.network_runtime_credentials n WHERE n.runtime_id=cred.runtime_id AND n.tenant_id=cred.tenant_id AND n.workspace_id=cred.workspace_id)
     AND jsonb_array_length(r.observation->'channels')=3 AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(r.observation->'channels') c WHERE c->>'state'<>'off')
   )))
 ) THEN
  RAISE EXCEPTION 'release endpoint channel controls and confirm restoration before removing or reassigning the device'
   USING ERRCODE='23503',CONSTRAINT='endpoint_channel_release_required';
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF; RETURN NEW;
END $$;


--
-- Name: guard_managed_radius_binding(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_managed_radius_binding() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE poolid text;
BEGIN
    SELECT pool_id INTO poolid FROM public.network_radius_pools WHERE nas_binding_id=OLD.id;
    IF poolid IS NOT NULL AND current_setting('soha.radius_pool_writer',true) IS DISTINCT FROM poolid THEN
        RAISE EXCEPTION USING ERRCODE='23505', MESSAGE='managed_radius_binding_conflict';
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: guard_managed_radius_credential(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_managed_radius_credential() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE expected text;
BEGIN
 IF NEW.runtime_id LIKE 'radius-pool:%' THEN
  RAISE EXCEPTION USING ERRCODE='23505',MESSAGE='logical_radius_identity_reserved';
 END IF;
 IF NEW.runtime_id LIKE 'radius-member:%' THEN
  SELECT p.pool_id||':'||(p.state->>'slotHash') INTO expected
  FROM public.network_radius_members m JOIN public.network_radius_pools p ON p.pool_id=m.pool_id
  WHERE m.runtime_id=NEW.runtime_id;
  IF expected IS NULL OR current_setting('soha.radius_member_writer',true) IS DISTINCT FROM expected
   OR NEW.runtime_kind<>'nas' OR NOT (NEW.capabilities @> '["radius-managed-runtime-v1"]'::jsonb) THEN
   RAISE EXCEPTION USING ERRCODE='23505',MESSAGE='managed_radius_member_reserved';
  END IF;
 ELSIF NEW.capabilities @> '["radius-managed-runtime-v1"]'::jsonb THEN
  RAISE EXCEPTION USING ERRCODE='23505',MESSAGE='managed_radius_member_required';
 END IF;
 RETURN NEW;
END;
$$;


--
-- Name: guard_network_password_station(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_network_password_station() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF EXISTS(SELECT 1 FROM public.network_password_stations WHERE device_id=OLD.id)
       AND (NEW.owner_user_id IS DISTINCT FROM OLD.owner_user_id
            OR NEW.site_id IS DISTINCT FROM OLD.site_id
            OR NEW.management_state<>'unmanaged'
            OR NEW.posture_status<>'unknown'
            OR NEW.credential_generation<>OLD.credential_generation) THEN
        RAISE EXCEPTION 'password station cannot become an enrolled or managed device';
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: guard_service_reference_binding(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_service_reference_binding() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 PERFORM pg_advisory_xact_lock(hashtextextended('service-references:'||OLD.application_id,0));
 IF TG_OP='UPDATE' AND OLD.application_id IS DISTINCT FROM NEW.application_id AND EXISTS(SELECT 1 FROM environment_service_references WHERE source_binding_id=OLD.id OR consumer_binding_id=OLD.id) THEN
  RAISE EXCEPTION 'detach references before reassigning their application' USING ERRCODE='23514';
 END IF;
 IF TG_OP='UPDATE' AND EXISTS(SELECT 1 FROM environment_service_references WHERE source_binding_id=OLD.id) AND
 ROW(OLD.application_id,OLD.environment_id,OLD.cluster_id,OLD.namespace) IS DISTINCT FROM ROW(NEW.application_id,NEW.environment_id,NEW.cluster_id,NEW.namespace) THEN
  RAISE EXCEPTION 'detach consumers before relocating a source environment' USING ERRCODE='23514';
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;


--
-- Name: guard_service_reference_manifest_binding(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_service_reference_manifest_binding() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE app_id text;
BEGIN
 SELECT application_id INTO app_id FROM application_environments WHERE id=OLD.application_environment_id;
 IF app_id IS NOT NULL THEN PERFORM pg_advisory_xact_lock(hashtextextended('service-references:'||app_id,0)); END IF;
 IF EXISTS(SELECT 1 FROM release_targets t JOIN environment_service_reference_targets i ON i.target_id=t.id WHERE t.config_ref=OLD.id) THEN
  IF TG_OP='DELETE' THEN RAISE EXCEPTION 'detach consumers before deleting a Manifest source' USING ERRCODE='23514'; END IF;
  IF ROW(OLD.package_id,OLD.application_environment_id,OLD.cluster_id,OLD.namespace,OLD.enabled) IS DISTINCT FROM ROW(NEW.package_id,NEW.application_environment_id,NEW.cluster_id,NEW.namespace,NEW.enabled) THEN
   RAISE EXCEPTION 'detach consumers before relocating a Manifest source' USING ERRCODE='23514';
  END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;


--
-- Name: guard_service_reference_manifest_package(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_service_reference_manifest_package() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 PERFORM pg_advisory_xact_lock(hashtextextended('service-references:'||OLD.application_id,0));
 IF EXISTS(SELECT 1 FROM manifest_bindings b JOIN release_targets t ON t.config_ref=b.id JOIN environment_service_reference_targets i ON i.target_id=t.id WHERE b.package_id=OLD.id) THEN
  IF TG_OP='DELETE' THEN RAISE EXCEPTION 'detach consumers before deleting a Manifest package' USING ERRCODE='23514'; END IF;
  IF ROW(OLD.application_id,OLD.service_id,OLD.renderer,OLD.archived_at) IS DISTINCT FROM ROW(NEW.application_id,NEW.service_id,NEW.renderer,NEW.archived_at) THEN
   RAISE EXCEPTION 'detach consumers before archiving or reassociating a Manifest package' USING ERRCODE='23514';
  END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;


--
-- Name: guard_service_reference_manifest_source(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_service_reference_manifest_source() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE app_id text;
BEGIN
 SELECT application_id INTO app_id FROM manifest_packages WHERE id=OLD.package_id;
 IF app_id IS NOT NULL THEN PERFORM pg_advisory_xact_lock(hashtextextended('service-references:'||app_id,0)); END IF;
 IF EXISTS(SELECT 1 FROM manifest_bindings b JOIN release_targets t ON t.config_ref=b.id JOIN environment_service_reference_targets i ON i.target_id=t.id WHERE b.package_id=OLD.package_id) THEN
  IF TG_OP='DELETE' THEN RAISE EXCEPTION 'detach consumers before deleting a Manifest source' USING ERRCODE='23514'; END IF;
  IF ROW(OLD.package_id,OLD.mode,OLD.repository_id,OLD.ref_type,OLD.ref_value,OLD.source_path,OLD.include_patterns,OLD.exclude_patterns) IS DISTINCT FROM ROW(NEW.package_id,NEW.mode,NEW.repository_id,NEW.ref_type,NEW.ref_value,NEW.source_path,NEW.include_patterns,NEW.exclude_patterns) THEN
   RAISE EXCEPTION 'detach consumers before relocating a Manifest source' USING ERRCODE='23514';
  END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;


--
-- Name: guard_service_reference_target(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_service_reference_target() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE app_id text; binding_id text; svc_id text;
BEGIN
 IF TG_OP='DELETE' THEN binding_id:=OLD.application_environment_id; svc_id:=OLD.metadata->>'serviceId';
 ELSE binding_id:=NEW.application_environment_id; svc_id:=NEW.metadata->>'serviceId'; END IF;
 SELECT application_id INTO app_id FROM application_environments WHERE id=binding_id;
 IF app_id IS NOT NULL THEN PERFORM pg_advisory_xact_lock(hashtextextended('service-references:'||app_id,0)); END IF;
 IF TG_OP<>'DELETE' AND EXISTS(SELECT 1 FROM environment_service_references WHERE consumer_binding_id=binding_id AND service_id=svc_id) THEN
  RAISE EXCEPTION 'active reference occupies this consumer service slot' USING ERRCODE='23514';
 END IF;
 IF TG_OP='INSERT' AND EXISTS(SELECT 1 FROM environment_service_references WHERE source_binding_id=binding_id AND service_id=svc_id) AND NOT EXISTS(SELECT 1 FROM release_targets WHERE id=NEW.id AND application_environment_id=binding_id AND metadata->>'serviceId'=svc_id) THEN
  RAISE EXCEPTION 'detach consumers before adding source targets' USING ERRCODE='23514';
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 IF TG_OP='UPDATE' AND EXISTS(SELECT 1 FROM environment_service_reference_targets WHERE target_id=OLD.id) AND
 (ROW(OLD.application_environment_id,OLD.cluster_id,OLD.namespace,OLD.target_kind,OLD.executor_kind,OLD.config_ref,OLD.group_key,OLD.wave_key,OLD.region_key,OLD.workload_kind,OLD.workload_name,OLD.container_name,OLD.enabled,
 OLD.metadata->'serviceId',OLD.metadata->'ownershipMode',OLD.metadata->'importSource',OLD.metadata->'resourceUid',OLD.metadata->'resourceApiVersion',OLD.metadata->'resourceKind',OLD.metadata->'crdName',OLD.metadata->'resourceSource',OLD.helm_configuration->'releaseName') IS DISTINCT FROM
 ROW(NEW.application_environment_id,NEW.cluster_id,NEW.namespace,NEW.target_kind,NEW.executor_kind,NEW.config_ref,NEW.group_key,NEW.wave_key,NEW.region_key,NEW.workload_kind,NEW.workload_name,NEW.container_name,NEW.enabled,
 NEW.metadata->'serviceId',NEW.metadata->'ownershipMode',NEW.metadata->'importSource',NEW.metadata->'resourceUid',NEW.metadata->'resourceApiVersion',NEW.metadata->'resourceKind',NEW.metadata->'crdName',NEW.metadata->'resourceSource',NEW.helm_configuration->'releaseName')) THEN
  RAISE EXCEPTION 'detach consumers before changing source target identity or control' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;


--
-- Name: guard_service_reference_write(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.guard_service_reference_write() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE app_id text; source_id text; consumer_id text; svc_id text; target_count integer; indexed_count integer;
BEGIN
 IF TG_OP='DELETE' THEN
  app_id:=OLD.application_id; source_id:=OLD.source_binding_id;
 ELSE
  app_id:=NEW.application_id; source_id:=NEW.source_binding_id;
 END IF;
 PERFORM pg_advisory_xact_lock(hashtextextended('service-references:'||app_id,0));
 IF service_reference_source_busy(source_id) OR (TG_OP='UPDATE' AND service_reference_source_busy(OLD.source_binding_id)) THEN
  RAISE EXCEPTION 'source publication is in progress' USING ERRCODE='23514';
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 consumer_id:=NEW.consumer_binding_id; svc_id:=NEW.service_id;
 IF NOT EXISTS(SELECT 1 FROM application_environments c JOIN application_environments s ON s.application_id=c.application_id JOIN application_services a ON a.application_id=c.application_id WHERE c.id=consumer_id AND s.id=source_id AND c.application_id=app_id AND a.id=svc_id AND a.enabled) THEN
  RAISE EXCEPTION 'reference application or service changed' USING ERRCODE='23514';
 END IF;
 IF EXISTS(SELECT 1 FROM release_targets WHERE application_environment_id=consumer_id AND metadata->>'serviceId'=svc_id)
 OR EXISTS(SELECT 1 FROM environment_service_references WHERE consumer_binding_id=source_id AND service_id=svc_id)
 OR EXISTS(SELECT 1 FROM environment_service_references WHERE source_binding_id=consumer_id AND service_id=svc_id) THEN
  RAISE EXCEPTION 'references require an empty consumer slot and a directly owned source' USING ERRCODE='23514';
 END IF;
 SELECT count(*) INTO target_count FROM release_targets WHERE application_environment_id=source_id AND metadata->>'serviceId'=svc_id;
 SELECT count(DISTINCT t.id) INTO indexed_count FROM release_targets t JOIN jsonb_array_elements(NEW.preview->'targets') p ON t.id=p->>'targetId' WHERE t.application_environment_id=source_id AND t.metadata->>'serviceId'=svc_id;
 IF target_count<1 OR target_count>100 OR target_count<>indexed_count OR target_count<>jsonb_array_length(NEW.preview->'targets') THEN
  RAISE EXCEPTION 'reference requires the complete source target group' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;


--
-- Name: index_service_reference_targets(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.index_service_reference_targets() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 DELETE FROM environment_service_reference_targets WHERE reference_id=NEW.id;
 INSERT INTO environment_service_reference_targets(reference_id,target_id)
 SELECT NEW.id,p->>'targetId' FROM jsonb_array_elements(NEW.preview->'targets') p;
 RETURN NEW;
END $$;


--
-- Name: network_security_subject_restricted(text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.network_security_subject_restricted(actor text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$ SELECT EXISTS(SELECT 1 FROM public.network_security_holds WHERE subject_id=actor AND active) $$;


--
-- Name: network_security_subject_restricted(uuid); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.network_security_subject_restricted(actor uuid) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$ SELECT public.network_security_subject_restricted(actor::text) $$;


--
-- Name: network_workload_mutation_lock(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.network_workload_mutation_lock() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 PERFORM pg_advisory_xact_lock(hashtext('network-wireguard-mutations'));
 RETURN NULL;
END $$;


--
-- Name: reject_catalog_template_version_mutation(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.reject_catalog_template_version_mutation() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'published template versions are immutable';
END;
$$;


--
-- Name: reject_knowledge_version_update(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.reject_knowledge_version_update() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    RAISE EXCEPTION 'knowledge versions are immutable; publish a new version';
END;
$$;


--
-- Name: reserve_parent_runtime_uid(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.reserve_parent_runtime_uid() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_TABLE_NAME='network_proxy_deployments' THEN
        PERFORM public.reserve_runtime_slot_uid(NEW.state->>'workloadUid','proxy',NEW.proxy_id);
    ELSIF TG_TABLE_NAME='identity_outpost_runtime_deployments' THEN
        PERFORM public.reserve_runtime_slot_uid(NEW.state->>'workloadUid','outpost',NEW.outpost_id);
    ELSE
        PERFORM public.reserve_runtime_slot_uid(NEW.workload_uid,'radius',NEW.pool_id);
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: reserve_runtime_slot_uid(text, text, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.reserve_runtime_slot_uid(uid text, kind text, ownerid text) RETURNS void
    LANGUAGE plpgsql
    AS $$
DECLARE existing public.runtime_slot_owners%ROWTYPE;
BEGIN
    IF uid IS NULL OR uid='' THEN RETURN; END IF;
    INSERT INTO public.runtime_slot_owners(workload_uid,owner_kind,owner_id)
        VALUES(uid,kind,ownerid) ON CONFLICT DO NOTHING;
    SELECT * INTO existing FROM public.runtime_slot_owners WHERE workload_uid=uid FOR UPDATE;
    IF existing.owner_kind<>kind OR existing.owner_id<>ownerid THEN
        RAISE EXCEPTION USING ERRCODE='23505', MESSAGE='runtime_slot_owner_conflict', CONSTRAINT='runtime_slot_owner_conflict';
    END IF;
END;
$$;


--
-- Name: revoke_service_account_network_credentials(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.revoke_service_account_network_credentials() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF NEW.status=OLD.status AND NEW.role_ids::jsonb=OLD.role_ids::jsonb AND NEW.team_ids::jsonb=OLD.team_ids::jsonb THEN RETURN NEW; END IF;
 PERFORM pg_advisory_xact_lock(hashtext('network-wireguard-mutations'));
 UPDATE public.network_runtime_credentials SET status='revoked',revoked_at=CURRENT_TIMESTAMP
 WHERE subject_id='service_account:'||OLD.id AND runtime_kind='endpoint' AND status='active';
 RETURN NEW;
END $$;


--
-- Name: revoke_workload_credential_network(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.revoke_workload_credential_network() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF OLD.subject_id NOT LIKE 'service_account:%' OR OLD.status<>'active' THEN RETURN NEW; END IF;
 IF TG_OP='UPDATE' AND NEW.status='active' THEN RETURN NEW; END IF;
 PERFORM pg_advisory_xact_lock(hashtext('network-wireguard-mutations'));
 UPDATE public.network_runtime_sessions SET status='revoked',revoked_at=CURRENT_TIMESTAMP,revoke_reason='workload_credential_revoked',updated_at=CURRENT_TIMESTAMP
 WHERE tenant_id=OLD.tenant_id AND workspace_id=OLD.workspace_id AND runtime_id=OLD.runtime_id AND subject_id=OLD.subject_id AND device_id=OLD.device_id AND status IN ('pending','active','restricted','quarantine');
 UPDATE public.network_runtime_leases SET status='revoked',revoked_at=CURRENT_TIMESTAMP,revoke_reason='workload_credential_revoked',updated_at=CURRENT_TIMESTAMP
 WHERE tenant_id=OLD.tenant_id AND workspace_id=OLD.workspace_id AND status IN ('issued','active','revoking') AND session_id IN
 (SELECT id FROM public.network_runtime_sessions WHERE tenant_id=OLD.tenant_id AND workspace_id=OLD.workspace_id AND runtime_id=OLD.runtime_id AND subject_id=OLD.subject_id AND device_id=OLD.device_id AND status='revoked');
 UPDATE public.network_wireguard_peers SET status='revoked',revoked_at=CURRENT_TIMESTAMP,revoke_reason='workload_credential_revoked',updated_at=CURRENT_TIMESTAMP
 WHERE tenant_id=OLD.tenant_id AND workspace_id=OLD.workspace_id AND runtime_id=OLD.runtime_id AND device_id=OLD.device_id AND status='active';
 UPDATE public.network_runtime_configurations SET valid_until=LEAST(valid_until,CURRENT_TIMESTAMP)
 WHERE tenant_id=OLD.tenant_id AND workspace_id=OLD.workspace_id AND
 (runtime_id=OLD.runtime_id OR runtime_id IN (SELECT g.runtime_id FROM public.network_wireguard_peers p JOIN public.network_access_gateways g ON g.id=p.gateway_id WHERE p.tenant_id=OLD.tenant_id AND p.workspace_id=OLD.workspace_id AND p.runtime_id=OLD.runtime_id));
 RETURN NEW;
END $$;


--
-- Name: revoke_workload_token_credentials(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.revoke_workload_token_credentials() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
 IF TG_OP='UPDATE' THEN
  IF NEW.revoked_at IS NULL AND (NEW.expires_at IS NULL OR NEW.expires_at>CURRENT_TIMESTAMP)
   AND NEW.permission_keys::jsonb=OLD.permission_keys::jsonb
   AND (NEW.expires_at IS NULL OR OLD.expires_at IS NOT NULL AND NEW.expires_at>=OLD.expires_at) THEN RETURN NEW; END IF;
 END IF;
 PERFORM pg_advisory_xact_lock(hashtext('network-wireguard-mutations'));
 UPDATE public.network_runtime_credentials SET status='revoked',revoked_at=CURRENT_TIMESTAMP
 WHERE source_token_id=OLD.id AND subject_id='service_account:'||OLD.service_account_id AND status='active';
 RETURN NEW;
END $$;


--
-- Name: service_reference_source_busy(text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.service_reference_source_busy(binding_id text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
 SELECT EXISTS(SELECT 1 FROM delivery_plans WHERE application_environment_id=binding_id AND status='confirming')
 OR EXISTS(SELECT 1 FROM execution_tasks WHERE application_environment_id=binding_id AND status IN ('dispatching','running','canceling'))
$$;


--
-- Name: soha_directory_original_cancel_fence(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.soha_directory_original_cancel_fence() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF OLD.request_credential_id <> '' AND OLD.status = 'running'
       AND NEW.status = 'canceled' AND NEW.creator_stopped_at IS NULL THEN
        RETURN NULL;
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: soha_endpoint_generation_confirm(text, text, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.soha_endpoint_generation_confirm(runtime text, cert text, listener text) RETURNS boolean
    LANGUAGE plpgsql
    SET search_path TO 'pg_catalog'
    AS $$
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


--
-- Name: soha_endpoint_generation_current(text, text, text, timestamp with time zone); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.soha_endpoint_generation_current(runtime text, cert text, listener text, at_time timestamp with time zone) RETURNS integer
    LANGUAGE sql STABLE
    SET search_path TO 'pg_catalog'
    AS $$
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


--
-- Name: soha_endpoint_ingest_check(text, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.soha_endpoint_ingest_check(runtime_id text, fingerprint text) RETURNS boolean
    LANGUAGE sql SECURITY DEFINER
    SET search_path TO 'pg_catalog'
    AS $$
    SELECT public.soha_endpoint_generation_current(runtime_id, fingerprint, 'ingest', clock_timestamp()) IS NOT NULL
$$;


--
-- Name: soha_endpoint_ingest_confirm(text, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.soha_endpoint_ingest_confirm(runtime_id text, fingerprint text) RETURNS boolean
    LANGUAGE sql SECURITY DEFINER
    SET search_path TO 'pg_catalog'
    AS $$
    SELECT public.soha_endpoint_generation_confirm(runtime_id, fingerprint, 'ingest')
$$;


--
-- Name: soha_inspection_alert_occurrence(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.soha_inspection_alert_occurrence() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        NEW.inspection_occurrence := CASE WHEN NEW.status = 'firing' THEN 1 ELSE 0 END;
        NEW.inspection_occurrence_at := CASE WHEN NEW.status = 'firing' THEN clock_timestamp() ELSE NULL END;
    ELSE
        NEW.inspection_occurrence := OLD.inspection_occurrence;
        NEW.inspection_occurrence_at := OLD.inspection_occurrence_at;
        IF NEW.status = 'firing' AND (OLD.status <> 'firing' OR NEW.starts_at IS DISTINCT FROM OLD.starts_at) THEN
            NEW.inspection_occurrence := OLD.inspection_occurrence + 1;
            NEW.inspection_occurrence_at := clock_timestamp();
        END IF;
    END IF;
    RETURN NEW;
END
$$;


--
-- Name: soha_inspection_capture_alert(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.soha_inspection_capture_alert() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
DECLARE registration ai_inspection_tasks%ROWTYPE;
BEGIN
    IF NEW.status <> 'firing' OR NEW.source_type <> 'internal_rule' OR NEW.rule_id IS NULL THEN RETURN NULL; END IF;
    IF TG_OP = 'UPDATE' AND NEW.inspection_occurrence = OLD.inspection_occurrence THEN RETURN NULL; END IF;
    FOR registration IN
        SELECT * FROM ai_inspection_tasks t
        WHERE t.enabled AND t.interval_minutes > 0
          AND t.capability_config->'capabilityPlan' IS NOT NULL
          AND t.capability_config->'trigger'->>'kind' = 'alert'
          AND t.capability_config->'trigger'->>'alertRuleId' = NEW.rule_id
          AND (COALESCE(t.cluster_id,'') = '' OR t.cluster_id = NEW.cluster_id)
          AND (COALESCE(t.namespace,'') = '' OR t.namespace = NEW.namespace)
        ORDER BY t.id FOR UPDATE
    LOOP
        IF registration.updated_at > NEW.inspection_occurrence_at OR
           (registration.last_run_at IS NOT NULL AND registration.last_run_at + make_interval(mins => registration.interval_minutes) > NEW.inspection_occurrence_at) OR
           soha_inspection_has_active(registration.id) THEN CONTINUE; END IF;
        INSERT INTO ai_inspection_runs(id,task_id,triggered_by,status,severity,summary,findings,report,started_at,created_at)
        VALUES(gen_random_uuid()::text,registration.id,'alert','queued','info','Awaiting capability handoff','[]',
            json_build_object('registrationRevision',registration.revision,'eventId',NEW.id,
                'eventOccurrence',NEW.inspection_occurrence,'eventOccurredAt',NEW.inspection_occurrence_at),
            NEW.inspection_occurrence_at,NEW.inspection_occurrence_at)
        ON CONFLICT DO NOTHING;
        UPDATE ai_inspection_tasks SET last_run_at = NEW.inspection_occurrence_at WHERE id = registration.id;
    END LOOP;
    RETURN NULL;
END
$$;


--
-- Name: soha_inspection_has_active(text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.soha_inspection_has_active(registration_id text) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT EXISTS (
        SELECT 1 FROM ai_inspection_runs r
        LEFT JOIN workflow_runs w ON w.id = r.report->>'capabilityTaskId'
        WHERE r.task_id = registration_id AND (
            r.status = 'queued' OR
            (w.scope = 'capability_task' AND w.status NOT IN ('completed','partially_completed','failed','canceled','inconclusive'))
        )
    )
$$;


--
-- Name: soha_revoke_endpoint_runtime(text, timestamp with time zone, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.soha_revoke_endpoint_runtime(runtime text, at_time timestamp with time zone, reason text) RETURNS void
    LANGUAGE plpgsql
    SET search_path TO 'pg_catalog'
    AS $$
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


--
-- Name: sync_legacy_personal_environment_binding(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.sync_legacy_personal_environment_binding() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.data_ref = '' AND NEW.backend = 'container' AND NEW.provider = 'docker' THEN
            NEW.data_ref := 'personal-data:' || NEW.assistant_id;
        END IF;
        IF NEW.backend = 'container' AND NEW.provider = 'docker'
            AND NEW.compute_generation = 0 AND NEW.compute_ref = '' AND NEW.data_creation_attempted THEN
            NEW.compute_generation := 1;
            NEW.compute_ref := NEW.lease->>'id';
        END IF;
    ELSIF NEW.backend = 'container' AND NEW.provider = 'docker'
        AND NEW.compute_generation = OLD.compute_generation AND NEW.compute_ref = OLD.compute_ref
        AND (NEW.data_creation_attempted <> OLD.data_creation_attempted
            OR NEW.lease->>'id' IS DISTINCT FROM OLD.lease->>'id') THEN
        IF NEW.data_creation_attempted THEN
            NEW.compute_generation := OLD.compute_generation + 1;
            NEW.compute_ref := NEW.lease->>'id';
        ELSE
            NEW.compute_generation := 0;
            NEW.compute_ref := '';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: ai_access_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_access_policies (
    id text NOT NULL,
    name text NOT NULL,
    description text,
    enabled boolean DEFAULT true NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    ai_client_id text,
    effect text DEFAULT 'allow'::text NOT NULL,
    tool_patterns json DEFAULT '[]'::json NOT NULL,
    skill_ids json DEFAULT '[]'::json NOT NULL,
    resource_scopes json DEFAULT '{}'::json NOT NULL,
    risk_levels json DEFAULT '[]'::json NOT NULL,
    approval_policy json DEFAULT '{}'::json NOT NULL,
    conditions json DEFAULT '{}'::json NOT NULL,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: ai_agent_provider_catalog_state; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_agent_provider_catalog_state (
    id text NOT NULL,
    revision bigint NOT NULL,
    digest text NOT NULL,
    catalog jsonb NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT ai_agent_provider_catalog_singleton CHECK ((id = 'current'::text)),
    CONSTRAINT ai_agent_provider_catalog_state_revision_check CHECK ((revision > 0))
);


--
-- Name: ai_agent_provider_registry_acks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_agent_provider_registry_acks (
    runner_id text NOT NULL,
    revision bigint NOT NULL,
    active_revision bigint DEFAULT 0 NOT NULL,
    accepted boolean NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    acknowledgement jsonb NOT NULL,
    observed_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT ai_agent_provider_registry_acks_active_revision_check CHECK ((active_revision >= 0)),
    CONSTRAINT ai_agent_provider_registry_acks_revision_check CHECK ((revision > 0))
);


--
-- Name: ai_agent_run_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_agent_run_events (
    run_id text NOT NULL,
    sequence bigint NOT NULL,
    event_id text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: ai_agent_run_steps; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_agent_run_steps (
    run_id text NOT NULL,
    sequence bigint NOT NULL,
    attempt bigint NOT NULL,
    phase text NOT NULL,
    checkpoint jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: ai_agent_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_agent_runs (
    id text NOT NULL,
    provider_id text NOT NULL,
    provider_kind text NOT NULL,
    capability_id text NOT NULL,
    skill_ids json DEFAULT '[]'::json NOT NULL,
    session_id text,
    root_cause_run_id text,
    created_by text NOT NULL,
    status text NOT NULL,
    scope json DEFAULT '{}'::json NOT NULL,
    toolset json DEFAULT '{}'::json NOT NULL,
    tool_bindings json DEFAULT '[]'::json NOT NULL,
    skill_bindings json DEFAULT '[]'::json NOT NULL,
    input json DEFAULT '{}'::json NOT NULL,
    output json DEFAULT '{}'::json NOT NULL,
    tool_executions json DEFAULT '[]'::json NOT NULL,
    analysis_artifacts json DEFAULT '[]'::json NOT NULL,
    callback_token text NOT NULL,
    claimed_by_agent_id text,
    external_run_id text,
    error_message text,
    timeout_seconds integer DEFAULT 600 NOT NULL,
    queued_at timestamp without time zone NOT NULL,
    started_at timestamp without time zone,
    last_heartbeat_at timestamp without time zone,
    completed_at timestamp without time zone,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    secret_refs json DEFAULT '[]'::json NOT NULL,
    secret_principal json DEFAULT '{}'::json NOT NULL,
    secret_target json DEFAULT '{}'::json NOT NULL,
    native_request_id text,
    native_request_hash text,
    native_version bigint DEFAULT 0 NOT NULL,
    native_fence bigint DEFAULT 0 NOT NULL,
    native_lease_until timestamp with time zone,
    native_phase text DEFAULT ''::text NOT NULL,
    native_event_sequence bigint DEFAULT 0 NOT NULL,
    native_checkpoint jsonb DEFAULT '{}'::jsonb NOT NULL,
    native_cancel_at timestamp with time zone
);


--
-- Name: ai_analysis_profiles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_analysis_profiles (
    id text NOT NULL,
    name text NOT NULL,
    mode text NOT NULL,
    enabled_sources json DEFAULT '[]'::json NOT NULL,
    enabled_playbooks json DEFAULT '[]'::json NOT NULL,
    query_budgets json DEFAULT '{}'::json NOT NULL,
    output_style json DEFAULT '{}'::json NOT NULL,
    remediation_policy text DEFAULT 'suggest_only'::text NOT NULL,
    default_time_range_minutes integer DEFAULT 60 NOT NULL,
    timeout_seconds integer DEFAULT 90 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: ai_automation_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_automation_policies (
    id text NOT NULL,
    name text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    trigger_type text NOT NULL,
    agent_provider_id text DEFAULT 'internal'::text NOT NULL,
    trigger_conditions json DEFAULT '{}'::json NOT NULL,
    dedup_window_seconds integer DEFAULT 900 NOT NULL,
    analysis_profile_id text NOT NULL,
    remediation_policy text DEFAULT 'suggest_only'::text NOT NULL,
    approval_policy json DEFAULT '{}'::json NOT NULL,
    cooldown_seconds integer DEFAULT 0 NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    analysis_kinds json DEFAULT '["root_cause"]'::json NOT NULL
);


--
-- Name: ai_clients; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_clients (
    id text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    redirect_uris json DEFAULT '[]'::json NOT NULL,
    allowed_origins json DEFAULT '[]'::json NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: ai_data_sources; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_data_sources (
    id text NOT NULL,
    name text NOT NULL,
    source_type text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    credential_ref text,
    scope json DEFAULT '{}'::json NOT NULL,
    query_budget json DEFAULT '{}'::json NOT NULL,
    redaction_policy json DEFAULT '{}'::json NOT NULL,
    mcp_adapter text NOT NULL,
    config json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    source_kind text,
    backend_type text,
    validation_status text,
    validation_message text,
    last_validated_at timestamp without time zone
);


--
-- Name: ai_environment_leases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_environment_leases (
    id character varying(128) NOT NULL,
    template_id character varying(128) NOT NULL,
    status character varying(32) NOT NULL,
    expires_at timestamp with time zone,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL
);


--
-- Name: ai_environment_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_environment_templates (
    id character varying(128) NOT NULL,
    status character varying(32) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL
);


--
-- Name: ai_evaluation_datasets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_evaluation_datasets (
    id text NOT NULL,
    version text NOT NULL,
    schema_version text NOT NULL,
    name text NOT NULL,
    samples jsonb NOT NULL,
    created_at timestamp without time zone NOT NULL
);


--
-- Name: ai_evaluation_executor_profiles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_evaluation_executor_profiles (
    id character varying(128) NOT NULL,
    payload jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: ai_evaluation_feedback_samples; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_evaluation_feedback_samples (
    id character varying(128) NOT NULL,
    trace_ref character varying(512) NOT NULL,
    decision character varying(16) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    CONSTRAINT ai_evaluation_feedback_samples_decision_check CHECK (((decision)::text = ANY ((ARRAY['pending'::character varying, 'accepted'::character varying, 'rejected'::character varying, 'deleted'::character varying])::text[])))
);


--
-- Name: ai_evaluation_gate_decisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_evaluation_gate_decisions (
    id character varying(128) NOT NULL,
    candidate_run_id character varying(128) NOT NULL,
    decision character varying(16) NOT NULL,
    payload jsonb NOT NULL,
    evaluated_at timestamp with time zone NOT NULL,
    CONSTRAINT ai_evaluation_gate_decisions_decision_check CHECK (((decision)::text = ANY ((ARRAY['pass'::character varying, 'warn'::character varying, 'block'::character varying, 'error'::character varying])::text[])))
);


--
-- Name: ai_evaluation_gate_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_evaluation_gate_policies (
    id character varying(128) NOT NULL,
    version character varying(64) NOT NULL,
    payload jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: ai_evaluation_replay_plans; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_evaluation_replay_plans (
    id character varying(128) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL
);


--
-- Name: ai_evaluation_results; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_evaluation_results (
    run_id text NOT NULL,
    sample_id text NOT NULL,
    ordinal integer NOT NULL,
    schema_version text NOT NULL,
    retrieved_sources jsonb NOT NULL,
    produced_facts jsonb NOT NULL,
    actions jsonb NOT NULL,
    scores jsonb NOT NULL,
    passed boolean NOT NULL,
    failure_reasons jsonb NOT NULL,
    CONSTRAINT ai_evaluation_results_ordinal_check CHECK ((ordinal >= 0))
);


--
-- Name: ai_evaluation_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_evaluation_runs (
    id text NOT NULL,
    schema_version text NOT NULL,
    dataset_id text NOT NULL,
    dataset_version text NOT NULL,
    candidate_refs jsonb NOT NULL,
    status text NOT NULL,
    started_at timestamp without time zone NOT NULL,
    completed_at timestamp without time zone,
    aggregate_scores jsonb,
    CONSTRAINT ai_evaluation_runs_status_check CHECK ((status = ANY (ARRAY['running'::text, 'completed'::text]))),
    CONSTRAINT chk_ai_evaluation_runs_completion CHECK ((((status = 'running'::text) AND (completed_at IS NULL)) OR ((status = 'completed'::text) AND (completed_at IS NOT NULL))))
);


--
-- Name: ai_evaluation_sample_attempts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_evaluation_sample_attempts (
    run_id character varying(128) NOT NULL,
    sample_id character varying(128) NOT NULL,
    attempt integer NOT NULL,
    payload jsonb NOT NULL,
    completed_at timestamp with time zone NOT NULL,
    CONSTRAINT ai_evaluation_sample_attempts_attempt_check CHECK (((attempt > 0) AND (attempt <= 10)))
);


--
-- Name: ai_gateway_approval_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_approval_requests (
    id text NOT NULL,
    status text NOT NULL,
    strategy text NOT NULL,
    policy_id text,
    approval_policy_ref text,
    actor_type text NOT NULL,
    actor_id text NOT NULL,
    actor_name text,
    actor_roles json DEFAULT '[]'::json NOT NULL,
    actor_teams json DEFAULT '[]'::json NOT NULL,
    ai_client_id text,
    ai_client_name text,
    skill_id text,
    tool_name text NOT NULL,
    risk_level text NOT NULL,
    requires_approval boolean DEFAULT true NOT NULL,
    resource_scope json DEFAULT '{}'::json NOT NULL,
    tool_input json DEFAULT '{}'::json NOT NULL,
    secret_refs json DEFAULT '{}'::json NOT NULL,
    related_ids json DEFAULT '{}'::json NOT NULL,
    output json DEFAULT '{}'::json NOT NULL,
    summary text NOT NULL,
    request_id text,
    source_ip text,
    decided_by text,
    decided_by_name text,
    decided_at timestamp without time zone,
    decision_comment text,
    expires_at timestamp without time zone,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    actor_session_id text,
    actor_token_id text,
    actor_permission_ceiling json,
    protected_tool_input text
);


--
-- Name: ai_gateway_audit_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_audit_logs (
    id text NOT NULL,
    actor_type text NOT NULL,
    actor_id text NOT NULL,
    actor_name text,
    ai_client_id text,
    ai_client_name text,
    skill_id text,
    tool_name text,
    risk_level text,
    resource_scope json DEFAULT '{}'::json NOT NULL,
    action text NOT NULL,
    result text NOT NULL,
    summary text NOT NULL,
    request_id text,
    source_ip text,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone NOT NULL
);


--
-- Name: ai_gateway_llm_cache_entries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_llm_cache_entries (
    id text NOT NULL,
    cache_key text NOT NULL,
    scope_key text NOT NULL,
    public_model text NOT NULL,
    upstream_id text,
    upstream_model text,
    request_hash text NOT NULL,
    response_body_ciphertext text NOT NULL,
    response_headers json DEFAULT '{}'::json NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    hit_count integer DEFAULT 0 NOT NULL,
    expires_at timestamp without time zone,
    last_hit_at timestamp without time zone,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: ai_gateway_llm_call_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_llm_call_logs (
    id text NOT NULL,
    request_id text,
    actor_type text,
    actor_id text,
    actor_name text,
    token_id text,
    token_prefix text,
    token_kind text,
    ai_client_id text,
    public_model text,
    upstream_id text,
    upstream_name text,
    provider_kind text,
    upstream_model text,
    endpoint text,
    stream boolean DEFAULT false NOT NULL,
    status text NOT NULL,
    http_status integer DEFAULT 0 NOT NULL,
    upstream_status integer DEFAULT 0 NOT NULL,
    error_code text,
    error_message text,
    prompt_tokens integer DEFAULT 0 NOT NULL,
    completion_tokens integer DEFAULT 0 NOT NULL,
    total_tokens integer DEFAULT 0 NOT NULL,
    reasoning_tokens integer DEFAULT 0 NOT NULL,
    cached_read_tokens integer DEFAULT 0 NOT NULL,
    cached_write_tokens integer DEFAULT 0 NOT NULL,
    estimated_tokens boolean DEFAULT false NOT NULL,
    ttfb_ms bigint DEFAULT 0 NOT NULL,
    ttft_ms bigint DEFAULT 0 NOT NULL,
    duration_ms bigint DEFAULT 0 NOT NULL,
    input_bytes bigint DEFAULT 0 NOT NULL,
    output_bytes bigint DEFAULT 0 NOT NULL,
    cache_status text,
    route_trace json DEFAULT '{}'::json NOT NULL,
    source_ip text,
    user_agent text,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone NOT NULL
);


--
-- Name: ai_gateway_llm_health_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_llm_health_events (
    id text NOT NULL,
    upstream_id text,
    upstream_name text,
    provider_kind text,
    event_type text NOT NULL,
    status text NOT NULL,
    http_status integer DEFAULT 0 NOT NULL,
    latency_ms bigint DEFAULT 0 NOT NULL,
    error_code text,
    error_message text,
    message text,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone NOT NULL
);


--
-- Name: ai_gateway_llm_model_routes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_llm_model_routes (
    id text NOT NULL,
    public_model text NOT NULL,
    provider_kind text,
    upstream_id text,
    upstream_model text NOT NULL,
    route_group text,
    priority integer DEFAULT 100 NOT NULL,
    weight integer DEFAULT 1 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    transform_policy json DEFAULT '{}'::json NOT NULL,
    fallback_policy json DEFAULT '{}'::json NOT NULL,
    cache_policy json DEFAULT '{}'::json NOT NULL,
    rate_limit_profile_id text,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: ai_gateway_llm_upstreams; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_llm_upstreams (
    id text NOT NULL,
    name text NOT NULL,
    provider_kind text NOT NULL,
    base_url text NOT NULL,
    api_key_ciphertext text NOT NULL,
    api_key_prefix text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    priority integer DEFAULT 100 NOT NULL,
    weight integer DEFAULT 1 NOT NULL,
    timeout_seconds integer DEFAULT 120 NOT NULL,
    stream_timeout_seconds integer DEFAULT 300 NOT NULL,
    max_concurrency integer DEFAULT 0 NOT NULL,
    supported_models json DEFAULT '[]'::json NOT NULL,
    default_headers json DEFAULT '{}'::json NOT NULL,
    proxy_url text,
    health json DEFAULT '{}'::json NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: ai_gateway_rate_limit_counters; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_rate_limit_counters (
    key text NOT NULL,
    policy_id text NOT NULL,
    scope text NOT NULL,
    actor_type text,
    actor_id text,
    ai_client_id text,
    tool_name text,
    window_start timestamp without time zone NOT NULL,
    window_end timestamp without time zone NOT NULL,
    limit_value integer NOT NULL,
    count integer DEFAULT 0 NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: ai_gateway_rate_limit_states; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_rate_limit_states (
    key text NOT NULL,
    policy_id text NOT NULL,
    scope text NOT NULL,
    actor_type text,
    actor_id text,
    ai_client_id text,
    tool_name text,
    limit_value integer NOT NULL,
    burst_value integer DEFAULT 1 NOT NULL,
    interval_seconds double precision NOT NULL,
    tat timestamp without time zone NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: ai_gateway_skill_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_gateway_skill_bindings (
    id text NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    ai_client_id text,
    skill_id text NOT NULL,
    capability_refs json DEFAULT '[]'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: ai_inspection_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_inspection_runs (
    id text NOT NULL,
    task_id text NOT NULL,
    triggered_by text NOT NULL,
    status text NOT NULL,
    severity text NOT NULL,
    summary text NOT NULL,
    findings json DEFAULT '[]'::json NOT NULL,
    report json DEFAULT '{}'::json NOT NULL,
    started_at timestamp without time zone DEFAULT now() NOT NULL,
    completed_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: ai_inspection_tasks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_inspection_tasks (
    id text NOT NULL,
    title text NOT NULL,
    scope_type text DEFAULT 'platform'::text NOT NULL,
    cluster_id text,
    namespace text,
    checks json DEFAULT '[]'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    interval_minutes integer DEFAULT 0 NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_by text NOT NULL,
    last_run_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    capability_config jsonb DEFAULT '{}'::jsonb NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    execution_token_id text DEFAULT ''::text NOT NULL,
    CONSTRAINT ai_inspection_tasks_revision_check CHECK ((revision > 0))
);


--
-- Name: ai_knowledge_bases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_bases (
    id text NOT NULL,
    tenant_id text DEFAULT ''::text NOT NULL,
    workspace_id text DEFAULT ''::text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    owner_id text NOT NULL,
    scope jsonb DEFAULT '{"visibility": "private"}'::jsonb NOT NULL,
    retrieval_policy jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    deleted_at timestamp without time zone
);


--
-- Name: ai_knowledge_chunks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_chunks (
    id text NOT NULL,
    knowledge_base_id text NOT NULL,
    document_id text NOT NULL,
    document_title text NOT NULL,
    ordinal integer NOT NULL,
    content text NOT NULL,
    content_hash text NOT NULL,
    location jsonb DEFAULT '{}'::jsonb NOT NULL,
    token_count integer DEFAULT 0 NOT NULL,
    acl jsonb DEFAULT '{"visibility": "private"}'::jsonb NOT NULL,
    created_at timestamp without time zone NOT NULL
);


--
-- Name: ai_knowledge_document_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_document_versions (
    id text NOT NULL,
    document_id text NOT NULL,
    index_revision_id text DEFAULT ''::text NOT NULL,
    title text NOT NULL,
    uri text DEFAULT ''::text NOT NULL,
    version text NOT NULL,
    content_hash text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: ai_knowledge_documents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_documents (
    id text NOT NULL,
    knowledge_base_id text NOT NULL,
    source_id text NOT NULL,
    external_id text NOT NULL,
    title text NOT NULL,
    uri text DEFAULT ''::text NOT NULL,
    version text NOT NULL,
    content_hash text NOT NULL,
    acl jsonb DEFAULT '{"visibility": "private"}'::jsonb NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    chunk_count integer DEFAULT 0 NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    current_version_id text
);


--
-- Name: ai_knowledge_graph_revisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_graph_revisions (
    id character varying(128) NOT NULL,
    knowledge_base_id character varying(128) NOT NULL,
    source_index_ref character varying(128) NOT NULL,
    status character varying(16) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    published_at timestamp with time zone,
    CONSTRAINT ai_knowledge_graph_revisions_status_check CHECK (((status)::text = ANY ((ARRAY['building'::character varying, 'verified'::character varying, 'active'::character varying, 'failed'::character varying, 'superseded'::character varying])::text[])))
);


--
-- Name: ai_knowledge_index_revisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_index_revisions (
    id text NOT NULL,
    knowledge_base_id text NOT NULL,
    revision bigint NOT NULL,
    embedding_model text DEFAULT ''::text NOT NULL,
    chunker_version text NOT NULL,
    document_count integer DEFAULT 0 NOT NULL,
    chunk_count integer DEFAULT 0 NOT NULL,
    status text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    activated_at timestamp without time zone,
    embedding_upstream_id text DEFAULT ''::text NOT NULL,
    embedding_provider_kind text DEFAULT ''::text NOT NULL,
    embedding_upstream_model text DEFAULT ''::text NOT NULL
);


--
-- Name: ai_knowledge_ingestion_document_staging; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_ingestion_document_staging (
    job_id text NOT NULL,
    lease_token text NOT NULL,
    document_id text NOT NULL,
    document_payload jsonb NOT NULL,
    chunks_payload jsonb NOT NULL
);


--
-- Name: ai_knowledge_ingestion_jobs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_ingestion_jobs (
    id text NOT NULL,
    knowledge_base_id text NOT NULL,
    source_id text NOT NULL,
    target_revision bigint NOT NULL,
    stage text NOT NULL,
    status text NOT NULL,
    attempt integer DEFAULT 0 NOT NULL,
    max_attempts integer NOT NULL,
    cancel_requested boolean DEFAULT false NOT NULL,
    checkpoint jsonb NOT NULL,
    principal_snapshot jsonb NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    next_attempt_at timestamp without time zone,
    lease_token text DEFAULT ''::text NOT NULL,
    lease_expires_at timestamp without time zone,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    completed_at timestamp without time zone,
    CONSTRAINT ai_knowledge_ingestion_jobs_attempt_check CHECK ((attempt >= 0)),
    CONSTRAINT ai_knowledge_ingestion_jobs_max_attempts_check CHECK (((max_attempts >= 1) AND (max_attempts <= 10))),
    CONSTRAINT ai_knowledge_ingestion_jobs_stage_check CHECK ((stage = ANY (ARRAY['discovering'::text, 'fetching'::text, 'parsing'::text, 'chunking'::text, 'embedding'::text, 'indexing'::text, 'verifying'::text, 'publishing'::text]))),
    CONSTRAINT ai_knowledge_ingestion_jobs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'retry_wait'::text, 'cancelling'::text, 'cancelled'::text, 'failed'::text, 'succeeded'::text]))),
    CONSTRAINT ai_knowledge_ingestion_jobs_target_revision_check CHECK ((target_revision > 0)),
    CONSTRAINT chk_ai_knowledge_ingestion_terminal CHECK ((((status = ANY (ARRAY['cancelled'::text, 'failed'::text, 'succeeded'::text])) AND (completed_at IS NOT NULL)) OR ((status <> ALL (ARRAY['cancelled'::text, 'failed'::text, 'succeeded'::text])) AND (completed_at IS NULL))))
);


--
-- Name: ai_knowledge_ingestion_stages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_ingestion_stages (
    job_id text NOT NULL,
    sequence integer NOT NULL,
    stage text NOT NULL,
    status text NOT NULL,
    checkpoint jsonb NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    started_at timestamp without time zone NOT NULL,
    completed_at timestamp without time zone,
    CONSTRAINT ai_knowledge_ingestion_stages_sequence_check CHECK ((sequence >= 0))
);


--
-- Name: ai_knowledge_sources; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_sources (
    id text NOT NULL,
    knowledge_base_id text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    config_ref text DEFAULT ''::text NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    sync_policy jsonb DEFAULT '{"mode": "manual"}'::jsonb NOT NULL,
    cursor text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    last_error text DEFAULT ''::text NOT NULL,
    last_synced_at timestamp without time zone,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: ai_knowledge_sync_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_sync_runs (
    id text NOT NULL,
    knowledge_base_id text NOT NULL,
    source_id text NOT NULL,
    status text NOT NULL,
    documents_seen integer DEFAULT 0 NOT NULL,
    documents_stored integer DEFAULT 0 NOT NULL,
    chunks_stored integer DEFAULT 0 NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    started_at timestamp without time zone NOT NULL,
    completed_at timestamp without time zone
);


--
-- Name: ai_knowledge_version_chunks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_knowledge_version_chunks (
    id text NOT NULL,
    document_version_id text NOT NULL,
    ordinal integer NOT NULL,
    content text NOT NULL,
    content_hash text NOT NULL,
    location jsonb NOT NULL,
    token_count integer NOT NULL,
    embedding_model text DEFAULT ''::text NOT NULL,
    embedding_route text DEFAULT ''::text NOT NULL,
    embedding public.vector,
    embedding_dimension integer GENERATED ALWAYS AS (public.vector_dims(embedding)) STORED,
    search_vector tsvector GENERATED ALWAYS AS (to_tsvector('simple'::regconfig, content)) STORED,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    embedding_upstream_id text DEFAULT ''::text NOT NULL,
    embedding_provider_kind text DEFAULT ''::text NOT NULL,
    embedding_upstream_model text DEFAULT ''::text NOT NULL,
    CONSTRAINT ai_knowledge_version_chunks_embedding_check CHECK (((embedding IS NULL) OR ((public.vector_dims(embedding) >= 1) AND (public.vector_dims(embedding) <= 4096))))
);


--
-- Name: ai_memory_backend_banks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_memory_backend_banks (
    owner_type text NOT NULL,
    owner_id text NOT NULL,
    scope_hash text NOT NULL,
    bank_id text NOT NULL
);


--
-- Name: ai_memory_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_memory_policies (
    id character varying(128) NOT NULL,
    version character varying(64) NOT NULL,
    payload jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: ai_memory_records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_memory_records (
    id character varying(128) NOT NULL,
    owner_type character varying(16) NOT NULL,
    owner_id character varying(160) NOT NULL,
    scope_hash character varying(96) NOT NULL,
    status character varying(16) NOT NULL,
    expires_at timestamp with time zone,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    deleted_at timestamp with time zone,
    revision bigint DEFAULT 1 NOT NULL,
    CONSTRAINT ai_memory_records_owner_type_check CHECK (((owner_type)::text = ANY ((ARRAY['user'::character varying, 'session'::character varying, 'agent'::character varying])::text[]))),
    CONSTRAINT ai_memory_records_status_check CHECK (((status)::text = ANY ((ARRAY['active'::character varying, 'expired'::character varying, 'deleted'::character varying])::text[])))
);


--
-- Name: ai_memory_sync_outbox; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_memory_sync_outbox (
    id text NOT NULL,
    record_id text NOT NULL,
    revision bigint NOT NULL,
    document_id text NOT NULL,
    kind text NOT NULL,
    payload jsonb NOT NULL,
    dependency_id text,
    state text DEFAULT 'pending'::text NOT NULL,
    attempted boolean DEFAULT false NOT NULL,
    lease_token text DEFAULT ''::text NOT NULL,
    lease_until timestamp with time zone,
    next_attempt_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    operation_purged boolean DEFAULT false NOT NULL,
    CONSTRAINT ai_memory_sync_outbox_kind_check CHECK ((kind = ANY (ARRAY['retain'::text, 'delete'::text]))),
    CONSTRAINT ai_memory_sync_outbox_state_check CHECK ((state = ANY (ARRAY['pending'::text, 'retry'::text, 'done'::text, 'failed'::text, 'unknown'::text])))
);


--
-- Name: ai_messages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_messages (
    id text NOT NULL,
    session_id text NOT NULL,
    role text NOT NULL,
    content text NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: ai_multi_agent_plans; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_multi_agent_plans (
    id character varying(128) NOT NULL,
    status character varying(16) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    completed_at timestamp with time zone,
    CONSTRAINT ai_multi_agent_plans_status_check CHECK (((status)::text = ANY ((ARRAY['running'::character varying, 'completed'::character varying, 'failed'::character varying, 'cancelled'::character varying])::text[])))
);


--
-- Name: ai_native_tool_budget; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_native_tool_budget (
    run_id text NOT NULL,
    work_calls integer DEFAULT 0 NOT NULL,
    cleanup_calls integer DEFAULT 0 NOT NULL,
    work_limit integer DEFAULT 8 NOT NULL,
    cleanup_limit integer DEFAULT 8 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ai_native_tool_budget_check CHECK ((((work_limit >= 1) AND (work_limit <= 8)) AND ((cleanup_limit >= 1) AND (cleanup_limit <= 8)))),
    CONSTRAINT ai_native_tool_budget_check1 CHECK (((work_calls >= 0) AND (work_calls <= work_limit))),
    CONSTRAINT ai_native_tool_budget_check2 CHECK (((cleanup_calls >= 0) AND (cleanup_calls <= cleanup_limit)))
);


--
-- Name: ai_personal_agent_access; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_personal_agent_access (
    user_id text NOT NULL,
    status text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    requested_at timestamp with time zone NOT NULL,
    decided_at timestamp with time zone,
    decided_by text DEFAULT ''::text NOT NULL,
    CONSTRAINT ai_personal_agent_access_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'approved'::text, 'rejected'::text, 'revoked'::text]))),
    CONSTRAINT ai_personal_agent_access_version_check CHECK ((version > 0))
);


--
-- Name: ai_personal_assistants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_personal_assistants (
    id text NOT NULL,
    created_by text NOT NULL,
    name text NOT NULL,
    main_session_id text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    avatar_url text DEFAULT ''::text NOT NULL,
    avatar_poster_url text DEFAULT ''::text NOT NULL,
    avatar_motion text DEFAULT 'auto'::text NOT NULL,
    CONSTRAINT ai_personal_assistants_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 60)))
);


--
-- Name: ai_personal_browser_controls; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_personal_browser_controls (
    assistant_id text NOT NULL,
    owner_id text NOT NULL,
    control_id text NOT NULL,
    generation bigint NOT NULL,
    owner_mode text NOT NULL,
    task_id text DEFAULT ''::text NOT NULL,
    instance_id text DEFAULT ''::text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ai_personal_browser_controls_generation_check CHECK (((generation >= 1) AND (generation <= '9007199254740991'::bigint))),
    CONSTRAINT ai_personal_browser_controls_owner_mode_check CHECK ((owner_mode = ANY (ARRAY['user'::text, 'agent'::text, 'released'::text])))
);


--
-- Name: ai_personal_commands; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_personal_commands (
    id text NOT NULL,
    assistant_id text NOT NULL,
    created_by text NOT NULL,
    request_hash text NOT NULL,
    task_id text NOT NULL,
    lease jsonb NOT NULL,
    env_operation_id text NOT NULL,
    state text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    output text DEFAULT ''::text NOT NULL,
    output_digest text DEFAULT ''::text NOT NULL,
    observed_at timestamp with time zone,
    operation_until timestamp with time zone NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ai_personal_commands_request_hash_check CHECK ((request_hash ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT ai_personal_commands_state_check CHECK ((state = ANY (ARRAY['dispatching'::text, 'succeeded'::text, 'failed'::text, 'unknown'::text, 'not_dispatched'::text, 'cancelling'::text, 'canceled'::text, 'cancellation_unknown'::text]))),
    CONSTRAINT ai_personal_commands_version_check CHECK ((version > 0))
);


--
-- Name: ai_personal_environments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_personal_environments (
    assistant_id text NOT NULL,
    created_by text NOT NULL,
    template_id text NOT NULL,
    agent_cluster_id text NOT NULL,
    lease_seconds integer NOT NULL,
    lease jsonb NOT NULL,
    state text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    data_initialized boolean DEFAULT false NOT NULL,
    data_creation_attempted boolean DEFAULT false NOT NULL,
    usage jsonb,
    observed_at timestamp with time zone,
    updated_at timestamp with time zone NOT NULL,
    operation_id text DEFAULT ''::text NOT NULL,
    operation_until timestamp with time zone,
    active_task_id text DEFAULT ''::text NOT NULL,
    backend text DEFAULT 'container'::text NOT NULL,
    provider text DEFAULT 'docker'::text NOT NULL,
    policy_revision text DEFAULT 'legacy-docker-v1'::text NOT NULL,
    compute_ref text DEFAULT ''::text NOT NULL,
    compute_generation bigint DEFAULT 0 NOT NULL,
    data_ref text DEFAULT ''::text NOT NULL,
    vm_identity jsonb,
    CONSTRAINT ai_personal_environments_check CHECK (((operation_id = ''::text) = (operation_until IS NULL))),
    CONSTRAINT ai_personal_environments_lease_seconds_check CHECK (((lease_seconds >= 60) AND (lease_seconds <= 3600))),
    CONSTRAINT ai_personal_environments_state_check CHECK ((state = ANY (ARRAY['unprovisioned'::text, 'pending'::text, 'ready'::text, 'sleeping'::text, 'missing'::text, 'expired'::text, 'unknown'::text, 'quota_exceeded'::text, 'deleting'::text, 'deletion_unknown'::text, 'deleted'::text]))),
    CONSTRAINT ai_personal_environments_version_check CHECK ((version > 0)),
    CONSTRAINT personal_environment_backend_provider CHECK ((((backend = 'container'::text) AND (provider = 'docker'::text)) OR ((backend = 'vm'::text) AND (provider = ANY (ARRAY['pve'::text, 'kubevirt'::text]))))),
    CONSTRAINT personal_environment_compute_generation CHECK ((compute_generation >= 0)),
    CONSTRAINT personal_environment_compute_ref CHECK ((((compute_generation = 0) AND (compute_ref = ''::text)) OR ((compute_generation > 0) AND ((length(compute_ref) >= 1) AND (length(compute_ref) <= 128))))),
    CONSTRAINT personal_environment_data_ref CHECK (((length(data_ref) >= 1) AND (length(data_ref) <= 128))),
    CONSTRAINT personal_environment_policy_revision CHECK (((length(policy_revision) >= 1) AND (length(policy_revision) <= 128))),
    CONSTRAINT personal_vm_identity_backend CHECK (((backend = 'vm'::text) OR (vm_identity IS NULL)))
);


--
-- Name: ai_personal_feed_items; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_personal_feed_items (
    id text NOT NULL,
    owner text NOT NULL,
    title text NOT NULL,
    body text NOT NULL,
    reason text NOT NULL,
    sources jsonb NOT NULL,
    source_key text NOT NULL,
    liked boolean DEFAULT false NOT NULL,
    hidden boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone NOT NULL
);


--
-- Name: ai_personal_feed_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_personal_feed_settings (
    owner text NOT NULL,
    instructions text NOT NULL,
    search_tool text DEFAULT ''::text NOT NULL,
    auto_update boolean DEFAULT false NOT NULL,
    state text DEFAULT 'idle'::text NOT NULL,
    error text DEFAULT ''::text NOT NULL,
    job_id text DEFAULT ''::text NOT NULL,
    lease_until timestamp with time zone,
    last_attempt_at timestamp with time zone,
    last_updated_at timestamp with time zone,
    next_update_at timestamp with time zone,
    CONSTRAINT ai_personal_feed_settings_state_check CHECK ((state = ANY (ARRAY['idle'::text, 'queued'::text, 'running'::text, 'failed'::text])))
);


--
-- Name: ai_personal_guest_renewals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_personal_guest_renewals (
    request_id text NOT NULL,
    binding_id text NOT NULL,
    old_fingerprint text NOT NULL,
    new_fingerprint text NOT NULL,
    csr_hash text NOT NULL,
    result jsonb NOT NULL,
    commit_before timestamp with time zone NOT NULL,
    committed boolean DEFAULT false NOT NULL,
    superseded boolean DEFAULT false NOT NULL
);


--
-- Name: ai_personal_guests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_personal_guests (
    binding_id text NOT NULL,
    assistant_id text NOT NULL,
    binding_version bigint NOT NULL,
    binding jsonb NOT NULL,
    certificate_fingerprint text NOT NULL,
    access_version bigint NOT NULL,
    enrollment_id text NOT NULL,
    challenge_hash text NOT NULL,
    enrollment_issued_at timestamp with time zone NOT NULL,
    enrollment_expires_at timestamp with time zone NOT NULL,
    status text NOT NULL,
    last_sequence bigint DEFAULT 0 NOT NULL,
    last_heartbeat_at timestamp with time zone,
    CONSTRAINT ai_personal_guests_access_version_check CHECK ((access_version > 0)),
    CONSTRAINT ai_personal_guests_binding_version_check CHECK (((binding_version >= 1) AND (binding_version <= '9007199254740991'::bigint))),
    CONSTRAINT ai_personal_guests_certificate_fingerprint_check CHECK ((certificate_fingerprint ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT ai_personal_guests_challenge_hash_check CHECK ((challenge_hash ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT ai_personal_guests_check CHECK ((((binding ->> 'id'::text) = binding_id) AND ((binding ->> 'assistantId'::text) = assistant_id) AND (((binding ->> 'version'::text))::bigint = binding_version))),
    CONSTRAINT ai_personal_guests_last_sequence_check CHECK (((last_sequence >= 0) AND (last_sequence <= '9007199254740991'::bigint))),
    CONSTRAINT ai_personal_guests_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'registered'::text, 'revoked'::text])))
);


--
-- Name: ai_production_operations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_production_operations (
    id character varying(128) NOT NULL,
    kind character varying(32) NOT NULL,
    category character varying(32) NOT NULL,
    status character varying(32) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL
);


--
-- Name: ai_provider_conformance_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_provider_conformance_runs (
    id character varying(128) NOT NULL,
    status character varying(32) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL
);


--
-- Name: ai_provider_rollouts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_provider_rollouts (
    id character varying(128) NOT NULL,
    status character varying(32) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL
);


--
-- Name: ai_root_cause_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_root_cause_runs (
    id text NOT NULL,
    title text NOT NULL,
    created_by text NOT NULL,
    status text NOT NULL,
    severity text NOT NULL,
    summary text NOT NULL,
    cluster_id text,
    namespace text,
    workload_kind text,
    workload_name text,
    alert_id text,
    time_range_minutes integer DEFAULT 60 NOT NULL,
    question text,
    evidence json DEFAULT '[]'::json NOT NULL,
    hypotheses json DEFAULT '[]'::json NOT NULL,
    recommendations json DEFAULT '[]'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    analysis_profile_id text,
    trigger_type text DEFAULT 'manual'::text NOT NULL,
    data_source_snapshot json DEFAULT '{}'::json NOT NULL,
    playbook_results json DEFAULT '{}'::json NOT NULL,
    remediation_plan json DEFAULT '{}'::json NOT NULL,
    dedup_key text,
    kind text DEFAULT 'root_cause'::text NOT NULL,
    session_id text,
    tool_executions json DEFAULT '[]'::json NOT NULL
);


--
-- Name: ai_runbook_evidence; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_runbook_evidence (
    id character varying(128) NOT NULL,
    runbook_id character varying(128) NOT NULL,
    operation_id character varying(128) NOT NULL,
    status character varying(32) NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL
);


--
-- Name: ai_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_sessions (
    id text NOT NULL,
    title text NOT NULL,
    created_by text NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    deleted_at timestamp without time zone
);


--
-- Name: ai_workbench_runtime_asset_state; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_workbench_runtime_asset_state (
    kind text NOT NULL,
    asset_id text NOT NULL,
    version text NOT NULL,
    enabled boolean NOT NULL,
    updated_by text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ai_workbench_runtime_asset_state_kind_check CHECK ((kind = ANY (ARRAY['mcp'::text, 'skill'::text, 'hook'::text])))
);


--
-- Name: ai_workbench_runtime_profile_revisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ai_workbench_runtime_profile_revisions (
    profile_id text NOT NULL,
    revision bigint NOT NULL,
    scope text NOT NULL,
    enabled boolean NOT NULL,
    name text NOT NULL,
    assets jsonb NOT NULL,
    model_preferences jsonb NOT NULL,
    max_output_tokens integer NOT NULL,
    published_by text NOT NULL,
    published_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT ai_workbench_runtime_profile_revisions_assets_check CHECK ((jsonb_typeof(assets) = 'array'::text)),
    CONSTRAINT ai_workbench_runtime_profile_revisions_max_output_tokens_check CHECK (((max_output_tokens >= 0) AND (max_output_tokens <= 4096))),
    CONSTRAINT ai_workbench_runtime_profile_revisions_model_preferences_check CHECK ((jsonb_typeof(model_preferences) = 'object'::text)),
    CONSTRAINT ai_workbench_runtime_profile_revisions_revision_check CHECK ((revision > 0)),
    CONSTRAINT ai_workbench_runtime_profile_revisions_scope_check CHECK ((scope = ANY (ARRAY['chat'::text, 'heya'::text])))
);


--
-- Name: alert_delivery_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_delivery_logs (
    id text NOT NULL,
    alert_id text NOT NULL,
    channel_id text,
    status text NOT NULL,
    summary text,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: alert_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_events (
    id text NOT NULL,
    rule_id text,
    source_type text NOT NULL,
    source_system text,
    fingerprint text NOT NULL,
    title text NOT NULL,
    summary text NOT NULL,
    severity text NOT NULL,
    status text NOT NULL,
    cluster_id text,
    namespace text,
    labels json DEFAULT '{}'::json NOT NULL,
    annotations json DEFAULT '{}'::json NOT NULL,
    receiver text,
    generator_url text,
    current_state text,
    last_notification_at timestamp without time zone,
    starts_at timestamp without time zone,
    ends_at timestamp without time zone,
    last_seen_at timestamp without time zone DEFAULT now() NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    query_snapshot jsonb,
    inspection_occurrence bigint DEFAULT 0 NOT NULL,
    inspection_occurrence_at timestamp with time zone
);


--
-- Name: alert_integrations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_integrations (
    id text NOT NULL,
    name text NOT NULL,
    integration_type text NOT NULL,
    description text,
    token text NOT NULL,
    label_mapping json DEFAULT '{}'::json NOT NULL,
    dedupe_config json DEFAULT '{}'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    last_error text,
    last_received_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: alert_rule_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_rule_runs (
    id text NOT NULL,
    rule_id text NOT NULL,
    status text NOT NULL,
    summary text,
    result json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    matched boolean DEFAULT false NOT NULL,
    duration_ms integer DEFAULT 0 NOT NULL,
    error text,
    query_snapshot jsonb
);


--
-- Name: alert_rules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_rules (
    id text NOT NULL,
    name text NOT NULL,
    rule_type text NOT NULL,
    datasource_selector json DEFAULT '{}'::json NOT NULL,
    query_spec json DEFAULT '{}'::json NOT NULL,
    threshold_spec json DEFAULT '{}'::json NOT NULL,
    for_seconds integer DEFAULT 0 NOT NULL,
    group_by json DEFAULT '[]'::json NOT NULL,
    labels json DEFAULT '{}'::json NOT NULL,
    annotations json DEFAULT '{}'::json NOT NULL,
    notification_policy_id text,
    healing_policy_ids json DEFAULT '[]'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: alert_silences; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.alert_silences (
    id text NOT NULL,
    name text NOT NULL,
    matchers json DEFAULT '{}'::json NOT NULL,
    reason text,
    starts_at timestamp without time zone NOT NULL,
    ends_at timestamp without time zone NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: announcement_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.announcement_receipts (
    id text NOT NULL,
    announcement_id text NOT NULL,
    user_id uuid NOT NULL,
    read_at timestamp without time zone NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: announcements; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.announcements (
    id text NOT NULL,
    title text NOT NULL,
    content text NOT NULL,
    level text DEFAULT 'info'::text NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    audience text DEFAULT 'all'::text NOT NULL,
    sticky boolean DEFAULT false NOT NULL,
    starts_at timestamp without time zone,
    ends_at timestamp without time zone,
    published_at timestamp without time zone,
    created_by text,
    updated_by text,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: app_hosting_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.app_hosting_settings (
    scope_key text DEFAULT 'default'::text NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    apps_domain text DEFAULT ''::text NOT NULL,
    public_scheme text DEFAULT 'https'::text NOT NULL,
    storage_integration_id text DEFAULT ''::text NOT NULL,
    storage_prefix text DEFAULT 'app-hosting'::text NOT NULL,
    allow_organization_visibility boolean DEFAULT true NOT NULL,
    max_bundle_compressed_bytes bigint DEFAULT 52428800 NOT NULL,
    max_bundle_uncompressed_bytes bigint DEFAULT 157286400 NOT NULL,
    max_bundle_file_count integer DEFAULT 2000 NOT NULL,
    max_apps_per_owner integer DEFAULT 20 NOT NULL,
    retained_revisions_per_app integer DEFAULT 10 NOT NULL,
    gateway_token_sha256 text DEFAULT ''::text NOT NULL,
    gateway_token_rotated_at timestamp with time zone,
    previous_gateway_token_sha256 text DEFAULT ''::text NOT NULL,
    previous_gateway_token_expires_at timestamp with time zone,
    visitor_id_secret_encrypted text DEFAULT ''::text NOT NULL,
    updated_by text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone,
    organization_visibility_policy text DEFAULT 'allow_direct'::text NOT NULL,
    policy_version bigint DEFAULT 1 NOT NULL,
    governance jsonb,
    CONSTRAINT app_hosting_settings_governance_check CHECK ((jsonb_typeof(governance) = 'object'::text)),
    CONSTRAINT app_hosting_settings_max_apps_per_owner_check CHECK ((max_apps_per_owner > 0)),
    CONSTRAINT app_hosting_settings_max_bundle_compressed_bytes_check CHECK ((max_bundle_compressed_bytes > 0)),
    CONSTRAINT app_hosting_settings_max_bundle_file_count_check CHECK ((max_bundle_file_count > 0)),
    CONSTRAINT app_hosting_settings_max_bundle_uncompressed_bytes_check CHECK ((max_bundle_uncompressed_bytes > 0)),
    CONSTRAINT app_hosting_settings_org_visibility_policy_check CHECK ((organization_visibility_policy = ANY (ARRAY['allow_direct'::text, 'require_approval'::text, 'disabled'::text]))),
    CONSTRAINT app_hosting_settings_policy_version_check CHECK ((policy_version >= 1)),
    CONSTRAINT app_hosting_settings_public_scheme_check CHECK ((public_scheme = ANY (ARRAY['https'::text, 'http'::text]))),
    CONSTRAINT app_hosting_settings_retained_revisions_per_app_check CHECK ((retained_revisions_per_app > 0)),
    CONSTRAINT app_hosting_settings_scope_key_check CHECK ((scope_key = 'default'::text))
);


--
-- Name: app_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.app_settings (
    setting_key text NOT NULL,
    category text NOT NULL,
    value json DEFAULT '{}'::json NOT NULL,
    updated_by text,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: application_build_sources; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.application_build_sources (
    id text NOT NULL,
    application_id text NOT NULL,
    source_name text NOT NULL,
    source_type text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    build_image text,
    default_tag text,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: application_environments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.application_environments (
    id text NOT NULL,
    application_id text NOT NULL,
    environment_id text NOT NULL,
    workflow_template_id text,
    build_policy json DEFAULT '{}'::json NOT NULL,
    release_policy json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    strategy_profile_id text,
    promotion_policy_id text,
    artifact_policy_id text,
    resource_selector jsonb DEFAULT '{}'::jsonb NOT NULL,
    alias text,
    cluster_id text,
    namespace text,
    registry_id text,
    workflow_template_version bigint DEFAULT 0 NOT NULL,
    CONSTRAINT application_environments_workflow_template_version_check CHECK ((workflow_template_version >= 0))
);


--
-- Name: application_repositories; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.application_repositories (
    application_id text NOT NULL,
    repository_id text NOT NULL
);


--
-- Name: application_service_containers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.application_service_containers (
    id text NOT NULL,
    service_id text NOT NULL,
    container_name text NOT NULL,
    image_repository text,
    default_tag_template text,
    dockerfile_path text,
    build_context_dir text,
    runtime_ports jsonb DEFAULT '[]'::jsonb NOT NULL,
    env_schema jsonb DEFAULT '{}'::jsonb NOT NULL,
    resource_profile jsonb DEFAULT '{}'::jsonb NOT NULL,
    health_check jsonb DEFAULT '{}'::jsonb NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: application_services; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.application_services (
    id text NOT NULL,
    application_id text NOT NULL,
    service_key text NOT NULL,
    service_name text NOT NULL,
    description text,
    service_kind text DEFAULT 'kubernetes_workload'::text NOT NULL,
    owner_team text,
    repository_provider text,
    repository_project_id text,
    repository_path text,
    default_branch text,
    build_source_id text,
    enabled boolean DEFAULT true NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    repository_id text,
    version bigint DEFAULT 1 NOT NULL,
    deployment_template jsonb,
    CONSTRAINT application_services_version_check CHECK ((version > 0))
);


--
-- Name: applications; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.applications (
    id text NOT NULL,
    name text NOT NULL,
    app_key text NOT NULL,
    app_group text NOT NULL,
    language text NOT NULL,
    description text,
    owner_team text,
    repository_provider text,
    repository_project_id text,
    repository_path text,
    default_branch text,
    default_tag text,
    build_image text,
    build_context_dir text,
    dockerfile_path text,
    enabled boolean DEFAULT true NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    business_line_id text,
    version bigint DEFAULT 1 NOT NULL,
    CONSTRAINT applications_version_check CHECK ((version > 0))
);


--
-- Name: assistant_mesh_assets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assistant_mesh_assets (
    id uuid NOT NULL,
    owner_id uuid NOT NULL,
    kind text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT assistant_mesh_assets_kind_check CHECK ((kind = ANY (ARRAY['skill'::text, 'experience_card'::text, 'work_pulse'::text, 'mcp'::text]))),
    CONSTRAINT assistant_mesh_assets_payload_check CHECK ((jsonb_typeof(payload) = 'object'::text))
);


--
-- Name: assistant_mesh_delegations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assistant_mesh_delegations (
    id uuid NOT NULL,
    caller_id uuid NOT NULL,
    owner_id uuid NOT NULL,
    request_id uuid NOT NULL,
    capability text NOT NULL,
    capability_field text NOT NULL,
    input_hash text NOT NULL,
    status text DEFAULT 'awaiting_owner_approval'::text NOT NULL,
    result text DEFAULT ''::text NOT NULL,
    result_hash text,
    device_id text,
    mode text,
    ticket_hash text,
    ticket_expires_at timestamp with time zone,
    fence integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    closed_at timestamp with time zone,
    CONSTRAINT assistant_mesh_delegations_capability_check CHECK ((capability = 'desktop.os-version.v1'::text)),
    CONSTRAINT assistant_mesh_delegations_capability_field_check CHECK ((capability_field = ANY (ARRAY['productVersion'::text, 'buildVersion'::text]))),
    CONSTRAINT assistant_mesh_delegations_check CHECK ((expires_at > created_at)),
    CONSTRAINT assistant_mesh_delegations_device_id_check CHECK (((device_id IS NULL) OR ((length(btrim(device_id)) > 0) AND (length(device_id) <= 200)))),
    CONSTRAINT assistant_mesh_delegations_fence_check CHECK ((fence >= 0)),
    CONSTRAINT assistant_mesh_delegations_input_hash_check CHECK ((input_hash ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT assistant_mesh_delegations_mode_check CHECK (((mode IS NULL) OR (length(mode) <= 32))),
    CONSTRAINT assistant_mesh_delegations_result_hash_check CHECK (((result_hash IS NULL) OR (result_hash ~ '^[0-9a-f]{64}$'::text))),
    CONSTRAINT assistant_mesh_delegations_status_check CHECK ((status = ANY (ARRAY['awaiting_owner_approval'::text, 'approved'::text, 'executing'::text, 'awaiting_confirmation'::text, 'completed'::text, 'declined'::text, 'invalidated'::text, 'expired'::text, 'failed'::text]))),
    CONSTRAINT assistant_mesh_delegations_ticket_hash_check CHECK (((ticket_hash IS NULL) OR (ticket_hash ~ '^[0-9a-f]{64}$'::text)))
);


--
-- Name: assistant_mesh_feishu_jobs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assistant_mesh_feishu_jobs (
    scope text NOT NULL,
    id text NOT NULL,
    stage text NOT NULL,
    group_id text DEFAULT ''::text NOT NULL,
    sender_id text DEFAULT ''::text NOT NULL,
    target_id text DEFAULT ''::text NOT NULL,
    question text DEFAULT ''::text NOT NULL,
    caller_id text DEFAULT ''::text NOT NULL,
    owner_id text DEFAULT ''::text NOT NULL,
    inquiry_id text DEFAULT ''::text NOT NULL,
    claim_id uuid,
    claim_expires_at timestamp with time zone,
    outcome text DEFAULT ''::text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    next_at timestamp with time zone NOT NULL,
    started_at timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT assistant_mesh_feishu_jobs_attempts_check CHECK ((attempts >= 0)),
    CONSTRAINT assistant_mesh_feishu_jobs_caller_id_check CHECK ((length(caller_id) <= 512)),
    CONSTRAINT assistant_mesh_feishu_jobs_group_id_check CHECK ((length(group_id) <= 512)),
    CONSTRAINT assistant_mesh_feishu_jobs_id_check CHECK (((length(btrim(id)) > 0) AND (length(id) <= 256))),
    CONSTRAINT assistant_mesh_feishu_jobs_inquiry_id_check CHECK ((length(inquiry_id) <= 512)),
    CONSTRAINT assistant_mesh_feishu_jobs_outcome_check CHECK ((length(outcome) <= 128)),
    CONSTRAINT assistant_mesh_feishu_jobs_owner_id_check CHECK ((length(owner_id) <= 512)),
    CONSTRAINT assistant_mesh_feishu_jobs_question_check CHECK ((length(question) <= 8000)),
    CONSTRAINT assistant_mesh_feishu_jobs_scope_check CHECK (((length(btrim(scope)) > 0) AND (length(scope) <= 256))),
    CONSTRAINT assistant_mesh_feishu_jobs_sender_id_check CHECK ((length(sender_id) <= 512)),
    CONSTRAINT assistant_mesh_feishu_jobs_stage_check CHECK ((stage = ANY (ARRAY['receipt'::text, 'question'::text, 'answer'::text, 'done'::text]))),
    CONSTRAINT assistant_mesh_feishu_jobs_target_id_check CHECK ((length(target_id) <= 512))
);


--
-- Name: assistant_mesh_inquiries; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assistant_mesh_inquiries (
    id uuid NOT NULL,
    caller_id uuid NOT NULL,
    owner_id uuid NOT NULL,
    request_id text NOT NULL,
    question_key text NOT NULL,
    question text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    escalated boolean DEFAULT false NOT NULL,
    answer text DEFAULT ''::text NOT NULL,
    citations jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    due_at timestamp with time zone NOT NULL,
    closed_at timestamp with time zone,
    purge_after timestamp with time zone,
    citation_versions jsonb DEFAULT '[]'::jsonb NOT NULL,
    reuse_feedback jsonb,
    shared_experience_card boolean DEFAULT false NOT NULL,
    CONSTRAINT assistant_mesh_inquiries_citations_check CHECK ((jsonb_typeof(citations) = 'array'::text)),
    CONSTRAINT assistant_mesh_inquiries_question_key_check CHECK ((length(btrim(question_key)) > 0)),
    CONSTRAINT assistant_mesh_inquiries_request_id_check CHECK ((length(btrim(request_id)) > 0)),
    CONSTRAINT assistant_mesh_inquiries_reuse_feedback_object CHECK (((reuse_feedback IS NULL) OR (jsonb_typeof(reuse_feedback) = 'object'::text))),
    CONSTRAINT assistant_mesh_inquiries_status_check CHECK ((status = ANY (ARRAY['answered'::text, 'processing'::text, 'pending'::text, 'replied'::text, 'expired'::text, 'invalidated'::text])))
);


--
-- Name: assistant_mesh_inquiry_aliases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assistant_mesh_inquiry_aliases (
    caller_id uuid NOT NULL,
    request_id text NOT NULL,
    inquiry_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT assistant_mesh_inquiry_aliases_request_id_check CHECK ((length(btrim(request_id)) > 0))
);


--
-- Name: assistant_mesh_managed_devices; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assistant_mesh_managed_devices (
    owner_id uuid NOT NULL,
    device_id text NOT NULL,
    session_id text NOT NULL,
    proof_hash text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT assistant_mesh_managed_devices_device_id_check CHECK (((length(btrim(device_id)) > 0) AND (length(device_id) <= 200))),
    CONSTRAINT assistant_mesh_managed_devices_proof_hash_check CHECK ((proof_hash ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT assistant_mesh_managed_devices_session_id_check CHECK (((length(btrim(session_id)) > 0) AND (length(session_id) <= 512)))
);


--
-- Name: assistant_mesh_profiles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assistant_mesh_profiles (
    owner_id uuid NOT NULL,
    open boolean DEFAULT false NOT NULL,
    away boolean DEFAULT false NOT NULL,
    intro text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: assistant_mesh_retired_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.assistant_mesh_retired_versions (
    asset_id uuid NOT NULL,
    version integer NOT NULL,
    snapshot jsonb NOT NULL,
    retired_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT assistant_mesh_retired_versions_snapshot_check CHECK ((jsonb_typeof(snapshot) = 'object'::text)),
    CONSTRAINT assistant_mesh_retired_versions_version_check CHECK ((version > 0))
);


--
-- Name: audit_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.audit_logs (
    id text NOT NULL,
    actor_id text NOT NULL,
    actor_name text,
    roles json DEFAULT '[]'::json NOT NULL,
    teams json DEFAULT '[]'::json NOT NULL,
    cluster_id text,
    namespace text,
    resource_kind text,
    resource_name text,
    action text NOT NULL,
    result text NOT NULL,
    summary text NOT NULL,
    request_path text,
    request_method text,
    request_id text,
    source_ip text,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: auth_ephemeral_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.auth_ephemeral_tokens (
    token text NOT NULL,
    kind text NOT NULL,
    payload json DEFAULT '{}'::json NOT NULL,
    expires_at timestamp without time zone NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: build_records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.build_records (
    id text NOT NULL,
    project_id text,
    source_system text,
    status text NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    started_at timestamp without time zone,
    finished_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: build_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.build_templates (
    id text NOT NULL,
    template_key text NOT NULL,
    name text NOT NULL,
    description text,
    builder_kind text DEFAULT 'custom'::text NOT NULL,
    dockerfile_template text,
    build_commands jsonb DEFAULT '[]'::jsonb NOT NULL,
    variable_schema jsonb DEFAULT '{}'::jsonb NOT NULL,
    default_variables jsonb DEFAULT '{}'::jsonb NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    published_version bigint DEFAULT 0 NOT NULL,
    publication_state text DEFAULT 'draft'::text NOT NULL,
    content_digest text DEFAULT ''::text NOT NULL,
    migration_policy jsonb,
    CONSTRAINT build_templates_publication_state_check CHECK ((publication_state = ANY (ARRAY['draft'::text, 'published'::text, 'deprecated'::text]))),
    CONSTRAINT build_templates_published_version_check CHECK ((published_version >= 0)),
    CONSTRAINT build_templates_revision_check CHECK ((revision > 0))
);


--
-- Name: catalog_template_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.catalog_template_versions (
    kind text NOT NULL,
    template_id text NOT NULL,
    version bigint NOT NULL,
    snapshot jsonb NOT NULL,
    content_digest text NOT NULL,
    published_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT catalog_template_versions_content_digest_check CHECK ((content_digest ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT catalog_template_versions_kind_check CHECK ((kind = ANY (ARRAY['build'::text, 'workflow'::text, 'deployment'::text]))),
    CONSTRAINT catalog_template_versions_version_check CHECK ((version > 0))
);


--
-- Name: cli_auth_budgets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.cli_auth_budgets (
    bucket text NOT NULL,
    count integer NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT cli_auth_budgets_count_check CHECK ((count >= 0))
);


--
-- Name: cli_device_authorizations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.cli_device_authorizations (
    id text NOT NULL,
    device_hash text NOT NULL,
    handle_hash text NOT NULL,
    source_hash text NOT NULL,
    state text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    receipt_expires_at timestamp with time zone,
    payload jsonb NOT NULL
);


--
-- Name: cli_refresh_credentials; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.cli_refresh_credentials (
    hash text NOT NULL,
    session_id text NOT NULL,
    generation integer DEFAULT 1 NOT NULL,
    replacement_hash text DEFAULT ''::text NOT NULL,
    issued_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    consumed_at timestamp with time zone,
    request_hash text DEFAULT ''::text NOT NULL,
    receipt text DEFAULT ''::text NOT NULL,
    receipt_expires_at timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT cli_refresh_credentials_generation_check CHECK ((generation > 0))
);


--
-- Name: cluster_credentials_meta; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.cluster_credentials_meta (
    id text NOT NULL,
    cluster_id text NOT NULL,
    credential_type text NOT NULL,
    source_type text NOT NULL,
    source_ref text,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: clusters; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.clusters (
    id text NOT NULL,
    name text NOT NULL,
    region text,
    environment text,
    labels json DEFAULT '{}'::json NOT NULL,
    connection_mode text DEFAULT 'direct_kubeconfig'::text NOT NULL,
    capabilities json DEFAULT '[]'::json NOT NULL,
    health_snapshot json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    version text
);


--
-- Name: companion_artifacts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.companion_artifacts (
    plugin_id text NOT NULL,
    version text NOT NULL,
    sha256 text NOT NULL,
    size_bytes bigint NOT NULL,
    checksum_status text NOT NULL,
    signature_status text NOT NULL,
    provenance_status text NOT NULL,
    storage_digest text NOT NULL,
    assets jsonb DEFAULT '[]'::jsonb NOT NULL,
    pack_manifest jsonb DEFAULT '{}'::jsonb NOT NULL,
    active boolean DEFAULT false NOT NULL,
    installed_at timestamp without time zone NOT NULL,
    retired_at timestamp without time zone,
    CONSTRAINT companion_artifacts_size_positive CHECK ((size_bytes > 0))
);


--
-- Name: companion_idempotency_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.companion_idempotency_receipts (
    owner_id text NOT NULL,
    idempotency_key text NOT NULL,
    operation_kind text NOT NULL,
    input_hash text NOT NULL,
    response jsonb NOT NULL,
    created_at timestamp without time zone NOT NULL
);


--
-- Name: companion_interaction_states; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.companion_interaction_states (
    owner_id text NOT NULL,
    plugin_id text NOT NULL,
    interaction_id text NOT NULL,
    last_interaction_at timestamp without time zone NOT NULL
);


--
-- Name: companion_profiles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.companion_profiles (
    owner_id text NOT NULL,
    id text NOT NULL,
    active_plugin_id text NOT NULL,
    active_version text NOT NULL,
    level integer DEFAULT 1 NOT NULL,
    xp integer DEFAULT 0 NOT NULL,
    affinity integer DEFAULT 0 NOT NULL,
    unlocked_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    last_interaction_at timestamp without time zone,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    CONSTRAINT companion_profiles_affinity_nonnegative CHECK ((affinity >= 0)),
    CONSTRAINT companion_profiles_level_range CHECK (((level >= 1) AND (level <= 100))),
    CONSTRAINT companion_profiles_revision_positive CHECK ((revision > 0)),
    CONSTRAINT companion_profiles_xp_nonnegative CHECK ((xp >= 0))
);


--
-- Name: content_transfer_audit; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.content_transfer_audit (
    id bigint NOT NULL,
    actor_id text NOT NULL,
    destination_id text NOT NULL,
    record_id text DEFAULT ''::text NOT NULL,
    action text NOT NULL,
    metadata jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL
);


--
-- Name: content_transfer_audit_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.content_transfer_audit_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: content_transfer_audit_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.content_transfer_audit_id_seq OWNED BY public.content_transfer_audit.id;


--
-- Name: content_transfer_destinations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.content_transfer_destinations (
    id text NOT NULL,
    owner_id text NOT NULL,
    revision bigint NOT NULL,
    draft jsonb NOT NULL,
    published jsonb,
    published_version bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT content_transfer_destinations_check CHECK ((((published IS NULL) AND (published_version = 0)) OR ((published IS NOT NULL) AND (published_version > 0) AND (published_version <= revision)))),
    CONSTRAINT content_transfer_destinations_revision_check CHECK ((revision > 0))
);


--
-- Name: content_transfer_records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.content_transfer_records (
    id text NOT NULL,
    actor_id text NOT NULL,
    destination_id text NOT NULL,
    source_id text DEFAULT ''::text NOT NULL,
    action text NOT NULL,
    state text NOT NULL,
    revision bigint NOT NULL,
    metadata jsonb NOT NULL,
    private_metadata jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT content_transfer_records_action_check CHECK ((action = ANY (ARRAY['upload'::text, 'paste'::text, 'copy'::text, 'download'::text, 'delete'::text]))),
    CONSTRAINT content_transfer_records_revision_check CHECK ((revision > 0)),
    CONSTRAINT content_transfer_records_state_check CHECK ((state = ANY (ARRAY['prepared'::text, 'sending'::text, 'blocked'::text, 'completed'::text, 'failed'::text, 'unknown'::text])))
);


--
-- Name: control_plane_backup_records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.control_plane_backup_records (
    id text NOT NULL,
    trigger_type text NOT NULL,
    status text NOT NULL,
    object_key text DEFAULT ''::text NOT NULL,
    size_bytes bigint DEFAULT 0 NOT NULL,
    sha256_digest text DEFAULT ''::text NOT NULL,
    encryption_algorithm text DEFAULT 'aes-256-gcm'::text NOT NULL,
    key_fingerprint text DEFAULT ''::text NOT NULL,
    schema_migration_version integer DEFAULT 0 NOT NULL,
    table_counts_json jsonb DEFAULT '[]'::jsonb NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    error_message text DEFAULT ''::text NOT NULL,
    created_by text DEFAULT ''::text NOT NULL,
    started_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    restored_at timestamp with time zone,
    CONSTRAINT control_plane_backup_records_schema_migration_version_check CHECK ((schema_migration_version >= 0)),
    CONSTRAINT control_plane_backup_records_size_bytes_check CHECK ((size_bytes >= 0)),
    CONSTRAINT control_plane_backup_records_status_check CHECK ((status = ANY (ARRAY['running'::text, 'succeeded'::text, 'failed'::text, 'restored'::text]))),
    CONSTRAINT control_plane_backup_records_trigger_type_check CHECK ((trigger_type = ANY (ARRAY['manual'::text, 'scheduled'::text, 'pre_restore'::text])))
);


--
-- Name: control_plane_backup_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.control_plane_backup_settings (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    schedule_enabled boolean DEFAULT false NOT NULL,
    interval_hours integer DEFAULT 24 NOT NULL,
    retention_count integer DEFAULT 7 NOT NULL,
    endpoint text DEFAULT ''::text NOT NULL,
    bucket text DEFAULT ''::text NOT NULL,
    prefix text DEFAULT ''::text NOT NULL,
    region text DEFAULT ''::text NOT NULL,
    force_path_style boolean DEFAULT false NOT NULL,
    access_key_preview text DEFAULT ''::text NOT NULL,
    encrypted_credentials_blob text DEFAULT ''::text NOT NULL,
    encrypted_passphrase_blob text DEFAULT ''::text NOT NULL,
    key_fingerprint text DEFAULT ''::text NOT NULL,
    last_scheduled_run_at timestamp with time zone,
    next_scheduled_run_at timestamp with time zone,
    last_error text DEFAULT ''::text NOT NULL,
    updated_by text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT control_plane_backup_settings_interval_hours_check CHECK ((interval_hours > 0)),
    CONSTRAINT control_plane_backup_settings_retention_count_check CHECK ((retention_count > 0)),
    CONSTRAINT control_plane_backup_settings_tenant_id_check CHECK ((tenant_id = 'default'::text))
);


--
-- Name: delivery_batches; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_batches (
    id text NOT NULL,
    root_run_id text NOT NULL,
    created_by text NOT NULL,
    idempotency_key text NOT NULL,
    request_digest text NOT NULL,
    snapshot jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT delivery_batches_request_digest_check CHECK ((request_digest ~ '^sha256:[a-f0-9]{64}$'::text))
);


--
-- Name: delivery_blueprints; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_blueprints (
    id text NOT NULL,
    blueprint_key text NOT NULL,
    name text NOT NULL,
    description text,
    application_draft jsonb DEFAULT '{}'::jsonb NOT NULL,
    build_sources jsonb DEFAULT '[]'::jsonb NOT NULL,
    environment_bindings jsonb DEFAULT '[]'::jsonb NOT NULL,
    file_templates jsonb DEFAULT '[]'::jsonb NOT NULL,
    execution_hints jsonb DEFAULT '{}'::jsonb NOT NULL,
    post_create_actions jsonb DEFAULT '[]'::jsonb NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    services jsonb DEFAULT '[]'::jsonb NOT NULL
);


--
-- Name: delivery_document_imports; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_document_imports (
    id text NOT NULL,
    actor_id text NOT NULL,
    candidate_digest text NOT NULL,
    candidates jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    idempotency_key text,
    result jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    applied_at timestamp with time zone,
    CONSTRAINT delivery_document_imports_candidate_digest_check CHECK ((candidate_digest ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT delivery_document_imports_candidates_check CHECK ((jsonb_typeof(candidates) = 'array'::text)),
    CONSTRAINT delivery_document_imports_check CHECK ((((result IS NULL) AND (applied_at IS NULL) AND (idempotency_key IS NULL)) OR ((result IS NOT NULL) AND (applied_at IS NOT NULL) AND ((length(idempotency_key) >= 8) AND (length(idempotency_key) <= 128)))))
);


--
-- Name: delivery_document_provenance; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_document_provenance (
    kind text NOT NULL,
    object_id text NOT NULL,
    version bigint NOT NULL,
    provenance jsonb NOT NULL,
    CONSTRAINT delivery_document_provenance_kind_check CHECK ((kind = ANY (ARRAY['BuildTemplate'::text, 'DeploymentTemplate'::text, 'WorkflowTemplate'::text, 'Workflow'::text]))),
    CONSTRAINT delivery_document_provenance_version_check CHECK ((version > 0))
);


--
-- Name: delivery_drafts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_drafts (
    id text NOT NULL,
    source text DEFAULT 'manual'::text NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    application_draft jsonb DEFAULT '{}'::jsonb NOT NULL,
    services jsonb DEFAULT '[]'::jsonb NOT NULL,
    build_sources jsonb DEFAULT '[]'::jsonb NOT NULL,
    environment_bindings jsonb DEFAULT '[]'::jsonb NOT NULL,
    file_templates jsonb DEFAULT '[]'::jsonb NOT NULL,
    execution_hints jsonb DEFAULT '{}'::jsonb NOT NULL,
    post_create_actions jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_by text,
    confirmed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    creation_key text,
    creation_digest text,
    creation_receipt jsonb,
    confirmation_receipt jsonb
);


--
-- Name: delivery_environments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_environments (
    id text NOT NULL,
    environment_key text NOT NULL,
    name text NOT NULL,
    tier text,
    stage_level integer DEFAULT 0 NOT NULL,
    sort_order integer DEFAULT 0 NOT NULL,
    is_production boolean DEFAULT false NOT NULL,
    requires_approval boolean DEFAULT false NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: delivery_plan_service_reference_impacts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_plan_service_reference_impacts (
    plan_id text NOT NULL,
    snapshot jsonb NOT NULL,
    CONSTRAINT delivery_plan_service_reference_impacts_check CHECK (COALESCE(((jsonb_typeof(snapshot) = 'object'::text) AND ((snapshot ->> 'version'::text) = ANY (ARRAY['1'::text, '2'::text])) AND ((snapshot ->> 'planId'::text) = plan_id) AND (jsonb_typeof((snapshot -> 'consumers'::text)) = 'array'::text) AND (jsonb_typeof((snapshot -> 'sourceRevisions'::text)) = 'object'::text) AND ((snapshot ->> 'revision'::text) ~ '^[0-9a-f]{64}$'::text) AND ((snapshot ->> 'databaseRevision'::text) ~ '^[0-9a-f]{64}$'::text) AND (length((snapshot ->> 'applicationId'::text)) > 0) AND (length((snapshot ->> 'sourceBindingId'::text)) > 0)), false))
);


--
-- Name: delivery_plans; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_plans (
    id text NOT NULL,
    source text DEFAULT 'manual'::text NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    application_id text NOT NULL,
    application_name text,
    application_environment_id text NOT NULL,
    environment_key text,
    action text NOT NULL,
    target_id text,
    target_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    target_summary text,
    build_source_id text,
    release_bundle_id text,
    ref_type text,
    ref_name text,
    image_tag text,
    release_name text,
    container_name text,
    reason text,
    risk_level text,
    requires_approval boolean DEFAULT false NOT NULL,
    impact jsonb DEFAULT '{}'::jsonb NOT NULL,
    rollback_strategy text,
    variables jsonb DEFAULT '{}'::jsonb NOT NULL,
    build_args jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_by text,
    confirmed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    manifest_snapshots jsonb DEFAULT '[]'::jsonb NOT NULL,
    helm_snapshots jsonb DEFAULT '[]'::jsonb NOT NULL,
    helm_prepared_ciphertext text DEFAULT ''::text NOT NULL,
    docker_snapshots jsonb DEFAULT '[]'::jsonb NOT NULL,
    docker_prepared jsonb DEFAULT '{}'::jsonb NOT NULL,
    template_candidate_id text DEFAULT ''::text NOT NULL
);


--
-- Name: delivery_template_source_objects; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_template_source_objects (
    source_id text NOT NULL,
    kind text NOT NULL,
    object_id text NOT NULL,
    document_key text NOT NULL,
    association jsonb NOT NULL,
    imported_document jsonb NOT NULL,
    CONSTRAINT delivery_template_source_objects_kind_check CHECK ((kind = ANY (ARRAY['BuildTemplate'::text, 'DeploymentTemplate'::text, 'WorkflowTemplate'::text, 'Workflow'::text])))
);


--
-- Name: delivery_template_sources; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_template_sources (
    id text NOT NULL,
    generation bigint NOT NULL,
    definition jsonb NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT delivery_template_sources_generation_check CHECK ((generation > 0))
);


--
-- Name: delivery_template_sync_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_template_sync_runs (
    id text NOT NULL,
    source_id text NOT NULL,
    actor_id text NOT NULL,
    idempotency_key text NOT NULL,
    apply_key text,
    source_generation bigint NOT NULL,
    repository_id text NOT NULL,
    status text NOT NULL,
    definition jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT delivery_template_sync_runs_apply_key_check CHECK (((length(apply_key) >= 8) AND (length(apply_key) <= 128))),
    CONSTRAINT delivery_template_sync_runs_idempotency_key_check CHECK (((length(idempotency_key) >= 8) AND (length(idempotency_key) <= 128))),
    CONSTRAINT delivery_template_sync_runs_source_generation_check CHECK ((source_generation > 0)),
    CONSTRAINT delivery_template_sync_runs_status_check CHECK ((status = ANY (ARRAY['running'::text, 'ready'::text, 'invalid'::text, 'failed'::text, 'applied'::text, 'stale'::text])))
);


--
-- Name: delivery_trigger_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_trigger_events (
    id text NOT NULL,
    trigger_id text NOT NULL,
    trigger_revision integer NOT NULL,
    event_id text NOT NULL,
    payload_digest text NOT NULL,
    status text NOT NULL,
    definition jsonb NOT NULL,
    source_generation integer DEFAULT 0 NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    lease text DEFAULT ''::text NOT NULL,
    claimed_at timestamp with time zone,
    prepared_at timestamp with time zone,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT delivery_trigger_events_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'processing'::text, 'succeeded'::text, 'failed'::text, 'skipped'::text]))),
    CONSTRAINT delivery_trigger_events_trigger_revision_check CHECK ((trigger_revision > 0))
);


--
-- Name: delivery_triggers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_triggers (
    id text NOT NULL,
    revision integer NOT NULL,
    target_kind text NOT NULL,
    target_id text NOT NULL,
    trigger_type text NOT NULL,
    enabled boolean NOT NULL,
    definition jsonb NOT NULL,
    execution_token_id text NOT NULL,
    updated_by_token_id text DEFAULT ''::text NOT NULL,
    target_digest text NOT NULL,
    signing_secret_ciphertext text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT delivery_triggers_revision_check CHECK ((revision > 0)),
    CONSTRAINT delivery_triggers_target_kind_check CHECK ((target_kind = ANY (ARRAY['template_source'::text, 'workflow'::text]))),
    CONSTRAINT delivery_triggers_trigger_type_check CHECK ((trigger_type = ANY (ARRAY['webhook'::text, 'schedule'::text, 'poll'::text])))
);


--
-- Name: delivery_workflows; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.delivery_workflows (
    id text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    definition jsonb NOT NULL,
    created_by text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    creation_key text,
    creation_digest text,
    creation_receipt jsonb,
    CONSTRAINT delivery_workflows_version_check CHECK ((version > 0))
);


--
-- Name: deploy_records; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deploy_records (
    id text NOT NULL,
    project_id text,
    cluster_id text,
    namespace text,
    release_name text,
    status text NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    deployed_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: deployment_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.deployment_templates (
    id text NOT NULL,
    template_key text NOT NULL,
    name text NOT NULL,
    spec jsonb NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    published_version bigint DEFAULT 0 NOT NULL,
    publication_state text DEFAULT 'draft'::text NOT NULL,
    content_digest text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT deployment_templates_publication_state_check CHECK ((publication_state = ANY (ARRAY['draft'::text, 'published'::text, 'deprecated'::text]))),
    CONSTRAINT deployment_templates_published_version_check CHECK ((published_version >= 0)),
    CONSTRAINT deployment_templates_revision_check CHECK ((revision > 0))
);


--
-- Name: directory_conflicts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_conflicts (
    id text NOT NULL,
    connection_id text NOT NULL,
    object_type text NOT NULL,
    external_id text DEFAULT ''::text NOT NULL,
    reason text NOT NULL,
    status text DEFAULT 'open'::text NOT NULL,
    resolution text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    resolved_by text DEFAULT ''::text NOT NULL,
    resolved_at timestamp with time zone
);


--
-- Name: directory_connection_credentials; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_connection_credentials (
    connection_id text NOT NULL,
    username_encrypted text DEFAULT ''::text NOT NULL,
    password_encrypted text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: directory_connections; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_connections (
    id text NOT NULL,
    name text NOT NULL,
    provider_type text NOT NULL,
    login_provider_id text,
    credential_ref text,
    enabled boolean DEFAULT true NOT NULL,
    capabilities jsonb DEFAULT '{}'::jsonb NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    last_validated_at timestamp with time zone,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_by text DEFAULT ''::text NOT NULL,
    updated_by text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    webhook_verified_at timestamp with time zone,
    last_event_at timestamp with time zone,
    last_incremental_at timestamp with time zone,
    last_full_reconcile_at timestamp with time zone,
    reconcile_required boolean DEFAULT false NOT NULL,
    reconcile_reason text DEFAULT ''::text NOT NULL
);


--
-- Name: directory_event_inbox; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_event_inbox (
    id text NOT NULL,
    connection_id text NOT NULL,
    provider_event_id text NOT NULL,
    event_type text NOT NULL,
    occurred_at timestamp with time zone NOT NULL,
    received_at timestamp with time zone NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    error_summary text DEFAULT ''::text NOT NULL,
    processed_at timestamp with time zone,
    claimed_at timestamp with time zone,
    next_attempt_at timestamp with time zone,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL
);


--
-- Name: directory_memberships; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_memberships (
    connection_id text NOT NULL,
    external_person_id text NOT NULL,
    external_organization_id text NOT NULL,
    local_user_id text,
    local_team_id text,
    status text DEFAULT 'active'::text NOT NULL,
    last_seen_at timestamp with time zone NOT NULL
);


--
-- Name: directory_organizations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_organizations (
    id text NOT NULL,
    connection_id text NOT NULL,
    external_id text NOT NULL,
    external_parent_id text,
    local_team_id text,
    name text NOT NULL,
    path text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    source_version text DEFAULT ''::text NOT NULL,
    raw_hash text DEFAULT ''::text NOT NULL,
    first_seen_at timestamp with time zone NOT NULL,
    last_seen_at timestamp with time zone NOT NULL,
    archived_at timestamp with time zone
);


--
-- Name: directory_people; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_people (
    id text NOT NULL,
    connection_id text NOT NULL,
    external_id text NOT NULL,
    provider_subject text DEFAULT ''::text NOT NULL,
    local_user_id text,
    username text DEFAULT ''::text NOT NULL,
    display_name text DEFAULT ''::text NOT NULL,
    email text DEFAULT ''::text NOT NULL,
    email_verified boolean DEFAULT false NOT NULL,
    phone text DEFAULT ''::text NOT NULL,
    avatar_url text DEFAULT ''::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    source_version text DEFAULT ''::text NOT NULL,
    raw_hash text DEFAULT ''::text NOT NULL,
    first_seen_at timestamp with time zone NOT NULL,
    last_seen_at timestamp with time zone NOT NULL,
    archived_at timestamp with time zone,
    departed_at timestamp with time zone
);


--
-- Name: directory_scim_memberships; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_scim_memberships (
    connection_id text NOT NULL,
    external_person_id text NOT NULL,
    external_organization_id text NOT NULL
);


--
-- Name: directory_scim_organizations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_scim_organizations (
    connection_id text NOT NULL,
    external_id text NOT NULL,
    name text NOT NULL,
    external_parent_id text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: directory_scim_people; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_scim_people (
    connection_id text NOT NULL,
    external_id text NOT NULL,
    username text NOT NULL,
    display_name text DEFAULT ''::text NOT NULL,
    email text DEFAULT ''::text NOT NULL,
    phone text DEFAULT ''::text NOT NULL,
    active boolean DEFAULT true NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: directory_scim_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_scim_tokens (
    connection_id text NOT NULL,
    token_hash text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    rotated_at timestamp with time zone,
    scopes jsonb DEFAULT '["scim.read", "scim.write"]'::jsonb NOT NULL
);


--
-- Name: directory_sync_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_sync_policies (
    connection_id text NOT NULL,
    sync_organizations boolean DEFAULT true NOT NULL,
    sync_people boolean DEFAULT false NOT NULL,
    mode text DEFAULT 'scheduled'::text NOT NULL,
    schedule text DEFAULT ''::text NOT NULL,
    full_reconcile_schedule text DEFAULT ''::text NOT NULL,
    provision_mode text DEFAULT 'review_before_link'::text NOT NULL,
    trusted_email_domains jsonb DEFAULT '[]'::jsonb NOT NULL,
    verified_email_auto_link boolean DEFAULT false NOT NULL,
    user_disable_policy text DEFAULT 'managed_only'::text NOT NULL,
    missing_object_policy text DEFAULT 'archive'::text NOT NULL,
    field_mappings jsonb DEFAULT '{}'::jsonb NOT NULL,
    updated_by text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT directory_sync_policies_sync_organizations_check CHECK (sync_organizations)
);


--
-- Name: directory_sync_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_sync_runs (
    id text NOT NULL,
    connection_id text NOT NULL,
    trigger text NOT NULL,
    mode text NOT NULL,
    include_people boolean DEFAULT false NOT NULL,
    status text NOT NULL,
    cursor_before text DEFAULT ''::text NOT NULL,
    cursor_after text DEFAULT ''::text NOT NULL,
    idempotency_key text,
    stats jsonb DEFAULT '{}'::jsonb NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    error_summary text DEFAULT ''::text NOT NULL,
    requested_by text DEFAULT ''::text NOT NULL,
    started_at timestamp with time zone,
    heartbeat_at timestamp with time zone,
    finished_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    request_credential_id text DEFAULT ''::text NOT NULL,
    cancel_requested boolean DEFAULT false NOT NULL,
    creator_stopped_at timestamp with time zone
);


--
-- Name: directory_webhook_credentials; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.directory_webhook_credentials (
    connection_id text NOT NULL,
    verification_token_encrypted text NOT NULL,
    encrypt_key_encrypted text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: docker_configuration_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_configuration_requests (
    id text NOT NULL,
    actor_id text NOT NULL,
    request_key text NOT NULL,
    input_digest text NOT NULL,
    resource_kind text NOT NULL,
    resource_id text NOT NULL,
    action text NOT NULL,
    receipt jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT docker_configuration_requests_action_check CHECK ((action = ANY (ARRAY['register'::text, 'update'::text, 'delete'::text]))),
    CONSTRAINT docker_configuration_requests_check CHECK ((((receipt ->> 'id'::text) = id) AND ((receipt ->> 'requestKey'::text) = request_key))),
    CONSTRAINT docker_configuration_requests_check1 CHECK ((((receipt ->> 'status'::text) = 'committed'::text) AND ((receipt ->> 'action'::text) = action))),
    CONSTRAINT docker_configuration_requests_check2 CHECK (((((receipt -> 'resource'::text) ->> 'id'::text) = resource_id) AND (((receipt -> 'resource'::text) ->> 'resourceKind'::text) = resource_kind))),
    CONSTRAINT docker_configuration_requests_input_digest_check CHECK ((input_digest ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT docker_configuration_requests_receipt_check CHECK ((jsonb_typeof(receipt) = 'object'::text)),
    CONSTRAINT docker_configuration_requests_request_key_check CHECK ((request_key ~ '^[A-Za-z0-9._:-]{8,128}$'::text)),
    CONSTRAINT docker_configuration_requests_resource_kind_check CHECK ((resource_kind = ANY (ARRAY['docker.host'::text, 'docker.project'::text])))
);


--
-- Name: docker_host_agent_installations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_host_agent_installations (
    operation_id text NOT NULL,
    host_id text NOT NULL,
    download_token_hash text NOT NULL,
    download_expires_at timestamp with time zone NOT NULL,
    downloaded_at timestamp with time zone,
    enrollment_token_hash text,
    enrollment_expires_at timestamp with time zone,
    enrolled_at timestamp with time zone,
    agent_id text,
    agent_token_ciphertext text,
    runtime_token_hash text,
    revoked_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: docker_hosts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_hosts (
    id text NOT NULL,
    name text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    endpoint text,
    agent_id text,
    agent_version text,
    docker_version text,
    compose_version text,
    environment text,
    owner text,
    team text,
    virtualization_connection_id text,
    vm_id text,
    vm_name text,
    ip_address text,
    cpu_core_count integer DEFAULT 0 NOT NULL,
    memory_bytes bigint DEFAULT 0 NOT NULL,
    disk_bytes bigint DEFAULT 0 NOT NULL,
    available_port_start integer DEFAULT 20000 NOT NULL,
    available_port_end integer DEFAULT 39999 NOT NULL,
    labels jsonb DEFAULT '{}'::jsonb NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    last_heartbeat_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    architecture text,
    resource_uid uuid DEFAULT gen_random_uuid() NOT NULL,
    configuration_revision uuid DEFAULT gen_random_uuid() NOT NULL
);


--
-- Name: docker_native_terminals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_native_terminals (
    id uuid NOT NULL,
    actor_id text NOT NULL,
    credential_hash character(64) NOT NULL,
    ticket_hash text NOT NULL,
    status text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    ticket_expires_at timestamp with time zone NOT NULL,
    deadline_at timestamp with time zone NOT NULL,
    closed_at timestamp with time zone,
    encrypted_payload text NOT NULL,
    CONSTRAINT docker_native_terminals_credential_hash_check CHECK ((credential_hash ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT docker_native_terminals_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'active'::text, 'closing'::text, 'closed'::text, 'expired'::text]))),
    CONSTRAINT docker_native_terminals_ticket_hash_check CHECK (((ticket_hash = ''::text) OR (ticket_hash ~ '^[a-f0-9]{64}$'::text)))
);


--
-- Name: docker_operation_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_operation_logs (
    id text NOT NULL,
    operation_id text NOT NULL,
    log_level text NOT NULL,
    message text NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: docker_operations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_operations (
    id text NOT NULL,
    host_id text,
    project_id text,
    service_id text,
    operation_kind text NOT NULL,
    status text DEFAULT 'queued'::text NOT NULL,
    requested_by text,
    claimed_by_worker_id text,
    callback_token text,
    attempt_count integer DEFAULT 0 NOT NULL,
    max_retries integer DEFAULT 1 NOT NULL,
    timeout_seconds integer DEFAULT 1800 NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    result jsonb DEFAULT '{}'::jsonb NOT NULL,
    started_at timestamp with time zone,
    last_heartbeat_at timestamp with time zone,
    finished_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: docker_port_mappings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_port_mappings (
    id text NOT NULL,
    host_id text NOT NULL,
    project_id text,
    service_id text,
    name text NOT NULL,
    host_ip text,
    host_port integer NOT NULL,
    container_port integer NOT NULL,
    protocol text DEFAULT 'tcp'::text NOT NULL,
    exposure_scope text DEFAULT 'internal'::text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    domain_name text,
    domain_scheme text,
    domain_tls_enabled boolean DEFAULT false NOT NULL,
    access_url text,
    owner text,
    expires_at timestamp with time zone,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: docker_project_creations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_project_creations (
    id uuid NOT NULL,
    request_digest text NOT NULL,
    receipt jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: TABLE docker_project_creations; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.docker_project_creations IS 'Immutable configuration-only creation receipts, retained after project deletion to prevent replay from recreating work.';


--
-- Name: docker_projects; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_projects (
    id text NOT NULL,
    host_id text NOT NULL,
    name text NOT NULL,
    slug text NOT NULL,
    description text,
    environment text,
    owner text,
    team text,
    source_kind text,
    source_ref text,
    compose_content text,
    env_content text,
    status text DEFAULT 'draft'::text NOT NULL,
    desired_state text,
    template_id text,
    ttl_seconds integer DEFAULT 0 NOT NULL,
    expires_at timestamp with time zone,
    last_deployed_at timestamp with time zone,
    labels jsonb DEFAULT '{}'::jsonb NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    resource_uid uuid DEFAULT gen_random_uuid() NOT NULL,
    configuration_revision uuid DEFAULT gen_random_uuid() NOT NULL,
    runtime_identity_version integer DEFAULT 0 NOT NULL,
    CONSTRAINT docker_projects_runtime_identity_version_check CHECK ((runtime_identity_version = ANY (ARRAY[0, 1])))
);


--
-- Name: docker_services; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_services (
    id text NOT NULL,
    project_id text NOT NULL,
    host_id text NOT NULL,
    name text NOT NULL,
    image text,
    status text DEFAULT 'unknown'::text NOT NULL,
    container_id text,
    restart_count integer DEFAULT 0 NOT NULL,
    cpu_percent double precision DEFAULT 0 NOT NULL,
    memory_bytes bigint DEFAULT 0 NOT NULL,
    network_rx_bytes bigint DEFAULT 0 NOT NULL,
    network_tx_bytes bigint DEFAULT 0 NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    last_seen_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: docker_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_templates (
    id text NOT NULL,
    name text NOT NULL,
    description text,
    template_kind text DEFAULT 'compose'::text NOT NULL,
    compose_content text,
    env_content text,
    variables jsonb DEFAULT '{}'::jsonb NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: docker_volume_dlp_appeals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_volume_dlp_appeals (
    event_id text NOT NULL,
    project_id text NOT NULL,
    actor_id text NOT NULL,
    reason_code text NOT NULL,
    status text NOT NULL,
    revision bigint NOT NULL,
    reviewer_id text,
    review_reason text,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT docker_volume_dlp_appeals_check CHECK (((reviewer_id IS NULL) OR (reviewer_id <> actor_id))),
    CONSTRAINT docker_volume_dlp_appeals_reason_code_check CHECK ((reason_code = ANY (ARRAY['false_positive'::text, 'business_need'::text]))),
    CONSTRAINT docker_volume_dlp_appeals_revision_check CHECK ((revision > 0)),
    CONSTRAINT docker_volume_dlp_appeals_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'approved'::text, 'rejected'::text])))
);


--
-- Name: docker_volume_dlp_authorizations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_volume_dlp_authorizations (
    event_id text NOT NULL,
    actor_id text NOT NULL,
    project_id text NOT NULL,
    policy_version bigint NOT NULL,
    token_hash text NOT NULL,
    kind text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    CONSTRAINT docker_volume_dlp_authorizations_kind_check CHECK ((kind = ANY (ARRAY['acknowledge'::text, 'approved_appeal'::text]))),
    CONSTRAINT docker_volume_dlp_authorizations_token_hash_check CHECK ((token_hash ~ '^[a-f0-9]{64}$'::text))
);


--
-- Name: docker_volume_dlp_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_volume_dlp_bindings (
    event_id text NOT NULL,
    binding_key bytea NOT NULL,
    binding_tag bytea NOT NULL,
    project_updated_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT docker_volume_dlp_bindings_binding_key_check CHECK ((octet_length(binding_key) = 32)),
    CONSTRAINT docker_volume_dlp_bindings_binding_tag_check CHECK ((octet_length(binding_tag) = 32))
);


--
-- Name: docker_volume_dlp_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_volume_dlp_events (
    id text NOT NULL,
    project_id text NOT NULL,
    actor_id text NOT NULL,
    action text NOT NULL,
    metadata jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    CONSTRAINT docker_volume_dlp_events_action_check CHECK ((action = ANY (ARRAY['transfer'::text, 'policy_saved'::text, 'policy_published'::text, 'appeal_submitted'::text, 'appeal_reviewed'::text, 'warning_acknowledged'::text, 'appeal_authorization_issued'::text]))),
    CONSTRAINT docker_volume_dlp_events_metadata_check CHECK ((jsonb_typeof(metadata) = 'object'::text))
);


--
-- Name: docker_volume_dlp_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.docker_volume_dlp_policies (
    project_id text NOT NULL,
    revision bigint NOT NULL,
    draft jsonb NOT NULL,
    published jsonb,
    published_version bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT docker_volume_dlp_policies_check CHECK ((((published IS NULL) AND (published_version = 0)) OR ((published IS NOT NULL) AND (jsonb_typeof(published) = 'object'::text) AND (published_version > 0) AND (published_version <= revision)))),
    CONSTRAINT docker_volume_dlp_policies_draft_check CHECK ((jsonb_typeof(draft) = 'object'::text)),
    CONSTRAINT docker_volume_dlp_policies_published_version_check CHECK ((published_version >= 0)),
    CONSTRAINT docker_volume_dlp_policies_revision_check CHECK ((revision >= 1))
);


--
-- Name: endpoint_channel_challenges; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.endpoint_channel_challenges (
    credential_id text NOT NULL,
    device_id text NOT NULL,
    policy_version bigint NOT NULL,
    token_hash text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed boolean DEFAULT false NOT NULL,
    CONSTRAINT endpoint_channel_challenges_token_hash_check CHECK ((token_hash ~ '^[a-f0-9]{64}$'::text))
);


--
-- Name: endpoint_channel_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.endpoint_channel_events (
    id bigint NOT NULL,
    device_id text NOT NULL,
    actor_id text NOT NULL,
    action text NOT NULL,
    revision bigint NOT NULL,
    metadata jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL,
    CONSTRAINT endpoint_channel_events_action_check CHECK ((action = ANY (ARRAY['saved'::text, 'published'::text, 'reported'::text])))
);


--
-- Name: endpoint_channel_events_id_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.endpoint_channel_events_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: endpoint_channel_events_id_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.endpoint_channel_events_id_seq OWNED BY public.endpoint_channel_events.id;


--
-- Name: endpoint_channel_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.endpoint_channel_policies (
    device_id text NOT NULL,
    revision bigint NOT NULL,
    draft jsonb NOT NULL,
    published jsonb,
    published_version bigint DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT endpoint_channel_policies_check CHECK (((published_version >= 0) AND (published_version <= revision))),
    CONSTRAINT endpoint_channel_policies_check1 CHECK ((((published IS NULL) AND (published_version = 0)) OR ((published IS NOT NULL) AND (published_version > 0)))),
    CONSTRAINT endpoint_channel_policies_revision_check CHECK ((revision > 0))
);


--
-- Name: endpoint_channel_reports; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.endpoint_channel_reports (
    device_id text NOT NULL,
    credential_id text NOT NULL,
    policy_version bigint NOT NULL,
    observation jsonb NOT NULL,
    received_at timestamp with time zone NOT NULL
);


--
-- Name: endpoint_channel_runtime_owners; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.endpoint_channel_runtime_owners (
    device_id text NOT NULL,
    runtime_id text NOT NULL
);


--
-- Name: environment_service_reference_candidates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.environment_service_reference_candidates (
    id text NOT NULL,
    application_id text NOT NULL,
    consumer_binding_id text NOT NULL,
    service_id text NOT NULL,
    revision bigint NOT NULL,
    preview jsonb NOT NULL,
    source_identity_revision text NOT NULL,
    context_revision text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT environment_service_reference_ca_source_identity_revision_check CHECK ((source_identity_revision ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT environment_service_reference_candidates_check CHECK ((NOT ((preview ->> 'applicationId'::text) IS DISTINCT FROM application_id))),
    CONSTRAINT environment_service_reference_candidates_check1 CHECK ((NOT ((preview ->> 'serviceId'::text) IS DISTINCT FROM service_id))),
    CONSTRAINT environment_service_reference_candidates_check2 CHECK ((NOT (((preview -> 'consumer'::text) ->> 'applicationEnvironmentId'::text) IS DISTINCT FROM consumer_binding_id))),
    CONSTRAINT environment_service_reference_candidates_context_revision_check CHECK ((context_revision ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT environment_service_reference_candidates_preview_check CHECK ((jsonb_typeof(preview) = 'object'::text)),
    CONSTRAINT environment_service_reference_candidates_revision_check CHECK ((revision > 0))
);


--
-- Name: environment_service_reference_targets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.environment_service_reference_targets (
    reference_id text NOT NULL,
    target_id text NOT NULL
);


--
-- Name: environment_service_references; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.environment_service_references (
    id text NOT NULL,
    application_id text NOT NULL,
    consumer_binding_id text NOT NULL,
    service_id text NOT NULL,
    source_binding_id text NOT NULL,
    revision bigint NOT NULL,
    preview jsonb NOT NULL,
    source_identity_revision text NOT NULL,
    control_revision text NOT NULL,
    consumer_configuration_revision text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT environment_service_referenc_consumer_configuration_revis_check CHECK ((consumer_configuration_revision ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT environment_service_references_check CHECK ((consumer_binding_id <> source_binding_id)),
    CONSTRAINT environment_service_references_check1 CHECK ((NOT ((preview ->> 'applicationId'::text) IS DISTINCT FROM application_id))),
    CONSTRAINT environment_service_references_check2 CHECK ((NOT ((preview ->> 'serviceId'::text) IS DISTINCT FROM service_id))),
    CONSTRAINT environment_service_references_check3 CHECK ((NOT (((preview -> 'consumer'::text) ->> 'applicationEnvironmentId'::text) IS DISTINCT FROM consumer_binding_id))),
    CONSTRAINT environment_service_references_check4 CHECK ((NOT (((preview -> 'source'::text) ->> 'applicationEnvironmentId'::text) IS DISTINCT FROM source_binding_id))),
    CONSTRAINT environment_service_references_control_revision_check CHECK ((control_revision ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT environment_service_references_preview_check CHECK ((jsonb_typeof(preview) = 'object'::text)),
    CONSTRAINT environment_service_references_revision_check CHECK ((revision > 0)),
    CONSTRAINT environment_service_references_source_identity_revision_check CHECK ((source_identity_revision ~ '^[a-f0-9]{64}$'::text))
);


--
-- Name: event_stream; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.event_stream (
    id text NOT NULL,
    source text NOT NULL,
    category text NOT NULL,
    severity text NOT NULL,
    cluster_id text,
    namespace text,
    resource_ref json DEFAULT '{}'::json NOT NULL,
    summary text NOT NULL,
    payload json DEFAULT '{}'::json NOT NULL,
    correlation_id text,
    occurred_at timestamp without time zone DEFAULT now() NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: execution_artifacts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.execution_artifacts (
    id text NOT NULL,
    execution_task_id text,
    release_bundle_id text,
    workflow_run_id text,
    workflow_node_id text,
    application_id text NOT NULL,
    application_environment_id text,
    artifact_kind text NOT NULL,
    name text,
    ref text,
    digest text,
    path text,
    status text,
    size_bytes bigint DEFAULT 0 NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    retention_until timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: execution_callbacks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.execution_callbacks (
    id text NOT NULL,
    execution_task_id text NOT NULL,
    provider_kind text NOT NULL,
    status text NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: execution_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.execution_logs (
    id text NOT NULL,
    execution_task_id text NOT NULL,
    log_level text NOT NULL,
    message text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: execution_tasks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.execution_tasks (
    id text NOT NULL,
    release_bundle_id text,
    application_id text,
    application_environment_id text,
    task_kind text NOT NULL,
    provider_kind text NOT NULL,
    target_kind text DEFAULT 'k8s_workload'::text NOT NULL,
    status text NOT NULL,
    queue_key text,
    lock_key text,
    max_retries integer DEFAULT 0 NOT NULL,
    attempt_count integer DEFAULT 0 NOT NULL,
    timeout_seconds integer DEFAULT 300 NOT NULL,
    callback_token text,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    result jsonb DEFAULT '{}'::jsonb NOT NULL,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    last_heartbeat_at timestamp with time zone,
    claimed_by_agent_id text,
    runtime_endpoint text,
    runtime_cluster_id text,
    stop_transport text,
    last_runtime_seen_at timestamp with time zone,
    secret_refs json DEFAULT '[]'::json NOT NULL,
    secret_principal json DEFAULT '{}'::json NOT NULL,
    secret_target json DEFAULT '{}'::json NOT NULL,
    CONSTRAINT execution_tasks_vm_command_owner CHECK (((application_id IS NOT NULL) OR ((task_kind = 'vm_ssh_command'::text) AND (target_kind = 'vm'::text) AND (provider_kind ~~ 'vm_ssh.%'::text) AND (COALESCE((payload ->> 'vmId'::text), ''::text) <> ''::text) AND (COALESCE((payload ->> 'actorId'::text), ''::text) <> ''::text)) OR COALESCE(((task_kind = 'outpost_runtime_control'::text) AND (target_kind = 'outpost_slot'::text) AND (jsonb_typeof((payload #> '{outpostRuntime,slot,executorId}'::text[])) = 'string'::text) AND ((payload #>> '{outpostRuntime,slot,executorId}'::text[]) ~ '^[A-Za-z0-9_-]{1,64}$'::text) AND (provider_kind = ('outpost_runtime.'::text || (payload #>> '{outpostRuntime,slot,executorId}'::text[]))) AND (jsonb_typeof((payload #> '{outpostRuntime,outpostId}'::text[])) = 'string'::text) AND (btrim((payload #>> '{outpostRuntime,outpostId}'::text[])) <> ''::text) AND (jsonb_typeof((payload #> '{outpostRuntime,slot,id}'::text[])) = 'string'::text) AND (btrim((payload #>> '{outpostRuntime,slot,id}'::text[])) <> ''::text) AND (jsonb_typeof((payload #> '{outpostRuntime,slot,uid}'::text[])) = 'string'::text) AND (btrim((payload #>> '{outpostRuntime,slot,uid}'::text[])) <> ''::text) AND (jsonb_typeof((payload #> '{outpostRuntime,slot,outpostId}'::text[])) = 'string'::text) AND ((payload #>> '{outpostRuntime,slot,outpostId}'::text[]) = (payload #>> '{outpostRuntime,outpostId}'::text[]))), false) OR COALESCE(((task_kind = 'proxy_deployment_control'::text) AND (target_kind = 'proxy_slot'::text) AND (jsonb_typeof((payload #> '{proxyDeployment,slot,executorId}'::text[])) = 'string'::text) AND ((payload #>> '{proxyDeployment,slot,executorId}'::text[]) ~ '^[A-Za-z0-9_-]{1,64}$'::text) AND (provider_kind = ('proxy_deployment.'::text || (payload #>> '{proxyDeployment,slot,executorId}'::text[]))) AND (jsonb_typeof((payload #> '{proxyDeployment,proxyId}'::text[])) = 'string'::text) AND (btrim((payload #>> '{proxyDeployment,proxyId}'::text[])) <> ''::text) AND (jsonb_typeof((payload #> '{proxyDeployment,slot,id}'::text[])) = 'string'::text) AND (btrim((payload #>> '{proxyDeployment,slot,id}'::text[])) <> ''::text) AND (jsonb_typeof((payload #> '{proxyDeployment,slot,uid}'::text[])) = 'string'::text) AND (btrim((payload #>> '{proxyDeployment,slot,uid}'::text[])) <> ''::text) AND (jsonb_typeof((payload #> '{proxyDeployment,slot,proxyId}'::text[])) = 'string'::text) AND ((payload #>> '{proxyDeployment,slot,proxyId}'::text[]) = (payload #>> '{proxyDeployment,proxyId}'::text[]))), false) OR COALESCE(((task_kind = 'radius_deployment_control'::text) AND (target_kind = 'radius_slot'::text) AND (jsonb_typeof((payload #> '{radiusDeployment,slot,executorId}'::text[])) = 'string'::text) AND ((payload #>> '{radiusDeployment,slot,executorId}'::text[]) ~ '^[A-Za-z0-9_-]{1,64}$'::text) AND (provider_kind = ('radius_deployment.'::text || (payload #>> '{radiusDeployment,slot,executorId}'::text[]))) AND (jsonb_typeof((payload #> '{radiusDeployment,poolId}'::text[])) = 'string'::text) AND (btrim((payload #>> '{radiusDeployment,poolId}'::text[])) <> ''::text) AND (jsonb_typeof((payload #> '{radiusDeployment,slot,id}'::text[])) = 'string'::text) AND (btrim((payload #>> '{radiusDeployment,slot,id}'::text[])) <> ''::text) AND (jsonb_typeof((payload #> '{radiusDeployment,slot,uid}'::text[])) = 'string'::text) AND (btrim((payload #>> '{radiusDeployment,slot,uid}'::text[])) <> ''::text) AND (queue_key = (payload #>> '{radiusDeployment,slot,id}'::text[])) AND (lock_key = ('radius-slot/'::text || (payload #>> '{radiusDeployment,slot,id}'::text[])))), false)))
);


--
-- Name: gateway_token_rotations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.gateway_token_rotations (
    rotation_request_id uuid NOT NULL,
    actor_id text NOT NULL,
    owner_id text NOT NULL,
    token_kind text NOT NULL,
    previous_token_id text NOT NULL,
    replacement_token_id text NOT NULL,
    rotated_at timestamp with time zone NOT NULL,
    CONSTRAINT gateway_token_rotations_token_kind_check CHECK ((token_kind = ANY (ARRAY['personal_access_token'::text, 'service_account_token'::text])))
);


--
-- Name: healing_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.healing_policies (
    id text NOT NULL,
    name text NOT NULL,
    trigger_mode text NOT NULL,
    workflow_template_id text NOT NULL,
    approval_policy_ref text,
    cooldown_seconds integer DEFAULT 0 NOT NULL,
    concurrency_key text,
    safety_window_seconds integer DEFAULT 0 NOT NULL,
    definition json DEFAULT '{}'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: healing_request_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.healing_request_receipts (
    id uuid NOT NULL,
    actor_id text NOT NULL,
    credential_hash text NOT NULL,
    request_key uuid NOT NULL,
    event_id text NOT NULL,
    policy_id text NOT NULL,
    input_digest text NOT NULL,
    run_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT healing_request_receipts_credential_hash_check CHECK ((credential_hash ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT healing_request_receipts_input_digest_check CHECK ((input_digest ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT healing_request_receipts_request_key_check CHECK ((request_key <> '00000000-0000-0000-0000-000000000000'::uuid))
);


--
-- Name: healing_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.healing_runs (
    id text NOT NULL,
    policy_id text NOT NULL,
    event_id text,
    status text NOT NULL,
    approval_status text,
    approval_comment text,
    requested_by text,
    approved_by text,
    workflow_run_id text,
    result json DEFAULT '{}'::json NOT NULL,
    started_at timestamp without time zone,
    completed_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    execution_generation bigint DEFAULT 1 NOT NULL,
    submission_status text DEFAULT 'not_submitted'::text NOT NULL,
    intent_digest text DEFAULT ''::text NOT NULL,
    CONSTRAINT healing_runs_execution_generation_check CHECK ((execution_generation >= 1)),
    CONSTRAINT healing_runs_intent_digest_check CHECK (((intent_digest = ''::text) OR (intent_digest ~ '^sha256:[a-f0-9]{64}$'::text))),
    CONSTRAINT healing_runs_submission_status_check CHECK ((submission_status = ANY (ARRAY['not_submitted'::text, 'unknown'::text, 'accepted'::text])))
);


--
-- Name: hosted_app_auth_tickets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_app_auth_tickets (
    ticket_sha256 text NOT NULL,
    app_id text NOT NULL,
    dns_label text NOT NULL,
    host text NOT NULL,
    route_generation bigint NOT NULL,
    return_path text DEFAULT '/'::text NOT NULL,
    source_session_id text DEFAULT ''::text NOT NULL,
    gateway_state_sha256 text DEFAULT ''::text NOT NULL,
    user_id text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT hosted_app_auth_tickets_route_generation_check CHECK ((route_generation >= 1)),
    CONSTRAINT hosted_app_auth_tickets_ticket_sha256_check CHECK ((ticket_sha256 ~ '^[a-f0-9]{64}$'::text))
);


--
-- Name: hosted_app_data_usage_checks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_app_data_usage_checks (
    app_id text NOT NULL,
    claim_id text NOT NULL,
    next_check_at timestamp with time zone NOT NULL,
    warning_id text NOT NULL
);


--
-- Name: hosted_app_deleted_runtime_cleanup; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_app_deleted_runtime_cleanup (
    revision_id text NOT NULL,
    app_id text NOT NULL,
    storage_integration_id text NOT NULL,
    storage_prefix text NOT NULL,
    source_key text NOT NULL,
    database_enabled boolean NOT NULL,
    next_check_at timestamp with time zone NOT NULL,
    claim_id text DEFAULT ''::text NOT NULL,
    claim_expires_at timestamp with time zone,
    image_ref text DEFAULT ''::text NOT NULL,
    image_key text GENERATED ALWAYS AS (regexp_replace((lower(split_part(image_ref, '/'::text, 1)) || substr(image_ref, strpos(image_ref, '/'::text))), ':[^/@]+@'::text, '@'::text)) STORED
);


--
-- Name: hosted_app_managed_images; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_app_managed_images (
    revision_id text NOT NULL,
    image_ref text NOT NULL,
    cleanup_ready_at timestamp with time zone,
    delete_started boolean DEFAULT false NOT NULL,
    claim_id text DEFAULT ''::text NOT NULL,
    claim_expires_at timestamp with time zone,
    deleted_at timestamp with time zone,
    CONSTRAINT hosted_app_managed_images_check CHECK (((deleted_at IS NULL) OR delete_started)),
    CONSTRAINT hosted_app_managed_images_image_ref_check CHECK ((image_ref <> ''::text))
);


--
-- Name: hosted_app_revisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_app_revisions (
    id text NOT NULL,
    app_id text NOT NULL,
    revision_number bigint NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    kind text DEFAULT 'static'::text NOT NULL,
    status text NOT NULL,
    bundle_sha256 text DEFAULT ''::text NOT NULL,
    file_count integer DEFAULT 0 NOT NULL,
    total_bytes bigint DEFAULT 0 NOT NULL,
    spa_fallback boolean DEFAULT false NOT NULL,
    storage_integration_id text DEFAULT ''::text NOT NULL,
    storage_prefix text DEFAULT ''::text NOT NULL,
    manifest_json jsonb DEFAULT '[]'::jsonb NOT NULL,
    failure_stage text DEFAULT ''::text NOT NULL,
    failure_reason text DEFAULT ''::text NOT NULL,
    idempotency_key text DEFAULT ''::text NOT NULL,
    created_by text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    activated_at timestamp with time zone,
    source_key text DEFAULT ''::text NOT NULL,
    build_template text DEFAULT ''::text NOT NULL,
    image_ref text DEFAULT ''::text NOT NULL,
    build_phase text DEFAULT ''::text NOT NULL,
    database_enabled boolean DEFAULT false NOT NULL,
    data_schema integer DEFAULT 0 NOT NULL,
    claim_id text DEFAULT ''::text NOT NULL,
    next_check_at timestamp with time zone,
    claim_expires_at timestamp with time zone,
    runtime_environment jsonb,
    publish_visibility jsonb,
    image_key text GENERATED ALWAYS AS (regexp_replace((lower(split_part(image_ref, '/'::text, 1)) || substr(image_ref, strpos(image_ref, '/'::text))), ':[^/@]+@'::text, '@'::text)) STORED,
    runtime_limits jsonb,
    CONSTRAINT hosted_app_revisions_build_phase_check CHECK ((build_phase = ANY (ARRAY[''::text, 'queued'::text, 'building'::text, 'starting'::text]))),
    CONSTRAINT hosted_app_revisions_check CHECK (((database_enabled AND (data_schema = ANY (ARRAY[1, 2]))) OR ((NOT database_enabled) AND (data_schema = 0)))),
    CONSTRAINT hosted_app_revisions_check1 CHECK (((runtime_environment IS NULL) OR ((kind = 'dynamic'::text) AND (jsonb_typeof(runtime_environment) = 'object'::text)))),
    CONSTRAINT hosted_app_revisions_check2 CHECK (((runtime_limits IS NULL) OR ((kind = 'dynamic'::text) AND (jsonb_typeof(runtime_limits) = 'object'::text)))),
    CONSTRAINT hosted_app_revisions_file_count_check CHECK ((file_count >= 0)),
    CONSTRAINT hosted_app_revisions_kind_check CHECK ((kind = ANY (ARRAY['static'::text, 'dynamic'::text]))),
    CONSTRAINT hosted_app_revisions_manifest_json_check CHECK ((jsonb_typeof(manifest_json) = 'array'::text)),
    CONSTRAINT hosted_app_revisions_publish_visibility_check CHECK (((publish_visibility IS NULL) OR (jsonb_typeof(publish_visibility) = ANY (ARRAY['object'::text, 'null'::text])))),
    CONSTRAINT hosted_app_revisions_revision_number_check CHECK ((revision_number >= 1)),
    CONSTRAINT hosted_app_revisions_status_check CHECK ((status = ANY (ARRAY['uploading'::text, 'validating'::text, 'ready'::text, 'failed'::text, 'evicted'::text]))),
    CONSTRAINT hosted_app_revisions_total_bytes_check CHECK ((total_bytes >= 0))
);


--
-- Name: hosted_app_rollback_idempotency; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_app_rollback_idempotency (
    app_id text NOT NULL,
    idempotency_key text NOT NULL,
    target_revision_id text NOT NULL,
    route_generation bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT hosted_app_rollback_idempotency_route_generation_check CHECK ((route_generation >= 1))
);


--
-- Name: hosted_app_runtime_configs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_app_runtime_configs (
    app_id text NOT NULL,
    environment_ciphertexts jsonb DEFAULT '{}'::jsonb NOT NULL,
    data_warning_bytes bigint DEFAULT 0 NOT NULL,
    visitor_grant jsonb DEFAULT '{}'::jsonb NOT NULL,
    visitor_request jsonb,
    sensitive_publisher_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    sensitive_publisher_owner_id text DEFAULT ''::text NOT NULL,
    CONSTRAINT hosted_app_runtime_configs_data_warning_bytes_check CHECK ((data_warning_bytes >= 0)),
    CONSTRAINT hosted_app_runtime_configs_environment_ciphertexts_check CHECK ((jsonb_typeof(environment_ciphertexts) = 'object'::text)),
    CONSTRAINT hosted_app_runtime_configs_sensitive_publisher_ids_check CHECK ((jsonb_typeof(sensitive_publisher_ids) = 'array'::text)),
    CONSTRAINT hosted_app_runtime_configs_visitor_grant_check CHECK ((jsonb_typeof(visitor_grant) = 'object'::text)),
    CONSTRAINT hosted_app_runtime_configs_visitor_request_check CHECK ((jsonb_typeof(visitor_request) = 'object'::text))
);


--
-- Name: hosted_app_static_artifact_cleanup; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_app_static_artifact_cleanup (
    revision_id text NOT NULL,
    app_id text NOT NULL,
    storage_integration_id text NOT NULL,
    storage_prefix text NOT NULL,
    manifest_json jsonb NOT NULL,
    queued_at timestamp with time zone NOT NULL,
    available_at timestamp with time zone,
    claim_id text DEFAULT ''::text NOT NULL,
    claim_expires_at timestamp with time zone
);


--
-- Name: hosted_app_visibility_approvals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_app_visibility_approvals (
    id text NOT NULL,
    app_id text NOT NULL,
    app_name text NOT NULL,
    app_dns_label text NOT NULL,
    requester_user_id text NOT NULL,
    current_visibility jsonb NOT NULL,
    requested_visibility jsonb NOT NULL,
    base_route_generation bigint NOT NULL,
    policy_version bigint NOT NULL,
    status text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    reviewer_user_id text DEFAULT ''::text NOT NULL,
    review_comment text DEFAULT ''::text NOT NULL,
    invalidation_reason text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    decided_at timestamp with time zone,
    CONSTRAINT hosted_app_visibility_approvals_base_route_generation_check CHECK ((base_route_generation >= 1)),
    CONSTRAINT hosted_app_visibility_approvals_policy_version_check CHECK ((policy_version >= 1)),
    CONSTRAINT hosted_app_visibility_approvals_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'approved'::text, 'rejected'::text, 'withdrawn'::text, 'invalidated'::text])))
);


--
-- Name: hosted_apps; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.hosted_apps (
    id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    kind text DEFAULT 'static'::text NOT NULL,
    dns_label text NOT NULL,
    spa_fallback boolean DEFAULT false NOT NULL,
    owner_user_id text NOT NULL,
    maintainer_user_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    visibility_mode text DEFAULT 'private'::text NOT NULL,
    visibility_user_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    visibility_team_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    suspended_reason text DEFAULT ''::text NOT NULL,
    active_revision_id text DEFAULT ''::text NOT NULL,
    route_generation bigint DEFAULT 1 NOT NULL,
    idempotency_key text DEFAULT ''::text NOT NULL,
    request_fingerprint text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT hosted_apps_kind_check CHECK ((kind = ANY (ARRAY['static'::text, 'dynamic'::text]))),
    CONSTRAINT hosted_apps_maintainer_user_ids_check CHECK ((jsonb_typeof(maintainer_user_ids) = 'array'::text)),
    CONSTRAINT hosted_apps_route_generation_check CHECK ((route_generation >= 1)),
    CONSTRAINT hosted_apps_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'online'::text, 'offline'::text, 'suspended_by_admin'::text]))),
    CONSTRAINT hosted_apps_visibility_mode_check CHECK ((visibility_mode = ANY (ARRAY['private'::text, 'selected'::text, 'organization'::text]))),
    CONSTRAINT hosted_apps_visibility_team_ids_check CHECK ((jsonb_typeof(visibility_team_ids) = 'array'::text)),
    CONSTRAINT hosted_apps_visibility_user_ids_check CHECK ((jsonb_typeof(visibility_user_ids) = 'array'::text))
);


--
-- Name: identity_application_assignments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_application_assignments (
    id text NOT NULL,
    application_id text NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    effect text DEFAULT 'allow'::text NOT NULL,
    created_by text DEFAULT 'system'::text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_application_assignments_effect_check CHECK ((effect = ANY (ARRAY['allow'::text, 'deny'::text]))),
    CONSTRAINT identity_application_assignments_subject_type_check CHECK ((subject_type = ANY (ARRAY['user'::text, 'role'::text, 'team'::text, 'tag'::text])))
);


--
-- Name: identity_application_favorites; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_application_favorites (
    user_id uuid NOT NULL,
    application_id text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: identity_application_launches; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_application_launches (
    id text NOT NULL,
    application_id text NOT NULL,
    user_id uuid NOT NULL,
    provider_id text,
    provider_type text DEFAULT 'link'::text NOT NULL,
    result text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    launch_url text DEFAULT ''::text NOT NULL,
    source_ip text DEFAULT ''::text NOT NULL,
    user_agent text DEFAULT ''::text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_application_launches_provider_type_check CHECK ((provider_type = ANY (ARRAY['link'::text, 'oidc'::text, 'proxy'::text, 'saml'::text]))),
    CONSTRAINT identity_application_launches_result_check CHECK ((result = ANY (ARRAY['allow'::text, 'denied'::text, 'error'::text])))
);


--
-- Name: identity_applications; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_applications (
    id text NOT NULL,
    slug text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    icon_url text,
    category text DEFAULT ''::text NOT NULL,
    tags jsonb DEFAULT '[]'::jsonb NOT NULL,
    launch_url text DEFAULT ''::text NOT NULL,
    provider_id text,
    provider_type text DEFAULT 'link'::text NOT NULL,
    portal_visible boolean DEFAULT true NOT NULL,
    featured boolean DEFAULT false NOT NULL,
    sort_order integer DEFAULT 1000 NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_by text DEFAULT 'system'::text NOT NULL,
    updated_by text DEFAULT 'system'::text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_applications_provider_type_check CHECK ((provider_type = ANY (ARRAY['link'::text, 'oidc'::text, 'proxy'::text, 'saml'::text]))),
    CONSTRAINT identity_applications_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'enabled'::text, 'disabled'::text, 'maintenance'::text])))
);


--
-- Name: identity_authorization_codes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_authorization_codes (
    id text NOT NULL,
    provider_id text NOT NULL,
    client_id text NOT NULL,
    user_id uuid NOT NULL,
    code_hash text NOT NULL,
    redirect_uri text NOT NULL,
    scopes jsonb DEFAULT '[]'::jsonb NOT NULL,
    nonce text,
    code_challenge text,
    code_challenge_method text,
    expires_at timestamp without time zone NOT NULL,
    consumed_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    CONSTRAINT identity_authorization_codes_challenge_method_check CHECK (((code_challenge_method IS NULL) OR (code_challenge_method = 'S256'::text)))
);


--
-- Name: identity_link_suppressions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_link_suppressions (
    id text NOT NULL,
    user_id text NOT NULL,
    provider_type text NOT NULL,
    provider_id text NOT NULL,
    provider_user_id text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    created_by text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    cleared_by text DEFAULT ''::text NOT NULL,
    cleared_at timestamp with time zone
);


--
-- Name: identity_mfa_challenges; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_mfa_challenges (
    id text NOT NULL,
    user_id uuid NOT NULL,
    session_id text NOT NULL,
    challenge_type text NOT NULL,
    secret_ciphertext text DEFAULT ''::text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    max_attempts integer DEFAULT 5 NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_mfa_challenges_attempts_check CHECK ((attempts >= 0)),
    CONSTRAINT identity_mfa_challenges_challenge_type_check CHECK ((challenge_type = ANY (ARRAY['totp_enrollment'::text, 'totp_step_up'::text, 'recovery_code'::text, 'webauthn_enrollment'::text, 'webauthn_authentication'::text]))),
    CONSTRAINT identity_mfa_challenges_max_attempts_check CHECK ((max_attempts > 0))
);


--
-- Name: identity_mfa_credentials; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_mfa_credentials (
    id text NOT NULL,
    user_id uuid NOT NULL,
    credential_type text NOT NULL,
    display_name text NOT NULL,
    external_id text,
    secret_ciphertext text NOT NULL,
    sign_count bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_used_at timestamp with time zone,
    revoked_at timestamp with time zone,
    CONSTRAINT identity_mfa_credentials_credential_type_check CHECK ((credential_type = ANY (ARRAY['totp'::text, 'webauthn'::text]))),
    CONSTRAINT identity_mfa_credentials_sign_count_check CHECK ((sign_count >= 0))
);


--
-- Name: identity_oidc_clients; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_oidc_clients (
    id text NOT NULL,
    provider_id text NOT NULL,
    client_id text NOT NULL,
    client_secret_hash text DEFAULT ''::text NOT NULL,
    redirect_uris jsonb DEFAULT '[]'::jsonb NOT NULL,
    allowed_scopes jsonb DEFAULT '["openid", "profile", "email"]'::jsonb NOT NULL,
    allowed_grant_types jsonb DEFAULT '["authorization_code"]'::jsonb NOT NULL,
    require_pkce boolean DEFAULT true NOT NULL,
    access_token_ttl_seconds integer DEFAULT 3600 NOT NULL,
    id_token_ttl_seconds integer DEFAULT 300 NOT NULL,
    refresh_token_ttl_seconds integer DEFAULT 0 NOT NULL,
    status text DEFAULT 'enabled'::text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    client_type text DEFAULT 'confidential'::text NOT NULL,
    post_logout_redirect_uris jsonb DEFAULT '[]'::jsonb NOT NULL,
    redirect_uri_regexes jsonb DEFAULT '[]'::jsonb NOT NULL,
    client_secret_ciphertext text,
    client_secret_hash_at_encryption text,
    CONSTRAINT identity_oidc_clients_access_ttl_check CHECK ((access_token_ttl_seconds > 0)),
    CONSTRAINT identity_oidc_clients_client_type_check CHECK ((client_type = ANY (ARRAY['public'::text, 'confidential'::text]))),
    CONSTRAINT identity_oidc_clients_id_ttl_check CHECK ((id_token_ttl_seconds > 0)),
    CONSTRAINT identity_oidc_clients_refresh_ttl_check CHECK ((refresh_token_ttl_seconds >= 0)),
    CONSTRAINT identity_oidc_clients_status_check CHECK ((status = ANY (ARRAY['enabled'::text, 'disabled'::text])))
);


--
-- Name: identity_oidc_refresh_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_oidc_refresh_tokens (
    id text NOT NULL,
    session_id text NOT NULL,
    family_id text NOT NULL,
    token_hash text NOT NULL,
    parent_id text,
    expires_at timestamp without time zone NOT NULL,
    consumed_at timestamp without time zone,
    revoked_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: identity_oidc_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_oidc_sessions (
    id text NOT NULL,
    provider_id text NOT NULL,
    client_id text NOT NULL,
    user_id uuid NOT NULL,
    platform_session_id text,
    authorization_code_id text DEFAULT ''::text NOT NULL,
    platform_session_bound boolean DEFAULT false NOT NULL,
    offline_access boolean DEFAULT false NOT NULL,
    scopes jsonb DEFAULT '[]'::jsonb NOT NULL,
    auth_time timestamp without time zone NOT NULL,
    expires_at timestamp without time zone NOT NULL,
    last_seen_at timestamp without time zone NOT NULL,
    revoked_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    authorization_source_ip inet
);


--
-- Name: identity_outpost_runtime_deployments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_outpost_runtime_deployments (
    outpost_id text NOT NULL,
    slot_id text NOT NULL,
    generation bigint NOT NULL,
    state jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_outpost_runtime_deployments_generation_check CHECK ((generation > 0))
);


--
-- Name: identity_outpost_runtime_instances; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_outpost_runtime_instances (
    outpost_id text NOT NULL,
    instance_id text NOT NULL,
    process_epoch text NOT NULL,
    generation bigint NOT NULL,
    credential_hash text DEFAULT ''::text NOT NULL,
    configuration_version bigint DEFAULT 0 NOT NULL,
    control_credential_hash text NOT NULL,
    control_configuration_version bigint NOT NULL,
    control_generation bigint NOT NULL,
    control_issued_at timestamp with time zone NOT NULL,
    control_expires_at timestamp with time zone NOT NULL,
    accepting_requests boolean NOT NULL,
    active_checks bigint NOT NULL,
    observed_at timestamp with time zone,
    lease_expires_at timestamp with time zone,
    CONSTRAINT identity_outpost_runtime_instances_active_checks_check CHECK ((active_checks >= 0))
);


--
-- Name: identity_outpost_runtime_leases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_outpost_runtime_leases (
    outpost_id text NOT NULL,
    token_hash text NOT NULL,
    configuration_version bigint NOT NULL,
    configuration_digest text NOT NULL,
    issued_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT identity_outpost_runtime_leases_check CHECK ((expires_at > issued_at)),
    CONSTRAINT identity_outpost_runtime_leases_configuration_version_check CHECK ((configuration_version > 0))
);


--
-- Name: identity_outpost_runtime_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_outpost_runtime_requests (
    outpost_id text NOT NULL,
    request_id text NOT NULL,
    fingerprint text NOT NULL,
    response jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: identity_outpost_runtime_retired_epochs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_outpost_runtime_retired_epochs (
    outpost_id text NOT NULL,
    instance_id text NOT NULL,
    process_epoch text NOT NULL,
    retired_at timestamp with time zone NOT NULL
);


--
-- Name: identity_outpost_runtime_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_outpost_runtime_versions (
    outpost_id text NOT NULL,
    configuration_digest text NOT NULL,
    configuration_version bigint NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_outpost_runtime_versions_configuration_version_check CHECK ((configuration_version > 0))
);


--
-- Name: identity_outposts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_outposts (
    id text NOT NULL,
    name text NOT NULL,
    mode text DEFAULT 'embedded'::text NOT NULL,
    endpoint text,
    token_hash text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_by text DEFAULT 'system'::text NOT NULL,
    updated_by text DEFAULT 'system'::text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    forward_auth_url text,
    claimed_agent_id text,
    protocol_version text,
    runtime_version text,
    applied_configuration_version bigint DEFAULT 0 NOT NULL,
    configuration_expires_at timestamp with time zone,
    last_heartbeat_at timestamp with time zone,
    runtime_status text DEFAULT 'unavailable'::text NOT NULL,
    runtime_reason text DEFAULT ''::text NOT NULL,
    CONSTRAINT identity_outposts_mode_check CHECK ((mode = ANY (ARRAY['embedded'::text, 'agent'::text, 'kubernetes'::text, 'external'::text])))
);


--
-- Name: identity_provider_signing_keys; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_provider_signing_keys (
    id text NOT NULL,
    provider_id text NOT NULL,
    key_id text NOT NULL,
    algorithm text DEFAULT 'ES256'::text NOT NULL,
    encrypted_private_key text NOT NULL,
    public_jwk jsonb DEFAULT '{}'::jsonb NOT NULL,
    active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    rotated_at timestamp with time zone,
    CONSTRAINT identity_provider_signing_keys_algorithm_check CHECK ((algorithm = ANY (ARRAY['ES256'::text, 'RS256'::text])))
);


--
-- Name: identity_proxy_revoked_jtis; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_proxy_revoked_jtis (
    jti text NOT NULL,
    provider_id text DEFAULT ''::text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: identity_proxy_tickets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_proxy_tickets (
    ticket_hash text NOT NULL,
    provider_id text NOT NULL,
    application_id text NOT NULL,
    host text NOT NULL,
    return_path text DEFAULT '/'::text NOT NULL,
    state_hash text NOT NULL,
    user_id uuid NOT NULL,
    source_session_id text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_proxy_tickets_state_hash_check CHECK ((state_hash ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT identity_proxy_tickets_ticket_hash_check CHECK ((ticket_hash ~ '^[a-f0-9]{64}$'::text))
);


--
-- Name: identity_providers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_providers (
    id text NOT NULL,
    application_id text NOT NULL,
    name text NOT NULL,
    type text NOT NULL,
    enabled boolean DEFAULT false NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    secret_refs jsonb DEFAULT '{}'::jsonb NOT NULL,
    status text DEFAULT 'disabled'::text NOT NULL,
    created_by text DEFAULT 'system'::text NOT NULL,
    updated_by text DEFAULT 'system'::text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_providers_status_check CHECK ((status = ANY (ARRAY['enabled'::text, 'disabled'::text]))),
    CONSTRAINT identity_providers_type_check CHECK ((type = ANY (ARRAY['oidc'::text, 'proxy'::text, 'saml'::text])))
);


--
-- Name: identity_recovery_codes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_recovery_codes (
    id text NOT NULL,
    user_id uuid NOT NULL,
    code_hash text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    used_at timestamp with time zone
);


--
-- Name: identity_saml_pending_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_saml_pending_requests (
    token text NOT NULL,
    provider_id text NOT NULL,
    method text NOT NULL,
    encoded_request text NOT NULL,
    relay_state text DEFAULT ''::text NOT NULL,
    raw_query text DEFAULT ''::text NOT NULL,
    browser_binding_hash text DEFAULT ''::text NOT NULL,
    request_id text DEFAULT ''::text NOT NULL,
    sp_entity_id text DEFAULT ''::text NOT NULL,
    acs_url text DEFAULT ''::text NOT NULL,
    force_authn boolean DEFAULT false NOT NULL,
    is_passive boolean DEFAULT false NOT NULL,
    name_id_policy text DEFAULT ''::text NOT NULL,
    validated_at timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: identity_saml_replay_keys; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_saml_replay_keys (
    replay_key text NOT NULL,
    provider_id text NOT NULL,
    kind text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_saml_replay_keys_kind_check CHECK ((kind = ANY (ARRAY['request'::text, 'assertion'::text])))
);


--
-- Name: identity_saml_service_providers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_saml_service_providers (
    provider_id text NOT NULL,
    entity_id text NOT NULL,
    assertion_consumer_service_urls jsonb DEFAULT '[]'::jsonb NOT NULL,
    name_id_format text NOT NULL,
    want_authn_requests_signed boolean DEFAULT false NOT NULL,
    want_assertions_signed boolean DEFAULT true NOT NULL,
    signing_certificate_pem text DEFAULT ''::text NOT NULL,
    attribute_mappings jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: identity_saml_signing_keys; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.identity_saml_signing_keys (
    id text NOT NULL,
    provider_id text NOT NULL,
    encrypted_private_key text NOT NULL,
    certificate_pem text NOT NULL,
    fingerprint_sha256 text NOT NULL,
    active boolean DEFAULT true NOT NULL,
    stage text DEFAULT 'active'::text NOT NULL,
    not_before timestamp with time zone NOT NULL,
    not_after timestamp with time zone NOT NULL,
    retire_after timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_saml_signing_keys_stage_check CHECK ((stage = ANY (ARRAY['staged'::text, 'active'::text, 'retiring'::text])))
);


--
-- Name: installed_plugins; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.installed_plugins (
    id text NOT NULL,
    name text NOT NULL,
    version text NOT NULL,
    publisher text NOT NULL,
    type text NOT NULL,
    status text NOT NULL,
    source text NOT NULL,
    manifest jsonb DEFAULT '{}'::jsonb NOT NULL,
    checksum_status text NOT NULL,
    signature_status text,
    requested_permissions jsonb DEFAULT '{}'::jsonb NOT NULL,
    configured_secret_refs jsonb DEFAULT '{}'::jsonb NOT NULL,
    installed_by text NOT NULL,
    installed_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    enabled_at timestamp without time zone,
    disabled_at timestamp without time zone,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    source_info jsonb
);


--
-- Name: manifest_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_bindings (
    id text NOT NULL,
    package_id text NOT NULL,
    application_environment_id text NOT NULL,
    environment_key text NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    "overlay" jsonb DEFAULT '{}'::jsonb NOT NULL,
    rollout_strategy_id text DEFAULT ''::text NOT NULL,
    verification_policy_id text DEFAULT ''::text NOT NULL,
    drift_policy text DEFAULT 'report'::text NOT NULL,
    deletion_policy text DEFAULT 'orphan'::text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    kustomize jsonb,
    template_parameters jsonb DEFAULT '{}'::jsonb NOT NULL,
    template_selection jsonb,
    CONSTRAINT manifest_bindings_deletion_policy_check CHECK ((deletion_policy = ANY (ARRAY['orphan'::text, 'delete_managed'::text]))),
    CONSTRAINT manifest_bindings_drift_policy_check CHECK ((drift_policy = ANY (ARRAY['report'::text, 'repair'::text, 'adopt'::text]))),
    CONSTRAINT manifest_bindings_kustomize_object CHECK (((kustomize IS NULL) OR (jsonb_typeof(kustomize) = 'object'::text))),
    CONSTRAINT manifest_bindings_overlay_shape_check CHECK ((jsonb_typeof("overlay") = 'object'::text)),
    CONSTRAINT manifest_bindings_version_check CHECK ((version >= 1))
);


--
-- Name: manifest_delivery_intents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_delivery_intents (
    id text NOT NULL,
    package_id text NOT NULL,
    binding_id text,
    status text NOT NULL,
    files jsonb NOT NULL,
    provider text NOT NULL,
    model text NOT NULL,
    prompt_template_version text NOT NULL,
    request_id text,
    evidence_digest text NOT NULL,
    evidence_refs jsonb DEFAULT '[]'::jsonb NOT NULL,
    proposal_digest text NOT NULL,
    rationale text NOT NULL,
    risk text NOT NULL,
    validation jsonb DEFAULT '{}'::jsonb NOT NULL,
    decision_comment text,
    created_by text NOT NULL,
    decided_by text,
    decided_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT manifest_delivery_intents_evidence_refs_check CHECK ((jsonb_typeof(evidence_refs) = 'array'::text)),
    CONSTRAINT manifest_delivery_intents_files_check CHECK ((jsonb_typeof(files) = 'array'::text)),
    CONSTRAINT manifest_delivery_intents_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'accepted'::text, 'rejected'::text]))),
    CONSTRAINT manifest_delivery_intents_validation_check CHECK ((jsonb_typeof(validation) = 'object'::text))
);


--
-- Name: manifest_deployment_conditions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_deployment_conditions (
    deployment_id text NOT NULL,
    condition_type text NOT NULL,
    status text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    message text DEFAULT ''::text NOT NULL,
    observed_generation bigint DEFAULT 0 NOT NULL,
    last_transition_at timestamp with time zone DEFAULT now() NOT NULL,
    evidence_refs jsonb DEFAULT '[]'::jsonb NOT NULL,
    CONSTRAINT manifest_deployment_condition_evidence_shape_check CHECK ((jsonb_typeof(evidence_refs) = 'array'::text)),
    CONSTRAINT manifest_deployment_condition_status_check CHECK ((status = ANY (ARRAY['true'::text, 'false'::text, 'unknown'::text])))
);


--
-- Name: manifest_deployment_status; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_deployment_status (
    deployment_id text NOT NULL,
    observed_generation bigint DEFAULT 0 NOT NULL,
    applied_revision integer,
    applied_digest text DEFAULT ''::text NOT NULL,
    last_known_good_revision integer,
    phase text DEFAULT 'pending'::text NOT NULL,
    last_reconciled_at timestamp with time zone,
    last_error_code text DEFAULT ''::text NOT NULL,
    last_error_message text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    last_execution_task_id text,
    drift jsonb DEFAULT '{}'::jsonb NOT NULL,
    applied_template jsonb,
    CONSTRAINT manifest_deployment_status_drift_object_check CHECK ((jsonb_typeof(drift) = 'object'::text)),
    CONSTRAINT manifest_deployment_status_generation_check CHECK ((observed_generation >= 0)),
    CONSTRAINT manifest_deployment_status_phase_check CHECK ((phase = ANY (ARRAY['pending'::text, 'waiting_approval'::text, 'reconciling'::text, 'converged'::text, 'drifted'::text, 'degraded'::text, 'deleting'::text])))
);


--
-- Name: manifest_deployments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_deployments (
    id text NOT NULL,
    package_id text NOT NULL,
    binding_id text NOT NULL,
    desired_revision integer NOT NULL,
    desired_digest text NOT NULL,
    generation bigint DEFAULT 1 NOT NULL,
    reconcile_policy text DEFAULT 'manual'::text NOT NULL,
    drift_policy text DEFAULT 'report'::text NOT NULL,
    deletion_policy text DEFAULT 'orphan'::text NOT NULL,
    next_reconcile_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    delivery_snapshot jsonb,
    CONSTRAINT manifest_deployments_deletion_policy_check CHECK ((deletion_policy = ANY (ARRAY['orphan'::text, 'delete_managed'::text]))),
    CONSTRAINT manifest_deployments_drift_policy_check CHECK ((drift_policy = ANY (ARRAY['report'::text, 'repair'::text, 'adopt'::text]))),
    CONSTRAINT manifest_deployments_generation_check CHECK ((generation >= 1)),
    CONSTRAINT manifest_deployments_reconcile_policy_check CHECK ((reconcile_policy = ANY (ARRAY['manual'::text, 'continuous'::text]))),
    CONSTRAINT manifest_deployments_revision_check CHECK ((desired_revision >= 1))
);


--
-- Name: manifest_operation_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_operation_runs (
    id text NOT NULL,
    package_id text NOT NULL,
    binding_id text,
    deployment_id text,
    generation bigint NOT NULL,
    action text NOT NULL,
    idempotency_key text NOT NULL,
    execution_task_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    delivery_context jsonb,
    CONSTRAINT manifest_operation_delivery_context_valid CHECK (((delivery_context IS NULL) OR COALESCE(((jsonb_typeof(delivery_context) = 'object'::text) AND (jsonb_typeof((delivery_context -> 'version'::text)) = 'number'::text) AND (jsonb_typeof((delivery_context -> 'planId'::text)) = 'string'::text) AND (jsonb_typeof((delivery_context -> 'targetId'::text)) = 'string'::text) AND (jsonb_typeof((delivery_context -> 'targetRevision'::text)) = 'string'::text) AND (jsonb_typeof((delivery_context -> 'scopeRevision'::text)) = 'string'::text) AND ((delivery_context ->> 'version'::text) = '1'::text) AND (length((delivery_context ->> 'planId'::text)) > 0) AND (length((delivery_context ->> 'targetId'::text)) > 0) AND ((delivery_context ->> 'targetRevision'::text) ~ '^[0-9a-f]{64}$'::text) AND ((delivery_context ->> 'scopeRevision'::text) ~ '^[0-9a-f]{64}$'::text) AND (delivery_context ?& ARRAY['version'::text, 'planId'::text, 'targetId'::text, 'targetRevision'::text, 'scopeRevision'::text])), false))),
    CONSTRAINT manifest_operation_runs_action_check CHECK ((action = ANY (ARRAY['preflight'::text, 'apply'::text, 'observe'::text, 'repair'::text, 'adopt'::text, 'rollback'::text]))),
    CONSTRAINT manifest_operation_runs_generation_check CHECK ((generation >= 1))
);


--
-- Name: manifest_packages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_packages (
    id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    application_id text NOT NULL,
    business_line_id text DEFAULT ''::text NOT NULL,
    renderer text DEFAULT 'raw_yaml'::text NOT NULL,
    status text DEFAULT 'draft'::text NOT NULL,
    current_revision integer DEFAULT 0 NOT NULL,
    files jsonb DEFAULT '[]'::jsonb NOT NULL,
    bindings jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_by text DEFAULT ''::text NOT NULL,
    updated_by text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    archived_at timestamp with time zone,
    service_id text,
    CONSTRAINT manifest_packages_renderer_check CHECK ((renderer = ANY (ARRAY['raw_yaml'::text, 'kustomize'::text]))),
    CONSTRAINT manifest_packages_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'published'::text])))
);


--
-- Name: manifest_resource_inventory; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_resource_inventory (
    deployment_id text NOT NULL,
    generation bigint NOT NULL,
    api_version text NOT NULL,
    kind text NOT NULL,
    namespace text DEFAULT ''::text NOT NULL,
    name text NOT NULL,
    uid text DEFAULT ''::text NOT NULL,
    resource_version text DEFAULT ''::text NOT NULL,
    desired_object_digest text DEFAULT ''::text NOT NULL,
    observed_object_digest text DEFAULT ''::text NOT NULL,
    health text DEFAULT ''::text NOT NULL,
    last_observed_at timestamp with time zone DEFAULT now() NOT NULL,
    resource_generation bigint DEFAULT 0 NOT NULL,
    observed_resource_generation bigint,
    deleting_at timestamp with time zone,
    finalizers jsonb DEFAULT '[]'::jsonb NOT NULL,
    CONSTRAINT manifest_resource_inventory_finalizers_check CHECK ((jsonb_typeof(finalizers) = 'array'::text)),
    CONSTRAINT manifest_resource_inventory_observed_resource_generation_check CHECK ((observed_resource_generation >= 0)),
    CONSTRAINT manifest_resource_inventory_resource_generation_check CHECK ((resource_generation >= 0))
);


--
-- Name: manifest_revisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_revisions (
    id text NOT NULL,
    package_id text NOT NULL,
    version integer NOT NULL,
    digest text NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    files jsonb DEFAULT '[]'::jsonb NOT NULL,
    bindings jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_by text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    origin text DEFAULT 'soha'::text NOT NULL,
    schema_version text DEFAULT 'v1alpha1'::text NOT NULL,
    source_commit text DEFAULT ''::text NOT NULL,
    source_tree_digest text DEFAULT ''::text NOT NULL,
    source_path text DEFAULT ''::text NOT NULL,
    renderer text DEFAULT 'raw_yaml'::text NOT NULL,
    overlay_snapshot jsonb DEFAULT '{}'::jsonb NOT NULL,
    validation_summary jsonb DEFAULT '{}'::jsonb NOT NULL,
    CONSTRAINT manifest_revisions_origin_check CHECK ((origin = ANY (ARRAY['soha'::text, 'git'::text]))),
    CONSTRAINT manifest_revisions_overlay_snapshot_shape_check CHECK ((jsonb_typeof(overlay_snapshot) = 'object'::text)),
    CONSTRAINT manifest_revisions_validation_summary_shape_check CHECK ((jsonb_typeof(validation_summary) = 'object'::text))
);


--
-- Name: manifest_source_status; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_source_status (
    source_id text NOT NULL,
    observed_generation bigint DEFAULT 0 NOT NULL,
    last_resolved_commit text DEFAULT ''::text NOT NULL,
    last_successful_sync_at timestamp with time zone,
    last_error_code text DEFAULT ''::text NOT NULL,
    last_error_message text DEFAULT ''::text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    last_tree_digest text,
    last_canonical_digest text,
    CONSTRAINT manifest_source_status_generation_check CHECK ((observed_generation >= 0))
);


--
-- Name: manifest_sources; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_sources (
    id text NOT NULL,
    package_id text NOT NULL,
    mode text DEFAULT 'soha_managed'::text NOT NULL,
    repository_id text,
    ref_type text,
    ref_value text DEFAULT ''::text NOT NULL,
    source_path text DEFAULT ''::text NOT NULL,
    include_patterns jsonb DEFAULT '[]'::jsonb NOT NULL,
    exclude_patterns jsonb DEFAULT '[]'::jsonb NOT NULL,
    sync_policy text DEFAULT 'manual'::text NOT NULL,
    poll_interval_seconds integer,
    auto_publish boolean DEFAULT false NOT NULL,
    generation bigint DEFAULT 1 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    auto_deploy boolean DEFAULT false NOT NULL,
    CONSTRAINT manifest_sources_generation_check CHECK ((generation >= 1)),
    CONSTRAINT manifest_sources_mode_check CHECK ((mode = ANY (ARRAY['soha_managed'::text, 'git_synced'::text]))),
    CONSTRAINT manifest_sources_mode_fields_check CHECK ((((mode = 'soha_managed'::text) AND (repository_id IS NULL) AND (ref_type IS NULL) AND (ref_value = ''::text) AND (source_path = ''::text) AND (sync_policy = 'manual'::text) AND (auto_publish = false)) OR ((mode = 'git_synced'::text) AND (repository_id IS NOT NULL) AND (ref_type IS NOT NULL) AND (ref_value <> ''::text) AND (source_path <> ''::text)))),
    CONSTRAINT manifest_sources_pattern_shape_check CHECK (((jsonb_typeof(include_patterns) = 'array'::text) AND (jsonb_typeof(exclude_patterns) = 'array'::text))),
    CONSTRAINT manifest_sources_poll_interval_check CHECK ((((sync_policy = 'poll'::text) AND (poll_interval_seconds >= 30)) OR ((sync_policy <> 'poll'::text) AND (poll_interval_seconds IS NULL)))),
    CONSTRAINT manifest_sources_ref_type_check CHECK (((ref_type IS NULL) OR (ref_type = ANY (ARRAY['branch'::text, 'tag'::text, 'commit'::text])))),
    CONSTRAINT manifest_sources_sync_policy_check CHECK ((sync_policy = ANY (ARRAY['manual'::text, 'webhook'::text, 'poll'::text])))
);


--
-- Name: manifest_sync_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.manifest_sync_runs (
    id text NOT NULL,
    source_id text NOT NULL,
    package_id text NOT NULL,
    execution_task_id text NOT NULL,
    source_generation bigint NOT NULL,
    trigger text NOT NULL,
    status text NOT NULL,
    idempotency_key text NOT NULL,
    requested_commit text,
    resolved_commit text,
    tree_digest text,
    canonical_digest text,
    files jsonb DEFAULT '[]'::jsonb NOT NULL,
    revision integer,
    error_code text,
    error_message text,
    actor text,
    started_at timestamp with time zone,
    finished_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT manifest_sync_runs_files_check CHECK ((jsonb_typeof(files) = 'array'::text)),
    CONSTRAINT manifest_sync_runs_revision_check CHECK (((revision IS NULL) OR (revision > 0))),
    CONSTRAINT manifest_sync_runs_source_generation_check CHECK ((source_generation >= 1)),
    CONSTRAINT manifest_sync_runs_status_check CHECK ((status = ANY (ARRAY['queued'::text, 'running'::text, 'succeeded'::text, 'failed'::text, 'ignored'::text]))),
    CONSTRAINT manifest_sync_runs_trigger_check CHECK ((trigger = ANY (ARRAY['manual'::text, 'webhook'::text, 'poll'::text])))
);


--
-- Name: mcp_tool_grants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.mcp_tool_grants (
    id text NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    ai_client_id text,
    tool_name text NOT NULL,
    effect text DEFAULT 'allow'::text NOT NULL,
    risk_level text DEFAULT 'read'::text NOT NULL,
    permission_keys json DEFAULT '[]'::json NOT NULL,
    resource_scopes json DEFAULT '{}'::json NOT NULL,
    requires_approval boolean DEFAULT false NOT NULL,
    expires_at timestamp without time zone,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: menu_role_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.menu_role_bindings (
    id text NOT NULL,
    menu_id text NOT NULL,
    role_id text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: menus; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.menus (
    id text NOT NULL,
    parent_id text,
    path text NOT NULL,
    label_zh text NOT NULL,
    label_en text NOT NULL,
    icon_key text NOT NULL,
    section text,
    sort_order integer DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: network_access_devices; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_devices (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    owner_user_id uuid NOT NULL,
    name text NOT NULL,
    hostname text DEFAULT ''::text NOT NULL,
    platform text NOT NULL,
    site_id text,
    status text NOT NULL,
    posture_status text DEFAULT 'unknown'::text NOT NULL,
    credential_generation integer DEFAULT 1 NOT NULL,
    last_seen_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    posture_version bigint DEFAULT 1 NOT NULL,
    device_type text DEFAULT 'unknown'::text NOT NULL,
    ownership_type text DEFAULT 'unassigned'::text NOT NULL,
    reported_facts jsonb,
    management_state text DEFAULT 'unknown'::text NOT NULL,
    CONSTRAINT network_access_devices_credential_generation_check CHECK ((credential_generation >= 1)),
    CONSTRAINT network_access_devices_device_type_check CHECK ((device_type = ANY (ARRAY['desktop'::text, 'laptop'::text, 'server'::text, 'mobile'::text, 'tablet'::text, 'virtual'::text, 'unknown'::text]))),
    CONSTRAINT network_access_devices_management_state_check CHECK ((management_state = ANY (ARRAY['managed'::text, 'unmanaged'::text, 'unknown'::text]))),
    CONSTRAINT network_access_devices_ownership_type_check CHECK ((ownership_type = ANY (ARRAY['company'::text, 'personal'::text, 'temporary'::text, 'unassigned'::text]))),
    CONSTRAINT network_access_devices_posture_status_check CHECK ((posture_status = ANY (ARRAY['unknown'::text, 'compliant'::text, 'non_compliant'::text]))),
    CONSTRAINT network_access_devices_posture_version_check CHECK ((posture_version >= 1)),
    CONSTRAINT network_access_devices_reported_facts_check CHECK (((reported_facts IS NULL) OR (jsonb_typeof(reported_facts) = 'object'::text))),
    CONSTRAINT network_access_devices_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'active'::text, 'quarantined'::text, 'revoked'::text])))
);


--
-- Name: network_access_gateways; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_gateways (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    site_id text NOT NULL,
    name text NOT NULL,
    status text DEFAULT 'offline'::text NOT NULL,
    version text DEFAULT ''::text NOT NULL,
    capabilities jsonb DEFAULT '[]'::jsonb NOT NULL,
    policy_version bigint DEFAULT 0 NOT NULL,
    applied_at timestamp with time zone,
    last_heartbeat_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    runtime_id text,
    administrative_status text DEFAULT 'disabled'::text NOT NULL,
    public_endpoint_host text DEFAULT ''::text NOT NULL,
    public_endpoint_port integer DEFAULT 51820 NOT NULL,
    overlay_cidr cidr,
    routing_mode text DEFAULT 'routed'::text NOT NULL,
    mtu integer DEFAULT 1420 NOT NULL,
    persistent_keepalive_seconds integer DEFAULT 25 NOT NULL,
    dns_servers jsonb DEFAULT '[]'::jsonb NOT NULL,
    hub_gateway_id text,
    advertised_cidrs jsonb DEFAULT '[]'::jsonb NOT NULL,
    region text DEFAULT ''::text NOT NULL,
    provider_code text DEFAULT ''::text NOT NULL,
    provider_name text DEFAULT ''::text NOT NULL,
    selection_priority integer DEFAULT 100 NOT NULL,
    accept_new_connections boolean DEFAULT true NOT NULL,
    max_sessions integer DEFAULT 0 NOT NULL,
    probe_url text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_access_gateways_administrative_status_check CHECK ((administrative_status = ANY (ARRAY['active'::text, 'disabled'::text]))),
    CONSTRAINT network_access_gateways_advertised_cidrs_check CHECK (((jsonb_typeof(advertised_cidrs) = 'array'::text) AND (jsonb_array_length(advertised_cidrs) <= 64))),
    CONSTRAINT network_access_gateways_capabilities_check CHECK (((jsonb_typeof(capabilities) = 'array'::text) AND (jsonb_array_length(capabilities) <= 32))),
    CONSTRAINT network_access_gateways_dns_servers_check CHECK (((jsonb_typeof(dns_servers) = 'array'::text) AND (jsonb_array_length(dns_servers) <= 8))),
    CONSTRAINT network_access_gateways_hub_not_self_check CHECK (((hub_gateway_id IS NULL) OR (hub_gateway_id <> id))),
    CONSTRAINT network_access_gateways_keepalive_check CHECK (((persistent_keepalive_seconds >= 0) AND (persistent_keepalive_seconds <= 300))),
    CONSTRAINT network_access_gateways_max_sessions_check CHECK (((max_sessions >= 0) AND (max_sessions <= 1000000))),
    CONSTRAINT network_access_gateways_mtu_check CHECK (((mtu >= 1280) AND (mtu <= 1500))),
    CONSTRAINT network_access_gateways_overlay_cidr_check CHECK (((overlay_cidr IS NULL) OR ((family((overlay_cidr)::inet) = 4) AND ((masklen((overlay_cidr)::inet) >= 16) AND (masklen((overlay_cidr)::inet) <= 30))) OR ((family((overlay_cidr)::inet) = 6) AND ((masklen((overlay_cidr)::inet) >= 64) AND (masklen((overlay_cidr)::inet) <= 126)) AND (routing_mode = 'routed'::text)))),
    CONSTRAINT network_access_gateways_policy_version_check CHECK ((policy_version >= 0)),
    CONSTRAINT network_access_gateways_public_endpoint_host_check CHECK ((length(public_endpoint_host) <= 253)),
    CONSTRAINT network_access_gateways_public_endpoint_port_check CHECK (((public_endpoint_port >= 1) AND (public_endpoint_port <= 65535))),
    CONSTRAINT network_access_gateways_routing_mode_check CHECK ((routing_mode = ANY (ARRAY['routed'::text, 'snat'::text]))),
    CONSTRAINT network_access_gateways_selection_priority_check CHECK (((selection_priority >= 0) AND (selection_priority <= 10000))),
    CONSTRAINT network_access_gateways_status_check CHECK ((status = ANY (ARRAY['offline'::text, 'online'::text, 'degraded'::text])))
);


--
-- Name: network_access_grants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_grants (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    subject_id text NOT NULL,
    auth_session_id text NOT NULL,
    device_id text NOT NULL,
    site_id text NOT NULL,
    network_space_id text NOT NULL,
    mode text NOT NULL,
    resource_ids jsonb NOT NULL,
    policy_version bigint NOT NULL,
    status text NOT NULL,
    token_hash text,
    session_id text,
    resource_lease_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    reason_code text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    revoked_at timestamp with time zone,
    created_by text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_access_grants_check CHECK (((expires_at >= (created_at + '00:01:00'::interval)) AND (expires_at <= (created_at + '00:05:00'::interval)))),
    CONSTRAINT network_access_grants_check1 CHECK ((((status = 'issued'::text) AND (token_hash ~ '^sha256:[a-f0-9]{64}$'::text) AND (consumed_at IS NULL) AND (revoked_at IS NULL) AND (session_id IS NULL) AND (jsonb_array_length(resource_lease_ids) = 0)) OR ((status = 'consumed'::text) AND (token_hash IS NULL) AND (consumed_at IS NOT NULL) AND (revoked_at IS NULL) AND (session_id IS NOT NULL) AND (jsonb_array_length(resource_lease_ids) > 0)) OR ((status = 'revoked'::text) AND (token_hash IS NULL) AND (consumed_at IS NULL) AND (revoked_at IS NOT NULL) AND (session_id IS NULL) AND (jsonb_array_length(resource_lease_ids) = 0)) OR ((status = 'expired'::text) AND (token_hash IS NULL) AND (consumed_at IS NULL) AND (revoked_at IS NULL) AND (session_id IS NULL) AND (jsonb_array_length(resource_lease_ids) = 0)))),
    CONSTRAINT network_access_grants_mode_check CHECK ((mode = ANY (ARRAY['internal_ztna'::text, 'external_vpn_ztna'::text, 'external_direct_ztna'::text]))),
    CONSTRAINT network_access_grants_policy_version_check CHECK ((policy_version >= 1)),
    CONSTRAINT network_access_grants_resource_ids_check CHECK (((jsonb_typeof(resource_ids) = 'array'::text) AND ((jsonb_array_length(resource_ids) >= 1) AND (jsonb_array_length(resource_ids) <= 256)))),
    CONSTRAINT network_access_grants_resource_lease_ids_check CHECK (((jsonb_typeof(resource_lease_ids) = 'array'::text) AND (jsonb_array_length(resource_lease_ids) <= 256))),
    CONSTRAINT network_access_grants_status_check CHECK ((status = ANY (ARRAY['issued'::text, 'consumed'::text, 'revoked'::text, 'expired'::text])))
);


--
-- Name: network_access_nas_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_nas_bindings (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    nas_id text NOT NULL,
    runtime_id text NOT NULL,
    site_id text NOT NULL,
    name text NOT NULL,
    status text NOT NULL,
    coa_supported boolean DEFAULT false NOT NULL,
    disconnect_supported boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    access_medium text,
    device_type text,
    ssid text,
    management_address text,
    eap_server_trust jsonb,
    strict_online_qualified boolean DEFAULT false NOT NULL,
    CONSTRAINT network_access_nas_bindings_access_medium_check CHECK (((access_medium IS NULL) OR (access_medium = ANY (ARRAY['wifi'::text, 'wired'::text])))),
    CONSTRAINT network_access_nas_bindings_device_type_check CHECK (((device_type IS NULL) OR (device_type = ANY (ARRAY['wireless_controller'::text, 'access_point'::text, 'switch'::text, 'other'::text])))),
    CONSTRAINT network_access_nas_bindings_management_address_check CHECK (((management_address IS NULL) OR ((char_length(management_address) >= 1) AND (char_length(management_address) <= 255)))),
    CONSTRAINT network_access_nas_bindings_ssid_check CHECK (((ssid IS NULL) OR ((access_medium = 'wifi'::text) AND ((octet_length(ssid) >= 1) AND (octet_length(ssid) <= 32))))),
    CONSTRAINT network_access_nas_bindings_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text])))
);


--
-- Name: network_access_networks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_networks (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    site_id text NOT NULL,
    configuration jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    activated boolean DEFAULT false NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT network_access_networks_configuration_check CHECK ((jsonb_typeof(configuration) = 'object'::text))
);


--
-- Name: network_access_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_policies (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    name text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    priority integer NOT NULL,
    effect text NOT NULL,
    subjects jsonb NOT NULL,
    site_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    resource_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    modes jsonb DEFAULT '[]'::jsonb NOT NULL,
    device_statuses jsonb DEFAULT '[]'::jsonb NOT NULL,
    posture_statuses jsonb DEFAULT '[]'::jsonb NOT NULL,
    access_profile text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    device_management_states jsonb DEFAULT '[]'::jsonb NOT NULL,
    CONSTRAINT network_access_policies_access_profile_check CHECK ((access_profile = ANY (ARRAY['onboarding'::text, 'full'::text, 'restricted'::text, 'quarantine'::text, 'deny'::text]))),
    CONSTRAINT network_access_policies_check CHECK ((((effect = 'deny'::text) AND (access_profile = 'deny'::text)) OR ((effect = 'allow'::text) AND (access_profile <> 'deny'::text)))),
    CONSTRAINT network_access_policies_device_management_states_check CHECK ((jsonb_typeof(device_management_states) = 'array'::text)),
    CONSTRAINT network_access_policies_device_statuses_check CHECK (((jsonb_typeof(device_statuses) = 'array'::text) AND (jsonb_array_length(device_statuses) <= 4))),
    CONSTRAINT network_access_policies_effect_check CHECK ((effect = ANY (ARRAY['allow'::text, 'deny'::text]))),
    CONSTRAINT network_access_policies_modes_check CHECK (((jsonb_typeof(modes) = 'array'::text) AND (jsonb_array_length(modes) <= 5))),
    CONSTRAINT network_access_policies_posture_statuses_check CHECK (((jsonb_typeof(posture_statuses) = 'array'::text) AND (jsonb_array_length(posture_statuses) <= 3))),
    CONSTRAINT network_access_policies_priority_check CHECK (((priority >= 1) AND (priority <= 10000))),
    CONSTRAINT network_access_policies_resource_ids_check CHECK (((jsonb_typeof(resource_ids) = 'array'::text) AND (jsonb_array_length(resource_ids) <= 256))),
    CONSTRAINT network_access_policies_site_ids_check CHECK (((jsonb_typeof(site_ids) = 'array'::text) AND (jsonb_array_length(site_ids) <= 128))),
    CONSTRAINT network_access_policies_subjects_check CHECK ((jsonb_typeof(subjects) = 'object'::text)),
    CONSTRAINT network_access_policies_version_check CHECK ((version >= 1))
);


--
-- Name: network_access_policy_snapshots; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_policy_snapshots (
    policy_version bigint NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    content_hash text NOT NULL,
    policies jsonb NOT NULL,
    protected_resource_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    policy_count integer NOT NULL,
    protected_resource_count integer NOT NULL,
    published_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_access_policy_snapshots_content_hash_check CHECK ((content_hash ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT network_access_policy_snapshots_policies_check CHECK ((jsonb_typeof(policies) = 'array'::text)),
    CONSTRAINT network_access_policy_snapshots_policy_count_check CHECK ((policy_count >= 0)),
    CONSTRAINT network_access_policy_snapshots_protected_resource_count_check CHECK ((protected_resource_count >= 0)),
    CONSTRAINT network_access_policy_snapshots_protected_resource_ids_check CHECK ((jsonb_typeof(protected_resource_ids) = 'array'::text))
);


--
-- Name: network_access_policy_snapshots_policy_version_seq; Type: SEQUENCE; Schema: public; Owner: -
--

CREATE SEQUENCE public.network_access_policy_snapshots_policy_version_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


--
-- Name: network_access_policy_snapshots_policy_version_seq; Type: SEQUENCE OWNED BY; Schema: public; Owner: -
--

ALTER SEQUENCE public.network_access_policy_snapshots_policy_version_seq OWNED BY public.network_access_policy_snapshots.policy_version;


--
-- Name: network_access_resources; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_resources (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    space_id text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    target text NOT NULL,
    protocol text NOT NULL,
    ports jsonb DEFAULT '[]'::jsonb NOT NULL,
    protected boolean DEFAULT false NOT NULL,
    path_mode text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_access_resources_check CHECK (((NOT protected) OR (path_mode <> ALL (ARRAY['site_direct'::text, 'wireguard'::text])))),
    CONSTRAINT network_access_resources_kind_check CHECK ((kind = ANY (ARRAY['cidr'::text, 'ip'::text, 'fqdn'::text, 'wildcard_domain'::text]))),
    CONSTRAINT network_access_resources_path_mode_check CHECK ((path_mode = ANY (ARRAY['automatic'::text, 'site_direct'::text, 'wireguard'::text, 'wireguard_ztna'::text, 'access_proxy'::text]))),
    CONSTRAINT network_access_resources_ports_check CHECK (((jsonb_typeof(ports) = 'array'::text) AND (jsonb_array_length(ports) <= 64))),
    CONSTRAINT network_access_resources_protocol_check CHECK ((protocol = ANY (ARRAY['any'::text, 'tcp'::text, 'udp'::text, 'icmp'::text])))
);


--
-- Name: network_access_site_profile_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_site_profile_bindings (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    site_id text NOT NULL,
    access_profile text NOT NULL,
    vlan_id integer,
    filter_id text,
    session_timeout_seconds integer NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_access_site_profile_bindi_session_timeout_seconds_check CHECK (((session_timeout_seconds >= 1) AND (session_timeout_seconds <= 86400))),
    CONSTRAINT network_access_site_profile_bindings_access_profile_check CHECK ((access_profile = ANY (ARRAY['onboarding'::text, 'full'::text, 'restricted'::text, 'quarantine'::text, 'deny'::text]))),
    CONSTRAINT network_access_site_profile_bindings_vlan_id_check CHECK (((vlan_id >= 1) AND (vlan_id <= 4094)))
);


--
-- Name: network_access_sites; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_sites (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    location text DEFAULT ''::text NOT NULL,
    status text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    device_governance text DEFAULT 'legacy'::text NOT NULL,
    management_issuer_key text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_access_sites_device_governance_check CHECK ((device_governance = ANY (ARRAY['legacy'::text, 'managed_only'::text, 'restricted_unmanaged'::text, 'verified_managed_only'::text]))),
    CONSTRAINT network_access_sites_management_issuer_check CHECK (((device_governance <> 'verified_managed_only'::text) OR (length(management_issuer_key) = 44))),
    CONSTRAINT network_access_sites_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text])))
);


--
-- Name: network_access_spaces; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_access_spaces (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    site_id text NOT NULL,
    name text NOT NULL,
    cidrs jsonb NOT NULL,
    status text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_access_spaces_cidrs_check CHECK (((jsonb_typeof(cidrs) = 'array'::text) AND ((jsonb_array_length(cidrs) >= 1) AND (jsonb_array_length(cidrs) <= 64)))),
    CONSTRAINT network_access_spaces_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text])))
);


--
-- Name: network_eap_credentials; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_eap_credentials (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    id text NOT NULL,
    parent_credential_id text NOT NULL,
    runtime_id text NOT NULL,
    device_id text NOT NULL,
    subject_id text NOT NULL,
    request_id text NOT NULL,
    csr_hash text NOT NULL,
    generation bigint NOT NULL,
    certificate_pem text NOT NULL,
    ca_certificate_pem text NOT NULL,
    certificate_fingerprint text NOT NULL,
    certificate_serial text NOT NULL,
    certificate_authority_key_id text NOT NULL,
    status text NOT NULL,
    not_before timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL,
    activated_at timestamp with time zone,
    revoked_at timestamp with time zone,
    activation_profile_id text DEFAULT ''::text NOT NULL,
    activation_profile_revision text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_eap_credentials_check CHECK ((expires_at > not_before)),
    CONSTRAINT network_eap_credentials_generation_check CHECK ((generation > 0)),
    CONSTRAINT network_eap_credentials_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'active'::text, 'revoked'::text])))
);


--
-- Name: network_endpoint_credential_generations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_credential_generations (
    runtime_id text NOT NULL,
    generation integer NOT NULL,
    status text NOT NULL,
    enrollment_id text,
    credential_id text,
    request_key text NOT NULL,
    control_fingerprint text NOT NULL,
    ingest_fingerprint text NOT NULL,
    control_key_fingerprint text NOT NULL,
    ingest_key_fingerprint text NOT NULL,
    control_serial text NOT NULL,
    ingest_serial text NOT NULL,
    control_authority_key_id text NOT NULL,
    ingest_authority_key_id text NOT NULL,
    not_before timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    overlap_expires_at timestamp with time zone,
    control_confirmed_at timestamp with time zone,
    ingest_confirmed_at timestamp with time zone,
    bundle jsonb NOT NULL,
    CONSTRAINT network_endpoint_credential_gener_control_key_fingerprint_check CHECK ((control_key_fingerprint ~ '^sha256:[0-9a-f]{64}$'::text)),
    CONSTRAINT network_endpoint_credential_genera_ingest_key_fingerprint_check CHECK ((ingest_key_fingerprint ~ '^sha256:[0-9a-f]{64}$'::text)),
    CONSTRAINT network_endpoint_credential_generatio_control_fingerprint_check CHECK ((control_fingerprint ~ '^sha256:[0-9a-f]{64}$'::text)),
    CONSTRAINT network_endpoint_credential_generation_ingest_fingerprint_check CHECK ((ingest_fingerprint ~ '^sha256:[0-9a-f]{64}$'::text)),
    CONSTRAINT network_endpoint_credential_generations_bundle_check CHECK ((jsonb_typeof(bundle) = 'object'::text)),
    CONSTRAINT network_endpoint_credential_generations_check CHECK ((expires_at > not_before)),
    CONSTRAINT network_endpoint_credential_generations_check1 CHECK ((control_key_fingerprint <> ingest_key_fingerprint)),
    CONSTRAINT network_endpoint_credential_generations_check2 CHECK ((control_serial <> ingest_serial)),
    CONSTRAINT network_endpoint_credential_generations_generation_check CHECK ((generation > 0)),
    CONSTRAINT network_endpoint_credential_generations_status_check CHECK ((status = ANY (ARRAY['issued'::text, 'active'::text, 'overlap'::text, 'retired'::text, 'revoked'::text])))
);


--
-- Name: network_endpoint_maintenance_windows; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_maintenance_windows (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    id text NOT NULL,
    device_id text NOT NULL,
    site_id text NOT NULL,
    reason text NOT NULL,
    actor_id text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    ended_at timestamp with time zone
);


--
-- Name: network_endpoint_onboarding_policy; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_onboarding_policy (
    singleton boolean DEFAULT true NOT NULL,
    mode text NOT NULL,
    max_devices_per_user integer NOT NULL,
    auto_approve_team_ids jsonb NOT NULL,
    CONSTRAINT network_endpoint_onboarding_policy_auto_approve_team_ids_check CHECK ((jsonb_typeof(auto_approve_team_ids) = 'array'::text)),
    CONSTRAINT network_endpoint_onboarding_policy_max_devices_per_user_check CHECK (((max_devices_per_user >= 0) AND (max_devices_per_user <= 100))),
    CONSTRAINT network_endpoint_onboarding_policy_mode_check CHECK ((mode = ANY (ARRAY['automatic'::text, 'approval_required'::text, 'disabled'::text]))),
    CONSTRAINT network_endpoint_onboarding_policy_singleton_check CHECK (singleton)
);


--
-- Name: network_endpoint_onboarding_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_onboarding_requests (
    id uuid NOT NULL,
    device_id text NOT NULL,
    user_id uuid NOT NULL,
    session_id text NOT NULL,
    server_origin text NOT NULL,
    runtime_id text NOT NULL,
    binding_digest text NOT NULL,
    idempotency_key text NOT NULL,
    control_key_fingerprint text NOT NULL,
    ingest_key_fingerprint text NOT NULL,
    status text NOT NULL,
    blocked boolean DEFAULT false NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    challenge_digest text,
    authorization_digest text,
    authorization_expires_at timestamp with time zone,
    handoff_user_id uuid,
    CONSTRAINT endpoint_onboarding_handoff_distinct_owner CHECK ((handoff_user_id <> user_id)),
    CONSTRAINT network_endpoint_onboarding_requests_authorization_digest_check CHECK ((authorization_digest ~ '^sha256:[0-9a-f]{64}$'::text)),
    CONSTRAINT network_endpoint_onboarding_requests_challenge_digest_check CHECK ((challenge_digest ~ '^sha256:[0-9a-f]{64}$'::text)),
    CONSTRAINT network_endpoint_onboarding_requests_check CHECK (((NOT blocked) OR (status = 'revoked'::text))),
    CONSTRAINT network_endpoint_onboarding_requests_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'approved'::text, 'issued'::text, 'enrolled'::text, 'rejected'::text, 'revoked'::text, 'removed'::text, 'expired'::text])))
);


--
-- Name: network_endpoint_presence; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_presence (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    device_id text NOT NULL,
    runtime_id text NOT NULL,
    credential_id text NOT NULL,
    boot_id text NOT NULL,
    sequence bigint NOT NULL,
    payload_hash text NOT NULL,
    presence_epoch bigint NOT NULL,
    service_state text NOT NULL,
    ui_state text NOT NULL,
    configuration_version bigint NOT NULL,
    policy_version bigint NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    received_at timestamp with time zone NOT NULL,
    healthy_since timestamp with time zone,
    healthy_samples integer DEFAULT 0 NOT NULL,
    ui_observed_at timestamp with time zone,
    ui_healthy_since timestamp with time zone,
    ui_healthy_samples integer DEFAULT 0 NOT NULL,
    heartbeat_interval_seconds integer NOT NULL,
    ui_lease_subject_id text DEFAULT ''::text NOT NULL,
    ui_lease_epoch text DEFAULT ''::text NOT NULL,
    ui_lease_until timestamp with time zone,
    CONSTRAINT network_endpoint_presence_heartbeat_interval_seconds_check CHECK (((heartbeat_interval_seconds >= 30) AND (heartbeat_interval_seconds <= 300))),
    CONSTRAINT network_endpoint_presence_presence_epoch_check CHECK ((presence_epoch > 0)),
    CONSTRAINT network_endpoint_presence_sequence_check CHECK ((sequence > 0)),
    CONSTRAINT network_endpoint_presence_ui_lease_complete CHECK ((((ui_lease_subject_id = ''::text) AND (ui_lease_epoch = ''::text) AND (ui_lease_until IS NULL)) OR ((ui_lease_subject_id <> ''::text) AND (ui_lease_epoch ~ '^[0-9a-f]{64}$'::text) AND (ui_lease_until IS NOT NULL))))
);


--
-- Name: network_endpoint_presence_boots; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_presence_boots (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    credential_id text NOT NULL,
    boot_id text NOT NULL,
    retired_at timestamp with time zone
);


--
-- Name: network_endpoint_response_epochs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_response_epochs (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    device_id text NOT NULL,
    site_id text NOT NULL,
    epoch bigint NOT NULL,
    CONSTRAINT network_endpoint_response_epochs_epoch_check CHECK ((epoch > 0))
);


--
-- Name: network_endpoint_response_events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_response_events (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    id text NOT NULL,
    policy_id text NOT NULL,
    policy_revision integer NOT NULL,
    device_id text NOT NULL,
    site_id text NOT NULL,
    session_id text NOT NULL,
    revision integer NOT NULL,
    status text NOT NULL,
    restriction_profile text,
    event jsonb NOT NULL,
    notification_policy_id text,
    notification_attempts integer DEFAULT 0 NOT NULL,
    notification_lease_until timestamp with time zone,
    triggered_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    restored_at timestamp with time zone,
    CONSTRAINT network_endpoint_response_events_restriction_profile_check CHECK ((restriction_profile = ANY (ARRAY['restricted'::text, 'quarantine'::text, 'deny'::text]))),
    CONSTRAINT network_endpoint_response_events_revision_check CHECK ((revision > 0))
);


--
-- Name: network_endpoint_response_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_response_policies (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    id text NOT NULL,
    revision integer NOT NULL,
    published_revision integer DEFAULT 0 NOT NULL,
    configuration jsonb NOT NULL,
    published_configuration jsonb,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    published_at timestamp with time zone,
    deleted_at timestamp with time zone,
    CONSTRAINT network_endpoint_response_policies_revision_check CHECK ((revision > 0))
);


--
-- Name: network_endpoint_response_policy_revisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_endpoint_response_policy_revisions (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    policy_id text NOT NULL,
    revision integer NOT NULL,
    configuration jsonb NOT NULL,
    actor_id text NOT NULL,
    created_at timestamp with time zone NOT NULL
);


--
-- Name: network_management_proofs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_management_proofs (
    device_id text NOT NULL,
    site_id text NOT NULL,
    issuer_key text NOT NULL,
    credential_generation integer NOT NULL,
    public_key_fingerprint text NOT NULL,
    sequence bigint NOT NULL,
    management_state text NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT network_management_proofs_check CHECK (((expires_at > observed_at) AND (expires_at <= (observed_at + '00:05:00'::interval)))),
    CONSTRAINT network_management_proofs_credential_generation_check CHECK ((credential_generation > 0)),
    CONSTRAINT network_management_proofs_management_state_check CHECK ((management_state = ANY (ARRAY['managed'::text, 'unmanaged'::text]))),
    CONSTRAINT network_management_proofs_sequence_check CHECK ((sequence > 0))
);


--
-- Name: network_mihomo_profiles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_mihomo_profiles (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    device_id text NOT NULL,
    name text NOT NULL,
    mode text NOT NULL,
    status text NOT NULL,
    subscription_url_ciphertext text,
    revision bigint DEFAULT 1 NOT NULL,
    mixed_port integer NOT NULL,
    controller_port integer NOT NULL,
    dns_mode text NOT NULL,
    fake_ip_range cidr,
    selector_group text NOT NULL,
    selected_proxy text,
    bypass_cidrs jsonb DEFAULT '[]'::jsonb NOT NULL,
    bypass_hosts jsonb DEFAULT '[]'::jsonb NOT NULL,
    fail_closed boolean NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    source_type text,
    manual_node_ciphertext text,
    delivery_mode text DEFAULT 'direct_subscription'::text NOT NULL,
    bundle_id text DEFAULT ''::text NOT NULL,
    org_revision bigint DEFAULT 0 NOT NULL,
    source_revision bigint DEFAULT 0 NOT NULL,
    CONSTRAINT network_mihomo_profiles_bypass_cidrs_check CHECK ((jsonb_typeof(bypass_cidrs) = 'array'::text)),
    CONSTRAINT network_mihomo_profiles_bypass_hosts_check CHECK ((jsonb_typeof(bypass_hosts) = 'array'::text)),
    CONSTRAINT network_mihomo_profiles_check CHECK ((mixed_port <> controller_port)),
    CONSTRAINT network_mihomo_profiles_check1 CHECK ((((dns_mode = 'fake_ip'::text) AND (fake_ip_range IS NOT NULL)) OR ((dns_mode = 'disabled'::text) AND (fake_ip_range IS NULL)))),
    CONSTRAINT network_mihomo_profiles_controller_port_check CHECK (((controller_port >= 1) AND (controller_port <= 65535))),
    CONSTRAINT network_mihomo_profiles_delivery_mode_check CHECK ((delivery_mode = ANY (ARRAY['direct_subscription'::text, 'mapped_nodes'::text, 'gateway'::text]))),
    CONSTRAINT network_mihomo_profiles_dns_mode_check CHECK ((dns_mode = ANY (ARRAY['disabled'::text, 'fake_ip'::text]))),
    CONSTRAINT network_mihomo_profiles_mixed_port_check CHECK (((mixed_port >= 1) AND (mixed_port <= 65535))),
    CONSTRAINT network_mihomo_profiles_mode_check CHECK ((mode = ANY (ARRAY['managed_follow'::text, 'app_subscription'::text]))),
    CONSTRAINT network_mihomo_profiles_name_check CHECK (((length(name) >= 1) AND (length(name) <= 200))),
    CONSTRAINT network_mihomo_profiles_revision_check CHECK ((revision >= 1)),
    CONSTRAINT network_mihomo_profiles_selector_group_check CHECK (((length(selector_group) >= 1) AND (length(selector_group) <= 128))),
    CONSTRAINT network_mihomo_profiles_source_check CHECK ((((bundle_id <> ''::text) AND (mode = 'managed_follow'::text) AND (source_type IS NULL) AND (subscription_url_ciphertext IS NULL) AND (manual_node_ciphertext IS NULL) AND fail_closed AND (source_revision > 0) AND (org_revision >= 0)) OR ((bundle_id = ''::text) AND (delivery_mode = 'direct_subscription'::text) AND (((mode = 'managed_follow'::text) AND (source_type = 'managed_subscription'::text) AND (subscription_url_ciphertext IS NOT NULL) AND (manual_node_ciphertext IS NULL) AND (selected_proxy IS NOT NULL) AND fail_closed) OR ((mode = 'managed_follow'::text) AND (source_type = 'manual_node'::text) AND (subscription_url_ciphertext IS NULL) AND (manual_node_ciphertext IS NOT NULL) AND (selected_proxy IS NULL) AND fail_closed) OR ((mode = 'app_subscription'::text) AND (source_type IS NULL) AND (subscription_url_ciphertext IS NULL) AND (manual_node_ciphertext IS NULL) AND (selected_proxy IS NULL)))))),
    CONSTRAINT network_mihomo_profiles_source_type_check CHECK (((source_type IS NULL) OR (source_type = ANY (ARRAY['managed_subscription'::text, 'manual_node'::text])))),
    CONSTRAINT network_mihomo_profiles_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text])))
);


--
-- Name: network_nas_accounting_epochs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_nas_accounting_epochs (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    runtime_id text NOT NULL,
    nas_id text NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    received_at timestamp with time zone NOT NULL,
    status text NOT NULL
);


--
-- Name: network_nas_authorizations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_nas_authorizations (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    runtime_id text NOT NULL,
    request_id text NOT NULL,
    request_hash text NOT NULL,
    nas_id text NOT NULL,
    subject_id text NOT NULL,
    device_id text NOT NULL,
    authentication_method text NOT NULL,
    session_id text NOT NULL,
    decision text NOT NULL,
    access_profile text NOT NULL,
    policy_version bigint NOT NULL,
    reason_code text NOT NULL,
    radius_attributes jsonb,
    valid_until timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    credential_id text,
    station_id text,
    admission_inputs_hash text DEFAULT ''::text NOT NULL,
    decision_attribute_version text DEFAULT ''::text NOT NULL,
    access_network_id text DEFAULT ''::text NOT NULL,
    admission_binding_id text DEFAULT ''::text NOT NULL,
    called_station_id text DEFAULT ''::text NOT NULL,
    nas_port_id text DEFAULT ''::text NOT NULL,
    nas_port bigint,
    outer_identity text DEFAULT ''::text NOT NULL,
    strict_ui_epoch text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_nas_authorizations_access_profile_check CHECK ((access_profile = ANY (ARRAY['onboarding'::text, 'full'::text, 'restricted'::text, 'quarantine'::text, 'deny'::text]))),
    CONSTRAINT network_nas_authorizations_authentication_method_check CHECK ((authentication_method = ANY (ARRAY['eap-tls'::text, 'password-compatible'::text, 'eap-ttls-pap'::text]))),
    CONSTRAINT network_nas_authorizations_check CHECK ((valid_until > created_at)),
    CONSTRAINT network_nas_authorizations_check1 CHECK ((((decision = 'allow'::text) AND (access_profile <> 'deny'::text) AND (radius_attributes IS NOT NULL)) OR ((decision = 'deny'::text) AND (access_profile = 'deny'::text) AND (radius_attributes IS NULL)))),
    CONSTRAINT network_nas_authorizations_decision_check CHECK ((decision = ANY (ARRAY['allow'::text, 'deny'::text]))),
    CONSTRAINT network_nas_authorizations_nas_port_check CHECK (((nas_port >= 0) AND (nas_port <= '4294967295'::bigint))),
    CONSTRAINT network_nas_authorizations_policy_version_check CHECK ((policy_version >= 1)),
    CONSTRAINT network_nas_authorizations_radius_attributes_check CHECK (((radius_attributes IS NULL) OR (jsonb_typeof(radius_attributes) = 'object'::text))),
    CONSTRAINT network_nas_authorizations_request_hash_check CHECK ((request_hash ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT network_nas_authorizations_strict_ui_epoch_format CHECK (((strict_ui_epoch = ''::text) OR (strict_ui_epoch ~ '^[0-9a-f]{64}$'::text)))
);


--
-- Name: network_nas_session_commands; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_nas_session_commands (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    session_id text NOT NULL,
    runtime_id text NOT NULL,
    nas_id text NOT NULL,
    action text NOT NULL,
    target_access_profile text NOT NULL,
    policy_version bigint NOT NULL,
    status text NOT NULL,
    reason_code text NOT NULL,
    plan_hash text NOT NULL,
    radius_attributes jsonb,
    effective_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    delivered_at timestamp with time zone,
    completed_at timestamp with time zone,
    result_reason_code text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    response_event_id text,
    response_epoch bigint DEFAULT 0 NOT NULL,
    CONSTRAINT network_nas_session_commands_action_check CHECK ((action = ANY (ARRAY['coa'::text, 'disconnect'::text]))),
    CONSTRAINT network_nas_session_commands_check CHECK ((expires_at > created_at)),
    CONSTRAINT network_nas_session_commands_check1 CHECK ((((action = 'coa'::text) AND (radius_attributes IS NOT NULL) AND (jsonb_typeof(radius_attributes) = 'object'::text)) OR ((action = 'disconnect'::text) AND (radius_attributes IS NULL)))),
    CONSTRAINT network_nas_session_commands_plan_hash_check CHECK ((plan_hash ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT network_nas_session_commands_policy_version_check CHECK ((policy_version >= 1)),
    CONSTRAINT network_nas_session_commands_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'delivered'::text, 'applied'::text, 'rejected'::text, 'unsupported'::text, 'timed-out'::text, 'expired'::text]))),
    CONSTRAINT network_nas_session_commands_target_access_profile_check CHECK ((target_access_profile = ANY (ARRAY['onboarding'::text, 'full'::text, 'restricted'::text, 'quarantine'::text, 'deny'::text])))
);


--
-- Name: network_nas_session_evidence; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_nas_session_evidence (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    session_id text NOT NULL,
    runtime_id text NOT NULL,
    nas_id text NOT NULL,
    credential_id text NOT NULL,
    subject_id text NOT NULL,
    device_id text NOT NULL,
    station_id text NOT NULL,
    accounting_session_id text NOT NULL,
    state text NOT NULL,
    started_at timestamp with time zone,
    stopped_at timestamp with time zone,
    observed_at timestamp with time zone NOT NULL,
    received_at timestamp with time zone NOT NULL,
    last_status text NOT NULL,
    last_session_seconds bigint NOT NULL,
    observed_vlan_id integer,
    observed_filter_id text,
    nas_port_id text,
    accounting_epoch timestamp with time zone NOT NULL,
    input_octets bigint DEFAULT 0 NOT NULL,
    output_octets bigint DEFAULT 0 NOT NULL,
    CONSTRAINT network_nas_session_evidence_input_octets_check CHECK ((input_octets >= 0)),
    CONSTRAINT network_nas_session_evidence_output_octets_check CHECK ((output_octets >= 0))
);


--
-- Name: network_password_budgets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_password_budgets (
    bucket_hash text NOT NULL,
    window_start timestamp with time zone NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    failures integer DEFAULT 0 NOT NULL,
    locked_until timestamp with time zone,
    active_attempt_id text,
    active_until timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT network_password_budgets_attempts_check CHECK ((attempts >= 0)),
    CONSTRAINT network_password_budgets_bucket_hash_check CHECK ((bucket_hash ~ '^[a-f0-9]{64}$'::text)),
    CONSTRAINT network_password_budgets_failures_check CHECK ((failures >= 0))
);


--
-- Name: network_password_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_password_receipts (
    token_hash text NOT NULL,
    runtime_id text NOT NULL,
    nas_id text NOT NULL,
    site_id text NOT NULL,
    station_id text NOT NULL,
    subject_id uuid NOT NULL,
    password_updated_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    authorization_request_id text,
    consumed_at timestamp with time zone,
    CONSTRAINT network_password_receipts_check CHECK (((expires_at > created_at) AND (expires_at <= (created_at + '00:00:30'::interval)))),
    CONSTRAINT network_password_receipts_token_hash_check CHECK ((token_hash ~ '^[a-f0-9]{64}$'::text))
);


--
-- Name: network_password_stations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_password_stations (
    device_id text NOT NULL,
    runtime_id text NOT NULL,
    nas_id text NOT NULL,
    site_id text NOT NULL,
    station_id text NOT NULL,
    subject_id uuid NOT NULL
);


--
-- Name: network_proxy_bundles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_bundles (
    instance_id text NOT NULL,
    bundle_id text NOT NULL,
    revision bigint NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    record jsonb NOT NULL,
    CONSTRAINT network_proxy_bundles_revision_check CHECK ((revision > 0))
);


--
-- Name: network_proxy_close_commands; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_close_commands (
    id text NOT NULL,
    instance_id text NOT NULL,
    connection_id text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    reason_code text DEFAULT ''::text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_by text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    process_epoch text DEFAULT ''::text NOT NULL,
    caller_input jsonb,
    CONSTRAINT network_proxy_close_commands_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'closed'::text, 'not-found'::text, 'failed'::text, 'expired'::text])))
);


--
-- Name: network_proxy_configuration_history; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_configuration_history (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    instance_id text NOT NULL,
    revision bigint NOT NULL,
    content_encrypted text NOT NULL,
    content_hash text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    CONSTRAINT network_proxy_configuration_history_revision_check CHECK ((revision > 0))
);


--
-- Name: network_proxy_connections; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_connections (
    instance_id text NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    connections jsonb NOT NULL,
    process_epoch text DEFAULT ''::text NOT NULL,
    sample_sequence bigint DEFAULT 0 NOT NULL,
    total_active integer,
    CONSTRAINT network_proxy_connections_connections_check CHECK (((jsonb_typeof(connections) = 'array'::text) AND (jsonb_array_length(connections) <= 200)))
);


--
-- Name: network_proxy_credential_scopes; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_credential_scopes (
    identity_key text NOT NULL,
    node_ids jsonb NOT NULL,
    CONSTRAINT network_proxy_credential_scopes_node_ids_check CHECK ((jsonb_typeof(node_ids) = 'array'::text))
);


--
-- Name: network_proxy_deployment_instances; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_deployment_instances (
    proxy_id text NOT NULL,
    instance_id text NOT NULL,
    record jsonb NOT NULL
);


--
-- Name: network_proxy_deployment_members; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_deployment_members (
    runtime_id text NOT NULL,
    proxy_id text NOT NULL,
    instance_id text NOT NULL,
    ordinal integer NOT NULL,
    CONSTRAINT network_proxy_deployment_members_ordinal_check CHECK ((ordinal >= 0))
);


--
-- Name: network_proxy_deployment_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_deployment_requests (
    proxy_id text NOT NULL,
    request_id text NOT NULL,
    fingerprint text NOT NULL,
    response jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: network_proxy_deployments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_deployments (
    proxy_id text NOT NULL,
    slot_id text NOT NULL,
    generation bigint NOT NULL,
    state jsonb NOT NULL,
    owner_epoch bigint NOT NULL,
    member_set_hash text NOT NULL,
    members jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_proxy_deployments_generation_check CHECK ((generation > 0)),
    CONSTRAINT network_proxy_deployments_members_check CHECK ((jsonb_typeof(members) = 'array'::text))
);


--
-- Name: network_proxy_desired_batch_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_desired_batch_receipts (
    publication_id text NOT NULL,
    intent_hash text NOT NULL,
    receipt jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL
);


--
-- Name: network_proxy_employee_credentials; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_employee_credentials (
    id text NOT NULL,
    instance_id text NOT NULL,
    bundle_id text NOT NULL,
    renewal_key text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    record jsonb NOT NULL
);


--
-- Name: network_proxy_instances; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_instances (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    name text NOT NULL,
    engine text NOT NULL,
    host text DEFAULT ''::text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    desired_revision bigint DEFAULT 0 NOT NULL,
    desired_content_encrypted text DEFAULT ''::text NOT NULL,
    desired_hash text DEFAULT ''::text NOT NULL,
    observed_revision bigint DEFAULT 0 NOT NULL,
    engine_version text DEFAULT ''::text NOT NULL,
    capabilities jsonb DEFAULT '[]'::jsonb NOT NULL,
    health text DEFAULT ''::text NOT NULL,
    reason_code text DEFAULT ''::text NOT NULL,
    last_seen_at timestamp with time zone,
    last_sample_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    binding jsonb,
    desired_protection jsonb,
    observed_policy_version bigint DEFAULT 0 NOT NULL,
    security_restricted boolean DEFAULT false NOT NULL,
    process_epoch text DEFAULT ''::text NOT NULL,
    sample_sequence bigint DEFAULT 0 NOT NULL,
    engine_descriptor jsonb,
    retired_epochs jsonb,
    observed_hash text DEFAULT ''::text NOT NULL,
    bundle_id text DEFAULT ''::text NOT NULL,
    bundle_revision bigint DEFAULT 0 NOT NULL,
    configuration_valid_until timestamp with time zone,
    configuration_lease_revision bigint DEFAULT 0 NOT NULL,
    configuration_lease_hash text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_proxy_binding_object CHECK (((binding IS NULL) OR (jsonb_typeof(binding) = 'object'::text))),
    CONSTRAINT network_proxy_instances_capabilities_check CHECK ((jsonb_typeof(capabilities) = 'array'::text)),
    CONSTRAINT network_proxy_instances_check CHECK (((desired_revision = 0) OR ((desired_content_encrypted <> ''::text) AND (desired_hash ~ '^sha256:[a-f0-9]{64}$'::text)))),
    CONSTRAINT network_proxy_instances_desired_revision_check CHECK ((desired_revision >= 0)),
    CONSTRAINT network_proxy_instances_engine_check CHECK ((engine = ANY (ARRAY['mihomo'::text, 'sing-box'::text, 'v2ray'::text, 'external'::text]))),
    CONSTRAINT network_proxy_instances_health_check CHECK ((health = ANY (ARRAY[''::text, 'healthy'::text, 'degraded'::text, 'unhealthy'::text]))),
    CONSTRAINT network_proxy_instances_name_check CHECK (((length(name) >= 1) AND (length(name) <= 128))),
    CONSTRAINT network_proxy_instances_observed_revision_check CHECK ((observed_revision >= 0)),
    CONSTRAINT network_proxy_observed_policy_version_nonnegative CHECK ((observed_policy_version >= 0)),
    CONSTRAINT network_proxy_protection_object CHECK (((desired_protection IS NULL) OR (jsonb_typeof(desired_protection) = 'object'::text)))
);


--
-- Name: network_proxy_node_invalidations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_node_invalidations (
    instance_id text NOT NULL,
    source_id text NOT NULL,
    node_id text NOT NULL,
    invalidated_source_revision bigint NOT NULL,
    CONSTRAINT network_proxy_node_invalidati_invalidated_source_revision_check CHECK ((invalidated_source_revision > 0))
);


--
-- Name: network_proxy_projection_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_projection_receipts (
    credential_id text NOT NULL,
    profile_id text NOT NULL,
    process_epoch text NOT NULL,
    receipt jsonb NOT NULL
);


--
-- Name: network_proxy_rule_sets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_rule_sets (
    instance_id text NOT NULL,
    owner_id text DEFAULT ''::text NOT NULL,
    revision bigint NOT NULL,
    rules jsonb DEFAULT '[]'::jsonb NOT NULL,
    CONSTRAINT network_proxy_rule_sets_revision_check CHECK ((revision > 0))
);


--
-- Name: network_proxy_runtime_commands; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_runtime_commands (
    id text NOT NULL,
    instance_id text NOT NULL,
    request_id text NOT NULL,
    intent_hash text NOT NULL,
    process_epoch text NOT NULL,
    kind text NOT NULL,
    input jsonb NOT NULL,
    result jsonb,
    status text NOT NULL,
    reason_code text DEFAULT ''::text NOT NULL,
    created_by text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT network_proxy_runtime_commands_check CHECK (((expires_at > created_at) AND (expires_at <= (created_at + '00:00:30'::interval)))),
    CONSTRAINT network_proxy_runtime_commands_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'running'::text, 'succeeded'::text, 'failed'::text, 'unsupported'::text, 'cancelled'::text, 'expired'::text, 'unavailable'::text, 'unknown'::text])))
);


--
-- Name: network_proxy_samples; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_samples (
    instance_id text NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    uptime_seconds bigint NOT NULL,
    upload_total bigint NOT NULL,
    download_total bigint NOT NULL,
    active_connections integer,
    CONSTRAINT network_proxy_samples_active_connections_check CHECK ((active_connections >= 0)),
    CONSTRAINT network_proxy_samples_download_total_check CHECK ((download_total >= 0)),
    CONSTRAINT network_proxy_samples_upload_total_check CHECK ((upload_total >= 0)),
    CONSTRAINT network_proxy_samples_uptime_seconds_check CHECK ((uptime_seconds >= 0))
);


--
-- Name: network_proxy_sources; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_proxy_sources (
    instance_id text NOT NULL,
    source_id text NOT NULL,
    revision bigint NOT NULL,
    public jsonb NOT NULL,
    encrypted_input text NOT NULL,
    encrypted_ir text NOT NULL,
    node_material jsonb DEFAULT '{}'::jsonb NOT NULL,
    deleted_at timestamp with time zone,
    compatibility_floor bigint DEFAULT 1 NOT NULL,
    CONSTRAINT network_proxy_sources_node_material_check CHECK ((jsonb_typeof(node_material) = 'object'::text)),
    CONSTRAINT network_proxy_sources_revision_check CHECK ((revision > 0))
);


--
-- Name: network_radius_members; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_radius_members (
    runtime_id text NOT NULL,
    pool_id text NOT NULL,
    member_id text NOT NULL,
    ordinal integer NOT NULL,
    record jsonb NOT NULL,
    CONSTRAINT network_radius_members_ordinal_check CHECK (((ordinal >= 0) AND (ordinal <= 127))),
    CONSTRAINT network_radius_members_record_check CHECK ((jsonb_typeof(record) = 'object'::text)),
    CONSTRAINT network_radius_members_runtime_id_check CHECK ((runtime_id ~~ 'radius-member:%'::text))
);


--
-- Name: network_radius_pools; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_radius_pools (
    pool_id text NOT NULL,
    site_id text NOT NULL,
    nas_binding_id text NOT NULL,
    logical_runtime_id text NOT NULL,
    slot_id text NOT NULL,
    workload_uid text NOT NULL,
    revision bigint NOT NULL,
    state jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_radius_pools_logical_runtime_id_check CHECK ((logical_runtime_id ~~ 'radius-pool:%'::text)),
    CONSTRAINT network_radius_pools_revision_check CHECK ((revision > 0)),
    CONSTRAINT network_radius_pools_state_check CHECK ((jsonb_typeof(state) = 'object'::text))
);


--
-- Name: network_radius_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_radius_requests (
    scope_id text NOT NULL,
    request_id text NOT NULL,
    fingerprint text NOT NULL,
    response jsonb NOT NULL
);


--
-- Name: network_radius_retired_epochs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_radius_retired_epochs (
    runtime_id text NOT NULL,
    process_epoch text NOT NULL,
    retired_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: network_runtime_configurations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_runtime_configurations (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    runtime_id text NOT NULL,
    configuration_version bigint NOT NULL,
    policy_version bigint NOT NULL,
    desired_payload jsonb NOT NULL,
    desired_hash text NOT NULL,
    valid_until timestamp with time zone NOT NULL,
    apply_status text DEFAULT 'pending'::text NOT NULL,
    readback_hash text,
    reason_code text,
    applied_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_runtime_configurations_apply_status_check CHECK ((apply_status = ANY (ARRAY['pending'::text, 'applied'::text, 'rejected'::text, 'rolled-back'::text]))),
    CONSTRAINT network_runtime_configurations_configuration_version_check CHECK ((configuration_version >= 1)),
    CONSTRAINT network_runtime_configurations_desired_hash_check CHECK ((desired_hash ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT network_runtime_configurations_desired_payload_check CHECK ((jsonb_typeof(desired_payload) = 'object'::text)),
    CONSTRAINT network_runtime_configurations_policy_version_check CHECK ((policy_version >= 1)),
    CONSTRAINT network_runtime_configurations_readback_hash_check CHECK (((readback_hash IS NULL) OR (readback_hash ~ '^sha256:[a-f0-9]{64}$'::text)))
);


--
-- Name: network_runtime_credentials; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_runtime_credentials (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    enrollment_id text NOT NULL,
    runtime_id text NOT NULL,
    runtime_kind text NOT NULL,
    device_id text NOT NULL,
    subject_id text NOT NULL,
    certificate_fingerprint text NOT NULL,
    public_key_fingerprint text NOT NULL,
    certificate_serial text NOT NULL,
    generation integer NOT NULL,
    capabilities jsonb NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    not_before timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone,
    last_control_seen_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    certificate_authority_key_id text DEFAULT ''::text NOT NULL,
    wireguard_public_key text,
    source_token_id text,
    CONSTRAINT network_runtime_credentials_capabilities_check CHECK (((jsonb_typeof(capabilities) = 'array'::text) AND ((jsonb_array_length(capabilities) >= 1) AND (jsonb_array_length(capabilities) <= 32)))),
    CONSTRAINT network_runtime_credentials_certificate_fingerprint_check CHECK ((certificate_fingerprint ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT network_runtime_credentials_check CHECK ((expires_at > not_before)),
    CONSTRAINT network_runtime_credentials_generation_check CHECK ((generation >= 1)),
    CONSTRAINT network_runtime_credentials_public_key_fingerprint_check CHECK ((public_key_fingerprint ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT network_runtime_credentials_runtime_kind_check CHECK ((runtime_kind = ANY (ARRAY['endpoint'::text, 'gateway'::text, 'nas'::text, 'proxy'::text]))),
    CONSTRAINT network_runtime_credentials_status_check CHECK ((status = ANY (ARRAY['active'::text, 'revoked'::text, 'expired'::text]))),
    CONSTRAINT network_runtime_credentials_wireguard_public_key_check CHECK (((wireguard_public_key IS NULL) OR (wireguard_public_key ~ '^[A-Za-z0-9+/]{43}=$'::text)))
);


--
-- Name: network_runtime_enrollments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_runtime_enrollments (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    challenge_id text NOT NULL,
    challenge_hash text NOT NULL,
    runtime_id text NOT NULL,
    runtime_kind text NOT NULL,
    device_id text NOT NULL,
    subject_id text NOT NULL,
    status text DEFAULT 'pending'::text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    revoked_at timestamp with time zone,
    created_by text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    source_token_id text,
    CONSTRAINT network_runtime_enrollments_challenge_hash_check CHECK ((challenge_hash ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT network_runtime_enrollments_runtime_kind_check CHECK ((runtime_kind = ANY (ARRAY['endpoint'::text, 'gateway'::text, 'nas'::text, 'proxy'::text]))),
    CONSTRAINT network_runtime_enrollments_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'consumed'::text, 'revoked'::text])))
);


--
-- Name: network_runtime_leases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_runtime_leases (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    session_id text NOT NULL,
    lease_kind text NOT NULL,
    subject_id text NOT NULL,
    device_id text NOT NULL,
    network_space_id text,
    cidrs jsonb DEFAULT '[]'::jsonb NOT NULL,
    resource_ids jsonb DEFAULT '[]'::jsonb NOT NULL,
    policy_version bigint NOT NULL,
    status text NOT NULL,
    issued_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone,
    revoke_reason text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_runtime_leases_check CHECK ((expires_at > issued_at)),
    CONSTRAINT network_runtime_leases_check1 CHECK ((((lease_kind = 'network'::text) AND (network_space_id IS NOT NULL) AND (jsonb_array_length(cidrs) > 0) AND (jsonb_array_length(resource_ids) = 0)) OR ((lease_kind = 'resource'::text) AND (network_space_id IS NULL) AND (jsonb_array_length(cidrs) = 0) AND (jsonb_array_length(resource_ids) > 0)))),
    CONSTRAINT network_runtime_leases_cidrs_check CHECK (((jsonb_typeof(cidrs) = 'array'::text) AND (jsonb_array_length(cidrs) <= 128))),
    CONSTRAINT network_runtime_leases_lease_kind_check CHECK ((lease_kind = ANY (ARRAY['network'::text, 'resource'::text]))),
    CONSTRAINT network_runtime_leases_policy_version_check CHECK ((policy_version >= 1)),
    CONSTRAINT network_runtime_leases_resource_ids_check CHECK (((jsonb_typeof(resource_ids) = 'array'::text) AND (jsonb_array_length(resource_ids) <= 256))),
    CONSTRAINT network_runtime_leases_status_check CHECK ((status = ANY (ARRAY['issued'::text, 'active'::text, 'revoking'::text, 'revoked'::text, 'expired'::text])))
);


--
-- Name: network_runtime_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_runtime_sessions (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    runtime_id text NOT NULL,
    subject_id text NOT NULL,
    device_id text NOT NULL,
    site_id text,
    mode text NOT NULL,
    access_profile text NOT NULL,
    status text NOT NULL,
    policy_version bigint NOT NULL,
    configuration_version bigint DEFAULT 0 NOT NULL,
    posture_version bigint DEFAULT 0 NOT NULL,
    valid_until timestamp with time zone NOT NULL,
    last_control_seen_at timestamp with time zone,
    revoked_at timestamp with time zone,
    revoke_reason text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    nas_id text,
    authentication_method text,
    gateway_id text,
    vpn_profile_id text,
    vpn_profile_revision integer,
    vpn_decision_id text,
    vpn_selection text,
    admission_floor_profile text DEFAULT ''::text NOT NULL,
    admission_inputs_hash text DEFAULT ''::text NOT NULL,
    admission_radius_attributes jsonb,
    admission_revision bigint DEFAULT 0 NOT NULL,
    admission_command_id text DEFAULT ''::text NOT NULL,
    admission_attempts integer DEFAULT 0 NOT NULL,
    admission_restriction_reason text DEFAULT ''::text NOT NULL,
    CONSTRAINT network_runtime_sessions_access_profile_check CHECK ((access_profile = ANY (ARRAY['onboarding'::text, 'full'::text, 'restricted'::text, 'quarantine'::text, 'deny'::text]))),
    CONSTRAINT network_runtime_sessions_admission_attempts_check CHECK (((admission_attempts >= 0) AND (admission_attempts <= 3))),
    CONSTRAINT network_runtime_sessions_authentication_method_check CHECK (((authentication_method IS NULL) OR (authentication_method = ANY (ARRAY['eap-tls'::text, 'password-compatible'::text, 'eap-ttls-pap'::text])))),
    CONSTRAINT network_runtime_sessions_configuration_version_check CHECK ((configuration_version >= 0)),
    CONSTRAINT network_runtime_sessions_mode_check CHECK ((mode = ANY (ARRAY['internal_direct'::text, 'internal_ztna'::text, 'external_vpn'::text, 'external_vpn_ztna'::text, 'external_direct_ztna'::text]))),
    CONSTRAINT network_runtime_sessions_policy_version_check CHECK ((policy_version >= 1)),
    CONSTRAINT network_runtime_sessions_posture_version_check CHECK ((posture_version >= 0)),
    CONSTRAINT network_runtime_sessions_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'active'::text, 'restricted'::text, 'quarantine'::text, 'revoked'::text, 'expired'::text]))),
    CONSTRAINT network_runtime_sessions_vpn_selection_check CHECK ((vpn_selection = ANY (ARRAY['auto'::text, 'manual'::text])))
);


--
-- Name: network_security_hold_targets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_security_hold_targets (
    hold_id text NOT NULL,
    kind text NOT NULL,
    runtime_id text DEFAULT ''::text NOT NULL,
    session_id text DEFAULT ''::text NOT NULL,
    command_id text DEFAULT ''::text NOT NULL,
    base_version bigint DEFAULT 0 NOT NULL,
    state text NOT NULL
);


--
-- Name: network_security_holds; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_security_holds (
    id text NOT NULL,
    source_event_id text,
    source_type text NOT NULL,
    project_id text,
    subject_id text NOT NULL,
    active boolean NOT NULL,
    revision bigint NOT NULL,
    created_at timestamp with time zone NOT NULL,
    released_at timestamp with time zone,
    released_by text,
    source_transfer_id text,
    destination_id text,
    CONSTRAINT network_security_holds_revision_check CHECK ((revision > 0)),
    CONSTRAINT network_security_holds_source_identity CHECK ((((source_type = 'content_dlp'::text) AND (source_event_id IS NOT NULL) AND (project_id IS NOT NULL) AND (source_transfer_id IS NULL) AND (destination_id IS NULL)) OR ((source_type = 'managed_content'::text) AND (source_transfer_id IS NOT NULL) AND (destination_id IS NOT NULL) AND (source_event_id IS NULL) AND (project_id IS NULL)))),
    CONSTRAINT network_security_holds_source_type_check CHECK ((source_type = ANY (ARRAY['content_dlp'::text, 'managed_content'::text])))
);


--
-- Name: network_site_dns_mappings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_site_dns_mappings (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    resource_id text NOT NULL,
    runtime_id text NOT NULL,
    credential_id text NOT NULL,
    site_id text NOT NULL,
    hostname text NOT NULL,
    addresses jsonb NOT NULL,
    fingerprint text NOT NULL,
    resolvers jsonb NOT NULL,
    policy_version bigint NOT NULL,
    configuration_version bigint NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT network_site_dns_mappings_addresses_check CHECK (((jsonb_typeof(addresses) = 'array'::text) AND ((jsonb_array_length(addresses) >= 1) AND (jsonb_array_length(addresses) <= 32)))),
    CONSTRAINT network_site_dns_mappings_check CHECK (((expires_at > observed_at) AND (expires_at <= (observed_at + '00:05:00'::interval)))),
    CONSTRAINT network_site_dns_mappings_configuration_version_check CHECK ((configuration_version > 0)),
    CONSTRAINT network_site_dns_mappings_policy_version_check CHECK ((policy_version > 0)),
    CONSTRAINT network_site_dns_mappings_resolvers_check CHECK (((jsonb_typeof(resolvers) = 'array'::text) AND ((jsonb_array_length(resolvers) >= 1) AND (jsonb_array_length(resolvers) <= 8))))
);


--
-- Name: network_vpn_connection_intents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_vpn_connection_intents (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    runtime_id text NOT NULL,
    credential_id text NOT NULL,
    subject_id text NOT NULL,
    device_id text NOT NULL,
    auth_session_id text NOT NULL,
    profile_id text NOT NULL,
    profile_revision integer NOT NULL,
    selection_policy_id text NOT NULL,
    selection_policy_revision integer NOT NULL,
    selection text NOT NULL,
    requested_gateway_id text,
    token_hash text,
    status text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone NOT NULL,
    consumed_at timestamp with time zone,
    session_id text,
    request_id text,
    request_hash text,
    managed_result jsonb,
    CONSTRAINT network_vpn_connection_intents_check CHECK (((expires_at > created_at) AND (expires_at <= (created_at + '00:05:00'::interval)))),
    CONSTRAINT network_vpn_connection_intents_check1 CHECK ((((selection = 'auto'::text) AND (requested_gateway_id IS NULL)) OR ((selection = 'manual'::text) AND (requested_gateway_id IS NOT NULL)))),
    CONSTRAINT network_vpn_connection_intents_check2 CHECK ((((status = 'issued'::text) AND (token_hash ~ '^sha256:[a-f0-9]{64}$'::text) AND (consumed_at IS NULL) AND (session_id IS NULL)) OR ((status = 'consumed'::text) AND (token_hash IS NULL) AND (consumed_at IS NOT NULL) AND (session_id IS NOT NULL)) OR ((status = ANY (ARRAY['rejected'::text, 'expired'::text])) AND (token_hash IS NULL) AND (session_id IS NULL)))),
    CONSTRAINT network_vpn_connection_intents_managed_result_check CHECK ((jsonb_typeof(managed_result) = 'object'::text)),
    CONSTRAINT network_vpn_connection_intents_profile_revision_check CHECK ((profile_revision >= 1)),
    CONSTRAINT network_vpn_connection_intents_selection_check CHECK ((selection = ANY (ARRAY['auto'::text, 'manual'::text]))),
    CONSTRAINT network_vpn_connection_intents_selection_policy_revision_check CHECK ((selection_policy_revision >= 1)),
    CONSTRAINT network_vpn_connection_intents_status_check CHECK ((status = ANY (ARRAY['issued'::text, 'consumed'::text, 'rejected'::text, 'expired'::text])))
);


--
-- Name: network_vpn_connection_requests; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_vpn_connection_requests (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    runtime_id text NOT NULL,
    request_id text NOT NULL,
    request_hash text NOT NULL,
    decision text NOT NULL,
    session_id text,
    gateway_id text,
    result_payload jsonb NOT NULL,
    valid_until timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_vpn_connection_requests_check CHECK ((valid_until > created_at)),
    CONSTRAINT network_vpn_connection_requests_check1 CHECK ((((decision = 'allow'::text) AND (session_id IS NOT NULL) AND (gateway_id IS NOT NULL)) OR ((decision = 'deny'::text) AND (session_id IS NULL) AND (gateway_id IS NULL)))),
    CONSTRAINT network_vpn_connection_requests_decision_check CHECK ((decision = ANY (ARRAY['allow'::text, 'deny'::text]))),
    CONSTRAINT network_vpn_connection_requests_request_hash_check CHECK ((request_hash ~ '^sha256:[a-f0-9]{64}$'::text)),
    CONSTRAINT network_vpn_connection_requests_result_payload_check CHECK ((jsonb_typeof(result_payload) = 'object'::text))
);


--
-- Name: network_vpn_decisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_vpn_decisions (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    profile_id text NOT NULL,
    site_id text NOT NULL,
    network_space_id text NOT NULL,
    subject_id text NOT NULL,
    device_id text NOT NULL,
    gateway_id text,
    session_id text,
    state text NOT NULL,
    established_at timestamp with time zone,
    payload jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT network_vpn_decisions_payload_check CHECK ((jsonb_typeof(payload) = 'object'::text)),
    CONSTRAINT network_vpn_decisions_state_check CHECK ((state = ANY (ARRAY['selected'::text, 'connecting'::text, 'connected'::text, 'failed'::text, 'disconnected'::text])))
);


--
-- Name: network_vpn_document_revisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_vpn_document_revisions (
    document_id text NOT NULL,
    revision integer NOT NULL,
    configuration jsonb NOT NULL,
    created_at timestamp with time zone NOT NULL,
    created_by text NOT NULL,
    CONSTRAINT network_vpn_document_revisions_configuration_check CHECK ((jsonb_typeof(configuration) = 'object'::text)),
    CONSTRAINT network_vpn_document_revisions_revision_check CHECK ((revision >= 1))
);


--
-- Name: network_vpn_documents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_vpn_documents (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    kind text NOT NULL,
    revision integer NOT NULL,
    published_revision integer DEFAULT 0 NOT NULL,
    configuration jsonb NOT NULL,
    published_configuration jsonb,
    deleted_at timestamp with time zone,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT network_vpn_documents_check CHECK ((published_revision <= revision)),
    CONSTRAINT network_vpn_documents_check1 CHECK ((((published_revision = 0) AND (published_configuration IS NULL)) OR ((published_revision > 0) AND (published_configuration IS NOT NULL)))),
    CONSTRAINT network_vpn_documents_configuration_check CHECK ((jsonb_typeof(configuration) = 'object'::text)),
    CONSTRAINT network_vpn_documents_kind_check CHECK ((kind = ANY (ARRAY['profile'::text, 'selection-policy'::text]))),
    CONSTRAINT network_vpn_documents_published_configuration_check CHECK ((jsonb_typeof(published_configuration) = 'object'::text)),
    CONSTRAINT network_vpn_documents_published_revision_check CHECK ((published_revision >= 0)),
    CONSTRAINT network_vpn_documents_revision_check CHECK ((revision >= 1))
);


--
-- Name: network_vpn_revocations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_vpn_revocations (
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    subject_id text NOT NULL,
    device_id text NOT NULL,
    site_id text NOT NULL,
    session_id text NOT NULL,
    epoch bigint NOT NULL,
    active boolean NOT NULL,
    reason_code text NOT NULL,
    created_by text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    released_by text,
    released_at timestamp with time zone,
    executions jsonb DEFAULT '[]'::jsonb NOT NULL,
    CONSTRAINT network_vpn_revocations_epoch_check CHECK ((epoch > 0)),
    CONSTRAINT network_vpn_revocations_executions_check CHECK ((jsonb_typeof(executions) = 'array'::text))
);


--
-- Name: network_wireguard_peers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_wireguard_peers (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    gateway_id text NOT NULL,
    runtime_id text NOT NULL,
    device_id text NOT NULL,
    session_id text NOT NULL,
    public_key text NOT NULL,
    overlay_address inet NOT NULL,
    status text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    revoked_at timestamp with time zone,
    revoke_reason text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_wireguard_peers_check CHECK ((expires_at > created_at)),
    CONSTRAINT network_wireguard_peers_overlay_address_check CHECK ((((family(overlay_address) = 4) AND (masklen(overlay_address) = 32)) OR ((family(overlay_address) = 6) AND (masklen(overlay_address) = 128)))),
    CONSTRAINT network_wireguard_peers_public_key_check CHECK ((public_key ~ '^[A-Za-z0-9+/]{43}=$'::text)),
    CONSTRAINT network_wireguard_peers_status_check CHECK ((status = ANY (ARRAY['active'::text, 'revoked'::text, 'expired'::text])))
);


--
-- Name: network_workload_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.network_workload_bindings (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    service_account_id text NOT NULL,
    runtime_id text NOT NULL,
    device_id text NOT NULL,
    site_id text NOT NULL,
    network_space_id text NOT NULL,
    resource_ids jsonb NOT NULL,
    enabled boolean NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    revision integer NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT network_workload_bindings_resource_ids_check CHECK (((jsonb_typeof(resource_ids) = 'array'::text) AND ((jsonb_array_length(resource_ids) >= 1) AND (jsonb_array_length(resource_ids) <= 256)))),
    CONSTRAINT network_workload_bindings_revision_check CHECK ((revision > 0))
);


--
-- Name: notification_channels; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.notification_channels (
    id text NOT NULL,
    name text NOT NULL,
    channel_type text NOT NULL,
    config json DEFAULT '{}'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: notification_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.notification_policies (
    id text NOT NULL,
    name text NOT NULL,
    matchers json DEFAULT '{}'::json NOT NULL,
    processor_chain json DEFAULT '[]'::json NOT NULL,
    channel_refs json DEFAULT '[]'::json NOT NULL,
    oncall_ref text,
    send_resolved boolean DEFAULT false NOT NULL,
    cooldown_seconds integer DEFAULT 0 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: notification_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.notification_templates (
    id text NOT NULL,
    name text NOT NULL,
    template_type text NOT NULL,
    content_type text NOT NULL,
    body_template text,
    headers json DEFAULT '{}'::json NOT NULL,
    query_params json DEFAULT '{}'::json NOT NULL,
    sample_payload json DEFAULT '{}'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: observability_dashboards; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.observability_dashboards (
    id text NOT NULL,
    name text NOT NULL,
    source text NOT NULL,
    source_schema_version integer DEFAULT 0 NOT NULL,
    data_source_id text DEFAULT ''::text NOT NULL,
    tags jsonb DEFAULT '[]'::jsonb NOT NULL,
    panels jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    source_format text DEFAULT ''::text NOT NULL,
    variables jsonb DEFAULT '[]'::jsonb NOT NULL,
    data_source_bindings jsonb DEFAULT '[]'::jsonb NOT NULL,
    import_warnings jsonb DEFAULT '[]'::jsonb NOT NULL,
    raw_json jsonb,
    CONSTRAINT observability_dashboards_source_check CHECK ((source = 'grafana'::text))
);


--
-- Name: oncall_assignment_rules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oncall_assignment_rules (
    id text NOT NULL,
    name text NOT NULL,
    integration_id text,
    integration_type text,
    business_line_id text,
    alert_category text,
    alert_name text,
    severity text,
    service text,
    role text,
    matchers json DEFAULT '{}'::json NOT NULL,
    target_type text NOT NULL,
    target_ref text NOT NULL,
    route_order integer DEFAULT 100 NOT NULL,
    group_by json DEFAULT '[]'::json NOT NULL,
    priority integer DEFAULT 100 NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: oncall_escalation_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oncall_escalation_policies (
    id text NOT NULL,
    name text NOT NULL,
    steps json DEFAULT '[]'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: oncall_rotations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oncall_rotations (
    id text NOT NULL,
    schedule_id text NOT NULL,
    name text NOT NULL,
    participants json DEFAULT '[]'::json NOT NULL,
    rotation_config json DEFAULT '{}'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: oncall_schedules; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.oncall_schedules (
    id text NOT NULL,
    name text NOT NULL,
    time_zone text,
    description text,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: operation_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.operation_logs (
    id text NOT NULL,
    actor_id text NOT NULL,
    actor_name text,
    operation_type text NOT NULL,
    target_scope json DEFAULT '{}'::json NOT NULL,
    result text NOT NULL,
    summary text,
    request_path text,
    request_method text,
    request_id text,
    source_ip text,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: personal_access_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.personal_access_tokens (
    id text NOT NULL,
    user_id uuid NOT NULL,
    name text NOT NULL,
    token_hash text NOT NULL,
    token_prefix text NOT NULL,
    scopes json DEFAULT '[]'::json NOT NULL,
    permission_keys json DEFAULT '[]'::json NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    expires_at timestamp without time zone,
    last_used_at timestamp without time zone,
    revoked_at timestamp without time zone,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    access_mode text DEFAULT 'standard'::text NOT NULL,
    governed_ai_client_id text DEFAULT ''::text NOT NULL,
    governed_skill_id text DEFAULT ''::text NOT NULL,
    CONSTRAINT chk_personal_access_tokens_access_mode CHECK ((((access_mode = 'standard'::text) AND (governed_ai_client_id = ''::text) AND (governed_skill_id = ''::text)) OR ((access_mode = 'gateway_only'::text) AND (governed_ai_client_id <> ''::text) AND (governed_skill_id <> ''::text))))
);


--
-- Name: personal_announcements; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.personal_announcements (
    id text NOT NULL,
    recipient_user_id uuid NOT NULL,
    title text NOT NULL,
    content text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    read_at timestamp without time zone
);


--
-- Name: platform_conditional_mutation_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.platform_conditional_mutation_receipts (
    id uuid NOT NULL,
    actor_id text NOT NULL,
    key_hash character(64) NOT NULL,
    status text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    deadline_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    finished_at timestamp with time zone,
    encrypted_payload text NOT NULL,
    CONSTRAINT platform_conditional_mutation_receipts_status_check CHECK ((status = ANY (ARRAY['running'::text, 'succeeded'::text, 'unknown'::text])))
);


--
-- Name: platform_pod_executions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.platform_pod_executions (
    id uuid NOT NULL,
    actor_id text NOT NULL,
    key_hash character(64) NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    pod_name text NOT NULL,
    expected_uid text NOT NULL,
    container text NOT NULL,
    status text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    deadline_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    finished_at timestamp with time zone,
    encrypted_payload text NOT NULL,
    CONSTRAINT platform_pod_executions_status_check CHECK ((status = ANY (ARRAY['running'::text, 'succeeded'::text, 'failed'::text, 'timed_out'::text, 'canceled'::text, 'transport_lost'::text, 'unknown'::text])))
);


--
-- Name: platform_pod_terminals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.platform_pod_terminals (
    id uuid NOT NULL,
    actor_id text NOT NULL,
    credential_hash character(64) NOT NULL,
    ticket_hash text NOT NULL,
    status text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    ticket_expires_at timestamp with time zone NOT NULL,
    deadline_at timestamp with time zone NOT NULL,
    closed_at timestamp with time zone,
    encrypted_payload text NOT NULL,
    CONSTRAINT platform_pod_terminals_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'active'::text, 'closing'::text, 'closed'::text, 'expired'::text])))
);


--
-- Name: platform_resource_creation_batches; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.platform_resource_creation_batches (
    id text NOT NULL,
    actor_id text NOT NULL,
    cluster_id text NOT NULL,
    idempotency_key text NOT NULL,
    content_hash text NOT NULL,
    status text DEFAULT 'running'::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    finished_at timestamp with time zone,
    CONSTRAINT platform_resource_creation_batches_content_hash_check CHECK ((content_hash ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT platform_resource_creation_batches_identity_check CHECK (((btrim(actor_id) <> ''::text) AND (btrim(cluster_id) <> ''::text) AND (btrim(idempotency_key) <> ''::text))),
    CONSTRAINT platform_resource_creation_batches_status_check CHECK ((status = ANY (ARRAY['running'::text, 'succeeded'::text, 'failed'::text])))
);


--
-- Name: platform_resource_creation_documents; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.platform_resource_creation_documents (
    batch_id text NOT NULL,
    document_index integer NOT NULL,
    api_version text NOT NULL,
    kind text NOT NULL,
    resource_name text DEFAULT ''::text NOT NULL,
    namespace text DEFAULT ''::text NOT NULL,
    namespaced boolean NOT NULL,
    status text DEFAULT 'not_started'::text NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    error_summary text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    resource_uid text DEFAULT ''::text NOT NULL,
    CONSTRAINT platform_resource_creation_documents_status_check CHECK ((status = ANY (ARRAY['not_started'::text, 'succeeded'::text, 'failed'::text])))
);


--
-- Name: COLUMN platform_resource_creation_documents.resource_uid; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.platform_resource_creation_documents.resource_uid IS 'UID from the original Kubernetes create response; empty means unconfirmed or legacy.';


--
-- Name: plugin_previous_releases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.plugin_previous_releases (
    plugin_id text NOT NULL,
    snapshot jsonb NOT NULL
);


--
-- Name: policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.policies (
    id text NOT NULL,
    name text NOT NULL,
    effect text NOT NULL,
    priority integer DEFAULT 0 NOT NULL,
    subjects json DEFAULT '{}'::json NOT NULL,
    targets json DEFAULT '{}'::json NOT NULL,
    actions json DEFAULT '[]'::json NOT NULL,
    conditions json DEFAULT '{}'::json NOT NULL,
    reason text,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: port_forward_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.port_forward_sessions (
    session_id text NOT NULL,
    cluster_id text NOT NULL,
    namespace text NOT NULL,
    target_kind text NOT NULL,
    target_name text NOT NULL,
    local_port integer NOT NULL,
    remote_port integer NOT NULL,
    status text NOT NULL,
    connection_mode text DEFAULT 'direct'::text NOT NULL,
    last_error text,
    created_by text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: portal_onboarding_progress; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.portal_onboarding_progress (
    user_id character varying(128) NOT NULL,
    dismissed boolean DEFAULT false NOT NULL,
    completed_steps_json jsonb DEFAULT '{}'::jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: projects; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.projects (
    id text NOT NULL,
    team_id text,
    name text NOT NULL,
    slug text NOT NULL,
    environment text,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: registry_connections; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.registry_connections (
    id text NOT NULL,
    name text NOT NULL,
    registry_type text NOT NULL,
    endpoint text NOT NULL,
    namespace text,
    username text,
    secret text,
    insecure boolean DEFAULT false NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: release_bundles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.release_bundles (
    id text NOT NULL,
    application_id text NOT NULL,
    application_environment_id text,
    version text NOT NULL,
    source_type text NOT NULL,
    status text NOT NULL,
    artifact_ref text,
    artifact_digest text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: release_targets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.release_targets (
    id text NOT NULL,
    application_environment_id text NOT NULL,
    cluster_id text,
    namespace text NOT NULL,
    workload_kind text NOT NULL,
    workload_name text NOT NULL,
    container_name text,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    target_kind text DEFAULT 'k8s_workload'::text NOT NULL,
    executor_kind text DEFAULT 'k8s_job_runner'::text NOT NULL,
    group_key text,
    wave_key text,
    region_key text,
    config_ref text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    helm_configuration jsonb,
    docker_configuration jsonb DEFAULT 'null'::jsonb NOT NULL,
    CONSTRAINT release_targets_runtime_identity CHECK ((((executor_kind = 'docker_compose'::text) AND (cluster_id IS NULL) AND (jsonb_typeof(docker_configuration) = 'object'::text)) OR ((executor_kind <> 'docker_compose'::text) AND (cluster_id IS NOT NULL))))
);


--
-- Name: repositories; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.repositories (
    id text NOT NULL,
    name text NOT NULL,
    provider text NOT NULL,
    url text NOT NULL,
    protocol text NOT NULL,
    gitlab_project_id text,
    path text,
    credential_ref text,
    default_branch text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    source_connection_id text,
    provider_repository_id text,
    CONSTRAINT repository_source_mapping_pair CHECK ((((source_connection_id IS NULL) AND (provider_repository_id IS NULL)) OR (((length(source_connection_id) >= 1) AND (length(source_connection_id) <= 200)) AND ((length(provider_repository_id) >= 1) AND (length(provider_repository_id) <= 512)) AND (source_connection_id IS NOT NULL) AND (provider_repository_id IS NOT NULL))))
);


--
-- Name: roles; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.roles (
    id text NOT NULL,
    name text NOT NULL,
    scope text DEFAULT 'system'::text NOT NULL,
    permission_keys json DEFAULT '[]'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: runtime_config_applications; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.runtime_config_applications (
    id text NOT NULL,
    revision_id text NOT NULL,
    version bigint NOT NULL,
    status text NOT NULL,
    items jsonb DEFAULT '[]'::jsonb NOT NULL,
    error text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: runtime_config_revisions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.runtime_config_revisions (
    id text NOT NULL,
    version bigint NOT NULL,
    status text NOT NULL,
    changes jsonb DEFAULT '[]'::jsonb NOT NULL,
    snapshot jsonb DEFAULT '{}'::jsonb NOT NULL,
    actor text NOT NULL,
    reason text,
    rollback_of_revision_id text,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: runtime_config_state; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.runtime_config_state (
    id text NOT NULL,
    version bigint DEFAULT 0 NOT NULL,
    active_revision_id text,
    overrides jsonb DEFAULT '{}'::jsonb NOT NULL,
    updated_by text,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: runtime_slot_owners; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.runtime_slot_owners (
    workload_uid text NOT NULL,
    owner_kind text NOT NULL,
    owner_id text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT runtime_slot_owners_owner_kind_check CHECK ((owner_kind = ANY (ARRAY['proxy'::text, 'outpost'::text, 'radius'::text])))
);


--
-- Name: scope_grants; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scope_grants (
    id text NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    business_line_id text NOT NULL,
    environment_ids json DEFAULT '[]'::json NOT NULL,
    application_ids json DEFAULT '[]'::json NOT NULL,
    role text NOT NULL,
    effect text DEFAULT 'allow'::text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    scope_type text DEFAULT 'legacy'::text NOT NULL,
    cluster_ids json DEFAULT '[]'::json NOT NULL,
    namespaces json DEFAULT '[]'::json NOT NULL,
    namespace_selector text DEFAULT ''::text NOT NULL,
    resource_groups json DEFAULT '[]'::json NOT NULL,
    resource_kinds json DEFAULT '[]'::json NOT NULL,
    CONSTRAINT scope_grants_scope_type_check CHECK ((scope_type = ANY (ARRAY['legacy'::text, 'delivery'::text, 'platform'::text])))
);


--
-- Name: secret_leases; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.secret_leases (
    id text NOT NULL,
    token_hash text NOT NULL,
    agent_id text NOT NULL,
    subject_type text NOT NULL,
    subject_id text NOT NULL,
    target_type text NOT NULL,
    target_ref text NOT NULL,
    secret_refs json NOT NULL,
    principal json NOT NULL,
    expires_at timestamp without time zone NOT NULL,
    redeemed_at timestamp without time zone,
    revoked_at timestamp without time zone,
    created_at timestamp without time zone NOT NULL,
    purpose text DEFAULT ''::text NOT NULL,
    CONSTRAINT secret_leases_subject_type_check CHECK ((subject_type = ANY (ARRAY['execution_task'::text, 'agent_run'::text, 'vm_ssh_session'::text])))
);


--
-- Name: secret_versions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.secret_versions (
    secret_id text NOT NULL,
    version integer NOT NULL,
    ciphertext text,
    status text NOT NULL,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    revoked_at timestamp without time zone,
    source_type text DEFAULT 'local'::text NOT NULL,
    vault_mount text,
    vault_path text,
    vault_key text,
    vault_version integer,
    kind text DEFAULT 'opaque'::text NOT NULL,
    public_key jsonb,
    CONSTRAINT secret_versions_kind_check CHECK ((kind = ANY (ARRAY['opaque'::text, 'ssh_keypair'::text, 'ssh_public_key'::text, 'ssh_password'::text]))),
    CONSTRAINT secret_versions_source_check CHECK ((((source_type = 'local'::text) AND (ciphertext IS NOT NULL) AND (vault_mount IS NULL) AND (vault_path IS NULL) AND (vault_key IS NULL) AND (vault_version IS NULL)) OR ((source_type = 'vault_kv2'::text) AND (ciphertext IS NULL) AND (vault_mount IS NOT NULL) AND (vault_path IS NOT NULL) AND (vault_key IS NOT NULL) AND (vault_version > 0)))),
    CONSTRAINT secret_versions_status_check CHECK ((status = ANY (ARRAY['active'::text, 'revoked'::text]))),
    CONSTRAINT secret_versions_version_check CHECK ((version > 0))
);


--
-- Name: secrets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.secrets (
    id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    scope_type text NOT NULL,
    scope_id text NOT NULL,
    status text NOT NULL,
    current_version integer NOT NULL,
    bindings jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    kind text DEFAULT 'opaque'::text NOT NULL,
    public_key jsonb,
    CONSTRAINT secrets_current_version_check CHECK ((current_version > 0)),
    CONSTRAINT secrets_kind_check CHECK ((kind = ANY (ARRAY['opaque'::text, 'ssh_keypair'::text, 'ssh_public_key'::text, 'ssh_password'::text]))),
    CONSTRAINT secrets_scope_type_check CHECK ((scope_type = ANY (ARRAY['workspace'::text, 'project'::text, 'environment'::text]))),
    CONSTRAINT secrets_status_check CHECK ((status = ANY (ARRAY['active'::text, 'disabled'::text])))
);


--
-- Name: service_account_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.service_account_tokens (
    id text NOT NULL,
    service_account_id text NOT NULL,
    name text NOT NULL,
    token_hash text NOT NULL,
    token_prefix text NOT NULL,
    scopes json DEFAULT '[]'::json NOT NULL,
    permission_keys json DEFAULT '[]'::json NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    expires_at timestamp without time zone,
    last_used_at timestamp without time zone,
    revoked_at timestamp without time zone,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL,
    access_mode text DEFAULT 'standard'::text NOT NULL,
    governed_ai_client_id text DEFAULT ''::text NOT NULL,
    governed_skill_id text DEFAULT ''::text NOT NULL,
    CONSTRAINT chk_service_account_tokens_access_mode CHECK ((((access_mode = 'standard'::text) AND (governed_ai_client_id = ''::text) AND (governed_skill_id = ''::text)) OR ((access_mode = 'gateway_only'::text) AND (governed_ai_client_id <> ''::text) AND (governed_skill_id <> ''::text))))
);


--
-- Name: service_accounts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.service_accounts (
    id text NOT NULL,
    name text NOT NULL,
    description text,
    status text DEFAULT 'active'::text NOT NULL,
    owner_user_id uuid,
    role_ids json DEFAULT '[]'::json NOT NULL,
    team_ids json DEFAULT '[]'::json NOT NULL,
    scope_grant_ids json DEFAULT '[]'::json NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_by text NOT NULL,
    created_at timestamp without time zone NOT NULL,
    updated_at timestamp without time zone NOT NULL
);


--
-- Name: sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.sessions (
    id text NOT NULL,
    user_id uuid NOT NULL,
    refresh_token_id text NOT NULL,
    provider_type text NOT NULL,
    status text DEFAULT 'active'::text NOT NULL,
    expires_at timestamp without time zone NOT NULL,
    authenticated_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp without time zone,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    authz_version bigint DEFAULT 1 NOT NULL,
    access_mode text DEFAULT 'standard'::text NOT NULL,
    governed_ai_client_id text DEFAULT ''::text NOT NULL,
    governed_skill_id text DEFAULT ''::text NOT NULL,
    CONSTRAINT chk_sessions_access_mode CHECK ((((access_mode = 'standard'::text) AND (governed_ai_client_id = ''::text) AND (governed_skill_id = ''::text)) OR ((access_mode = 'gateway_only'::text) AND (governed_ai_client_id <> ''::text) AND (governed_skill_id <> ''::text))))
);


--
-- Name: software_packages; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.software_packages (
    id text NOT NULL,
    tenant_id text DEFAULT 'default'::text NOT NULL,
    workspace_id text DEFAULT 'default'::text NOT NULL,
    software_id text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    publisher text NOT NULL,
    category text DEFAULT ''::text NOT NULL,
    version text NOT NULL,
    platform text NOT NULL,
    arch text NOT NULL,
    file_name text NOT NULL,
    storage_integration_id text NOT NULL,
    object_key text NOT NULL,
    size_bytes bigint NOT NULL,
    sha256 text NOT NULL,
    visibility text DEFAULT 'workspace'::text NOT NULL,
    status text DEFAULT 'ready'::text NOT NULL,
    created_by text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    download_count bigint DEFAULT 0 NOT NULL,
    CONSTRAINT software_packages_download_count_check CHECK ((download_count >= 0)),
    CONSTRAINT software_packages_sha256_check CHECK ((sha256 ~ '^[0-9a-f]{64}$'::text)),
    CONSTRAINT software_packages_size_bytes_check CHECK (((size_bytes > 0) AND (size_bytes <= '4294967296'::bigint))),
    CONSTRAINT software_packages_status_check CHECK ((status = ANY (ARRAY['ready'::text, 'quarantined'::text, 'deleted'::text]))),
    CONSTRAINT software_packages_visibility_check CHECK ((visibility = ANY (ARRAY['workspace'::text, 'tenant'::text, 'restricted'::text])))
);


--
-- Name: space_map_activity; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.space_map_activity (
    user_id character varying(128) NOT NULL,
    last_foreground_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: space_map_floors; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.space_map_floors (
    id text NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    width double precision NOT NULL,
    depth double precision NOT NULL,
    version integer NOT NULL,
    placements jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT space_map_floors_depth_check CHECK ((depth > (0)::double precision)),
    CONSTRAINT space_map_floors_id_check CHECK ((id ~ '^[A-Za-z0-9_-]{1,128}$'::text)),
    CONSTRAINT space_map_floors_kind_check CHECK ((kind = ANY (ARRAY['office'::text, 'machine_room'::text]))),
    CONSTRAINT space_map_floors_name_check CHECK (((char_length(btrim(name)) >= 1) AND (char_length(btrim(name)) <= 120))),
    CONSTRAINT space_map_floors_placements_check CHECK ((jsonb_typeof(placements) = 'array'::text)),
    CONSTRAINT space_map_floors_version_check CHECK ((version > 0)),
    CONSTRAINT space_map_floors_width_check CHECK ((width > (0)::double precision))
);


--
-- Name: system_integration_credentials; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.system_integration_credentials (
    integration_id text NOT NULL,
    credential_key text NOT NULL,
    value_encrypted text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: system_integrations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.system_integrations (
    id text NOT NULL,
    category text NOT NULL,
    provider_type text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    configuration jsonb DEFAULT '{}'::jsonb NOT NULL,
    health_status text DEFAULT 'unknown'::text NOT NULL,
    last_checked_at timestamp with time zone,
    last_error text DEFAULT ''::text NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    created_by text DEFAULT ''::text NOT NULL,
    updated_by text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT system_integrations_health_status_check CHECK ((health_status = ANY (ARRAY['unknown'::text, 'healthy'::text, 'unhealthy'::text]))),
    CONSTRAINT system_integrations_version_check CHECK ((version >= 1))
);


--
-- Name: teams; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.teams (
    id text NOT NULL,
    name text NOT NULL,
    slug text NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    parent_id text,
    org_path text,
    source text DEFAULT 'local'::text NOT NULL,
    external_id text
);


--
-- Name: template_update_candidates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.template_update_candidates (
    id text NOT NULL,
    preview_id text NOT NULL,
    target_id text NOT NULL,
    frozen jsonb NOT NULL,
    applied_plan_id text DEFAULT ''::text NOT NULL
);


--
-- Name: template_update_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.template_update_policies (
    id text NOT NULL,
    kind text NOT NULL,
    template_id text NOT NULL,
    target_id text NOT NULL,
    application_id text NOT NULL,
    subject_id text NOT NULL,
    token_id text DEFAULT ''::text NOT NULL,
    snapshot jsonb NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    attempt_version bigint DEFAULT 0 NOT NULL,
    attempt_preview_id text DEFAULT ''::text NOT NULL,
    next_check_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT template_update_policies_kind_check CHECK ((kind = ANY (ARRAY['deployment'::text, 'build'::text, 'workflow'::text])))
);


--
-- Name: template_update_previews; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.template_update_previews (
    id text NOT NULL,
    snapshot jsonb NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: user_identities; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_identities (
    id text NOT NULL,
    user_id uuid NOT NULL,
    provider_type text NOT NULL,
    provider_id text NOT NULL,
    provider_user_id text NOT NULL,
    profile json DEFAULT '{}'::json NOT NULL,
    last_login_at timestamp without time zone,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: user_password_credentials; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_password_credentials (
    user_id uuid NOT NULL,
    password_hash text NOT NULL,
    password_updated_at timestamp without time zone DEFAULT now() NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: user_project_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_project_bindings (
    id text NOT NULL,
    user_id uuid NOT NULL,
    project_id text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL
);


--
-- Name: user_role_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_role_bindings (
    id text NOT NULL,
    user_id uuid NOT NULL,
    role_id text NOT NULL,
    scope json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    source text DEFAULT 'local'::text NOT NULL,
    provider_id text
);


--
-- Name: user_team_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.user_team_bindings (
    id text NOT NULL,
    user_id uuid NOT NULL,
    team_id text NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    source text DEFAULT 'local'::text NOT NULL,
    provider_id text
);


--
-- Name: users; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.users (
    id uuid NOT NULL,
    username text NOT NULL,
    email text NOT NULL,
    display_name text,
    status text DEFAULT 'active'::text NOT NULL,
    tags json DEFAULT '[]'::json NOT NULL,
    preferences json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    authz_version bigint DEFAULT 1 NOT NULL
);


--
-- Name: virtualization_capacity_observations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_capacity_observations (
    source_id text NOT NULL,
    observed_at timestamp with time zone NOT NULL
);


--
-- Name: virtualization_capacity_policies; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_capacity_policies (
    source_id text NOT NULL,
    source_confirmed boolean DEFAULT true NOT NULL,
    revision bigint NOT NULL,
    mode text NOT NULL,
    cpu_enabled boolean DEFAULT false NOT NULL,
    cpu_percent integer DEFAULT 100 NOT NULL,
    memory_enabled boolean DEFAULT false NOT NULL,
    memory_percent integer DEFAULT 100 NOT NULL,
    updated_by text NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT virtualization_capacity_policies_check CHECK ((cpu_enabled OR (cpu_percent = 100))),
    CONSTRAINT virtualization_capacity_policies_check1 CHECK ((memory_enabled OR (memory_percent = 100))),
    CONSTRAINT virtualization_capacity_policies_cpu_percent_check CHECK (((cpu_percent >= 100) AND (cpu_percent <= 800))),
    CONSTRAINT virtualization_capacity_policies_memory_percent_check CHECK (((memory_percent >= 100) AND (memory_percent <= 150))),
    CONSTRAINT virtualization_capacity_policies_mode_check CHECK ((mode = ANY (ARRAY['observing'::text, 'enforced'::text]))),
    CONSTRAINT virtualization_capacity_policies_revision_check CHECK ((revision > 0))
);


--
-- Name: virtualization_capacity_reservations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_capacity_reservations (
    task_id text NOT NULL,
    source_id text NOT NULL,
    node_name text NOT NULL,
    namespace text DEFAULT ''::text NOT NULL,
    storage_key text NOT NULL,
    cpu bigint NOT NULL,
    memory_mib bigint NOT NULL,
    disk_gib bigint NOT NULL,
    state text DEFAULT 'reserved'::text NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    policy_revision bigint DEFAULT 0 NOT NULL,
    CONSTRAINT virtualization_capacity_reservations_cpu_check CHECK ((cpu >= 0)),
    CONSTRAINT virtualization_capacity_reservations_disk_gib_check CHECK ((disk_gib >= 0)),
    CONSTRAINT virtualization_capacity_reservations_memory_mib_check CHECK ((memory_mib >= 0)),
    CONSTRAINT virtualization_capacity_reservations_state_check CHECK ((state = ANY (ARRAY['reserved'::text, 'accounted'::text, 'released'::text])))
);


--
-- Name: virtualization_capacity_sources; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_capacity_sources (
    connection_id text NOT NULL,
    source_id text NOT NULL
);


--
-- Name: virtualization_connections; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_connections (
    id text NOT NULL,
    provider text NOT NULL,
    name text NOT NULL,
    endpoint text,
    kubernetes_cluster_id text,
    default_namespace text,
    enabled boolean DEFAULT true NOT NULL,
    verify_tls boolean DEFAULT true NOT NULL,
    encrypted_credential jsonb DEFAULT '{}'::jsonb NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    health jsonb DEFAULT '{}'::jsonb NOT NULL,
    last_synced_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: virtualization_flavors; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_flavors (
    id text NOT NULL,
    provider text NOT NULL,
    connection_id text,
    external_id text NOT NULL,
    name text NOT NULL,
    status text NOT NULL,
    cpu_cores integer DEFAULT 0 NOT NULL,
    memory_mb integer DEFAULT 0 NOT NULL,
    disk_gb integer DEFAULT 0 NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    raw jsonb DEFAULT '{}'::jsonb NOT NULL,
    last_seen_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: virtualization_images; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_images (
    id text NOT NULL,
    provider text NOT NULL,
    connection_id text NOT NULL,
    external_id text NOT NULL,
    name text NOT NULL,
    status text NOT NULL,
    os_type text,
    architecture text,
    size_bytes bigint DEFAULT 0 NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    raw jsonb DEFAULT '{}'::jsonb NOT NULL,
    last_seen_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: virtualization_task_logs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_task_logs (
    id text NOT NULL,
    task_id text NOT NULL,
    log_level text NOT NULL,
    message text NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: virtualization_tasks; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_tasks (
    id text NOT NULL,
    provider text NOT NULL,
    connection_id text,
    vm_id text,
    task_kind text NOT NULL,
    status text NOT NULL,
    requested_by text,
    claimed_by_worker_id text,
    attempt_count integer DEFAULT 0 NOT NULL,
    max_retries integer DEFAULT 1 NOT NULL,
    timeout_seconds integer DEFAULT 1800 NOT NULL,
    payload jsonb DEFAULT '{}'::jsonb NOT NULL,
    result jsonb DEFAULT '{}'::jsonb NOT NULL,
    started_at timestamp with time zone,
    last_heartbeat_at timestamp with time zone,
    finished_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: virtualization_vm_access_bindings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_vm_access_bindings (
    vm_id text NOT NULL,
    revision integer NOT NULL,
    binding jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT virtualization_vm_access_bindings_revision_check CHECK ((revision > 0))
);


--
-- Name: virtualization_vm_ssh_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_vm_ssh_sessions (
    id text NOT NULL,
    vm_id text NOT NULL,
    actor_id text NOT NULL,
    status text NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    session jsonb NOT NULL,
    encrypted_lease text NOT NULL,
    reason text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT virtualization_vm_ssh_sessions_status_check CHECK ((status = ANY (ARRAY['pending'::text, 'active'::text, 'closed'::text, 'revoked'::text, 'unknown'::text])))
);


--
-- Name: virtualization_vms; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_vms (
    id text NOT NULL,
    provider text NOT NULL,
    connection_id text NOT NULL,
    external_id text NOT NULL,
    name text NOT NULL,
    namespace text,
    status text NOT NULL,
    power_state text,
    node_name text,
    image_id text,
    flavor_id text,
    ip_addresses jsonb DEFAULT '[]'::jsonb NOT NULL,
    labels jsonb DEFAULT '{}'::jsonb NOT NULL,
    config jsonb DEFAULT '{}'::jsonb NOT NULL,
    raw jsonb DEFAULT '{}'::jsonb NOT NULL,
    last_seen_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: virtualization_worker_pools; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.virtualization_worker_pools (
    id uuid NOT NULL,
    connection_id text NOT NULL,
    cluster_id text NOT NULL,
    revision bigint NOT NULL,
    spec jsonb NOT NULL,
    identity jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT virtualization_worker_pools_revision_check CHECK ((revision > 0))
);


--
-- Name: workflow_approvals; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workflow_approvals (
    id text NOT NULL,
    workflow_run_id text NOT NULL,
    node_id text NOT NULL,
    action text NOT NULL,
    comment text,
    actor_id text NOT NULL,
    actor_name text,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: workflow_request_receipts; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workflow_request_receipts (
    id uuid NOT NULL,
    actor_id text NOT NULL,
    request_key text NOT NULL,
    input_digest text NOT NULL,
    application_id text NOT NULL,
    binding_id text DEFAULT ''::text NOT NULL,
    run_id text NOT NULL,
    status text DEFAULT 'unknown'::text NOT NULL,
    error_code text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT workflow_request_receipts_input_digest_check CHECK ((length(input_digest) = 64)),
    CONSTRAINT workflow_request_receipts_request_key_check CHECK (((length(request_key) >= 8) AND (length(request_key) <= 128))),
    CONSTRAINT workflow_request_receipts_request_key_check1 CHECK ((request_key ~ '^[A-Za-z0-9._:-]+$'::text)),
    CONSTRAINT workflow_request_receipts_status_check CHECK ((status = ANY (ARRAY['unknown'::text, 'accepted'::text, 'rejected'::text])))
);


--
-- Name: workflow_runs; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workflow_runs (
    id text NOT NULL,
    application_id text NOT NULL,
    workflow_name text NOT NULL,
    cluster_id text,
    namespace text,
    deployment_name text,
    status text NOT NULL,
    steps json DEFAULT '[]'::json NOT NULL,
    metadata json DEFAULT '{}'::json NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    scope text DEFAULT 'application'::text NOT NULL,
    delivery_batch_id text,
    version bigint DEFAULT 1 NOT NULL,
    lease_owner text DEFAULT ''::text NOT NULL,
    lease_until timestamp with time zone,
    fencing_token bigint DEFAULT 0 NOT NULL,
    stop_reason text DEFAULT ''::text NOT NULL,
    stop_summary text DEFAULT ''::text NOT NULL,
    CONSTRAINT workflow_run_scope CHECK ((((scope = 'application'::text) AND (delivery_batch_id IS NULL)) OR ((scope = 'delivery_batch'::text) AND (application_id = ''::text) AND (delivery_batch_id IS NOT NULL)) OR ((scope = 'capability_task'::text) AND (application_id = ''::text) AND (delivery_batch_id IS NULL)))),
    CONSTRAINT workflow_runs_scope_check CHECK ((scope = ANY (ARRAY['application'::text, 'delivery_batch'::text, 'capability_task'::text]))),
    CONSTRAINT workflow_runs_stop_reason_check CHECK ((stop_reason = ANY (ARRAY[''::text, 'user'::text, 'failure'::text]))),
    CONSTRAINT workflow_runs_version_check CHECK ((version > 0))
);


--
-- Name: workflow_templates; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.workflow_templates (
    id text NOT NULL,
    template_key text NOT NULL,
    name text NOT NULL,
    description text,
    category text,
    definition json DEFAULT '{}'::json NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    created_at timestamp without time zone DEFAULT now() NOT NULL,
    updated_at timestamp without time zone DEFAULT now() NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    published_version bigint DEFAULT 0 NOT NULL,
    publication_state text DEFAULT 'draft'::text NOT NULL,
    content_digest text DEFAULT ''::text NOT NULL,
    migration_policy jsonb,
    CONSTRAINT workflow_templates_publication_state_check CHECK ((publication_state = ANY (ARRAY['draft'::text, 'published'::text, 'deprecated'::text]))),
    CONSTRAINT workflow_templates_published_version_check CHECK ((published_version >= 0)),
    CONSTRAINT workflow_templates_revision_check CHECK ((revision > 0))
);


--
-- Name: content_transfer_audit id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.content_transfer_audit ALTER COLUMN id SET DEFAULT nextval('public.content_transfer_audit_id_seq'::regclass);


--
-- Name: endpoint_channel_events id; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.endpoint_channel_events ALTER COLUMN id SET DEFAULT nextval('public.endpoint_channel_events_id_seq'::regclass);


--
-- Name: network_access_policy_snapshots policy_version; Type: DEFAULT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_policy_snapshots ALTER COLUMN policy_version SET DEFAULT nextval('public.network_access_policy_snapshots_policy_version_seq'::regclass);


--
-- Name: ai_access_policies ai_access_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_access_policies
    ADD CONSTRAINT ai_access_policies_pkey PRIMARY KEY (id);


--
-- Name: ai_agent_provider_catalog_state ai_agent_provider_catalog_state_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_provider_catalog_state
    ADD CONSTRAINT ai_agent_provider_catalog_state_pkey PRIMARY KEY (id);


--
-- Name: ai_agent_provider_registry_acks ai_agent_provider_registry_acks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_provider_registry_acks
    ADD CONSTRAINT ai_agent_provider_registry_acks_pkey PRIMARY KEY (runner_id);


--
-- Name: ai_agent_run_events ai_agent_run_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_run_events
    ADD CONSTRAINT ai_agent_run_events_pkey PRIMARY KEY (run_id, sequence);


--
-- Name: ai_agent_run_events ai_agent_run_events_run_id_event_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_run_events
    ADD CONSTRAINT ai_agent_run_events_run_id_event_id_key UNIQUE (run_id, event_id);


--
-- Name: ai_agent_run_steps ai_agent_run_steps_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_run_steps
    ADD CONSTRAINT ai_agent_run_steps_pkey PRIMARY KEY (run_id, sequence);


--
-- Name: ai_agent_runs ai_agent_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_runs
    ADD CONSTRAINT ai_agent_runs_pkey PRIMARY KEY (id);


--
-- Name: ai_analysis_profiles ai_analysis_profiles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_analysis_profiles
    ADD CONSTRAINT ai_analysis_profiles_pkey PRIMARY KEY (id);


--
-- Name: ai_automation_policies ai_automation_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_automation_policies
    ADD CONSTRAINT ai_automation_policies_pkey PRIMARY KEY (id);


--
-- Name: ai_clients ai_clients_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_clients
    ADD CONSTRAINT ai_clients_pkey PRIMARY KEY (id);


--
-- Name: ai_data_sources ai_data_sources_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_data_sources
    ADD CONSTRAINT ai_data_sources_pkey PRIMARY KEY (id);


--
-- Name: ai_environment_leases ai_environment_leases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_environment_leases
    ADD CONSTRAINT ai_environment_leases_pkey PRIMARY KEY (id);


--
-- Name: ai_environment_templates ai_environment_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_environment_templates
    ADD CONSTRAINT ai_environment_templates_pkey PRIMARY KEY (id);


--
-- Name: ai_evaluation_datasets ai_evaluation_datasets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_datasets
    ADD CONSTRAINT ai_evaluation_datasets_pkey PRIMARY KEY (id, version);


--
-- Name: ai_evaluation_executor_profiles ai_evaluation_executor_profiles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_executor_profiles
    ADD CONSTRAINT ai_evaluation_executor_profiles_pkey PRIMARY KEY (id);


--
-- Name: ai_evaluation_feedback_samples ai_evaluation_feedback_samples_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_feedback_samples
    ADD CONSTRAINT ai_evaluation_feedback_samples_pkey PRIMARY KEY (id);


--
-- Name: ai_evaluation_gate_decisions ai_evaluation_gate_decisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_gate_decisions
    ADD CONSTRAINT ai_evaluation_gate_decisions_pkey PRIMARY KEY (id);


--
-- Name: ai_evaluation_gate_policies ai_evaluation_gate_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_gate_policies
    ADD CONSTRAINT ai_evaluation_gate_policies_pkey PRIMARY KEY (id, version);


--
-- Name: ai_evaluation_replay_plans ai_evaluation_replay_plans_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_replay_plans
    ADD CONSTRAINT ai_evaluation_replay_plans_pkey PRIMARY KEY (id);


--
-- Name: ai_evaluation_results ai_evaluation_results_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_results
    ADD CONSTRAINT ai_evaluation_results_pkey PRIMARY KEY (run_id, sample_id);


--
-- Name: ai_evaluation_runs ai_evaluation_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_runs
    ADD CONSTRAINT ai_evaluation_runs_pkey PRIMARY KEY (id);


--
-- Name: ai_evaluation_sample_attempts ai_evaluation_sample_attempts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_sample_attempts
    ADD CONSTRAINT ai_evaluation_sample_attempts_pkey PRIMARY KEY (run_id, sample_id, attempt);


--
-- Name: ai_gateway_approval_requests ai_gateway_approval_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_approval_requests
    ADD CONSTRAINT ai_gateway_approval_requests_pkey PRIMARY KEY (id);


--
-- Name: ai_gateway_audit_logs ai_gateway_audit_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_audit_logs
    ADD CONSTRAINT ai_gateway_audit_logs_pkey PRIMARY KEY (id);


--
-- Name: ai_gateway_llm_cache_entries ai_gateway_llm_cache_entries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_llm_cache_entries
    ADD CONSTRAINT ai_gateway_llm_cache_entries_pkey PRIMARY KEY (id);


--
-- Name: ai_gateway_llm_call_logs ai_gateway_llm_call_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_llm_call_logs
    ADD CONSTRAINT ai_gateway_llm_call_logs_pkey PRIMARY KEY (id);


--
-- Name: ai_gateway_llm_health_events ai_gateway_llm_health_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_llm_health_events
    ADD CONSTRAINT ai_gateway_llm_health_events_pkey PRIMARY KEY (id);


--
-- Name: ai_gateway_llm_model_routes ai_gateway_llm_model_routes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_llm_model_routes
    ADD CONSTRAINT ai_gateway_llm_model_routes_pkey PRIMARY KEY (id);


--
-- Name: ai_gateway_llm_upstreams ai_gateway_llm_upstreams_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_llm_upstreams
    ADD CONSTRAINT ai_gateway_llm_upstreams_pkey PRIMARY KEY (id);


--
-- Name: ai_gateway_rate_limit_counters ai_gateway_rate_limit_counters_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_rate_limit_counters
    ADD CONSTRAINT ai_gateway_rate_limit_counters_pkey PRIMARY KEY (key);


--
-- Name: ai_gateway_rate_limit_states ai_gateway_rate_limit_states_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_rate_limit_states
    ADD CONSTRAINT ai_gateway_rate_limit_states_pkey PRIMARY KEY (key);


--
-- Name: ai_gateway_skill_bindings ai_gateway_skill_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_skill_bindings
    ADD CONSTRAINT ai_gateway_skill_bindings_pkey PRIMARY KEY (id);


--
-- Name: ai_inspection_runs ai_inspection_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_inspection_runs
    ADD CONSTRAINT ai_inspection_runs_pkey PRIMARY KEY (id);


--
-- Name: ai_inspection_tasks ai_inspection_tasks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_inspection_tasks
    ADD CONSTRAINT ai_inspection_tasks_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_bases ai_knowledge_bases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_bases
    ADD CONSTRAINT ai_knowledge_bases_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_chunks ai_knowledge_chunks_document_id_ordinal_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_chunks
    ADD CONSTRAINT ai_knowledge_chunks_document_id_ordinal_key UNIQUE (document_id, ordinal);


--
-- Name: ai_knowledge_chunks ai_knowledge_chunks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_chunks
    ADD CONSTRAINT ai_knowledge_chunks_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_document_versions ai_knowledge_document_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_document_versions
    ADD CONSTRAINT ai_knowledge_document_versions_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_documents ai_knowledge_documents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_documents
    ADD CONSTRAINT ai_knowledge_documents_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_documents ai_knowledge_documents_source_id_external_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_documents
    ADD CONSTRAINT ai_knowledge_documents_source_id_external_id_key UNIQUE (source_id, external_id);


--
-- Name: ai_knowledge_graph_revisions ai_knowledge_graph_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_graph_revisions
    ADD CONSTRAINT ai_knowledge_graph_revisions_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_index_revisions ai_knowledge_index_revisions_knowledge_base_id_revision_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_index_revisions
    ADD CONSTRAINT ai_knowledge_index_revisions_knowledge_base_id_revision_key UNIQUE (knowledge_base_id, revision);


--
-- Name: ai_knowledge_index_revisions ai_knowledge_index_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_index_revisions
    ADD CONSTRAINT ai_knowledge_index_revisions_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_ingestion_document_staging ai_knowledge_ingestion_document_staging_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_ingestion_document_staging
    ADD CONSTRAINT ai_knowledge_ingestion_document_staging_pkey PRIMARY KEY (job_id, document_id);


--
-- Name: ai_knowledge_ingestion_jobs ai_knowledge_ingestion_jobs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_ingestion_jobs
    ADD CONSTRAINT ai_knowledge_ingestion_jobs_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_ingestion_stages ai_knowledge_ingestion_stages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_ingestion_stages
    ADD CONSTRAINT ai_knowledge_ingestion_stages_pkey PRIMARY KEY (job_id, sequence);


--
-- Name: ai_knowledge_sources ai_knowledge_sources_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_sources
    ADD CONSTRAINT ai_knowledge_sources_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_sync_runs ai_knowledge_sync_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_sync_runs
    ADD CONSTRAINT ai_knowledge_sync_runs_pkey PRIMARY KEY (id);


--
-- Name: ai_knowledge_version_chunks ai_knowledge_version_chunks_document_version_id_ordinal_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_version_chunks
    ADD CONSTRAINT ai_knowledge_version_chunks_document_version_id_ordinal_key UNIQUE (document_version_id, ordinal);


--
-- Name: ai_knowledge_version_chunks ai_knowledge_version_chunks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_version_chunks
    ADD CONSTRAINT ai_knowledge_version_chunks_pkey PRIMARY KEY (id);


--
-- Name: ai_memory_backend_banks ai_memory_backend_banks_bank_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_memory_backend_banks
    ADD CONSTRAINT ai_memory_backend_banks_bank_id_key UNIQUE (bank_id);


--
-- Name: ai_memory_backend_banks ai_memory_backend_banks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_memory_backend_banks
    ADD CONSTRAINT ai_memory_backend_banks_pkey PRIMARY KEY (owner_type, owner_id, scope_hash);


--
-- Name: ai_memory_policies ai_memory_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_memory_policies
    ADD CONSTRAINT ai_memory_policies_pkey PRIMARY KEY (id, version);


--
-- Name: ai_memory_records ai_memory_records_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_memory_records
    ADD CONSTRAINT ai_memory_records_pkey PRIMARY KEY (id);


--
-- Name: ai_memory_sync_outbox ai_memory_sync_outbox_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_memory_sync_outbox
    ADD CONSTRAINT ai_memory_sync_outbox_pkey PRIMARY KEY (id);


--
-- Name: ai_memory_sync_outbox ai_memory_sync_outbox_record_id_revision_kind_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_memory_sync_outbox
    ADD CONSTRAINT ai_memory_sync_outbox_record_id_revision_kind_key UNIQUE (record_id, revision, kind);


--
-- Name: ai_messages ai_messages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_messages
    ADD CONSTRAINT ai_messages_pkey PRIMARY KEY (id);


--
-- Name: ai_multi_agent_plans ai_multi_agent_plans_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_multi_agent_plans
    ADD CONSTRAINT ai_multi_agent_plans_pkey PRIMARY KEY (id);


--
-- Name: ai_native_tool_budget ai_native_tool_budget_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_native_tool_budget
    ADD CONSTRAINT ai_native_tool_budget_pkey PRIMARY KEY (run_id);


--
-- Name: ai_personal_agent_access ai_personal_agent_access_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_agent_access
    ADD CONSTRAINT ai_personal_agent_access_pkey PRIMARY KEY (user_id);


--
-- Name: ai_personal_assistants ai_personal_assistants_created_by_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_assistants
    ADD CONSTRAINT ai_personal_assistants_created_by_key UNIQUE (created_by);


--
-- Name: ai_personal_assistants ai_personal_assistants_main_session_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_assistants
    ADD CONSTRAINT ai_personal_assistants_main_session_id_key UNIQUE (main_session_id);


--
-- Name: ai_personal_assistants ai_personal_assistants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_assistants
    ADD CONSTRAINT ai_personal_assistants_pkey PRIMARY KEY (id);


--
-- Name: ai_personal_browser_controls ai_personal_browser_controls_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_browser_controls
    ADD CONSTRAINT ai_personal_browser_controls_pkey PRIMARY KEY (assistant_id);


--
-- Name: ai_personal_commands ai_personal_commands_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_commands
    ADD CONSTRAINT ai_personal_commands_pkey PRIMARY KEY (id);


--
-- Name: ai_personal_environments ai_personal_environments_created_by_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_environments
    ADD CONSTRAINT ai_personal_environments_created_by_key UNIQUE (created_by);


--
-- Name: ai_personal_environments ai_personal_environments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_environments
    ADD CONSTRAINT ai_personal_environments_pkey PRIMARY KEY (assistant_id);


--
-- Name: ai_personal_feed_items ai_personal_feed_items_owner_source_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_feed_items
    ADD CONSTRAINT ai_personal_feed_items_owner_source_key_key UNIQUE (owner, source_key);


--
-- Name: ai_personal_feed_items ai_personal_feed_items_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_feed_items
    ADD CONSTRAINT ai_personal_feed_items_pkey PRIMARY KEY (id);


--
-- Name: ai_personal_feed_settings ai_personal_feed_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_feed_settings
    ADD CONSTRAINT ai_personal_feed_settings_pkey PRIMARY KEY (owner);


--
-- Name: ai_personal_guest_renewals ai_personal_guest_renewals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_guest_renewals
    ADD CONSTRAINT ai_personal_guest_renewals_pkey PRIMARY KEY (request_id);


--
-- Name: ai_personal_guests ai_personal_guests_assistant_id_binding_version_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_guests
    ADD CONSTRAINT ai_personal_guests_assistant_id_binding_version_key UNIQUE (assistant_id, binding_version);


--
-- Name: ai_personal_guests ai_personal_guests_enrollment_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_guests
    ADD CONSTRAINT ai_personal_guests_enrollment_id_key UNIQUE (enrollment_id);


--
-- Name: ai_personal_guests ai_personal_guests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_guests
    ADD CONSTRAINT ai_personal_guests_pkey PRIMARY KEY (binding_id);


--
-- Name: ai_production_operations ai_production_operations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_production_operations
    ADD CONSTRAINT ai_production_operations_pkey PRIMARY KEY (id);


--
-- Name: ai_provider_conformance_runs ai_provider_conformance_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_provider_conformance_runs
    ADD CONSTRAINT ai_provider_conformance_runs_pkey PRIMARY KEY (id);


--
-- Name: ai_provider_rollouts ai_provider_rollouts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_provider_rollouts
    ADD CONSTRAINT ai_provider_rollouts_pkey PRIMARY KEY (id);


--
-- Name: ai_root_cause_runs ai_root_cause_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_root_cause_runs
    ADD CONSTRAINT ai_root_cause_runs_pkey PRIMARY KEY (id);


--
-- Name: ai_runbook_evidence ai_runbook_evidence_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_runbook_evidence
    ADD CONSTRAINT ai_runbook_evidence_pkey PRIMARY KEY (id);


--
-- Name: ai_sessions ai_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_sessions
    ADD CONSTRAINT ai_sessions_pkey PRIMARY KEY (id);


--
-- Name: ai_workbench_runtime_asset_state ai_workbench_runtime_asset_state_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_workbench_runtime_asset_state
    ADD CONSTRAINT ai_workbench_runtime_asset_state_pkey PRIMARY KEY (kind, asset_id, version);


--
-- Name: ai_workbench_runtime_profile_revisions ai_workbench_runtime_profile_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_workbench_runtime_profile_revisions
    ADD CONSTRAINT ai_workbench_runtime_profile_revisions_pkey PRIMARY KEY (profile_id, revision);


--
-- Name: alert_delivery_logs alert_delivery_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_delivery_logs
    ADD CONSTRAINT alert_delivery_logs_pkey PRIMARY KEY (id);


--
-- Name: alert_events alert_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_events
    ADD CONSTRAINT alert_events_pkey PRIMARY KEY (id);


--
-- Name: alert_integrations alert_integrations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_integrations
    ADD CONSTRAINT alert_integrations_pkey PRIMARY KEY (id);


--
-- Name: alert_rule_runs alert_rule_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_rule_runs
    ADD CONSTRAINT alert_rule_runs_pkey PRIMARY KEY (id);


--
-- Name: alert_rules alert_rules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_rules
    ADD CONSTRAINT alert_rules_pkey PRIMARY KEY (id);


--
-- Name: alert_silences alert_silences_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_silences
    ADD CONSTRAINT alert_silences_pkey PRIMARY KEY (id);


--
-- Name: announcement_receipts announcement_receipts_announcement_id_user_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.announcement_receipts
    ADD CONSTRAINT announcement_receipts_announcement_id_user_id_key UNIQUE (announcement_id, user_id);


--
-- Name: announcement_receipts announcement_receipts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.announcement_receipts
    ADD CONSTRAINT announcement_receipts_pkey PRIMARY KEY (id);


--
-- Name: announcements announcements_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.announcements
    ADD CONSTRAINT announcements_pkey PRIMARY KEY (id);


--
-- Name: app_hosting_settings app_hosting_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.app_hosting_settings
    ADD CONSTRAINT app_hosting_settings_pkey PRIMARY KEY (scope_key);


--
-- Name: app_settings app_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.app_settings
    ADD CONSTRAINT app_settings_pkey PRIMARY KEY (setting_key);


--
-- Name: application_build_sources application_build_sources_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_build_sources
    ADD CONSTRAINT application_build_sources_pkey PRIMARY KEY (id);


--
-- Name: application_environments application_environments_application_id_environment_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_environments
    ADD CONSTRAINT application_environments_application_id_environment_id_key UNIQUE (application_id, environment_id);


--
-- Name: application_environments application_environments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_environments
    ADD CONSTRAINT application_environments_pkey PRIMARY KEY (id);


--
-- Name: application_repositories application_repositories_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_repositories
    ADD CONSTRAINT application_repositories_pkey PRIMARY KEY (application_id, repository_id);


--
-- Name: application_service_containers application_service_containers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_service_containers
    ADD CONSTRAINT application_service_containers_pkey PRIMARY KEY (id);


--
-- Name: application_service_containers application_service_containers_service_name_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_service_containers
    ADD CONSTRAINT application_service_containers_service_name_unique UNIQUE (service_id, container_name);


--
-- Name: application_services application_services_application_key_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_services
    ADD CONSTRAINT application_services_application_key_unique UNIQUE (application_id, service_key);


--
-- Name: application_services application_services_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_services
    ADD CONSTRAINT application_services_pkey PRIMARY KEY (id);


--
-- Name: applications applications_app_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.applications
    ADD CONSTRAINT applications_app_key_key UNIQUE (app_key);


--
-- Name: applications applications_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.applications
    ADD CONSTRAINT applications_pkey PRIMARY KEY (id);


--
-- Name: assistant_mesh_assets assistant_mesh_assets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_assets
    ADD CONSTRAINT assistant_mesh_assets_pkey PRIMARY KEY (id);


--
-- Name: assistant_mesh_delegations assistant_mesh_delegations_caller_id_request_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_delegations
    ADD CONSTRAINT assistant_mesh_delegations_caller_id_request_id_key UNIQUE (caller_id, request_id);


--
-- Name: assistant_mesh_delegations assistant_mesh_delegations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_delegations
    ADD CONSTRAINT assistant_mesh_delegations_pkey PRIMARY KEY (id);


--
-- Name: assistant_mesh_feishu_jobs assistant_mesh_feishu_jobs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_feishu_jobs
    ADD CONSTRAINT assistant_mesh_feishu_jobs_pkey PRIMARY KEY (scope, id);


--
-- Name: assistant_mesh_inquiries assistant_mesh_inquiries_caller_id_request_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_inquiries
    ADD CONSTRAINT assistant_mesh_inquiries_caller_id_request_id_key UNIQUE (caller_id, request_id);


--
-- Name: assistant_mesh_inquiries assistant_mesh_inquiries_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_inquiries
    ADD CONSTRAINT assistant_mesh_inquiries_pkey PRIMARY KEY (id);


--
-- Name: assistant_mesh_inquiry_aliases assistant_mesh_inquiry_aliases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_inquiry_aliases
    ADD CONSTRAINT assistant_mesh_inquiry_aliases_pkey PRIMARY KEY (caller_id, request_id);


--
-- Name: assistant_mesh_managed_devices assistant_mesh_managed_devices_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_managed_devices
    ADD CONSTRAINT assistant_mesh_managed_devices_pkey PRIMARY KEY (owner_id);


--
-- Name: assistant_mesh_profiles assistant_mesh_profiles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_profiles
    ADD CONSTRAINT assistant_mesh_profiles_pkey PRIMARY KEY (owner_id);


--
-- Name: assistant_mesh_retired_versions assistant_mesh_retired_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_retired_versions
    ADD CONSTRAINT assistant_mesh_retired_versions_pkey PRIMARY KEY (asset_id, version);


--
-- Name: audit_logs audit_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.audit_logs
    ADD CONSTRAINT audit_logs_pkey PRIMARY KEY (id);


--
-- Name: auth_ephemeral_tokens auth_ephemeral_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.auth_ephemeral_tokens
    ADD CONSTRAINT auth_ephemeral_tokens_pkey PRIMARY KEY (token);


--
-- Name: build_records build_records_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.build_records
    ADD CONSTRAINT build_records_pkey PRIMARY KEY (id);


--
-- Name: build_templates build_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.build_templates
    ADD CONSTRAINT build_templates_pkey PRIMARY KEY (id);


--
-- Name: build_templates build_templates_template_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.build_templates
    ADD CONSTRAINT build_templates_template_key_key UNIQUE (template_key);


--
-- Name: catalog_template_versions catalog_template_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.catalog_template_versions
    ADD CONSTRAINT catalog_template_versions_pkey PRIMARY KEY (kind, template_id, version);


--
-- Name: cli_auth_budgets cli_auth_budgets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cli_auth_budgets
    ADD CONSTRAINT cli_auth_budgets_pkey PRIMARY KEY (bucket);


--
-- Name: cli_device_authorizations cli_device_authorizations_device_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cli_device_authorizations
    ADD CONSTRAINT cli_device_authorizations_device_hash_key UNIQUE (device_hash);


--
-- Name: cli_device_authorizations cli_device_authorizations_handle_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cli_device_authorizations
    ADD CONSTRAINT cli_device_authorizations_handle_hash_key UNIQUE (handle_hash);


--
-- Name: cli_device_authorizations cli_device_authorizations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cli_device_authorizations
    ADD CONSTRAINT cli_device_authorizations_pkey PRIMARY KEY (id);


--
-- Name: cli_refresh_credentials cli_refresh_credentials_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cli_refresh_credentials
    ADD CONSTRAINT cli_refresh_credentials_pkey PRIMARY KEY (hash);


--
-- Name: cluster_credentials_meta cluster_credentials_meta_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cluster_credentials_meta
    ADD CONSTRAINT cluster_credentials_meta_pkey PRIMARY KEY (id);


--
-- Name: clusters clusters_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.clusters
    ADD CONSTRAINT clusters_pkey PRIMARY KEY (id);


--
-- Name: companion_artifacts companion_artifacts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.companion_artifacts
    ADD CONSTRAINT companion_artifacts_pkey PRIMARY KEY (plugin_id, version);


--
-- Name: companion_idempotency_receipts companion_idempotency_receipts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.companion_idempotency_receipts
    ADD CONSTRAINT companion_idempotency_receipts_pkey PRIMARY KEY (owner_id, idempotency_key);


--
-- Name: companion_interaction_states companion_interaction_states_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.companion_interaction_states
    ADD CONSTRAINT companion_interaction_states_pkey PRIMARY KEY (owner_id, plugin_id, interaction_id);


--
-- Name: companion_profiles companion_profiles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.companion_profiles
    ADD CONSTRAINT companion_profiles_pkey PRIMARY KEY (owner_id);


--
-- Name: content_transfer_audit content_transfer_audit_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.content_transfer_audit
    ADD CONSTRAINT content_transfer_audit_pkey PRIMARY KEY (id);


--
-- Name: content_transfer_destinations content_transfer_destinations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.content_transfer_destinations
    ADD CONSTRAINT content_transfer_destinations_pkey PRIMARY KEY (id);


--
-- Name: content_transfer_records content_transfer_records_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.content_transfer_records
    ADD CONSTRAINT content_transfer_records_pkey PRIMARY KEY (id);


--
-- Name: control_plane_backup_records control_plane_backup_records_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.control_plane_backup_records
    ADD CONSTRAINT control_plane_backup_records_pkey PRIMARY KEY (id);


--
-- Name: control_plane_backup_settings control_plane_backup_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.control_plane_backup_settings
    ADD CONSTRAINT control_plane_backup_settings_pkey PRIMARY KEY (tenant_id);


--
-- Name: delivery_batches delivery_batches_created_by_idempotency_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_batches
    ADD CONSTRAINT delivery_batches_created_by_idempotency_key_key UNIQUE (created_by, idempotency_key);


--
-- Name: delivery_batches delivery_batches_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_batches
    ADD CONSTRAINT delivery_batches_pkey PRIMARY KEY (id);


--
-- Name: delivery_batches delivery_batches_root_run_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_batches
    ADD CONSTRAINT delivery_batches_root_run_id_key UNIQUE (root_run_id);


--
-- Name: delivery_blueprints delivery_blueprints_blueprint_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_blueprints
    ADD CONSTRAINT delivery_blueprints_blueprint_key_key UNIQUE (blueprint_key);


--
-- Name: delivery_blueprints delivery_blueprints_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_blueprints
    ADD CONSTRAINT delivery_blueprints_pkey PRIMARY KEY (id);


--
-- Name: delivery_document_imports delivery_document_imports_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_document_imports
    ADD CONSTRAINT delivery_document_imports_pkey PRIMARY KEY (id);


--
-- Name: delivery_document_provenance delivery_document_provenance_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_document_provenance
    ADD CONSTRAINT delivery_document_provenance_pkey PRIMARY KEY (kind, object_id, version);


--
-- Name: delivery_drafts delivery_drafts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_drafts
    ADD CONSTRAINT delivery_drafts_pkey PRIMARY KEY (id);


--
-- Name: delivery_environments delivery_environments_environment_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_environments
    ADD CONSTRAINT delivery_environments_environment_key_key UNIQUE (environment_key);


--
-- Name: delivery_environments delivery_environments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_environments
    ADD CONSTRAINT delivery_environments_pkey PRIMARY KEY (id);


--
-- Name: delivery_plan_service_reference_impacts delivery_plan_service_reference_impacts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_plan_service_reference_impacts
    ADD CONSTRAINT delivery_plan_service_reference_impacts_pkey PRIMARY KEY (plan_id);


--
-- Name: delivery_plans delivery_plans_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_plans
    ADD CONSTRAINT delivery_plans_pkey PRIMARY KEY (id);


--
-- Name: delivery_template_source_objects delivery_template_source_object_source_id_kind_document_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_template_source_objects
    ADD CONSTRAINT delivery_template_source_object_source_id_kind_document_key_key UNIQUE (source_id, kind, document_key);


--
-- Name: delivery_template_source_objects delivery_template_source_objects_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_template_source_objects
    ADD CONSTRAINT delivery_template_source_objects_pkey PRIMARY KEY (kind, object_id);


--
-- Name: delivery_template_sources delivery_template_sources_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_template_sources
    ADD CONSTRAINT delivery_template_sources_pkey PRIMARY KEY (id);


--
-- Name: delivery_template_sync_runs delivery_template_sync_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_template_sync_runs
    ADD CONSTRAINT delivery_template_sync_runs_pkey PRIMARY KEY (id);


--
-- Name: delivery_template_sync_runs delivery_template_sync_runs_source_id_actor_id_idempotency__key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_template_sync_runs
    ADD CONSTRAINT delivery_template_sync_runs_source_id_actor_id_idempotency__key UNIQUE (source_id, actor_id, idempotency_key);


--
-- Name: delivery_trigger_events delivery_trigger_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_trigger_events
    ADD CONSTRAINT delivery_trigger_events_pkey PRIMARY KEY (id);


--
-- Name: delivery_trigger_events delivery_trigger_events_trigger_id_event_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_trigger_events
    ADD CONSTRAINT delivery_trigger_events_trigger_id_event_id_key UNIQUE (trigger_id, event_id);


--
-- Name: delivery_triggers delivery_triggers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_triggers
    ADD CONSTRAINT delivery_triggers_pkey PRIMARY KEY (id);


--
-- Name: delivery_workflows delivery_workflows_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_workflows
    ADD CONSTRAINT delivery_workflows_pkey PRIMARY KEY (id);


--
-- Name: deploy_records deploy_records_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deploy_records
    ADD CONSTRAINT deploy_records_pkey PRIMARY KEY (id);


--
-- Name: deployment_templates deployment_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deployment_templates
    ADD CONSTRAINT deployment_templates_pkey PRIMARY KEY (id);


--
-- Name: deployment_templates deployment_templates_template_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.deployment_templates
    ADD CONSTRAINT deployment_templates_template_key_key UNIQUE (template_key);


--
-- Name: directory_conflicts directory_conflicts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_conflicts
    ADD CONSTRAINT directory_conflicts_pkey PRIMARY KEY (id);


--
-- Name: directory_connection_credentials directory_connection_credentials_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_connection_credentials
    ADD CONSTRAINT directory_connection_credentials_pkey PRIMARY KEY (connection_id);


--
-- Name: directory_connections directory_connections_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_connections
    ADD CONSTRAINT directory_connections_pkey PRIMARY KEY (id);


--
-- Name: directory_event_inbox directory_event_inbox_connection_id_provider_event_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_event_inbox
    ADD CONSTRAINT directory_event_inbox_connection_id_provider_event_id_key UNIQUE (connection_id, provider_event_id);


--
-- Name: directory_event_inbox directory_event_inbox_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_event_inbox
    ADD CONSTRAINT directory_event_inbox_pkey PRIMARY KEY (id);


--
-- Name: directory_memberships directory_memberships_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_memberships
    ADD CONSTRAINT directory_memberships_pkey PRIMARY KEY (connection_id, external_person_id, external_organization_id);


--
-- Name: directory_organizations directory_organizations_connection_id_external_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_organizations
    ADD CONSTRAINT directory_organizations_connection_id_external_id_key UNIQUE (connection_id, external_id);


--
-- Name: directory_organizations directory_organizations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_organizations
    ADD CONSTRAINT directory_organizations_pkey PRIMARY KEY (id);


--
-- Name: directory_people directory_people_connection_id_external_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_people
    ADD CONSTRAINT directory_people_connection_id_external_id_key UNIQUE (connection_id, external_id);


--
-- Name: directory_people directory_people_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_people
    ADD CONSTRAINT directory_people_pkey PRIMARY KEY (id);


--
-- Name: directory_scim_memberships directory_scim_memberships_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_scim_memberships
    ADD CONSTRAINT directory_scim_memberships_pkey PRIMARY KEY (connection_id, external_person_id, external_organization_id);


--
-- Name: directory_scim_organizations directory_scim_organizations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_scim_organizations
    ADD CONSTRAINT directory_scim_organizations_pkey PRIMARY KEY (connection_id, external_id);


--
-- Name: directory_scim_people directory_scim_people_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_scim_people
    ADD CONSTRAINT directory_scim_people_pkey PRIMARY KEY (connection_id, external_id);


--
-- Name: directory_scim_tokens directory_scim_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_scim_tokens
    ADD CONSTRAINT directory_scim_tokens_pkey PRIMARY KEY (connection_id);


--
-- Name: directory_scim_tokens directory_scim_tokens_token_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_scim_tokens
    ADD CONSTRAINT directory_scim_tokens_token_hash_key UNIQUE (token_hash);


--
-- Name: directory_sync_policies directory_sync_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_sync_policies
    ADD CONSTRAINT directory_sync_policies_pkey PRIMARY KEY (connection_id);


--
-- Name: directory_sync_runs directory_sync_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_sync_runs
    ADD CONSTRAINT directory_sync_runs_pkey PRIMARY KEY (id);


--
-- Name: directory_webhook_credentials directory_webhook_credentials_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_webhook_credentials
    ADD CONSTRAINT directory_webhook_credentials_pkey PRIMARY KEY (connection_id);


--
-- Name: docker_configuration_requests docker_configuration_requests_actor_id_request_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_configuration_requests
    ADD CONSTRAINT docker_configuration_requests_actor_id_request_key_key UNIQUE (actor_id, request_key);


--
-- Name: docker_configuration_requests docker_configuration_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_configuration_requests
    ADD CONSTRAINT docker_configuration_requests_pkey PRIMARY KEY (id);


--
-- Name: docker_host_agent_installations docker_host_agent_installations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_host_agent_installations
    ADD CONSTRAINT docker_host_agent_installations_pkey PRIMARY KEY (operation_id);


--
-- Name: docker_hosts docker_hosts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_hosts
    ADD CONSTRAINT docker_hosts_pkey PRIMARY KEY (id);


--
-- Name: docker_native_terminals docker_native_terminals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_native_terminals
    ADD CONSTRAINT docker_native_terminals_pkey PRIMARY KEY (id);


--
-- Name: docker_operation_logs docker_operation_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_operation_logs
    ADD CONSTRAINT docker_operation_logs_pkey PRIMARY KEY (id);


--
-- Name: docker_operations docker_operations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_operations
    ADD CONSTRAINT docker_operations_pkey PRIMARY KEY (id);


--
-- Name: docker_port_mappings docker_port_mappings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_port_mappings
    ADD CONSTRAINT docker_port_mappings_pkey PRIMARY KEY (id);


--
-- Name: docker_project_creations docker_project_creations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_project_creations
    ADD CONSTRAINT docker_project_creations_pkey PRIMARY KEY (id);


--
-- Name: docker_projects docker_projects_host_id_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_projects
    ADD CONSTRAINT docker_projects_host_id_slug_key UNIQUE (host_id, slug);


--
-- Name: docker_projects docker_projects_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_projects
    ADD CONSTRAINT docker_projects_pkey PRIMARY KEY (id);


--
-- Name: docker_services docker_services_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_services
    ADD CONSTRAINT docker_services_pkey PRIMARY KEY (id);


--
-- Name: docker_services docker_services_project_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_services
    ADD CONSTRAINT docker_services_project_id_name_key UNIQUE (project_id, name);


--
-- Name: docker_templates docker_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_templates
    ADD CONSTRAINT docker_templates_pkey PRIMARY KEY (id);


--
-- Name: docker_volume_dlp_appeals docker_volume_dlp_appeals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_appeals
    ADD CONSTRAINT docker_volume_dlp_appeals_pkey PRIMARY KEY (event_id);


--
-- Name: docker_volume_dlp_authorizations docker_volume_dlp_authorizations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_authorizations
    ADD CONSTRAINT docker_volume_dlp_authorizations_pkey PRIMARY KEY (event_id);


--
-- Name: docker_volume_dlp_authorizations docker_volume_dlp_authorizations_token_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_authorizations
    ADD CONSTRAINT docker_volume_dlp_authorizations_token_hash_key UNIQUE (token_hash);


--
-- Name: docker_volume_dlp_bindings docker_volume_dlp_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_bindings
    ADD CONSTRAINT docker_volume_dlp_bindings_pkey PRIMARY KEY (event_id);


--
-- Name: docker_volume_dlp_events docker_volume_dlp_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_events
    ADD CONSTRAINT docker_volume_dlp_events_pkey PRIMARY KEY (id);


--
-- Name: docker_volume_dlp_policies docker_volume_dlp_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_policies
    ADD CONSTRAINT docker_volume_dlp_policies_pkey PRIMARY KEY (project_id);


--
-- Name: endpoint_channel_challenges endpoint_channel_challenges_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.endpoint_channel_challenges
    ADD CONSTRAINT endpoint_channel_challenges_pkey PRIMARY KEY (credential_id);


--
-- Name: endpoint_channel_events endpoint_channel_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.endpoint_channel_events
    ADD CONSTRAINT endpoint_channel_events_pkey PRIMARY KEY (id);


--
-- Name: endpoint_channel_policies endpoint_channel_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.endpoint_channel_policies
    ADD CONSTRAINT endpoint_channel_policies_pkey PRIMARY KEY (device_id);


--
-- Name: endpoint_channel_reports endpoint_channel_reports_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.endpoint_channel_reports
    ADD CONSTRAINT endpoint_channel_reports_pkey PRIMARY KEY (credential_id);


--
-- Name: endpoint_channel_runtime_owners endpoint_channel_runtime_owners_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.endpoint_channel_runtime_owners
    ADD CONSTRAINT endpoint_channel_runtime_owners_pkey PRIMARY KEY (device_id, runtime_id);


--
-- Name: environment_service_reference_candidates environment_service_reference_candidates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_reference_candidates
    ADD CONSTRAINT environment_service_reference_candidates_pkey PRIMARY KEY (id);


--
-- Name: environment_service_references environment_service_reference_consumer_binding_id_service__key1; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_references
    ADD CONSTRAINT environment_service_reference_consumer_binding_id_service__key1 UNIQUE (consumer_binding_id, service_id);


--
-- Name: environment_service_reference_candidates environment_service_reference_consumer_binding_id_service_i_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_reference_candidates
    ADD CONSTRAINT environment_service_reference_consumer_binding_id_service_i_key UNIQUE (consumer_binding_id, service_id);


--
-- Name: environment_service_reference_targets environment_service_reference_targets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_reference_targets
    ADD CONSTRAINT environment_service_reference_targets_pkey PRIMARY KEY (reference_id, target_id);


--
-- Name: environment_service_references environment_service_references_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_references
    ADD CONSTRAINT environment_service_references_pkey PRIMARY KEY (id);


--
-- Name: event_stream event_stream_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.event_stream
    ADD CONSTRAINT event_stream_pkey PRIMARY KEY (id);


--
-- Name: execution_artifacts execution_artifacts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_artifacts
    ADD CONSTRAINT execution_artifacts_pkey PRIMARY KEY (id);


--
-- Name: execution_callbacks execution_callbacks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_callbacks
    ADD CONSTRAINT execution_callbacks_pkey PRIMARY KEY (id);


--
-- Name: execution_logs execution_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_logs
    ADD CONSTRAINT execution_logs_pkey PRIMARY KEY (id);


--
-- Name: execution_tasks execution_tasks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_tasks
    ADD CONSTRAINT execution_tasks_pkey PRIMARY KEY (id);


--
-- Name: gateway_token_rotations gateway_token_rotations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.gateway_token_rotations
    ADD CONSTRAINT gateway_token_rotations_pkey PRIMARY KEY (rotation_request_id);


--
-- Name: healing_policies healing_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.healing_policies
    ADD CONSTRAINT healing_policies_pkey PRIMARY KEY (id);


--
-- Name: healing_request_receipts healing_request_receipts_actor_id_request_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.healing_request_receipts
    ADD CONSTRAINT healing_request_receipts_actor_id_request_key_key UNIQUE (actor_id, request_key);


--
-- Name: healing_request_receipts healing_request_receipts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.healing_request_receipts
    ADD CONSTRAINT healing_request_receipts_pkey PRIMARY KEY (id);


--
-- Name: healing_request_receipts healing_request_receipts_run_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.healing_request_receipts
    ADD CONSTRAINT healing_request_receipts_run_id_key UNIQUE (run_id);


--
-- Name: healing_runs healing_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.healing_runs
    ADD CONSTRAINT healing_runs_pkey PRIMARY KEY (id);


--
-- Name: hosted_app_auth_tickets hosted_app_auth_tickets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_auth_tickets
    ADD CONSTRAINT hosted_app_auth_tickets_pkey PRIMARY KEY (ticket_sha256);


--
-- Name: hosted_app_data_usage_checks hosted_app_data_usage_checks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_data_usage_checks
    ADD CONSTRAINT hosted_app_data_usage_checks_pkey PRIMARY KEY (app_id);


--
-- Name: hosted_app_deleted_runtime_cleanup hosted_app_deleted_runtime_cleanup_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_deleted_runtime_cleanup
    ADD CONSTRAINT hosted_app_deleted_runtime_cleanup_pkey PRIMARY KEY (revision_id);


--
-- Name: hosted_app_managed_images hosted_app_managed_images_image_ref_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_managed_images
    ADD CONSTRAINT hosted_app_managed_images_image_ref_key UNIQUE (image_ref);


--
-- Name: hosted_app_managed_images hosted_app_managed_images_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_managed_images
    ADD CONSTRAINT hosted_app_managed_images_pkey PRIMARY KEY (revision_id);


--
-- Name: hosted_app_revisions hosted_app_revisions_app_id_revision_number_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_revisions
    ADD CONSTRAINT hosted_app_revisions_app_id_revision_number_key UNIQUE (app_id, revision_number);


--
-- Name: hosted_app_revisions hosted_app_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_revisions
    ADD CONSTRAINT hosted_app_revisions_pkey PRIMARY KEY (id);


--
-- Name: hosted_app_rollback_idempotency hosted_app_rollback_idempotency_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_rollback_idempotency
    ADD CONSTRAINT hosted_app_rollback_idempotency_pkey PRIMARY KEY (app_id, idempotency_key);


--
-- Name: hosted_app_runtime_configs hosted_app_runtime_configs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_runtime_configs
    ADD CONSTRAINT hosted_app_runtime_configs_pkey PRIMARY KEY (app_id);


--
-- Name: hosted_app_static_artifact_cleanup hosted_app_static_artifact_cleanup_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_static_artifact_cleanup
    ADD CONSTRAINT hosted_app_static_artifact_cleanup_pkey PRIMARY KEY (revision_id);


--
-- Name: hosted_app_visibility_approvals hosted_app_visibility_approvals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_visibility_approvals
    ADD CONSTRAINT hosted_app_visibility_approvals_pkey PRIMARY KEY (id);


--
-- Name: hosted_apps hosted_apps_dns_label_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_apps
    ADD CONSTRAINT hosted_apps_dns_label_key UNIQUE (dns_label);


--
-- Name: hosted_apps hosted_apps_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_apps
    ADD CONSTRAINT hosted_apps_pkey PRIMARY KEY (id);


--
-- Name: identity_application_assignments identity_application_assignments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_application_assignments
    ADD CONSTRAINT identity_application_assignments_pkey PRIMARY KEY (id);


--
-- Name: identity_application_assignments identity_application_assignments_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_application_assignments
    ADD CONSTRAINT identity_application_assignments_unique UNIQUE (application_id, subject_type, subject_id, effect);


--
-- Name: identity_application_favorites identity_application_favorites_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_application_favorites
    ADD CONSTRAINT identity_application_favorites_pkey PRIMARY KEY (user_id, application_id);


--
-- Name: identity_application_launches identity_application_launches_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_application_launches
    ADD CONSTRAINT identity_application_launches_pkey PRIMARY KEY (id);


--
-- Name: identity_applications identity_applications_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_applications
    ADD CONSTRAINT identity_applications_pkey PRIMARY KEY (id);


--
-- Name: identity_applications identity_applications_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_applications
    ADD CONSTRAINT identity_applications_slug_key UNIQUE (slug);


--
-- Name: identity_authorization_codes identity_authorization_codes_code_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_authorization_codes
    ADD CONSTRAINT identity_authorization_codes_code_hash_key UNIQUE (code_hash);


--
-- Name: identity_authorization_codes identity_authorization_codes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_authorization_codes
    ADD CONSTRAINT identity_authorization_codes_pkey PRIMARY KEY (id);


--
-- Name: identity_link_suppressions identity_link_suppressions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_link_suppressions
    ADD CONSTRAINT identity_link_suppressions_pkey PRIMARY KEY (id);


--
-- Name: identity_mfa_challenges identity_mfa_challenges_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_mfa_challenges
    ADD CONSTRAINT identity_mfa_challenges_pkey PRIMARY KEY (id);


--
-- Name: identity_mfa_credentials identity_mfa_credentials_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_mfa_credentials
    ADD CONSTRAINT identity_mfa_credentials_pkey PRIMARY KEY (id);


--
-- Name: identity_oidc_clients identity_oidc_clients_client_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_clients
    ADD CONSTRAINT identity_oidc_clients_client_id_key UNIQUE (client_id);


--
-- Name: identity_oidc_clients identity_oidc_clients_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_clients
    ADD CONSTRAINT identity_oidc_clients_pkey PRIMARY KEY (id);


--
-- Name: identity_oidc_refresh_tokens identity_oidc_refresh_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_refresh_tokens
    ADD CONSTRAINT identity_oidc_refresh_tokens_pkey PRIMARY KEY (id);


--
-- Name: identity_oidc_refresh_tokens identity_oidc_refresh_tokens_token_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_refresh_tokens
    ADD CONSTRAINT identity_oidc_refresh_tokens_token_hash_key UNIQUE (token_hash);


--
-- Name: identity_oidc_sessions identity_oidc_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_sessions
    ADD CONSTRAINT identity_oidc_sessions_pkey PRIMARY KEY (id);


--
-- Name: identity_outpost_runtime_deployments identity_outpost_runtime_deployments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_deployments
    ADD CONSTRAINT identity_outpost_runtime_deployments_pkey PRIMARY KEY (outpost_id);


--
-- Name: identity_outpost_runtime_deployments identity_outpost_runtime_deployments_slot_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_deployments
    ADD CONSTRAINT identity_outpost_runtime_deployments_slot_id_key UNIQUE (slot_id);


--
-- Name: identity_outpost_runtime_instances identity_outpost_runtime_instances_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_instances
    ADD CONSTRAINT identity_outpost_runtime_instances_pkey PRIMARY KEY (outpost_id, instance_id);


--
-- Name: identity_outpost_runtime_leases identity_outpost_runtime_leases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_leases
    ADD CONSTRAINT identity_outpost_runtime_leases_pkey PRIMARY KEY (outpost_id);


--
-- Name: identity_outpost_runtime_requests identity_outpost_runtime_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_requests
    ADD CONSTRAINT identity_outpost_runtime_requests_pkey PRIMARY KEY (outpost_id, request_id);


--
-- Name: identity_outpost_runtime_retired_epochs identity_outpost_runtime_retired_epochs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_retired_epochs
    ADD CONSTRAINT identity_outpost_runtime_retired_epochs_pkey PRIMARY KEY (outpost_id, instance_id, process_epoch);


--
-- Name: identity_outpost_runtime_versions identity_outpost_runtime_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_versions
    ADD CONSTRAINT identity_outpost_runtime_versions_pkey PRIMARY KEY (outpost_id);


--
-- Name: identity_outposts identity_outposts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outposts
    ADD CONSTRAINT identity_outposts_pkey PRIMARY KEY (id);


--
-- Name: identity_provider_signing_keys identity_provider_signing_keys_key_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_provider_signing_keys
    ADD CONSTRAINT identity_provider_signing_keys_key_id_key UNIQUE (key_id);


--
-- Name: identity_provider_signing_keys identity_provider_signing_keys_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_provider_signing_keys
    ADD CONSTRAINT identity_provider_signing_keys_pkey PRIMARY KEY (id);


--
-- Name: identity_providers identity_providers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_providers
    ADD CONSTRAINT identity_providers_pkey PRIMARY KEY (id);


--
-- Name: identity_recovery_codes identity_recovery_codes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_recovery_codes
    ADD CONSTRAINT identity_recovery_codes_pkey PRIMARY KEY (id);


--
-- Name: identity_saml_pending_requests identity_saml_pending_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_saml_pending_requests
    ADD CONSTRAINT identity_saml_pending_requests_pkey PRIMARY KEY (token);


--
-- Name: identity_saml_replay_keys identity_saml_replay_keys_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_saml_replay_keys
    ADD CONSTRAINT identity_saml_replay_keys_pkey PRIMARY KEY (provider_id, kind, replay_key);


--
-- Name: identity_proxy_revoked_jtis identity_proxy_revoked_jtis_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_proxy_revoked_jtis
    ADD CONSTRAINT identity_proxy_revoked_jtis_pkey PRIMARY KEY (jti);


--
-- Name: identity_proxy_tickets identity_proxy_tickets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_proxy_tickets
    ADD CONSTRAINT identity_proxy_tickets_pkey PRIMARY KEY (ticket_hash);


--
-- Name: identity_saml_service_providers identity_saml_service_providers_entity_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_saml_service_providers
    ADD CONSTRAINT identity_saml_service_providers_entity_id_key UNIQUE (entity_id);


--
-- Name: identity_saml_service_providers identity_saml_service_providers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_saml_service_providers
    ADD CONSTRAINT identity_saml_service_providers_pkey PRIMARY KEY (provider_id);


--
-- Name: identity_saml_signing_keys identity_saml_signing_keys_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_saml_signing_keys
    ADD CONSTRAINT identity_saml_signing_keys_pkey PRIMARY KEY (id);


--
-- Name: installed_plugins installed_plugins_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.installed_plugins
    ADD CONSTRAINT installed_plugins_pkey PRIMARY KEY (id);


--
-- Name: manifest_bindings manifest_bindings_id_package_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_bindings
    ADD CONSTRAINT manifest_bindings_id_package_id_key UNIQUE (id, package_id);


--
-- Name: manifest_bindings manifest_bindings_package_id_application_environment_id_clu_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_bindings
    ADD CONSTRAINT manifest_bindings_package_id_application_environment_id_clu_key UNIQUE (package_id, application_environment_id, cluster_id, namespace);


--
-- Name: manifest_bindings manifest_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_bindings
    ADD CONSTRAINT manifest_bindings_pkey PRIMARY KEY (id);


--
-- Name: manifest_delivery_intents manifest_delivery_intents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_delivery_intents
    ADD CONSTRAINT manifest_delivery_intents_pkey PRIMARY KEY (id);


--
-- Name: manifest_deployment_conditions manifest_deployment_conditions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_deployment_conditions
    ADD CONSTRAINT manifest_deployment_conditions_pkey PRIMARY KEY (deployment_id, condition_type);


--
-- Name: manifest_deployment_status manifest_deployment_status_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_deployment_status
    ADD CONSTRAINT manifest_deployment_status_pkey PRIMARY KEY (deployment_id);


--
-- Name: manifest_deployments manifest_deployments_binding_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_deployments
    ADD CONSTRAINT manifest_deployments_binding_id_key UNIQUE (binding_id);


--
-- Name: manifest_deployments manifest_deployments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_deployments
    ADD CONSTRAINT manifest_deployments_pkey PRIMARY KEY (id);


--
-- Name: manifest_operation_runs manifest_operation_runs_execution_task_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_operation_runs
    ADD CONSTRAINT manifest_operation_runs_execution_task_id_key UNIQUE (execution_task_id);


--
-- Name: manifest_operation_runs manifest_operation_runs_idempotency_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_operation_runs
    ADD CONSTRAINT manifest_operation_runs_idempotency_key_key UNIQUE (idempotency_key);


--
-- Name: manifest_operation_runs manifest_operation_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_operation_runs
    ADD CONSTRAINT manifest_operation_runs_pkey PRIMARY KEY (id);


--
-- Name: manifest_packages manifest_packages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_packages
    ADD CONSTRAINT manifest_packages_pkey PRIMARY KEY (id);


--
-- Name: manifest_resource_inventory manifest_resource_inventory_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_resource_inventory
    ADD CONSTRAINT manifest_resource_inventory_pkey PRIMARY KEY (deployment_id, generation, api_version, kind, namespace, name);


--
-- Name: manifest_revisions manifest_revisions_package_id_version_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_revisions
    ADD CONSTRAINT manifest_revisions_package_id_version_key UNIQUE (package_id, version);


--
-- Name: manifest_revisions manifest_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_revisions
    ADD CONSTRAINT manifest_revisions_pkey PRIMARY KEY (id);


--
-- Name: manifest_source_status manifest_source_status_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_source_status
    ADD CONSTRAINT manifest_source_status_pkey PRIMARY KEY (source_id);


--
-- Name: manifest_sources manifest_sources_package_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sources
    ADD CONSTRAINT manifest_sources_package_id_key UNIQUE (package_id);


--
-- Name: manifest_sources manifest_sources_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sources
    ADD CONSTRAINT manifest_sources_pkey PRIMARY KEY (id);


--
-- Name: manifest_sync_runs manifest_sync_runs_execution_task_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sync_runs
    ADD CONSTRAINT manifest_sync_runs_execution_task_id_key UNIQUE (execution_task_id);


--
-- Name: manifest_sync_runs manifest_sync_runs_idempotency_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sync_runs
    ADD CONSTRAINT manifest_sync_runs_idempotency_key_key UNIQUE (idempotency_key);


--
-- Name: manifest_sync_runs manifest_sync_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sync_runs
    ADD CONSTRAINT manifest_sync_runs_pkey PRIMARY KEY (id);


--
-- Name: mcp_tool_grants mcp_tool_grants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mcp_tool_grants
    ADD CONSTRAINT mcp_tool_grants_pkey PRIMARY KEY (id);


--
-- Name: menu_role_bindings menu_role_bindings_menu_id_role_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.menu_role_bindings
    ADD CONSTRAINT menu_role_bindings_menu_id_role_id_key UNIQUE (menu_id, role_id);


--
-- Name: menu_role_bindings menu_role_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.menu_role_bindings
    ADD CONSTRAINT menu_role_bindings_pkey PRIMARY KEY (id);


--
-- Name: menus menus_path_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.menus
    ADD CONSTRAINT menus_path_key UNIQUE (path);


--
-- Name: menus menus_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.menus
    ADD CONSTRAINT menus_pkey PRIMARY KEY (id);


--
-- Name: network_access_devices network_access_devices_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_devices
    ADD CONSTRAINT network_access_devices_pkey PRIMARY KEY (id);


--
-- Name: network_access_gateways network_access_gateways_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_gateways
    ADD CONSTRAINT network_access_gateways_pkey PRIMARY KEY (id);


--
-- Name: network_access_gateways network_access_gateways_tenant_id_workspace_id_site_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_gateways
    ADD CONSTRAINT network_access_gateways_tenant_id_workspace_id_site_id_name_key UNIQUE (tenant_id, workspace_id, site_id, name);


--
-- Name: network_access_grants network_access_grants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_grants
    ADD CONSTRAINT network_access_grants_pkey PRIMARY KEY (id);


--
-- Name: network_access_nas_bindings network_access_nas_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_nas_bindings
    ADD CONSTRAINT network_access_nas_bindings_pkey PRIMARY KEY (id);


--
-- Name: network_access_nas_bindings network_access_nas_bindings_tenant_id_workspace_id_nas_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_nas_bindings
    ADD CONSTRAINT network_access_nas_bindings_tenant_id_workspace_id_nas_id_key UNIQUE (tenant_id, workspace_id, nas_id);


--
-- Name: network_access_networks network_access_networks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_networks
    ADD CONSTRAINT network_access_networks_pkey PRIMARY KEY (id);


--
-- Name: network_access_policies network_access_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_policies
    ADD CONSTRAINT network_access_policies_pkey PRIMARY KEY (id);


--
-- Name: network_access_policies network_access_policies_tenant_id_workspace_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_policies
    ADD CONSTRAINT network_access_policies_tenant_id_workspace_id_name_key UNIQUE (tenant_id, workspace_id, name);


--
-- Name: network_access_policy_snapshots network_access_policy_snapshots_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_policy_snapshots
    ADD CONSTRAINT network_access_policy_snapshots_pkey PRIMARY KEY (policy_version);


--
-- Name: network_access_resources network_access_resources_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_resources
    ADD CONSTRAINT network_access_resources_pkey PRIMARY KEY (id);


--
-- Name: network_access_resources network_access_resources_tenant_id_workspace_id_space_id_na_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_resources
    ADD CONSTRAINT network_access_resources_tenant_id_workspace_id_space_id_na_key UNIQUE (tenant_id, workspace_id, space_id, name);


--
-- Name: network_access_site_profile_bindings network_access_site_profile_b_tenant_id_workspace_id_site_i_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_site_profile_bindings
    ADD CONSTRAINT network_access_site_profile_b_tenant_id_workspace_id_site_i_key UNIQUE (tenant_id, workspace_id, site_id, access_profile);


--
-- Name: network_access_site_profile_bindings network_access_site_profile_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_site_profile_bindings
    ADD CONSTRAINT network_access_site_profile_bindings_pkey PRIMARY KEY (id);


--
-- Name: network_access_sites network_access_sites_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_sites
    ADD CONSTRAINT network_access_sites_pkey PRIMARY KEY (id);


--
-- Name: network_access_sites network_access_sites_tenant_id_workspace_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_sites
    ADD CONSTRAINT network_access_sites_tenant_id_workspace_id_name_key UNIQUE (tenant_id, workspace_id, name);


--
-- Name: network_access_spaces network_access_spaces_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_spaces
    ADD CONSTRAINT network_access_spaces_pkey PRIMARY KEY (id);


--
-- Name: network_access_spaces network_access_spaces_tenant_id_workspace_id_site_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_spaces
    ADD CONSTRAINT network_access_spaces_tenant_id_workspace_id_site_id_name_key UNIQUE (tenant_id, workspace_id, site_id, name);


--
-- Name: network_eap_credentials network_eap_credentials_certificate_fingerprint_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_eap_credentials
    ADD CONSTRAINT network_eap_credentials_certificate_fingerprint_key UNIQUE (certificate_fingerprint);


--
-- Name: network_eap_credentials network_eap_credentials_certificate_serial_certificate_auth_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_eap_credentials
    ADD CONSTRAINT network_eap_credentials_certificate_serial_certificate_auth_key UNIQUE (certificate_serial, certificate_authority_key_id);


--
-- Name: network_eap_credentials network_eap_credentials_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_eap_credentials
    ADD CONSTRAINT network_eap_credentials_pkey PRIMARY KEY (id);


--
-- Name: network_eap_credentials network_eap_credentials_tenant_id_workspace_id_runtime_id_g_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_eap_credentials
    ADD CONSTRAINT network_eap_credentials_tenant_id_workspace_id_runtime_id_g_key UNIQUE (tenant_id, workspace_id, runtime_id, generation);


--
-- Name: network_eap_credentials network_eap_credentials_tenant_id_workspace_id_runtime_id_r_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_eap_credentials
    ADD CONSTRAINT network_eap_credentials_tenant_id_workspace_id_runtime_id_r_key UNIQUE (tenant_id, workspace_id, runtime_id, request_id);


--
-- Name: network_endpoint_credential_generations network_endpoint_credential_generati_runtime_id_request_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_credential_generations
    ADD CONSTRAINT network_endpoint_credential_generati_runtime_id_request_key_key UNIQUE (runtime_id, request_key);


--
-- Name: network_endpoint_credential_generations network_endpoint_credential_generations_control_fingerprint_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_credential_generations
    ADD CONSTRAINT network_endpoint_credential_generations_control_fingerprint_key UNIQUE (control_fingerprint);


--
-- Name: network_endpoint_credential_generations network_endpoint_credential_generations_ingest_fingerprint_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_credential_generations
    ADD CONSTRAINT network_endpoint_credential_generations_ingest_fingerprint_key UNIQUE (ingest_fingerprint);


--
-- Name: network_endpoint_credential_generations network_endpoint_credential_generations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_credential_generations
    ADD CONSTRAINT network_endpoint_credential_generations_pkey PRIMARY KEY (runtime_id, generation);


--
-- Name: network_endpoint_maintenance_windows network_endpoint_maintenance_windows_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_maintenance_windows
    ADD CONSTRAINT network_endpoint_maintenance_windows_pkey PRIMARY KEY (tenant_id, workspace_id, id);


--
-- Name: network_endpoint_onboarding_policy network_endpoint_onboarding_policy_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_onboarding_policy
    ADD CONSTRAINT network_endpoint_onboarding_policy_pkey PRIMARY KEY (singleton);


--
-- Name: network_endpoint_onboarding_requests network_endpoint_onboarding_request_user_id_idempotency_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_onboarding_requests
    ADD CONSTRAINT network_endpoint_onboarding_request_user_id_idempotency_key_key UNIQUE (user_id, idempotency_key);


--
-- Name: network_endpoint_onboarding_requests network_endpoint_onboarding_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_onboarding_requests
    ADD CONSTRAINT network_endpoint_onboarding_requests_pkey PRIMARY KEY (id);


--
-- Name: network_endpoint_onboarding_requests network_endpoint_onboarding_requests_runtime_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_onboarding_requests
    ADD CONSTRAINT network_endpoint_onboarding_requests_runtime_id_key UNIQUE (runtime_id);


--
-- Name: network_endpoint_presence_boots network_endpoint_presence_boots_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_presence_boots
    ADD CONSTRAINT network_endpoint_presence_boots_pkey PRIMARY KEY (tenant_id, workspace_id, credential_id, boot_id);


--
-- Name: network_endpoint_presence network_endpoint_presence_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_presence
    ADD CONSTRAINT network_endpoint_presence_pkey PRIMARY KEY (tenant_id, workspace_id, device_id);


--
-- Name: network_endpoint_response_epochs network_endpoint_response_epochs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_response_epochs
    ADD CONSTRAINT network_endpoint_response_epochs_pkey PRIMARY KEY (tenant_id, workspace_id, device_id, site_id);


--
-- Name: network_endpoint_response_events network_endpoint_response_events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_response_events
    ADD CONSTRAINT network_endpoint_response_events_pkey PRIMARY KEY (tenant_id, workspace_id, id);


--
-- Name: network_endpoint_response_policies network_endpoint_response_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_response_policies
    ADD CONSTRAINT network_endpoint_response_policies_pkey PRIMARY KEY (tenant_id, workspace_id, id);


--
-- Name: network_endpoint_response_policy_revisions network_endpoint_response_policy_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_response_policy_revisions
    ADD CONSTRAINT network_endpoint_response_policy_revisions_pkey PRIMARY KEY (tenant_id, workspace_id, policy_id, revision);


--
-- Name: network_management_proofs network_management_proofs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_management_proofs
    ADD CONSTRAINT network_management_proofs_pkey PRIMARY KEY (device_id);


--
-- Name: network_mihomo_profiles network_mihomo_profiles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_mihomo_profiles
    ADD CONSTRAINT network_mihomo_profiles_pkey PRIMARY KEY (id);


--
-- Name: network_nas_accounting_epochs network_nas_accounting_epochs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_nas_accounting_epochs
    ADD CONSTRAINT network_nas_accounting_epochs_pkey PRIMARY KEY (tenant_id, workspace_id, runtime_id, nas_id);


--
-- Name: network_nas_authorizations network_nas_authorizations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_nas_authorizations
    ADD CONSTRAINT network_nas_authorizations_pkey PRIMARY KEY (tenant_id, workspace_id, runtime_id, request_id);


--
-- Name: network_nas_authorizations network_nas_authorizations_tenant_id_workspace_id_session_i_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_nas_authorizations
    ADD CONSTRAINT network_nas_authorizations_tenant_id_workspace_id_session_i_key UNIQUE (tenant_id, workspace_id, session_id);


--
-- Name: network_nas_session_commands network_nas_session_commands_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_nas_session_commands
    ADD CONSTRAINT network_nas_session_commands_pkey PRIMARY KEY (id);


--
-- Name: network_nas_session_commands network_nas_session_commands_tenant_id_workspace_id_plan_ha_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_nas_session_commands
    ADD CONSTRAINT network_nas_session_commands_tenant_id_workspace_id_plan_ha_key UNIQUE (tenant_id, workspace_id, plan_hash);


--
-- Name: network_nas_session_evidence network_nas_session_evidence_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_nas_session_evidence
    ADD CONSTRAINT network_nas_session_evidence_pkey PRIMARY KEY (tenant_id, workspace_id, session_id);


--
-- Name: network_nas_session_evidence network_nas_session_evidence_tenant_id_workspace_id_runtime_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_nas_session_evidence
    ADD CONSTRAINT network_nas_session_evidence_tenant_id_workspace_id_runtime_key UNIQUE (tenant_id, workspace_id, runtime_id, nas_id, accounting_epoch, accounting_session_id);


--
-- Name: network_password_budgets network_password_budgets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_password_budgets
    ADD CONSTRAINT network_password_budgets_pkey PRIMARY KEY (bucket_hash);


--
-- Name: network_password_receipts network_password_receipts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_password_receipts
    ADD CONSTRAINT network_password_receipts_pkey PRIMARY KEY (token_hash);


--
-- Name: network_password_stations network_password_stations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_password_stations
    ADD CONSTRAINT network_password_stations_pkey PRIMARY KEY (device_id);


--
-- Name: network_password_stations network_password_stations_runtime_id_nas_id_station_id_subj_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_password_stations
    ADD CONSTRAINT network_password_stations_runtime_id_nas_id_station_id_subj_key UNIQUE (runtime_id, nas_id, station_id, subject_id);


--
-- Name: network_proxy_bundles network_proxy_bundles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_bundles
    ADD CONSTRAINT network_proxy_bundles_pkey PRIMARY KEY (instance_id, bundle_id);


--
-- Name: network_proxy_close_commands network_proxy_close_commands_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_close_commands
    ADD CONSTRAINT network_proxy_close_commands_pkey PRIMARY KEY (id);


--
-- Name: network_proxy_configuration_history network_proxy_configuration_history_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_configuration_history
    ADD CONSTRAINT network_proxy_configuration_history_pkey PRIMARY KEY (tenant_id, workspace_id, instance_id, revision);


--
-- Name: network_proxy_connections network_proxy_connections_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_connections
    ADD CONSTRAINT network_proxy_connections_pkey PRIMARY KEY (instance_id);


--
-- Name: network_proxy_credential_scopes network_proxy_credential_scopes_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_credential_scopes
    ADD CONSTRAINT network_proxy_credential_scopes_pkey PRIMARY KEY (identity_key);


--
-- Name: network_proxy_deployment_instances network_proxy_deployment_instances_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployment_instances
    ADD CONSTRAINT network_proxy_deployment_instances_pkey PRIMARY KEY (proxy_id, instance_id);


--
-- Name: network_proxy_deployment_members network_proxy_deployment_members_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployment_members
    ADD CONSTRAINT network_proxy_deployment_members_pkey PRIMARY KEY (runtime_id);


--
-- Name: network_proxy_deployment_members network_proxy_deployment_members_proxy_id_instance_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployment_members
    ADD CONSTRAINT network_proxy_deployment_members_proxy_id_instance_id_key UNIQUE (proxy_id, instance_id);


--
-- Name: network_proxy_deployment_members network_proxy_deployment_members_proxy_id_ordinal_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployment_members
    ADD CONSTRAINT network_proxy_deployment_members_proxy_id_ordinal_key UNIQUE (proxy_id, ordinal);


--
-- Name: network_proxy_deployment_requests network_proxy_deployment_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployment_requests
    ADD CONSTRAINT network_proxy_deployment_requests_pkey PRIMARY KEY (proxy_id, request_id);


--
-- Name: network_proxy_deployments network_proxy_deployments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployments
    ADD CONSTRAINT network_proxy_deployments_pkey PRIMARY KEY (proxy_id);


--
-- Name: network_proxy_deployments network_proxy_deployments_slot_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployments
    ADD CONSTRAINT network_proxy_deployments_slot_id_key UNIQUE (slot_id);


--
-- Name: network_proxy_desired_batch_receipts network_proxy_desired_batch_receipts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_desired_batch_receipts
    ADD CONSTRAINT network_proxy_desired_batch_receipts_pkey PRIMARY KEY (publication_id);


--
-- Name: network_proxy_employee_credentials network_proxy_employee_credentials_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_employee_credentials
    ADD CONSTRAINT network_proxy_employee_credentials_pkey PRIMARY KEY (id);


--
-- Name: network_proxy_employee_credentials network_proxy_employee_credentials_renewal_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_employee_credentials
    ADD CONSTRAINT network_proxy_employee_credentials_renewal_key_key UNIQUE (renewal_key);


--
-- Name: network_proxy_instances network_proxy_instances_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_instances
    ADD CONSTRAINT network_proxy_instances_pkey PRIMARY KEY (id);


--
-- Name: network_proxy_node_invalidations network_proxy_node_invalidations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_node_invalidations
    ADD CONSTRAINT network_proxy_node_invalidations_pkey PRIMARY KEY (instance_id, source_id, node_id, invalidated_source_revision);


--
-- Name: network_proxy_projection_receipts network_proxy_projection_receipts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_projection_receipts
    ADD CONSTRAINT network_proxy_projection_receipts_pkey PRIMARY KEY (credential_id, profile_id, process_epoch);


--
-- Name: network_proxy_rule_sets network_proxy_rule_sets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_rule_sets
    ADD CONSTRAINT network_proxy_rule_sets_pkey PRIMARY KEY (instance_id, owner_id);


--
-- Name: network_proxy_runtime_commands network_proxy_runtime_commands_instance_id_request_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_runtime_commands
    ADD CONSTRAINT network_proxy_runtime_commands_instance_id_request_id_key UNIQUE (instance_id, request_id);


--
-- Name: network_proxy_runtime_commands network_proxy_runtime_commands_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_runtime_commands
    ADD CONSTRAINT network_proxy_runtime_commands_pkey PRIMARY KEY (instance_id, id);


--
-- Name: network_proxy_samples network_proxy_samples_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_samples
    ADD CONSTRAINT network_proxy_samples_pkey PRIMARY KEY (instance_id, observed_at);


--
-- Name: network_proxy_sources network_proxy_sources_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_sources
    ADD CONSTRAINT network_proxy_sources_pkey PRIMARY KEY (instance_id, source_id);


--
-- Name: network_radius_members network_radius_members_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_members
    ADD CONSTRAINT network_radius_members_pkey PRIMARY KEY (runtime_id);


--
-- Name: network_radius_members network_radius_members_pool_id_member_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_members
    ADD CONSTRAINT network_radius_members_pool_id_member_id_key UNIQUE (pool_id, member_id);


--
-- Name: network_radius_members network_radius_members_pool_id_ordinal_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_members
    ADD CONSTRAINT network_radius_members_pool_id_ordinal_key UNIQUE (pool_id, ordinal);


--
-- Name: network_radius_pools network_radius_pools_logical_runtime_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_pools
    ADD CONSTRAINT network_radius_pools_logical_runtime_id_key UNIQUE (logical_runtime_id);


--
-- Name: network_radius_pools network_radius_pools_nas_binding_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_pools
    ADD CONSTRAINT network_radius_pools_nas_binding_id_key UNIQUE (nas_binding_id);


--
-- Name: network_radius_pools network_radius_pools_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_pools
    ADD CONSTRAINT network_radius_pools_pkey PRIMARY KEY (pool_id);


--
-- Name: network_radius_pools network_radius_pools_slot_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_pools
    ADD CONSTRAINT network_radius_pools_slot_id_key UNIQUE (slot_id);


--
-- Name: network_radius_requests network_radius_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_requests
    ADD CONSTRAINT network_radius_requests_pkey PRIMARY KEY (scope_id, request_id);


--
-- Name: network_radius_retired_epochs network_radius_retired_epochs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_retired_epochs
    ADD CONSTRAINT network_radius_retired_epochs_pkey PRIMARY KEY (runtime_id, process_epoch);


--
-- Name: network_runtime_configurations network_runtime_configurations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_configurations
    ADD CONSTRAINT network_runtime_configurations_pkey PRIMARY KEY (tenant_id, workspace_id, runtime_id, configuration_version);


--
-- Name: network_runtime_credentials network_runtime_credentials_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_credentials
    ADD CONSTRAINT network_runtime_credentials_pkey PRIMARY KEY (id);


--
-- Name: network_runtime_credentials network_runtime_credentials_tenant_id_workspace_id_certific_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_credentials
    ADD CONSTRAINT network_runtime_credentials_tenant_id_workspace_id_certific_key UNIQUE (tenant_id, workspace_id, certificate_fingerprint);


--
-- Name: network_runtime_credentials network_runtime_credentials_tenant_id_workspace_id_runtime__key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_credentials
    ADD CONSTRAINT network_runtime_credentials_tenant_id_workspace_id_runtime__key UNIQUE (tenant_id, workspace_id, runtime_id, generation);


--
-- Name: network_runtime_enrollments network_runtime_enrollments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_enrollments
    ADD CONSTRAINT network_runtime_enrollments_pkey PRIMARY KEY (id);


--
-- Name: network_runtime_enrollments network_runtime_enrollments_tenant_id_workspace_id_challeng_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_enrollments
    ADD CONSTRAINT network_runtime_enrollments_tenant_id_workspace_id_challeng_key UNIQUE (tenant_id, workspace_id, challenge_id);


--
-- Name: network_runtime_leases network_runtime_leases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_leases
    ADD CONSTRAINT network_runtime_leases_pkey PRIMARY KEY (id);


--
-- Name: network_runtime_sessions network_runtime_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_sessions
    ADD CONSTRAINT network_runtime_sessions_pkey PRIMARY KEY (id);


--
-- Name: network_security_hold_targets network_security_hold_targets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_security_hold_targets
    ADD CONSTRAINT network_security_hold_targets_pkey PRIMARY KEY (hold_id, kind, runtime_id, session_id);


--
-- Name: network_security_holds network_security_holds_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_security_holds
    ADD CONSTRAINT network_security_holds_pkey PRIMARY KEY (id);


--
-- Name: network_security_holds network_security_holds_source_event_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_security_holds
    ADD CONSTRAINT network_security_holds_source_event_id_key UNIQUE (source_event_id);


--
-- Name: network_security_holds network_security_holds_source_transfer_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_security_holds
    ADD CONSTRAINT network_security_holds_source_transfer_id_key UNIQUE (source_transfer_id);


--
-- Name: network_site_dns_mappings network_site_dns_mappings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_site_dns_mappings
    ADD CONSTRAINT network_site_dns_mappings_pkey PRIMARY KEY (tenant_id, workspace_id, resource_id, runtime_id);


--
-- Name: network_vpn_connection_intents network_vpn_connection_intents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_intents
    ADD CONSTRAINT network_vpn_connection_intents_pkey PRIMARY KEY (id);


--
-- Name: network_vpn_connection_requests network_vpn_connection_requests_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_requests
    ADD CONSTRAINT network_vpn_connection_requests_pkey PRIMARY KEY (tenant_id, workspace_id, runtime_id, request_id);


--
-- Name: network_vpn_decisions network_vpn_decisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_decisions
    ADD CONSTRAINT network_vpn_decisions_pkey PRIMARY KEY (id);


--
-- Name: network_vpn_document_revisions network_vpn_document_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_document_revisions
    ADD CONSTRAINT network_vpn_document_revisions_pkey PRIMARY KEY (document_id, revision);


--
-- Name: network_vpn_documents network_vpn_documents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_documents
    ADD CONSTRAINT network_vpn_documents_pkey PRIMARY KEY (id);


--
-- Name: network_vpn_revocations network_vpn_revocations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_revocations
    ADD CONSTRAINT network_vpn_revocations_pkey PRIMARY KEY (tenant_id, workspace_id, subject_id, device_id, site_id);


--
-- Name: network_wireguard_peers network_wireguard_peers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_wireguard_peers
    ADD CONSTRAINT network_wireguard_peers_pkey PRIMARY KEY (id);


--
-- Name: network_wireguard_peers network_wireguard_peers_tenant_id_workspace_id_session_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_wireguard_peers
    ADD CONSTRAINT network_wireguard_peers_tenant_id_workspace_id_session_id_key UNIQUE (tenant_id, workspace_id, session_id);


--
-- Name: network_workload_bindings network_workload_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_workload_bindings
    ADD CONSTRAINT network_workload_bindings_pkey PRIMARY KEY (id);


--
-- Name: network_workload_bindings network_workload_bindings_tenant_id_workspace_id_runtime_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_workload_bindings
    ADD CONSTRAINT network_workload_bindings_tenant_id_workspace_id_runtime_id_key UNIQUE (tenant_id, workspace_id, runtime_id);


--
-- Name: notification_channels notification_channels_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_channels
    ADD CONSTRAINT notification_channels_pkey PRIMARY KEY (id);


--
-- Name: notification_policies notification_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_policies
    ADD CONSTRAINT notification_policies_pkey PRIMARY KEY (id);


--
-- Name: notification_templates notification_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.notification_templates
    ADD CONSTRAINT notification_templates_pkey PRIMARY KEY (id);


--
-- Name: observability_dashboards observability_dashboards_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.observability_dashboards
    ADD CONSTRAINT observability_dashboards_pkey PRIMARY KEY (id);


--
-- Name: oncall_assignment_rules oncall_assignment_rules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oncall_assignment_rules
    ADD CONSTRAINT oncall_assignment_rules_pkey PRIMARY KEY (id);


--
-- Name: oncall_escalation_policies oncall_escalation_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oncall_escalation_policies
    ADD CONSTRAINT oncall_escalation_policies_pkey PRIMARY KEY (id);


--
-- Name: oncall_rotations oncall_rotations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oncall_rotations
    ADD CONSTRAINT oncall_rotations_pkey PRIMARY KEY (id);


--
-- Name: oncall_schedules oncall_schedules_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oncall_schedules
    ADD CONSTRAINT oncall_schedules_pkey PRIMARY KEY (id);


--
-- Name: operation_logs operation_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.operation_logs
    ADD CONSTRAINT operation_logs_pkey PRIMARY KEY (id);


--
-- Name: personal_access_tokens personal_access_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.personal_access_tokens
    ADD CONSTRAINT personal_access_tokens_pkey PRIMARY KEY (id);


--
-- Name: personal_announcements personal_announcements_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.personal_announcements
    ADD CONSTRAINT personal_announcements_pkey PRIMARY KEY (id);


--
-- Name: platform_conditional_mutation_receipts platform_conditional_mutation_receipts_actor_id_key_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.platform_conditional_mutation_receipts
    ADD CONSTRAINT platform_conditional_mutation_receipts_actor_id_key_hash_key UNIQUE (actor_id, key_hash);


--
-- Name: platform_conditional_mutation_receipts platform_conditional_mutation_receipts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.platform_conditional_mutation_receipts
    ADD CONSTRAINT platform_conditional_mutation_receipts_pkey PRIMARY KEY (id);


--
-- Name: platform_pod_executions platform_pod_executions_actor_id_key_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.platform_pod_executions
    ADD CONSTRAINT platform_pod_executions_actor_id_key_hash_key UNIQUE (actor_id, key_hash);


--
-- Name: platform_pod_executions platform_pod_executions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.platform_pod_executions
    ADD CONSTRAINT platform_pod_executions_pkey PRIMARY KEY (id);


--
-- Name: platform_pod_terminals platform_pod_terminals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.platform_pod_terminals
    ADD CONSTRAINT platform_pod_terminals_pkey PRIMARY KEY (id);


--
-- Name: platform_resource_creation_batches platform_resource_creation_batches_identity_unique; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.platform_resource_creation_batches
    ADD CONSTRAINT platform_resource_creation_batches_identity_unique UNIQUE (actor_id, cluster_id, idempotency_key);


--
-- Name: platform_resource_creation_batches platform_resource_creation_batches_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.platform_resource_creation_batches
    ADD CONSTRAINT platform_resource_creation_batches_pkey PRIMARY KEY (id);


--
-- Name: platform_resource_creation_documents platform_resource_creation_documents_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.platform_resource_creation_documents
    ADD CONSTRAINT platform_resource_creation_documents_pkey PRIMARY KEY (batch_id, document_index);


--
-- Name: plugin_previous_releases plugin_previous_releases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.plugin_previous_releases
    ADD CONSTRAINT plugin_previous_releases_pkey PRIMARY KEY (plugin_id);


--
-- Name: policies policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.policies
    ADD CONSTRAINT policies_pkey PRIMARY KEY (id);


--
-- Name: port_forward_sessions port_forward_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.port_forward_sessions
    ADD CONSTRAINT port_forward_sessions_pkey PRIMARY KEY (session_id);


--
-- Name: portal_onboarding_progress portal_onboarding_progress_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.portal_onboarding_progress
    ADD CONSTRAINT portal_onboarding_progress_pkey PRIMARY KEY (user_id);


--
-- Name: projects projects_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_pkey PRIMARY KEY (id);


--
-- Name: projects projects_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_slug_key UNIQUE (slug);


--
-- Name: registry_connections registry_connections_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.registry_connections
    ADD CONSTRAINT registry_connections_pkey PRIMARY KEY (id);


--
-- Name: release_bundles release_bundles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.release_bundles
    ADD CONSTRAINT release_bundles_pkey PRIMARY KEY (id);


--
-- Name: release_targets release_targets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.release_targets
    ADD CONSTRAINT release_targets_pkey PRIMARY KEY (id);


--
-- Name: repositories repositories_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.repositories
    ADD CONSTRAINT repositories_pkey PRIMARY KEY (id);


--
-- Name: roles roles_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.roles
    ADD CONSTRAINT roles_name_key UNIQUE (name);


--
-- Name: roles roles_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.roles
    ADD CONSTRAINT roles_pkey PRIMARY KEY (id);


--
-- Name: runtime_config_applications runtime_config_applications_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.runtime_config_applications
    ADD CONSTRAINT runtime_config_applications_pkey PRIMARY KEY (id);


--
-- Name: runtime_config_revisions runtime_config_revisions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.runtime_config_revisions
    ADD CONSTRAINT runtime_config_revisions_pkey PRIMARY KEY (id);


--
-- Name: runtime_config_revisions runtime_config_revisions_version_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.runtime_config_revisions
    ADD CONSTRAINT runtime_config_revisions_version_key UNIQUE (version);


--
-- Name: runtime_config_state runtime_config_state_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.runtime_config_state
    ADD CONSTRAINT runtime_config_state_pkey PRIMARY KEY (id);


--
-- Name: runtime_slot_owners runtime_slot_owners_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.runtime_slot_owners
    ADD CONSTRAINT runtime_slot_owners_pkey PRIMARY KEY (workload_uid);


--
-- Name: scope_grants scope_grants_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scope_grants
    ADD CONSTRAINT scope_grants_pkey PRIMARY KEY (id);


--
-- Name: secret_leases secret_leases_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.secret_leases
    ADD CONSTRAINT secret_leases_pkey PRIMARY KEY (id);


--
-- Name: secret_leases secret_leases_token_hash_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.secret_leases
    ADD CONSTRAINT secret_leases_token_hash_key UNIQUE (token_hash);


--
-- Name: secret_versions secret_versions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.secret_versions
    ADD CONSTRAINT secret_versions_pkey PRIMARY KEY (secret_id, version);


--
-- Name: secrets secrets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.secrets
    ADD CONSTRAINT secrets_pkey PRIMARY KEY (id);


--
-- Name: secrets secrets_scope_type_scope_id_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.secrets
    ADD CONSTRAINT secrets_scope_type_scope_id_name_key UNIQUE (scope_type, scope_id, name);


--
-- Name: service_account_tokens service_account_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_account_tokens
    ADD CONSTRAINT service_account_tokens_pkey PRIMARY KEY (id);


--
-- Name: service_accounts service_accounts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_accounts
    ADD CONSTRAINT service_accounts_pkey PRIMARY KEY (id);


--
-- Name: sessions sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (id);


--
-- Name: sessions sessions_refresh_token_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_refresh_token_id_key UNIQUE (refresh_token_id);


--
-- Name: software_packages software_packages_object_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.software_packages
    ADD CONSTRAINT software_packages_object_key_key UNIQUE (object_key);


--
-- Name: software_packages software_packages_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.software_packages
    ADD CONSTRAINT software_packages_pkey PRIMARY KEY (id);


--
-- Name: software_packages software_packages_tenant_id_workspace_id_software_id_versio_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.software_packages
    ADD CONSTRAINT software_packages_tenant_id_workspace_id_software_id_versio_key UNIQUE (tenant_id, workspace_id, software_id, version, platform, arch);


--
-- Name: space_map_activity space_map_activity_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.space_map_activity
    ADD CONSTRAINT space_map_activity_pkey PRIMARY KEY (user_id);


--
-- Name: space_map_floors space_map_floors_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.space_map_floors
    ADD CONSTRAINT space_map_floors_pkey PRIMARY KEY (id);


--
-- Name: system_integration_credentials system_integration_credentials_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.system_integration_credentials
    ADD CONSTRAINT system_integration_credentials_pkey PRIMARY KEY (integration_id, credential_key);


--
-- Name: system_integrations system_integrations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.system_integrations
    ADD CONSTRAINT system_integrations_pkey PRIMARY KEY (id);


--
-- Name: teams teams_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.teams
    ADD CONSTRAINT teams_pkey PRIMARY KEY (id);


--
-- Name: teams teams_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.teams
    ADD CONSTRAINT teams_slug_key UNIQUE (slug);


--
-- Name: template_update_candidates template_update_candidates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.template_update_candidates
    ADD CONSTRAINT template_update_candidates_pkey PRIMARY KEY (id);


--
-- Name: template_update_policies template_update_policies_kind_template_id_target_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.template_update_policies
    ADD CONSTRAINT template_update_policies_kind_template_id_target_id_key UNIQUE (kind, template_id, target_id);


--
-- Name: template_update_policies template_update_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.template_update_policies
    ADD CONSTRAINT template_update_policies_pkey PRIMARY KEY (id);


--
-- Name: template_update_previews template_update_previews_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.template_update_previews
    ADD CONSTRAINT template_update_previews_pkey PRIMARY KEY (id);


--
-- Name: ai_evaluation_results uq_ai_evaluation_results_ordinal; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_results
    ADD CONSTRAINT uq_ai_evaluation_results_ordinal UNIQUE (run_id, ordinal);


--
-- Name: user_identities user_identities_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_identities
    ADD CONSTRAINT user_identities_pkey PRIMARY KEY (id);


--
-- Name: user_identities user_identities_provider_type_provider_id_provider_user_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_identities
    ADD CONSTRAINT user_identities_provider_type_provider_id_provider_user_id_key UNIQUE (provider_type, provider_id, provider_user_id);


--
-- Name: user_password_credentials user_password_credentials_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_password_credentials
    ADD CONSTRAINT user_password_credentials_pkey PRIMARY KEY (user_id);


--
-- Name: user_project_bindings user_project_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_project_bindings
    ADD CONSTRAINT user_project_bindings_pkey PRIMARY KEY (id);


--
-- Name: user_project_bindings user_project_bindings_user_id_project_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_project_bindings
    ADD CONSTRAINT user_project_bindings_user_id_project_id_key UNIQUE (user_id, project_id);


--
-- Name: user_role_bindings user_role_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_role_bindings
    ADD CONSTRAINT user_role_bindings_pkey PRIMARY KEY (id);


--
-- Name: user_role_bindings user_role_bindings_user_id_role_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_role_bindings
    ADD CONSTRAINT user_role_bindings_user_id_role_id_key UNIQUE (user_id, role_id);


--
-- Name: user_team_bindings user_team_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_team_bindings
    ADD CONSTRAINT user_team_bindings_pkey PRIMARY KEY (id);


--
-- Name: user_team_bindings user_team_bindings_user_id_team_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_team_bindings
    ADD CONSTRAINT user_team_bindings_user_id_team_id_key UNIQUE (user_id, team_id);


--
-- Name: users users_email_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_email_key UNIQUE (email);


--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);


--
-- Name: users users_username_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_username_key UNIQUE (username);


--
-- Name: virtualization_capacity_observations virtualization_capacity_observations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_capacity_observations
    ADD CONSTRAINT virtualization_capacity_observations_pkey PRIMARY KEY (source_id);


--
-- Name: virtualization_capacity_policies virtualization_capacity_policies_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_capacity_policies
    ADD CONSTRAINT virtualization_capacity_policies_pkey PRIMARY KEY (source_id);


--
-- Name: virtualization_capacity_reservations virtualization_capacity_reservations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_capacity_reservations
    ADD CONSTRAINT virtualization_capacity_reservations_pkey PRIMARY KEY (task_id);


--
-- Name: virtualization_capacity_sources virtualization_capacity_sources_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_capacity_sources
    ADD CONSTRAINT virtualization_capacity_sources_pkey PRIMARY KEY (connection_id);


--
-- Name: virtualization_connections virtualization_connections_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_connections
    ADD CONSTRAINT virtualization_connections_pkey PRIMARY KEY (id);


--
-- Name: virtualization_flavors virtualization_flavors_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_flavors
    ADD CONSTRAINT virtualization_flavors_pkey PRIMARY KEY (id);


--
-- Name: virtualization_images virtualization_images_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_images
    ADD CONSTRAINT virtualization_images_pkey PRIMARY KEY (id);


--
-- Name: virtualization_images virtualization_images_provider_connection_id_external_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_images
    ADD CONSTRAINT virtualization_images_provider_connection_id_external_id_key UNIQUE (provider, connection_id, external_id);


--
-- Name: virtualization_task_logs virtualization_task_logs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_task_logs
    ADD CONSTRAINT virtualization_task_logs_pkey PRIMARY KEY (id);


--
-- Name: virtualization_tasks virtualization_tasks_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_tasks
    ADD CONSTRAINT virtualization_tasks_pkey PRIMARY KEY (id);


--
-- Name: virtualization_vm_access_bindings virtualization_vm_access_bindings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_vm_access_bindings
    ADD CONSTRAINT virtualization_vm_access_bindings_pkey PRIMARY KEY (vm_id);


--
-- Name: virtualization_vm_ssh_sessions virtualization_vm_ssh_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_vm_ssh_sessions
    ADD CONSTRAINT virtualization_vm_ssh_sessions_pkey PRIMARY KEY (id);


--
-- Name: virtualization_vms virtualization_vms_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_vms
    ADD CONSTRAINT virtualization_vms_pkey PRIMARY KEY (id);


--
-- Name: virtualization_vms virtualization_vms_provider_connection_id_external_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_vms
    ADD CONSTRAINT virtualization_vms_provider_connection_id_external_id_key UNIQUE (provider, connection_id, external_id);


--
-- Name: virtualization_worker_pools virtualization_worker_pools_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_worker_pools
    ADD CONSTRAINT virtualization_worker_pools_pkey PRIMARY KEY (id);


--
-- Name: workflow_approvals workflow_approvals_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workflow_approvals
    ADD CONSTRAINT workflow_approvals_pkey PRIMARY KEY (id);


--
-- Name: workflow_request_receipts workflow_request_receipts_actor_id_request_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workflow_request_receipts
    ADD CONSTRAINT workflow_request_receipts_actor_id_request_key_key UNIQUE (actor_id, request_key);


--
-- Name: workflow_request_receipts workflow_request_receipts_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workflow_request_receipts
    ADD CONSTRAINT workflow_request_receipts_pkey PRIMARY KEY (id);


--
-- Name: workflow_request_receipts workflow_request_receipts_run_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workflow_request_receipts
    ADD CONSTRAINT workflow_request_receipts_run_id_key UNIQUE (run_id);


--
-- Name: workflow_runs workflow_runs_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workflow_runs
    ADD CONSTRAINT workflow_runs_pkey PRIMARY KEY (id);


--
-- Name: workflow_templates workflow_templates_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workflow_templates
    ADD CONSTRAINT workflow_templates_pkey PRIMARY KEY (id);


--
-- Name: workflow_templates workflow_templates_template_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workflow_templates
    ADD CONSTRAINT workflow_templates_template_key_key UNIQUE (template_key);


--
-- Name: ai_inspection_alert_occurrence; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX ai_inspection_alert_occurrence ON public.ai_inspection_runs USING btree (task_id, ((report ->> 'registrationRevision'::text)), ((report ->> 'eventId'::text)), ((report ->> 'eventOccurrence'::text))) WHERE ((report ->> 'eventId'::text) IS NOT NULL);


--
-- Name: ai_inspection_alert_registrations; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_inspection_alert_registrations ON public.ai_inspection_tasks USING btree ((((capability_config -> 'trigger'::text) ->> 'alertRuleId'::text))) WHERE (enabled AND ((capability_config -> 'capabilityPlan'::text) IS NOT NULL));


--
-- Name: ai_inspection_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_inspection_pending ON public.ai_inspection_runs USING btree (created_at, id) WHERE (status = 'queued'::text);


--
-- Name: ai_memory_sync_document; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_memory_sync_document ON public.ai_memory_sync_outbox USING btree (document_id);


--
-- Name: ai_memory_sync_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_memory_sync_pending ON public.ai_memory_sync_outbox USING btree (next_attempt_at) WHERE (state = ANY (ARRAY['pending'::text, 'retry'::text, 'unknown'::text]));


--
-- Name: ai_memory_sync_revalidation; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_memory_sync_revalidation ON public.ai_memory_sync_outbox USING btree (next_attempt_at) WHERE ((kind = 'retain'::text) AND attempted AND (state = ANY (ARRAY['done'::text, 'failed'::text])));


--
-- Name: ai_message_search_order; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_message_search_order ON public.ai_messages USING btree (created_at DESC, id DESC);


--
-- Name: ai_personal_commands_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_personal_commands_owner ON public.ai_personal_commands USING btree (created_by, assistant_id, updated_at DESC);


--
-- Name: ai_personal_feed_due; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_personal_feed_due ON public.ai_personal_feed_settings USING btree (next_update_at) WHERE auto_update;


--
-- Name: ai_personal_feed_history; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_personal_feed_history ON public.ai_personal_feed_items USING btree (owner, created_at DESC, id DESC) WHERE (NOT hidden);


--
-- Name: ai_workbench_runtime_profile_revocations; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX ai_workbench_runtime_profile_revocations ON public.ai_workbench_runtime_profile_revisions USING btree (profile_id, revision) WHERE (NOT enabled);


--
-- Name: assistant_mesh_assets_kind_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_assets_kind_created ON public.assistant_mesh_assets USING btree (kind, created_at DESC, id DESC);


--
-- Name: assistant_mesh_assets_owner_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_assets_owner_created ON public.assistant_mesh_assets USING btree (owner_id, created_at DESC, id DESC);


--
-- Name: assistant_mesh_delegations_caller_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_delegations_caller_created ON public.assistant_mesh_delegations USING btree (caller_id, created_at DESC, id DESC);


--
-- Name: assistant_mesh_delegations_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_delegations_expiry ON public.assistant_mesh_delegations USING btree (expires_at) WHERE (status = ANY (ARRAY['awaiting_owner_approval'::text, 'approved'::text, 'executing'::text, 'awaiting_confirmation'::text]));


--
-- Name: assistant_mesh_delegations_owner_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_delegations_owner_created ON public.assistant_mesh_delegations USING btree (owner_id, created_at DESC, id DESC);


--
-- Name: assistant_mesh_delegations_owner_open; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_delegations_owner_open ON public.assistant_mesh_delegations USING btree (owner_id, created_at) WHERE (status = ANY (ARRAY['awaiting_owner_approval'::text, 'approved'::text, 'executing'::text, 'awaiting_confirmation'::text]));


--
-- Name: assistant_mesh_delegations_pair_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_delegations_pair_created ON public.assistant_mesh_delegations USING btree (caller_id, owner_id, created_at);


--
-- Name: assistant_mesh_delegations_result_retention; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_delegations_result_retention ON public.assistant_mesh_delegations USING btree (closed_at) WHERE ((result <> ''::text) OR (result_hash IS NOT NULL));


--
-- Name: assistant_mesh_delegations_visit_window; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_delegations_visit_window ON public.assistant_mesh_delegations USING btree (created_at DESC, id DESC) INCLUDE (caller_id, owner_id) WHERE (caller_id <> owner_id);


--
-- Name: assistant_mesh_feishu_jobs_answer_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX assistant_mesh_feishu_jobs_answer_owner ON public.assistant_mesh_feishu_jobs USING btree (scope, inquiry_id) WHERE ((inquiry_id <> ''::text) AND (stage = ANY (ARRAY['answer'::text, 'done'::text])));


--
-- Name: assistant_mesh_feishu_jobs_due; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_feishu_jobs_due ON public.assistant_mesh_feishu_jobs USING btree (scope, next_at, id) WHERE (stage <> 'done'::text);


--
-- Name: assistant_mesh_feishu_jobs_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_feishu_jobs_expiry ON public.assistant_mesh_feishu_jobs USING btree (expires_at);


--
-- Name: assistant_mesh_inquiries_caller_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiries_caller_created ON public.assistant_mesh_inquiries USING btree (caller_id, created_at DESC, id DESC);


--
-- Name: assistant_mesh_inquiries_caller_created_window; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiries_caller_created_window ON public.assistant_mesh_inquiries USING btree (caller_id, created_at);


--
-- Name: assistant_mesh_inquiries_owner_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiries_owner_created ON public.assistant_mesh_inquiries USING btree (owner_id, created_at DESC, id DESC);


--
-- Name: assistant_mesh_inquiries_owner_pending_due; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiries_owner_pending_due ON public.assistant_mesh_inquiries USING btree (owner_id, due_at) WHERE (status = 'pending'::text);


--
-- Name: assistant_mesh_inquiries_pair_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiries_pair_created ON public.assistant_mesh_inquiries USING btree (caller_id, owner_id, created_at);


--
-- Name: assistant_mesh_inquiries_pending_merge; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiries_pending_merge ON public.assistant_mesh_inquiries USING btree (caller_id, owner_id, question_key, created_at DESC) WHERE (status = ANY (ARRAY['pending'::text, 'processing'::text]));


--
-- Name: assistant_mesh_inquiries_processing; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiries_processing ON public.assistant_mesh_inquiries USING btree (created_at) WHERE (status = 'processing'::text);


--
-- Name: assistant_mesh_inquiries_purge_after; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiries_purge_after ON public.assistant_mesh_inquiries USING btree (purge_after) WHERE (purge_after IS NOT NULL);


--
-- Name: assistant_mesh_inquiries_visit_window; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiries_visit_window ON public.assistant_mesh_inquiries USING btree (created_at DESC, id DESC) INCLUDE (caller_id, owner_id) WHERE (caller_id <> owner_id);


--
-- Name: assistant_mesh_inquiry_aliases_inquiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_inquiry_aliases_inquiry ON public.assistant_mesh_inquiry_aliases USING btree (inquiry_id);


--
-- Name: assistant_mesh_profiles_open_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX assistant_mesh_profiles_open_owner ON public.assistant_mesh_profiles USING btree (owner_id) WHERE open;


--
-- Name: content_transfer_audit_destination; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX content_transfer_audit_destination ON public.content_transfer_audit USING btree (destination_id, id DESC);


--
-- Name: content_transfer_record_network_hold; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX content_transfer_record_network_hold ON public.content_transfer_records USING btree (((metadata ->> 'networkHoldId'::text))) WHERE (metadata ? 'networkHoldId'::text);


--
-- Name: content_transfer_records_destination; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX content_transfer_records_destination ON public.content_transfer_records USING btree (destination_id, created_at DESC, id DESC);


--
-- Name: content_transfer_records_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX content_transfer_records_owner ON public.content_transfer_records USING btree (actor_id, created_at DESC, id DESC);


--
-- Name: delivery_batches_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX delivery_batches_created ON public.delivery_batches USING btree (created_at DESC);


--
-- Name: delivery_batches_targets; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX delivery_batches_targets ON public.delivery_batches USING gin (((snapshot -> 'targets'::text)));


--
-- Name: delivery_document_import_actor_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX delivery_document_import_actor_key ON public.delivery_document_imports USING btree (actor_id, idempotency_key) WHERE (idempotency_key IS NOT NULL);


--
-- Name: delivery_document_import_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX delivery_document_import_expiry ON public.delivery_document_imports USING btree (expires_at) WHERE (result IS NULL);


--
-- Name: delivery_template_sync_apply_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX delivery_template_sync_apply_key ON public.delivery_template_sync_runs USING btree (source_id, actor_id, apply_key) WHERE (apply_key IS NOT NULL);


--
-- Name: delivery_template_sync_history; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX delivery_template_sync_history ON public.delivery_template_sync_runs USING btree (source_id, created_at DESC, id);


--
-- Name: delivery_trigger_events_active_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX delivery_trigger_events_active_idx ON public.delivery_trigger_events USING btree (trigger_id) WHERE (status = 'processing'::text);


--
-- Name: delivery_trigger_events_claim_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX delivery_trigger_events_claim_idx ON public.delivery_trigger_events USING btree (status, created_at, id);


--
-- Name: delivery_trigger_events_history_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX delivery_trigger_events_history_idx ON public.delivery_trigger_events USING btree (trigger_id, created_at DESC, id);


--
-- Name: delivery_triggers_target_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX delivery_triggers_target_idx ON public.delivery_triggers USING btree (target_kind, target_id, created_at, id);


--
-- Name: delivery_workflows_actor_creation_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX delivery_workflows_actor_creation_key ON public.delivery_workflows USING btree (created_by, creation_key) WHERE (creation_key IS NOT NULL);


--
-- Name: docker_host_agent_installations_active_host_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX docker_host_agent_installations_active_host_idx ON public.docker_host_agent_installations USING btree (host_id) WHERE ((runtime_token_hash IS NOT NULL) AND (revoked_at IS NULL));


--
-- Name: docker_host_agent_installations_runtime_token_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX docker_host_agent_installations_runtime_token_idx ON public.docker_host_agent_installations USING btree (runtime_token_hash) WHERE ((runtime_token_hash IS NOT NULL) AND (revoked_at IS NULL));


--
-- Name: docker_hosts_resource_uid_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX docker_hosts_resource_uid_idx ON public.docker_hosts USING btree (resource_uid);


--
-- Name: docker_native_terminals_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX docker_native_terminals_actor ON public.docker_native_terminals USING btree (actor_id, id);


--
-- Name: docker_native_terminals_admission; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX docker_native_terminals_admission ON public.docker_native_terminals USING btree (deadline_at) WHERE (status = ANY (ARRAY['pending'::text, 'active'::text, 'closing'::text]));


--
-- Name: docker_native_terminals_cleanup; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX docker_native_terminals_cleanup ON public.docker_native_terminals USING btree (closed_at) WHERE (status = ANY (ARRAY['closed'::text, 'expired'::text]));


--
-- Name: docker_projects_resource_uid_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX docker_projects_resource_uid_idx ON public.docker_projects USING btree (resource_uid);


--
-- Name: docker_volume_dlp_events_hold; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX docker_volume_dlp_events_hold ON public.docker_volume_dlp_events USING btree (((metadata ->> 'networkHoldId'::text))) WHERE (action = 'transfer'::text);


--
-- Name: docker_volume_dlp_events_project_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX docker_volume_dlp_events_project_time ON public.docker_volume_dlp_events USING btree (project_id, created_at DESC, id DESC);


--
-- Name: docker_volume_dlp_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX docker_volume_dlp_pending ON public.docker_volume_dlp_appeals USING btree (project_id, actor_id) WHERE (status = 'pending'::text);


--
-- Name: endpoint_channel_events_device; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX endpoint_channel_events_device ON public.endpoint_channel_events USING btree (device_id, id DESC);


--
-- Name: endpoint_channel_reports_device; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX endpoint_channel_reports_device ON public.endpoint_channel_reports USING btree (device_id, received_at DESC);


--
-- Name: environment_service_reference_candidates_application; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX environment_service_reference_candidates_application ON public.environment_service_reference_candidates USING btree (application_id);


--
-- Name: environment_service_reference_candidates_service; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX environment_service_reference_candidates_service ON public.environment_service_reference_candidates USING btree (service_id);


--
-- Name: environment_service_reference_targets_source; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX environment_service_reference_targets_source ON public.environment_service_reference_targets USING btree (target_id);


--
-- Name: environment_service_references_source; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX environment_service_references_source ON public.environment_service_references USING btree (source_binding_id, service_id, id);


--
-- Name: execution_tasks_delivery_node_attempt_uidx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX execution_tasks_delivery_node_attempt_uidx ON public.execution_tasks USING btree (((payload ->> 'workflowRunId'::text)), ((payload ->> 'workflowNodeId'::text)), ((payload ->> 'workflowAttempt'::text))) WHERE ((payload ->> 'workflowScope'::text) = 'delivery_batch'::text);


--
-- Name: identity_mfa_challenges_cleanup_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX identity_mfa_challenges_cleanup_idx ON public.identity_mfa_challenges USING btree (expires_at) WHERE (consumed_at IS NULL);


--
-- Name: identity_mfa_challenges_lookup_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX identity_mfa_challenges_lookup_idx ON public.identity_mfa_challenges USING btree (id, user_id, session_id);


--
-- Name: identity_mfa_credentials_active_totp_uq; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX identity_mfa_credentials_active_totp_uq ON public.identity_mfa_credentials USING btree (user_id) WHERE ((credential_type = 'totp'::text) AND (revoked_at IS NULL));


--
-- Name: identity_mfa_credentials_external_id_uq; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX identity_mfa_credentials_external_id_uq ON public.identity_mfa_credentials USING btree (credential_type, external_id) WHERE (external_id IS NOT NULL);


--
-- Name: identity_mfa_credentials_user_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX identity_mfa_credentials_user_idx ON public.identity_mfa_credentials USING btree (user_id, created_at DESC) WHERE (revoked_at IS NULL);


--
-- Name: identity_recovery_codes_user_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX identity_recovery_codes_user_idx ON public.identity_recovery_codes USING btree (user_id, created_at DESC) WHERE (used_at IS NULL);


--
-- Name: idx_ai_access_policies_client; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_access_policies_client ON public.ai_access_policies USING btree (ai_client_id);


--
-- Name: idx_ai_access_policies_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_access_policies_subject ON public.ai_access_policies USING btree (subject_type, subject_id);


--
-- Name: idx_ai_agent_provider_registry_acks_observed; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_agent_provider_registry_acks_observed ON public.ai_agent_provider_registry_acks USING btree (observed_at DESC, runner_id);


--
-- Name: idx_ai_agent_runs_provider_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_agent_runs_provider_status ON public.ai_agent_runs USING btree (provider_id, status);


--
-- Name: idx_ai_agent_runs_root_cause_run; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_agent_runs_root_cause_run ON public.ai_agent_runs USING btree (root_cause_run_id);


--
-- Name: idx_ai_agent_runs_session_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_agent_runs_session_created_at ON public.ai_agent_runs USING btree (session_id, created_at DESC);


--
-- Name: idx_ai_agent_runs_status_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_agent_runs_status_created_at ON public.ai_agent_runs USING btree (status, created_at);


--
-- Name: idx_ai_analysis_profiles_mode_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_analysis_profiles_mode_enabled ON public.ai_analysis_profiles USING btree (mode, enabled);


--
-- Name: idx_ai_automation_policies_trigger_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_automation_policies_trigger_enabled ON public.ai_automation_policies USING btree (trigger_type, enabled);


--
-- Name: idx_ai_clients_kind_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_clients_kind_status ON public.ai_clients USING btree (kind, status);


--
-- Name: idx_ai_data_sources_kind_backend_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_data_sources_kind_backend_enabled ON public.ai_data_sources USING btree (source_kind, backend_type, enabled);


--
-- Name: idx_ai_data_sources_type_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_data_sources_type_enabled ON public.ai_data_sources USING btree (source_type, enabled);


--
-- Name: idx_ai_data_sources_validation_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_data_sources_validation_status ON public.ai_data_sources USING btree (validation_status, last_validated_at DESC);


--
-- Name: idx_ai_environment_leases_gc; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_environment_leases_gc ON public.ai_environment_leases USING btree (status, expires_at);


--
-- Name: idx_ai_evaluation_datasets_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_evaluation_datasets_created ON public.ai_evaluation_datasets USING btree (created_at DESC, id, version);


--
-- Name: idx_ai_evaluation_gate_decisions_candidate; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_evaluation_gate_decisions_candidate ON public.ai_evaluation_gate_decisions USING btree (candidate_run_id, evaluated_at);


--
-- Name: idx_ai_evaluation_runs_dataset; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_evaluation_runs_dataset ON public.ai_evaluation_runs USING btree (dataset_id, dataset_version, started_at DESC);


--
-- Name: idx_ai_evaluation_runs_started; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_evaluation_runs_started ON public.ai_evaluation_runs USING btree (started_at DESC, id);


--
-- Name: idx_ai_evaluation_sample_attempts_run; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_evaluation_sample_attempts_run ON public.ai_evaluation_sample_attempts USING btree (run_id, completed_at);


--
-- Name: idx_ai_gateway_approval_requests_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_approval_requests_actor ON public.ai_gateway_approval_requests USING btree (actor_type, actor_id, created_at DESC);


--
-- Name: idx_ai_gateway_approval_requests_client; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_approval_requests_client ON public.ai_gateway_approval_requests USING btree (ai_client_id, created_at DESC);


--
-- Name: idx_ai_gateway_approval_requests_expires; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_approval_requests_expires ON public.ai_gateway_approval_requests USING btree (status, expires_at);


--
-- Name: idx_ai_gateway_approval_requests_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_approval_requests_status ON public.ai_gateway_approval_requests USING btree (status, created_at DESC);


--
-- Name: idx_ai_gateway_approval_requests_tool; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_approval_requests_tool ON public.ai_gateway_approval_requests USING btree (tool_name, created_at DESC);


--
-- Name: idx_ai_gateway_audit_logs_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_audit_logs_actor ON public.ai_gateway_audit_logs USING btree (actor_type, actor_id, created_at DESC);


--
-- Name: idx_ai_gateway_audit_logs_client; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_audit_logs_client ON public.ai_gateway_audit_logs USING btree (ai_client_id, created_at DESC);


--
-- Name: idx_ai_gateway_audit_logs_tool; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_audit_logs_tool ON public.ai_gateway_audit_logs USING btree (tool_name, created_at DESC);


--
-- Name: idx_ai_gateway_llm_cache_entries_cache_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_ai_gateway_llm_cache_entries_cache_key ON public.ai_gateway_llm_cache_entries USING btree (cache_key);


--
-- Name: idx_ai_gateway_llm_cache_entries_expires; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_cache_entries_expires ON public.ai_gateway_llm_cache_entries USING btree (expires_at);


--
-- Name: idx_ai_gateway_llm_cache_entries_model; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_cache_entries_model ON public.ai_gateway_llm_cache_entries USING btree (public_model, status, updated_at DESC);


--
-- Name: idx_ai_gateway_llm_cache_entries_upstream; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_cache_entries_upstream ON public.ai_gateway_llm_cache_entries USING btree (upstream_id, updated_at DESC);


--
-- Name: idx_ai_gateway_llm_call_logs_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_call_logs_actor ON public.ai_gateway_llm_call_logs USING btree (actor_type, actor_id, created_at DESC);


--
-- Name: idx_ai_gateway_llm_call_logs_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_call_logs_created_at ON public.ai_gateway_llm_call_logs USING btree (created_at DESC);


--
-- Name: idx_ai_gateway_llm_call_logs_public_model; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_call_logs_public_model ON public.ai_gateway_llm_call_logs USING btree (public_model, created_at DESC);


--
-- Name: idx_ai_gateway_llm_call_logs_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_call_logs_status ON public.ai_gateway_llm_call_logs USING btree (status, created_at DESC);


--
-- Name: idx_ai_gateway_llm_call_logs_token; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_call_logs_token ON public.ai_gateway_llm_call_logs USING btree (token_id, created_at DESC);


--
-- Name: idx_ai_gateway_llm_call_logs_upstream; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_call_logs_upstream ON public.ai_gateway_llm_call_logs USING btree (upstream_id, created_at DESC);


--
-- Name: idx_ai_gateway_llm_health_events_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_health_events_status ON public.ai_gateway_llm_health_events USING btree (status, created_at DESC);


--
-- Name: idx_ai_gateway_llm_health_events_upstream; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_health_events_upstream ON public.ai_gateway_llm_health_events USING btree (upstream_id, created_at DESC);


--
-- Name: idx_ai_gateway_llm_model_routes_public_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_model_routes_public_enabled ON public.ai_gateway_llm_model_routes USING btree (public_model, enabled);


--
-- Name: idx_ai_gateway_llm_model_routes_upstream; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_model_routes_upstream ON public.ai_gateway_llm_model_routes USING btree (upstream_id);


--
-- Name: idx_ai_gateway_llm_upstreams_provider_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_llm_upstreams_provider_status ON public.ai_gateway_llm_upstreams USING btree (provider_kind, status);


--
-- Name: idx_ai_gateway_rate_limit_counters_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_rate_limit_counters_actor ON public.ai_gateway_rate_limit_counters USING btree (actor_type, actor_id, window_end);


--
-- Name: idx_ai_gateway_rate_limit_counters_client_tool; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_rate_limit_counters_client_tool ON public.ai_gateway_rate_limit_counters USING btree (ai_client_id, tool_name, window_end);


--
-- Name: idx_ai_gateway_rate_limit_counters_policy_window; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_rate_limit_counters_policy_window ON public.ai_gateway_rate_limit_counters USING btree (policy_id, window_start, window_end);


--
-- Name: idx_ai_gateway_rate_limit_counters_window_end; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_rate_limit_counters_window_end ON public.ai_gateway_rate_limit_counters USING btree (window_end);


--
-- Name: idx_ai_gateway_rate_limit_states_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_rate_limit_states_actor ON public.ai_gateway_rate_limit_states USING btree (actor_type, actor_id, updated_at);


--
-- Name: idx_ai_gateway_rate_limit_states_client_tool; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_rate_limit_states_client_tool ON public.ai_gateway_rate_limit_states USING btree (ai_client_id, tool_name, updated_at);


--
-- Name: idx_ai_gateway_rate_limit_states_policy; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_rate_limit_states_policy ON public.ai_gateway_rate_limit_states USING btree (policy_id, updated_at);


--
-- Name: idx_ai_gateway_rate_limit_states_tat; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_rate_limit_states_tat ON public.ai_gateway_rate_limit_states USING btree (tat);


--
-- Name: idx_ai_gateway_skill_bindings_client_skill; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_skill_bindings_client_skill ON public.ai_gateway_skill_bindings USING btree (ai_client_id, skill_id);


--
-- Name: idx_ai_gateway_skill_bindings_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_gateway_skill_bindings_subject ON public.ai_gateway_skill_bindings USING btree (subject_type, subject_id);


--
-- Name: idx_ai_inspection_runs_task_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_inspection_runs_task_created_at ON public.ai_inspection_runs USING btree (task_id, created_at DESC);


--
-- Name: idx_ai_inspection_tasks_created_by; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_inspection_tasks_created_by ON public.ai_inspection_tasks USING btree (created_by);


--
-- Name: idx_ai_inspection_tasks_enabled_last_run_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_inspection_tasks_enabled_last_run_at ON public.ai_inspection_tasks USING btree (enabled, last_run_at);


--
-- Name: idx_ai_knowledge_bases_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_bases_scope ON public.ai_knowledge_bases USING gin (scope);


--
-- Name: idx_ai_knowledge_bases_status_updated; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_bases_status_updated ON public.ai_knowledge_bases USING btree (status, updated_at DESC) WHERE (deleted_at IS NULL);


--
-- Name: idx_ai_knowledge_chunks_base_document; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_chunks_base_document ON public.ai_knowledge_chunks USING btree (knowledge_base_id, document_id, ordinal);


--
-- Name: idx_ai_knowledge_documents_acl; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_documents_acl ON public.ai_knowledge_documents USING gin (acl);


--
-- Name: idx_ai_knowledge_documents_base_updated; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_documents_base_updated ON public.ai_knowledge_documents USING btree (knowledge_base_id, updated_at DESC);


--
-- Name: idx_ai_knowledge_graph_one_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_ai_knowledge_graph_one_active ON public.ai_knowledge_graph_revisions USING btree (knowledge_base_id) WHERE ((status)::text = 'active'::text);


--
-- Name: idx_ai_knowledge_index_revisions_base_revision; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_index_revisions_base_revision ON public.ai_knowledge_index_revisions USING btree (knowledge_base_id, revision DESC);


--
-- Name: idx_ai_knowledge_ingestion_base_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_ingestion_base_created ON public.ai_knowledge_ingestion_jobs USING btree (knowledge_base_id, created_at DESC, id);


--
-- Name: idx_ai_knowledge_ingestion_claim; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_ingestion_claim ON public.ai_knowledge_ingestion_jobs USING btree (status, next_attempt_at, lease_expires_at, created_at, id) WHERE (status = ANY (ARRAY['queued'::text, 'retry_wait'::text, 'running'::text]));


--
-- Name: idx_ai_knowledge_ingestion_stages_job; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_ingestion_stages_job ON public.ai_knowledge_ingestion_stages USING btree (job_id, sequence);


--
-- Name: idx_ai_knowledge_ingestion_staging_lease; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_ingestion_staging_lease ON public.ai_knowledge_ingestion_document_staging USING btree (job_id, lease_token);


--
-- Name: idx_ai_knowledge_sources_base_updated; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_sources_base_updated ON public.ai_knowledge_sources USING btree (knowledge_base_id, updated_at DESC);


--
-- Name: idx_ai_knowledge_sync_runs_base_started; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_knowledge_sync_runs_base_started ON public.ai_knowledge_sync_runs USING btree (knowledge_base_id, started_at DESC);


--
-- Name: idx_ai_memory_records_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_memory_records_owner ON public.ai_memory_records USING btree (owner_type, owner_id, status, expires_at);


--
-- Name: idx_ai_messages_session_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_messages_session_created_at ON public.ai_messages USING btree (session_id, created_at);


--
-- Name: idx_ai_multi_agent_plans_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_multi_agent_plans_status ON public.ai_multi_agent_plans USING btree (status, created_at);


--
-- Name: idx_ai_native_claim; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_native_claim ON public.ai_agent_runs USING btree (native_lease_until, created_at) WHERE ((provider_kind = 'native'::text) AND (status = ANY (ARRAY['queued'::text, 'running'::text])));


--
-- Name: idx_ai_provider_rollouts_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_provider_rollouts_status ON public.ai_provider_rollouts USING btree (status, updated_at);


--
-- Name: idx_ai_root_cause_runs_alert_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_root_cause_runs_alert_id ON public.ai_root_cause_runs USING btree (alert_id);


--
-- Name: idx_ai_root_cause_runs_cluster_namespace; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_root_cause_runs_cluster_namespace ON public.ai_root_cause_runs USING btree (cluster_id, namespace);


--
-- Name: idx_ai_root_cause_runs_created_by_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_root_cause_runs_created_by_updated_at ON public.ai_root_cause_runs USING btree (created_by, updated_at DESC);


--
-- Name: idx_ai_root_cause_runs_dedup_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_root_cause_runs_dedup_key ON public.ai_root_cause_runs USING btree (dedup_key);


--
-- Name: idx_ai_root_cause_runs_session_id_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_root_cause_runs_session_id_created_at ON public.ai_root_cause_runs USING btree (session_id, created_at DESC);


--
-- Name: idx_ai_root_cause_runs_trigger_type_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_root_cause_runs_trigger_type_created_at ON public.ai_root_cause_runs USING btree (trigger_type, created_at DESC);


--
-- Name: idx_ai_runbook_evidence_runbook; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_runbook_evidence_runbook ON public.ai_runbook_evidence USING btree (runbook_id, created_at);


--
-- Name: idx_ai_sessions_created_by_deleted_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ai_sessions_created_by_deleted_updated_at ON public.ai_sessions USING btree (created_by, deleted_at, updated_at DESC);


--
-- Name: idx_ai_sessions_main_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_ai_sessions_main_owner ON public.ai_sessions USING btree (created_by) WHERE ((deleted_at IS NULL) AND ((metadata ->> 'conversationKind'::text) = 'main'::text));


--
-- Name: idx_ai_sessions_personal_main_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_ai_sessions_personal_main_owner ON public.ai_sessions USING btree (created_by) WHERE ((deleted_at IS NULL) AND ((metadata ->> 'conversationKind'::text) = 'personal_main'::text));


--
-- Name: idx_alert_delivery_logs_alert_id_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_delivery_logs_alert_id_created_at ON public.alert_delivery_logs USING btree (alert_id, created_at DESC);


--
-- Name: idx_alert_delivery_logs_status_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_delivery_logs_status_created_at ON public.alert_delivery_logs USING btree (status, created_at DESC);


--
-- Name: idx_alert_events_status_last_seen_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_status_last_seen_at ON public.alert_events USING btree (status, last_seen_at DESC);


--
-- Name: idx_alert_events_updated_at_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_events_updated_at_id ON public.alert_events USING btree (updated_at, id);


--
-- Name: idx_alert_integrations_status_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_integrations_status_updated_at ON public.alert_integrations USING btree (status, updated_at DESC);


--
-- Name: idx_alert_integrations_type_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_integrations_type_enabled ON public.alert_integrations USING btree (integration_type, enabled, updated_at DESC);


--
-- Name: idx_alert_rules_enabled_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_rules_enabled_updated_at ON public.alert_rules USING btree (enabled, updated_at DESC);


--
-- Name: idx_alert_silences_enabled_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_alert_silences_enabled_time ON public.alert_silences USING btree (enabled, starts_at, ends_at);


--
-- Name: idx_announcement_receipts_announcement_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_announcement_receipts_announcement_id ON public.announcement_receipts USING btree (announcement_id);


--
-- Name: idx_announcement_receipts_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_announcement_receipts_user_id ON public.announcement_receipts USING btree (user_id);


--
-- Name: idx_application_build_sources_application_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_application_build_sources_application_id ON public.application_build_sources USING btree (application_id);


--
-- Name: idx_application_environments_application_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_application_environments_application_id ON public.application_environments USING btree (application_id);


--
-- Name: idx_application_environments_environment_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_application_environments_environment_id ON public.application_environments USING btree (environment_id);


--
-- Name: idx_application_service_containers_service_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_application_service_containers_service_id ON public.application_service_containers USING btree (service_id);


--
-- Name: idx_application_services_application_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_application_services_application_id ON public.application_services USING btree (application_id);


--
-- Name: idx_application_services_build_source_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_application_services_build_source_id ON public.application_services USING btree (build_source_id);


--
-- Name: idx_applications_business_line_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_applications_business_line_id ON public.applications USING btree (business_line_id);


--
-- Name: idx_applications_group_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_applications_group_enabled ON public.applications USING btree (app_group, enabled);


--
-- Name: idx_audit_logs_actor_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_logs_actor_id ON public.audit_logs USING btree (actor_id);


--
-- Name: idx_audit_logs_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_audit_logs_created_at ON public.audit_logs USING btree (created_at DESC);


--
-- Name: idx_auth_ephemeral_tokens_kind_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_auth_ephemeral_tokens_kind_expires_at ON public.auth_ephemeral_tokens USING btree (kind, expires_at);


--
-- Name: idx_auth_ephemeral_tokens_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_auth_ephemeral_tokens_expires_at ON public.auth_ephemeral_tokens USING btree (expires_at);


--
-- Name: idx_build_records_project_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_build_records_project_created_at ON public.build_records USING btree (project_id, created_at DESC);


--
-- Name: idx_cli_budget_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_cli_budget_expiry ON public.cli_auth_budgets USING btree (expires_at);


--
-- Name: idx_cli_grant_admission; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_cli_grant_admission ON public.cli_device_authorizations USING btree (state, expires_at, source_hash);


--
-- Name: idx_cli_grant_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_cli_grant_expiry ON public.cli_device_authorizations USING btree (expires_at);


--
-- Name: idx_cli_refresh_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_cli_refresh_expiry ON public.cli_refresh_credentials USING btree (expires_at);


--
-- Name: idx_cli_refresh_session; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_cli_refresh_session ON public.cli_refresh_credentials USING btree (session_id);


--
-- Name: idx_clusters_environment; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_clusters_environment ON public.clusters USING btree (environment);


--
-- Name: idx_companion_artifacts_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_companion_artifacts_active ON public.companion_artifacts USING btree (plugin_id) WHERE ((active = true) AND (retired_at IS NULL));


--
-- Name: idx_companion_artifacts_digest; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_companion_artifacts_digest ON public.companion_artifacts USING btree (storage_digest);


--
-- Name: idx_companion_receipts_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_companion_receipts_created_at ON public.companion_idempotency_receipts USING btree (created_at);


--
-- Name: idx_control_plane_backup_records_started_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_control_plane_backup_records_started_at ON public.control_plane_backup_records USING btree (started_at DESC);


--
-- Name: idx_control_plane_backup_records_trigger_type; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_control_plane_backup_records_trigger_type ON public.control_plane_backup_records USING btree (trigger_type);


--
-- Name: idx_delivery_blueprints_enabled_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_delivery_blueprints_enabled_updated_at ON public.delivery_blueprints USING btree (enabled, updated_at DESC);


--
-- Name: idx_delivery_drafts_actor_creation_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_delivery_drafts_actor_creation_key ON public.delivery_drafts USING btree (created_by, creation_key) WHERE (creation_key IS NOT NULL);


--
-- Name: idx_delivery_drafts_source_status_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_delivery_drafts_source_status_updated_at ON public.delivery_drafts USING btree (source, status, updated_at DESC);


--
-- Name: idx_delivery_environments_key_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_delivery_environments_key_enabled ON public.delivery_environments USING btree (environment_key, enabled);


--
-- Name: idx_delivery_plans_application_environment_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_delivery_plans_application_environment_id ON public.delivery_plans USING btree (application_environment_id);


--
-- Name: idx_delivery_plans_application_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_delivery_plans_application_id ON public.delivery_plans USING btree (application_id);


--
-- Name: idx_delivery_plans_source_status_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_delivery_plans_source_status_updated_at ON public.delivery_plans USING btree (source, status, updated_at DESC);


--
-- Name: idx_directory_conflicts_open_object; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_directory_conflicts_open_object ON public.directory_conflicts USING btree (connection_id, object_type, external_id, reason) WHERE (status = 'open'::text);


--
-- Name: idx_directory_event_inbox_retry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_directory_event_inbox_retry ON public.directory_event_inbox USING btree (status, next_attempt_at, received_at);


--
-- Name: idx_directory_event_inbox_status_received; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_directory_event_inbox_status_received ON public.directory_event_inbox USING btree (status, received_at);


--
-- Name: idx_directory_organizations_connection_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_directory_organizations_connection_status ON public.directory_organizations USING btree (connection_id, status);


--
-- Name: idx_directory_people_connection_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_directory_people_connection_status ON public.directory_people USING btree (connection_id, status);


--
-- Name: idx_directory_runs_idempotency; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_directory_runs_idempotency ON public.directory_sync_runs USING btree (connection_id, idempotency_key) WHERE (idempotency_key IS NOT NULL);


--
-- Name: idx_directory_runs_one_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_directory_runs_one_active ON public.directory_sync_runs USING btree (connection_id) WHERE (status = ANY (ARRAY['queued'::text, 'running'::text]));


--
-- Name: idx_docker_hosts_agent; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_hosts_agent ON public.docker_hosts USING btree (agent_id);


--
-- Name: idx_docker_hosts_architecture; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_hosts_architecture ON public.docker_hosts USING btree (architecture);


--
-- Name: idx_docker_hosts_environment; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_hosts_environment ON public.docker_hosts USING btree (environment);


--
-- Name: idx_docker_hosts_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_hosts_status ON public.docker_hosts USING btree (status);


--
-- Name: idx_docker_hosts_vm; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_hosts_vm ON public.docker_hosts USING btree (vm_id);


--
-- Name: idx_docker_operation_logs_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_operation_logs_created ON public.docker_operation_logs USING btree (created_at);


--
-- Name: idx_docker_operation_logs_operation; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_operation_logs_operation ON public.docker_operation_logs USING btree (operation_id);


--
-- Name: idx_docker_operations_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_operations_created ON public.docker_operations USING btree (created_at);


--
-- Name: idx_docker_operations_host; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_operations_host ON public.docker_operations USING btree (host_id);


--
-- Name: idx_docker_operations_kind; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_operations_kind ON public.docker_operations USING btree (operation_kind);


--
-- Name: idx_docker_operations_project; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_operations_project ON public.docker_operations USING btree (project_id);


--
-- Name: idx_docker_operations_service; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_operations_service ON public.docker_operations USING btree (service_id);


--
-- Name: idx_docker_operations_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_operations_status ON public.docker_operations USING btree (status);


--
-- Name: idx_docker_ports_domain; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_ports_domain ON public.docker_port_mappings USING btree (domain_name);


--
-- Name: idx_docker_ports_host; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_ports_host ON public.docker_port_mappings USING btree (host_id);


--
-- Name: idx_docker_ports_project; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_ports_project ON public.docker_port_mappings USING btree (project_id);


--
-- Name: idx_docker_ports_service; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_ports_service ON public.docker_port_mappings USING btree (service_id);


--
-- Name: idx_docker_ports_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_ports_status ON public.docker_port_mappings USING btree (status);


--
-- Name: idx_docker_ports_unique_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_docker_ports_unique_active ON public.docker_port_mappings USING btree (host_id, COALESCE(host_ip, ''::text), host_port, protocol) WHERE (status <> 'released'::text);


--
-- Name: idx_docker_ports_unique_active_domain; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_docker_ports_unique_active_domain ON public.docker_port_mappings USING btree (lower(domain_name)) WHERE ((status <> 'released'::text) AND (domain_name IS NOT NULL) AND (domain_name <> ''::text));


--
-- Name: idx_docker_projects_environment; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_projects_environment ON public.docker_projects USING btree (environment);


--
-- Name: idx_docker_projects_expires; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_projects_expires ON public.docker_projects USING btree (expires_at);


--
-- Name: idx_docker_projects_host; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_projects_host ON public.docker_projects USING btree (host_id);


--
-- Name: idx_docker_projects_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_projects_status ON public.docker_projects USING btree (status);


--
-- Name: idx_docker_services_host; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_services_host ON public.docker_services USING btree (host_id);


--
-- Name: idx_docker_services_project; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_services_project ON public.docker_services USING btree (project_id);


--
-- Name: idx_docker_services_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_services_status ON public.docker_services USING btree (status);


--
-- Name: idx_docker_templates_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_templates_enabled ON public.docker_templates USING btree (enabled);


--
-- Name: idx_docker_templates_kind; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_docker_templates_kind ON public.docker_templates USING btree (template_kind);


--
-- Name: idx_event_stream_occurred_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_event_stream_occurred_at ON public.event_stream USING btree (occurred_at DESC);


--
-- Name: idx_execution_artifacts_application_environment_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_artifacts_application_environment_id ON public.execution_artifacts USING btree (application_environment_id);


--
-- Name: idx_execution_artifacts_application_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_artifacts_application_id ON public.execution_artifacts USING btree (application_id);


--
-- Name: idx_execution_artifacts_bundle_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_artifacts_bundle_id ON public.execution_artifacts USING btree (release_bundle_id);


--
-- Name: idx_execution_artifacts_task_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_artifacts_task_id ON public.execution_artifacts USING btree (execution_task_id);


--
-- Name: idx_execution_artifacts_workflow_node_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_artifacts_workflow_node_id ON public.execution_artifacts USING btree (workflow_run_id, workflow_node_id);


--
-- Name: idx_execution_artifacts_workflow_run_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_artifacts_workflow_run_id ON public.execution_artifacts USING btree (workflow_run_id);


--
-- Name: idx_execution_callbacks_execution_task_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_callbacks_execution_task_id ON public.execution_callbacks USING btree (execution_task_id);


--
-- Name: idx_execution_logs_execution_task_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_logs_execution_task_id ON public.execution_logs USING btree (execution_task_id);


--
-- Name: idx_execution_tasks_application_environment_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_tasks_application_environment_id ON public.execution_tasks USING btree (application_environment_id);


--
-- Name: idx_execution_tasks_application_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_tasks_application_id ON public.execution_tasks USING btree (application_id);


--
-- Name: idx_execution_tasks_callback_token; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_execution_tasks_callback_token ON public.execution_tasks USING btree (callback_token) WHERE (callback_token IS NOT NULL);


--
-- Name: idx_execution_tasks_release_bundle_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_tasks_release_bundle_id ON public.execution_tasks USING btree (release_bundle_id);


--
-- Name: idx_execution_tasks_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_execution_tasks_status ON public.execution_tasks USING btree (status);


--
-- Name: idx_gateway_token_rotations_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_gateway_token_rotations_owner ON public.gateway_token_rotations USING btree (owner_id, token_kind, rotated_at DESC);


--
-- Name: idx_healing_policies_enabled_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_healing_policies_enabled_updated_at ON public.healing_policies USING btree (enabled, updated_at DESC);


--
-- Name: idx_healing_runs_status_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_healing_runs_status_updated_at ON public.healing_runs USING btree (status, updated_at DESC);


--
-- Name: idx_hosted_app_auth_tickets_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_auth_tickets_expires_at ON public.hosted_app_auth_tickets USING btree (expires_at);


--
-- Name: idx_hosted_app_deleted_runtime_cleanup_due; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_deleted_runtime_cleanup_due ON public.hosted_app_deleted_runtime_cleanup USING btree (next_check_at, revision_id);


--
-- Name: idx_hosted_app_deleted_runtime_cleanup_image; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_deleted_runtime_cleanup_image ON public.hosted_app_deleted_runtime_cleanup USING btree (image_key);


--
-- Name: idx_hosted_app_managed_images_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_managed_images_pending ON public.hosted_app_managed_images USING btree (cleanup_ready_at, revision_id) WHERE ((deleted_at IS NULL) AND (cleanup_ready_at IS NOT NULL));


--
-- Name: idx_hosted_app_revisions_app_idempotency; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_hosted_app_revisions_app_idempotency ON public.hosted_app_revisions USING btree (app_id, idempotency_key) WHERE (idempotency_key <> ''::text);


--
-- Name: idx_hosted_app_revisions_app_number; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_revisions_app_number ON public.hosted_app_revisions USING btree (app_id, revision_number DESC);


--
-- Name: idx_hosted_app_revisions_dynamic_due; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_revisions_dynamic_due ON public.hosted_app_revisions USING btree (next_check_at, id) WHERE ((kind = 'dynamic'::text) AND (status = ANY (ARRAY['validating'::text, 'failed'::text, 'evicted'::text])) AND (next_check_at IS NOT NULL));


--
-- Name: idx_hosted_app_revisions_image_key; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_revisions_image_key ON public.hosted_app_revisions USING btree (image_key);


--
-- Name: idx_hosted_app_static_artifact_cleanup_due; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_static_artifact_cleanup_due ON public.hosted_app_static_artifact_cleanup USING btree (queued_at, revision_id);


--
-- Name: idx_hosted_app_static_upload_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_static_upload_expiry ON public.hosted_app_revisions USING btree (created_at, id) WHERE ((kind = 'static'::text) AND (status = 'uploading'::text));


--
-- Name: idx_hosted_app_visibility_approvals_one_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_hosted_app_visibility_approvals_one_pending ON public.hosted_app_visibility_approvals USING btree (app_id) WHERE (status = 'pending'::text);


--
-- Name: idx_hosted_app_visibility_approvals_requester_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_visibility_approvals_requester_created_at ON public.hosted_app_visibility_approvals USING btree (requester_user_id, created_at DESC);


--
-- Name: idx_hosted_app_visibility_approvals_status_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_app_visibility_approvals_status_created_at ON public.hosted_app_visibility_approvals USING btree (status, created_at DESC);


--
-- Name: idx_hosted_apps_owner_idempotency; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_hosted_apps_owner_idempotency ON public.hosted_apps USING btree (owner_user_id, idempotency_key) WHERE (idempotency_key <> ''::text);


--
-- Name: idx_hosted_apps_owner_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_apps_owner_updated_at ON public.hosted_apps USING btree (owner_user_id, updated_at DESC);


--
-- Name: idx_hosted_apps_status_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_hosted_apps_status_updated_at ON public.hosted_apps USING btree (status, updated_at DESC);


--
-- Name: idx_identity_application_assignments_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_application_assignments_subject ON public.identity_application_assignments USING btree (subject_type, subject_id);


--
-- Name: idx_identity_application_favorites_application; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_application_favorites_application ON public.identity_application_favorites USING btree (application_id);


--
-- Name: idx_identity_application_launches_application_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_application_launches_application_created ON public.identity_application_launches USING btree (application_id, created_at DESC);


--
-- Name: idx_identity_application_launches_user_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_application_launches_user_created ON public.identity_application_launches USING btree (user_id, created_at DESC);


--
-- Name: idx_identity_applications_category; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_applications_category ON public.identity_applications USING btree (category);


--
-- Name: idx_identity_applications_portal_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_applications_portal_status ON public.identity_applications USING btree (portal_visible, status, featured, sort_order);


--
-- Name: idx_identity_authorization_codes_client_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_authorization_codes_client_created ON public.identity_authorization_codes USING btree (client_id, created_at DESC);


--
-- Name: idx_identity_authorization_codes_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_authorization_codes_expiry ON public.identity_authorization_codes USING btree (expires_at, consumed_at);


--
-- Name: idx_identity_link_suppressions_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_identity_link_suppressions_active ON public.identity_link_suppressions USING btree (user_id, provider_type, provider_id, provider_user_id) WHERE (cleared_at IS NULL);


--
-- Name: idx_identity_oidc_clients_provider; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_oidc_clients_provider ON public.identity_oidc_clients USING btree (provider_id);


--
-- Name: idx_identity_oidc_refresh_tokens_family; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_oidc_refresh_tokens_family ON public.identity_oidc_refresh_tokens USING btree (family_id, created_at DESC);


--
-- Name: idx_identity_oidc_refresh_tokens_session; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_oidc_refresh_tokens_session ON public.identity_oidc_refresh_tokens USING btree (session_id, created_at DESC);


--
-- Name: idx_identity_oidc_sessions_client_user; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_oidc_sessions_client_user ON public.identity_oidc_sessions USING btree (client_id, user_id, created_at DESC);


--
-- Name: idx_identity_oidc_sessions_platform_session; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_oidc_sessions_platform_session ON public.identity_oidc_sessions USING btree (platform_session_id) WHERE (revoked_at IS NULL);


--
-- Name: idx_identity_oidc_sessions_authorization_code; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_oidc_sessions_authorization_code ON public.identity_oidc_sessions USING btree (authorization_code_id) WHERE (authorization_code_id <> ''::text);


--
-- Name: idx_identity_proxy_revoked_jtis_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_proxy_revoked_jtis_expires_at ON public.identity_proxy_revoked_jtis USING btree (expires_at);


--
-- Name: idx_identity_proxy_tickets_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_proxy_tickets_expires_at ON public.identity_proxy_tickets USING btree (expires_at);


--
-- Name: idx_identity_provider_signing_keys_one_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_identity_provider_signing_keys_one_active ON public.identity_provider_signing_keys USING btree (provider_id) WHERE (active = true);


--
-- Name: idx_identity_provider_signing_keys_provider_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_provider_signing_keys_provider_active ON public.identity_provider_signing_keys USING btree (provider_id, active, created_at DESC);


--
-- Name: idx_identity_provider_signing_keys_retained; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_provider_signing_keys_retained ON public.identity_provider_signing_keys USING btree (provider_id, created_at DESC);


--
-- Name: idx_identity_providers_application; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_providers_application ON public.identity_providers USING btree (application_id);


--
-- Name: idx_identity_providers_application_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_identity_providers_application_unique ON public.identity_providers USING btree (application_id);


--
-- Name: idx_identity_providers_id_application_type; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_identity_providers_id_application_type ON public.identity_providers USING btree (id, application_id, type);


--
-- Name: idx_identity_providers_type_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_providers_type_status ON public.identity_providers USING btree (type, status, enabled);


--
-- Name: idx_identity_saml_pending_requests_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_saml_pending_requests_expires_at ON public.identity_saml_pending_requests USING btree (expires_at);


--
-- Name: idx_identity_saml_replay_keys_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_saml_replay_keys_expires_at ON public.identity_saml_replay_keys USING btree (expires_at);


--
-- Name: idx_identity_saml_signing_keys_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_identity_saml_signing_keys_active ON public.identity_saml_signing_keys USING btree (provider_id) WHERE active;


--
-- Name: idx_identity_saml_signing_keys_validation_window; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_identity_saml_signing_keys_validation_window ON public.identity_saml_signing_keys USING btree (provider_id, not_after DESC);


--
-- Name: idx_installed_plugins_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_installed_plugins_status ON public.installed_plugins USING btree (status);


--
-- Name: idx_installed_plugins_type; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_installed_plugins_type ON public.installed_plugins USING btree (type);


--
-- Name: idx_knowledge_document_versions_document; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_knowledge_document_versions_document ON public.ai_knowledge_document_versions USING btree (document_id, created_at);


--
-- Name: idx_knowledge_version_chunks_lexical; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_knowledge_version_chunks_lexical ON public.ai_knowledge_version_chunks USING gin (search_vector);


--
-- Name: idx_knowledge_version_chunks_trigram; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_knowledge_version_chunks_trigram ON public.ai_knowledge_version_chunks USING gin (content public.gin_trgm_ops);


--
-- Name: idx_knowledge_version_chunks_vector1536; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_knowledge_version_chunks_vector1536 ON public.ai_knowledge_version_chunks USING hnsw (((embedding)::public.vector(1536)) public.vector_cosine_ops) WHERE (embedding_dimension = 1536);


--
-- Name: idx_knowledge_version_chunks_vector3072; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_knowledge_version_chunks_vector3072 ON public.ai_knowledge_version_chunks USING hnsw (((embedding)::public.halfvec(3072)) public.halfvec_cosine_ops) WHERE (embedding_dimension = 3072);


--
-- Name: idx_manifest_bindings_package; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_bindings_package ON public.manifest_bindings USING btree (package_id, created_at);


--
-- Name: idx_manifest_bindings_target; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_bindings_target ON public.manifest_bindings USING btree (cluster_id, namespace, enabled);


--
-- Name: idx_manifest_delivery_intents_package_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_delivery_intents_package_created ON public.manifest_delivery_intents USING btree (package_id, created_at DESC);


--
-- Name: idx_manifest_deployments_dirty; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_deployments_dirty ON public.manifest_deployments USING btree (next_reconcile_at, updated_at) WHERE (next_reconcile_at IS NOT NULL);


--
-- Name: idx_manifest_operation_runs_deployment; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_operation_runs_deployment ON public.manifest_operation_runs USING btree (deployment_id, generation, action, created_at DESC);


--
-- Name: idx_manifest_packages_active_updated; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_packages_active_updated ON public.manifest_packages USING btree (updated_at DESC) WHERE (archived_at IS NULL);


--
-- Name: idx_manifest_packages_application; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_packages_application ON public.manifest_packages USING btree (application_id, updated_at DESC);


--
-- Name: idx_manifest_packages_bindings; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_packages_bindings ON public.manifest_packages USING gin (bindings);


--
-- Name: idx_manifest_packages_service; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_packages_service ON public.manifest_packages USING btree (service_id) WHERE (service_id IS NOT NULL);


--
-- Name: idx_manifest_revisions_digest; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_revisions_digest ON public.manifest_revisions USING btree (package_id, digest);


--
-- Name: idx_manifest_revisions_package; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_revisions_package ON public.manifest_revisions USING btree (package_id, version DESC);


--
-- Name: idx_manifest_sync_runs_source_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_manifest_sync_runs_source_created ON public.manifest_sync_runs USING btree (source_id, created_at DESC);


--
-- Name: idx_mcp_tool_grants_client_tool; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_mcp_tool_grants_client_tool ON public.mcp_tool_grants USING btree (ai_client_id, tool_name);


--
-- Name: idx_mcp_tool_grants_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_mcp_tool_grants_subject ON public.mcp_tool_grants USING btree (subject_type, subject_id);


--
-- Name: idx_network_access_devices_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_devices_scope ON public.network_access_devices USING btree (tenant_id, workspace_id, status, site_id, owner_user_id, created_at DESC);


--
-- Name: idx_network_access_gateways_active_site; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_network_access_gateways_active_site ON public.network_access_gateways USING btree (tenant_id, workspace_id, site_id) WHERE ((administrative_status = 'active'::text) AND (runtime_id IS NOT NULL));


--
-- Name: idx_network_access_gateways_hub; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_gateways_hub ON public.network_access_gateways USING btree (tenant_id, workspace_id, hub_gateway_id) WHERE (hub_gateway_id IS NOT NULL);


--
-- Name: idx_network_access_gateways_runtime; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_network_access_gateways_runtime ON public.network_access_gateways USING btree (tenant_id, workspace_id, runtime_id) WHERE (runtime_id IS NOT NULL);


--
-- Name: idx_network_access_gateways_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_gateways_scope ON public.network_access_gateways USING btree (tenant_id, workspace_id, site_id, status, name);


--
-- Name: idx_network_access_grants_device; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_grants_device ON public.network_access_grants USING btree (tenant_id, workspace_id, device_id, status, created_at DESC);


--
-- Name: idx_network_access_grants_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_grants_expiry ON public.network_access_grants USING btree (tenant_id, workspace_id, expires_at) WHERE (status = 'issued'::text);


--
-- Name: idx_network_access_grants_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_grants_subject ON public.network_access_grants USING btree (tenant_id, workspace_id, subject_id, status, created_at DESC);


--
-- Name: idx_network_access_nas_bindings_medium; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_nas_bindings_medium ON public.network_access_nas_bindings USING btree (tenant_id, workspace_id, access_medium, site_id, status);


--
-- Name: idx_network_access_nas_bindings_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_nas_bindings_scope ON public.network_access_nas_bindings USING btree (tenant_id, workspace_id, site_id, runtime_id, status, nas_id);


--
-- Name: idx_network_access_networks_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_networks_scope ON public.network_access_networks USING btree (tenant_id, workspace_id, site_id, id);


--
-- Name: idx_network_access_policies_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_policies_scope ON public.network_access_policies USING btree (tenant_id, workspace_id, enabled, priority, id);


--
-- Name: idx_network_access_policy_snapshots_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_policy_snapshots_scope ON public.network_access_policy_snapshots USING btree (tenant_id, workspace_id, policy_version DESC);


--
-- Name: idx_network_access_resources_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_resources_scope ON public.network_access_resources USING btree (tenant_id, workspace_id, space_id, name);


--
-- Name: idx_network_access_site_profile_bindings_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_site_profile_bindings_scope ON public.network_access_site_profile_bindings USING btree (tenant_id, workspace_id, site_id, access_profile);


--
-- Name: idx_network_access_spaces_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_access_spaces_scope ON public.network_access_spaces USING btree (tenant_id, workspace_id, site_id, status, name);


--
-- Name: idx_network_nas_authorizations_app_readback; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_nas_authorizations_app_readback ON public.network_nas_authorizations USING btree (tenant_id, workspace_id, subject_id, device_id, access_network_id, created_at DESC, session_id DESC) WHERE ((access_network_id <> ''::text) AND (authentication_method = 'eap-tls'::text) AND (decision = 'allow'::text));


--
-- Name: idx_network_nas_authorizations_session; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_nas_authorizations_session ON public.network_nas_authorizations USING btree (tenant_id, workspace_id, session_id, created_at DESC);


--
-- Name: idx_network_nas_authorizations_station_order; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_nas_authorizations_station_order ON public.network_nas_authorizations USING btree (tenant_id, workspace_id, runtime_id, nas_id, station_id, created_at DESC, session_id DESC) WHERE ((decision = 'allow'::text) AND (station_id IS NOT NULL));


--
-- Name: idx_network_nas_session_commands_delivery; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_nas_session_commands_delivery ON public.network_nas_session_commands USING btree (tenant_id, workspace_id, runtime_id, status, expires_at, created_at);


--
-- Name: idx_network_proxy_close_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_proxy_close_pending ON public.network_proxy_close_commands USING btree (instance_id, created_at) WHERE (status = 'pending'::text);


--
-- Name: idx_network_proxy_samples_retention; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_proxy_samples_retention ON public.network_proxy_samples USING btree (observed_at);


--
-- Name: idx_network_runtime_configurations_latest; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_runtime_configurations_latest ON public.network_runtime_configurations USING btree (tenant_id, workspace_id, runtime_id, configuration_version DESC);


--
-- Name: idx_network_runtime_credentials_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_runtime_credentials_active ON public.network_runtime_credentials USING btree (tenant_id, workspace_id, runtime_id, generation DESC) WHERE (status = 'active'::text);


--
-- Name: idx_network_runtime_credentials_certificate_binding; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_network_runtime_credentials_certificate_binding ON public.network_runtime_credentials USING btree (tenant_id, workspace_id, certificate_authority_key_id, certificate_serial) WHERE (certificate_authority_key_id <> ''::text);


--
-- Name: idx_network_runtime_credentials_wireguard_public_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_network_runtime_credentials_wireguard_public_key ON public.network_runtime_credentials USING btree (tenant_id, workspace_id, wireguard_public_key) WHERE (wireguard_public_key IS NOT NULL);


--
-- Name: idx_network_runtime_enrollments_runtime; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_runtime_enrollments_runtime ON public.network_runtime_enrollments USING btree (tenant_id, workspace_id, runtime_id, created_at DESC);


--
-- Name: idx_network_runtime_leases_session; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_runtime_leases_session ON public.network_runtime_leases USING btree (tenant_id, workspace_id, session_id, status, expires_at);


--
-- Name: idx_network_runtime_sessions_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_runtime_sessions_active ON public.network_runtime_sessions USING btree (tenant_id, workspace_id, runtime_id, status, valid_until);


--
-- Name: idx_network_site_dns_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_site_dns_expiry ON public.network_site_dns_mappings USING btree (expires_at);


--
-- Name: idx_network_vpn_decisions_device; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_vpn_decisions_device ON public.network_vpn_decisions USING btree (device_id, created_at DESC);


--
-- Name: idx_network_vpn_decisions_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_vpn_decisions_scope ON public.network_vpn_decisions USING btree (tenant_id, workspace_id, site_id, profile_id, created_at DESC);


--
-- Name: idx_network_vpn_decisions_session; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_vpn_decisions_session ON public.network_vpn_decisions USING btree (session_id);


--
-- Name: idx_network_vpn_documents_kind; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_vpn_documents_kind ON public.network_vpn_documents USING btree (tenant_id, workspace_id, kind, id) WHERE (deleted_at IS NULL);


--
-- Name: idx_network_vpn_intents_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_vpn_intents_owner ON public.network_vpn_connection_intents USING btree (tenant_id, workspace_id, runtime_id, expires_at);


--
-- Name: idx_network_vpn_requests_session; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_vpn_requests_session ON public.network_vpn_connection_requests USING btree (tenant_id, workspace_id, session_id, created_at DESC);


--
-- Name: idx_network_wireguard_peers_gateway; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_network_wireguard_peers_gateway ON public.network_wireguard_peers USING btree (tenant_id, workspace_id, gateway_id, status, expires_at);


--
-- Name: idx_notification_policies_enabled_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_notification_policies_enabled_updated_at ON public.notification_policies USING btree (enabled, updated_at DESC);


--
-- Name: idx_notification_templates_enabled_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_notification_templates_enabled_updated_at ON public.notification_templates USING btree (enabled, updated_at DESC);


--
-- Name: idx_observability_dashboards_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_observability_dashboards_updated_at ON public.observability_dashboards USING btree (updated_at DESC);


--
-- Name: idx_oncall_assignment_rules_alert_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_oncall_assignment_rules_alert_scope ON public.oncall_assignment_rules USING btree (alert_category, severity, service, enabled, priority DESC);


--
-- Name: idx_oncall_assignment_rules_business_role; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_oncall_assignment_rules_business_role ON public.oncall_assignment_rules USING btree (business_line_id, role, enabled, priority DESC);


--
-- Name: idx_oncall_assignment_rules_integration_route; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_oncall_assignment_rules_integration_route ON public.oncall_assignment_rules USING btree (integration_type, integration_id, enabled, route_order);


--
-- Name: idx_oncall_escalation_policies_enabled_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_oncall_escalation_policies_enabled_updated_at ON public.oncall_escalation_policies USING btree (enabled, updated_at DESC);


--
-- Name: idx_oncall_rotations_schedule_id_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_oncall_rotations_schedule_id_updated_at ON public.oncall_rotations USING btree (schedule_id, updated_at DESC);


--
-- Name: idx_oncall_schedules_enabled_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_oncall_schedules_enabled_updated_at ON public.oncall_schedules USING btree (enabled, updated_at DESC);


--
-- Name: idx_personal_access_tokens_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_personal_access_tokens_active ON public.personal_access_tokens USING btree (user_id, expires_at) WHERE (revoked_at IS NULL);


--
-- Name: idx_personal_access_tokens_token_hash; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_personal_access_tokens_token_hash ON public.personal_access_tokens USING btree (token_hash);


--
-- Name: idx_personal_access_tokens_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_personal_access_tokens_user_id ON public.personal_access_tokens USING btree (user_id);


--
-- Name: idx_personal_announcements_recipient; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_personal_announcements_recipient ON public.personal_announcements USING btree (recipient_user_id, read_at, created_at DESC);


--
-- Name: idx_platform_resource_creation_batches_actor_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_platform_resource_creation_batches_actor_created ON public.platform_resource_creation_batches USING btree (actor_id, created_at DESC);


--
-- Name: idx_platform_resource_creation_batches_cluster_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_platform_resource_creation_batches_cluster_created ON public.platform_resource_creation_batches USING btree (cluster_id, created_at DESC);


--
-- Name: idx_port_forward_sessions_cluster; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_port_forward_sessions_cluster ON public.port_forward_sessions USING btree (cluster_id);


--
-- Name: idx_portal_onboarding_progress_updated_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_portal_onboarding_progress_updated_at ON public.portal_onboarding_progress USING btree (updated_at DESC);


--
-- Name: idx_registry_connections_type_name; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_registry_connections_type_name ON public.registry_connections USING btree (registry_type, name);


--
-- Name: idx_release_bundles_application_environment_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_release_bundles_application_environment_id ON public.release_bundles USING btree (application_environment_id);


--
-- Name: idx_release_bundles_application_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_release_bundles_application_id ON public.release_bundles USING btree (application_id);


--
-- Name: idx_release_targets_application_environment_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_release_targets_application_environment_id ON public.release_targets USING btree (application_environment_id);


--
-- Name: idx_release_targets_cluster_namespace_workload; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_release_targets_cluster_namespace_workload ON public.release_targets USING btree (cluster_id, namespace, workload_kind, workload_name);


--
-- Name: idx_runtime_config_applications_revision; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_runtime_config_applications_revision ON public.runtime_config_applications USING btree (revision_id);


--
-- Name: idx_runtime_config_revisions_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_runtime_config_revisions_created_at ON public.runtime_config_revisions USING btree (created_at DESC);


--
-- Name: idx_scope_grants_business_line_role; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scope_grants_business_line_role ON public.scope_grants USING btree (business_line_id, role);


--
-- Name: idx_scope_grants_platform_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scope_grants_platform_subject ON public.scope_grants USING btree (subject_type, subject_id, scope_type) WHERE (enabled = true);


--
-- Name: idx_scope_grants_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scope_grants_subject ON public.scope_grants USING btree (subject_type, subject_id);


--
-- Name: idx_secret_leases_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_secret_leases_expiry ON public.secret_leases USING btree (expires_at) WHERE ((redeemed_at IS NULL) AND (revoked_at IS NULL));


--
-- Name: idx_secret_leases_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_secret_leases_subject ON public.secret_leases USING btree (subject_type, subject_id, created_at DESC);


--
-- Name: idx_secret_versions_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_secret_versions_status ON public.secret_versions USING btree (secret_id, status, version DESC);


--
-- Name: idx_secrets_scope; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_secrets_scope ON public.secrets USING btree (scope_type, scope_id, status, updated_at DESC);


--
-- Name: idx_service_account_tokens_account; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_service_account_tokens_account ON public.service_account_tokens USING btree (service_account_id);


--
-- Name: idx_service_account_tokens_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_service_account_tokens_active ON public.service_account_tokens USING btree (service_account_id, expires_at) WHERE (revoked_at IS NULL);


--
-- Name: idx_service_account_tokens_token_hash; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_service_account_tokens_token_hash ON public.service_account_tokens USING btree (token_hash);


--
-- Name: idx_service_accounts_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_service_accounts_owner ON public.service_accounts USING btree (owner_user_id);


--
-- Name: idx_service_accounts_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_service_accounts_status ON public.service_accounts USING btree (status);


--
-- Name: idx_sessions_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_sessions_user_id ON public.sessions USING btree (user_id);


--
-- Name: idx_software_packages_scope_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_software_packages_scope_created ON public.software_packages USING btree (tenant_id, workspace_id, status, created_at DESC, id DESC);


--
-- Name: idx_space_map_activity_last_foreground; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_space_map_activity_last_foreground ON public.space_map_activity USING btree (last_foreground_at DESC);


--
-- Name: idx_space_map_floors_kind_name; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_space_map_floors_kind_name ON public.space_map_floors USING btree (kind, name, id);


--
-- Name: idx_system_integrations_category_provider; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_system_integrations_category_provider ON public.system_integrations USING btree (category, provider_type, name);


--
-- Name: idx_teams_org_path; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_teams_org_path ON public.teams USING btree (org_path);


--
-- Name: idx_teams_parent_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_teams_parent_id ON public.teams USING btree (parent_id);


--
-- Name: idx_teams_source_external_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_teams_source_external_id ON public.teams USING btree (source, external_id);


--
-- Name: idx_user_role_bindings_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_user_role_bindings_user_id ON public.user_role_bindings USING btree (user_id);


--
-- Name: idx_user_role_bindings_user_source_provider; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_user_role_bindings_user_source_provider ON public.user_role_bindings USING btree (user_id, source, provider_id);


--
-- Name: idx_user_team_bindings_user_source_provider; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_user_team_bindings_user_source_provider ON public.user_team_bindings USING btree (user_id, source, provider_id);


--
-- Name: idx_virtualization_connections_cluster; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_connections_cluster ON public.virtualization_connections USING btree (kubernetes_cluster_id);


--
-- Name: idx_virtualization_connections_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_connections_enabled ON public.virtualization_connections USING btree (enabled);


--
-- Name: idx_virtualization_connections_provider; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_connections_provider ON public.virtualization_connections USING btree (provider);


--
-- Name: idx_virtualization_flavors_connection; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_flavors_connection ON public.virtualization_flavors USING btree (connection_id);


--
-- Name: idx_virtualization_flavors_connection_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_virtualization_flavors_connection_unique ON public.virtualization_flavors USING btree (provider, connection_id, external_id) WHERE (connection_id IS NOT NULL);


--
-- Name: idx_virtualization_flavors_global_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX idx_virtualization_flavors_global_unique ON public.virtualization_flavors USING btree (provider, external_id) WHERE (connection_id IS NULL);


--
-- Name: idx_virtualization_flavors_last_seen; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_flavors_last_seen ON public.virtualization_flavors USING btree (last_seen_at);


--
-- Name: idx_virtualization_flavors_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_flavors_status ON public.virtualization_flavors USING btree (status);


--
-- Name: idx_virtualization_images_connection; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_images_connection ON public.virtualization_images USING btree (connection_id);


--
-- Name: idx_virtualization_images_last_seen; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_images_last_seen ON public.virtualization_images USING btree (last_seen_at);


--
-- Name: idx_virtualization_images_source_kind; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_images_source_kind ON public.virtualization_images USING btree (lower(COALESCE(NULLIF((config ->> 'sourceKind'::text), ''::text), NULLIF((config ->> 'assetKind'::text), ''::text), NULLIF((config ->> 'source'::text), ''::text), ''::text)));


--
-- Name: idx_virtualization_images_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_images_status ON public.virtualization_images USING btree (status);


--
-- Name: idx_virtualization_task_logs_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_task_logs_created ON public.virtualization_task_logs USING btree (created_at);


--
-- Name: idx_virtualization_task_logs_task; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_task_logs_task ON public.virtualization_task_logs USING btree (task_id);


--
-- Name: idx_virtualization_tasks_claim; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_tasks_claim ON public.virtualization_tasks USING btree (status, created_at) WHERE (status = 'queued'::text);


--
-- Name: idx_virtualization_tasks_connection; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_tasks_connection ON public.virtualization_tasks USING btree (connection_id);


--
-- Name: idx_virtualization_tasks_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_tasks_created ON public.virtualization_tasks USING btree (created_at);


--
-- Name: idx_virtualization_tasks_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_tasks_status ON public.virtualization_tasks USING btree (status);


--
-- Name: idx_virtualization_tasks_timeout; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_tasks_timeout ON public.virtualization_tasks USING btree (status, last_heartbeat_at, started_at) WHERE (status = 'running'::text);


--
-- Name: idx_virtualization_tasks_vm; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_tasks_vm ON public.virtualization_tasks USING btree (vm_id);


--
-- Name: idx_virtualization_vms_connection; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_vms_connection ON public.virtualization_vms USING btree (connection_id);


--
-- Name: idx_virtualization_vms_last_seen; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_vms_last_seen ON public.virtualization_vms USING btree (last_seen_at);


--
-- Name: idx_virtualization_vms_namespace; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_vms_namespace ON public.virtualization_vms USING btree (namespace);


--
-- Name: idx_virtualization_vms_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_virtualization_vms_status ON public.virtualization_vms USING btree (status);


--
-- Name: idx_workflow_approvals_workflow_run_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_workflow_approvals_workflow_run_id ON public.workflow_approvals USING btree (workflow_run_id);


--
-- Name: idx_workflow_runs_application_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_workflow_runs_application_created_at ON public.workflow_runs USING btree (application_id, created_at DESC);


--
-- Name: idx_workflow_templates_key_enabled; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_workflow_templates_key_enabled ON public.workflow_templates USING btree (template_key, enabled);


--
-- Name: network_eap_one_active; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_eap_one_active ON public.network_eap_credentials USING btree (tenant_id, workspace_id, runtime_id) WHERE (status = 'active'::text);


--
-- Name: network_eap_one_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_eap_one_pending ON public.network_eap_credentials USING btree (tenant_id, workspace_id, runtime_id) WHERE (status = 'pending'::text);


--
-- Name: network_eap_parent; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_eap_parent ON public.network_eap_credentials USING btree (parent_credential_id);


--
-- Name: network_endpoint_credential_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_endpoint_credential_current ON public.network_endpoint_credential_generations USING btree (runtime_id) WHERE (status = 'active'::text);


--
-- Name: network_endpoint_credential_rotation; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_endpoint_credential_rotation ON public.network_endpoint_credential_generations USING btree (runtime_id) WHERE (status = 'overlap'::text);


--
-- Name: network_endpoint_onboarding_device; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_endpoint_onboarding_device ON public.network_endpoint_onboarding_requests USING btree (device_id, created_at DESC);


--
-- Name: network_endpoint_onboarding_live_device; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_endpoint_onboarding_live_device ON public.network_endpoint_onboarding_requests USING btree (device_id) WHERE ((status = ANY (ARRAY['pending'::text, 'approved'::text, 'issued'::text, 'enrolled'::text])) OR blocked);


--
-- Name: network_endpoint_onboarding_user; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_endpoint_onboarding_user ON public.network_endpoint_onboarding_requests USING btree (user_id, created_at DESC);


--
-- Name: network_endpoint_response_events_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_endpoint_response_events_active ON public.network_endpoint_response_events USING btree (device_id, site_id, updated_at) WHERE (restored_at IS NULL);


--
-- Name: network_endpoint_response_events_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_endpoint_response_events_current ON public.network_endpoint_response_events USING btree (tenant_id, workspace_id, policy_id, policy_revision, session_id) WHERE (restored_at IS NULL);


--
-- Name: network_mihomo_profiles_device_active_uidx; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_mihomo_profiles_device_active_uidx ON public.network_mihomo_profiles USING btree (tenant_id, workspace_id, device_id) WHERE (status = 'active'::text);


--
-- Name: network_mihomo_profiles_device_idx; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_mihomo_profiles_device_idx ON public.network_mihomo_profiles USING btree (tenant_id, workspace_id, device_id, status);


--
-- Name: network_password_budgets_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_password_budgets_expiry ON public.network_password_budgets USING btree (expires_at);


--
-- Name: network_password_receipts_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_password_receipts_expiry ON public.network_password_receipts USING btree (expires_at);


--
-- Name: network_password_receipts_subject; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_password_receipts_subject ON public.network_password_receipts USING btree (subject_id);


--
-- Name: network_proxy_bundle_global_id; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_proxy_bundle_global_id ON public.network_proxy_bundles USING btree (bundle_id);


--
-- Name: network_proxy_commands_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_proxy_commands_pending ON public.network_proxy_runtime_commands USING btree (instance_id, process_epoch, created_at) WHERE (status = 'pending'::text);


--
-- Name: network_proxy_employee_credential_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_proxy_employee_credential_expiry ON public.network_proxy_employee_credentials USING btree (expires_at);


--
-- Name: network_security_hold_active_destination; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_security_hold_active_destination ON public.network_security_holds USING btree (subject_id, destination_id) WHERE (active AND (source_type = 'managed_content'::text));


--
-- Name: network_security_hold_active_project; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX network_security_hold_active_project ON public.network_security_holds USING btree (subject_id, project_id) WHERE active;


--
-- Name: network_security_hold_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX network_security_hold_actor ON public.network_security_holds USING btree (subject_id) WHERE active;


--
-- Name: personal_guest_pending_renewal; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX personal_guest_pending_renewal ON public.ai_personal_guest_renewals USING btree (binding_id) WHERE ((NOT committed) AND (NOT superseded));


--
-- Name: personal_vm_data_ref_single_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX personal_vm_data_ref_single_owner ON public.ai_personal_environments USING btree (data_ref) WHERE (backend = 'vm'::text);


--
-- Name: personal_vm_data_single_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX personal_vm_data_single_owner ON public.ai_personal_environments USING btree (((vm_identity ->> 'dataIdentityHash'::text))) WHERE (backend = 'vm'::text);


--
-- Name: personal_vm_single_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX personal_vm_single_owner ON public.ai_personal_environments USING btree (compute_ref) WHERE ((backend = 'vm'::text) AND (compute_generation > 0));


--
-- Name: platform_conditional_mutation_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX platform_conditional_mutation_expiry ON public.platform_conditional_mutation_receipts USING btree (expires_at) WHERE (encrypted_payload <> ''::text);


--
-- Name: platform_conditional_mutation_running; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX platform_conditional_mutation_running ON public.platform_conditional_mutation_receipts USING btree (deadline_at) WHERE (status = 'running'::text);


--
-- Name: platform_pod_executions_payload_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX platform_pod_executions_payload_expiry ON public.platform_pod_executions USING btree (expires_at) WHERE (encrypted_payload <> ''::text);


--
-- Name: platform_pod_executions_running; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX platform_pod_executions_running ON public.platform_pod_executions USING btree (deadline_at) WHERE (status = 'running'::text);


--
-- Name: platform_pod_terminals_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX platform_pod_terminals_actor ON public.platform_pod_terminals USING btree (actor_id, id);


--
-- Name: platform_pod_terminals_admission; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX platform_pod_terminals_admission ON public.platform_pod_terminals USING btree (deadline_at) WHERE (status = ANY (ARRAY['pending'::text, 'active'::text, 'closing'::text]));


--
-- Name: platform_pod_terminals_cleanup; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX platform_pod_terminals_cleanup ON public.platform_pod_terminals USING btree (closed_at) WHERE (status = ANY (ARRAY['closed'::text, 'expired'::text]));


--
-- Name: template_update_candidates_preview; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX template_update_candidates_preview ON public.template_update_candidates USING btree (preview_id);


--
-- Name: template_update_policy_due; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX template_update_policy_due ON public.template_update_policies USING btree (next_check_at, id);


--
-- Name: uq_ai_native_request; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uq_ai_native_request ON public.ai_agent_runs USING btree (created_by, session_id, native_request_id) WHERE ((provider_kind = 'native'::text) AND (native_request_id IS NOT NULL));


--
-- Name: uq_network_wireguard_peers_active_address; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uq_network_wireguard_peers_active_address ON public.network_wireguard_peers USING btree (tenant_id, workspace_id, gateway_id, overlay_address) WHERE (status = 'active'::text);


--
-- Name: uq_network_wireguard_peers_active_key; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uq_network_wireguard_peers_active_key ON public.network_wireguard_peers USING btree (tenant_id, workspace_id, public_key) WHERE (status = 'active'::text);


--
-- Name: uq_network_wireguard_peers_active_runtime; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX uq_network_wireguard_peers_active_runtime ON public.network_wireguard_peers USING btree (tenant_id, workspace_id, runtime_id) WHERE (status = 'active'::text);


--
-- Name: virtualization_capacity_reservations_source; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX virtualization_capacity_reservations_source ON public.virtualization_capacity_reservations USING btree (source_id) WHERE (state = 'reserved'::text);


--
-- Name: virtualization_capacity_sources_source; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX virtualization_capacity_sources_source ON public.virtualization_capacity_sources USING btree (source_id);


--
-- Name: virtualization_task_provider_identity; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX virtualization_task_provider_identity ON public.virtualization_tasks USING btree (((payload ->> 'providerSourceId'::text)), (((payload -> 'providerParams'::text) ->> 'vmid'::text))) WHERE ((provider = 'pve'::text) AND (task_kind = 'vm_create'::text) AND ((payload ->> 'providerIdentityPrepared'::text) = 'true'::text) AND (NULLIF((payload ->> 'providerSourceId'::text), ''::text) IS NOT NULL));


--
-- Name: virtualization_tasks_worker_pool; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX virtualization_tasks_worker_pool ON public.virtualization_tasks USING btree (((payload ->> 'workerPoolId'::text))) WHERE ((payload ->> 'workerPoolId'::text) IS NOT NULL);


--
-- Name: virtualization_vm_ssh_sessions_actor; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX virtualization_vm_ssh_sessions_actor ON public.virtualization_vm_ssh_sessions USING btree (actor_id, status, expires_at);


--
-- Name: virtualization_worker_pools_connection; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX virtualization_worker_pools_connection ON public.virtualization_worker_pools USING btree (connection_id);


--
-- Name: workflow_runs_capability_dispatch; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workflow_runs_capability_dispatch ON public.workflow_runs USING btree (lease_until, updated_at) WHERE ((scope = 'capability_task'::text) AND (status <> ALL (ARRAY['completed'::text, 'partially_completed'::text, 'failed'::text, 'canceled'::text, 'inconclusive'::text, 'blocked'::text])));


--
-- Name: workflow_runs_capability_intent; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX workflow_runs_capability_intent ON public.workflow_runs USING btree (((metadata ->> 'capabilityActorId'::text)), ((metadata ->> 'capabilityIdempotencyKey'::text))) WHERE (scope = 'capability_task'::text);


--
-- Name: workflow_runs_delivery_batch; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX workflow_runs_delivery_batch ON public.workflow_runs USING btree (delivery_batch_id) WHERE (delivery_batch_id IS NOT NULL);


--
-- Name: workflow_runs_delivery_dispatch; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX workflow_runs_delivery_dispatch ON public.workflow_runs USING btree (lease_until, updated_at) WHERE ((scope = 'delivery_batch'::text) AND (status <> ALL (ARRAY['completed'::text, 'partially_completed'::text, 'failed'::text, 'canceled'::text])));


--
-- Name: ai_memory_records ai_memory_queue_cleanup; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER ai_memory_queue_cleanup AFTER UPDATE ON public.ai_memory_records FOR EACH ROW WHEN ((old.revision IS DISTINCT FROM new.revision)) EXECUTE FUNCTION public.ai_memory_queue_cleanup();


--
-- Name: ai_memory_records ai_memory_record_fence; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER ai_memory_record_fence BEFORE UPDATE ON public.ai_memory_records FOR EACH ROW EXECUTE FUNCTION public.ai_memory_record_fence();


--
-- Name: ai_memory_sync_outbox ai_memory_require_purge_receipt; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER ai_memory_require_purge_receipt BEFORE UPDATE OF state ON public.ai_memory_sync_outbox FOR EACH ROW EXECUTE FUNCTION public.ai_memory_require_purge_receipt();


--
-- Name: ai_memory_records ai_memory_revision_fence; Type: TRIGGER; Schema: public; Owner: -
--

CREATE CONSTRAINT TRIGGER ai_memory_revision_fence AFTER INSERT OR UPDATE ON public.ai_memory_records DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION public.ai_memory_revision_fence();


--
-- Name: ai_messages ai_memory_revoke_message_source; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER ai_memory_revoke_message_source AFTER DELETE OR UPDATE OF content, role ON public.ai_messages FOR EACH ROW EXECUTE FUNCTION public.ai_memory_revoke_source();


--
-- Name: ai_memory_policies ai_memory_revoke_policy; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER ai_memory_revoke_policy AFTER INSERT OR DELETE OR UPDATE OF payload ON public.ai_memory_policies FOR EACH ROW EXECUTE FUNCTION public.ai_memory_revoke_policy();


--
-- Name: ai_sessions ai_memory_revoke_session_source; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER ai_memory_revoke_session_source AFTER DELETE OR UPDATE OF deleted_at, metadata ON public.ai_sessions FOR EACH ROW EXECUTE FUNCTION public.ai_memory_revoke_source();


--
-- Name: application_repositories application_repository_version; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER application_repository_version AFTER INSERT OR DELETE OR UPDATE ON public.application_repositories FOR EACH ROW EXECUTE FUNCTION public.bump_application_repository_version();


--
-- Name: assistant_mesh_assets assistant_mesh_archive_publication; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_archive_publication AFTER UPDATE OF payload ON public.assistant_mesh_assets FOR EACH ROW WHEN (((old.payload ? 'published'::text) AND ((old.payload -> 'published'::text) IS DISTINCT FROM (new.payload -> 'published'::text)))) EXECUTE FUNCTION public.assistant_mesh_archive_publication();


--
-- Name: ai_personal_agent_access assistant_mesh_delegation_heya_access_loss; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_delegation_heya_access_loss AFTER UPDATE OF status ON public.ai_personal_agent_access FOR EACH ROW WHEN (((old.status = 'approved'::text) AND (new.status IS DISTINCT FROM old.status))) EXECUTE FUNCTION public.assistant_mesh_invalidate_delegations();


--
-- Name: assistant_mesh_profiles assistant_mesh_delegation_profile_closed; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_delegation_profile_closed AFTER UPDATE OF open ON public.assistant_mesh_profiles FOR EACH ROW WHEN ((old.open AND (NOT new.open))) EXECUTE FUNCTION public.assistant_mesh_invalidate_delegations();


--
-- Name: users assistant_mesh_delegation_users_access_loss; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_delegation_users_access_loss AFTER UPDATE OF status ON public.users FOR EACH ROW WHEN (((old.status = 'active'::text) AND (new.status IS DISTINCT FROM old.status))) EXECUTE FUNCTION public.assistant_mesh_invalidate_delegations();


--
-- Name: app_settings assistant_mesh_freeze_due_inquiry_retention; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_freeze_due_inquiry_retention AFTER INSERT OR UPDATE OF value ON public.app_settings FOR EACH ROW WHEN ((new.setting_key = 'assistantMesh.organization'::text)) EXECUTE FUNCTION public.assistant_mesh_freeze_due_inquiry_retention();


--
-- Name: users assistant_mesh_guard_published_asset_owner_delete; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_guard_published_asset_owner_delete BEFORE DELETE ON public.users FOR EACH ROW EXECUTE FUNCTION public.assistant_mesh_guard_published_asset_owner_delete();


--
-- Name: ai_personal_agent_access assistant_mesh_heya_access_loss; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_heya_access_loss AFTER UPDATE OF status ON public.ai_personal_agent_access FOR EACH ROW WHEN (((old.status = 'approved'::text) AND (new.status IS DISTINCT FROM old.status))) EXECUTE FUNCTION public.assistant_mesh_invalidate_reception_access();


--
-- Name: ai_personal_agent_access assistant_mesh_profile_default_on_approval_insert; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_profile_default_on_approval_insert AFTER INSERT ON public.ai_personal_agent_access FOR EACH ROW WHEN ((new.status = 'approved'::text)) EXECUTE FUNCTION public.assistant_mesh_seed_profile_default();


--
-- Name: ai_personal_agent_access assistant_mesh_profile_default_on_approval_update; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_profile_default_on_approval_update AFTER UPDATE OF status ON public.ai_personal_agent_access FOR EACH ROW WHEN (((new.status = 'approved'::text) AND (old.status IS DISTINCT FROM 'approved'::text))) EXECUTE FUNCTION public.assistant_mesh_seed_profile_default();


--
-- Name: users assistant_mesh_users_access_loss; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER assistant_mesh_users_access_loss AFTER UPDATE OF status ON public.users FOR EACH ROW WHEN (((old.status = 'active'::text) AND (new.status IS DISTINCT FROM old.status))) EXECUTE FUNCTION public.assistant_mesh_invalidate_reception_access();


--
-- Name: catalog_template_versions catalog_template_version_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER catalog_template_version_immutable BEFORE DELETE OR UPDATE ON public.catalog_template_versions FOR EACH ROW EXECUTE FUNCTION public.reject_catalog_template_version_mutation();


--
-- Name: delivery_document_provenance delivery_document_provenance_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER delivery_document_provenance_immutable BEFORE DELETE OR UPDATE ON public.delivery_document_provenance FOR EACH ROW EXECUTE FUNCTION public.reject_catalog_template_version_mutation();


--
-- Name: directory_sync_runs directory_original_cancel_fence; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER directory_original_cancel_fence BEFORE UPDATE OF status ON public.directory_sync_runs FOR EACH ROW EXECUTE FUNCTION public.soha_directory_original_cancel_fence();


--
-- Name: docker_hosts docker_hosts_identity_guard; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER docker_hosts_identity_guard BEFORE INSERT OR UPDATE ON public.docker_hosts FOR EACH ROW EXECUTE FUNCTION public.guard_docker_hosts_identity();


--
-- Name: docker_projects docker_project_active_dlp_hold; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER docker_project_active_dlp_hold BEFORE DELETE ON public.docker_projects FOR EACH ROW EXECUTE FUNCTION public.guard_docker_project_dlp_deletion();


--
-- Name: docker_projects docker_project_runtime_identity_guard; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER docker_project_runtime_identity_guard BEFORE UPDATE ON public.docker_projects FOR EACH ROW EXECUTE FUNCTION public.guard_docker_project_runtime_identity();


--
-- Name: docker_projects docker_projects_identity_guard; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER docker_projects_identity_guard BEFORE INSERT OR UPDATE ON public.docker_projects FOR EACH ROW EXECUTE FUNCTION public.guard_docker_projects_identity();


--
-- Name: network_access_devices endpoint_channel_release_required; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER endpoint_channel_release_required BEFORE DELETE OR UPDATE OF owner_user_id, platform ON public.network_access_devices FOR EACH ROW EXECUTE FUNCTION public.guard_endpoint_channel_device_removal();


--
-- Name: network_access_gateways expire_gateway_dns_trust; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER expire_gateway_dns_trust AFTER UPDATE OF dns_servers, runtime_id, site_id, administrative_status ON public.network_access_gateways FOR EACH ROW EXECUTE FUNCTION public.expire_gateway_dns_trust();


--
-- Name: ai_knowledge_document_versions knowledge_document_version_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER knowledge_document_version_immutable BEFORE UPDATE ON public.ai_knowledge_document_versions FOR EACH ROW EXECUTE FUNCTION public.reject_knowledge_version_update();


--
-- Name: ai_knowledge_version_chunks knowledge_version_chunk_immutable; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER knowledge_version_chunk_immutable BEFORE UPDATE ON public.ai_knowledge_version_chunks FOR EACH ROW EXECUTE FUNCTION public.reject_knowledge_version_update();


--
-- Name: network_access_nas_bindings managed_radius_binding_owner; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER managed_radius_binding_owner BEFORE UPDATE OF runtime_id, site_id, nas_id, status, eap_server_trust ON public.network_access_nas_bindings FOR EACH ROW EXECUTE FUNCTION public.guard_managed_radius_binding();


--
-- Name: network_runtime_credentials managed_radius_credential_owner; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER managed_radius_credential_owner BEFORE INSERT ON public.network_runtime_credentials FOR EACH ROW EXECUTE FUNCTION public.guard_managed_radius_credential();


--
-- Name: manifest_packages manifest_packages_ensure_source; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER manifest_packages_ensure_source AFTER INSERT ON public.manifest_packages FOR EACH ROW EXECUTE FUNCTION public.ensure_manifest_package_source();


--
-- Name: network_access_devices network_access_devices_posture_version; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER network_access_devices_posture_version BEFORE UPDATE ON public.network_access_devices FOR EACH ROW EXECUTE FUNCTION public.bump_network_device_posture_version();


--
-- Name: network_access_gateways network_gateway_dns_lock; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER network_gateway_dns_lock BEFORE UPDATE OF dns_servers, runtime_id, site_id, administrative_status ON public.network_access_gateways FOR EACH STATEMENT EXECUTE FUNCTION public.network_workload_mutation_lock();


--
-- Name: network_access_devices network_password_station_guard; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER network_password_station_guard BEFORE UPDATE ON public.network_access_devices FOR EACH ROW EXECUTE FUNCTION public.guard_network_password_station();


--
-- Name: service_accounts network_workload_account_lock; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER network_workload_account_lock BEFORE UPDATE OF status, role_ids, team_ids ON public.service_accounts FOR EACH STATEMENT EXECUTE FUNCTION public.network_workload_mutation_lock();


--
-- Name: network_runtime_credentials network_workload_credential_lock; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER network_workload_credential_lock BEFORE DELETE OR UPDATE OF status ON public.network_runtime_credentials FOR EACH STATEMENT EXECUTE FUNCTION public.network_workload_mutation_lock();


--
-- Name: service_account_tokens network_workload_token_lock; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER network_workload_token_lock BEFORE DELETE OR UPDATE OF revoked_at, expires_at, permission_keys ON public.service_account_tokens FOR EACH STATEMENT EXECUTE FUNCTION public.network_workload_mutation_lock();


--
-- Name: identity_outpost_runtime_deployments outpost_parent_slot_owner; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER outpost_parent_slot_owner BEFORE INSERT OR UPDATE ON public.identity_outpost_runtime_deployments FOR EACH ROW EXECUTE FUNCTION public.reserve_parent_runtime_uid();


--
-- Name: ai_personal_environments personal_environment_legacy_binding; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER personal_environment_legacy_binding BEFORE INSERT OR UPDATE ON public.ai_personal_environments FOR EACH ROW EXECUTE FUNCTION public.sync_legacy_personal_environment_binding();


--
-- Name: network_proxy_deployments proxy_parent_slot_owner; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER proxy_parent_slot_owner BEFORE INSERT OR UPDATE ON public.network_proxy_deployments FOR EACH ROW EXECUTE FUNCTION public.reserve_parent_runtime_uid();


--
-- Name: network_radius_pools radius_parent_slot_owner; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER radius_parent_slot_owner BEFORE INSERT OR UPDATE ON public.network_radius_pools FOR EACH ROW EXECUTE FUNCTION public.reserve_parent_runtime_uid();


--
-- Name: service_accounts revoke_service_account_network_credentials; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER revoke_service_account_network_credentials AFTER UPDATE OF status, role_ids, team_ids ON public.service_accounts FOR EACH ROW EXECUTE FUNCTION public.revoke_service_account_network_credentials();


--
-- Name: network_runtime_credentials revoke_workload_credential_network; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER revoke_workload_credential_network AFTER DELETE OR UPDATE OF status ON public.network_runtime_credentials FOR EACH ROW EXECUTE FUNCTION public.revoke_workload_credential_network();


--
-- Name: service_account_tokens revoke_workload_token_credentials; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER revoke_workload_token_credentials AFTER DELETE OR UPDATE OF revoked_at, expires_at, permission_keys ON public.service_account_tokens FOR EACH ROW EXECUTE FUNCTION public.revoke_workload_token_credentials();


--
-- Name: application_environments service_reference_binding; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER service_reference_binding BEFORE DELETE OR UPDATE ON public.application_environments FOR EACH ROW EXECUTE FUNCTION public.guard_service_reference_binding();


--
-- Name: environment_service_references service_reference_index; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER service_reference_index AFTER INSERT OR UPDATE ON public.environment_service_references FOR EACH ROW EXECUTE FUNCTION public.index_service_reference_targets();


--
-- Name: manifest_bindings service_reference_manifest_binding; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER service_reference_manifest_binding BEFORE DELETE OR UPDATE ON public.manifest_bindings FOR EACH ROW EXECUTE FUNCTION public.guard_service_reference_manifest_binding();


--
-- Name: manifest_packages service_reference_manifest_package; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER service_reference_manifest_package BEFORE DELETE OR UPDATE ON public.manifest_packages FOR EACH ROW EXECUTE FUNCTION public.guard_service_reference_manifest_package();


--
-- Name: manifest_sources service_reference_manifest_source; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER service_reference_manifest_source BEFORE DELETE OR UPDATE ON public.manifest_sources FOR EACH ROW EXECUTE FUNCTION public.guard_service_reference_manifest_source();


--
-- Name: release_targets service_reference_target; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER service_reference_target BEFORE INSERT OR DELETE OR UPDATE ON public.release_targets FOR EACH ROW EXECUTE FUNCTION public.guard_service_reference_target();


--
-- Name: environment_service_references service_reference_write; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER service_reference_write BEFORE INSERT OR DELETE OR UPDATE ON public.environment_service_references FOR EACH ROW EXECUTE FUNCTION public.guard_service_reference_write();


--
-- Name: alert_events soha_inspection_alert_occurrence; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER soha_inspection_alert_occurrence BEFORE INSERT OR UPDATE ON public.alert_events FOR EACH ROW EXECUTE FUNCTION public.soha_inspection_alert_occurrence();


--
-- Name: alert_events soha_inspection_capture_alert; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER soha_inspection_capture_alert AFTER INSERT OR UPDATE ON public.alert_events FOR EACH ROW EXECUTE FUNCTION public.soha_inspection_capture_alert();


--
-- Name: ai_access_policies ai_access_policies_ai_client_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_access_policies
    ADD CONSTRAINT ai_access_policies_ai_client_id_fkey FOREIGN KEY (ai_client_id) REFERENCES public.ai_clients(id) ON DELETE CASCADE;


--
-- Name: ai_agent_run_events ai_agent_run_events_run_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_run_events
    ADD CONSTRAINT ai_agent_run_events_run_id_fkey FOREIGN KEY (run_id) REFERENCES public.ai_agent_runs(id) ON DELETE CASCADE;


--
-- Name: ai_agent_run_steps ai_agent_run_steps_run_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_run_steps
    ADD CONSTRAINT ai_agent_run_steps_run_id_fkey FOREIGN KEY (run_id) REFERENCES public.ai_agent_runs(id) ON DELETE CASCADE;


--
-- Name: ai_agent_runs ai_agent_runs_root_cause_run_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_runs
    ADD CONSTRAINT ai_agent_runs_root_cause_run_id_fkey FOREIGN KEY (root_cause_run_id) REFERENCES public.ai_root_cause_runs(id) ON DELETE SET NULL;


--
-- Name: ai_agent_runs ai_agent_runs_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_agent_runs
    ADD CONSTRAINT ai_agent_runs_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.ai_sessions(id) ON DELETE SET NULL;


--
-- Name: ai_automation_policies ai_automation_policies_analysis_profile_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_automation_policies
    ADD CONSTRAINT ai_automation_policies_analysis_profile_id_fkey FOREIGN KEY (analysis_profile_id) REFERENCES public.ai_analysis_profiles(id);


--
-- Name: ai_evaluation_results ai_evaluation_results_run_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_results
    ADD CONSTRAINT ai_evaluation_results_run_id_fkey FOREIGN KEY (run_id) REFERENCES public.ai_evaluation_runs(id) ON DELETE CASCADE;


--
-- Name: ai_gateway_llm_cache_entries ai_gateway_llm_cache_entries_upstream_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_llm_cache_entries
    ADD CONSTRAINT ai_gateway_llm_cache_entries_upstream_id_fkey FOREIGN KEY (upstream_id) REFERENCES public.ai_gateway_llm_upstreams(id) ON DELETE SET NULL;


--
-- Name: ai_gateway_llm_model_routes ai_gateway_llm_model_routes_upstream_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_llm_model_routes
    ADD CONSTRAINT ai_gateway_llm_model_routes_upstream_id_fkey FOREIGN KEY (upstream_id) REFERENCES public.ai_gateway_llm_upstreams(id) ON DELETE SET NULL;


--
-- Name: ai_gateway_skill_bindings ai_gateway_skill_bindings_ai_client_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_gateway_skill_bindings
    ADD CONSTRAINT ai_gateway_skill_bindings_ai_client_id_fkey FOREIGN KEY (ai_client_id) REFERENCES public.ai_clients(id) ON DELETE CASCADE;


--
-- Name: ai_inspection_runs ai_inspection_runs_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_inspection_runs
    ADD CONSTRAINT ai_inspection_runs_task_id_fkey FOREIGN KEY (task_id) REFERENCES public.ai_inspection_tasks(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_chunks ai_knowledge_chunks_document_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_chunks
    ADD CONSTRAINT ai_knowledge_chunks_document_id_fkey FOREIGN KEY (document_id) REFERENCES public.ai_knowledge_documents(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_chunks ai_knowledge_chunks_knowledge_base_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_chunks
    ADD CONSTRAINT ai_knowledge_chunks_knowledge_base_id_fkey FOREIGN KEY (knowledge_base_id) REFERENCES public.ai_knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_document_versions ai_knowledge_document_versions_document_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_document_versions
    ADD CONSTRAINT ai_knowledge_document_versions_document_id_fkey FOREIGN KEY (document_id) REFERENCES public.ai_knowledge_documents(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_documents ai_knowledge_documents_knowledge_base_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_documents
    ADD CONSTRAINT ai_knowledge_documents_knowledge_base_id_fkey FOREIGN KEY (knowledge_base_id) REFERENCES public.ai_knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_documents ai_knowledge_documents_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_documents
    ADD CONSTRAINT ai_knowledge_documents_source_id_fkey FOREIGN KEY (source_id) REFERENCES public.ai_knowledge_sources(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_index_revisions ai_knowledge_index_revisions_knowledge_base_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_index_revisions
    ADD CONSTRAINT ai_knowledge_index_revisions_knowledge_base_id_fkey FOREIGN KEY (knowledge_base_id) REFERENCES public.ai_knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_ingestion_document_staging ai_knowledge_ingestion_document_staging_job_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_ingestion_document_staging
    ADD CONSTRAINT ai_knowledge_ingestion_document_staging_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.ai_knowledge_ingestion_jobs(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_ingestion_jobs ai_knowledge_ingestion_jobs_knowledge_base_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_ingestion_jobs
    ADD CONSTRAINT ai_knowledge_ingestion_jobs_knowledge_base_id_fkey FOREIGN KEY (knowledge_base_id) REFERENCES public.ai_knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_ingestion_jobs ai_knowledge_ingestion_jobs_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_ingestion_jobs
    ADD CONSTRAINT ai_knowledge_ingestion_jobs_source_id_fkey FOREIGN KEY (source_id) REFERENCES public.ai_knowledge_sources(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_ingestion_stages ai_knowledge_ingestion_stages_job_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_ingestion_stages
    ADD CONSTRAINT ai_knowledge_ingestion_stages_job_id_fkey FOREIGN KEY (job_id) REFERENCES public.ai_knowledge_ingestion_jobs(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_sources ai_knowledge_sources_knowledge_base_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_sources
    ADD CONSTRAINT ai_knowledge_sources_knowledge_base_id_fkey FOREIGN KEY (knowledge_base_id) REFERENCES public.ai_knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_sync_runs ai_knowledge_sync_runs_knowledge_base_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_sync_runs
    ADD CONSTRAINT ai_knowledge_sync_runs_knowledge_base_id_fkey FOREIGN KEY (knowledge_base_id) REFERENCES public.ai_knowledge_bases(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_sync_runs ai_knowledge_sync_runs_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_sync_runs
    ADD CONSTRAINT ai_knowledge_sync_runs_source_id_fkey FOREIGN KEY (source_id) REFERENCES public.ai_knowledge_sources(id) ON DELETE CASCADE;


--
-- Name: ai_knowledge_version_chunks ai_knowledge_version_chunks_document_version_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_knowledge_version_chunks
    ADD CONSTRAINT ai_knowledge_version_chunks_document_version_id_fkey FOREIGN KEY (document_version_id) REFERENCES public.ai_knowledge_document_versions(id) ON DELETE CASCADE;


--
-- Name: ai_memory_sync_outbox ai_memory_sync_outbox_dependency_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_memory_sync_outbox
    ADD CONSTRAINT ai_memory_sync_outbox_dependency_id_fkey FOREIGN KEY (dependency_id) REFERENCES public.ai_memory_sync_outbox(id);


--
-- Name: ai_memory_sync_outbox ai_memory_sync_outbox_record_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_memory_sync_outbox
    ADD CONSTRAINT ai_memory_sync_outbox_record_id_fkey FOREIGN KEY (record_id) REFERENCES public.ai_memory_records(id);


--
-- Name: ai_messages ai_messages_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_messages
    ADD CONSTRAINT ai_messages_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.ai_sessions(id) ON DELETE CASCADE;


--
-- Name: ai_native_tool_budget ai_native_tool_budget_run_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_native_tool_budget
    ADD CONSTRAINT ai_native_tool_budget_run_id_fkey FOREIGN KEY (run_id) REFERENCES public.ai_agent_runs(id) ON DELETE CASCADE;


--
-- Name: ai_personal_assistants ai_personal_assistants_main_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_assistants
    ADD CONSTRAINT ai_personal_assistants_main_session_id_fkey FOREIGN KEY (main_session_id) REFERENCES public.ai_sessions(id);


--
-- Name: ai_personal_browser_controls ai_personal_browser_controls_assistant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_browser_controls
    ADD CONSTRAINT ai_personal_browser_controls_assistant_id_fkey FOREIGN KEY (assistant_id) REFERENCES public.ai_personal_assistants(id);


--
-- Name: ai_personal_commands ai_personal_commands_assistant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_commands
    ADD CONSTRAINT ai_personal_commands_assistant_id_fkey FOREIGN KEY (assistant_id) REFERENCES public.ai_personal_environments(assistant_id);


--
-- Name: ai_personal_environments ai_personal_environments_assistant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_environments
    ADD CONSTRAINT ai_personal_environments_assistant_id_fkey FOREIGN KEY (assistant_id) REFERENCES public.ai_personal_assistants(id);


--
-- Name: ai_personal_feed_items ai_personal_feed_items_owner_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_feed_items
    ADD CONSTRAINT ai_personal_feed_items_owner_fkey FOREIGN KEY (owner) REFERENCES public.ai_personal_feed_settings(owner);


--
-- Name: ai_personal_guest_renewals ai_personal_guest_renewals_binding_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_guest_renewals
    ADD CONSTRAINT ai_personal_guest_renewals_binding_id_fkey FOREIGN KEY (binding_id) REFERENCES public.ai_personal_guests(binding_id);


--
-- Name: ai_personal_guests ai_personal_guests_assistant_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_personal_guests
    ADD CONSTRAINT ai_personal_guests_assistant_id_fkey FOREIGN KEY (assistant_id) REFERENCES public.ai_personal_environments(assistant_id);


--
-- Name: alert_rule_runs alert_rule_runs_rule_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.alert_rule_runs
    ADD CONSTRAINT alert_rule_runs_rule_id_fkey FOREIGN KEY (rule_id) REFERENCES public.alert_rules(id) ON DELETE CASCADE;


--
-- Name: announcement_receipts announcement_receipts_announcement_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.announcement_receipts
    ADD CONSTRAINT announcement_receipts_announcement_id_fkey FOREIGN KEY (announcement_id) REFERENCES public.announcements(id) ON DELETE CASCADE;


--
-- Name: announcement_receipts announcement_receipts_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.announcement_receipts
    ADD CONSTRAINT announcement_receipts_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: application_build_sources application_build_sources_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_build_sources
    ADD CONSTRAINT application_build_sources_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE CASCADE;


--
-- Name: application_environments application_environments_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_environments
    ADD CONSTRAINT application_environments_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE CASCADE;


--
-- Name: application_environments application_environments_cluster_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_environments
    ADD CONSTRAINT application_environments_cluster_id_fkey FOREIGN KEY (cluster_id) REFERENCES public.clusters(id) ON DELETE SET NULL;


--
-- Name: application_environments application_environments_registry_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_environments
    ADD CONSTRAINT application_environments_registry_id_fkey FOREIGN KEY (registry_id) REFERENCES public.registry_connections(id) ON DELETE SET NULL;


--
-- Name: application_repositories application_repositories_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_repositories
    ADD CONSTRAINT application_repositories_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE CASCADE;


--
-- Name: application_repositories application_repositories_repository_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_repositories
    ADD CONSTRAINT application_repositories_repository_id_fkey FOREIGN KEY (repository_id) REFERENCES public.repositories(id) ON DELETE CASCADE;


--
-- Name: application_service_containers application_service_containers_service_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_service_containers
    ADD CONSTRAINT application_service_containers_service_id_fkey FOREIGN KEY (service_id) REFERENCES public.application_services(id) ON DELETE CASCADE;


--
-- Name: application_services application_services_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_services
    ADD CONSTRAINT application_services_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE CASCADE;


--
-- Name: application_services application_services_repository_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.application_services
    ADD CONSTRAINT application_services_repository_id_fkey FOREIGN KEY (repository_id) REFERENCES public.repositories(id) ON DELETE SET NULL;


--
-- Name: assistant_mesh_assets assistant_mesh_assets_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_assets
    ADD CONSTRAINT assistant_mesh_assets_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: assistant_mesh_delegations assistant_mesh_delegations_caller_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_delegations
    ADD CONSTRAINT assistant_mesh_delegations_caller_id_fkey FOREIGN KEY (caller_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: assistant_mesh_delegations assistant_mesh_delegations_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_delegations
    ADD CONSTRAINT assistant_mesh_delegations_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: assistant_mesh_inquiries assistant_mesh_inquiries_caller_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_inquiries
    ADD CONSTRAINT assistant_mesh_inquiries_caller_id_fkey FOREIGN KEY (caller_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: assistant_mesh_inquiries assistant_mesh_inquiries_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_inquiries
    ADD CONSTRAINT assistant_mesh_inquiries_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: assistant_mesh_inquiry_aliases assistant_mesh_inquiry_aliases_caller_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_inquiry_aliases
    ADD CONSTRAINT assistant_mesh_inquiry_aliases_caller_id_fkey FOREIGN KEY (caller_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: assistant_mesh_inquiry_aliases assistant_mesh_inquiry_aliases_inquiry_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_inquiry_aliases
    ADD CONSTRAINT assistant_mesh_inquiry_aliases_inquiry_id_fkey FOREIGN KEY (inquiry_id) REFERENCES public.assistant_mesh_inquiries(id) ON DELETE CASCADE;


--
-- Name: assistant_mesh_managed_devices assistant_mesh_managed_devices_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_managed_devices
    ADD CONSTRAINT assistant_mesh_managed_devices_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: assistant_mesh_profiles assistant_mesh_profiles_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_profiles
    ADD CONSTRAINT assistant_mesh_profiles_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: assistant_mesh_retired_versions assistant_mesh_retired_versions_asset_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.assistant_mesh_retired_versions
    ADD CONSTRAINT assistant_mesh_retired_versions_asset_id_fkey FOREIGN KEY (asset_id) REFERENCES public.assistant_mesh_assets(id) ON DELETE CASCADE;


--
-- Name: cli_refresh_credentials cli_refresh_credentials_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cli_refresh_credentials
    ADD CONSTRAINT cli_refresh_credentials_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.sessions(id) ON DELETE CASCADE;


--
-- Name: cluster_credentials_meta cluster_credentials_meta_cluster_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.cluster_credentials_meta
    ADD CONSTRAINT cluster_credentials_meta_cluster_id_fkey FOREIGN KEY (cluster_id) REFERENCES public.clusters(id);


--
-- Name: content_transfer_records content_transfer_records_destination_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.content_transfer_records
    ADD CONSTRAINT content_transfer_records_destination_id_fkey FOREIGN KEY (destination_id) REFERENCES public.content_transfer_destinations(id);


--
-- Name: delivery_batches delivery_batches_root_run_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_batches
    ADD CONSTRAINT delivery_batches_root_run_id_fkey FOREIGN KEY (root_run_id) REFERENCES public.workflow_runs(id);


--
-- Name: delivery_plan_service_reference_impacts delivery_plan_service_reference_impacts_plan_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_plan_service_reference_impacts
    ADD CONSTRAINT delivery_plan_service_reference_impacts_plan_id_fkey FOREIGN KEY (plan_id) REFERENCES public.delivery_plans(id) ON DELETE CASCADE;


--
-- Name: delivery_template_source_objects delivery_template_source_objects_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_template_source_objects
    ADD CONSTRAINT delivery_template_source_objects_source_id_fkey FOREIGN KEY (source_id) REFERENCES public.delivery_template_sources(id);


--
-- Name: delivery_template_sync_runs delivery_template_sync_runs_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_template_sync_runs
    ADD CONSTRAINT delivery_template_sync_runs_source_id_fkey FOREIGN KEY (source_id) REFERENCES public.delivery_template_sources(id);


--
-- Name: delivery_trigger_events delivery_trigger_events_trigger_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.delivery_trigger_events
    ADD CONSTRAINT delivery_trigger_events_trigger_id_fkey FOREIGN KEY (trigger_id) REFERENCES public.delivery_triggers(id);


--
-- Name: directory_conflicts directory_conflicts_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_conflicts
    ADD CONSTRAINT directory_conflicts_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_connection_credentials directory_connection_credentials_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_connection_credentials
    ADD CONSTRAINT directory_connection_credentials_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_event_inbox directory_event_inbox_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_event_inbox
    ADD CONSTRAINT directory_event_inbox_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_memberships directory_memberships_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_memberships
    ADD CONSTRAINT directory_memberships_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_organizations directory_organizations_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_organizations
    ADD CONSTRAINT directory_organizations_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_people directory_people_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_people
    ADD CONSTRAINT directory_people_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_scim_memberships directory_scim_memberships_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_scim_memberships
    ADD CONSTRAINT directory_scim_memberships_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_scim_organizations directory_scim_organizations_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_scim_organizations
    ADD CONSTRAINT directory_scim_organizations_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_scim_people directory_scim_people_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_scim_people
    ADD CONSTRAINT directory_scim_people_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_scim_tokens directory_scim_tokens_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_scim_tokens
    ADD CONSTRAINT directory_scim_tokens_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_sync_policies directory_sync_policies_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_sync_policies
    ADD CONSTRAINT directory_sync_policies_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_sync_runs directory_sync_runs_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_sync_runs
    ADD CONSTRAINT directory_sync_runs_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: directory_webhook_credentials directory_webhook_credentials_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.directory_webhook_credentials
    ADD CONSTRAINT directory_webhook_credentials_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.directory_connections(id) ON DELETE CASCADE;


--
-- Name: docker_host_agent_installations docker_host_agent_installations_host_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_host_agent_installations
    ADD CONSTRAINT docker_host_agent_installations_host_id_fkey FOREIGN KEY (host_id) REFERENCES public.docker_hosts(id) ON DELETE CASCADE;


--
-- Name: docker_host_agent_installations docker_host_agent_installations_operation_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_host_agent_installations
    ADD CONSTRAINT docker_host_agent_installations_operation_id_fkey FOREIGN KEY (operation_id) REFERENCES public.docker_operations(id) ON DELETE CASCADE;


--
-- Name: docker_operation_logs docker_operation_logs_operation_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_operation_logs
    ADD CONSTRAINT docker_operation_logs_operation_id_fkey FOREIGN KEY (operation_id) REFERENCES public.docker_operations(id) ON DELETE CASCADE;


--
-- Name: docker_operations docker_operations_host_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_operations
    ADD CONSTRAINT docker_operations_host_id_fkey FOREIGN KEY (host_id) REFERENCES public.docker_hosts(id) ON DELETE SET NULL;


--
-- Name: docker_operations docker_operations_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_operations
    ADD CONSTRAINT docker_operations_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.docker_projects(id) ON DELETE SET NULL;


--
-- Name: docker_operations docker_operations_service_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_operations
    ADD CONSTRAINT docker_operations_service_id_fkey FOREIGN KEY (service_id) REFERENCES public.docker_services(id) ON DELETE SET NULL;


--
-- Name: docker_port_mappings docker_port_mappings_host_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_port_mappings
    ADD CONSTRAINT docker_port_mappings_host_id_fkey FOREIGN KEY (host_id) REFERENCES public.docker_hosts(id) ON DELETE CASCADE;


--
-- Name: docker_port_mappings docker_port_mappings_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_port_mappings
    ADD CONSTRAINT docker_port_mappings_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.docker_projects(id) ON DELETE SET NULL;


--
-- Name: docker_port_mappings docker_port_mappings_service_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_port_mappings
    ADD CONSTRAINT docker_port_mappings_service_id_fkey FOREIGN KEY (service_id) REFERENCES public.docker_services(id) ON DELETE SET NULL;


--
-- Name: docker_projects docker_projects_host_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_projects
    ADD CONSTRAINT docker_projects_host_id_fkey FOREIGN KEY (host_id) REFERENCES public.docker_hosts(id) ON DELETE CASCADE;


--
-- Name: docker_services docker_services_host_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_services
    ADD CONSTRAINT docker_services_host_id_fkey FOREIGN KEY (host_id) REFERENCES public.docker_hosts(id) ON DELETE CASCADE;


--
-- Name: docker_services docker_services_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_services
    ADD CONSTRAINT docker_services_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.docker_projects(id) ON DELETE CASCADE;


--
-- Name: docker_volume_dlp_appeals docker_volume_dlp_appeals_event_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_appeals
    ADD CONSTRAINT docker_volume_dlp_appeals_event_id_fkey FOREIGN KEY (event_id) REFERENCES public.docker_volume_dlp_events(id);


--
-- Name: docker_volume_dlp_authorizations docker_volume_dlp_authorizations_event_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_authorizations
    ADD CONSTRAINT docker_volume_dlp_authorizations_event_id_fkey FOREIGN KEY (event_id) REFERENCES public.docker_volume_dlp_bindings(event_id);


--
-- Name: docker_volume_dlp_bindings docker_volume_dlp_bindings_event_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_bindings
    ADD CONSTRAINT docker_volume_dlp_bindings_event_id_fkey FOREIGN KEY (event_id) REFERENCES public.docker_volume_dlp_events(id);


--
-- Name: docker_volume_dlp_policies docker_volume_dlp_policies_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.docker_volume_dlp_policies
    ADD CONSTRAINT docker_volume_dlp_policies_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.docker_projects(id) ON DELETE CASCADE;


--
-- Name: endpoint_channel_challenges endpoint_channel_challenges_credential_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.endpoint_channel_challenges
    ADD CONSTRAINT endpoint_channel_challenges_credential_id_fkey FOREIGN KEY (credential_id) REFERENCES public.network_runtime_credentials(id);


--
-- Name: endpoint_channel_policies endpoint_channel_policies_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.endpoint_channel_policies
    ADD CONSTRAINT endpoint_channel_policies_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.network_access_devices(id) ON DELETE CASCADE;


--
-- Name: endpoint_channel_runtime_owners endpoint_channel_runtime_owners_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.endpoint_channel_runtime_owners
    ADD CONSTRAINT endpoint_channel_runtime_owners_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.network_access_devices(id) ON DELETE CASCADE;


--
-- Name: environment_service_reference_candidates environment_service_reference_candidat_consumer_binding_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_reference_candidates
    ADD CONSTRAINT environment_service_reference_candidat_consumer_binding_id_fkey FOREIGN KEY (consumer_binding_id) REFERENCES public.application_environments(id) ON DELETE CASCADE;


--
-- Name: environment_service_reference_candidates environment_service_reference_candidates_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_reference_candidates
    ADD CONSTRAINT environment_service_reference_candidates_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE CASCADE;


--
-- Name: environment_service_reference_candidates environment_service_reference_candidates_service_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_reference_candidates
    ADD CONSTRAINT environment_service_reference_candidates_service_id_fkey FOREIGN KEY (service_id) REFERENCES public.application_services(id) ON DELETE CASCADE;


--
-- Name: environment_service_reference_targets environment_service_reference_targets_reference_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_reference_targets
    ADD CONSTRAINT environment_service_reference_targets_reference_id_fkey FOREIGN KEY (reference_id) REFERENCES public.environment_service_references(id) ON DELETE CASCADE;


--
-- Name: environment_service_reference_targets environment_service_reference_targets_target_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_reference_targets
    ADD CONSTRAINT environment_service_reference_targets_target_id_fkey FOREIGN KEY (target_id) REFERENCES public.release_targets(id) ON DELETE RESTRICT;


--
-- Name: environment_service_references environment_service_references_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_references
    ADD CONSTRAINT environment_service_references_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE RESTRICT;


--
-- Name: environment_service_references environment_service_references_consumer_binding_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_references
    ADD CONSTRAINT environment_service_references_consumer_binding_id_fkey FOREIGN KEY (consumer_binding_id) REFERENCES public.application_environments(id) ON DELETE CASCADE;


--
-- Name: environment_service_references environment_service_references_service_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_references
    ADD CONSTRAINT environment_service_references_service_id_fkey FOREIGN KEY (service_id) REFERENCES public.application_services(id) ON DELETE RESTRICT;


--
-- Name: environment_service_references environment_service_references_source_binding_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.environment_service_references
    ADD CONSTRAINT environment_service_references_source_binding_id_fkey FOREIGN KEY (source_binding_id) REFERENCES public.application_environments(id) ON DELETE RESTRICT;


--
-- Name: execution_artifacts execution_artifacts_application_environment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_artifacts
    ADD CONSTRAINT execution_artifacts_application_environment_id_fkey FOREIGN KEY (application_environment_id) REFERENCES public.application_environments(id) ON DELETE SET NULL;


--
-- Name: execution_artifacts execution_artifacts_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_artifacts
    ADD CONSTRAINT execution_artifacts_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE CASCADE;


--
-- Name: execution_artifacts execution_artifacts_execution_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_artifacts
    ADD CONSTRAINT execution_artifacts_execution_task_id_fkey FOREIGN KEY (execution_task_id) REFERENCES public.execution_tasks(id) ON DELETE CASCADE;


--
-- Name: execution_artifacts execution_artifacts_release_bundle_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_artifacts
    ADD CONSTRAINT execution_artifacts_release_bundle_id_fkey FOREIGN KEY (release_bundle_id) REFERENCES public.release_bundles(id) ON DELETE SET NULL;


--
-- Name: execution_artifacts execution_artifacts_workflow_run_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_artifacts
    ADD CONSTRAINT execution_artifacts_workflow_run_id_fkey FOREIGN KEY (workflow_run_id) REFERENCES public.workflow_runs(id) ON DELETE SET NULL;


--
-- Name: execution_callbacks execution_callbacks_execution_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_callbacks
    ADD CONSTRAINT execution_callbacks_execution_task_id_fkey FOREIGN KEY (execution_task_id) REFERENCES public.execution_tasks(id) ON DELETE CASCADE;


--
-- Name: execution_logs execution_logs_execution_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_logs
    ADD CONSTRAINT execution_logs_execution_task_id_fkey FOREIGN KEY (execution_task_id) REFERENCES public.execution_tasks(id) ON DELETE CASCADE;


--
-- Name: execution_tasks execution_tasks_application_environment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_tasks
    ADD CONSTRAINT execution_tasks_application_environment_id_fkey FOREIGN KEY (application_environment_id) REFERENCES public.application_environments(id) ON DELETE SET NULL;


--
-- Name: execution_tasks execution_tasks_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_tasks
    ADD CONSTRAINT execution_tasks_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE CASCADE;


--
-- Name: execution_tasks execution_tasks_release_bundle_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.execution_tasks
    ADD CONSTRAINT execution_tasks_release_bundle_id_fkey FOREIGN KEY (release_bundle_id) REFERENCES public.release_bundles(id) ON DELETE SET NULL;


--
-- Name: ai_evaluation_runs fk_ai_evaluation_runs_dataset; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ai_evaluation_runs
    ADD CONSTRAINT fk_ai_evaluation_runs_dataset FOREIGN KEY (dataset_id, dataset_version) REFERENCES public.ai_evaluation_datasets(id, version);


--
-- Name: healing_runs healing_runs_policy_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.healing_runs
    ADD CONSTRAINT healing_runs_policy_id_fkey FOREIGN KEY (policy_id) REFERENCES public.healing_policies(id) ON DELETE CASCADE;


--
-- Name: hosted_app_auth_tickets hosted_app_auth_tickets_app_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_auth_tickets
    ADD CONSTRAINT hosted_app_auth_tickets_app_id_fkey FOREIGN KEY (app_id) REFERENCES public.hosted_apps(id) ON DELETE CASCADE;


--
-- Name: hosted_app_data_usage_checks hosted_app_data_usage_checks_app_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_data_usage_checks
    ADD CONSTRAINT hosted_app_data_usage_checks_app_id_fkey FOREIGN KEY (app_id) REFERENCES public.hosted_apps(id) ON DELETE CASCADE;


--
-- Name: hosted_app_revisions hosted_app_revisions_app_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_revisions
    ADD CONSTRAINT hosted_app_revisions_app_id_fkey FOREIGN KEY (app_id) REFERENCES public.hosted_apps(id) ON DELETE CASCADE;


--
-- Name: hosted_app_rollback_idempotency hosted_app_rollback_idempotency_app_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_rollback_idempotency
    ADD CONSTRAINT hosted_app_rollback_idempotency_app_id_fkey FOREIGN KEY (app_id) REFERENCES public.hosted_apps(id) ON DELETE CASCADE;


--
-- Name: hosted_app_runtime_configs hosted_app_runtime_configs_app_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_runtime_configs
    ADD CONSTRAINT hosted_app_runtime_configs_app_id_fkey FOREIGN KEY (app_id) REFERENCES public.hosted_apps(id) ON DELETE CASCADE;


--
-- Name: hosted_app_visibility_approvals hosted_app_visibility_approvals_app_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.hosted_app_visibility_approvals
    ADD CONSTRAINT hosted_app_visibility_approvals_app_id_fkey FOREIGN KEY (app_id) REFERENCES public.hosted_apps(id) ON DELETE CASCADE;


--
-- Name: identity_application_assignments identity_application_assignments_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_application_assignments
    ADD CONSTRAINT identity_application_assignments_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.identity_applications(id) ON DELETE CASCADE;


--
-- Name: identity_application_favorites identity_application_favorites_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_application_favorites
    ADD CONSTRAINT identity_application_favorites_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.identity_applications(id) ON DELETE CASCADE;


--
-- Name: identity_application_favorites identity_application_favorites_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_application_favorites
    ADD CONSTRAINT identity_application_favorites_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: identity_application_launches identity_application_launches_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_application_launches
    ADD CONSTRAINT identity_application_launches_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.identity_applications(id) ON DELETE CASCADE;


--
-- Name: identity_application_launches identity_application_launches_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_application_launches
    ADD CONSTRAINT identity_application_launches_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: identity_applications identity_applications_provider_binding_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_applications
    ADD CONSTRAINT identity_applications_provider_binding_fk FOREIGN KEY (provider_id, id, provider_type) REFERENCES public.identity_providers(id, application_id, type);


--
-- Name: identity_authorization_codes identity_authorization_codes_client_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_authorization_codes
    ADD CONSTRAINT identity_authorization_codes_client_id_fkey FOREIGN KEY (client_id) REFERENCES public.identity_oidc_clients(client_id) ON DELETE CASCADE;


--
-- Name: identity_authorization_codes identity_authorization_codes_provider_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_authorization_codes
    ADD CONSTRAINT identity_authorization_codes_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES public.identity_providers(id) ON DELETE CASCADE;


--
-- Name: identity_authorization_codes identity_authorization_codes_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_authorization_codes
    ADD CONSTRAINT identity_authorization_codes_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: identity_mfa_challenges identity_mfa_challenges_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_mfa_challenges
    ADD CONSTRAINT identity_mfa_challenges_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.sessions(id) ON DELETE CASCADE;


--
-- Name: identity_mfa_challenges identity_mfa_challenges_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_mfa_challenges
    ADD CONSTRAINT identity_mfa_challenges_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: identity_mfa_credentials identity_mfa_credentials_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_mfa_credentials
    ADD CONSTRAINT identity_mfa_credentials_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: identity_oidc_clients identity_oidc_clients_provider_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_clients
    ADD CONSTRAINT identity_oidc_clients_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES public.identity_providers(id) ON DELETE CASCADE;


--
-- Name: identity_oidc_refresh_tokens identity_oidc_refresh_tokens_parent_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_refresh_tokens
    ADD CONSTRAINT identity_oidc_refresh_tokens_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES public.identity_oidc_refresh_tokens(id) ON DELETE SET NULL;


--
-- Name: identity_oidc_refresh_tokens identity_oidc_refresh_tokens_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_refresh_tokens
    ADD CONSTRAINT identity_oidc_refresh_tokens_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.identity_oidc_sessions(id) ON DELETE CASCADE;


--
-- Name: identity_oidc_sessions identity_oidc_sessions_client_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_sessions
    ADD CONSTRAINT identity_oidc_sessions_client_id_fkey FOREIGN KEY (client_id) REFERENCES public.identity_oidc_clients(client_id) ON DELETE CASCADE;


--
-- Name: identity_oidc_sessions identity_oidc_sessions_platform_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_sessions
    ADD CONSTRAINT identity_oidc_sessions_platform_session_id_fkey FOREIGN KEY (platform_session_id) REFERENCES public.sessions(id) ON DELETE SET NULL;


--
-- Name: identity_oidc_sessions identity_oidc_sessions_provider_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_sessions
    ADD CONSTRAINT identity_oidc_sessions_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES public.identity_providers(id) ON DELETE CASCADE;


--
-- Name: identity_oidc_sessions identity_oidc_sessions_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_oidc_sessions
    ADD CONSTRAINT identity_oidc_sessions_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: identity_outpost_runtime_deployments identity_outpost_runtime_deployments_outpost_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_deployments
    ADD CONSTRAINT identity_outpost_runtime_deployments_outpost_id_fkey FOREIGN KEY (outpost_id) REFERENCES public.identity_outposts(id) ON DELETE CASCADE;


--
-- Name: identity_outpost_runtime_instances identity_outpost_runtime_instances_outpost_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_instances
    ADD CONSTRAINT identity_outpost_runtime_instances_outpost_id_fkey FOREIGN KEY (outpost_id) REFERENCES public.identity_outposts(id) ON DELETE CASCADE;


--
-- Name: identity_outpost_runtime_leases identity_outpost_runtime_leases_outpost_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_leases
    ADD CONSTRAINT identity_outpost_runtime_leases_outpost_id_fkey FOREIGN KEY (outpost_id) REFERENCES public.identity_outposts(id) ON DELETE CASCADE;


--
-- Name: identity_outpost_runtime_requests identity_outpost_runtime_requests_outpost_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_requests
    ADD CONSTRAINT identity_outpost_runtime_requests_outpost_id_fkey FOREIGN KEY (outpost_id) REFERENCES public.identity_outposts(id) ON DELETE CASCADE;


--
-- Name: identity_outpost_runtime_retired_epochs identity_outpost_runtime_retired_epochs_outpost_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_retired_epochs
    ADD CONSTRAINT identity_outpost_runtime_retired_epochs_outpost_id_fkey FOREIGN KEY (outpost_id) REFERENCES public.identity_outposts(id) ON DELETE CASCADE;


--
-- Name: identity_outpost_runtime_versions identity_outpost_runtime_versions_outpost_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_outpost_runtime_versions
    ADD CONSTRAINT identity_outpost_runtime_versions_outpost_id_fkey FOREIGN KEY (outpost_id) REFERENCES public.identity_outposts(id) ON DELETE CASCADE;


--
-- Name: identity_provider_signing_keys identity_provider_signing_keys_provider_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_provider_signing_keys
    ADD CONSTRAINT identity_provider_signing_keys_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES public.identity_providers(id) ON DELETE CASCADE;


--
-- Name: identity_providers identity_providers_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_providers
    ADD CONSTRAINT identity_providers_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.identity_applications(id) ON DELETE CASCADE;


--
-- Name: identity_recovery_codes identity_recovery_codes_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_recovery_codes
    ADD CONSTRAINT identity_recovery_codes_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: identity_saml_pending_requests identity_saml_pending_requests_provider_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_saml_pending_requests
    ADD CONSTRAINT identity_saml_pending_requests_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES public.identity_providers(id) ON DELETE CASCADE;


--
-- Name: identity_saml_service_providers identity_saml_service_providers_provider_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_saml_service_providers
    ADD CONSTRAINT identity_saml_service_providers_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES public.identity_providers(id) ON DELETE CASCADE;


--
-- Name: identity_saml_signing_keys identity_saml_signing_keys_provider_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_saml_signing_keys
    ADD CONSTRAINT identity_saml_signing_keys_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES public.identity_providers(id) ON DELETE CASCADE;


--
-- Name: identity_proxy_tickets identity_proxy_tickets_provider_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_proxy_tickets
    ADD CONSTRAINT identity_proxy_tickets_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES public.identity_providers(id) ON DELETE CASCADE;


--
-- Name: identity_proxy_tickets identity_proxy_tickets_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.identity_proxy_tickets
    ADD CONSTRAINT identity_proxy_tickets_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: manifest_bindings manifest_bindings_application_environment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_bindings
    ADD CONSTRAINT manifest_bindings_application_environment_id_fkey FOREIGN KEY (application_environment_id) REFERENCES public.application_environments(id) ON DELETE RESTRICT;


--
-- Name: manifest_bindings manifest_bindings_cluster_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_bindings
    ADD CONSTRAINT manifest_bindings_cluster_id_fkey FOREIGN KEY (cluster_id) REFERENCES public.clusters(id) ON DELETE RESTRICT;


--
-- Name: manifest_bindings manifest_bindings_package_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_bindings
    ADD CONSTRAINT manifest_bindings_package_id_fkey FOREIGN KEY (package_id) REFERENCES public.manifest_packages(id) ON DELETE CASCADE;


--
-- Name: manifest_delivery_intents manifest_delivery_intents_binding_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_delivery_intents
    ADD CONSTRAINT manifest_delivery_intents_binding_id_fkey FOREIGN KEY (binding_id) REFERENCES public.manifest_bindings(id) ON DELETE SET NULL;


--
-- Name: manifest_delivery_intents manifest_delivery_intents_package_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_delivery_intents
    ADD CONSTRAINT manifest_delivery_intents_package_id_fkey FOREIGN KEY (package_id) REFERENCES public.manifest_packages(id) ON DELETE CASCADE;


--
-- Name: manifest_deployment_conditions manifest_deployment_conditions_deployment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_deployment_conditions
    ADD CONSTRAINT manifest_deployment_conditions_deployment_id_fkey FOREIGN KEY (deployment_id) REFERENCES public.manifest_deployments(id) ON DELETE CASCADE;


--
-- Name: manifest_deployment_status manifest_deployment_status_deployment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_deployment_status
    ADD CONSTRAINT manifest_deployment_status_deployment_id_fkey FOREIGN KEY (deployment_id) REFERENCES public.manifest_deployments(id) ON DELETE CASCADE;


--
-- Name: manifest_deployment_status manifest_deployment_status_last_execution_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_deployment_status
    ADD CONSTRAINT manifest_deployment_status_last_execution_task_id_fkey FOREIGN KEY (last_execution_task_id) REFERENCES public.execution_tasks(id) ON DELETE SET NULL;


--
-- Name: manifest_deployments manifest_deployments_binding_package_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_deployments
    ADD CONSTRAINT manifest_deployments_binding_package_fk FOREIGN KEY (binding_id, package_id) REFERENCES public.manifest_bindings(id, package_id) ON DELETE RESTRICT;


--
-- Name: manifest_deployments manifest_deployments_package_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_deployments
    ADD CONSTRAINT manifest_deployments_package_id_fkey FOREIGN KEY (package_id) REFERENCES public.manifest_packages(id) ON DELETE CASCADE;


--
-- Name: manifest_operation_runs manifest_operation_runs_binding_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_operation_runs
    ADD CONSTRAINT manifest_operation_runs_binding_id_fkey FOREIGN KEY (binding_id) REFERENCES public.manifest_bindings(id) ON DELETE CASCADE;


--
-- Name: manifest_operation_runs manifest_operation_runs_deployment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_operation_runs
    ADD CONSTRAINT manifest_operation_runs_deployment_id_fkey FOREIGN KEY (deployment_id) REFERENCES public.manifest_deployments(id) ON DELETE CASCADE;


--
-- Name: manifest_operation_runs manifest_operation_runs_execution_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_operation_runs
    ADD CONSTRAINT manifest_operation_runs_execution_task_id_fkey FOREIGN KEY (execution_task_id) REFERENCES public.execution_tasks(id) ON DELETE CASCADE;


--
-- Name: manifest_operation_runs manifest_operation_runs_package_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_operation_runs
    ADD CONSTRAINT manifest_operation_runs_package_id_fkey FOREIGN KEY (package_id) REFERENCES public.manifest_packages(id) ON DELETE CASCADE;


--
-- Name: manifest_packages manifest_packages_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_packages
    ADD CONSTRAINT manifest_packages_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE RESTRICT;


--
-- Name: manifest_packages manifest_packages_service_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_packages
    ADD CONSTRAINT manifest_packages_service_id_fkey FOREIGN KEY (service_id) REFERENCES public.application_services(id) ON DELETE SET NULL;


--
-- Name: manifest_resource_inventory manifest_resource_inventory_deployment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_resource_inventory
    ADD CONSTRAINT manifest_resource_inventory_deployment_id_fkey FOREIGN KEY (deployment_id) REFERENCES public.manifest_deployments(id) ON DELETE CASCADE;


--
-- Name: manifest_revisions manifest_revisions_package_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_revisions
    ADD CONSTRAINT manifest_revisions_package_id_fkey FOREIGN KEY (package_id) REFERENCES public.manifest_packages(id) ON DELETE CASCADE;


--
-- Name: manifest_source_status manifest_source_status_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_source_status
    ADD CONSTRAINT manifest_source_status_source_id_fkey FOREIGN KEY (source_id) REFERENCES public.manifest_sources(id) ON DELETE CASCADE;


--
-- Name: manifest_sources manifest_sources_package_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sources
    ADD CONSTRAINT manifest_sources_package_id_fkey FOREIGN KEY (package_id) REFERENCES public.manifest_packages(id) ON DELETE CASCADE;


--
-- Name: manifest_sources manifest_sources_repository_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sources
    ADD CONSTRAINT manifest_sources_repository_id_fkey FOREIGN KEY (repository_id) REFERENCES public.repositories(id) ON DELETE RESTRICT;


--
-- Name: manifest_sync_runs manifest_sync_runs_execution_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sync_runs
    ADD CONSTRAINT manifest_sync_runs_execution_task_id_fkey FOREIGN KEY (execution_task_id) REFERENCES public.execution_tasks(id) ON DELETE CASCADE;


--
-- Name: manifest_sync_runs manifest_sync_runs_package_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sync_runs
    ADD CONSTRAINT manifest_sync_runs_package_id_fkey FOREIGN KEY (package_id) REFERENCES public.manifest_packages(id) ON DELETE CASCADE;


--
-- Name: manifest_sync_runs manifest_sync_runs_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.manifest_sync_runs
    ADD CONSTRAINT manifest_sync_runs_source_id_fkey FOREIGN KEY (source_id) REFERENCES public.manifest_sources(id) ON DELETE CASCADE;


--
-- Name: mcp_tool_grants mcp_tool_grants_ai_client_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.mcp_tool_grants
    ADD CONSTRAINT mcp_tool_grants_ai_client_id_fkey FOREIGN KEY (ai_client_id) REFERENCES public.ai_clients(id) ON DELETE CASCADE;


--
-- Name: menu_role_bindings menu_role_bindings_menu_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.menu_role_bindings
    ADD CONSTRAINT menu_role_bindings_menu_id_fkey FOREIGN KEY (menu_id) REFERENCES public.menus(id) ON DELETE CASCADE;


--
-- Name: menu_role_bindings menu_role_bindings_role_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.menu_role_bindings
    ADD CONSTRAINT menu_role_bindings_role_id_fkey FOREIGN KEY (role_id) REFERENCES public.roles(id) ON DELETE CASCADE;


--
-- Name: menus menus_parent_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.menus
    ADD CONSTRAINT menus_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES public.menus(id) ON DELETE CASCADE;


--
-- Name: network_access_devices network_access_devices_owner_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_devices
    ADD CONSTRAINT network_access_devices_owner_user_id_fkey FOREIGN KEY (owner_user_id) REFERENCES public.users(id) ON DELETE RESTRICT;


--
-- Name: network_access_devices network_access_devices_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_devices
    ADD CONSTRAINT network_access_devices_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE RESTRICT;


--
-- Name: network_access_gateways network_access_gateways_hub_gateway_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_gateways
    ADD CONSTRAINT network_access_gateways_hub_gateway_id_fkey FOREIGN KEY (hub_gateway_id) REFERENCES public.network_access_gateways(id) ON DELETE RESTRICT;


--
-- Name: network_access_gateways network_access_gateways_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_gateways
    ADD CONSTRAINT network_access_gateways_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE RESTRICT;


--
-- Name: network_access_grants network_access_grants_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_grants
    ADD CONSTRAINT network_access_grants_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.network_access_devices(id) ON DELETE RESTRICT;


--
-- Name: network_access_grants network_access_grants_network_space_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_grants
    ADD CONSTRAINT network_access_grants_network_space_id_fkey FOREIGN KEY (network_space_id) REFERENCES public.network_access_spaces(id) ON DELETE RESTRICT;


--
-- Name: network_access_grants network_access_grants_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_grants
    ADD CONSTRAINT network_access_grants_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.network_runtime_sessions(id) ON DELETE RESTRICT;


--
-- Name: network_access_grants network_access_grants_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_grants
    ADD CONSTRAINT network_access_grants_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE RESTRICT;


--
-- Name: network_access_nas_bindings network_access_nas_bindings_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_nas_bindings
    ADD CONSTRAINT network_access_nas_bindings_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE RESTRICT;


--
-- Name: network_access_networks network_access_networks_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_networks
    ADD CONSTRAINT network_access_networks_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE CASCADE;


--
-- Name: network_access_resources network_access_resources_space_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_resources
    ADD CONSTRAINT network_access_resources_space_id_fkey FOREIGN KEY (space_id) REFERENCES public.network_access_spaces(id) ON DELETE RESTRICT;


--
-- Name: network_access_site_profile_bindings network_access_site_profile_bindings_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_site_profile_bindings
    ADD CONSTRAINT network_access_site_profile_bindings_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE RESTRICT;


--
-- Name: network_access_spaces network_access_spaces_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_access_spaces
    ADD CONSTRAINT network_access_spaces_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE RESTRICT;


--
-- Name: network_endpoint_credential_generations network_endpoint_credential_generations_credential_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_credential_generations
    ADD CONSTRAINT network_endpoint_credential_generations_credential_id_fkey FOREIGN KEY (credential_id) REFERENCES public.network_runtime_credentials(id);


--
-- Name: network_endpoint_credential_generations network_endpoint_credential_generations_enrollment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_credential_generations
    ADD CONSTRAINT network_endpoint_credential_generations_enrollment_id_fkey FOREIGN KEY (enrollment_id) REFERENCES public.network_runtime_enrollments(id);


--
-- Name: network_endpoint_credential_generations network_endpoint_credential_generations_runtime_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_credential_generations
    ADD CONSTRAINT network_endpoint_credential_generations_runtime_id_fkey FOREIGN KEY (runtime_id) REFERENCES public.network_endpoint_onboarding_requests(runtime_id);


--
-- Name: network_endpoint_onboarding_requests network_endpoint_onboarding_requests_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_onboarding_requests
    ADD CONSTRAINT network_endpoint_onboarding_requests_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.network_access_devices(id);


--
-- Name: network_endpoint_onboarding_requests network_endpoint_onboarding_requests_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_endpoint_onboarding_requests
    ADD CONSTRAINT network_endpoint_onboarding_requests_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id);


--
-- Name: network_management_proofs network_management_proofs_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_management_proofs
    ADD CONSTRAINT network_management_proofs_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.network_access_devices(id) ON DELETE CASCADE;


--
-- Name: network_management_proofs network_management_proofs_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_management_proofs
    ADD CONSTRAINT network_management_proofs_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE CASCADE;


--
-- Name: network_mihomo_profiles network_mihomo_profiles_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_mihomo_profiles
    ADD CONSTRAINT network_mihomo_profiles_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.network_access_devices(id) ON DELETE CASCADE;


--
-- Name: network_nas_session_commands network_nas_session_commands_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_nas_session_commands
    ADD CONSTRAINT network_nas_session_commands_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.network_runtime_sessions(id) ON DELETE RESTRICT;


--
-- Name: network_password_receipts network_password_receipts_subject_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_password_receipts
    ADD CONSTRAINT network_password_receipts_subject_id_fkey FOREIGN KEY (subject_id) REFERENCES public.users(id);


--
-- Name: network_password_stations network_password_stations_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_password_stations
    ADD CONSTRAINT network_password_stations_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.network_access_devices(id) ON DELETE CASCADE;


--
-- Name: network_password_stations network_password_stations_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_password_stations
    ADD CONSTRAINT network_password_stations_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id);


--
-- Name: network_password_stations network_password_stations_subject_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_password_stations
    ADD CONSTRAINT network_password_stations_subject_id_fkey FOREIGN KEY (subject_id) REFERENCES public.users(id);


--
-- Name: network_proxy_bundles network_proxy_bundles_instance_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_bundles
    ADD CONSTRAINT network_proxy_bundles_instance_id_fkey FOREIGN KEY (instance_id) REFERENCES public.network_proxy_instances(id);


--
-- Name: network_proxy_close_commands network_proxy_close_commands_instance_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_close_commands
    ADD CONSTRAINT network_proxy_close_commands_instance_id_fkey FOREIGN KEY (instance_id) REFERENCES public.network_proxy_instances(id) ON DELETE CASCADE;


--
-- Name: network_proxy_configuration_history network_proxy_configuration_history_instance_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_configuration_history
    ADD CONSTRAINT network_proxy_configuration_history_instance_id_fkey FOREIGN KEY (instance_id) REFERENCES public.network_proxy_instances(id) ON DELETE CASCADE;


--
-- Name: network_proxy_connections network_proxy_connections_instance_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_connections
    ADD CONSTRAINT network_proxy_connections_instance_id_fkey FOREIGN KEY (instance_id) REFERENCES public.network_proxy_instances(id) ON DELETE CASCADE;


--
-- Name: network_proxy_deployment_instances network_proxy_deployment_instances_proxy_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployment_instances
    ADD CONSTRAINT network_proxy_deployment_instances_proxy_id_fkey FOREIGN KEY (proxy_id) REFERENCES public.network_proxy_deployments(proxy_id);


--
-- Name: network_proxy_deployment_members network_proxy_deployment_members_proxy_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployment_members
    ADD CONSTRAINT network_proxy_deployment_members_proxy_id_fkey FOREIGN KEY (proxy_id) REFERENCES public.network_proxy_deployments(proxy_id);


--
-- Name: network_proxy_deployment_members network_proxy_deployment_members_runtime_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployment_members
    ADD CONSTRAINT network_proxy_deployment_members_runtime_id_fkey FOREIGN KEY (runtime_id) REFERENCES public.network_proxy_instances(id) ON DELETE RESTRICT;


--
-- Name: network_proxy_deployment_requests network_proxy_deployment_requests_proxy_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployment_requests
    ADD CONSTRAINT network_proxy_deployment_requests_proxy_id_fkey FOREIGN KEY (proxy_id) REFERENCES public.network_proxy_deployments(proxy_id);


--
-- Name: network_proxy_deployments network_proxy_deployments_proxy_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_deployments
    ADD CONSTRAINT network_proxy_deployments_proxy_id_fkey FOREIGN KEY (proxy_id) REFERENCES public.network_proxy_instances(id) ON DELETE RESTRICT;


--
-- Name: network_proxy_employee_credentials network_proxy_employee_credentials_instance_id_bundle_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_employee_credentials
    ADD CONSTRAINT network_proxy_employee_credentials_instance_id_bundle_id_fkey FOREIGN KEY (instance_id, bundle_id) REFERENCES public.network_proxy_bundles(instance_id, bundle_id);


--
-- Name: network_proxy_node_invalidations network_proxy_node_invalidations_instance_id_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_node_invalidations
    ADD CONSTRAINT network_proxy_node_invalidations_instance_id_source_id_fkey FOREIGN KEY (instance_id, source_id) REFERENCES public.network_proxy_sources(instance_id, source_id);


--
-- Name: network_proxy_rule_sets network_proxy_rule_sets_instance_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_rule_sets
    ADD CONSTRAINT network_proxy_rule_sets_instance_id_fkey FOREIGN KEY (instance_id) REFERENCES public.network_proxy_instances(id);


--
-- Name: network_proxy_runtime_commands network_proxy_runtime_commands_instance_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_runtime_commands
    ADD CONSTRAINT network_proxy_runtime_commands_instance_id_fkey FOREIGN KEY (instance_id) REFERENCES public.network_proxy_instances(id);


--
-- Name: network_proxy_samples network_proxy_samples_instance_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_samples
    ADD CONSTRAINT network_proxy_samples_instance_id_fkey FOREIGN KEY (instance_id) REFERENCES public.network_proxy_instances(id) ON DELETE CASCADE;


--
-- Name: network_proxy_sources network_proxy_sources_instance_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_proxy_sources
    ADD CONSTRAINT network_proxy_sources_instance_id_fkey FOREIGN KEY (instance_id) REFERENCES public.network_proxy_instances(id);


--
-- Name: network_radius_members network_radius_members_pool_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_members
    ADD CONSTRAINT network_radius_members_pool_id_fkey FOREIGN KEY (pool_id) REFERENCES public.network_radius_pools(pool_id);


--
-- Name: network_radius_pools network_radius_pools_nas_binding_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_pools
    ADD CONSTRAINT network_radius_pools_nas_binding_id_fkey FOREIGN KEY (nas_binding_id) REFERENCES public.network_access_nas_bindings(id);


--
-- Name: network_radius_pools network_radius_pools_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_pools
    ADD CONSTRAINT network_radius_pools_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id);


--
-- Name: network_radius_retired_epochs network_radius_retired_epochs_runtime_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_radius_retired_epochs
    ADD CONSTRAINT network_radius_retired_epochs_runtime_id_fkey FOREIGN KEY (runtime_id) REFERENCES public.network_radius_members(runtime_id);


--
-- Name: network_runtime_credentials network_runtime_credentials_enrollment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_credentials
    ADD CONSTRAINT network_runtime_credentials_enrollment_id_fkey FOREIGN KEY (enrollment_id) REFERENCES public.network_runtime_enrollments(id);


--
-- Name: network_runtime_leases network_runtime_leases_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_leases
    ADD CONSTRAINT network_runtime_leases_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.network_runtime_sessions(id);


--
-- Name: network_runtime_sessions network_runtime_sessions_gateway_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_sessions
    ADD CONSTRAINT network_runtime_sessions_gateway_id_fkey FOREIGN KEY (gateway_id) REFERENCES public.network_access_gateways(id) ON DELETE RESTRICT;


--
-- Name: network_runtime_sessions network_runtime_sessions_vpn_profile_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_runtime_sessions
    ADD CONSTRAINT network_runtime_sessions_vpn_profile_id_fkey FOREIGN KEY (vpn_profile_id) REFERENCES public.network_vpn_documents(id) ON DELETE RESTRICT;


--
-- Name: network_security_hold_targets network_security_hold_targets_hold_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_security_hold_targets
    ADD CONSTRAINT network_security_hold_targets_hold_id_fkey FOREIGN KEY (hold_id) REFERENCES public.network_security_holds(id);


--
-- Name: network_security_holds network_security_holds_destination_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_security_holds
    ADD CONSTRAINT network_security_holds_destination_id_fkey FOREIGN KEY (destination_id) REFERENCES public.content_transfer_destinations(id);


--
-- Name: network_security_holds network_security_holds_source_event_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_security_holds
    ADD CONSTRAINT network_security_holds_source_event_id_fkey FOREIGN KEY (source_event_id) REFERENCES public.docker_volume_dlp_events(id);


--
-- Name: network_security_holds network_security_holds_source_transfer_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_security_holds
    ADD CONSTRAINT network_security_holds_source_transfer_id_fkey FOREIGN KEY (source_transfer_id) REFERENCES public.content_transfer_records(id);


--
-- Name: network_site_dns_mappings network_site_dns_mappings_credential_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_site_dns_mappings
    ADD CONSTRAINT network_site_dns_mappings_credential_id_fkey FOREIGN KEY (credential_id) REFERENCES public.network_runtime_credentials(id) ON DELETE CASCADE;


--
-- Name: network_site_dns_mappings network_site_dns_mappings_resource_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_site_dns_mappings
    ADD CONSTRAINT network_site_dns_mappings_resource_id_fkey FOREIGN KEY (resource_id) REFERENCES public.network_access_resources(id) ON DELETE CASCADE;


--
-- Name: network_site_dns_mappings network_site_dns_mappings_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_site_dns_mappings
    ADD CONSTRAINT network_site_dns_mappings_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE CASCADE;


--
-- Name: network_vpn_connection_intents network_vpn_connection_intents_credential_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_intents
    ADD CONSTRAINT network_vpn_connection_intents_credential_id_fkey FOREIGN KEY (credential_id) REFERENCES public.network_runtime_credentials(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_connection_intents network_vpn_connection_intents_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_intents
    ADD CONSTRAINT network_vpn_connection_intents_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.network_access_devices(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_connection_intents network_vpn_connection_intents_profile_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_intents
    ADD CONSTRAINT network_vpn_connection_intents_profile_id_fkey FOREIGN KEY (profile_id) REFERENCES public.network_vpn_documents(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_connection_intents network_vpn_connection_intents_requested_gateway_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_intents
    ADD CONSTRAINT network_vpn_connection_intents_requested_gateway_id_fkey FOREIGN KEY (requested_gateway_id) REFERENCES public.network_access_gateways(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_connection_intents network_vpn_connection_intents_selection_policy_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_intents
    ADD CONSTRAINT network_vpn_connection_intents_selection_policy_id_fkey FOREIGN KEY (selection_policy_id) REFERENCES public.network_vpn_documents(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_connection_intents network_vpn_connection_intents_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_intents
    ADD CONSTRAINT network_vpn_connection_intents_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.network_runtime_sessions(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_connection_requests network_vpn_connection_requests_gateway_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_requests
    ADD CONSTRAINT network_vpn_connection_requests_gateway_id_fkey FOREIGN KEY (gateway_id) REFERENCES public.network_access_gateways(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_connection_requests network_vpn_connection_requests_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_connection_requests
    ADD CONSTRAINT network_vpn_connection_requests_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.network_runtime_sessions(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_decisions network_vpn_decisions_gateway_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_decisions
    ADD CONSTRAINT network_vpn_decisions_gateway_id_fkey FOREIGN KEY (gateway_id) REFERENCES public.network_access_gateways(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_decisions network_vpn_decisions_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_decisions
    ADD CONSTRAINT network_vpn_decisions_id_fkey FOREIGN KEY (id) REFERENCES public.network_vpn_connection_intents(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_decisions network_vpn_decisions_network_space_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_decisions
    ADD CONSTRAINT network_vpn_decisions_network_space_id_fkey FOREIGN KEY (network_space_id) REFERENCES public.network_access_spaces(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_decisions network_vpn_decisions_profile_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_decisions
    ADD CONSTRAINT network_vpn_decisions_profile_id_fkey FOREIGN KEY (profile_id) REFERENCES public.network_vpn_documents(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_decisions network_vpn_decisions_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_decisions
    ADD CONSTRAINT network_vpn_decisions_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.network_runtime_sessions(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_decisions network_vpn_decisions_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_decisions
    ADD CONSTRAINT network_vpn_decisions_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE RESTRICT;


--
-- Name: network_vpn_document_revisions network_vpn_document_revisions_document_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_vpn_document_revisions
    ADD CONSTRAINT network_vpn_document_revisions_document_id_fkey FOREIGN KEY (document_id) REFERENCES public.network_vpn_documents(id) ON DELETE RESTRICT;


--
-- Name: network_wireguard_peers network_wireguard_peers_gateway_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_wireguard_peers
    ADD CONSTRAINT network_wireguard_peers_gateway_id_fkey FOREIGN KEY (gateway_id) REFERENCES public.network_access_gateways(id) ON DELETE RESTRICT;


--
-- Name: network_wireguard_peers network_wireguard_peers_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_wireguard_peers
    ADD CONSTRAINT network_wireguard_peers_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.network_runtime_sessions(id) ON DELETE RESTRICT;


--
-- Name: network_workload_bindings network_workload_bindings_device_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_workload_bindings
    ADD CONSTRAINT network_workload_bindings_device_id_fkey FOREIGN KEY (device_id) REFERENCES public.network_access_devices(id) ON DELETE RESTRICT;


--
-- Name: network_workload_bindings network_workload_bindings_network_space_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_workload_bindings
    ADD CONSTRAINT network_workload_bindings_network_space_id_fkey FOREIGN KEY (network_space_id) REFERENCES public.network_access_spaces(id) ON DELETE RESTRICT;


--
-- Name: network_workload_bindings network_workload_bindings_service_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_workload_bindings
    ADD CONSTRAINT network_workload_bindings_service_account_id_fkey FOREIGN KEY (service_account_id) REFERENCES public.service_accounts(id) ON DELETE RESTRICT;


--
-- Name: network_workload_bindings network_workload_bindings_site_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.network_workload_bindings
    ADD CONSTRAINT network_workload_bindings_site_id_fkey FOREIGN KEY (site_id) REFERENCES public.network_access_sites(id) ON DELETE RESTRICT;


--
-- Name: oncall_rotations oncall_rotations_schedule_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.oncall_rotations
    ADD CONSTRAINT oncall_rotations_schedule_id_fkey FOREIGN KEY (schedule_id) REFERENCES public.oncall_schedules(id) ON DELETE CASCADE;


--
-- Name: personal_access_tokens personal_access_tokens_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.personal_access_tokens
    ADD CONSTRAINT personal_access_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: personal_announcements personal_announcements_recipient_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.personal_announcements
    ADD CONSTRAINT personal_announcements_recipient_user_id_fkey FOREIGN KEY (recipient_user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: platform_resource_creation_documents platform_resource_creation_documents_batch_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.platform_resource_creation_documents
    ADD CONSTRAINT platform_resource_creation_documents_batch_id_fkey FOREIGN KEY (batch_id) REFERENCES public.platform_resource_creation_batches(id) ON DELETE CASCADE;


--
-- Name: plugin_previous_releases plugin_previous_releases_plugin_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.plugin_previous_releases
    ADD CONSTRAINT plugin_previous_releases_plugin_id_fkey FOREIGN KEY (plugin_id) REFERENCES public.installed_plugins(id) ON DELETE CASCADE;


--
-- Name: projects projects_team_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_team_id_fkey FOREIGN KEY (team_id) REFERENCES public.teams(id);


--
-- Name: release_bundles release_bundles_application_environment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.release_bundles
    ADD CONSTRAINT release_bundles_application_environment_id_fkey FOREIGN KEY (application_environment_id) REFERENCES public.application_environments(id) ON DELETE SET NULL;


--
-- Name: release_bundles release_bundles_application_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.release_bundles
    ADD CONSTRAINT release_bundles_application_id_fkey FOREIGN KEY (application_id) REFERENCES public.applications(id) ON DELETE CASCADE;


--
-- Name: release_targets release_targets_application_environment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.release_targets
    ADD CONSTRAINT release_targets_application_environment_id_fkey FOREIGN KEY (application_environment_id) REFERENCES public.application_environments(id) ON DELETE CASCADE;


--
-- Name: release_targets release_targets_cluster_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.release_targets
    ADD CONSTRAINT release_targets_cluster_id_fkey FOREIGN KEY (cluster_id) REFERENCES public.clusters(id);


--
-- Name: runtime_config_applications runtime_config_applications_revision_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.runtime_config_applications
    ADD CONSTRAINT runtime_config_applications_revision_id_fkey FOREIGN KEY (revision_id) REFERENCES public.runtime_config_revisions(id) ON DELETE CASCADE;


--
-- Name: secret_versions secret_versions_secret_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.secret_versions
    ADD CONSTRAINT secret_versions_secret_id_fkey FOREIGN KEY (secret_id) REFERENCES public.secrets(id) ON DELETE CASCADE;


--
-- Name: service_account_tokens service_account_tokens_service_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_account_tokens
    ADD CONSTRAINT service_account_tokens_service_account_id_fkey FOREIGN KEY (service_account_id) REFERENCES public.service_accounts(id) ON DELETE CASCADE;


--
-- Name: service_accounts service_accounts_owner_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.service_accounts
    ADD CONSTRAINT service_accounts_owner_user_id_fkey FOREIGN KEY (owner_user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: sessions sessions_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.sessions
    ADD CONSTRAINT sessions_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: software_packages software_packages_storage_integration_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.software_packages
    ADD CONSTRAINT software_packages_storage_integration_id_fkey FOREIGN KEY (storage_integration_id) REFERENCES public.system_integrations(id) ON DELETE RESTRICT;


--
-- Name: system_integration_credentials system_integration_credentials_integration_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.system_integration_credentials
    ADD CONSTRAINT system_integration_credentials_integration_id_fkey FOREIGN KEY (integration_id) REFERENCES public.system_integrations(id) ON DELETE CASCADE;


--
-- Name: teams teams_parent_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.teams
    ADD CONSTRAINT teams_parent_id_fkey FOREIGN KEY (parent_id) REFERENCES public.teams(id) ON DELETE SET NULL;


--
-- Name: template_update_candidates template_update_candidates_preview_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.template_update_candidates
    ADD CONSTRAINT template_update_candidates_preview_id_fkey FOREIGN KEY (preview_id) REFERENCES public.template_update_previews(id) ON DELETE CASCADE;


--
-- Name: user_identities user_identities_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_identities
    ADD CONSTRAINT user_identities_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_password_credentials user_password_credentials_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_password_credentials
    ADD CONSTRAINT user_password_credentials_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_project_bindings user_project_bindings_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_project_bindings
    ADD CONSTRAINT user_project_bindings_project_id_fkey FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE;


--
-- Name: user_project_bindings user_project_bindings_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_project_bindings
    ADD CONSTRAINT user_project_bindings_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_role_bindings user_role_bindings_role_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_role_bindings
    ADD CONSTRAINT user_role_bindings_role_id_fkey FOREIGN KEY (role_id) REFERENCES public.roles(id) ON DELETE CASCADE;


--
-- Name: user_role_bindings user_role_bindings_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_role_bindings
    ADD CONSTRAINT user_role_bindings_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: user_team_bindings user_team_bindings_team_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_team_bindings
    ADD CONSTRAINT user_team_bindings_team_id_fkey FOREIGN KEY (team_id) REFERENCES public.teams(id) ON DELETE CASCADE;


--
-- Name: user_team_bindings user_team_bindings_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.user_team_bindings
    ADD CONSTRAINT user_team_bindings_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE;


--
-- Name: virtualization_capacity_reservations virtualization_capacity_reservations_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_capacity_reservations
    ADD CONSTRAINT virtualization_capacity_reservations_task_id_fkey FOREIGN KEY (task_id) REFERENCES public.virtualization_tasks(id) ON DELETE RESTRICT;


--
-- Name: virtualization_capacity_sources virtualization_capacity_sources_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_capacity_sources
    ADD CONSTRAINT virtualization_capacity_sources_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.virtualization_connections(id) ON DELETE CASCADE;


--
-- Name: virtualization_capacity_sources virtualization_capacity_sources_source_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_capacity_sources
    ADD CONSTRAINT virtualization_capacity_sources_source_id_fkey FOREIGN KEY (source_id) REFERENCES public.virtualization_capacity_policies(source_id) ON DELETE RESTRICT;


--
-- Name: virtualization_flavors virtualization_flavors_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_flavors
    ADD CONSTRAINT virtualization_flavors_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.virtualization_connections(id) ON DELETE CASCADE;


--
-- Name: virtualization_images virtualization_images_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_images
    ADD CONSTRAINT virtualization_images_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.virtualization_connections(id) ON DELETE CASCADE;


--
-- Name: virtualization_task_logs virtualization_task_logs_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_task_logs
    ADD CONSTRAINT virtualization_task_logs_task_id_fkey FOREIGN KEY (task_id) REFERENCES public.virtualization_tasks(id) ON DELETE CASCADE;


--
-- Name: virtualization_tasks virtualization_tasks_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_tasks
    ADD CONSTRAINT virtualization_tasks_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.virtualization_connections(id) ON DELETE SET NULL;


--
-- Name: virtualization_tasks virtualization_tasks_vm_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_tasks
    ADD CONSTRAINT virtualization_tasks_vm_id_fkey FOREIGN KEY (vm_id) REFERENCES public.virtualization_vms(id) ON DELETE SET NULL;


--
-- Name: virtualization_vm_access_bindings virtualization_vm_access_bindings_vm_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_vm_access_bindings
    ADD CONSTRAINT virtualization_vm_access_bindings_vm_id_fkey FOREIGN KEY (vm_id) REFERENCES public.virtualization_vms(id) ON DELETE CASCADE;


--
-- Name: virtualization_vms virtualization_vms_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_vms
    ADD CONSTRAINT virtualization_vms_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.virtualization_connections(id) ON DELETE CASCADE;


--
-- Name: virtualization_worker_pools virtualization_worker_pools_cluster_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_worker_pools
    ADD CONSTRAINT virtualization_worker_pools_cluster_id_fkey FOREIGN KEY (cluster_id) REFERENCES public.clusters(id);


--
-- Name: virtualization_worker_pools virtualization_worker_pools_connection_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.virtualization_worker_pools
    ADD CONSTRAINT virtualization_worker_pools_connection_id_fkey FOREIGN KEY (connection_id) REFERENCES public.virtualization_connections(id);


--
-- Name: workflow_approvals workflow_approvals_workflow_run_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.workflow_approvals
    ADD CONSTRAINT workflow_approvals_workflow_run_id_fkey FOREIGN KEY (workflow_run_id) REFERENCES public.workflow_runs(id) ON DELETE CASCADE;


--
-- PostgreSQL database dump complete
--

-- Built-in portal application and singleton configuration rows.

INSERT INTO public.identity_applications AS ia (
    id, slug, name, description, icon_url, category, tags, launch_url, provider_id,
    provider_type, portal_visible, featured, sort_order, status, metadata,
    created_by, updated_by, created_at, updated_at
)
VALUES (
    'soha-console',
    'soha-console',
    'Soha Console',
    'Open the existing Soha operations console.',
    '',
    'Platform',
    '["platform", "console"]'::jsonb,
    '/',
    NULL,
    'link',
    TRUE,
    TRUE,
    0,
    'enabled',
    '{"builtIn": true}'::jsonb,
    'system',
    'system',
    now(),
    now()
)
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category,
    tags = EXCLUDED.tags,
    launch_url = EXCLUDED.launch_url,
    provider_type = EXCLUDED.provider_type,
    portal_visible = EXCLUDED.portal_visible,
    featured = EXCLUDED.featured,
    sort_order = EXCLUDED.sort_order,
    status = EXCLUDED.status,
    metadata = ia.metadata || EXCLUDED.metadata,
    updated_by = 'system',
    updated_at = now();

INSERT INTO public.runtime_config_state (id, version, overrides, updated_by)
VALUES ('default', 0, '{}'::jsonb, 'system')
ON CONFLICT (id) DO NOTHING;

INSERT INTO public.control_plane_backup_settings (tenant_id)
VALUES ('default')
ON CONFLICT (tenant_id) DO NOTHING;

INSERT INTO public.network_endpoint_onboarding_policy (mode, max_devices_per_user, auto_approve_team_ids)
VALUES ('automatic', 5, '[]'::jsonb)
ON CONFLICT (singleton) DO NOTHING;

COMMIT;
