import { describe, expect, it } from 'vitest'
import { lintCssLayoutSource } from './check-layout-guards.mjs'

describe('check-layout-guards workbench selector boundaries', () => {
  it('flags a real Platform and Compute normalization block missing AI', () => {
    const violations = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        :is([data-workbench='platform'], [data-workbench='compute'])
          .soha-admin-table-header { min-height: 48px; }
      `,
    )

    expect(violations.map((item) => item.rule)).toEqual([
      'layout/ai-workbench-list-normalization',
    ])
    expect(violations[0].message).toMatch(/Platform and Compute/)
  })

  it('does not treat a nonexistent kubernetes workbench id as the Platform context', () => {
    const violations = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        :is([data-workbench='kubernetes'], [data-workbench='compute'])
          .soha-admin-table-header { min-height: 48px; }
      `,
    )

    expect(violations).toEqual([])
  })

  it('evaluates each top-level selector in a comma group independently', () => {
    const violations = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        [data-workbench='platform'] .soha-admin-table-header,
        [data-workbench='compute'] .soha-admin-table-header,
        [data-workbench='ai'] .soha-admin-table-header {
          min-height: 48px;
        }
      `,
    )

    expect(violations).toEqual([])

    const flagged = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        [data-workbench='platform'] .soha-admin-table-header,
        [data-workbench='compute'] .soha-admin-table-header {
          min-height: 48px;
        }
      `,
    )
    expect(flagged.map((item) => item.rule)).toEqual(['layout/ai-workbench-list-normalization'])
  })

  it('does not let an exempted selector in a comma group exempt sibling Rule 8 selectors', () => {
    const violations = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        .ant-table-placeholder .ant-space,
        .soha-admin-table .ant-space {
          align-items: center;
        }
      `,
    )
    expect(violations.map((item) => item.rule)).toEqual(['layout/no-table-vertical-space-center'])
  })
})
