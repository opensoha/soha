# Agent Profiles

This directory is reserved for official OpenSoha agent profile manifests and
examples.

Profiles should describe reusable runtime behavior and should not depend on
private Soha Cloud implementation details.

Current profiles:

- `k8s-sre-readonly.yaml`: read-only Kubernetes SRE profile using the
  `k8s-readonly` MCP preset and `k8s-sre` skill, with explicit platform
  capability refs for Direct/Agent support diagnostics.
- `local-agent-runtime.yaml`: local self-hosted Agent Runtime and observability
  profile using the `local-runtime-diagnosis` preset.
- `cloud-governance-admin.yaml`: cloud-compatible governance profile using the
  `cloud-governance` preset for onboarding, incident handoff, plugin
  administration, and approved delivery actions.
- `network-access-readonly.yaml`: read-only network access inspection profile
  using the `network-access-readonly` preset and `network-access-operator`.
- `platform-readonly-governance.yaml`: read-only unified compute and AI Gateway
  governance profile using `platform-readonly-governance`.
- `platform-ops-operator.yaml`: approval-bound conditional Kubernetes change,
  Pod exec, and encrypted backup profile using `platform-ops`.
- `delivery-engineer.yaml`: delivery engineering, release failure analysis, and
  workspace App Hosting profile using `delivery-engineer`.
- `ai-knowledge-ops.yaml`: AI knowledge curation/research, RAG quality, memory
  privacy, evaluation, and rollout profile using `ai-knowledge-ops`.
- `local-environment-provisioner.yaml`: approval-bound local provisioning
  profile using the `local-environment-provisioning` preset for VM, Docker, and
  Kubernetes demo workloads.
