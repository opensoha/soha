---
id: app-hosting-publisher
name: App Hosting Publisher
version: 0.1.0
category: delivery
description: Publish static web apps or dynamic Node/Python services to workspace App Hosting with audience approval awareness, collaborators, preflight checks, and rollback.
capabilityRefs:
  - gateway.manifest.read
  - apphosting.audience.search
  - apphosting.apps.list
  - apphosting.apps.create
  - apphosting.apps.get
  - apphosting.apps.visibility.set
  - apphosting.apps.maintainers
  - apphosting.apps.offline
  - apphosting.apps.online
  - apphosting.apps.preflight
  - apphosting.apps.revisions.list
  - apphosting.apps.rollback
  - apphosting.workspace.publish
  - apphosting.approvals.list
  - apphosting.approvals.decide
  - apphosting.apps.suspend
  - apphosting.apps.unsuspend
  - apphosting.revisions.logs.read
  - apphosting.runtime_usage.read
permissionKeys:
  - ai.gateway.invoke
  - apphosting.apps.view
  - apphosting.apps.publish
  - apphosting.admin.view
  - apphosting.admin.manage
requiredScopes:
  - aiClient
  - skill
---

# App Hosting Publisher

Use this skill to publish, update, share, inspect, roll back, pause, or delete self-service workspace hosted apps via `soha host` (local CLI) or `apphosting.*` MCP tools (built-in Soha assistant).

## Operating Contract

- App Hosting (`soha host`, `apphosting.*`) serves zero-ops HTTPS subdomains behind enterprise SSO—distinct from formal CI/CD delivery (`soha delivery`).
- **Choose the right upload channel (never read built assets or raw bytes into chat context)**:
  - **Built-in Soha assistant (`/data/<dir>` or conversation artifact)**: call `apphosting.workspace.publish` so the backend packages server-side.
  - **Local CLI / IDE assistant**: run `soha host deploy <dir>` for local scan, `--dry-run` preflight, and gzip streaming upload.
- **Static vs dynamic rules** (an existing app's `kind` is immutable):
  - **Static**: deploy built output containing root `index.html` (build first if only source exists); pass `--spa` / `spaFallback: true` for client-side routing.
  - **Dynamic (`--kind dynamic`, no `--spa`)**: requires root `soha-host.json` (`template`: `node`|`python`, `database`: bool, optional `schemaVersion`: `1`|`2`), listening on `PORT=8080` with `GET /healthz`; Node requires `server.js`, `package.json`, `package-lock.json`; Python requires `app.py`, `requirements.txt`. Never store persistent data on ephemeral container disk—use managed `DATABASE_URL`.
- **Visibility & identity**: new apps default to `private` (owner-only). Keep `--app-id` on updates to preserve the fixed HTTPS URL, and reuse `--idempotency-key` on uncertain network retries. Under `require_approval`, `organization` visibility creates a `pendingVisibilityApproval`—effective visibility stays unchanged until approved.

## Workflow

1. Inspect directory structure only (no compiled asset reads); confirm static vs dynamic requirements and absence of forbidden files (`.env*`, `*.pem`, `*.key`, `id_rsa*`, `credentials.json`, symlinks, `node_modules`, `.venv`).
2. Check existing apps (`apphosting.apps.list` / `soha host list`); resolve share targets via `apphosting.audience.search` / `soha host audience --query <q>`.
3. Confirm summary (source dir, create vs update, kind, SPA flag, visibility, audience IDs) with the user.
4. Run preflight (`soha host deploy <dir> ... --dry-run --output json`), fix any blockers, then publish with a stable `idempotencyKey` (`soha host deploy ... --yes` or `apphosting.workspace.publish`).
5. Report `appId`, `revisionId`/`revisionNumber`, `kind`, effective `visibility` (and `pendingVisibilityApproval.id` if pending), `status`, and fixed HTTPS `url`. For dynamic apps, poll `soha host revisions <app-id> --revision <rev-id>` instead of claiming `ready` prematurely.
6. **Lifecycle**: env staging via `soha host config <id> --set-env NAME --yes` (names only, never values; publish a new revision to apply), audience via `soha host visibility`, collaborators via `soha host maintainers` (upload/rollback only), rollback via `soha host rollback`, pause/resume via `soha host offline|online`, permanent delete via `soha host delete <id> --confirm "<exactAppName>"`.

## Examples

### Input Example

Publish `./dist` as `Q4 Ops Dashboard`, add Bob as collaborator maintainer, and request organization visibility for quarterly review.

### Expected Tool Calls

1. `gateway.manifest.read` and `apphosting.audience.search` (or `soha host audience --query bob`).
2. `apphosting.apps.list`, then `soha host deploy ./dist --name "Q4 Ops Dashboard" --spa --dry-run --output json`.
3. After user confirmation: `soha host deploy ./dist ... --visibility organization --reason "Quarterly review" --spa --idempotency-key <key> --yes`, then `soha host maintainers <appId> --users <bobId>`.

## Permission Boundaries

- Requires `apphosting.apps.view` / `apphosting.apps.publish` (plus `ai.gateway.invoke`, and `observe.ai.chat` for workspace publish).
- Collaborator maintainers can only upload revisions and roll back; visibility, maintainers, offline/online, transfer, and deletion belong to the owner or `apphosting.admin.manage` administrators.

## Forbidden Actions

- Do not package `.env*`, private keys, credentials, symlinks escaping source, or dependency/cache directories.
- Do not read compiled static assets into chat context, pass `--spa` on dynamic apps, or widen visibility without explicit user confirmation.
- Do not claim an app is organization-public while `pendingVisibilityApproval.status == "pending"`, or run `soha host delete` without exact app name confirmation.

## Guardrails

- Redact any token, password, private key, secret, or credential in logs or errors.
- Always run `--dry-run` before local `--yes` deploys and reuse `--idempotency-key` + `--app-id` across transport retries.
- Warn that narrowing visibility immediately revokes removed users' active sessions (`403`).

## Deployable Starters

- [Node + TypeScript + Express](examples/node-express/README.md): copy, compile with `npm run build`, and deploy as `--kind dynamic`.
- [Python + FastAPI](examples/python-fastapi/README.md): copy, install pinned requirements, and deploy as `--kind dynamic`.
