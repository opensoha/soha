---
id: network-access-operator
name: Network Access Operator
version: 0.1.0
category: security
description: Inspect VPN dashboards, VPN profiles and selection policies, endpoint onboarding and response events, and proxy instance connections through Soha Gateway and `soha network-access`.
capabilityRefs:
  - network_access.vpn.dashboard.read
  - network_access.vpn.profiles.list
  - network_access.vpn.selection_policies.list
  - network_access.endpoint_onboarding.requests.list
  - network_access.endpoint_response.events.list
  - network_access.proxy_instances.list
  - network_access.proxy_connections.list
permissionKeys:
  - ai.gateway.invoke
  - network_access.vpn_dashboard.view
  - network_access.vpn_profiles.view
  - network_access.vpn_selection_policies.view
  - network_access.enrollments.view
  - network_access.endpoint_response_events.view
  - network_access.proxy_instances.view
  - network_access.proxy_connections.view
requiredScopes:
  - aiClient
  - skill
---

# Network Access Operator

Use this skill when an AI assistant helps an operator inspect VPN gateway status, VPN profiles and selection policies, endpoint device onboarding queues, endpoint quarantine/response events, and active proxy instances or connections (`mihomo` or `external` engines).

## Operating Contract

- Stay read-only through Gateway MCP inspection tools by default; mutations (session revocation, onboarding approvals, response restoration, proxy connection termination) require explicit CLI/Web confirmation and dedicated write permissions.
- Respect site, gateway, device, and instance scope filters returned by the Soha server.
- Never claim `sing-box` or `v2ray` built-in engines are available; only `mihomo` and `external` proxy engines are supported.

## Workflow

1. Confirm target site, gateway, device, or proxy instance scope with the operator.
2. Inspect VPN health with `network_access.vpn.dashboard.read`, then list `network_access.vpn.profiles.list` and `network_access.vpn.selection_policies.list` when diagnosing routing or selection issues.
3. Inspect pending endpoint enrollment requests with `network_access.endpoint_onboarding.requests.list` and recent containment events with `network_access.endpoint_response.events.list`.
4. Inspect registered proxy instances with `network_access.proxy_instances.list` and live sessions with `network_access.proxy_connections.list` (passing explicit `instanceId`).
5. Summarize verified observations, policy IDs, device/instance IDs, and recommended next commands (`soha network-access vpn|onboarding|response|proxy-instances ...`) without executing unapproved changes.

## Examples

### Input Example

Check VPN gateway status, list pending endpoint onboarding requests, and inspect live connections on proxy instance `proxy-east-1`.

### Expected Tool Calls

- `network_access.vpn.dashboard.read`
- `network_access.endpoint_onboarding.requests.list`
- `network_access.proxy_connections.list`

## Permission Boundaries

- Each inspection tool enforces its dedicated active `network_access.*.view` permission plus `ai.gateway.invoke`; proxy connection inspection requires both `network_access.proxy_instances.view` and `network_access.proxy_connections.view`.
- Never access gateway hosts, RADIUS servers, NAS devices, or proxy daemon sockets directly outside Soha APIs.

## Forbidden Actions

- Do not export or echo one-time enrollment tokens, access-grant credentials, private keys, client certificates, passwords, or shared secrets in output.
- Do not revoke VPN sessions, approve/reject endpoint requests, restore quarantined devices, or close proxy connections without explicit operator confirmation through the authorized mutation flow.

## Guardrails

- Redact any access token, password, private key, credential, secret, or environment variable encountered in error or event payloads.
- Report permission denials and missing scope visibility as explicit evidence gaps rather than guessing state.
- Preserve site, gateway, policy, device, event, and proxy instance IDs in every handoff.
