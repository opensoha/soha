---
name: soha
description: Use when an AI agent needs to discover and use governed Soha capabilities across projects, delivery templates, App Hosting, Kubernetes, compute, Docker, network access, observability, and AI governance via Soha MCP or `soha` CLI.
---

# Soha

Use Soha as the control plane for governed platform operations. Prefer the configured Soha MCP server; use the `soha` CLI for setup, diagnostics, local bundle uploads (`soha host`), or explicit CLI automation.

## Connect

1. Inspect state with `soha version --json`, `soha profile list`, and `soha context show`.
2. Configure the client with `soha setup --client <client> --mode both` (default user scope; add `--scope project` only for repo-owned config, and `--base-url <url>` only for self-hosted deployments).
3. If `soha` is missing, bootstrap with `npx -y @opensoha/cli@latest setup --client <client> --mode both` (fall back to the native release binary if npm returns `E404`).
4. Verify with `soha setup --client <client> --check`. Manage skills with `soha skill status|update|rollback` (never invent `--skills-version`).
5. Never ask for tokens in chat—ask the user to run `soha login` (or `soha login --governed-ai --ai-client-id <client> --skill-id <skill>`, adding `--device-code --no-browser --credential-store file` on headless Linux) or set `SOHA_TOKEN` (PAT `soha_pat_` / SAT `soha_sat_`) outside the conversation.

## Discover

1. Treat the live MCP tool list as authoritative; do not infer tool availability from CLI help or static catalogs.
2. Via CLI, run `soha capabilities --output names`, then `soha capabilities --output inputs` (or `--query <intent> --output json`) before unfamiliar calls; use `soha diagnose --tool <name>` to inspect scope/approval requirements.
3. Read `references/skills/index.json` and the matching skill under `references/skills/` before running a domain workflow (start with `delivery-developer.md` for projects, services, templates, and CI/CD delivery).

## CLI Quick Map

Always run `soha <group> --help` to confirm flags on the installed binary. Pass `--profile` for self-hosted automation and prefer `--output json|yaml` (note: `soha host` commands support `--output text|json`).

| Domain | Commands | Notes |
| --- | --- | --- |
| **Projects & Templates** | `soha project <plan\|apply> [file]`, `soha delivery build-templates\|deployment-templates <list\|get\|create\|update\|publish\|versions\|version\|delete>`, `soha delivery documents <validate\|preview\|import\|export\|source>`, `soha delivery template-sources\|template-updates\|blueprints` | Validate YAML/JSON offline first; `publish` requires `--expected-revision <N>`. Saving/syncing templates never deploys. |
| **Apps, Services & CI/CD** | `soha delivery applications\|services\|environments\|environment-catalog\|manifests\|manifest-bindings\|manifest-deployments\|workflows\|plans\|batches\|executions\|tasks\|triggers` | `executions trigger` requires `idempotencyKey`; recover lost replies via `executions request <key>` without minting a new key. |
| **App Hosting** | `soha host <deploy\|list\|get\|config\|revisions\|rollback\|visibility\|maintainers\|offline\|online\|delete\|audience\|settings\|approvals\|suspend\|unsuspend\|transfer\|logs\|runtime-usage\|portal>` | Always run `deploy --dry-run` locally first; default visibility is `private`; dynamic apps omit `--spa`. |
| **Kubernetes** | `soha k8s <clusters\|namespaces\|overview\|workloads\|pods\|resources\|rollout\|events\|logs\|tls-certs\|finops\|create>` | Preserve reviewed UID + `resourceVersion` for changes; keep `k8s-sre` strictly read-only. |
| **Compute & Docker** | `soha compute <overview\|providers\|resources\|vms\|tasks\|capacity>`, `soha docker <hosts\|projects\|services\|tasks\|logs\|volumes\|files>` | Plan before triggering changes; retain request key and task ID. |
| **Observe & Logs** | `soha observe <...\|oncall>`, `soha logs <query\|tail>` | Covers alerts, rules, healing, notifications, on-call schedules/escalations/resolve/tasks, and logs. |
| **Network Access** | `soha network-access <vpn\|onboarding\|response\|proxy-instances\|sites\|gateways\|radius-pools>` | Supports `mihomo` and `external` proxy engines only; never echo enrollment tokens or RADIUS secrets. |
| **Access & Governance** | `soha access <users\|roles\|teams\|policies\|permissions\|snapshot>`, `soha directory`, `soha approval`, `soha audit`, `soha governance status`, `soha token`, `soha service-account`, `soha auth` | Respect recent-session MFA and pagination; keep access exports out of chat. |
| **AI, Portal, Plugins, Backups** | `soha ai <chat\|assistant\|mesh\|runs\|task\|inspection\|evaluation\|memory>`, `soha knowledge`, `soha portal <inbox\|onboarding>`, `soha plugin`, `soha backup` | Covers Heya Assistant Mesh, shared goal tasks, inspections, RAG knowledge, Portal Inbox, signed plugins, and encrypted backups. |

- **Non-CLI / Non-MCP boundary**: interactive 3D visualization (**3D Space Map**, `/space`) is Web-only and intentionally not exposed via CLI or MCP.
- **Interactive UI**: `soha tui` is for humans; AI agents use structured CLI commands or MCP. `--yes` confirms local prompts only—it never grants server permissions or approvals.
- **Governed credentials**: prefer `soha mcp --require-governed` or `soha tool call` with a `gateway_only` CLI session or `gateway_only` PAT/SAT bound to the AI client and skill; never switch to a broad personal profile to bypass a governed rejection.

## Capabilities, Shared Goal Tasks, And Inspections

1. **Pin versions & idempotency**: read `version`, `execution.mode`, `execution.idempotencyKeyField`, and `execution.checks` (`availability`, `precondition`, `verification`). Pass `--capability-version <v>` on saved CLI calls; reuse the exact `idempotencyKey` only for identical retries (never mint a new key to escape an `unknown` result).
2. **Track async tasks & approvals**: stop on `pending_approval` and follow the returned approval ID. Poll returned `task.statusCall` with bounded intervals/deadlines; a local timeout never cancels a server task, and terminal completion alone does not prove app health or URL reachability.
3. **Multi-step Shared Goal Tasks (`soha ai task` / `soha.tasks.*`)**: build a `CapabilityTaskInput` with stable `idempotencyKey`, versioned idempotent `plan.steps`, `dependsOn`/`bindings`, and `verificationSteps` → validate via `soha ai task validate` (`soha.plans.validate`) → submit via `soha ai task create --yes` (`soha.tasks.create`) → monitor via `get`/`wait` (or `/ai-workbench/tasks?taskId=<id>`) → revise paused/terminal plans via `resume` with `expectedVersion` → stop via `cancel`. Judge success from `assessment` (`satisfied` vs `unsatisfied` vs `inconclusive`).
4. **Registered Inspections (`soha ai inspection` / `soha.inspections.*`)**: use only for explicitly authorized recurring schedules or internal alert triggers. Prepare with `enabled: false`, keep explicit stable IDs and `expectedRevision` on updates, use `run --idempotency-key --expected-revision` for manual triggers, follow `handed_off` receipts via `report.capabilityTaskId`, and disable (do not delete) registrations with audit history.

## Use Secrets

1. Never ask for or place secret values in chat, tool inputs, plans, manifests, or logs; direct users to hidden-input `soha secret` commands or the Web Secret Store.
2. Discover references via `soha secret list` using `[A-Z_][A-Z0-9_]*` aliases and `soha://secrets/{id}` (or `/versions/{v}`).
3. Pass secret maps via `_sohaSecretRefs` in MCP calls or repeated `--secret-ref ALIAS=soha://secrets/{id}` in `soha tool call`, keeping identical references between plan and execution.

## Create An Application Service

1. Check existing apps (`delivery.applications.list` or `soha delivery applications list`) to avoid duplicates.
2. Collect only non-secret metadata (name, key, business line, owner, repo, language, services, build source, environments, release targets, template choice).
3. Inspect existing templates (`delivery.deployment_templates.{list,version,preview}` or `soha delivery build-templates|deployment-templates list`) or analyze the repo (`delivery.onboarding.analyze_repo`) and generate/validate Dockerfile or Helm standards.
4. Render or bootstrap (`delivery.spec.render` / `delivery.application.bootstrap` or `soha project plan`), save a `DeliveryDraft` (`delivery.drafts.create`), and stop for explicit user confirmation.
5. Confirm only after approval (`delivery.drafts.confirm` or `soha project apply --yes`) and preserve all returned application, service, environment, and target IDs.

## Publish Or Update

1. Read app detail, services, environment bindings, build sources, release targets, and current release/rollback context.
2. Create a reviewed `DeliveryPlan` (`delivery.release.plan` → `delivery.plans.create`), stating target environment, branch/commit, bundle, diff, risks, and approval gates.
3. Confirm (`delivery.plans.confirm`) only after explicit approval; stop on any approval handoff.
4. Track execution tasks, redacted logs, artifacts, and `delivery.batches.assess` / `observability.metrics.assess` until terminal.

## Guardrails

- Never bypass Soha with direct `kubectl`, Docker, CI, runner, database, or cloud provider commands.
- Never request, store, or print access tokens, passwords, private keys, kubeconfigs, registry credentials, or raw secrets.
- Never invent tool names, IDs, schemas, permissions, or verified outcomes; report gaps and pending approvals separately.
- Never mutate merely because a tool is visible; honor preview, confirmation, approval, and audit boundaries.
- Preserve explicit business line, application, service, environment, bundle, task, and approval IDs in handoffs.
