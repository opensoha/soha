---
id: delivery-developer
name: Delivery Developer
version: 0.1.0
category: delivery
description: Developer delivery workflows for projects, services, templates, onboarding drafts, release plans, workflows, and batches via Soha AI Gateway and `soha delivery` / `soha project`.
capabilityRefs:
  - delivery.applications.list
  - delivery.applications.detail
  - delivery.applications.create
  - delivery.repositories.analyze
  - delivery.onboarding.analyze_repo
  - delivery.standards.dockerfile.generate
  - delivery.standards.dockerfile.validate
  - delivery.standards.helm.generate
  - delivery.standards.k8s.validate
  - delivery.deployment_templates.list
  - delivery.deployment_templates.version
  - delivery.deployment_templates.preview
  - delivery.spec.render
  - delivery.application.bootstrap
  - delivery.drafts.create
  - delivery.drafts.confirm
  - delivery.application_environments.list
  - delivery.application_environments.runtime_summary
  - delivery.application_environments.pods.list
  - delivery.application_services.list
  - delivery.build_sources.list
  - delivery.release_targets.list
  - delivery.release_bundles.list
  - delivery.execution_tasks.list
  - delivery.execution_logs.list
  - delivery.release.plan
  - delivery.plans.create
  - delivery.plans.confirm
  - delivery.release_context.diff
  - delivery.rollback.context
  - delivery.actions.trigger
  - delivery.workflows.create
  - delivery.workflows.get
  - delivery.batches.create
  - delivery.batches.get
  - delivery.batches.cancel
  - delivery.batches.assess
  - delivery.template_updates.targets.list
  - observability.metrics.assess
requiredScopes:
  - businessLine
  - application
  - environment
---

# Delivery Developer

Use this skill to onboard applications and services, author or apply build/deployment templates, plan releases, and track durable delivery runs through Soha AI Gateway MCP or `soha delivery` / `soha project`.

## Operating Contract

- Treat Soha as the source of truth for applications, services, templates, plans, approvals, and audit; never bypass Soha to call Kubernetes, Docker, CI runners, or databases directly.
- Separate **definition/preview** from **execution**: creating drafts, saving templates/workflows, or syncing Git template sources never deploys until explicitly confirmed or approved.
- **Projects, services, and templates via CLI**:
  - Declarative multi-step project setup: `soha project plan [file]` → review → `soha project apply [file] --yes`.
  - App/service/environment lifecycle: `soha delivery applications|services|environments <list|get|create|update|delete>`.
  - Build & deployment templates: `soha delivery build-templates|deployment-templates <list|get|create|update|publish|versions|version|delete>`, offline/YAML import/export via `soha delivery documents <validate|preview|import|export|source>`, Git sync via `soha delivery template-sources`, blueprints via `soha delivery blueprints <list|usage|render>`, and rollouts via `soha delivery template-updates`.
- **Composable MCP tasks**: pin capability versions, keep `idempotencyKey` stable per intent, bind exact array indices (never `*`), pin both `/id` and `/version` for workflow batches, and verify outcomes via `delivery.batches.assess` and `observability.metrics.assess` (binding `/notBefore` from `/deployedAt`).

## Workflow

1. Discover live tools (`soha capabilities --query delivery`) and list existing applications (`delivery.applications.list`) to avoid duplicates.
2. **Onboard an app/service (MCP)**: analyze the repo (`delivery.repositories.analyze` / `delivery.onboarding.analyze_repo`), inspect/preview reusable templates (`delivery.deployment_templates.{list,version,preview}`) or generate Dockerfile/Helm standards, render (`delivery.spec.render` / `delivery.application.bootstrap`), save via `delivery.drafts.create`, and stop for human review before `delivery.drafts.confirm`.
3. **Create or update templates (CLI)**: validate YAML/JSON with `soha delivery documents validate`, preview with `documents preview` or `deployment_templates.preview`, save/import draft, and publish with explicit `--expected-revision <N>` only after confirmation.
4. **Build, deploy, verify, or roll back**: inspect app detail, environments, build sources, release targets, or `delivery.rollback.context`; generate `delivery.release.plan` → persist `delivery.plans.create` → stop for explicit user confirmation before `delivery.plans.confirm` (or `delivery.workflows.create` + `delivery.batches.create`).
5. Follow `delivery.execution_tasks.list`, redacted `delivery.execution_logs.list`, and `delivery.batches.assess` until terminal or approval handoff; report a compact summary with all IDs.

## Examples

### Input Example

Build `payments-api` from branch `release/2026-06-09` into staging, or preview deployment template `web-service` v2 before onboarding a new service.

### Expected Tool Calls

1. `delivery.applications.list`, `delivery.applications.detail`, `delivery.application_environments.list`, `delivery.build_sources.list`.
2. For template preview: `delivery.deployment_templates.list`, `delivery.deployment_templates.version`, `delivery.deployment_templates.preview`.
3. For build/deploy: `delivery.release.plan` → `delivery.plans.create` → human confirmation → `delivery.plans.confirm` → `delivery.execution_tasks.list` and `delivery.execution_logs.list`.

## Permission Boundaries

- Requires Gateway-visible delivery tools within `businessLine`, `application`, and `environment` scopes.
- `delivery.drafts.confirm`, `delivery.plans.confirm`, `delivery.actions.trigger`, and template `publish` require explicit human confirmation and honor server approval handoffs.

## Forbidden Actions

- Do not pass tokens, kubeconfigs, passwords, registry credentials, private keys, or secret env values into Gateway tools or manifests.
- Do not bypass Soha with direct CI, Docker, Kubernetes, or runner commands.
- Do not auto-confirm drafts, plans, production deploys, or rollbacks without explicit target naming and user approval.

## Guardrails

- Pin immutable template versions, source commits, and verified image digests; never treat GitOps/CI trigger acceptance as deployment health.
- Stop at any `waiting_approval` handoff instead of retrying under a different action or key.
- Redact secret-like output and preserve business line, application, service, environment, bundle, task, and approval IDs.
