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

  it('catches raw Table imports everywhere including formerly allowlisted pages', async () => {
    for (const targetPath of [
      'src/features/orders/list-page.tsx',
      'src/features/identity/software/page.tsx',
    ]) {
      const messages = await lintSnippet(
        targetPath,
        `import { Table } from 'antd'
export const Grid = Table
`,
      )
      expect(messages).toHaveLength(1)
      expect(messages[0].ruleId).toBe('soha-boundaries/raw-antd-table')
      expect(messages[0].message).toContain('AdminTable')
    }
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

  it('catches blocking window/global dialogs, static Modal.*, raw fetch(), and raw Tag while allowing shadowed locals and transport owners', async () => {
    const footgunMessages = await lintSnippet(
      'src/features/orders/api.ts',
      `import { Modal, Tag } from 'antd'
export async function badOrderCall() {
  if (!window.confirm('proceed?') || !confirm('really?')) return null
  Modal.confirm({ title: 'static modal' })
  const res = await fetch('/api/v1/orders')
  return [Tag, res]
}
`,
    )
    expect(footgunMessages.map((m) => m.ruleId)).toEqual([
      'soha-boundaries/raw-antd-tag',
      'soha-boundaries/no-blocking-or-static-dialogs',
      'soha-boundaries/no-blocking-or-static-dialogs',
      'soha-boundaries/no-blocking-or-static-dialogs',
      'soha-boundaries/no-raw-fetch',
    ])
    expect(footgunMessages.some((m) => m.message.includes('useConfirmDialog'))).toBe(true)
    expect(footgunMessages.some((m) => m.message.includes('@/services/api-client'))).toBe(true)
    expect(footgunMessages.some((m) => m.message.includes('StatusTag'))).toBe(true)

    // Destructured const { confirm } = Modal and deep antd/{es,lib}/modal/confirm imports are also caught
    const destructuredAndSubpathMessages = await lintSnippet(
      'src/features/orders/drawer.tsx',
      `import { Modal } from 'antd'
import subpathConfirm from 'antd/es/modal/confirm'
const { confirm, warning: warnModal } = Modal
export const runStatic = () => [confirm({ title: 'x' }), warnModal({ title: 'y' }), subpathConfirm]
`,
    )
    expect(destructuredAndSubpathMessages.map((m) => m.ruleId)).toEqual([
      'soha-boundaries/no-blocking-or-static-dialogs',
      'soha-boundaries/no-blocking-or-static-dialogs',
      'soha-boundaries/no-blocking-or-static-dialogs',
    ])

    // Positive cases: local confirm parameter/function, status-tag.tsx owner, and api-client.ts transport owner
    expect(
      await lintSnippet(
        'src/features/orders/drawer.tsx',
        `export function runLocalConfirm(confirm: () => void, fetch: () => void) {
  confirm()
  fetch()
}
`,
      ),
    ).toEqual([])

    expect(
      await lintSnippet(
        'src/components/status-tag.tsx',
        `import { Tag } from 'antd'
export const SharedTag = Tag
`,
      ),
    ).toEqual([])

    expect(
      await lintSnippet(
        'src/services/api-client.ts',
        `export const runTransport = (url: string) => fetch(url)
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
