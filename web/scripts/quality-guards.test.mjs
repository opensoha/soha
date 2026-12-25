import { describe, expect, it } from 'vitest'
import { Linter } from 'eslint'
import tseslint from 'typescript-eslint'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import YAML from 'yaml'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { tableRowActionMenuRule } from './eslint-rules/table-row-action-menu.mjs'
import { tableCellFormatRule } from './eslint-rules/table-cell-format.mjs'
import { restrainedExplanatoryCopyRule } from './eslint-rules/restrained-explanatory-copy.mjs'
import {
  consistentWorkbenchToolbarRule,
  noCardWrappedStandaloneTableRule,
  noToolbarSmallControlsRule,
  standardPageShellRule,
} from './eslint-rules/layout-safety.mjs'
import { lintCssLayoutSource } from './check-layout-guards.mjs'
import {
  aiPreflight,
  redact,
  validateCleanup,
  validateTarget,
  validateVersions,
  assertTrustedDispatch,
  assertTrustedWorkflow,
  sourceEvidence,
} from './quality-guards.mjs'

it('active root manual workflows reject unsafe trigger, source and action changes', () => {
  for (const [name, variable] of [
    ['quality-ai', 'SOHA_APPROVED_AI_SHA'],
    ['quality-ocr', 'SOHA_OCR_APPROVED_CODE_SHA'],
  ]) {
    const workflow = YAML.parse(
      readFileSync(new URL(`../../.github/workflows/${name}.yml`, import.meta.url), 'utf8'),
    )
    expect(() => assertTrustedWorkflow(workflow, variable, name)).not.toThrow()
    const invalid = [
      (file) => {
        file.on.pull_request = {}
      },
      (file) => {
        file.permissions.contents = 'write'
      },
      (file) => {
        Object.values(file.jobs)[0].environment = undefined
      },
      (file) => {
        Object.values(file.jobs)[0]['timeout-minutes'] = undefined
      },
      (file) => {
        Object.values(file.jobs)[0].steps[0].with.ref = 'main'
      },
      (file) => {
        Object.values(file.jobs)[0].steps[0].with['persist-credentials'] = true
      },
      (file) => {
        Object.values(file.jobs)[0].steps[0].uses = 'actions/checkout@v7'
      },
      (file) => {
        Object.values(file.jobs)[0].if = 'always()'
      },
    ]
    for (const mutate of invalid) {
      const changed = structuredClone(workflow)
      mutate(changed)
      expect(() => assertTrustedWorkflow(changed, variable, name)).toThrow()
    }
  }
})

it('records source evidence for a dirty diff larger than 1 MiB', () => {
  const repo = mkdtempSync(join(tmpdir(), 'soha-source-evidence-'))
  const git = (...args) => execFileSync('git', ['-C', repo, ...args])
  try {
    git('init', '--quiet')
    writeFileSync(join(repo, 'large.txt'), '')
    git('add', 'large.txt')
    git(
      '-c',
      'user.name=Test',
      '-c',
      'user.email=test@example.invalid',
      'commit',
      '--quiet',
      '-m',
      'fixture',
    )
    writeFileSync(join(repo, 'large.txt'), 'x'.repeat(2 * 1024 * 1024) + '\n')
    const before = sourceEvidence(repo)
    expect(before.commit).toMatch(/^[a-f0-9]{40}$/)
    expect(before.dirtyPatchDigest).toMatch(/^[a-f0-9]{64}$/)
    writeFileSync(join(repo, 'untracked.txt'), 'new source')
    expect(sourceEvidence(repo).dirtyPatchDigest).not.toBe(before.dirtyPatchDigest)
  } finally {
    rmSync(repo, { recursive: true, force: true })
  }
})

it('S07/C03: dispatch refuses forks, arbitrary refs and unapproved SHA', () => {
  const sha = 'a'.repeat(40)
  expect(() => assertTrustedDispatch('refs/heads/main', sha, sha)).not.toThrow()
  for (const [ref, actual, approved] of [
    ['refs/pull/1/merge', sha, sha],
    ['refs/heads/main', 'main', 'main'],
    ['refs/heads/main', sha, 'b'.repeat(40)],
    ['refs/heads/main', sha, undefined],
  ])
    expect(() => assertTrustedDispatch(ref, actual, approved)).toThrow('BLOCKED')
})

const sources = Object.fromEntries(
  ['web', 'core', 'contracts', 'agent'].map((name) => [
    name,
    { commit: 'a'.repeat(40), artifactDigest: 'e'.repeat(64) },
  ]),
)
const target = {
  sources,
  mode: 'api-real',
  baseURL: 'http://127.0.0.1:18432',
  disposable: true,
  runId: 'test-run',
  containerId: 'b'.repeat(64),
  imageDigest: 'sha256:' + 'c'.repeat(64),
  role: 'readonly',
}
const inspected = {
  Id: target.containerId,
  Image: target.imageDigest,
  Config: {
    Labels: {
      'soha.test.run': target.runId,
      ...Object.fromEntries(
        Object.entries(sources).flatMap(([name, value]) => [
          [`soha.test.${name}-sha`, value.commit],
          [`soha.test.${name}-artifact`, value.artifactDigest],
        ]),
      ),
    },
  },
  NetworkSettings: { Ports: { '8080/tcp': [{ HostIp: '127.0.0.1', HostPort: '18432' }] } },
}

describe('S01–S04/C01 target, cleanup and privacy boundaries', () => {
  it('accepts owned target and rejects fake localhost, unknown/shared or wrong port', () => {
    expect(validateTarget(target, inspected)).toBe(target)
    for (const change of [
      { baseURL: 'http://localhost:18433' },
      { baseURL: 'https://other.invalid' },
      { disposable: false },
      { runId: 'another-run' },
      { containerId: 'd'.repeat(64) },
      { imageDigest: 'wrong' },
      { role: 'administrator' },
    ])
      expect(() => validateTarget({ ...target, ...change }, inspected)).toThrow()
  })
  it('rejects missing/invalid SHA and no implicit latest fallback', () => {
    for (const commit of ['', 'main', 'latest', 'abc', '; touch /tmp/unwanted'])
      expect(() => validateVersions({ ...sources, core: { commit } }, 'api-real')).toThrow()
    expect(() => validateVersions({ ...sources, agent: undefined }, 'e2e-agent')).toThrow()
  })
  it('C02: refuses missing digests, wrong artifacts and mismatched contracts', () => {
    for (const artifactDigest of [undefined, '', 'latest', 'f'.repeat(64)])
      expect(() =>
        validateTarget(
          {
            ...target,
            sources: { ...sources, contracts: { ...sources.contracts, artifactDigest } },
          },
          inspected,
        ),
      ).toThrow('BLOCKED')
    expect(() =>
      validateTarget(target, {
        ...inspected,
        Config: {
          Labels: { ...inspected.Config.Labels, 'soha.test.contracts-sha': 'f'.repeat(40) },
        },
      }),
    ).toThrow('BLOCKED')
  })
  it('cleanup and residual recovery reject other runs and stale UIDs', () => {
    const lease = { runId: 'run', id: 'resource', uid: 'uid' }
    expect(validateCleanup(lease, lease, 'run')).toEqual({ id: 'resource', uid: 'uid' })
    for (const change of [{ runId: 'other' }, { uid: 'recreated' }, { id: 'resource-other' }])
      expect(() => validateCleanup(lease, { ...lease, ...change }, 'run')).toThrow()
    expect(() => validateCleanup({ ...lease, uid: '' }, lease, 'run')).toThrow()
  })
  it('synthetic secret canary never enters shareable summary', () => {
    const canary = 'synthetic-secret-canary'
    const output = JSON.stringify(
      redact(
        {
          headers: { Authorization: `Bearer ${canary}`, Cookie: canary },
          state: { accessToken: canary },
          yaml: `token: ${canary}`,
          message: `failed ${canary}`,
        },
        [canary],
      ),
    )
    expect(output).not.toContain(canary)
  })
})

describe('M01/M02 opt-in and model budget', () => {
  const env = {
    SOHA_AI_ENABLED: '1',
    MIDSCENE_MODEL_BASE_URL: 'https://approved.invalid/v1',
    MIDSCENE_MODEL_API_KEY: 'synthetic',
    MIDSCENE_MODEL_NAME: 'configured-model',
    MIDSCENE_MODEL_FAMILY: 'configured-family',
    SOHA_AI_ALLOWED_HOST: 'approved.invalid',
    SOHA_AI_APPROVAL_ID: 'approval',
    SOHA_AI_MAX_CALLS: '12',
  }
  it('disabled is NOT_RUN, explicit missing credentials or authorization is BLOCKED', () => {
    expect(aiPreflight({})).toEqual({ result: 'NOT_RUN' })
    for (const key of Object.keys(env).filter((key) => key !== 'SOHA_AI_ENABLED'))
      expect(() => aiPreflight({ ...env, [key]: '' })).toThrow(/BLOCKED/)
  })
  it('host mismatch, URL credentials, insecure protocol and budget rejected', () => {
    expect(aiPreflight(env).maxCalls).toBe(12)
    for (const change of [
      { SOHA_AI_ALLOWED_HOST: 'other.invalid' },
      { MIDSCENE_MODEL_BASE_URL: 'https://user:pass@approved.invalid' },
      { MIDSCENE_MODEL_BASE_URL: 'http://approved.invalid' },
      { SOHA_AI_MAX_CALLS: '13' },
    ])
      expect(() => aiPreflight({ ...env, ...change })).toThrow(/BLOCKED/)
  })
})

describe('soha-ui/table-row-action-menu lint gate', () => {
  function lintTsx(code, filename = 'src/features/compute/sample.tsx') {
    const linter = new Linter({ configType: 'flat' })
    return linter.verify(
      code,
      [
        {
          files: ['**/*.{ts,tsx}'],
          languageOptions: {
            ecmaVersion: 'latest',
            sourceType: 'module',
            parser: tseslint.parser,
            parserOptions: { ecmaFeatures: { jsx: true } },
          },
          plugins: {
            'soha-ui': { rules: { 'table-row-action-menu': tableRowActionMenuRule } },
          },
          rules: {
            'soha-ui/table-row-action-menu': 'error',
          },
        },
      ],
      { filename },
    )
  }

  it('accepts 64px TableRowActionMenu columns and scrollable task presets', () => {
    const messages = lintTsx(`
      export const tableColumnPresets = {
        task: { width: 176 },
        action: { width: 64, fixed: 'right' as const, className: 'soha-table-actions-column' },
      }
      export const columns = [
        {
          ...tableColumnPresets.task,
          title: '最近任务',
          render: () => <span>ok</span>,
        },
        {
          ...tableColumnPresets.action,
          key: 'actions',
          render: (_v: unknown, row: { name: string }) => (
            <TableRowActionMenu targetLabel={row.name} items={[{ key: 'edit', label: '编辑' }]} />
          ),
        },
      ]
    `)
    expect(messages).toEqual([])
  })

  it('rejects inline row action buttons, wide action columns, and fixed-right task columns', () => {
    const inlineButtons = lintTsx(`
      export const columns = [
        {
          ...tableColumnPresets.action,
          width: 140,
          render: () => (
            <Space className="soha-row-action-icons">
              <ManagementIconButton tooltip="编辑" />
            </Space>
          ),
        },
      ]
    `)
    expect(inlineButtons.map((item) => item.message)).toEqual(
      expect.arrayContaining([
        expect.stringMatching(/width: 64/),
        expect.stringMatching(/soha-row-action-icons/),
        expect.stringMatching(/inline <Space>/),
        expect.stringMatching(/TableRowActionMenu/),
      ]),
    )

    const fixedTask = lintTsx(
      `
      export const tableColumnPresets = {
        task: { width: 160, fixed: 'right' as const },
        action: { width: 64, fixed: 'right' as const },
      }
      `,
      'src/utils/table-columns.ts',
    )
    expect(fixedTask).toHaveLength(1)
    expect(fixedTask[0].message).toMatch(/fixed: 'right' on Latest Task/)
  })
})

describe('soha-ui/restrained-explanatory-copy ESLint rule', () => {
  function lintTsx(code, filename = 'src/features/platform/example/page.tsx') {
    const linter = new Linter({ configType: 'flat' })
    return linter.verify(
      code,
      [
        {
          files: ['**/*.{ts,tsx}'],
          languageOptions: {
            ecmaVersion: 'latest',
            sourceType: 'module',
            parser: tseslint.parser,
            parserOptions: { ecmaFeatures: { jsx: true } },
          },
          plugins: {
            'soha-ui': { rules: { 'restrained-explanatory-copy': restrainedExplanatoryCopyRule } },
          },
          rules: {
            'soha-ui/restrained-explanatory-copy': 'error',
          },
        },
      ],
      { filename },
    )
  }

  it('rejects redundant visible <header> title banners inside .soha-page', () => {
    const messages = lintTsx(`
      export function ComparisonPage() {
        return (
          <div className="soha-page soha-resource-comparison-page">
            <header className="soha-resource-comparison-header">
              <Title level={4}>资源差异对比</Title>
              <Text type="secondary">对比任意两个资源</Text>
            </header>
          </div>
        )
      }
    `)
    expect(messages).toHaveLength(1)
    expect(messages[0].message).toMatch(/redundant visible <header> title banner/)
  })

  it('accepts sr-only page headings and resource detail identity headers', () => {
    const messages = lintTsx(`
      export function CleanPages() {
        return (
          <>
            <div className="soha-page soha-resource-comparison-page">
              <h1 className="soha-resource-comparison-sr-only">资源差异对比</h1>
            </div>
            <div className="soha-page">
              <header className="soha-k8s-detail-header">
                <h1>coredns</h1>
              </header>
            </div>
          </>
        )
      }
    `)
    expect(messages).toEqual([])
  })
})

describe('check-layout-guards', () => {
  it('flags mismatched .soha-workspace-body / .soha-sider bottom padding and embedded double inset', () => {
    const violations = lintCssLayoutSource(
      'src/styles/globals.css',
      `
        .soha-sider { padding: 8px 4px 8px 8px; }
        .soha-workspace-body { padding: 4px 12px 10px 6px; }
        .soha-content:has(.soha-ai-workbench-page.is-embedded) { padding: 2px 6px 6px 4px !important; }
      `,
    )
    expect(violations.map((item) => item.rule)).toEqual([
      'layout/no-embedded-content-double-inset',
      'layout/workspace-bottom-align-sider',
    ])
  })

  it('passes when desktop bottom padding matches .soha-sider and embedded .soha-content has zero padding', () => {
    const violations = lintCssLayoutSource(
      'src/styles/globals.css',
      `
        .soha-sider { padding: 8px 4px 8px 8px; }
        .soha-workspace-body { padding: 4px 12px 8px 6px; }
        .soha-content:has(.soha-ai-workbench-page.is-embedded) { padding: 0 !important; }
        @media (max-width: 768px) {
          .soha-workspace-body { padding: 0; }
        }
      `,
    )
    expect(violations).toEqual([])
  })

  it('requires all workbenches in global list normalization and rejects floating inline summary strips', () => {
    const violations = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        :is([data-workbench='platform'], [data-workbench='compute']) .soha-admin-table-header { min-height: 48px; }
        :is([data-workbench='settings'], [data-workbench='ai']) .soha-admin-table-header { min-height: 48px; }
        :is([data-workbench='settings'], [data-workbench='security']) .soha-admin-table-header { min-height: 48px; }
        .soha-gateway-inline-summary { display: flex; }
      `,
    )
    expect(violations.map((item) => item.rule)).toEqual([
      'layout/ai-workbench-list-normalization',
      'layout/security-workbench-list-normalization',
      'layout/home-workbench-list-normalization',
      'layout/no-floating-table-inline-summary',
    ])

    const clean = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        :is([data-workbench='home'], [data-workbench='platform'], [data-workbench='compute'], [data-workbench='settings'], [data-workbench='ai'], [data-workbench='security'], [data-workbench='space'], [data-workbench='asset']) .soha-admin-table-header { min-height: 48px; }
      `,
    )
    expect(clean).toEqual([])

    const missingSpace = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        :is([data-workbench='home'], [data-workbench='platform'], [data-workbench='compute'], [data-workbench='settings'], [data-workbench='ai'], [data-workbench='security']) .soha-admin-table-header { min-height: 48px; }
      `,
    )
    expect(missingSpace.map((item) => item.rule)).toEqual([
      'layout/space-workbench-list-normalization',
    ])

    const missingAsset = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        :is([data-workbench='home'], [data-workbench='platform'], [data-workbench='compute'], [data-workbench='settings'], [data-workbench='ai'], [data-workbench='security'], [data-workbench='space']) .soha-admin-table-header { min-height: 48px; }
      `,
    )
    expect(missingAsset.map((item) => item.rule)).toEqual([
      'layout/asset-workbench-list-normalization',
    ])
  })

  it('rejects align-items: center on .ant-space inside tables unless .ant-space-vertical is excluded', () => {
    const violations = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        .soha-admin-table .ant-table-tbody > tr > td .ant-space {
          display: inline-flex;
          align-items: center;
        }
      `,
    )
    expect(violations.map((item) => item.rule)).toEqual(['layout/no-table-vertical-space-center'])

    const clean = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        .soha-admin-table .ant-table-tbody > tr:not(.ant-table-placeholder) > td .ant-space:not(.ant-space-vertical) {
          display: inline-flex;
          align-items: center;
        }
        .soha-admin-table .ant-table-tbody > tr:not(.ant-table-placeholder) > td .ant-space.ant-space-vertical {
          display: flex;
          align-items: flex-start;
        }
      `,
    )
    expect(clean).toEqual([])
  })

  it('rejects --soha-font-serif in table headers and management section headings', () => {
    const violations = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        .soha-admin-table-header-main {
          font-family: var(--soha-font-serif);
          font-size: 16.5px;
        }
        .soha-management-table-shell .soha-admin-table-header-main {
          font-family: var(--soha-font-serif);
        }
      `,
    )
    expect(violations.map((item) => item.rule)).toEqual([
      'layout/no-serif-in-table-header',
      'layout/no-serif-in-table-header',
    ])

    const clean = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        .soha-admin-table-header-main {
          font-family: inherit;
          font-size: 14px;
          font-weight: 600;
        }
      `,
    )
    expect(clean).toEqual([])
  })

  it('rejects hardcoded calc(100dvh - Npx) height offsets and non-zero padding on overview/canvas shells', () => {
    const violations = lintCssLayoutSource(
      'src/components/overview/overview-bento.css',
      `
        .soha-content:has(.soha-overview-hero-shell.is-full-spatial-dashboard) {
          padding: 1px !important;
        }
        .soha-overview-hero-shell.is-one-screen-spatial {
          height: calc(100dvh - 88px);
        }
        .soha-space-map-page {
          height: calc(100vh - 82px);
        }
      `,
    )
    expect(violations.map((item) => item.rule)).toEqual([
      'layout/no-embedded-content-double-inset',
      'layout/no-hardcoded-viewport-height-offset',
      'layout/no-hardcoded-viewport-height-offset',
    ])

    const clean = lintCssLayoutSource(
      'src/components/overview/overview-bento.css',
      `
        .soha-content:has(.soha-overview-hero-shell.is-full-spatial-dashboard) {
          padding: 0 !important;
          display: flex;
          flex-direction: column;
        }
        .soha-overview-hero-shell.is-one-screen-spatial {
          flex: 1 1 auto;
          height: 100%;
          min-height: 580px;
        }
      `,
    )
    expect(clean).toEqual([])
  })

  it('rejects non-zero bottom margin on .soha-resource-tabs > .ant-tabs-nav (double gap regression)', () => {
    const violations = lintCssLayoutSource(
      'src/features/copilot/copilot-pages.css',
      `
        .soha-page .soha-resource-tabs.ant-tabs > .ant-tabs-nav {
          margin-bottom: 12px;
        }
        .soha-crd-kind-panel > .soha-resource-tabs > .ant-tabs-nav {
          margin: 12px 0;
        }
      `,
    )
    expect(violations.map((item) => item.rule)).toEqual([
      'layout/no-resource-tabs-double-gap',
      'layout/no-resource-tabs-double-gap',
    ])

    const clean = lintCssLayoutSource(
      'src/features/copilot/copilot-pages.css',
      `
        .soha-page .soha-resource-tabs.ant-tabs > .ant-tabs-nav {
          margin-bottom: 0;
        }
        .soha-crd-kind-panel > .soha-resource-tabs > .ant-tabs-nav {
          margin: 12px 0 0;
        }
      `,
    )
    expect(clean).toEqual([])
  })

  it('rejects data-cell overrides on placeholder rows and physical borders on panel table placeholder td', () => {
    const violations = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        .soha-admin-table .ant-table-tbody > tr > td {
          white-space: nowrap;
        }
        .soha-admin-table .ant-table-tbody > tr > td .ant-space.ant-space-vertical {
          align-items: flex-start;
        }
        .soha-admin-table-shell.is-panel > .soha-admin-table .ant-table-tbody > tr.ant-table-placeholder > td {
          border: 1px solid var(--soha-row-island-border) !important;
        }
      `,
    )
    expect(violations.map((item) => item.rule)).toEqual([
      'layout/no-table-placeholder-cell-override',
      'layout/no-table-placeholder-cell-override',
      'layout/no-table-placeholder-physical-box',
    ])

    const clean = lintCssLayoutSource(
      'src/components/admin-table.css',
      `
        .soha-admin-table .ant-table-tbody > tr:not(.ant-table-placeholder) > td {
          white-space: nowrap;
        }
        .soha-admin-table .ant-table-tbody > tr:not(.ant-table-placeholder) > td .ant-space.ant-space-vertical {
          align-items: flex-start;
        }
        .soha-admin-table-shell.is-panel > .soha-admin-table .ant-table-tbody > tr.ant-table-placeholder > td {
          padding: 0 !important;
          border: 0 !important;
          box-shadow: inset 0 0 0 1px var(--soha-row-island-border) !important;
        }
      `,
    )
    expect(clean).toEqual([])
  })
})

describe('soha-ui right-pane page shell and table consistency lint gates', () => {
  function lintRightPane(code, filename = 'src/features/settings/backup/page.tsx') {
    const linter = new Linter({ configType: 'flat' })
    return linter.verify(
      code,
      [
        {
          files: ['**/*.{ts,tsx}'],
          languageOptions: {
            ecmaVersion: 'latest',
            sourceType: 'module',
            parser: tseslint.parser,
            parserOptions: { ecmaFeatures: { jsx: true } },
          },
          plugins: {
            'soha-ui': {
              rules: {
                'restrained-explanatory-copy': restrainedExplanatoryCopyRule,
                'no-card-wrapped-standalone-table': noCardWrappedStandaloneTableRule,
                'no-toolbar-small-controls': noToolbarSmallControlsRule,
                'standard-page-shell': standardPageShellRule,
              },
            },
          },
          rules: {
            'soha-ui/restrained-explanatory-copy': 'error',
            'soha-ui/no-card-wrapped-standalone-table': 'error',
            'soha-ui/no-toolbar-small-controls': 'error',
            'soha-ui/standard-page-shell': 'error',
          },
        },
      ],
      filename,
    )
  }

  it('enforces consistent-workbench-toolbar rules across toolbars and AdminTable props', () => {
    const linter = new Linter({ configType: 'flat' })
    const lintToolbar = (code) =>
      linter.verify(
        code,
        [
          {
            files: ['**/*.{ts,tsx}'],
            languageOptions: {
              ecmaVersion: 'latest',
              sourceType: 'module',
              parser: tseslint.parser,
              parserOptions: { ecmaFeatures: { jsx: true } },
            },
            plugins: {
              'soha-ui': {
                rules: {
                  'consistent-workbench-toolbar': consistentWorkbenchToolbarRule,
                  'no-toolbar-small-controls': noToolbarSmallControlsRule,
                },
              },
            },
            rules: {
              'soha-ui/consistent-workbench-toolbar': 'error',
              'soha-ui/no-toolbar-small-controls': 'error',
            },
          },
        ],
        'src/features/provider-portal/sample.tsx',
      )

    const violations = lintToolbar(`
      export function BadPage() {
        return (
          <div>
            <div className="soha-portal-colleague-toolbar">
              <Input variant="filled" prefix={<SearchOutlined />} />
              <Button icon={<ReloadOutlined />} />
            </div>
            <AdminTable
              columnSettingIconOnly={false}
              toolbar={<Input prefix={<SearchOutlined />} />}
              toolbarActions={<Button size="small" type="primary">新建</Button>}
            />
          </div>
        )
      }
    `)
    expect(violations).toHaveLength(6)
    expect(violations.map((v) => v.message)).toEqual(
      expect.arrayContaining([
        expect.stringMatching(/variant="filled"/),
        expect.stringMatching(/SearchOutlined/),
        expect.stringMatching(/ReloadOutlined/),
        expect.stringMatching(/columnSettingIconOnly=\{false\}/),
        expect.stringMatching(/size="small"/),
      ]),
    )

    const clean = lintToolbar(`
      export function GoodPage() {
        return (
          <div>
            <WorkbenchListToolbar
              search={{ value: '', onChange: () => {}, placeholder: '搜索' }}
              onRefresh={() => {}}
              actions={<Segmented options={[]} />}
            />
            <AdminTable
              toolbar={<Input prefix={<AnimatedIcon name="search" />} />}
              toolbarActions={
                <>
                  <Popover content={<Button size="small">提示内操作</Button>}>
                    <ManagementIconButton tooltip="说明" icon={<AnimatedIcon name="circle-help" />} />
                  </Popover>
                  <Button type="primary">新建</Button>
                </>
              }
            />
          </div>
        )
      }
    `)
    expect(clean).toEqual([])
  })

  it('catches backup-style custom page shell, custom marketing header/eyebrow, and Card-wrapped standalone AdminTable', () => {
    const messages = lintRightPane(`
      export function BadBackupPage() {
        return (
          <div className="soha-backup-page">
            <div className="soha-backup-page__header">
              <Text className="soha-backup-page__eyebrow">设置中心 · 数据保护</Text>
              <Title level={3}>控制面加密备份与恢复</Title>
            </div>
            <Card title="备份记录">
              <AdminTable onRefresh={() => {}} columnSettingPlacement="header" />
            </Card>
          </div>
        )
      }
    `)
    expect(messages.map((item) => item.ruleId)).toEqual([
      'soha-ui/standard-page-shell',
      'soha-ui/restrained-explanatory-copy',
      'soha-ui/restrained-explanatory-copy',
      'soha-ui/no-card-wrapped-standalone-table',
    ])
  })

  it('allows standard soha-page shells, compact embedded panel-card subtables, and detail-card tables', () => {
    const messages = lintRightPane(`
      export function GoodPages() {
        return (
          <div className="soha-page soha-backup-page">
            <AdminTable onRefresh={() => {}} shellClassName="soha-management-table-shell" />
            <Card className="soha-management-panel-card soha-management-panel-card--table" title="配额">
              <AdminTable pagination={false} enableColumnSelection={false} />
            </Card>
            <Card className="soha-detail-card" title="节点">
              <AdminTable onRefresh={() => {}} />
            </Card>
          </div>
        )
      }
    `)
    expect(messages).toEqual([])
  })

  it('rejects size="small" controls inside ManagementTableToolbar while allowing overlay Modal/Drawer controls', () => {
    const violations = lintRightPane(`
      export function BadToolbar() {
        return (
          <ManagementTableToolbar>
            <Button size="small" type="primary">上传软件</Button>
            <Select size="small" />
          </ManagementTableToolbar>
        )
      }
    `)
    expect(violations.map((item) => item.ruleId)).toEqual([
      'soha-ui/no-toolbar-small-controls',
      'soha-ui/no-toolbar-small-controls',
    ])

    const clean = lintRightPane(`
      export function GoodToolbar() {
        return (
          <ManagementTableToolbar>
            <Button type="primary">上传软件</Button>
            <Drawer open>
              <Button size="small">抽屉内按钮</Button>
            </Drawer>
          </ManagementTableToolbar>
        )
      }
    `)
    expect(clean).toEqual([])
  })
})

describe('soha-ui/table-cell-format lint gate', () => {
  function lintTsx(code, filename = 'src/features/copilot/gateway/sample.tsx') {
    const linter = new Linter({ configType: 'flat' })
    return linter.verify(
      code,
      [
        {
          files: ['**/*.{ts,tsx}'],
          languageOptions: {
            ecmaVersion: 'latest',
            sourceType: 'module',
            parser: tseslint.parser,
            parserOptions: { ecmaFeatures: { jsx: true } },
          },
          plugins: {
            'soha-ui': { rules: { 'table-cell-format': tableCellFormatRule } },
          },
          rules: {
            'soha-ui/table-cell-format': 'error',
          },
        },
      ],
      filename,
    )
  }

  it('flags centered vertical table cells, deprecated direction="vertical", and unbounded dynamic Text', () => {
    const messages = lintTsx(`
      export const columns = [
        {
          title: '上游名称',
          dataIndex: 'name',
          render: (_, record) => (
            <Space direction="vertical" align="center" size={0}>
              <Text strong>{record.name}</Text>
              <Text type="secondary">{record.id}</Text>
            </Space>
          ),
        },
      ]
    `)
    expect(messages).toHaveLength(4)
    expect(messages.map((item) => item.message)).toEqual([
      expect.stringMatching(/orientation="vertical"/),
      expect.stringMatching(/left-aligned/),
      expect.stringMatching(/must set ellipsis/),
      expect.stringMatching(/must set ellipsis/),
    ])
  })

  it('accepts left-aligned vertical table cells with ellipsis or TableCellText', () => {
    const messages = lintTsx(`
      export const columns = [
        {
          title: '上游名称',
          dataIndex: 'name',
          render: (_, record) => (
            <Space orientation="vertical" size={0}>
              <Text ellipsis={{ tooltip: true }} strong>{record.name}</Text>
              <Text ellipsis={{ tooltip: true }} type="secondary">{record.id}</Text>
              <TableCellText value={record.note} />
            </Space>
          ),
        },
      ]
    `)
    expect(messages).toEqual([])
  })
})
