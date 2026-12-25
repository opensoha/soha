# Soha Web Product Experience

Long-term product design reference for Soha Web. Visual tokens, hex/px values, six-pane geometry, ambient flow, breakpoints, and icon/logo specs live in [web/DESIGN.md](../../../../web/DESIGN.md) (`src/theme/app-theme.ts` remains runtime truth until implemented). Pair with [theme-system.md](../../soha-frontend/references/theme-system.md) for token/component ownership, [architecture-development.md](../../soha-frontend/references/architecture-development.md) for runtime boundaries, and [interaction-feedback.md](./interaction-feedback.md) for state/feedback semantics. Initiative plans and review logs stay in workspace docs.

## Product direction

- Unify design language and interaction semantics without forcing every page into one skeleton. Reuse mature controls and business behavior without inheriting legacy page organization.
- Keep React/Vite/TypeScript and `antd` 6 as the retained baseline (`@ant-design/x` / `XRequest` are removed in favor of `@opensoha/chat-ui` on `@base-ui/react`). Concrete component bugs require reproduction before proposing a separately authorized experiment; never initialize shadcn, Tailwind, replacement Table/Form engines, or an Admin framework during visual work.
- Desktop console shells follow the **full floating-card six-pane grid** defined in [web/DESIGN.md](../../../../web/DESIGN.md) (Panes 1–5 active/on-demand; reserved Pane 6 far-right utility rail currently unmounted at `0px`; uniform surface parity across all visible top-level panes; no dark/tinted rail vs. white content split; no decorative dot-matrix backgrounds).
- Use real repository Soha branding (Scheme A); Delivery defaults to its operational business overview with an optional lazy-loaded stream/flow toggle. Glass, gradients, large radii, or decorative art never substitute for clarity and truthful state.

## Choose organization from the task

- Define user task, target object, critical state, primary action, and supporting facts first, naming legacy structures to discard vs. preserve.
- Separate table queries, table mechanics, and page layout: reuse `AdminTable` where its contract fits (`ManagementDataPage` only when appropriate); never build a generic wrapper or speculative adapter.
- Standard reading (identity, state, next action first) and compact operations (comparison, exact values, filtering, bulk work) coexist in one hierarchy without globally shrinking text or resizing the shared shell.

## Titles, lists, queries and forms

- When navigation/breadcrumbs already identify a collection, keep a semantic accessible heading instead of repeating a large visible banner/icon/boilerplate description; detail identity regions (name, state, provider, location, primary actions) remain valid without stacking redundant return bars or extra wrapper Cards.
- Flow scope/overview, query, list/table, and ongoing feedback continuously. Don't wrap every stat, filter, or group in its own titled Card; keep collection actions in toolbar, selection actions beside selection.
- Summary metrics keep consistent color/identity per category (never random or positional); pair every status color with text/label (stopped ≠ error). Counts declare scope and filter coverage using real totals (current-page row count ≠ fleet total; never merge unfilterable statuses or invent missing metrics).
- **Queries & forms**: Authorized floating-card list redesigns place secondary filters in a compact toolbar popover inside the continuous table card per [web/DESIGN.md](../../../../web/DESIGN.md); existing maintenance pages (and complex multi-condition lists needing persistently visible fields) keep `ManagementQueryPanel` with mounted fields, reset, pagination, and table settings intact. Keep form values, validation, initialization, and footer submission in `Form`; use `StepForm`/`StepFormModal` only for multi-step workflows.

## Details, metrics and console

- Order detail regions by operator decision: object + state → primary action → supporting facts/history (or leading console/metrics when the task centers on live operations).
- Keep VM power state separate from console session state (`running` ≠ connected); show honest unconnected controls when no live preview exists—never fake previews with static screenshots or spawn extra sessions for thumbnails. Preserve auth tickets, lazy loading, fullscreen, cleanup, and uninterrupted sessions across theme/shell updates.
- Metric cards pair source, unit, range, and freshness, distinguishing loading, uncollected, denied, failed, empty, and true zero (allocated capacity ≠ utilization; don't invent missing series). Present ordinary specs as plain text, grids, or `Descriptions` instead of wrapping every field in colored Tags or individual Cards.

## Continuity, references and review discipline

- Distinguish initial load, background refresh, form submission, and async tasks; preserve active filters, sort, page, scroll position, and edits; isolate state cleanly on scope switch; closing a modal never cancels a durable server task; honor reduced motion and predictable keyboard focus restoration.
- Cited references must record exact file, adopted/excluded parts, and open gaps—images or sample canvases never override production navigation or force permanent splits. Reject poster headers, slogans, mountain/dot-matrix backgrounds, oversized 3D, saturated decorative top bars, wrong branding, and fake metrics.
- Validate actual light/dark pages, long Chinese/English IDs, narrow/wide views, 200% zoom, keyboard/IME, loading/empty/error/permission, and async states. Build/type pass ≠ design acceptance; never self-declare user approval. After sample approval, extract proven reuse and roll out complete business chains rather than bulk-replacing primitives.
