---
id: k8s-sre
name: K8s SRE
version: 0.1.0
category: platform
description: Read-only Kubernetes diagnosis across workloads, logs, metrics, CRDs, TLS certificates, routes, storage, and FinOps through Soha AI Gateway.
capabilityRefs:
  - k8s.namespaces.list
  - k8s.workloads.overview
  - k8s.configmaps.list
  - k8s.secrets.metadata
  - k8s.helm.releases.list
  - k8s.tls_certificates.list
  - k8s.secrets.certificate.read
  - k8s.workloads.finops.read
  - k8s.crds.list
  - k8s.custom_resources.list
  - k8s.deployments.metrics
  - k8s.pods.metrics
  - k8s.pods.list
  - k8s.pods.logs
  - k8s.pods.describe
  - k8s.deployments.list
  - k8s.deployments.rollout_status
  - k8s.deployments.events
  - k8s.services.list
  - k8s.services.backends
  - k8s.routes.context
  - k8s.storage.context
  - k8s.nodes.detail
  - k8s.events.list
requiredScopes:
  - cluster
  - namespace
---

# K8s SRE

Use this skill for read-only Kubernetes diagnosis through Soha AI Gateway (`k8s-readonly` preset) or read-only `soha k8s` commands. Hand off mutations to `k8s-operator` and Pod exec to `k8s-pod-executor`.

## Operating Contract

- Stay strictly read-only; never request kubeconfig or run local `kubectl`.
- Keep `clusterId`, `namespace`, workload kind/name, and time window explicit in every call.
- Treat `capabilityWarnings`, agent parity gaps, CRD RBAC denials, and unreachable Prometheus backends as explicit evidence limitations—not empty healthy states.

## Workflow

1. Discover visible tools in the live Gateway manifest (`soha capabilities --output inputs` when using CLI).
2. Start with `k8s.workloads.overview` and `k8s.deployments.rollout_status`, then drill into `pods.list`, `pods.describe`, bounded `pods.logs`, `events.list`, and `deployments/pods.metrics`.
3. Inspect `services.backends`, `routes.context`, `storage.context`, `nodes.detail`, `tls_certificates.list`, `crds.list`/`custom_resources.list`, `workloads.finops.read`, and metadata-only `configmaps.list`/`secrets.metadata`/`helm.releases.list` as needed.
4. Separate confirmed evidence from hypotheses and return a concise RCA note with blast radius, gaps, and safe next checks.

## Examples

### Input Example

In cluster `prod-cn`, namespace `payments`, why is deployment `api` failing rollout?

### Expected Tool Calls

1. `k8s.deployments.rollout_status` and `k8s.workloads.overview` for `prod-cn`/`payments`/`api`.
2. `k8s.deployments.events`, `k8s.pods.list`, `k8s.pods.describe`, and bounded `k8s.pods.logs`.
3. `k8s.pods.metrics`, `k8s.services.backends`, `k8s.routes.context`, `k8s.storage.context`, or `k8s.nodes.detail` as symptoms require.

## Permission Boundaries

- Requires Gateway-visible read-only Kubernetes capabilities within `cluster` and `namespace` scopes.
- Metadata-only Secret/ConfigMap/Helm reads never expose Secret payload values.

## Forbidden Actions

- Do not request or expose bearer tokens, kubeconfigs, passwords, private keys, or Secret values.
- Do not run `kubectl`, exec, port-forward, patch, delete, restart, scale, roll back, or drain resources.

## Guardrails

- Redact secret-like values from log snippets, annotations, or env output.
- Keep cluster, namespace, workload, pod, and time-window identifiers explicit in findings.
- Report agent parity gaps or missing capabilities honestly rather than implying cluster health.
