import { execFileSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import {
  renderEvidenceSummary,
  verifyBuildFreshness,
  writeBuildStamp,
} from './browser-evidence-report.mjs'
import { executeLoop, parseLoopArgs, resolveLoopPlan } from './verify-browser-loop.mjs'

const cleanups = []
afterEach(() => {
  for (const fn of cleanups.splice(0).reverse()) fn()
})

function createGitWebFixture() {
  const repoRoot = mkdtempSync(join(tmpdir(), 'soha-browser-loop-'))
  cleanups.push(() => rmSync(repoRoot, { recursive: true, force: true }))
  const webRoot = join(repoRoot, 'web')
  mkdirSync(join(webRoot, 'src/features/demo'), { recursive: true })
  mkdirSync(join(webRoot, 'src/routes'), { recursive: true })
  mkdirSync(join(webRoot, 'e2e/ui-mock'), { recursive: true })
  writeFileSync(
    join(webRoot, 'src/routes/fallback-routes.ts'),
    `export const fallbackRoutes = defineRoutes([{ meta: { id: 'fallback', path: '*', title: '404' }, shell: 'app', redirectTo: '/' }])`,
  )
  writeFileSync(
    join(webRoot, 'src/features/demo/page.tsx'),
    'export default function Demo() { return null }\n',
  )
  writeFileSync(
    join(webRoot, 'src/features/demo/routes.ts'),
    `export const demoRoutes = defineRoutes([{ meta: { id: 'demo-page', path: '/demo', title: '演示控制台', permissionKey: 'demo.view' }, load: () => import('./page') }])`,
  )
  writeFileSync(
    join(webRoot, 'e2e/ui-mock/demo.spec.ts'),
    `import { test } from '@playwright/test'\ntest('demo smoke', async ({ page }) => { await page.goto('/demo') })\n`,
  )
  const git = (...args) => execFileSync('git', ['-C', repoRoot, ...args])
  git('init', '--quiet')
  git('add', '.')
  git(
    '-c',
    'user.name=Test',
    '-c',
    'user.email=test@example.invalid',
    'commit',
    '--quiet',
    '-m',
    'init',
  )
  return { repoRoot, webRoot }
}

function writeFakeDist(webRoot, assetTag = 'v1') {
  mkdirSync(join(webRoot, 'dist/.vite'), { recursive: true })
  writeFileSync(join(webRoot, 'dist/index.html'), `<div id="root">${assetTag}</div>\n`)
  writeFileSync(join(webRoot, 'dist/.vite/manifest.json'), JSON.stringify({ entry: assetTag }))
}

describe('build freshness stamp and stale-dist prevention', () => {
  it('detects missing dist, missing stamp, post-build source edits, and external dist tampering', () => {
    const { repoRoot, webRoot } = createGitWebFixture()

    expect(verifyBuildFreshness({ webRoot, repoRoot })).toMatchObject({
      fresh: false,
      reason: 'dist_missing',
    })

    writeFakeDist(webRoot, 'v1')
    expect(verifyBuildFreshness({ webRoot, repoRoot })).toMatchObject({
      fresh: false,
      reason: 'stamp_missing',
    })

    const stamp = writeBuildStamp({ webRoot, repoRoot })
    expect(stamp?.schema).toBe(1)
    expect(verifyBuildFreshness({ webRoot, repoRoot })).toMatchObject({
      fresh: true,
      reason: 'fresh',
    })

    // Source modified after build -> immediately stale!
    writeFileSync(
      join(webRoot, 'src/features/demo/page.tsx'),
      'export default function Demo() { return <div/> }\n',
    )
    expect(verifyBuildFreshness({ webRoot, repoRoot })).toMatchObject({
      fresh: false,
      reason: 'source_changed_since_build',
    })

    // Refresh stamp, verify editing an E2E spec does NOT invalidate bundle stamp, then tamper with dist!
    writeBuildStamp({ webRoot, repoRoot })
    writeFileSync(
      join(webRoot, 'e2e/ui-mock/demo.spec.ts'),
      `import { test } from '@playwright/test'\ntest('updated e2e only', async ({ page }) => { await page.goto('/demo') })\n`,
    )
    expect(verifyBuildFreshness({ webRoot, repoRoot }).fresh).toBe(true)
    writeFakeDist(webRoot, 'tampered-dist')
    expect(verifyBuildFreshness({ webRoot, repoRoot })).toMatchObject({
      fresh: false,
      reason: 'dist_modified_outside_build',
    })
  })

  it('rejects symlinked stamp paths without touching targets', () => {
    const { repoRoot, webRoot } = createGitWebFixture()
    writeFakeDist(webRoot, 'v1')
    const outside = mkdtempSync(join(tmpdir(), 'soha-stamp-outside-'))
    cleanups.push(() => rmSync(outside, { recursive: true, force: true }))
    const targetFile = join(outside, 'keep.json')
    writeFileSync(targetFile, 'keep')
    mkdirSync(join(webRoot, '.tmp'), { recursive: true })
    const stampPath = join(webRoot, '.tmp/build-stamp.json')
    symlinkSync(targetFile, stampPath)
    expect(() => writeBuildStamp({ webRoot, repoRoot, stampPath })).toThrow('BLOCKED')
  })
})

describe('verify-browser-loop orchestration and reviewer evidence summary', () => {
  it('blocks --no-build on stale dist, rebuilds when stale, and skips build when fresh', () => {
    const { webRoot } = createGitWebFixture()
    const optsNoBuild = parseLoopArgs(['--changed', 'src/features/demo/page.tsx', '--no-build'])
    expect(() => executeLoop(optsNoBuild, { webRoot })).toThrow(
      /BLOCKED: web\/dist is stale or missing/,
    )

    const calls = []
    const mockRunner = (cmd, args, opts) => {
      calls.push([cmd, ...args])
      if (args[0] === 'run' && args[1] === 'build') {
        writeFakeDist(webRoot, 'built-v1')
      } else if (args[0] === 'scripts/run-e2e.mjs') {
        const taskDir = join(
          webRoot,
          'test-results/tasks',
          opts.env.SOHA_E2E_TASK_ID,
          opts.env.SOHA_E2E_EXECUTION_ID,
        )
        mkdirSync(taskDir, { recursive: true })
        writeFileSync(
          join(taskDir, 'run-manifest.json'),
          JSON.stringify({ result: 'PASS', elapsedMs: 420 }),
        )
      }
      return { status: 0, stdout: '', stderr: '' }
    }

    const firstRun = executeLoop(
      parseLoopArgs([
        '--changed',
        'src/features/demo/page.tsx',
        '--task-id',
        'task139-loop',
        '--json',
      ]),
      { webRoot, runner: mockRunner },
    )
    expect(firstRun.status).toBe('passed')
    expect(firstRun.rebuiltDist).toBe(true)
    expect(firstRun.playwrightSpecs).toEqual(['e2e/ui-mock/demo.spec.ts'])
    expect(calls.length).toBe(2)

    // Second run with unchanged source reuses fresh dist without running npm run build!
    calls.length = 0
    const secondRun = executeLoop(
      parseLoopArgs([
        '--changed',
        'src/features/demo/page.tsx',
        '--task-id',
        'task139-loop',
        '--json',
      ]),
      { webRoot, runner: mockRunner },
    )
    expect(secondRun.status).toBe('passed')
    expect(secondRun.reusedFreshDist).toBe(true)
    expect(calls.length).toBe(1)
    expect(calls[0][1]).toBe('scripts/run-e2e.mjs')

    // Rejects --write-stamp when dist is missing, and returns non-zero exitCode when manifestResult !== PASS
    const emptyFixture = createGitWebFixture()
    expect(() =>
      executeLoop(parseLoopArgs(['--write-stamp']), { webRoot: emptyFixture.webRoot }),
    ).toThrow(/BLOCKED: cannot write build stamp/)

    const manifestFailRun = executeLoop(
      parseLoopArgs(['--changed', 'src/features/demo/page.tsx', '--task-id', 'task139-fail']),
      {
        webRoot,
        runner: (cmd, args, opts) => {
          if (args[0] === 'scripts/run-e2e.mjs') {
            const taskDir = join(
              webRoot,
              'test-results/tasks',
              opts.env.SOHA_E2E_TASK_ID,
              opts.env.SOHA_E2E_EXECUTION_ID,
            )
            mkdirSync(taskDir, { recursive: true })
            writeFileSync(
              join(taskDir, 'run-manifest.json'),
              JSON.stringify({ result: 'FAIL', elapsedMs: 100 }),
            )
          }
          return { status: 0, stdout: '', stderr: '' }
        },
      },
    )
    expect(manifestFailRun.status).toBe('failed')
    expect(manifestFailRun.exitCode).toBe(1)

    // Rejects non-ui-mock/visual specs in verify:browser
    expect(() =>
      resolveLoopPlan(parseLoopArgs(['--spec', 'e2e/flows/delete-crd.spec.ts']), { webRoot }),
    ).toThrow(/only runs ui-mock\/visual specs/)
  })

  it('renders reviewer-ready Markdown evidence with Feature Map table, Mermaid trace, and non-zero failure counts', async () => {
    const { serializeBrowserTrace } = await import('../e2e/fixtures/mock-app.ts')
    expect(
      serializeBrowserTrace({
        fatal: ['pageerror boom'],
        failures: ['/broken.js'],
        missing: ['external origin blocked'],
        requests: [],
      }),
    ).toMatchObject({ fatalCount: 1, failureCount: 1, missingCount: 1 })

    const summary = renderEvidenceSummary(
      {
        result: 'PASS',
        taskId: 'task139',
        executionId: 'exec-1',
        mode: 'ui-mock',
        elapsedMs: 1234,
        sources: { web: { commit: 'a'.repeat(40), dirtyPatchDigest: 'b'.repeat(64) } },
        artifact: { indexDigest: 'c'.repeat(64), manifestDigest: 'd'.repeat(64) },
        tests: [
          {
            name: 'workflow save 409 conflict and retry',
            result: 'passed',
            file: 'e2e/ui-mock/task52-delivery-config.spec.ts',
            trace: {
              navigations: ['/applications/app-1/workflows/design?bindingId=env-1'],
              apiTrace: [
                { method: 'GET', path: '/api/v1/applications', status: 200 },
                {
                  method: 'PUT',
                  path: '/api/v1/applications/app-1/application-environments/env-1/workflow',
                  status: 409,
                },
                {
                  method: 'PUT',
                  path: '/api/v1/applications/app-1/application-environments/env-1/workflow',
                  status: 200,
                },
              ],
              fatalCount: 1,
              failureCount: 2,
              missingCount: 3,
            },
            attachments: ['/tmp/candidate-light-1440.png'],
          },
        ],
      },
      {
        routes: [
          {
            id: 'application-workflow-designer',
            title: '工作流设计',
            path: '/applications/:applicationId/workflows/design',
            aliases: [],
            domain: 'delivery',
            permissions: ['delivery.workflows.manage'],
          },
        ],
      },
      { fresh: true, reason: 'fresh' },
    )

    expect(summary).toContain('ATTESTED (source == dist)')
    expect(summary).toContain('`application-workflow-designer` | 工作流设计')
    expect(summary).toContain('```mermaid\nflowchart LR')
    expect(summary).toContain('-> 409')
    expect(summary).toContain('`1 / 2 / 3`')
    expect(summary).toContain('`candidate-light-1440.png`')
  })
})
