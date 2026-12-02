# Soha Contracts

Shared public contracts for OpenSoha.

The `contracts/` workspace in `opensoha/soha` is the source of truth for schemas consumed across Soha core,
Soha CLI, Soha Agent, Soha Web, Soha App, official skills, connectors, and Soha
Cloud services. Product repositories should depend on generated SDKs, HTTP
APIs, JSON Schemas, or released artifacts from this repository instead of
copying business logic between repos.

## Layout

```text
openapi/soha-api.yaml                 Canonical public Soha HTTP API source
openapi/soha-api.json                 Generated canonical JSON distribution
openapi/spec_generated.go             Embedded Go accessors and version/hash metadata
compat/openapi-0.1.0.snapshot.json    OpenAPI compatibility baseline
examples                              Valid request/response and manifest examples
fixtures                              Valid and invalid contract payloads
capabilities/cluster-capability-matrix.schema.json  Direct/Agent runtime capability matrix
profiles/agent-profile.schema.json    Agent runtime profile manifest
presets/mcp-preset.schema.json        MCP preset manifest
governance/approval-request.schema.json  Approval request and trace contract
governance/audit-log.schema.json      Audit log contract
agent/agent-protocol.schema.json      Runner and agent control-plane protocol
agent/personal-guest-*.schema.json   Personal VM guest binding, enrollment and heartbeat
agent/guest                          Hand-maintained Go guest protocol validators
runner/operation-lifecycle.schema.json  Long-running operation lifecycle events
mcp/gateway-manifest.schema.json      AI Gateway / MCP capability manifest
skills/skill-manifest.schema.json     Official skill front matter contract
plugins/plugin-manifest.schema.json   Plugin and marketplace package manifest
events/event-envelope.schema.json     Shared event envelope contract
auth/token-claims.schema.json         Token/JWT claims contract
auth/permission-catalog.json          Canonical resource/action permission catalog
auth/permission-catalog.schema.json   Permission definition and migration metadata
connectors/connector-event-envelope.schema.json  Connector runtime event batch envelope
network/network-runtime-protocol.schema.json  Network control/runtime message contract
network/network-ingest-event.schema.json  Bounded heartbeat, Accounting and flow event batches
gen/go/sohaapi                        Go SDK types for stable cross-repo contracts
gen/ts/sohaapi                        TypeScript SDK types for stable Web contracts
```

## Boundary Rules

- `soha` remains the open-source core and must run standalone.
- Cloud-only tenant lifecycle, billing, quota, SaaS IAM, and operations
  contracts do not belong here unless they are explicitly public extension
  points.
- Open-source Soha may keep tenant-aware fields, but the default distribution
  uses `tenantId = default` and `workspaceId = default`.
- Public behavior changes should update this repository first, then update
  generated SDKs and consumers.

Personal VM guest messages are an independent protocol. Docker v1 and Network
Control credentials do not authorize it. Enrollment requires a guest-specific
mTLS identity and a short one-time challenge; Core must derive the frozen owner,
assistant, compute generation, data identity and policy. Heartbeats carry no task
execution or readiness grant. Certificate pinning, current authorization, atomic
challenge consumption and sequence persistence belong to the consuming service.
The contracts package alone does not implement guest enrollment or enable VM
personal environments.

## SDK Consumers

Current SDK entry points:

- Go: `github.com/opensoha/soha/contracts/gen/go/sohaapi`
- Go OpenAPI artifact: `github.com/opensoha/soha/contracts/openapi`
- TypeScript: `@opensoha/contracts/gen/ts/sohaapi`
- npm OpenAPI artifacts: `@opensoha/contracts/openapi/soha-api.yaml` and
  `@opensoha/contracts/openapi/soha-api.json`

The current SDK pass covers auth, AI Gateway capability/tool/result types,
runner-facing protocol DTOs, plugin marketplace/install DTOs, public Cloud
extension point DTOs, and AI Gateway token management, audit, approval, and
governance DTOs used by `soha-cli`, `soha-agent`, and `soha-web`.

SDK DTOs are generated from `openapi/soha-api.yaml` with
`openapi-typescript` and `oapi-codegen`:

The public DTO surface also includes Identity applications, providers,
policies, OIDC clients, SAML SP/IdP configuration, MFA challenges, runtime
capabilities, and versioned Outpost agent messages. Sensitive enrollment and
protocol inputs are write-only; response DTOs exclude private keys and raw
SAML assertions.

The `resource` package also provides `PodArgvToolInput` and
`PodExecutionLookupInput` helpers for the closed Gateway Pod execution schemas.
They validate targets, original references and bounded runtime input. They do
not grant execution permission or bypass Gateway approval; the consuming
Gateway must register and enforce the capability. The Go HTTP generator prunes
schemas that are used only by Gateway tools, so these semantic helpers remain
hand-maintained alongside `PodArgvInput`.

```sh
pnpm run generate
pnpm run check:generated
```

`pnpm run check:generated` generates SDK and OpenAPI distribution output in a
temporary directory and compares it to committed files. It must not rewrite
generated files during a freshness check. The Go `openapi` package exposes
copies of both formats plus `Version`, `YAMLSHA256`, and `JSONSHA256`.
The Go `auth` package embeds the canonical permission catalog and exposes its
catalog version, definition hash, and artifact hash. Refresh it with
`pnpm run generate:permissions`; consumers conformance-check their local keys
against this artifact instead of maintaining a second catalog.

The Go client in `gen/go/sohaapi/client.go` intentionally keeps a stable
hand-written method surface while DTOs are generated from OpenAPI. For
`0.1.x`, the supported Go client method surface covers:

- system health and readiness checks;
- public auth discovery, password login, refresh, OIDC code exchange, current
  principal/profile/bootstrap, logout, and stream tickets;
- delivery, Docker, and agent-run claim/status/callback runner APIs;
- Identity Outpost runtime claim, heartbeat, access-check, and event APIs;
- WebAuthn authentication/step-up and administrator MFA revoke/reset APIs;
- AI Gateway audit, approval, governance, token, service-account, and MCP
  capability APIs;
- plugin marketplace, install, enable/disable, upgrade, configuration, and
  manifest APIs.

Other Go consumers should use the generated DTOs directly and keep HTTP
calling code in the consumer until those APIs are promoted into the supported
client surface. Redirect-oriented flows such as OIDC provider redirects should
not use the JSON-only `doJSON` helper until a non-JSON client mode is added.

The Go generator and generated DTO checks run with Go 1.27.4 in CI.

## Validation

Run:

```sh
pnpm test
```

The validation gate checks generated SDK freshness, JSON schema syntax,
valid and invalid JSON Schema fixtures, valid and invalid OpenAPI DTO
fixtures, request/response and manifest examples, OpenAPI structure and
operation ID uniqueness, version synchronization, OpenAPI lint rules,
breaking-change compatibility against the checked-in baseline, TypeScript
type declarations, and Go compilation for the generated SDK package.

OpenAPI fixture directories are discovered automatically; registered required directories
must still exist. Put every JSON fixture in `valid/` or `invalid/`, with at least
one of each. The validation gate rejects misplaced or unrecognized entries.

Useful focused checks:

```sh
pnpm run check:version-sync
pnpm run validate
pnpm run lint:openapi
pnpm run check:openapi-breaking
pnpm run check:openapi-loose-boundaries
pnpm run check:json-schema-compat
pnpm run release:artifacts
pnpm run release:verify dist/release/opensoha-contracts-0.1.0.tgz
```

When intentionally establishing a new OpenAPI compatibility baseline, update
the snapshot with:

```sh
pnpm run check:openapi-breaking:update
```

Do not update the baseline just to silence an unexpected breaking-change
failure.

## Same-repository source workspace

Install once from the repository root with `pnpm install --frozen-lockfile`; the root `pnpm-lock.yaml`
is the only installation input for `contracts/` and `web/`. Run component scripts
with `pnpm --filter @opensoha/contracts run <script>`, or from `contracts/` after that install.
Public Go module and npm package identities remain unchanged during this transition.

```sh
pnpm --filter @opensoha/contracts run check:consumers --internal-source --out /path/to/internal-source.json
```

This checks Core, CLI and Agent with the exact root `go.work`, Web through the
local pnpm workspace SDK link, and Skills against the same-source schemas. It does
not install packages, rewrite manifests or prove that an SDK version has been published. Reports label this `internal-source`
and bind the source revision plus workspace input digests. Use `--consumer <name>`
to select one of those five consumers; `--declared` cannot be combined with this mode.
The executable workflow is [root Contracts CI](../.github/workflows/contracts-ci.yml).
Nested legacy publishing workflows are inert. Root owns publishing; completed
legacy retirement is recorded in the Root `.github/legacy-retirement.json` manifest.

## Consumer Matrix

Network runtime schemas and network-access DTOs require `0.1.17` or later;
they are absent from npm `0.1.16` and Go `v0.1.15`. For unpublished changes,
use the local consumer matrix below: it packs this checkout for Web/App and
supplies an isolated Go workspace. After publishing, update consumer versions
and lockfiles and verify them without the local override.

The compatibility gate retains declared checks for all six pinned consumers. Candidate
checks use the following sources; the historical consumer ID alone does not identify
the checked-out source or guarantee unchanged legacy Go imports accept the new SDK.

| Consumers | Declared report | Candidate report |
| --- | --- | --- |
| Core, CLI, Agent | Pinned external source and original SDK (`declared`) | Migrated Root source and same-commit SDK (`internal-source`) |
| Web, App, Skills | Pinned external source and original dependencies (`declared`) | Same pinned external source with candidate SDK/schemas (`candidate-source`) |

The separate five-consumer `internal-source` job checks Core/Web/CLI/Agent/Skills
together. Neither its result nor the Go candidate rows prove that a fixed legacy
Go consumer can upgrade to the new module identity without changing imports.
Place pinned external checkouts outside the source pnpm workspace and set
`SOHA_CONSUMER_ROOT` for external checks.
The reviewed commit pins remain unchanged. Core, Web, CLI, Agent and Skills are
checked out from Root, with historical commits retained under `archive/consumer/`
refs; App remains in `opensoha/soha-app`. This is still an external historical
checkout, not a substitution with the current same-source component.

For declared Go checks, use `--declared --archived-declared-sdk`. The fixed legacy
SDK's original `.zip`, `.mod` and `.info` are preserved in Root
`.github/legacy-goproxy`, verified against `.github/legacy-go-sdk.json`, and served
through a file proxy. Its module path, version, `go.sum`/sumdb identity and
`GOWORK=off` remain unchanged; no `replace` or candidate source is used. Missing,
changed or unarchived versions fail before Go can fall back to a deleted source.
External candidate checks require an explicitly prepared, isolated checkout group.
The checker's default lookup is the parent of `contracts/` (the source Root), not an
automatic checkout or a request to restore deleted repositories. Without `--require-all`,
missing consumers may be skipped, so that invocation is not complete matrix evidence.
The following component commands run from `contracts/`; CI sets `SOHA_CONSUMER_ROOT`
to its isolated checkout group and uses the strict form:

```sh
env -u SOHA_CONSUMER_ROOT pnpm run check:consumers --internal-source --consumer soha --require-all
pnpm run check:consumers --consumer soha-web --require-all
pnpm run check:consumers --consumer soha-app --require-all
env -u SOHA_CONSUMER_ROOT pnpm run check:consumers --internal-source --consumer soha-cli --require-all
env -u SOHA_CONSUMER_ROOT pnpm run check:consumers --internal-source --consumer soha-agent --require-all
pnpm run check:consumers --consumer soha-skills --require-all
```

Local external Go candidate checks use a temporary `go.work` and require a consumer
that already imports the candidate module identity; they do not migrate legacy imports.
CI instead uses migrated Root Core/CLI/Agent with `--internal-source`. For npm
consumers, the checker packs this checkout, temporarily
resolves the SDK tarball into `package.json` and `package-lock.json` with
`npm install --package-lock-only --ignore-scripts`, then runs `npm ci` and the
consumer build. Both files are restored byte-for-byte on success or failure.
Run against an exclusively owned staging checkout or reserve dependency installation
and builds in the selected worktrees for the duration of the check. Installation
changes `node_modules` and builds produce the consumer's normal output.

`SOHA_CONSUMER_ROOT` selects an explicit isolated checkout group outside source Root, including local
candidate worktrees with uncommitted source. For example:

```sh
SOHA_CONSUMER_ROOT=/path/to/candidate-group pnpm run check:consumers --require-all --out /path/to/evidence/candidate-consumers.json
```

Reports identify the contracts and consumer HEADs plus SHA-256 hashes of modified,
staged, deleted and untracked source files; failures are recorded and return a
nonzero exit status after the selected matrix finishes. The source hashes identify
worktree contents, not a release artifact. Keep the candidate stable throughout the
run. `--dry-run` inspects discovery and commands without running consumer builds.
`--declared` separately checks the consumer's original SDK dependency without
source substitution. Neither candidate worktree checks nor declared checks change
the fixed revision selection in CI or prove that unpublished packages are released.

Bind a clean candidate checkout to its full, lowercase Contracts commit SHA:

```sh
SOHA_CONSUMER_ROOT=/path/to/owned-consumers pnpm run check:consumers --require-all --contracts-sha <40-character-sha> --out /path/to/evidence/candidate.json
```

For an uncommitted candidate, first inspect `contractsRevision.sourceHash` in a
`--dry-run --out /path/to/evidence/discovery.json` report, then pass both
`--contracts-sha <40-character-sha>` and `--contracts-source-hash <64-character-sha256>`.
The digest binds the recorded HEAD and changed/untracked source hashes, including
deletions, entry types and normalized Git executable modes. Symlinks hash their link
text without following external targets. A SHA alone requires a clean source checkout. Mismatched identities fail
before any consumer command and are recorded in the output report. Store reports
outside the source checkout and keep both inputs stable during execution.
Dry-run reports have `status: "dry-run"`; they are discovery evidence, never a passed
build. Omitted identity flags retain the existing local discovery behavior.

The `contracts-ci` workflow can validate an explicit unpublished candidate without
moving consumer pins or publishing anything:

```sh
gh workflow run contracts-ci.yml --repo opensoha/soha --ref <workflow-ref> -f contracts_sha=<40-character-sha> -f consumer_mode=pinned
```

Use a workflow revision and candidate containing this validation interface. The
optional `contracts_sha` accepts only a full commit SHA; leaving it empty selects
the workflow event's SHA, never a floating Contracts branch. Both verification and
consumer jobs check out that SHA. CI retains the fixed consumer revision manifest
and currently exposes only `consumer_mode=pinned`. Each consumer job runs declared
dependencies and its candidate source separately, using the modes in the table
above: a declared failure still permits the candidate diagnostic, while either
failure keeps the job failed. Step outcomes, the actual candidate mode in the summary, and
separate `declared.json`/`candidate.json` artifacts remain visible. Report merging
requires the correct dependency mode for each consumer; filenames do not define
the mode. Setup failure or cancellation cannot count as a passed consumer run. This workflow has read-only
repository permissions and does not load release secrets.

Candidate source validation proves that exact source combination only. Declared
validation tests the consumer's own dependency/lockfile. Published-package acceptance
still requires checking the actual registry/proxy artifacts after publication.

## Execution task callback credentials

`ExecutionTask.callbackToken` is a callback capability, not ordinary task-view data.
Normal task list/get and application, environment, runtime and release-board read
views return the fixed non-secret string `[redacted]` when a callback is configured.
This preserves the existing SDK string shape and configured-callback presence
signal; the marker cannot be submitted as a callback credential. Historical empty
values remain empty. Only authenticated runner claim/status paths return the real
credential needed by that runner. Internal execution and callback validation keep
the original value; task-view or configuration-secret read permission does not
grant it.

This documents the security projection within the existing v0.1.26 field shape.
It adds no schema fields or SDK types and does not change the runner protocol.
Clients must obtain runner credentials through the authorized runner flow rather
than copying them from a user-facing task read.

## Compatibility Policy

See [COMPATIBILITY.md](./COMPATIBILITY.md) for the versioning, compatibility,
fixture, baseline, and consumer adoption rules. In short, `0.1.x` changes may
add optional contract surface but must not remove existing public operations,
rename operation IDs, remove existing response statuses, remove schema
properties, add required request properties, or remove enum values.

## Release Shape

The TypeScript package name remains `@opensoha/contracts`. The Go module is
`github.com/opensoha/soha/contracts`, with the client in `gen/go/sohaapi`.
Source metadata identifies `https://github.com/opensoha/soha`, directory
`contracts`. SDK release tags use `contracts/v<package.json version>`; Root
`v*` tags belong to Core and are ignored by the SDK version-sync gate.

Root `contracts/v0.2.0` and `@opensoha/contracts@0.2.0` were published during B5.
Historical fixed consumers retain their original module identity through the
archived exact SDK mirror above. Legacy repository URLs may stop resolving after
their deletion; new consumers use `github.com/opensoha/soha/contracts`. Retiring
those repositories does not publish another SDK version.

From the Root workspace, prepare and verify local artifacts with:

```sh
pnpm --filter @opensoha/contracts run check:version-sync
pnpm --filter @opensoha/contracts run release:artifacts
pnpm --filter @opensoha/contracts run release:verify dist/release/opensoha-contracts-0.2.0.tgz
```

The verify argument is relative to `contracts/`. Artifact preparation writes an npm tarball, checksums, a release
manifest, a CycloneDX SBOM and an expected provenance policy. Verification checks
the tarball, package repository/directory, Go module identity, exported entries,
OpenAPI hashes, SBOM and policy checksums, and any supplied consumer matrix.
These checks prove local source/package consistency only.

The expected SDK publisher is Root `.github/workflows/contracts-release.yml`,
with the `contracts/v*` tag route and protected `release-contracts` environment.
It uses OIDC trusted publishing and retains human npm 2FA stage approval. Enable
the publisher only after the legacy publishers are disabled and drained;
original component workflow definitions remain in Git history, while Root
`.github/workflows/release.yml` belongs to Core. A local provenance
policy neither attests the package nor proves that this publisher exists.
Actual registry provenance, source revision, npm availability and Go proxy/tag
availability remain separate B5 release qualifications.

Internal source development uses the root pnpm workspace and `go.work`. External
consumers must adopt the new namespace through a real version after its public
release is verified; a local source replacement is not public availability proof.
For `0.2.0`, migrate Go imports from `github.com/opensoha/soha-contracts` to
`github.com/opensoha/soha/contracts` and pin `v0.2.0` only after public verification.
The npm name stays `@opensoha/contracts`; the schema compatibility baseline and
historical consumer revision pins remain unchanged.

## License

This repository is licensed under the Apache License 2.0. See
[LICENSE](./LICENSE) for the full license text.

### Workbench model preferences

`WorkbenchSendMessageStreamRequest.modelPreferences` selects a public model and
an optional `auto`, `low`, `medium`, or `high` reasoning effort for internal general
chat. Preferences persist in session metadata when a message is sent; an empty
public model follows the global default. External agents and analysis modes manage
their own models. The workbench catalog exposes only permitted public model names.

Gateway routes may declare `metadata.reasoningEfforts: ["low", "medium", "high"]`
(or a supported subset). Only OpenAI-wire routes without protocol conversion expose
these levels; every eligible fallback must support a level for it to be offered.
Unknown capabilities offer automatic reasoning only. Explicit supported efforts map
to `reasoning_effort` for chat completions and `reasoning.effort` for Responses.

### Shared native Helm task adapter

`helmrelease/runtime` applies the versioned Helm execution contract through Helm 4.
Both core Direct and the standalone Agent supply their own authorized action configuration;
queueing, approvals, secret resolution and chart downloads remain outside this package.
SDK-only consumers need not import this optional package. Its native revision and recovery
checks are tested once for both execution modes.

Agent-local authenticated POST endpoints `/api/v1/platform/helm/delivery/prepare`,
`/api/v1/platform/helm/delivery/preflight` and `/api/v1/platform/helm/delivery/observe` accept `HelmExecutionTaskPayload` and return a
`data` envelope with the prepared payload or `HelmExecutionTaskResult`, respectively.
They enforce the configured cluster identity and are read-only; `apply` is accepted
only by the claimed-task runner. Confidential requests are bounded to 8 MiB,
rendered manifests plus hooks to 2 MiB and values to 1 MiB, and are never logged.

### Controller-aware Agent execution

Manifest tasks emitted by the controller-aware Core use `manifest_agent_v3.<clusterId>` and require the Agent summary capability `manifest.execution.v3`. New Agents also accept legacy `manifest_agent.<clusterId>` and `manifest_agent_v2.<clusterId>` tasks using the protected executor. Old Agents cannot claim the new provider kind; capability checks alone are not a substitute for this claim boundary during rolling upgrades.

Plan-bound Manifest tasks additionally use `manifest_delivery_v1.<existingProvider>` and require `manifest.delivery-admission.v1`. Core validates the durable private operation and current Plan authority on every claim, then supplies `X-Soha-Manifest-Admission-Version: 1` in that claim response. Agent runners must reject a protected task without that exact response confirmation, including when polling an older Core with general runner credentials. A payload or a later task read is not admission proof. Direct providers remain local-only; protected Agent providers require the cluster Agent token. No fallback to an older provider is permitted. Known old application Plan tasks with `fieldManager` beginning `opensoha-manifest/` or a nonempty `initializationPlanId` are rejected on legacy providers, even with a header. These markers only deny execution; they never reconstruct or authorize Plan identity. Existing initialization and root-CR identity rules still apply to the underlying provider. These wire additions use existing SDK task and HTTP client APIs and remain source-compatible with SDK v0.1.26.


Native YAML/CR writes and workload restart, scale, rollback and image changes use the existing request/response bodies under `/api/v1/platform/ownership-v2`, with the original route suffix. This endpoint family guarantees live external-owner checks for Operator, Argo CD, and Argo Rollouts resources and optimistic identity fencing; ownership conflicts return HTTP 409. Core must not fall back to older mutations after 404/405. Reads retain their existing routes.

`resource/runtime` implements bounded WorkloadCronJob, Argo CD, and Argo Rollouts adapters shared by Direct and Agent. The frozen inventory, operation identity, current generation, resource UID/version, and child-resource evidence determine completion. Blue-green and Traefik canary delivery observe native Service revisions, weights, and complete AnalysisRun metric windows. Promotion only releases manual pauses; analysis failure and cancellation require confirmed stable traffic. Restoring desired configuration uses a new governed operation. Other CRs and traffic plugins are not inferred as supported from a generic Ready condition.
