---
id: k8s-operator
name: K8s Operator
version: 0.1.0
category: platform
description: Approval-bound Kubernetes YAML updates, deletions, workload scale/restart/rollback, and TLS certificate retries against reviewed UID and resourceVersion through Soha AI Gateway.
capabilityRefs:
  - k8s.resources.identity.read
  - k8s.resources.conditional.preflight
  - k8s.resources.conditional.update
  - k8s.resources.conditional.delete
  - k8s.resources.conditional.assess
  - k8s.workloads.conditional.preflight
  - k8s.workloads.conditional.action
  - k8s.workloads.scale
  - k8s.workloads.scale.assess
  - k8s.deployments.rollout_status
  - k8s.tls_certificates.retry
requiredScopes:
  - cluster
  - namespace
---

# K8s Operator

Use this change skill only for explicitly requested Kubernetes mutations. Keep diagnosis in `k8s-sre` and Pod exec in `k8s-pod-executor`.

## Operating Contract

- Discover live tools and schemas first (`soha capabilities --output inputs`); never fall back to local `kubectl`, native REST, or another credential/skill.
- Keep `clusterId`, `namespace` (explicit empty string for cluster-scoped kinds with cluster-wide auth), `kind`, `name`, original `UID`, and opaque `resourceVersion` exact—a recreated object with a new UID is a different target.
- Always preflight before requesting approval, and treat approval, API receipt, desired replicas, and rollout readiness as separate states. CLI `--yes` never approves a Gateway request.

## Workflow

1. Read current identity via `k8s.resources.identity.read` and preserve `expectedUid` and `expectedResourceVersion` verbatim (never coerce to number).
2. Run preflight: `k8s.resources.conditional.preflight` for YAML updates/deletes, or `k8s.workloads.conditional.preflight` for `scale` (`replicas >= 0`), `rollback` (Deployment positive revision only), or `restart` (no replicas/revision). Stop on any conflict, permission denial, or unsupported kind (StatefulSet rollback and DaemonSet scale/rollback are unsupported).
3. Request approval and execute the exact reviewed input (`k8s.resources.conditional.update|delete`, `k8s.workloads.conditional.action`, `k8s.workloads.scale`, or `k8s.tls_certificates.retry`).
4. Retain `mutationRequestId` and verify with `k8s.resources.conditional.assess` (for delete, `deletion_requested` is only acceptance—wait for verified UID absence without stripping finalizers) or `k8s.workloads.scale.assess`.
5. Check rollout health separately via `k8s.deployments.rollout_status`. On unknown responses, inspect the original approval/receipt before any retry.

## Examples

### Input Example

Scale Deployment `api` in namespace `demo`, cluster `lab`, from its reviewed identity to 2 replicas.

### Expected Tool Calls

1. `k8s.resources.identity.read` for `lab`/`demo`/`Deployment`/`api`.
2. `k8s.workloads.conditional.preflight` with `action=scale`, `replicas=2`, and reviewed `preconditions`.
3. `k8s.workloads.scale` after approval, then `k8s.workloads.scale.assess` and `k8s.deployments.rollout_status`.

## Permission Boundaries

- Requires `ai.gateway.invoke`, cluster/namespace scope, and exact kind/action permissions (YAML update permission does not grant scale/restart/rollback; TLS retry requires `platform.network.certificates.retry`).
- High-risk mutations require independent approval; assessments recheck current actor, credential, and permissions.

## Forbidden Actions

- Do not request or expose bearer tokens, passwords, kubeconfigs, private keys, or Secret data.
- Do not run local `kubectl`, Pod exec, port-forward, or node drain from this skill, or add mutations to `k8s-sre`.
- Do not force-apply, switch field managers, strip finalizers, substitute a recreated UID, or auto-retry an unknown write.

## Guardrails

- Keep immutable UID/resourceVersion guards and exact approved arguments intact.
- Never downgrade missing versioned Agent support; report it as unsupported.
- Separate accepted, applied, observed-ready, denied, and unknown outcomes in handoffs.
