import { mkdtempSync, mkdirSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { ESLint } from 'eslint'
import { describe, expect, it } from 'vitest'
import { normalizeWebRelativePath } from '../eslint.config.js'
import { scanSingleSourceFile } from './check-frontend-boundaries.mjs'

const webRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const eslint = new ESLint({ cwd: webRoot })

async function lintSnippet(relativePath, code) {
  const [result] = await eslint.lintText(code, {
    filePath: resolve(webRoot, relativePath),
  })
  return result.messages
}

describe('inner-loop ESLint guardrails (eslint.config.js)', () => {
  it('blocks Alert, static message/notification, and nested ConfigProvider with root-cause guidance', async () => {
    const messages = await lintSnippet(
      'src/features/orders/list-page.tsx',
      `import { Alert, ConfigProvider, message, notification } from 'antd'
export const view = [Alert, ConfigProvider, message, notification]
`,
    )
    expect(messages.map((m) => m.ruleId)).toEqual([
      '@typescript-eslint/no-restricted-imports',
      '@typescript-eslint/no-restricted-imports',
      '@typescript-eslint/no-restricted-imports',
      '@typescript-eslint/no-restricted-imports',
    ])
    expect(messages.some((m) => m.message.includes('ContextFeedback'))).toBe(true)
    expect(messages.some((m) => m.message.includes('src/main.tsx'))).toBe(true)
    expect(messages.some((m) => m.message.includes('useOperationMutation'))).toBe(true)

    const deepSubpathMessages = await lintSnippet(
      'src/features/orders/list-page.tsx',
      `import msg from 'antd/es/message'
import Cfg from 'antd/lib/config-provider'
export const refs = [msg, Cfg]
`,
    )
    expect(deepSubpathMessages).toHaveLength(2)
  })

  it('allows legitimate owner files and type-only Ant Design imports without false positives', async () => {
    expect(
      await lintSnippet(
        'src/main.tsx',
        `import { ConfigProvider } from 'antd'
export const Root = ConfigProvider
`,
      ),
    ).toEqual([])

    expect(
      await lintSnippet(
        'src/components/context-feedback.tsx',
        `import { Alert } from 'antd'
export const SharedAlert = Alert
`,
      ),
    ).toEqual([])

    expect(
      await lintSnippet(
        'src/components/admin-table.tsx',
        `import { Table } from 'antd'
export const SharedTable = Table
`,
      ),
    ).toEqual([])

    expect(
      await lintSnippet(
        'src/features/orders/list-page.tsx',
        `import type { AlertProps, ConfigProviderProps, TableProps } from 'antd'
import { Button, type Alert, type Table } from 'antd'
export type Combined = AlertProps & ConfigProviderProps & TableProps & typeof Alert & typeof Table
export const Action = Button
`,
      ),
    ).toEqual([])
  })

  it('catches raw Table imports and stale ratchet entries on single-file lint', async () => {
    const newPageMessages = await lintSnippet(
      'src/features/orders/list-page.tsx',
      `import { Table } from 'antd'
export const Grid = Table
`,
    )
    expect(newPageMessages).toHaveLength(1)
    expect(newPageMessages[0].ruleId).toBe('soha-boundaries/raw-antd-table')
    expect(newPageMessages[0].message).toContain('AdminTable')

    const frozenFileAllowed = await lintSnippet(
      'src/features/identity/software/page.tsx',
      `import { Table } from 'antd'
export const LegacyGrid = Table
`,
    )
    expect(frozenFileAllowed).toEqual([])

    const frozenFileStale = await lintSnippet(
      'src/features/identity/software/page.tsx',
      `import { AdminTable } from '@/components/admin-table'
export const MigratedGrid = AdminTable
`,
    )
    expect(frozenFileStale).toHaveLength(1)
    expect(frozenFileStale[0].ruleId).toBe('soha-boundaries/raw-antd-table')
    expect(frozenFileStale[0].message).toContain('FROZEN_RAW_TABLE_ALLOWLIST')
  })

  it('catches architecture boundaries, compute leaf exceptions, barrel fallback, and non-UI CSS imports', async () => {
    const archMessages = await lintSnippet(
      'src/features/orders/list-page.tsx',
      `import { apiClient } from '@/services/api-client'
import { internalHelper } from '@/features/identity/users/api'
export const badQuery = { queryKey: ['orders'] }
export const refs = [apiClient, internalHelper]
`,
    )
    expect(archMessages.map((m) => m.ruleId)).toEqual([
      'soha-boundaries/architecture',
      'soha-boundaries/architecture',
      'soha-boundaries/architecture',
    ])
    expect(archMessages.some((m) => m.message.includes('api.ts'))).toBe(true)
    expect(archMessages.some((m) => m.message.includes('keys.ts'))).toBe(true)
    expect(archMessages.some((m) => m.message.includes('@/features/identity'))).toBe(true)

    expect(
      await lintSnippet(
        'src/features/compute/routes.ts',
        `export const loadVmList = () => import('@/features/virtualization/virtual-machines/list-page')
`,
      ),
    ).toEqual([])

    const tempProject = mkdtempSync(join(tmpdir(), 'soha-single-barrel-'))
    try {
      mkdirSync(join(tempProject, 'src/features/orders/multi'), { recursive: true })
      writeFileSync(
        join(tempProject, 'src/features/orders/multi/index.tsx'),
        `export function FirstPage() { return null }\nexport function SecondPage() { return null }\n`,
      )
      const barrelViolations = scanSingleSourceFile(
        'src/features/orders/routes.ts',
        `export const loadAll = () => import('./multi/index')\n`,
        { projectRoot: tempProject },
      )
      expect(barrelViolations.map((v) => v.rule)).toEqual(['route-page-barrel'])
    } finally {
      rmSync(tempProject, { recursive: true, force: true })
    }

    const cssMessages = await lintSnippet(
      'src/features/orders/queries.ts',
      `import './styles.css'
export const ok = 1
`,
    )
    expect(cssMessages).toHaveLength(1)
    expect(cssMessages[0].ruleId).toBe('soha-boundaries/no-non-ui-css-import')
    expect(cssMessages[0].message).toContain('leaf page or UI component entry')

    expect(
      await lintSnippet(
        'src/features/orders/list-page.tsx',
        `import './styles.css'
export const Page = () => null
`,
      ),
    ).toEqual([])
  })

  it('normalizes symlinked worktree paths accurately and ignores synthetic or outside-web paths', async () => {
    const tempDir = mkdtempSync(join(tmpdir(), 'soha-eslint-symlink-'))
    const symlinkWeb = join(tempDir, 'web-link')
    try {
      symlinkSync(webRoot, symlinkWeb, 'dir')
      const symlinkFilePath = join(symlinkWeb, 'src/features/orders/unsaved-page.tsx')
      expect(normalizeWebRelativePath(symlinkFilePath)).toBe('src/features/orders/unsaved-page.tsx')
      expect(normalizeWebRelativePath('<input>')).toBe('')
      expect(normalizeWebRelativePath(resolve(webRoot, '../cli/src/utils/helper.ts'))).toBe('')

      const symlinkEslint = new ESLint({ cwd: symlinkWeb })
      const [symlinkResult] = await symlinkEslint.lintText(
        `import { Table } from 'antd'
import { api } from '@/services/api-client'
export const View = () => [Table, api]
`,
        { filePath: symlinkFilePath },
      )
      expect(symlinkResult.messages.map((m) => m.ruleId).sort()).toEqual([
        'soha-boundaries/architecture',
        'soha-boundaries/raw-antd-table',
      ])
    } finally {
      rmSync(tempDir, { recursive: true, force: true })
    }
  })
})
