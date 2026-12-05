# Skill Catalog

This catalog is a packaged release asset. It records the Gateway capability
snapshot consumed by official OpenSoha skills and the compatibility matrix used
by local validation.

## Compatibility Matrix

- Skills package version: `0.1.5`
- Gateway capability catalog version: `0.1.2`
- Platform capability catalog version: `0.1.0`
- Supported `soha-core`: `>=0.1.0 <0.2.0`
- Supported `soha-cli`: `>=0.1.0 <0.3.0`
- Supported `soha-agent`: `>=0.1.0 <0.3.0`

The normalized Gateway required scope union is:

- `application`
- `applicationEnvironment`
- `aiClient`
- `approval`
- `audit`
- `businessLine`
- `cluster`
- `computeDomain`
- `computeResource`
- `computeTask`
- `dataSource`
- `deployment`
- `device`
- `dockerHost`
- `dockerOperation`
- `dockerProject`
- `dockerService`
- `enrollment`
- `environment`
- `executionTask`
- `gateway`
- `grant`
- `namespace`
- `node`
- `pod`
- `policy`
- `producer`
- `relayCache`
- `relayCall`
- `relayRoute`
- `relayUpstream`
- `releaseBundle`
- `repository`
- `resource`
- `runtime`
- `service`
- `serviceAccount`
- `session`
- `site`
- `skill`
- `storage`
- `subject`
- `timeRange`
- `token`
- `tool`
- `virtualizationConnection`
- `vm`
- `workerPool`

Source validation requires the same repository's `../contracts` producer.
The root workspace link `../node_modules/@opensoha/contracts` refers to that same
producer. Missing or redirected source inputs fail; published release installation
remains an independent verification path.

The packaged contract schema locations are:

- `../node_modules/@opensoha/contracts/skills/skill-manifest.schema.json`
- `../node_modules/@opensoha/contracts/presets/mcp-preset.schema.json`
- `../node_modules/@opensoha/contracts/profiles/agent-profile.schema.json`
- `../contracts/skills/skill-manifest.schema.json`
- `../contracts/presets/mcp-preset.schema.json`
- `../contracts/profiles/agent-profile.schema.json`

[`asset-governance.json`](./asset-governance.json) records release signing
requirements, permission review coverage for every packaged skill, MCP preset,
and agent profile, and the install audit event schema required for verify,
install, upgrade, rollback, and activate decisions.

Install the versioned wrapper package and expand the matching raw skills
runtime into a staging directory under `~/.soha/skills`. Upgrade only after the
release manifest, checksum, compatibility matrix, validation report, and target
CLI load check pass. Roll back by restoring the previous verified wrapper
package and switching the active `~/.soha/skills` runtime pointer back to the
previous verified directory.

Worker supply adds the `workerPool` scope alongside the virtualization connection and target cluster. Discover registered pools and their revisions before creation; follow the original VM operation and fresh worker assessment for recovery. The catalog lists source capabilities and is not proof that a running server has upgraded or a provider is ready.

The four CRD/custom-resource and workload metric entries reflect the reviewed Core 0.1.10 tool definitions. Discover capabilities from the running server before invoking them; older supported versions may not expose these tools.

The Task115 candidate adds conditional resource/workload tools and the
separate `k8s-operator` change skill. Their Gateway registration, permission
checks and approval behavior come from `conditional_resource_provider.go`;
they require live capability discovery and an upgraded Core/Agent. The existing
`k8s-sre`, read-only preset and read-only agent profile remain unchanged. Native
Pod argv/TTY support is not implied by this Gateway skill. No candidate package
or runtime has been published by this change.

The initial 2026-10-25 permission review added `k8s-operator` after scoped source
and independent agent review. Earlier asset approvals are retained; this record
is not a human release approval, proof of deployment, or authorization to perform
a Kubernetes change. Cluster-scoped targets use an explicit empty namespace and
cluster-wide resource permissions; a namespace-only grant is insufficient.

The Task115 candidate also adds `k8s.pods.exec`, `k8s.pods.exec.receipt` and
`k8s.pods.exec.assess`
through `pod_execution_provider.go`, with the separate `k8s-pod-executor` skill.
Execution requires independent approval, credential-bound delegation, current
exec permissions and target scope. Receipt lookup never submits a process.
Gateway output contains metadata and a separately redacted text projection;
binary output is withheld. The original native receipt remains encrypted and
unchanged. Discover all tools and schemas live; older runtimes may lack them.
Protected argv/stdin require explicitly enabled encrypted durable storage for
capability plans. Native must use an owned governed task and the live provider's
original-call recovery and receipt-bound verification checks. Missing support
remains unsupported. Direct encrypted approval and original receipt lookup remain
available; neither path authorizes automatic replay of an unknown process.
The 2026-10-25 scoped permission review covers this separate asset after source
and independent agent review, plus focused Core tests for approval, credentials,
scope and output protection. It is a source permission review, not a release or
deployment approval; full runtime and final integration evidence remain separate.
Existing read-only assets and the resource-change skill do not gain exec.

The dedicated `k8s.workloads.scale` / `k8s.workloads.scale.assess` pair retains
independent approval, original-call recovery and original UID/version guards.
Its assessment requires a known original acknowledgment and the exact approved
replicas/preconditions before observing current desired replicas on that UID.
Later status revisions are allowed; rollout readiness and uninterrupted state
are not claimed. The generic action and its exact-revision assessment remain
unchanged. Isolated Direct/Agent, CLI/MCP and wrong-value checks passed for the
candidate; the packaged catalog still does not prove deployed availability.

The 2026-10-29 scoped source review adds the read-only original assessments to
the two change skills. `k8s.resources.conditional.assess` binds the original
actor/credential/request and target, current view/action permissions and the
connection. For deletion, only a complete versioned metadata collection can prove
the original UID absent; finalizers, unknown outcomes and generic 404 are not
success, and a replacement is left untouched. Pod assess proves known zero-exit
process completion only. Runtime fixtures, source review and package validation
are separate evidence; this catalog is not a publication or deployment claim.

The 2026-12-04 Task148 B3 update advances the package metadata to `0.1.5` and
the Gateway capability catalog snapshot to `0.1.2`. It removes all 75 retired
`baseline-approved` planned tool entries (and their 6 planned resources and 4
planned prompts) so the active catalog tracks only verified `stable-runtime`
tools and `reserved` namespace markers, and adds role-based MCP presets and
agent profiles (`network-access-readonly`, `platform-readonly-governance`,
`platform-ops`, `delivery-engineer`, `ai-knowledge-ops`, plus the
`local-environment-provisioner` profile) so all 28 official skills are
orchestrated while keeping existing read-only presets unchanged. No package has
been published or tagged by this local source change.
