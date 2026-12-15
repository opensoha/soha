---
name: soha-design
description: Design or review Soha Web page organization, hierarchy, density and interaction semantics. Use for UI design changes; implementation also follows soha-frontend. Copy-only maintenance does not start a redesign.
---

# Soha Design

Apply this skill to Root `web/`; source paths below are relative to that component.

- [web/DESIGN.md](../../../web/DESIGN.md): single visual and shell-geometry truth (palette, hex/px tokens, six-pane floating-card grid, breakpoints, login/flow/fullscreen, Pane 1/2 active states, and icons).
- [product-experience.md](./references/product-experience.md): task-led organization, truthful metrics/console states, and review discipline.
- [interaction-feedback.md](./references/interaction-feedback.md): layout-independent state, operation feedback, and relationship exploration semantics.
- [theme-system.md](../soha-frontend/references/theme-system.md): live runtime token ownership (`src/theme/app-theme.ts` stays runtime truth until migrated).

Identify the task, object, important state, main action, and supporting facts before composing controls. Retain `antd` 6 (`@ant-design/x` has been removed) and preserve API, permissions, query, and professional engine lifecycle. The current task sets scope—no fixed pilot pages.

Validate affected light/dark themes, narrow/wide viewports, long values, loading/empty/error/permission states, and mouse/keyboard paths. Use `soha-web-testing` when executable browser acceptance is needed, not automatically on every copy/style edit. Produce candidate screenshots when unapproved; never update accepted baselines or self-declare user approval. Report design gaps separately from build/test results.
