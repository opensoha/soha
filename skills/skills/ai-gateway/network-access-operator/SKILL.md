---
id: network-access-operator
name: Network Access Operator
version: 0.1.0
category: security
description: Read-only inspection and planning for VPN, proxy instances, access grants, enrollments, sessions, telemetry, policy previews, and CoA plans via Soha Gateway and `soha network-access`.
capabilityRefs:
  - network_access.vpn.dashboard.read
  - network_access.vpn.profiles.list
  - network_access.vpn.selection_policies.list
  - network_access.endpoint_onboarding.requests.list
  - network_access.endpoint_response.events.list
  - network_access.proxy_instances.list
  - network_access.proxy_connections.list
  - network_access.access_grants.list
  - network_access.enrollments.list
  - network_access.mihomo_profiles.list
  - network_access.sessions.list
  - network_access.telemetry.summary
  - network_access.conflicts.analyze
  - network_access.policy.preview
  - network_access.session.coa.plan
permissionKeys:
  - ai.gateway.invoke
  - network_access.vpn_dashboard.view
  - network_access.vpn_profiles.view
  - network_access.vpn_selection_policies.view
  - network_access.enrollments.view
  - network_access.endpoint_response_events.view
  - network_access.proxy_instances.view
  - network_access.proxy_connections.view
  - network_access.access_grants.view
  - network_access.mihomo_profiles.view
  - network_access.sites.view
  - network_access.sites.update
  - network_access.telemetry.view
  - network_access.policy.view
requiredScopes:
  - aiClient
  - skill
  - grant
  - enrollment
  - device
  - session
  - producer
  - policy
  - subject
---

# Network Access Operator

Use this skill for read-only inspection and non-mutating previews across VPN gateways, proxy instances (`mihomo` or `external` engines only), endpoint onboarding/response, access grants, sessions, telemetry, policy conflicts, and RADIUS CoA plans. Hand off mutations to `network-access-admin`.

## Operating Contract

- Stay strictly read/analyze; never mutate grants, enrollments, gateways, or sessions from this skill.
- Only `mihomo` and `external` proxy engines are supported; never claim `sing-box` or `v2ray` built-in engines exist.
- For CLI-only infrastructure reads, use `soha network-access <sites|gateways|radius-pools|vpn|onboarding|response|proxy-instances> ...`.

## Workflow

1. Confirm target site, gateway, subject, device, session, or proxy instance scope.
2. Inspect VPN/proxy health (`vpn.dashboard.read`, `vpn.profiles.list`, `vpn.selection_policies.list`, `proxy_instances.list`, `proxy_connections.list`, `mihomo_profiles.list`).
3. Inspect identity/session posture (`access_grants.list`, `enrollments.list`, `endpoint_onboarding.requests.list`, `endpoint_response.events.list`, `sessions.list`, `telemetry.summary`).
4. Run non-mutating analysis (`policy.preview`, `conflicts.analyze`, `session.coa.plan`) before handing off writes to `network-access-admin`.

## Examples

### Input Example

Check VPN status, active sessions, policy conflicts, and live connections on proxy instance `proxy-east-1`.

### Expected Tool Calls

- `network_access.vpn.dashboard.read`
- `network_access.sessions.list` and `network_access.conflicts.analyze`
- `network_access.proxy_connections.list` with `instanceId=proxy-east-1`

## Permission Boundaries

- Enforces each tool's active `network_access.*` permission plus `ai.gateway.invoke`.
- Never connects directly to gateway hosts, RADIUS/NAS servers, or proxy daemon sockets.

## Forbidden Actions

- Do not export or echo enrollment tokens, access-grant credentials, private keys, client certificates, passwords, or RADIUS shared secrets.
- Do not execute CoA disconnects, revoke grants/enrollments, modify gateways, or close proxy connections from this skill.

## Guardrails

- Redact any access token, password, private key, credential, or secret found in payloads or errors.
- Report permission denials and missing scopes as explicit evidence gaps.
- Preserve site, gateway, policy, device, session, and proxy instance IDs in every handoff.
