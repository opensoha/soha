---
name: soha-backend
description: Implement or review Soha Core Go backend behavior, authorization, durable operations, and module boundaries. Client and Agent changes belong to their owning components; Cloud changes belong to its external repository, and public contract changes start in contracts/.
---

# Soha Backend

## Overview

Implement backend changes through Soha Core's layered Go architecture. Keep handlers thin, place business orchestration and policy in application services, and expose normalized platform DTOs rather than vendor schemas.

## Workflow

1. Identify the change boundary first (`api`, `application`, `domain`, `infrastructure`, `repository`, or `bootstrap`), read `references/go-engineering-standards.md`, and inspect the existing handler, service, port, adapter, and route wiring before editing.
2. Keep authorization, scope semantics, audit, and operation logging aligned with the behavior change.
3. For capability-facing work, preserve unique capability ownership and durable approval/receipt paths where required; surface unsupported or degraded paths explicitly. For Kubernetes work, preserve informer/cache, live fallback, and agent routing.
4. For external or long-running work (Delivery, Docker, virtualization, Agent Runtime), reuse existing durable claim, heartbeat, callback, cancel, retry, timeout, and backfill state machines rather than creating parallel execution paths.
5. When public behavior changes, update `contracts/` first, then affected consumers, docs, permissions, menus, config, and tests.
6. Use `graphify-out/graph.json` for broad ownership questions; refresh only after structural changes settle per `AGENTS.md` without defaulting to `--force`.
7. During inner-loop edits, run `go run ./scripts/check-go-boundaries --git-changed` (and `go run ./scripts/backend-api-map --query|--changed|--probe` when touching routes/handlers/permissions) plus focused package tests; run `make check-boundaries`, `make check-api-map`, and `make complexity-check` before handoff.

## Non-Negotiables

- Module isolation, 4-layer dependency direction (`domain`, `application`, `api`, `repository`), bounded HTTP clients, `exec.CommandContext`, and repository dynamic-SQL ratchets are deterministically enforced by [check-go-boundaries](../../../scripts/check-go-boundaries/main.go) (`make check-boundaries`). Fix root causes behind ports/adapters rather than bypassing checks.
- Keep manual constructor injection with `internal/bootstrap` as the sole composition root. Complete two-phase assembly and typed-nil checks before `Start`; never defer required dependency discovery to runtime assertions, globals, or DI containers.
- Keep `internal/api/routes/router.go` limited to Gin engine setup, global middleware, static assets, and top-level groups. Register domain routes in `routes_<domain>.go`, public/runner/callback routes in `routes_public.go`, and `cfg.Modules.*.Enabled` gates inside each domain registration function.
- Keep `internal/bootstrap/app.go` focused on graph assembly, `lifecycle.go` on startup/shutdown, and seed concerns in focused files (`database_menus.go`, etc.).
- When adding menus, modules, or permissions, update `internal/application/module/service.go` (if module-scoped), domain menu seeds, role permission keys, visible-menu behavior, public docs, and frontend metadata together.
- Do not add routes, entrypoints, or abstractions for unscheduled products without an executable owner.

## Go Hotspot Refactor Rules

- Split large files by stable behavior domains via same-package moves; do not force unrelated file splits before small fixes or mix semantic changes with mechanical moves without contract tests.
- Platform handler REST files stay split by resource domain (`platform_inventory.go`, `platform_workloads.go`, `platform_configuration.go`, `platform_network.go`, `platform_storage.go`, `platform_rbac.go`, `platform_crd_helm.go`, `platform_generic.go`, `platform_observability.go`), with `websocketStreamSession` in `platform_streams.go`.
- Platform resource application files stay split by resource family (`pods.go`, `workloads.go`, `configuration.go`, `rbac.go`, `network.go`, `storage.go`, `crd.go`, `events.go`, `resource_yaml.go`), keeping direct Kubernetes/Helm clients, cache/live fallback, and SPDY transport in `internal/infrastructure/resourcebackend`. Run `go test ./internal/application/resource ./internal/infrastructure/resourcebackend` when touching resource behavior.
- AI Gateway stays split by behavior domain (`manifest.go`, `tools.go`, `policies.go`, `rate_limit_budget.go`, `redaction.go`, `approval.go`, `tokens.go`, `audit.go`, `governance.go`), keeping `service.go` for wiring and constructors.
- Execution-plane changes require focused tests on status transitions, callback token rotation, late-callback rejection, retry, cancel, timeout, artifact persistence, and build/release backfill.
- New transport behavior requires handler tests; stream changes require WebSocket/writer lifecycle tests.

## Platform, Authorization, and Runtime Rules

- List endpoints must honor cluster and namespace scope (`""` means all namespaces for namespaced resources; cluster-scoped resources ignore namespace filters). Prefer backend aggregation over frontend namespace fan-out.
- Agent-mode or optional-runner gaps must report `supported` / `degraded` / `unsupported` from real capability evidence, never silent parity. Normalize Agent Runtime output before public contracts, and route high-risk AI/automation writes through owning approval, permission, audit, and durable-operation flows.
- Module flags (`modules.*.enabled`), visible menus, and permission keys are distinct gates; never hard-code `admin` bypasses instead of using `PermissionResolver`.
- Important reads, writes, and operational actions must record audit logs (and operation logs where established). Never store raw secrets, tokens, kubeconfigs, or unredacted provider payloads in logs, artifacts, or audit details.
- Preserve workspace roots, operation allowlists, callback token rotation on retry, terminal-state idempotency, and child-record backfill (`bundle`, `build`, `deploy`, Docker, virtualization) so records never strand in `queued`/`running`.
- Keep legacy `auth.oidc.*` compatibility intact alongside multi-provider login settings; add new PostgreSQL migrations incrementally under `migrations/postgres/`.

## Read These References When Needed

- `references/go-engineering-standards.md`: mandatory Go construction, DI, transaction, stream, complexity, and test gates.
- `references/architecture.md`: module responsibilities and bootstrap wiring.
- `references/platform-rules.md`: cluster-access behavior, scope semantics, and performance rules.

## Verification entry points

Run `go run ./scripts/check-go-boundaries --git-changed` for inner-loop boundary/footgun checks, [backend-api-map](../../../scripts/backend-api-map/main.go) (`make check-api-map` / `make probe-routes`) for route, permission-catalog, OpenAPI, and Gin/RBAC smoke verification, `make check-boundaries` and [check-module-boundaries.go](../../../scripts/check-module-boundaries.go) for full boundary verification, and `make complexity-check` for touched Go files. [Core CI](../../../.github/workflows/ci.yml) and [release verification](../../../.github/workflows/release.yml) run full race, vet, lint, `govulncheck`, and image gates.

### Plugin runtime version

`make dev-api`, `make build`, and release workflows inject `SOHA_BUILD_VERSION` via `-ldflags="-X github.com/opensoha/soha/internal/application/plugin.currentSohaVersion=<semver>"` (unversioned builds default to `0.1.0`).
