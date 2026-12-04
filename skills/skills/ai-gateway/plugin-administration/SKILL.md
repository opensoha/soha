---
id: plugin-administration
name: Plugin Administration
version: 0.2.0
category: security
description: Signed plugin marketplace discovery, installation, capability slot governance, enable/disable lifecycle, upgrade, and rollback through Soha Gateway tools and `soha plugin`.
capabilityRefs:
  - plugins.installed.list
  - plugins.installed.get
  - plugins.marketplace.search
  - plugins.updates.list
  - plugins.install
  - plugins.lifecycle
  - plugins.upgrade
  - plugins.rollback
permissionKeys:
  - ai.gateway.invoke
  - plugin.view
  - plugin.install
  - plugin.lifecycle
  - plugin.upgrade
requiredScopes:
  - aiClient
  - skill
---

# Plugin Administration

Use this skill when an AI assistant helps an operator inspect, install, enable, disable, upgrade, or roll back signed Soha plugins across capability slots (`ai_gateway_provider`, `storage_driver`, `auth_provider`, `notification_channel`, `workbench_extension`) through Soha Gateway `plugins.*` tools or `soha plugin`.

## Operating Contract

- Treat plugin administration as a signed, permission-checked control-plane lifecycle operation, never direct host filesystem or database editing.
- Inspect installed state (`plugins.installed.list`, `plugins.installed.get`) and marketplace or update metadata (`plugins.marketplace.search`, `plugins.updates.list`) before recommending any mutation.
- Keep plugin ID, target version or repository ref, publisher trust/signature verification status, capability slot, and rollback target explicit.
- Mutations (`plugins.install`, `plugins.lifecycle`, `plugins.upgrade`, `plugins.rollback`) require explicit user confirmation and server-side approval gates; acknowledging an untrusted third-party publisher requires full repository management permissions.

## Workflow

1. Confirm plugin ID, target source (marketplace, GitHub/Gitea/GitLab repository, or signed HTTPS descriptor), expected version/ref, capability slot, and rollback owner.
2. Call `plugins.installed.list` or `plugins.installed.get` to inspect current version, enabled state, signature verification, and slot binding.
3. Call `plugins.marketplace.search` or `plugins.updates.list` to verify available signed releases and checksums.
4. Present the exact pre-change diff (plugin ID, current vs target version/ref, signature verification status, capability slot impact, and rollback target) and obtain explicit human confirmation.
5. Invoke the matching approval-bound tool (`plugins.install`, `plugins.lifecycle`, `plugins.upgrade`, or `plugins.rollback`) and wait for the authoritative server response.
6. Verify post-change state with `plugins.installed.get` and report audit IDs and rollback criteria.

## Examples

### Input Example

Check whether `opensoha.k8s-sre-pack` has a signed update available, upgrade it after confirmation, and prepare a rollback command if verification fails.

### Expected Tool Calls

- `plugins.installed.get`
- `plugins.updates.list`
- `plugins.upgrade` (after explicit confirmation and approval)
- `plugins.installed.get` (post-upgrade verification)
- `plugins.rollback` (if rollback is explicitly requested)

## Permission Boundaries

- Read operations require `ai.gateway.invoke` and `plugin.view`.
- Installation requires `plugin.install`; enable/disable requires `plugin.lifecycle`; upgrade and rollback require `plugin.upgrade`; configuring secret refs requires `plugin.configure` via `soha plugin config`; removal requires `plugin.remove`.
- Publisher acknowledgement for untrusted third-party repositories requires full plugin management permissions (`plugin.configure`, `plugin.lifecycle`, `plugin.remove`, `plugin.upgrade`).

## Forbidden Actions

- Do not edit plugin binaries, manifest files, database rows, or runtime configuration on disk directly.
- Do not bypass Ed25519 signature verification, publisher acknowledgement checks, RBAC, or approval gates.
- Do not print secret refs, tokens, passwords, private keys, signing keys, or registry credentials in output.
- Do not install, enable, disable, upgrade, or roll back a plugin without explicit user confirmation and audit reason.

## Guardrails

- Always verify signature and publisher trust status before recommending installation or upgrade.
- Separate discovery, approval, execution, verification, and rollback steps clearly.
- Preserve plugin ID, version/ref, digest/signature verification outcome, and audit context in every handoff.
- Redact any token, secret, credential, or environment variable encountered in error responses.
