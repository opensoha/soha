---
name: soha-frontend
description: Implement or review React and Ant Design UI, routing, data ownership, themes, and loading boundaries in Root web/. Public API contracts belong to Root contracts/.
---

# Soha Frontend

Read [Root rules](../../../AGENTS.md) and [Web rules](../../../web/AGENTS.md). Source paths/commands below are relative to `web/`; install from Root with shared lockfile or run scripts with `--workspace web`.

## Workflow

1. Read the task and affected code, callers, styles, and tests. Classify scope: maintenance stays local; only explicitly authorized redesign may reorganize shell, layout, hierarchy, and composition.
2. Load [soha-design](../soha-design/SKILL.md) and [web/DESIGN.md](../../../web/DESIGN.md) (authoritative visual, six-pane floating-card, and `src/theme/app-theme.ts` token specification), plus [theme-system.md](./references/theme-system.md) and [architecture-development.md](./references/architecture-development.md).
3. Preserve API, permissions, state, and engine lifecycles; apply [interaction-feedback.md](../soha-design/references/interaction-feedback.md) at the true API/Query owner and verify page integration.
4. Reuse or adapt mature controls (`antd` skill/CLI before writing component APIs; never pin patch versions here). Maintenance must not expand into an unsolicited redesign; authorized redesign must not shrink into token tweaks because a legacy management template exists.
5. Take scope from the user and selected plan—never a fixed pilot domain. After acceptance, extract proven reuse and roll out complete business chains rather than bulk-replacing controls.
6. Track verified progress and evidence in the initiative's single plan; no parallel planning system.
7. Use Graphify CLI (`graphify importers|callers|explain <target> --graph graphify-out/graph.json`) for cross-module impact without reading the JSON directly; use direct search for ordinary lookups and skip graph refresh for styling/docs.

## Boundaries

- Business modules live in `src/features/<domain>/<capability>/`; promote shared code only on concrete reuse.
- Feature manifests + central registry own routes (`src/routes/index.tsx` shells only); lazy-load editors, charts, graphs, and terminals from their visible leaf.
- `src/services/api-client.ts` owns HTTP transport; feature `api.ts`/Query/Mutation modules own endpoints, keys, caching, and invalidation—no page bypasses or cross-feature private deep imports. TanStack Query owns server state; Zustand owns persistent UI context.
- Single app-level `ConfigProvider` in `src/main.tsx`; `src/theme/app-theme.ts` owns tokens.
- Shell structure follows the full floating-card six-pane grid in `web/DESIGN.md` (`src/layouts/app-layout.tsx`, `src/layouts/dual-rail-sidebar.tsx`, declarative `<SplitInspector>` via `SplitCardDrawerHost`, `RealtimeSessionDockProvider`): uniform `100%` opaque `--soha-paper` surface with zero `backdrop-filter: blur` across all visible top-level panes, imperative `openSplitCard`/`closeSplitCard` removed, reserved Pane 6 far-right `54px` utility rail (`0px` / unmounted until enabled; deduct width + gap when budgeting Pane 5 auto-dock thresholds), and `.is-immersive-fullscreen` hiding Panes 1, 2, and future Pane 6 with `Esc` priority.
- Import feedback from `components/request-feedback`, `utils/query-feedback`, `components/use-operation-mutation`, and `utils/notification-placement` (unified top-center `top` placement at `top: 12`, `maxCount: 2`, `stack: false`, `320px` compact width with `10px 12px` padding, collapsed diagnostics, route-change cleanup, and per-cluster coalescing); never invent a duplicate notification policy.
- Separate page composition, query logic, and table behavior. Reuse `AdminTable` over Antd `Table` (`ManagementDataPage` only when fitting); use `StatusTag`, `MetadataTag`, and `BooleanTag` (ordinary specs/IDs stay text).
- Preserve auth, confirmations, loading/error/permission states, keyboard access, and text labels alongside color; never expose provider credentials in browser config.
- Keep DTO, Query/Mutation ownership, path/route ID/`menuId`/`iconKey`, professional engines, React/Vite/TypeScript, and `antd` 6 intact (no dependency swap without separate authorization; hyphenated paths are not defects).
- Avoid repeating navigation collection names as large visible content headings while keeping accessible headings.
- Comments: only machine directives (`@vitest-environment`, test-only `@ts-expect-error`), `shortcut:` debt markers, and single-line non-obvious `why` invariants; no ASCII banners, restating comments, `eslint-disable`, or `@ts-ignore`.

## Table task contract

- Confirm top-level vs. embedded usage, offset vs. cursor semantics, server vs. full-local sort/filter, total-count owner, stable `rowKey`, selection scope, permission gates, query reset, and error/empty feedback before editing (`current-page count ≠ server total`, `local sorter ≠ global sort`).
- Enforce [table import guard](../../../web/scripts/check-table-boundaries.mjs) and its [positive and negative examples](../../../web/scripts/check-table-boundaries.test.mjs) (`type`-only imports allowed; new exceptions need scoped reason + test; never evade the guard or reset baselines).
- K8s full-array resource lists compose `features/platform/shared/kubernetes-resource-table` over `AdminTable` with stable resource key, label, unfiltered rows, and filter reset key; server-paginated catalogs, embedded tables, and other workbenches keep their existing `AdminTable` behavior.

## AI Workbench And Chat UI

- `@ant-design/x`, `XRequest`, `@ant-design/x-markdown`, and `@ant-design/charts` have been removed from `soha/web`. Reuse headless primitives from `@opensoha/chat-ui` (`packages/chat-ui`, built on `@base-ui/react`, shared with the desktop app) such as `ChatHeader`, `ChatMessageStream`, `ChatMessageBubble`, `ChatComposer`, `ComposerPalette`, `ExecutionTimeline`, `ApprovalCard`, `ChatMarkdown`, `TopicDrawer`, and `WorkbenchInspector`, and use `@visactor/react-vchart` for charts. Keep controller, policy, and data ownership in `src/features/copilot/...` separate from presentation. Do not reintroduce `@ant-design/x`, `XRequest`, `@ant-design/x-markdown`, or `@ant-design/charts`.
- AI streaming and provider requests use native `fetch`/SSE stream helpers (such as `src/features/copilot/workbench/stream.ts`), not `XRequest` or CRUD helpers; browser provider requests still go through the same-origin backend proxy.
- Chat, DAG, topology, terminal, noVNC, and graphs may use scene-specific layouts, but still use shared tokens and feedback semantics. Layout follows the task rather than a fixed overview template.

## Verification

- Run the smallest effective self-check for the change ([testing entry points](../../../web/docs/testing.md)), plus `antd lint <changed-path> --format json` (one path per call) after Antd edits; Playwright E2E tests reuse shared shell locators from `e2e/fixtures/shell.ts` (`switchThemeMode`, `openScopePopover`, `switchLocale`, `activeInspector`, `activeInspectorByTitle`, `closeInspectorButton`).
- Verify visual changes against `soha-design` and `web/DESIGN.md` across affected themes, viewports, long values, 200% zoom, keyboard/IME, and error/permission states; test/build success alone is not visual acceptance.
- Independent tests/review run at batch boundaries, formal commit/integration prep, or explicit request. Parallel edits require disjoint file ownership and isolated test resources.
- `web/package.json` and [Root Web CI](../../../.github/workflows/web-ci.yml) own executable gates (route/boundary/bundle/coverage checks apply to structural changes); documentation-only edits run link/metadata/diff checks without app builds, never suppressing type errors or mutating contracts/deps for UI tasks.
