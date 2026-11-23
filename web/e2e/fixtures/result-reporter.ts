import { existsSync, lstatSync, readFileSync, writeFileSync } from 'node:fs'
import { join, relative, resolve, sep } from 'node:path'
import type { FullResult, Reporter, TestCase, TestResult } from '@playwright/test/reporter'
import { runContext } from '../../scripts/e2e-run-context.mjs'
import {
  renderEvidenceSummary,
  verifyBuildFreshness,
} from '../../scripts/browser-evidence-report.mjs'

type RecordedTest = {
  name: string
  result: string
  file?: string
  trace?: {
    navigations?: string[]
    apiTrace?: { method: string; path: string; status: number }[]
    fatalCount?: number
    failureCount?: number
    missingCount?: number
  }
  attachments?: string[]
}

export default class ResultReporter implements Reporter {
  constructor() {
    if (
      !process.env.SOHA_E2E_MANAGED_RUN ||
      process.env.SOHA_E2E_MANAGED_RUN !== runContext().executionId
    )
      throw new Error(
        'BLOCKED: use npm run test:e2e (or the real/AI entry) to acquire run resources',
      )
  }
  tests: RecordedTest[] = []
  onTestEnd(test: TestCase, result: TestResult) {
    const entry: RecordedTest = { name: test.title, result: result.status }
    const traceAnn = [...result.annotations]
      .reverse()
      .find((ann) => ann.type === 'soha-runtime-trace' && ann.description)
    if (traceAnn?.description) {
      entry.file = relative(process.cwd(), test.location.file).split(sep).join('/')
      try {
        entry.trace = JSON.parse(traceAnn.description)
      } catch {
        // Ignore malformed annotation payload.
      }
      const attachmentNames = result.attachments.map((att) => att.path || att.name).filter(Boolean)
      if (attachmentNames.length > 0) entry.attachments = attachmentNames
    }
    this.tests.push(entry)
  }
  onEnd(result: FullResult) {
    const run = runContext()
    const path = run.manifest
    const manifest = JSON.parse(readFileSync(path, 'utf8'))
    if (manifest.executionId !== run.executionId || manifest.taskId !== run.taskId)
      throw new Error('BLOCKED: report identity changed during execution')
    if (manifest.result === 'BLOCKED') return
    const isSyntheticMock = manifest.mode === 'ui-mock'
    const stampCheck = isSyntheticMock ? verifyBuildFreshness({ webRoot: process.cwd() }) : null
    Object.assign(manifest, {
      result:
        result.status === 'passed' &&
        this.tests.length > 0 &&
        this.tests.every((test) => test.result === 'passed')
          ? 'PASS'
          : 'FAIL',
      elapsedMs: result.duration,
      ...(stampCheck
        ? {
            buildAttestation: stampCheck.fresh ? 'ATTESTED' : `UNATTESTED:${stampCheck.reason}`,
          }
        : {}),
      tests: isSyntheticMock
        ? this.tests
        : this.tests.map(({ name, result: testStatus }) => ({ name, result: testStatus })),
    })
    writeFileSync(path, JSON.stringify(manifest, null, 2), { mode: 0o600 })

    if (isSyntheticMock) {
      const featureMapPath = resolve(process.cwd(), 'scripts/baselines/feature-map.json')
      const featureMap = existsSync(featureMapPath)
        ? JSON.parse(readFileSync(featureMapPath, 'utf8'))
        : null
      const summaryPath = join(run.root, 'evidence-summary.md')
      if (!existsSync(summaryPath) || !lstatSync(summaryPath).isSymbolicLink()) {
        const markdown = renderEvidenceSummary(manifest, featureMap, stampCheck)
        writeFileSync(summaryPath, markdown, { mode: 0o600 })
      }
    }
  }
}
