---
id: network-access-admin
name: Network Access Admin
version: 0.1.0
category: security
description: Approval-bound network access mutations for grants, device enrollments, gateways, and RADIUS CoA execution through Soha AI Gateway and `soha network-access`.
capabilityRefs:
  - network_access.access_grants.create
  - network_access.access_grants.revoke
  - network_access.enrollments.create
  - network_access.enrollments.revoke
  - network_access.gateways.create
  - network_access.gateways.update
  - network_access.session.coa.execute
permissionKeys:
  - ai.gateway.invoke
  - network_access.access_grants.create
  - network_access.access_grants.revoke
  - network_access.enrollments.create
  - network_access.enrollments.revoke
  - network_access.gateways.create
  - network_access.gateways.update
  - network_access.sites.update
requiredScopes:
  - subject
  - device
  - site
  - resource
  - grant
  - enrollment
  - gateway
  - session
  - runtime
---

# Network Access Admin

Use this high-risk change skill only after explicit operator review to create or revoke access grants and device enrollments, manage network gateways, or execute planned RADIUS CoA session controls. Keep read-only checks and plans in `network-access-operator`.

## Operating Contract

- Stay behind Gateway high-risk approval for every mutation; never bypass Soha to touch gateways, NAS/RADIUS devices, or proxy daemons directly.
- Run read-only inspection and planning (`network_access.policy.preview`, `network_access.conflicts.analyze`, `network_access.session.coa.plan`) before requesting approval.
- Keep site, gateway, device, subject, grant, enrollment, and session IDs explicit; never echo one-time enrollment tokens or shared secrets.

## Workflow

1. Confirm target scope, blast radius, and business reason with the operator using read-only evidence first.
2. For RADIUS session control, review a `network_access.session.coa.plan` preview before requesting `network_access.session.coa.execute`.
3. Submit the single reviewed mutation (`access_grants.create|revoke`, `enrollments.create|revoke`, `gateways.create|update`, or `session.coa.execute`) through Gateway approval.
4. Report the exact returned receipt ID, approval status, and any required out-of-band delivery (never print enrollment secrets or RADIUS credentials in chat).

## Examples

### Input Example

Revoke compromised access grant `grant-42` after operator confirmation.

### Expected Tool Calls

- `network_access.access_grants.revoke` with `grantId=grant-42` through Gateway approval

## Permission Boundaries

- Each mutation enforces its dedicated active `network_access.*` write permission plus `ai.gateway.invoke` and independent Gateway approval.
- Never elevate `network-access-operator` or `network-access-readonly` with write capabilities.

## Forbidden Actions

- Do not reveal or log one-time enrollment tokens, RADIUS shared secrets, private keys, client certificates, passwords, or access tokens.
- Do not execute CoA disconnects, revoke active grants/enrollments, or modify gateways without explicit operator confirmation and approval.

## Guardrails

- Redact any secret, token, key, or credential encountered in gateway responses or errors.
- Stop immediately on approval handoff, scope denial, or conflict; never split mutations to bypass approval.
- Keep CLI equivalents (`soha network-access sites|gateways|radius-pools|onboarding|vpn`) bound to the same explicit confirmation rules.
