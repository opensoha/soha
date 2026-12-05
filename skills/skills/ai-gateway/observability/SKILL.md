---
id: observability
name: Observability
version: 0.1.0
category: platform
description: Cross-domain observability triage across logs, metrics, Kubernetes events, and Copilot root-cause/trace/performance/inspection analysis through Soha AI Gateway and `soha observe`.
capabilityRefs:
  - observability.metrics.assess
  - k8s.pods.logs
  - k8s.events.list
  - k8s.nodes.detail
  - delivery.execution_logs.list
  - diagnosis.release_failure.analyze
  - copilot.root_cause.analyze
  - copilot.trace.analyze
  - copilot.performance.analyze
  - copilot.inspection_review.analyze
requiredScopes:
  - cluster
  - namespace
  - application
  - environment
  - aiClient
  - skill
---

# Observability

Use this skill to correlate delivery logs, Kubernetes events/logs/nodes, Prometheus metric assessments, and Copilot analytical tools (`root_cause`, `trace`, `performance`, `inspection_review`). For alerts, rules, notifications, healing, or on-call schedules via CLI, use `soha observe` (including `soha observe oncall`) and `soha logs`.

## Operating Contract

- Discover live capabilities first; never claim unavailable telemetry is healthy.
- Keep cluster, namespace, application, environment, pod, node, execution task, data source, and time window explicit.
- For `observability.metrics.assess`, fix data source, metric scope, unit, threshold, and window (binding `notBefore` to `/deployedAt` for post-release checks). Missing traffic, stale timestamps, or partial responses remain inconclusive.

## Workflow

1. Confirm scope, incident time window, and target workload or release.
2. Gather scoped signals (`delivery.execution_logs.list`, `k8s.events.list`, bounded `k8s.pods.logs`, `k8s.nodes.detail`, `observability.metrics.assess`).
3. Run targeted analysis (`diagnosis.release_failure.analyze`, `copilot.root_cause.analyze`, `copilot.trace.analyze`, `copilot.performance.analyze`, or `copilot.inspection_review.analyze`) with explicit bounded inputs.
4. Return a concise triage summary separating confirmed signals, likely cause, gaps, and next safe checks.

## Examples

### Input Example

Correlate pod restarts in namespace `payments` with the failed deployment task for `billing-api` and run root-cause analysis.

### Expected Tool Calls

- `delivery.execution_logs.list`, `k8s.events.list`, `k8s.pods.logs`, `k8s.nodes.detail`
- `diagnosis.release_failure.analyze` and `copilot.root_cause.analyze`

## Permission Boundaries

- Read-only and analytical tools only within declared cluster, namespace, application, and environment scopes.
- Remediation requires handing off to a separate approved change skill or explicit `soha observe` command.

## Forbidden Actions

- Do not tail logs outside Gateway or bypass scope with direct Kubernetes or provider access.
- Do not reveal secrets, Authorization headers, tokens, passwords, private keys, or credentials found in logs.
- Do not turn a triage finding into an unapproved mutation.

## Guardrails

- Quote only short redacted excerpts and preserve event, pod, node, and task IDs.
- Report missing metrics, stale samples, or denied tools as explicit evidence gaps.
- Keep raw provider payloads and secret-like strings out of final answers.
