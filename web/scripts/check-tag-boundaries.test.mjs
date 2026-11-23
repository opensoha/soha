import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import {
  FROZEN_RAW_TAG_ALLOWLIST,
  TAG_IMPLEMENTATION,
  checkTagRepository,
  lintFileTagBoundaries,
  scanTagImports,
} from './check-tag-boundaries.mjs'

const webRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')

describe('check-tag-boundaries downward ratchet', () => {
  it('enforces zero unexpected violations and zero stale ratchet entries across web/src', () => {
    const report = checkTagRepository(webRoot)
    expect(report.frozenAllowlistFiles).toBe(48)
    expect(report.unexpectedViolations).toEqual([])
    expect(report.staleAllowlistEntries).toEqual([])
  })

  it('exempts status-tag.tsx and type-only TagProps imports while catching raw Tag and stale allowlist entries', () => {
    expect(
      scanTagImports(`import { Tag } from 'antd'\nexport const X = Tag\n`, TAG_IMPLEMENTATION),
    ).toEqual([])
    expect(
      scanTagImports(
        `import type { TagProps } from 'antd'\nimport { type Tag } from 'antd'\nexport type T = TagProps & typeof Tag\n`,
        'src/features/orders/page.tsx',
      ),
    ).toEqual([])

    const unexpected = lintFileTagBoundaries(
      `import { Tag as BadgeTag } from 'antd/es/tag'\nexport const X = BadgeTag\n`,
      'src/features/orders/page.tsx',
      FROZEN_RAW_TAG_ALLOWLIST,
    )
    expect(unexpected.unexpectedViolations).toHaveLength(1)
    expect(unexpected.unexpectedViolations[0].message).toContain('StatusTag')

    const stale = lintFileTagBoundaries(
      `import { StatusTag } from '@/components/status-tag'\nexport const X = StatusTag\n`,
      'src/components/pod-exec-panel.tsx',
      FROZEN_RAW_TAG_ALLOWLIST,
    )
    expect(stale.staleEntry?.message).toContain('Stale raw-antd-tag ratchet entry')
  })
})
