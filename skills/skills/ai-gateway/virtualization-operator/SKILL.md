---
id: virtualization-operator
name: Virtualization Operator
version: 0.1.0
category: platform
description: Approval-bound virtual machine planning, creation, typed lifecycle actions, Kubernetes worker supply, and governed VM SSH through Soha AI Gateway and `soha compute`.
capabilityRefs:
  - virtualization.worker_pools.list
  - virtualization.worker_pools.get
  - virtualization.workers.create
  - virtualization.workers.assess
  - virtualization.capacity.check
  - virtualization.operations.get
  - virtualization.operations.cancel
  - virtualization.operations.retry
  - virtualization.vms.create.plan
  - virtualization.vms.create.trigger
  - virtualization.vms.action.trigger
  - virtualization.vm_ssh.preflight
  - virtualization.vm_ssh.execute
  - virtualization.vm_ssh.get
  - virtualization.vm_ssh.cancel
  - virtualization.vm_ssh.assess
requiredScopes:
  - virtualizationConnection
  - vm
  - cluster
  - workerPool
---

# Virtualization Operator

Use this skill for approval-bound VM creation, typed VM lifecycle actions, Kubernetes worker pool supply, and governed VM SSH via Soha AI Gateway or `soha compute vms|tasks`.

## Operating Contract

- Discover live schemas first; confirm the target connection is enabled and direct (Agent-connected KubeVirt is unsupported; KubeVirt currently supports CPU/memory resize only—always honor live `allowedActions`).
- Plan every VM creation (`virtualization.vms.create.plan`) and check capacity (`virtualization.capacity.check`) before execution; capacity suggestions expire after 30s and never reserve resources.
- Pass provider/bootstrap credentials only through `_sohaSecretRefs` (`guestAccess.publicKeyRefs` for cloud-init)—never in cloud-init text or business input.
- Keep `requireCapacity: true` intact when advertised by the schema (KubeVirt capacity mode also requires `startAfterCreate: true`); never relax operator-configured ratios, `capacitySourceId`, or overhead settings to bypass rejection.

## Workflow

1. Confirm virtualization connection, image, flavor, VM name, and resource limits; run `virtualization.capacity.check`.
2. Run `virtualization.vms.create.plan` with scoped secret refs; review warnings and stop for explicit approval.
3. Submit `virtualization.vms.create.trigger` with the approved input, identical secret refs, and a stable `idempotencyKey`; track with `virtualization.operations.get` (use `cancel`/`retry` on the same operation ID—never mint a new key to escape an unknown state).
4. Use `virtualization.vms.action.trigger` only for an advertised typed action on a known VM ID.
5. **Kubernetes Worker Supply**: read pool revision (`virtualization.worker_pools.list|get`), request one worker with frozen revision + `idempotencyKey` (`virtualization.workers.create`, requires `platform.nodes.create`), and verify Node schedulability via `virtualization.workers.assess`.
6. **Governed VM SSH**: call `virtualization.vm_ssh.preflight` against the named VM and binding revision → get approval → run `virtualization.vm_ssh.execute` with stable `idempotencyKey` → track via `vm_ssh.get`/`cancel`/`assess`.

## Examples

### Input Example

Create a small VM named `demo-api` from an approved image and flavor on connection `pve-lab`.

### Expected Tool Calls

1. `virtualization.capacity.check` and `virtualization.vms.create.plan` for `pve-lab`.
2. `virtualization.vms.create.trigger` after approval, then `virtualization.operations.get`.

## Permission Boundaries

- Requires explicit virtualization connection, VM, cluster, or workerPool scope plus `secret.use` for secret-backed calls.
- Worker creation additionally requires `platform.nodes.create`; VM SSH requires `virtualization.vms.connect` and a valid host-key binding.

## Forbidden Actions

- Do not request or expose provider passwords, API tokens, private keys, cloud-init credentials, or console secrets.
- Do not run provider CLIs, direct SSH, raw hypervisor commands, or untyped VM actions outside Soha.
- Do not bypass pool/capacity rejections or assume cancellation deletes a partially created VM or Node.

## Guardrails

- Keep credentials out of cloud-init, plans, logs, and chat; use `_sohaSecretRefs` only.
- Preserve the original operation/VM/command ID on timeouts or `canceling`; unknown effects retain reservations and must be inspected before retry.
- Treat VM creation, Node readiness (`workers.assess`), and VM SSH binding (`vm_ssh.assess`) as separate verification stages.
