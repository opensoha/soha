# Soha CLI Component Rules

## Scope

These rules own `cli/` in the shared Root source repository (`../AGENTS.md`). `soha` remains an independent Go client and native artifact (`github.com/opensoha/soha/cli`) using `github.com/opensoha/soha/contracts`:

- Never import `soha/internal/**`; internal source builds use Root `go.work` and same-commit `contracts/`, while public SDK qualification runs separately with `GOWORK=off` and no local replacements.
- Keep Cloud-only lifecycle, billing, quota, and operations logic in external `soha-cloud`; keep `@opensoha/cli` a dependency-free checksum-verifying launcher for the native Go binary; install official skills from verified Root `skills/` GitHub Release assets rather than embedding copies.
- Before implementation or substantive review, read [.agents/skills/soha-cli/SKILL.md](../.agents/skills/soha-cli/SKILL.md) (single source for `Run(ctx, args, Runtime)` / `cmd/soha/main.go` I/O boundaries, `0700`/`0600` profile & secret-redaction security rules, and the 6-target / 13-asset GitHub Release + `@opensoha/cli` provenance contract). Skill symlinks provide discovery, not proof of loading.
- Executable sources of truth: Root `../.github/workflows/` (`cli-ci.yml`, `cli-release.yml`), `internal/sohacli/command_metadata.go` (discovery, help, generated `docs/commands.md`, completion), and `contracts/`. When rules and executable workflows diverge, determine which is stale and update both together.

## Change-To-Validation Matrix

| Change | Required focused validation |
| --- | --- |
| Command, flag, help, or completion | `Run` tests, metadata/docs regeneration (`TestCommandDocsFileIsFresh`), completion assertions |
| Profile, login, token refresh, or config | `0700`/`0600` permission, atomic-write, refresh, redaction, and non-interactive tests |
| HTTP or contracts usage | `httptest.Server` request/response tests and `GOWORK=off` (`make test-declared`) compatibility checks |
| MCP, setup, skills, or plugins | stdio/config fixtures, idempotency, `--dry-run`, `--check`, path safety, and integrity tests |
| npm launcher or release download | `npm test`, `npm pack --dry-run`, checksum/cache/tamper tests, and real tagged `npx` smoke |
| Dockerfile, module, CI, or release workflow | focused validation of the changed input; GitHub CLI CI builds the real image |

## Local and GitHub checks

- Run focused tests from `cli/` (`make test` with Root `go.work`, `make test-declared` for `GOWORK=off`), and run `git diff --check` before committing. Collaboration-doc-only edits check metadata, links, and diff without runtime builds.
- When validating against a running local Soha server, install and verify the traceable native binary via `make install-local` and `make smoke-local` (`SMOKE_FLAGS=--check-ai` when AI relay readiness is in scope).
- The [CLI workflow](../.github/workflows/cli-ci.yml) owns tool versions, full tests, race/vet/lint/govulncheck, npm packaging, and the Docker build; the [release workflow](../.github/workflows/cli-release.yml) qualifies and publishes release artifacts.
- Preserve unrelated working-tree edits and generated files (`docs/commands.md`, archives, binaries, caches). Record exact CLI/Core/Contracts revisions and report `PASS`/`FAIL`/`SKIP`/`NOT_RUN` distinctly without weakening assertions or compatibility baselines. Skills and plans do not authorize installation, remote writes, publishing, or merging a pull request.

## Graphify

- 本组件使用[主仓图谱与工作区协作入口](../AGENTS.md#graphify)，图谱位于主仓 `graphify-out/`，不维护组件独立图。
- 结构变化稳定后按主仓入口显式刷新；普通文案、局部样式不自动建图。缺少图谱或工具时查源码并说明缺口，不要求恢复旧仓目录；失败先诊断，不默认 `--force`。
