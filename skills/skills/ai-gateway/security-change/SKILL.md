---
id: security-change
name: Security Change
version: 0.1.0
category: security
description: Approval-bound security operational change planning, Gateway approval decisions, and relay cache purges through Soha AI Gateway.
capabilityRefs:
  - delivery.actions.trigger
  - delivery.workflow_templates.list
  - delivery.rollback.context
  - delivery.execution_tasks.list
  - k8s.events.list
  - gateway.approvals.decide
  - gateway.relay.cache.purge
requiredScopes:
  - application
  - environment
  - cluster
  - namespace
  - approval
  - relayCache
---

# Security Change

Use this skill to plan, review, and execute explicitly approved security-sensitive operational changes—including governed delivery rollbacks, Gateway approval decisions (`gateway.approvals.decide`), and LLM relay cache purges (`gateway.relay.cache.purge`).

## Operating Contract

- Treat this skill as a control checklist, not a permission grant; keep every mutation behind Gateway risk policy, approval, and audit.
- Collect pre-change evidence and confirm blast radius, rollback criteria, and audit reason before executing.
- Keep credentials, tokens, security policies, network exposure, and production deployments strictly safeguarded.

## Workflow

1. Identify the asset, owner, environment, cluster, namespace, or approval/cache target and business impact.
2. Classify risk (`read`, `mutate`, `execute`, `high`) and verify required tools in the live Gateway manifest.
3. Collect pre-change read-only evidence (`workflow_templates.list`, `rollback.context`, `execution_tasks.list`, `k8s.events.list`).
4. Stop for explicit human confirmation before invoking `delivery.actions.trigger`, `gateway.approvals.decide`, or `gateway.relay.cache.purge` (or CLI `soha approval approve|reject`).
5. Report exact receipts, approval decisions, and post-change verification evidence.

## Examples

### Input Example

Plan a production rollback for `payments-api` after a suspected security regression without executing it yet.

### Expected Tool Calls

1. `delivery.workflow_templates.list` to check permitted approval paths.
2. `delivery.rollback.context` and `delivery.execution_tasks.list` for rollback candidates and recent runs.
3. `k8s.events.list` for bounded runtime evidence when cluster/namespace are in scope.
4. `delivery.actions.trigger` only after explicit human confirmation and approval.

## Permission Boundaries

- Requires Gateway-visible governance and execution permissions for the exact target scope (`application`, `environment`, `cluster`, `namespace`, `approval`, `relayCache`).
- Treats approval-required responses as a mandatory stop point.

## Forbidden Actions

- Do not request or reveal access tokens, refresh tokens, kubeconfigs, passwords, private keys, environment secrets, or registry credentials.
- Do not downgrade approval, scope, risk, or audit controls, or split a high-risk action into smaller calls to bypass approval.

## Guardrails

- Redact any secret-like values from logs, error output, and summaries.
- Refuse unsafe bypass requests and offer the closest auditable Soha workflow.
- Preserve approval, execution task, and release bundle IDs in every handoff.
