---
id: docker-runtime-operator
name: Docker Runtime Operator
version: 0.1.0
category: platform
description: Approval-bound Docker host provisioning, Compose project configuration, and service operations through Soha AI Gateway and `soha docker`.
capabilityRefs:
  - docker.hosts.quick_create.plan
  - docker.hosts.quick_create.trigger
  - docker.projects.create
  - docker.projects.get
  - docker.projects.deploy.plan
  - docker.projects.deploy.trigger
  - docker.services.action.trigger
  - docker.operations.get
  - docker.projects.runtime.assess
  - docker.operations.cancel
requiredScopes:
  - virtualizationConnection
  - dockerHost
  - dockerProject
  - dockerService
  - dockerOperation
---

# Docker Runtime Operator

Use this skill to provision Docker hosts, save Compose project configurations, and operate Docker/Compose services through Soha AI Gateway or `soha docker`.

## Operating Contract

- Discover live tools before use; plan every host creation (`docker.hosts.quick_create.plan`) and project deployment (`docker.projects.deploy.plan`) before requesting execution.
- Use typed actions and stable `idempotencyKey` values; pass credentials only via `_sohaSecretRefs` (never inside Compose YAML, `.env`, or business input).
- Frozen Compose must be self-contained (pinned images, optional bundled `.env` only—no `build:`, external files, host-env inheritance, or unpinned tags).

## Workflow

1. Confirm virtualization connection, Docker host, project, and service scope; check `docker.projects.get` for current state.
2. To create a new project configuration without deploying, call `docker.projects.create` with a stable key (pair with `delivery-developer` drafts/workflows/batches for continuous delivery).
3. For host provisioning or deployment, call the matching `.plan` tool (preserving `requireCapacity: true` when advertised for backing VMs), present warnings, and wait for approval.
4. Execute the approved `.trigger` tool with identical secret refs and key; poll `docker.operations.get` within a bounded deadline, verify containers via `docker.projects.runtime.assess`, and use `docker.operations.cancel` only on explicit stop requests.

## Examples

### Input Example

Deploy Compose project `demo-api` on an existing Docker host.

### Expected Tool Calls

1. `docker.projects.deploy.plan` with the scoped project ID.
2. `docker.projects.deploy.trigger` after approval with a stable `idempotencyKey`.
3. `docker.operations.get` until terminal, then `docker.projects.runtime.assess`.

## Permission Boundaries

- Host provisioning requires both Docker host and virtualization VM permissions; secret-backed operations require `secret.use`.
- Project and service mutations remain bound to the authorized host and object IDs.

## Forbidden Actions

- Do not request SSH keys, passwords, tokens, secret values, credentials, or direct Docker daemon access.
- Do not run raw shell, `docker`, or `docker compose` commands outside Soha.
- Do not bypass backing-VM capacity rejections or assume cancellation rolls back an already-created VM or container.

## Guardrails

- Keep secrets out of Compose content, plans, logs, and chat; pass references via `_sohaSecretRefs` only.
- Reuse the original `operationId` and `idempotencyKey` on retries; wait for runner cancellation acknowledgment while `canceling`.
- Separate configuration receipt, operation completion, container readiness (`runtime.assess`), and app URL reachability.
