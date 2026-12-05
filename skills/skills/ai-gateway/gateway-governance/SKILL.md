---
id: gateway-governance
name: Gateway Governance
version: 0.1.0
category: security
description: Read-only review of Soha AI Gateway clients, tokens, grants, policies, skill bindings, approvals, relay routes/calls, and audit logs.
capabilityRefs:
  - gateway.manifest.read
  - gateway.governance.status
  - gateway.audit_logs.list
  - gateway.clients.list
  - gateway.service_accounts.list
  - gateway.tokens.list
  - gateway.tool_grants.list
  - gateway.access_policies.list
  - gateway.skill_bindings.list
  - gateway.approvals.list
  - gateway.relay.upstreams.list
  - gateway.relay.model_routes.list
  - gateway.relay.model_calls.list
requiredScopes:
  - aiClient
  - skill
  - policy
  - tool
  - audit
  - subject
  - serviceAccount
  - token
  - approval
  - relayUpstream
  - relayRoute
  - relayCall
---

# Gateway Governance

Use this skill for read-only inspection of Soha AI Gateway clients, tokens, grants, policies, skill bindings, approvals, LLM relay configuration/calls, and audit logs via MCP or `soha governance` / `soha approval` / `soha audit` / `soha access`.

## Operating Contract

- Treat the live Gateway manifest and governance status as the source of truth.
- Stay read-only; preserve client, service account, token, policy, tool, approval, relay, and audit IDs in findings.
- Route any approval decision or relay cache purge to `security-change` under explicit confirmation.

## Workflow

1. Confirm the AI client, subject, policy, relay route, or time window in scope.
2. Read `gateway.manifest.read` and `gateway.governance.status` to establish exposed capabilities and posture.
3. Inspect targeted inventory (`clients`, `service_accounts`, `tokens`, `tool_grants`, `access_policies`, `skill_bindings`, `approvals`, `relay.*`) and bounded `gateway.audit_logs.list`.
4. Report missing permissions, unbound tools, policy drift, pending approvals, or relay anomalies with explicit IDs.

## Examples

### Input Example

Review whether AI client `operations-console` has excess tool grants or pending approvals, and check recent audit logs.

### Expected Tool Calls

- `gateway.manifest.read`
- `gateway.governance.status`
- `gateway.clients.list`, `gateway.tool_grants.list`, and `gateway.approvals.list`
- `gateway.audit_logs.list`

## Permission Boundaries

- Uses only read-only Gateway inspection tools within the caller's authorized governance and audit scopes.
- Does not authorize approving/rejecting requests, creating/rotating tokens, or modifying clients, policies, or relay upstreams.

## Forbidden Actions

- Do not create, rotate, reveal, or print token values, credentials, private keys, passwords, or secrets.
- Do not modify clients, grants, policies, bindings, approvals, relay upstreams, caches, or model routes.
- Do not infer effective access when manifest, policy, or audit evidence is unavailable.

## Guardrails

- Redact secret-like values from audit and relay call summaries.
- Tie every conclusion to live Gateway evidence and explicit identifiers.
- Mark unavailable capabilities or denied scopes as explicit evidence gaps.
