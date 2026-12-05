# MCP Presets

This directory is reserved for official OpenSoha MCP preset manifests and
examples.

Presets should be portable assets that can be consumed by `soha`, `soha-agent`,
or Soha Cloud through explicit configuration or published artifacts.

Current presets:

- `k8s-readonly.yaml`: read-only Kubernetes diagnosis tools aligned with the
  `k8s-sre` skill, the OpenSoha default marketplace reference, and the
  platform capability matrix entries that are safe for read-only diagnosis in
  Direct and Agent modes.
- `local-runtime-diagnosis.yaml`: local self-hosted runtime diagnosis preset
  for `k8s-sre`, `agent-runtime`, `observability`, and `cloud-local-presets`
  skills.
- `cloud-governance.yaml`: cloud-compatible governance preset for onboarding,
  incident handoff, plugin administration, security-change planning, and
  approved delivery actions.
- `local-environment-provisioning.yaml`: approval-bound VM, Docker Compose, and
  Kubernetes demo provisioning. Credential-bearing calls pass only canonical
  references through the reserved `_sohaSecretRefs` MCP argument; the adapter
  promotes them to top-level invocation `secretRefs`, and remote agents receive
  only a short-lived one-time lease.
- `network-access-readonly.yaml`: read-only network access inspection preset
  for `network-access-operator` (VPN dashboard/profiles/selection policies,
  endpoint onboarding/linkage events, and proxy instances/connections).
- `platform-readonly-governance.yaml`: read-only unified compute and AI Gateway
  governance preset for `compute-sre` and `gateway-governance`.
- `platform-ops.yaml`: approval-bound high-risk platform operations preset for
  `k8s-operator`, `k8s-pod-executor`, and `platform-backup-operator`.
- `delivery-engineer.yaml`: delivery lifecycle and workspace App Hosting preset
  for `delivery-developer`, `delivery-tester`, and `app-hosting-publisher`.
- `ai-knowledge-ops.yaml`: AI knowledge, RAG quality, memory privacy,
  evaluation, and provider rollout preset covering the 8 AI/knowledge skills
  (HTTP write endpoints remain gated by per-skill explicit approval).
