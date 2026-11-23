#!/usr/bin/env node

import { spawnSync } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { existsSync, readFileSync } from 'node:fs'
import { dirname, join, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  buildFeatureMap,
  defaultBaselinePath,
  gitChangedWebFiles,
  queryFeatureMap,
  selectImpactForChangedFiles,
} from './feature-map.mjs'
import {
  defaultStampPath,
  verifyBuildFreshness,
  writeBuildStamp,
} from './browser-evidence-report.mjs'
import { runContext } from './e2e-run-context.mjs'

const scriptDir = dirname(fileURLToPath(import.meta.url))
export const defaultWebRoot = resolve(scriptDir, '..')

function toRel(webRoot, p) {
  return relative(webRoot, p).split(sep).join('/')
}

export function parseLoopArgs(argv) {
  const options = {
    changed: [],
    gitChanged: false,
    query: null,
    specs: [],
    taskId: null,
    noBuild: false,
    forceBuild: false,
    writeStampOnly: false,
    dryRun: false,
    json: false,
  }
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i]
    if (arg === '--git-changed') options.gitChanged = true
    else if (arg === '--no-build') options.noBuild = true
    else if (arg === '--force-build') options.forceBuild = true
    else if (arg === '--write-stamp') options.writeStampOnly = true
    else if (arg === '--dry-run') options.dryRun = true
    else if (arg === '--json') options.json = true
    else if (arg === '--query') {
      const val = argv[++i]
      if (!val) throw new Error('--query requires a value')
      options.query = val
    } else if (arg === '--task-id') {
      const val = argv[++i]
      if (!val) throw new Error('--task-id requires an identifier')
      options.taskId = val
    } else if (arg === '--changed') {
      while (i + 1 < argv.length && !argv[i + 1].startsWith('--')) {
        options.changed.push(argv[++i])
      }
      if (options.changed.length === 0) throw new Error('--changed requires at least one file path')
    } else if (arg === '--spec') {
      while (i + 1 < argv.length && !argv[i + 1].startsWith('--')) {
        options.specs.push(argv[++i])
      }
      if (options.specs.length === 0) throw new Error('--spec requires at least one spec path')
    } else if (arg === '--help' || arg === '-h') {
      console.log(`Usage: node scripts/verify-browser-loop.mjs [options]

Options:
  --changed <path...>    Select browser specs for changed Web files via Feature Map.
  --git-changed          Select browser specs from uncommitted Git changes under web/.
  --query <term>         Select browser specs matching a UI title, route ID, path, or domain.
  --spec <spec...>       Run explicit e2e/ui-mock or e2e/visual spec(s).
  --task-id <id>         Explicit SOHA_E2E_TASK_ID (default: auto-generated isolated ID).
  --no-build             Fail closed if web/dist is missing or stale instead of rebuilding.
  --force-build          Rebuild web/dist unconditionally before running Playwright.
  --write-stamp          Write .tmp/build-stamp.json for an already-built web/dist and exit.
  --dry-run              Print resolved Feature Map impact, build freshness, and command without running.
  --json                 Print machine-readable JSON receipt.`)
      process.exit(0)
    } else {
      throw new Error(`Unknown option: ${arg}`)
    }
  }
  return options
}

function loadOrBuildFeatureMap(webRoot, baselinePath = defaultBaselinePath) {
  if (existsSync(baselinePath)) {
    return JSON.parse(readFileSync(baselinePath, 'utf8'))
  }
  return buildFeatureMap(webRoot)
}

export function resolveLoopPlan(options, { webRoot = defaultWebRoot } = {}) {
  const featureMap = loadOrBuildFeatureMap(
    webRoot,
    resolve(webRoot, 'scripts/baselines/feature-map.json'),
  )
  let selectedSpecs
  let matchedDomains = []
  let matchedRouteIds = []
  let vitestSpecs = []
  let cliHints = []

  if (options.specs.length > 0) {
    selectedSpecs = options.specs.map((s) => (s.startsWith('web/') ? s.slice(4) : s))
    for (const specPath of selectedSpecs) {
      const entry = featureMap.specs.find((item) => item.spec === specPath)
      if (entry) {
        matchedDomains.push(...entry.domains)
        matchedRouteIds.push(...entry.routeIds)
      }
    }
    matchedDomains = [...new Set(matchedDomains)].sort()
    matchedRouteIds = [...new Set(matchedRouteIds)].sort()
  } else if (options.query) {
    const result = queryFeatureMap(featureMap, options.query, webRoot)
    selectedSpecs = result.playwrightSpecs
    matchedDomains = result.domains
    matchedRouteIds = result.routes.map((r) => r.id)
    cliHints = result.cliHints
  } else if (options.gitChanged || options.changed.length > 0) {
    const paths = options.gitChanged ? gitChangedWebFiles(webRoot) : options.changed
    const impact = selectImpactForChangedFiles(featureMap, paths, webRoot)
    selectedSpecs = impact.playwrightSpecs
    matchedDomains = impact.domains
    matchedRouteIds = impact.routeIds
    vitestSpecs = impact.vitestSpecs
    cliHints = impact.cliHints
  } else {
    selectedSpecs = ['e2e/ui-mock/baseline.spec.ts']
    matchedDomains = ['platform']
  }

  for (const spec of selectedSpecs) {
    if (!/^e2e\/(?:ui-mock|visual)\/.*\.spec\.ts$/.test(spec)) {
      throw new Error(`BLOCKED: verify:browser only runs ui-mock/visual specs, got '${spec}'`)
    }
    if (!existsSync(resolve(webRoot, spec))) {
      throw new Error(`BLOCKED: Playwright spec not found: ${spec}`)
    }
  }

  if (selectedSpecs.length === 0) {
    throw new Error('BLOCKED: zero Playwright specs matched the requested query/paths')
  }

  const freshness = verifyBuildFreshness({
    webRoot,
    repoRoot: resolve(webRoot, '..'),
    stampPath: defaultStampPath(webRoot),
  })

  const taskId = options.taskId ?? `loop-${Date.now().toString(36)}`
  const executionId = randomUUID()
  const context = runContext(
    { SOHA_E2E_TASK_ID: taskId, SOHA_E2E_EXECUTION_ID: executionId },
    webRoot,
  )

  return {
    taskId,
    executionId,
    domains: matchedDomains,
    routeIds: matchedRouteIds,
    vitestSpecs,
    playwrightSpecs: selectedSpecs,
    cliHints,
    buildFreshness: {
      fresh: freshness.fresh,
      reason: freshness.reason,
      willBuild: options.forceBuild || (!freshness.fresh && !options.noBuild),
    },
    artifacts: {
      reportDir: toRel(webRoot, context.root),
      manifest: toRel(webRoot, context.manifest),
      evidenceSummary: toRel(webRoot, join(context.root, 'evidence-summary.md')),
    },
  }
}

export function executeLoop(options, { webRoot = defaultWebRoot, runner = spawnSync } = {}) {
  const repoRoot = resolve(webRoot, '..')
  const stampPath = defaultStampPath(webRoot)

  if (options.writeStampOnly) {
    const stamp = writeBuildStamp({ webRoot, repoRoot, stampPath })
    if (!stamp) {
      throw new Error('BLOCKED: cannot write build stamp (web/dist or git repository missing)')
    }
    return { status: 'stamped', stamp }
  }

  const plan = resolveLoopPlan(options, { webRoot })
  if (!plan.buildFreshness.fresh && options.noBuild) {
    throw new Error(
      `BLOCKED: web/dist is stale or missing (${plan.buildFreshness.reason}); omit --no-build or run 'npm run build' first`,
    )
  }

  if (options.dryRun) {
    return { status: 'dry-run', ...plan }
  }

  let rebuilt = false
  if (plan.buildFreshness.willBuild) {
    const npmCmd = process.platform === 'win32' ? 'npm.cmd' : 'npm'
    const buildRes = runner(npmCmd, ['run', 'build'], {
      cwd: webRoot,
      stdio: options.json ? ['ignore', 'pipe', 'pipe'] : 'inherit',
      encoding: 'utf8',
    })
    if (buildRes.status !== 0) {
      throw new Error(
        `web build failed with exit code ${buildRes.status ?? 1}${buildRes.stderr ? `\n${buildRes.stderr}` : ''}`,
      )
    }
    writeBuildStamp({ webRoot, repoRoot, stampPath })
    rebuilt = true
  }

  const e2eEnv = {
    ...process.env,
    SOHA_E2E_TASK_ID: plan.taskId,
    SOHA_E2E_EXECUTION_ID: plan.executionId,
  }
  const e2eRes = runner(
    process.execPath,
    ['scripts/run-e2e.mjs', 'mock', ...plan.playwrightSpecs],
    {
      cwd: webRoot,
      env: e2eEnv,
      stdio: options.json ? ['ignore', 'pipe', 'pipe'] : 'inherit',
      encoding: 'utf8',
    },
  )

  const manifestAbs = resolve(webRoot, plan.artifacts.manifest)
  const manifest = existsSync(manifestAbs) ? JSON.parse(readFileSync(manifestAbs, 'utf8')) : null
  const passed = e2eRes.status === 0 && manifest?.result === 'PASS'

  return {
    status: passed ? 'passed' : 'failed',
    exitCode: passed ? 0 : e2eRes.status || 1,
    rebuiltDist: rebuilt,
    reusedFreshDist: !rebuilt,
    ...plan,
    buildFreshness: rebuilt
      ? { fresh: true, reason: 'rebuilt_and_stamped', willBuild: false }
      : plan.buildFreshness,
    buildAttestation: manifest?.buildAttestation ?? null,
    manifestResult: manifest?.result ?? 'UNKNOWN',
    elapsedMs: manifest?.elapsedMs ?? null,
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    const options = parseLoopArgs(process.argv.slice(2))
    const result = executeLoop(options)
    if (options.json) {
      console.log(JSON.stringify(result, null, 2))
    } else if (result.status === 'stamped') {
      if (result.stamp) {
        console.log(`Recorded Web build stamp for ${result.stamp.source.commit.slice(0, 8)}`)
      }
    } else if (result.status === 'dry-run') {
      console.log(`Dry run (${result.taskId}):`)
      console.log(
        `  Build status: ${result.buildFreshness.reason} (willBuild=${result.buildFreshness.willBuild})`,
      )
      console.log(
        `  Playwright specs (${result.playwrightSpecs.length}): ${result.playwrightSpecs.join(' ')}`,
      )
      console.log(`  Evidence output: ${result.artifacts.evidenceSummary}`)
    } else {
      console.log(
        `Browser verification ${result.status.toUpperCase()} (${result.reusedFreshDist ? 'reused fresh dist' : 'rebuilt dist'}): ${result.artifacts.evidenceSummary}`,
      )
    }
    if (result.exitCode && result.exitCode !== 0) process.exit(result.exitCode)
  } catch (error) {
    console.error(error.message)
    process.exit(2)
  }
}
