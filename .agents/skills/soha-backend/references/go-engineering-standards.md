# Soha Go Engineering Standards

Apply this reference to production Go changes in `soha`. Repository contracts and CI are authoritative; follow [Effective Go](https://go.dev/doc/effective_go) and applicable `cc-skills-golang` skills (`golang-code-style`, `golang-project-layout`, `golang-testing`, `golang-error-handling`).

## Dependency Direction & Ownership

- Core remains a single-`go.mod` modular monolith alongside standalone `contracts`, `cli`, and `agent` modules. Organize packages by business ownership rather than UI menus; keep `cmd/server` thin (CLI flags, bootstrap call, process exit).
- Layer imports (`domain`, `application`, `api`, `repository`), module isolation, bounded `*http.Client` + `http.NewRequestWithContext`, `exec.CommandContext`, and repository dynamic-SQL ratchets are enforced by [check-go-boundaries](../../../../scripts/check-go-boundaries/main.go) (`go run ./scripts/check-go-boundaries --git-changed` / `make check-boundaries`) plus layer `dependency_boundary_test.go` suites.
- Repository adapters may lock, read, and write within one transaction (`SELECT ... FOR UPDATE`, version checks, lock order) without owning cross-domain policy; never move transaction-local invariants outside the transaction (TOCTOU).
- Keep application-owned transport ports (such as `virtualization/consoleport`) in `internal/application`, provider-specific syntax validation behind runtime validation ports (e.g., Kubernetes label/name syntax in `infrastructure`, capacity/reserved-label policy in `domain`), and direct Kubernetes/Helm/SPDY/cache access in `internal/infrastructure/resourcebackend`.
- Give each model, tool, approval, Native, and personal-environment capability a single runtime owner; extract tool calls from typed plans/checkpoints rather than generic JSON walkers, and return DTOs carrying the actual provider/route receipt.

## Packages, Interfaces, and Manual DI

- Split packages/files only along stable capability boundaries; avoid `utils`, universal repositories, reflection CRUD, or empty wrapper packages.
- Define narrow consumer-owned interfaces (at most 7 methods on handler-consumed capability interfaces unless justified by a cohesive state machine with contract tests) and return concrete types from constructors.
- Preserve manual constructor injection in `internal/bootstrap`. Validate required dependencies and typed-nil interfaces at construction or before `Start`; declare optional capabilities and degraded/unsupported behavior explicitly.

## Idiomatic Construction, Gin, and Streams

- Format with `gofmt`, pass `context.Context` first, bound external calls/reads/queues/goroutines, wrap internal errors with `%w` (`errors.Is`/`errors.As`), map public HTTP errors cleanly, and close/flush resources deterministically.
- Use `crypto/rand` for runtime tokens/keys without breaking documented zero-config defaults; never log secrets, tokens, kubeconfigs, private keys, or unredacted provider errors.
- Keep handlers limited to request binding, principal extraction, application port calls, and DTO mapping. Preserve fail-closed auth (reject duplicate credential headers and generic query access tokens), keep trusted proxies disabled by default, and enforce single-use path-bound stream tickets with strict WebSocket Origin and read/idle timeouts.

## Complexity, Tests, and Build Gates

- Keep production cyclomatic complexity `<= 20` (`make complexity-check`) and function size within `.golangci.yml` limits (`funlen` lines `<= 100`, statements `<= 60`); eliminate duplicated direct/agent branches by routing once through typed capabilities.
- Internal source checks use root `go.work` (`python3 scripts/source-workspace.py check-go`); external declared-dependency checks use `GOWORK=off`. Review `go mod tidy` diffs intentionally.
- Write table-driven subtests covering contracts, boundary rejection, cancellation, terminal states, retry/stale callbacks, and typed-nil assembly; run `go test -race` on concurrency, cache, stream, runner, lease, and lifecycle changes.
- Static boundary checks do not prove authorization, transaction, startup, or protocol semantics—always run the affected module's semantic tests. Stage `web/dist` before `embedassets` builds, and follow `$soha-deploy` for Docker/deployment changes ([Core CI](../../../../.github/workflows/ci.yml), [Core release](../../../../.github/workflows/release.yml)).
