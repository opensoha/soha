import { describe, expect, it } from 'vitest'
import { lintCssLayoutSource } from './check-layout-guards.mjs'
import { noToolbarSmallControlsRule } from './eslint-rules/layout-safety.mjs'

describe('CSS layout guardrails', () => {
  it('flags unwrapped toolbars without horizontal scroll', () => {
    const violations = lintCssLayoutSource(
      'src/features/demo/demo.css',
      `.soha-demo-toolbar { display: flex; flex-wrap: nowrap; gap: 8px; }`,
    )
    expect(violations).toHaveLength(1)
    expect(violations[0].rule).toBe('layout/no-unwrapped-toolbar-overflow')
  })

  it('allows wrapped toolbars and scrollable nowrap toolbars', () => {
    const violations = lintCssLayoutSource(
      'src/features/demo/demo.css',
      `
      .soha-demo-toolbar { display: flex; flex-wrap: wrap; gap: 8px; }
      .soha-scroll-toolbar { display: flex; flex-wrap: nowrap; overflow-x: auto; }
      `,
    )
    expect(violations).toHaveLength(0)
  })

  it('flags hardcoded stacked absolute HUD bars', () => {
    const violations = lintCssLayoutSource(
      'src/features/space-map/scene.css',
      `.space-map-scene__building-bar { position: absolute; top: 52px; left: 50%; }`,
    )
    expect(violations).toHaveLength(1)
    expect(violations[0].rule).toBe('layout/no-hardcoded-stacked-hud-top')
  })

  it('flags legacy min(76vh, 50rem) panel cap', () => {
    const violations = lintCssLayoutSource(
      'src/features/space-map/space-map.css',
      `.soha-space-map-details { max-height: min(76vh, 50rem); }`,
    )
    expect(violations).toHaveLength(1)
    expect(violations[0].rule).toBe('layout/no-legacy-vh-panel-cap')
  })

  it('exports noToolbarSmallControlsRule with valid ESLint meta', () => {
    expect(noToolbarSmallControlsRule.meta.type).toBe('problem')
    expect(typeof noToolbarSmallControlsRule.create).toBe('function')
  })
})
