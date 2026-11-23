#!/usr/bin/env node

import { spawnSync } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { existsSync, lstatSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, join, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import ts from 'typescript'
import {
  defaultStampPath,
  matchVisitedRoutes,
  verifyBuildFreshness,
  writeBuildStamp,
} from './browser-evidence-report.mjs'
import { reservePreviewPort } from './e2e-run-context.mjs'
import { buildFeatureMap } from './feature-map.mjs'

const scriptDir = dirname(fileURLToPath(import.meta.url))
export const defaultWebRoot = resolve(scriptDir, '..')

const IDENTIFIER_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/
const MUTATING_METHODS = new Set(['POST', 'PUT', 'PATCH', 'DELETE'])
const SAFE_SESSION_LIFECYCLE_POSTS = new Set(['/api/v1/auth/refresh', '/api/v1/auth/logout'])

export function isBlockedLocalLiveMutation(method, pathname, allowMutations = false) {
  if (allowMutations) return false
  const upper = String(method ?? '').toUpperCase()
  if (!MUTATING_METHODS.has(upper)) return false
  if (upper === 'POST' && SAFE_SESSION_LIFECYCLE_POSTS.has(pathname)) return false
  return true
}

const SECRET_REDACTION_RULES = [
  [/(bearer\s+)[A-Za-z0-9._~+/=-]+/gi, '$1[REDACTED]'],
  [/(\bsoha_token\s*=\s*)[^\s"';&]+/gi, '$1[REDACTED]'],
  [/\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b/g, '[REDACTED_JWT]'],
  [/\bsk-[A-Za-z0-9_-]{12,}\b/g, '[REDACTED_KEY]'],
  [/((?:authorization|cookie|set-cookie)\s*:\s*)[^\r\n]+/gi, '$1[REDACTED]'],
  [/([?&](?:[a-z0-9_]*_?)?(?:token|api_?key|password|secret|code)=)[^&#\s]+/gi, '$1[REDACTED]'],
  [
    /("(?:[a-z0-9_]*_?)?(?:token|accessToken|refreshToken|api_?key|apiKey|password|secret)"\s*:\s*")[^"]*(")/gi,
    '$1[REDACTED]$2',
  ],
]

export function redactSecrets(input) {
  let cleaned = String(input ?? '')
  for (const [pattern, replacement] of SECRET_REDACTION_RULES) {
    cleaned = cleaned.replace(pattern, replacement)
  }
  return cleaned
}

export function validateLoopbackOrigin(rawUrl, label = 'baseURL') {
  let parsed
  try {
    parsed = new URL(String(rawUrl ?? ''))
  } catch {
    throw new Error(`BLOCKED: invalid ${label} '${rawUrl}' (expected http://127.0.0.1:<port>)`)
  }
  if (parsed.protocol !== 'http:') {
    throw new Error(
      `BLOCKED: ${label} must use http:// loopback protocol, got '${parsed.protocol}'`,
    )
  }
  if (parsed.username || parsed.password) {
    throw new Error(`BLOCKED: ${label} must not embed credentials`)
  }
  if (parsed.hostname !== '127.0.0.1' && parsed.hostname !== 'localhost') {
    throw new Error(
      `BLOCKED: ${label} must target loopback 127.0.0.1 or localhost, got '${parsed.hostname}'`,
    )
  }
  const port = parsed.port ? Number(parsed.port) : 80
  if (!Number.isInteger(port) || port < 1024 || port > 65535) {
    throw new Error(`BLOCKED: ${label} port must be in 1024..65535, got '${parsed.port || 80}'`)
  }
  return parsed.origin
}

function ensurePrivateDir(dirPath) {
  mkdirSync(dirPath, { recursive: true, mode: 0o700 })
  const st = lstatSync(dirPath)
  if (!st.isDirectory() || st.isSymbolicLink()) {
    throw new Error(`BLOCKED: probe directory must not be a symlink: ${dirPath}`)
  }
}

function assertSafeOutputFile(filePath) {
  if (existsSync(filePath) && lstatSync(filePath).isSymbolicLink()) {
    throw new Error(`BLOCKED: probe output path must not be a symlink: ${filePath}`)
  }
}

function toRel(webRoot, targetPath) {
  return relative(webRoot, targetPath).split(sep).join('/')
}

function findSelectorEqualsIndex(text) {
  let bracketDepth = 0
  let quoteChar = null
  for (let i = 0; i < text.length; i += 1) {
    const ch = text[i]
    if (quoteChar) {
      if (ch === '\\') i += 1
      else if (ch === quoteChar) quoteChar = null
      continue
    }
    if (ch === '"' || ch === "'") quoteChar = ch
    else if (ch === '[') bracketDepth += 1
    else if (ch === ']' && bracketDepth > 0) bracketDepth -= 1
    else if (ch === '=' && bracketDepth === 0) return i
  }
  return -1
}

export function parseStepSpec(rawSpec) {
  const text = String(rawSpec ?? '').trim()
  const colonIdx = text.indexOf(':')
  if (colonIdx <= 0) {
    throw new Error(
      `Invalid --step '${text}'. Expected <goto|expectText|expectSelector|clickRole|clickSelector|fillSelector>:<value>`,
    )
  }
  const type = text.slice(0, colonIdx)
  const rest = text.slice(colonIdx + 1)
  if (!rest) {
    throw new Error(`Step '${type}' requires a non-empty value`)
  }

  if (type === 'goto') {
    if (!rest.startsWith('/') || rest.startsWith('//')) {
      throw new Error(`goto step must use a relative app path starting with '/', got '${rest}'`)
    }
    return { type: 'goto', value: rest }
  }
  if (type === 'expectText' || type === 'expectSelector' || type === 'clickSelector') {
    return { type, value: rest }
  }
  if (type === 'clickRole') {
    const roleSplit = rest.indexOf(':')
    if (roleSplit <= 0 || roleSplit === rest.length - 1) {
      throw new Error(`clickRole requires '<role>:<accessibleName>', got '${rest}'`)
    }
    return {
      type: 'clickRole',
      role: rest.slice(0, roleSplit),
      name: rest.slice(roleSplit + 1),
      value: rest,
    }
  }
  if (type === 'fillSelector') {
    const eqIdx = findSelectorEqualsIndex(rest)
    if (eqIdx <= 0) {
      throw new Error(`fillSelector requires '<selector>=<value>', got '${rest}'`)
    }
    return {
      type: 'fillSelector',
      selector: rest.slice(0, eqIdx),
      fillValue: rest.slice(eqIdx + 1),
      value: rest,
    }
  }
  throw new Error(
    `Unknown step type '${type}'. Supported: goto, expectText, expectSelector, clickRole, clickSelector, fillSelector`,
  )
}

export function parseProbeArgs(argv) {
  const options = {
    mode: null,
    flow: null,
    url: null,
    steps: [],
    baseUrl: null,
    apiServer: 'http://127.0.0.1:8080',
    profile: 'local',
    clusterId: null,
    skipCliSmoke: false,
    collectLogs: false,
    allowMutations: false,
    syntheticFallback: false,
    screenshot: null,
    noBuild: false,
    forceBuild: false,
    probeId: null,
    timeoutMs: 15_000,
    dryRun: false,
    json: false,
  }

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i]
    if (arg === '--skip-cli-smoke') options.skipCliSmoke = true
    else if (arg === '--collect-logs') options.collectLogs = true
    else if (arg === '--allow-mutations') options.allowMutations = true
    else if (arg === '--synthetic-fallback') options.syntheticFallback = true
    else if (arg === '--screenshot') options.screenshot = true
    else if (arg === '--no-screenshot') options.screenshot = false
    else if (arg === '--no-build') options.noBuild = true
    else if (arg === '--force-build') options.forceBuild = true
    else if (arg === '--dry-run') options.dryRun = true
    else if (arg === '--json') options.json = true
    else if (arg === '--mode') {
      const val = argv[++i]
      if (val !== 'preview-mock' && val !== 'local-live') {
        throw new Error(`--mode must be 'preview-mock' or 'local-live', got '${val}'`)
      }
      options.mode = val
    } else if (arg === '--flow') {
      const val = argv[++i]
      if (!val) throw new Error('--flow requires a playbook flow ID')
      options.flow = val
    } else if (arg === '--url') {
      const val = argv[++i]
      if (!val || !val.startsWith('/') || val.startsWith('//')) {
        throw new Error("--url requires a relative path starting with '/'")
      }
      options.url = val
    } else if (arg === '--step') {
      const val = argv[++i]
      if (!val) throw new Error('--step requires a step specification')
      options.steps.push(parseStepSpec(val))
    } else if (arg === '--expect-text') {
      const val = argv[++i]
      if (!val) throw new Error('--expect-text requires text')
      options.steps.push({ type: 'expectText', value: val })
    } else if (arg === '--expect-selector') {
      const val = argv[++i]
      if (!val) throw new Error('--expect-selector requires a selector')
      options.steps.push({ type: 'expectSelector', value: val })
    } else if (arg === '--base-url') {
      const val = argv[++i]
      if (!val) throw new Error('--base-url requires a loopback URL')
      options.baseUrl = val
    } else if (arg === '--api-server') {
      const val = argv[++i]
      if (!val) throw new Error('--api-server requires a loopback URL')
      options.apiServer = val
    } else if (arg === '--profile') {
      const val = argv[++i]
      if (!val || !IDENTIFIER_PATTERN.test(val)) {
        throw new Error('--profile requires a valid profile identifier')
      }
      options.profile = val
    } else if (arg === '--cluster-id') {
      const val = argv[++i]
      if (!val || !IDENTIFIER_PATTERN.test(val)) {
        throw new Error('--cluster-id requires a valid cluster identifier')
      }
      options.clusterId = val
    } else if (arg === '--probe-id') {
      const val = argv[++i]
      if (!val || !IDENTIFIER_PATTERN.test(val)) {
        throw new Error('--probe-id must match [A-Za-z0-9][A-Za-z0-9_-]{0,63}')
      }
      options.probeId = val
    } else if (arg === '--timeout-ms') {
      const val = Number(argv[++i])
      if (!Number.isInteger(val) || val < 1000 || val > 60_000) {
        throw new Error('--timeout-ms must be 1000..60000')
      }
      options.timeoutMs = val
    } else if (arg === '--help' || arg === '-h') {
      console.log(`Usage: node scripts/probe-browser.mjs [options]

Developer inner-loop browser & backend log probe (does not replace disposable-container test:flow:real).

Options:
  --flow <flowId>            Execute a Feature Playbook user flow from docs/feature-playbooks.json.
  --url <path>               Initial relative route path (default: /clusters).
  --step <type:value>        Repeatable interactive step:
                             goto:/path | expectText:text | expectSelector:css |
                             clickRole:role:name | clickSelector:css | fillSelector:css=val
  --expect-text <text>       Shorthand for --step expectText:<text>.
  --expect-selector <css>    Shorthand for --step expectSelector:<css>.
  --mode <mode>              'preview-mock' (default) or 'local-live' (auto if --base-url set).
  --base-url <url>           Loopback frontend URL for local-live (default: http://127.0.0.1:5173).
  --api-server <url>         Loopback backend URL for smoke-local-cli preflight (default: http://127.0.0.1:8080).
  --profile <name>           Soha CLI profile for local-live preflight/logs (default: local).
  --cluster-id <id>          Cluster ID for 'soha logs query --source cluster' when --collect-logs is set.
  --collect-logs             Collect redacted backend audit/cluster logs via Soha CLI after probe steps.
  --skip-cli-smoke           Skip smoke-local-cli.py preflight in local-live mode (marks UNVERIFIED).
  --allow-mutations          Allow POST/PUT/PATCH/DELETE /api/* requests in local-live mode (blocked by default).
  --synthetic-fallback       Return empty {data:[],items:[]} for unmocked GET /api/* in preview-mock mode.
  --screenshot / --no-screenshot  Capture viewport PNGs (default: on in preview-mock, off in local-live).
  --no-build / --force-build Control web/dist freshness rebuild in preview-mock mode.
  --dry-run                  Resolve and print probe plan without starting Vite or Chromium.
  --json                     Emit machine-readable JSON receipt.`)
      process.exit(0)
    } else {
      throw new Error(`Unknown option: ${arg}`)
    }
  }

  const resolvedMode = options.mode ?? (options.baseUrl ? 'local-live' : 'preview-mock')
  if (resolvedMode === 'preview-mock' && options.baseUrl) {
    throw new Error("BLOCKED: --base-url cannot be combined with --mode 'preview-mock'")
  }
  options.mode = resolvedMode
  if (options.screenshot === null) {
    options.screenshot = resolvedMode === 'preview-mock'
  }
  return options
}

function loadOrBuildFeatureMap(webRoot) {
  const baseline = resolve(webRoot, 'scripts/baselines/feature-map.json')
  if (existsSync(baseline)) {
    return JSON.parse(readFileSync(baseline, 'utf8'))
  }
  return buildFeatureMap(webRoot)
}

export function loadBaselineResponse(webRoot = defaultWebRoot) {
  const fixturePath = resolve(webRoot, 'e2e/fixtures/baseline-data.ts')
  const source = readFileSync(fixturePath, 'utf8')
  const transpiled = ts.transpileModule(source, {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
    },
  }).outputText
  const moduleExports = {}
  const evaluate = new Function('exports', transpiled)
  evaluate(moduleExports)
  if (typeof moduleExports.baselineResponse !== 'function') {
    throw new Error(`Failed to load baselineResponse from ${fixturePath}`)
  }
  return moduleExports.baselineResponse
}

function normalizeStepObject(step) {
  if (step.type === 'clickRole' && (!step.role || !step.name)) {
    return parseStepSpec(`clickRole:${step.value}`)
  }
  if (step.type === 'fillSelector' && (!step.selector || step.fillValue === undefined)) {
    return parseStepSpec(`fillSelector:${step.value}`)
  }
  return step
}

export function resolveProbePlan(options, { webRoot = defaultWebRoot } = {}) {
  const featureMap = loadOrBuildFeatureMap(webRoot)
  const flows = featureMap.playbooks?.flows ?? []
  const landmarks = featureMap.playbooks?.landmarks ?? []
  const landmarkById = new Map(landmarks.map((l) => [l.id, l]))

  let selectedFlow = null
  let entryPath = options.url
  const resolvedSteps = []

  if (options.flow) {
    selectedFlow = flows.find((f) => f.id === options.flow)
    if (!selectedFlow) {
      const sampleIds = flows
        .slice(0, 8)
        .map((f) => f.id)
        .join(', ')
      throw new Error(
        `Unknown playbook flow '${options.flow}'. Available flows include: ${sampleIds}`,
      )
    }
    entryPath ??= selectedFlow.probe?.entryPath ?? selectedFlow.entryPath
    if (selectedFlow.probe?.steps?.length) {
      for (const s of selectedFlow.probe.steps) resolvedSteps.push(normalizeStepObject(s))
    } else if (options.steps.length === 0) {
      const primaryLandmark = landmarkById.get(selectedFlow.landmarkIds?.[0])
      resolvedSteps.push({
        type: 'expectSelector',
        value: primaryLandmark?.locator ?? '#root',
      })
    }
  }

  entryPath ??= '/clusters'
  for (const s of options.steps) resolvedSteps.push(normalizeStepObject(s))
  if (resolvedSteps.length === 0 && entryPath === '/clusters' && options.mode === 'preview-mock') {
    resolvedSteps.push({ type: 'expectText', value: 'prod-cluster' })
  }

  const probeId = options.probeId ?? `probe-${Date.now().toString(36)}-${randomUUID().slice(0, 8)}`
  const outDir = resolve(webRoot, '.tmp/probes', probeId)

  let targetOrigin = null
  let apiServerOrigin = null
  let buildFreshness = null

  if (options.mode === 'local-live') {
    targetOrigin = validateLoopbackOrigin(options.baseUrl ?? 'http://127.0.0.1:5173', 'baseURL')
    apiServerOrigin = validateLoopbackOrigin(options.apiServer, 'apiServer')
  } else {
    const freshness = verifyBuildFreshness({
      webRoot,
      repoRoot: resolve(webRoot, '..'),
      stampPath: defaultStampPath(webRoot),
    })
    buildFreshness = {
      fresh: freshness.fresh,
      reason: freshness.reason,
      willBuild: options.forceBuild || (!freshness.fresh && !options.noBuild),
    }
  }

  return {
    probeId,
    mode: options.mode,
    flowId: selectedFlow?.id ?? null,
    flowTitle: selectedFlow?.title ?? null,
    entryPath,
    steps: resolvedSteps,
    targetOrigin,
    apiServerOrigin,
    profile: options.profile,
    clusterId: options.clusterId,
    skipCliSmoke: options.skipCliSmoke,
    collectLogs: options.collectLogs,
    allowMutations: options.allowMutations,
    syntheticFallback: options.syntheticFallback,
    screenshot: options.screenshot,
    timeoutMs: options.timeoutMs,
    buildFreshness,
    artifacts: {
      probeDir: toRel(webRoot, outDir),
      manifest: toRel(webRoot, join(outDir, 'probe-manifest.json')),
      summary: toRel(webRoot, join(outDir, 'probe-summary.md')),
    },
  }
}

function parseSmokeJson(res) {
  try {
    return JSON.parse(res.stdout || '{}')
  } catch {
    return { raw: redactSecrets(res.stdout || res.stderr || '') }
  }
}

export function runLocalStackPreflight(
  plan,
  { repoRoot = resolve(defaultWebRoot, '..'), runner = spawnSync } = {},
) {
  if (plan.skipCliSmoke) {
    return {
      status: 'SKIPPED_UNVERIFIED',
      detail: 'Skipped smoke-local-cli.py via --skip-cli-smoke',
      cliPath: null,
    }
  }

  const smokeScript = resolve(repoRoot, 'cli/scripts/smoke-local-cli.py')
  if (!existsSync(smokeScript)) {
    throw new Error(`BLOCKED: missing CLI smoke script at ${smokeScript}`)
  }

  const baseArgs = [
    smokeScript,
    '--repo-root',
    repoRoot,
    '--server',
    plan.apiServerOrigin,
    '--profile',
    plan.profile,
  ]
  const smokeRes = runner('python3', baseArgs, { encoding: 'utf8', timeout: 20_000 })
  const parsed = parseSmokeJson(smokeRes)

  if (smokeRes.status !== 0) {
    if (parsed?.reason === 'cli_commit_mismatch') {
      // Re-run with --allow-commit-mismatch so profile, /readyz, diagnose, and 401 auth checks still fail closed.
      const retryRes = runner('python3', [...baseArgs, '--allow-commit-mismatch'], {
        encoding: 'utf8',
        timeout: 20_000,
      })
      const retryParsed = parseSmokeJson(retryRes)
      if (retryRes.status === 0) {
        return {
          status: 'WARN_COMMIT_MISMATCH',
          detail: redactSecrets(
            parsed.hint || 'CLI commit differs from repo HEAD; profile and auth verified',
          ),
          cliPath: retryParsed?.cliPath ?? parsed.cliPath ?? null,
        }
      }
      const retryStage = retryParsed?.failureStage ?? 'unknown'
      const retryReason = retryParsed?.reason ?? `exit_${retryRes.status ?? 1}`
      const retryHint = retryParsed?.hint ? ` Hint: ${redactSecrets(retryParsed.hint)}` : ''
      throw new Error(
        `BLOCKED: local-live backend preflight failed at stage '${retryStage}' (${retryReason}).${retryHint}`,
      )
    }
    const stage = parsed?.failureStage ?? 'unknown'
    const reason = parsed?.reason ?? `exit_${smokeRes.status ?? 1}`
    const hint = parsed?.hint ? ` Hint: ${redactSecrets(parsed.hint)}` : ''
    throw new Error(
      `BLOCKED: local-live backend preflight failed at stage '${stage}' (${reason}).${hint}`,
    )
  }

  return {
    status: 'VERIFIED',
    detail: `readyz=${parsed?.readyz ?? 'HTTP 200'}, profile=${plan.profile}`,
    cliPath: parsed?.cliPath ?? null,
  }
}

export function collectBackendLogs(plan, cliPath, runner = spawnSync) {
  if (!plan.collectLogs) return null
  const bin = cliPath || resolve(process.env.HOME || '', '.local/bin/soha')
  if (!bin || !existsSync(bin)) {
    return 'CLI binary unavailable for log collection'
  }
  const cliArgs = plan.clusterId
    ? [
        'logs',
        'query',
        '--source',
        'cluster',
        '--cluster-id',
        plan.clusterId,
        '--limit',
        '15',
        '--profile',
        plan.profile,
      ]
    : ['audit', 'list', '--limit', '15', '--profile', plan.profile]
  const logRes = runner(bin, cliArgs, { encoding: 'utf8', timeout: 10_000 })
  const raw = (logRes.stdout || logRes.stderr || '').trim()
  return redactSecrets(raw).split('\n').slice(0, 20).join('\n') || '(empty log output)'
}

function escapeMermaid(text) {
  return String(text ?? '')
    .replace(/"/g, "'")
    .replace(/[\r\n]+/g, ' ')
}

function escapeSingleQuote(text) {
  return String(text ?? '')
    .replace(/\\/g, '\\\\')
    .replace(/'/g, "\\'")
}

function generateSpecSnippet(receipt) {
  const entryLiteral = escapeSingleQuote(receipt.entryPath)
  const lines = [
    "import { test, expect, verifyPage } from '../fixtures/mock-app'",
    '',
    `test('${escapeSingleQuote(receipt.flowTitle || `probe ${receipt.entryPath}`)}', async ({ page }) => {`,
    `  await page.goto('${entryLiteral}')`,
    `  await verifyPage(page, '${entryLiteral}', [])`,
  ]
  for (const [idx, s] of (receipt.executedSteps ?? []).entries()) {
    if (idx === 0 && s.type === 'goto' && s.value === receipt.entryPath) {
      continue
    }
    if (s.type === 'goto') {
      const gotoLiteral = escapeSingleQuote(s.value)
      lines.push(`  await page.goto('${gotoLiteral}')`)
      lines.push(`  await verifyPage(page, '${gotoLiteral}', [])`)
    } else if (s.type === 'expectText') {
      lines.push(
        `  await expect(page.locator('#root')).toContainText('${escapeSingleQuote(s.value)}')`,
      )
    } else if (s.type === 'expectSelector') {
      lines.push(
        `  await expect(page.locator("${s.value.replace(/\\/g, '\\\\').replace(/"/g, '\\"')}").first()).toBeVisible()`,
      )
    } else if (s.type === 'clickRole') {
      lines.push(
        `  await page.getByRole('${escapeSingleQuote(s.role)}', { name: '${escapeSingleQuote(s.name)}' }).click()`,
      )
    } else if (s.type === 'clickSelector') {
      lines.push(
        `  await page.locator("${s.value.replace(/\\/g, '\\\\').replace(/"/g, '\\"')}").first().click()`,
      )
    } else if (s.type === 'fillSelector') {
      lines.push(
        `  await page.locator("${s.selector.replace(/\\/g, '\\\\').replace(/"/g, '\\"')}").first().fill('${escapeSingleQuote(s.fillValue)}')`,
      )
    }
  }
  lines.push('})')
  return lines.join('\n')
}

export function renderProbeSummary(receipt, featureMap) {
  const matchedRoutes = matchVisitedRoutes(receipt.navigations ?? [], featureMap?.routes ?? [])

  const lines = [
    '# Soha Web Interactive Browser Probe Receipt',
    '',
    '> Developer inner-loop diagnostic artifact (`.tmp/probes/`). Does **not** substitute disposable-container `test:api:real` / `test:flow:real` acceptance.',
    '',
    '## 1. Runtime & Safety Attestation',
    '',
    '| Field | Value |',
    '| --- | --- |',
    `| Result | **${receipt.result}** (${Math.round(receipt.elapsedMs ?? 0)} ms) |`,
    `| Probe ID | \`${receipt.probeId}\` |`,
    `| Mode | \`${receipt.mode}\` |`,
    `| Target Origin | \`${receipt.targetOrigin}\` |`,
    `| Playbook Flow | ${receipt.flowId ? `\`${receipt.flowId}\` (${receipt.flowTitle})` : '_(ad-hoc route/step probe)_'} |`,
    `| Build / Backend Attestation | \`${receipt.attestation}\` |`,
    `| Mutation Guard | \`${receipt.allowMutations ? 'ALLOW_MUTATIONS_EXPLICIT' : 'READ_ONLY_ENFORCED'}\` (blocked: ${receipt.blockedMutations?.length ?? 0}) |`,
    `| Mock Policy | \`${receipt.mode === 'local-live' ? 'LIVE_BACKEND' : receipt.syntheticFallback ? `SYNTHETIC_FALLBACK (${receipt.syntheticFallbacks?.length ?? 0} fallback GETs)` : 'STRICT_BASELINE_MOCKS'}\` |`,
    `| Screenshots | ${(receipt.screenshots ?? []).length ? receipt.screenshots.map((s) => `\`${s}\``).join(', ') : '_(disabled / none)_'} |`,
    '',
    '## 2. Executed User Steps',
    '',
    '| # | Action | Target / Value | Status | Elapsed |',
    '| --- | --- | --- | --- | --- |',
  ]

  for (const [idx, step] of (receipt.executedSteps ?? []).entries()) {
    lines.push(
      `| ${idx + 1} | \`${step.type}\` | \`${String(step.value).replace(/\|/g, '\\|')}\` | \`${step.status}\` | ${Math.round(step.elapsedMs ?? 0)} ms |`,
    )
  }
  lines.push('')

  if (matchedRoutes.length > 0) {
    lines.push('## 3. Matched Feature Map Routes')
    lines.push('')
    lines.push('| Route ID | Title | Path | Domain |')
    lines.push('| --- | --- | --- | --- |')
    for (const r of matchedRoutes) {
      lines.push(`| \`${r.id}\` | ${r.title} | \`${r.path}\` | \`${r.domain}\` |`)
    }
    lines.push('')
  }

  lines.push('## 4. Navigation & API State Trace')
  lines.push('')
  const navs = receipt.navigations ?? []
  const notableApis = (receipt.apiTrace ?? []).filter((c) => c.method !== 'GET' || c.status >= 400)
  if (navs.length > 0 || notableApis.length > 0) {
    lines.push('```mermaid')
    lines.push('flowchart LR')
    lines.push('  N0["Probe Start"]')
    let prev = 'N0'
    navs.slice(0, 12).forEach((nav, idx) => {
      const id = `N${idx + 1}`
      lines.push(`  ${id}["${escapeMermaid(nav)}"]`)
      lines.push(`  ${prev} --> ${id}`)
      prev = id
    })
    notableApis.slice(0, 10).forEach((api, idx) => {
      const id = `A${idx + 1}`
      lines.push(`  ${id}["${escapeMermaid(`${api.method} ${api.path} -> ${api.status}`)}"]`)
      lines.push(`  ${prev} -.-> ${id}`)
    })
    lines.push('```')
  } else {
    lines.push('_No navigations recorded._')
  }
  lines.push('')

  lines.push('## 5. Console, Network & Backend Log Diagnostics')
  lines.push('')
  lines.push(
    `- Fatal page/console errors: \`${receipt.fatal?.length ?? 0}\` | Network failures: \`${receipt.networkFailures?.length ?? 0}\` | Unmocked APIs: \`${receipt.missingMocks?.length ?? 0}\` | External origins blocked: \`${receipt.externalBlocked?.length ?? 0}\``,
  )
  if (receipt.fatal?.length) {
    for (const f of receipt.fatal) lines.push(`  - FATAL: \`${redactSecrets(f)}\``)
  }
  if (receipt.missingMocks?.length) {
    for (const m of receipt.missingMocks) lines.push(`  - MISSING_MOCK: \`${redactSecrets(m)}\``)
  }
  if (receipt.blockedMutations?.length) {
    for (const b of receipt.blockedMutations)
      lines.push(`  - BLOCKED_MUTATION: \`${redactSecrets(b)}\``)
  }
  if (receipt.backendLogs) {
    lines.push('')
    lines.push('```text')
    lines.push(redactSecrets(receipt.backendLogs))
    lines.push('```')
  }
  lines.push('')

  lines.push('## 6. Reusable Playwright Spec Scaffold')
  lines.push('')
  lines.push('```ts')
  lines.push(generateSpecSnippet(receipt))
  lines.push('```')
  lines.push('')

  return lines.join('\n')
}

async function assertNonEmptyRoot(page, timeoutMs) {
  await page.waitForLoadState('domcontentloaded', { timeout: timeoutMs })
  const root = page.locator('#root')
  await root.waitFor({ state: 'attached', timeout: timeoutMs })
  await page.waitForFunction(
    () => {
      const el = globalThis.document?.querySelector('#root')
      return Boolean(el && (el.children.length > 0 || (el.textContent || '').trim().length > 0))
    },
    undefined,
    { timeout: timeoutMs },
  )
}

export async function executeProbe(options, { webRoot = defaultWebRoot, runner = spawnSync } = {}) {
  process.env.PLAYWRIGHT_NO_COPY_PROMPT = '1'
  const repoRoot = resolve(webRoot, '..')
  const stampPath = defaultStampPath(webRoot)
  const plan = resolveProbePlan(options, { webRoot })

  if (options.mode === 'preview-mock' && !plan.buildFreshness.fresh && options.noBuild) {
    throw new Error(
      `BLOCKED: web/dist is stale or missing (${plan.buildFreshness.reason}); omit --no-build or run 'npm run build' first`,
    )
  }

  if (options.dryRun) {
    return { status: 'dry-run', ...plan }
  }

  let preflight = null
  if (options.mode === 'local-live') {
    preflight = runLocalStackPreflight(plan, { repoRoot, runner })
  } else if (plan.buildFreshness.willBuild) {
    const npmCmd = process.platform === 'win32' ? 'npm.cmd' : 'npm'
    const buildRes = runner(npmCmd, ['run', 'build'], {
      cwd: webRoot,
      stdio: options.json ? ['ignore', 'pipe', 'pipe'] : 'inherit',
      encoding: 'utf8',
    })
    if (buildRes.status !== 0) {
      throw new Error(`web build failed with exit code ${buildRes.status ?? 1}`)
    }
    writeBuildStamp({ webRoot, repoRoot, stampPath })
  }

  const outDir = resolve(webRoot, plan.artifacts.probeDir)
  ensurePrivateDir(resolve(webRoot, '.tmp'))
  ensurePrivateDir(resolve(webRoot, '.tmp/probes'))
  ensurePrivateDir(outDir)

  const startedAt = Date.now()
  let previewServer = null
  let releasePort = null
  let browser = null

  const navigations = []
  const apiTrace = []
  const fatal = []
  const networkFailures = []
  const missingMocks = []
  const syntheticFallbacks = []
  const blockedMutations = []
  const externalBlocked = []
  const screenshots = []
  const executedSteps = []

  let activeOrigin = plan.targetOrigin

  try {
    let baselineResolver = null

    if (options.mode === 'preview-mock') {
      baselineResolver = loadBaselineResponse(webRoot)
      const reserved = await reservePreviewPort(undefined, {
        kind: 'probe-browser',
        probeId: plan.probeId,
      })
      releasePort = reserved.release
      activeOrigin = `http://127.0.0.1:${reserved.port}`
      const { preview } = await import('vite')
      previewServer = await preview({
        root: webRoot,
        build: { outDir: resolve(webRoot, 'dist') },
        preview: { host: '127.0.0.1', port: reserved.port, strictPort: true },
      })
    }

    const { chromium } = await import('@playwright/test')
    browser = await chromium.launch({ headless: true })
    const context = await browser.newContext({
      baseURL: activeOrigin,
      viewport: { width: 1440, height: 900 },
    })
    const page = await context.newPage()

    page.on('framenavigated', (frame) => {
      if (frame !== page.mainFrame()) return
      try {
        const u = new URL(frame.url())
        if (u.origin !== activeOrigin) return
        const nav = redactSecrets((u.pathname || '/') + u.search)
        if (navigations[navigations.length - 1] !== nav && navigations.length < 40) {
          navigations.push(nav)
        }
      } catch {
        // Ignore about:blank transitions.
      }
    })

    page.on('pageerror', (err) => {
      fatal.push(redactSecrets(`pageerror ${err.name}: ${err.message}`))
    })

    page.on('console', (msg) => {
      if (
        msg.type() === 'error' &&
        /Uncaught|Failed to load module script|Minified React error|Error:.*React/i.test(msg.text())
      ) {
        fatal.push(redactSecrets(`fatal console: ${msg.text()}`))
      }
    })

    page.on('requestfailed', (req) => {
      const errText = req.failure()?.errorText ?? ''
      if (!errText.includes('ERR_ABORTED') && !errText.includes('ERR_BLOCKED_BY_CLIENT')) {
        try {
          networkFailures.push(redactSecrets(new URL(req.url()).pathname))
        } catch {
          networkFailures.push('requestfailed')
        }
      }
    })

    const isAllowedApiOrigin = (origin, pathname) =>
      origin === activeOrigin ||
      (options.mode === 'local-live' &&
        origin === plan.apiServerOrigin &&
        pathname.startsWith('/api/'))

    if (options.mode === 'local-live') {
      page.on('response', (res) => {
        try {
          const u = new URL(res.url())
          if (isAllowedApiOrigin(u.origin, u.pathname) && u.pathname.startsWith('/api/')) {
            if (apiTrace.length < 80) {
              apiTrace.push({
                method: res.request().method(),
                path: redactSecrets(u.pathname),
                status: res.status(),
              })
            }
          }
        } catch {
          // Ignore malformed URLs.
        }
      })
    }

    await context.route('**/*', async (route) => {
      const req = route.request()
      const url = new URL(req.url())
      if (!isAllowedApiOrigin(url.origin, url.pathname)) {
        externalBlocked.push(redactSecrets(url.origin))
        return route.abort('blockedbyclient')
      }
      if (!url.pathname.startsWith('/api/')) {
        return route.continue()
      }

      const method = req.method().toUpperCase()
      if (options.mode === 'local-live') {
        if (isBlockedLocalLiveMutation(method, url.pathname, options.allowMutations)) {
          blockedMutations.push(`${method} ${redactSecrets(url.pathname)}`)
          return route.abort('blockedbyclient')
        }
        return route.continue()
      }

      const body = baselineResolver(url.pathname)
      const scoped =
        url.pathname === '/api/v1/clusters/cluster-a/resources/graph'
          ? url.searchParams.get('namespace') === 'monitoring' &&
            url.searchParams.get('kind') === 'Deployment' &&
            url.searchParams.get('name') === 'api'
          : true
      const methodMatchesBaseline =
        method === 'GET' || (method === 'POST' && url.pathname === '/api/v1/auth/refresh')
      if (body !== undefined && scoped && methodMatchesBaseline) {
        if (apiTrace.length < 80) {
          apiTrace.push({ method, path: url.pathname, status: 200 })
        }
        return route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify(body),
        })
      }

      if (options.syntheticFallback && method === 'GET') {
        const fallbackPath = redactSecrets(url.pathname)
        syntheticFallbacks.push(fallbackPath)
        if (apiTrace.length < 80) {
          apiTrace.push({ method, path: fallbackPath, status: 200 })
        }
        return route.fulfill({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({ data: [], items: [] }),
        })
      }

      const missingKey = `${method} ${redactSecrets(url.pathname)}`
      missingMocks.push(missingKey)
      if (apiTrace.length < 80) {
        apiTrace.push({ method, path: redactSecrets(url.pathname), status: 501 })
      }
      return route.fulfill({
        status: 501,
        contentType: 'application/json',
        body: JSON.stringify({ message: `Unmocked probe endpoint: ${missingKey}` }),
      })
    })

    const initStart = Date.now()
    await page.goto(plan.entryPath, { waitUntil: 'domcontentloaded', timeout: plan.timeoutMs })
    await assertNonEmptyRoot(page, plan.timeoutMs)
    executedSteps.push({
      type: 'goto',
      value: plan.entryPath,
      status: 'PASS',
      elapsedMs: Date.now() - initStart,
    })

    for (const step of plan.steps) {
      const stepStart = Date.now()
      try {
        if (step.type === 'goto') {
          await page.goto(step.value, { waitUntil: 'domcontentloaded', timeout: plan.timeoutMs })
          await assertNonEmptyRoot(page, plan.timeoutMs)
        } else if (step.type === 'expectText') {
          await page.locator('#root').getByText(step.value, { exact: false }).first().waitFor({
            state: 'visible',
            timeout: plan.timeoutMs,
          })
        } else if (step.type === 'expectSelector') {
          await page.locator(step.value).first().waitFor({
            state: 'visible',
            timeout: plan.timeoutMs,
          })
        } else if (step.type === 'clickRole') {
          await page
            .getByRole(step.role, { name: step.name })
            .first()
            .click({ timeout: plan.timeoutMs })
        } else if (step.type === 'clickSelector') {
          await page.locator(step.value).first().click({ timeout: plan.timeoutMs })
        } else if (step.type === 'fillSelector') {
          await page
            .locator(step.selector)
            .first()
            .fill(step.fillValue, { timeout: plan.timeoutMs })
        }
        executedSteps.push({
          ...step,
          status: 'PASS',
          elapsedMs: Date.now() - stepStart,
        })
      } catch (err) {
        executedSteps.push({
          ...step,
          status: 'FAIL',
          elapsedMs: Date.now() - stepStart,
          error: redactSecrets(err.message),
        })
        throw err
      }
    }

    if (options.screenshot) {
      const shotName = 'final-viewport.png'
      const shotPath = join(outDir, shotName)
      assertSafeOutputFile(shotPath)
      await page.screenshot({ path: shotPath, fullPage: false })
      screenshots.push(shotName)
    }

    const backendLogs =
      options.mode === 'local-live' && preflight && preflight.status !== 'SKIPPED_UNVERIFIED'
        ? collectBackendLogs(plan, preflight.cliPath, runner)
        : null

    const guardFailures =
      fatal.length +
      networkFailures.length +
      missingMocks.length +
      blockedMutations.length +
      externalBlocked.length

    const result = guardFailures === 0 ? 'PASS' : 'FAIL'
    const featureMap = loadOrBuildFeatureMap(webRoot)
    const receipt = {
      schemaVersion: 1,
      probeId: plan.probeId,
      mode: plan.mode,
      result,
      elapsedMs: Date.now() - startedAt,
      targetOrigin: activeOrigin,
      flowId: plan.flowId,
      flowTitle: plan.flowTitle,
      entryPath: plan.entryPath,
      attestation:
        options.mode === 'local-live'
          ? `${preflight.status} (${preflight.detail})`
          : 'ATTESTED_DIST_PREVIEW',
      allowMutations: options.allowMutations,
      syntheticFallback: options.syntheticFallback,
      executedSteps,
      navigations,
      apiTrace,
      fatal,
      networkFailures,
      missingMocks,
      syntheticFallbacks,
      blockedMutations,
      externalBlocked,
      backendLogs,
      screenshots,
      artifacts: plan.artifacts,
    }

    const manifestPath = join(outDir, 'probe-manifest.json')
    const summaryPath = join(outDir, 'probe-summary.md')
    assertSafeOutputFile(manifestPath)
    assertSafeOutputFile(summaryPath)
    writeFileSync(manifestPath, JSON.stringify(receipt, null, 2), {
      mode: 0o600,
    })
    writeFileSync(summaryPath, renderProbeSummary(receipt, featureMap), {
      mode: 0o600,
    })

    if (result !== 'PASS') {
      throw new Error(
        `Probe guard check failed (fatal=${fatal.length}, network=${networkFailures.length}, missingMocks=${missingMocks.length}, blockedMutations=${blockedMutations.length}, external=${externalBlocked.length}). Inspect ${plan.artifacts.summary}`,
      )
    }

    return receipt
  } catch (err) {
    const manifestPath = join(outDir, 'probe-manifest.json')
    const summaryPath = join(outDir, 'probe-summary.md')
    if (!existsSync(manifestPath)) {
      const failLogs =
        options.mode === 'local-live' && preflight && preflight.status !== 'SKIPPED_UNVERIFIED'
          ? collectBackendLogs(plan, preflight.cliPath, runner)
          : null
      const failReceipt = {
        schemaVersion: 1,
        probeId: plan.probeId,
        mode: plan.mode,
        result: 'FAIL',
        error: redactSecrets(err.message),
        elapsedMs: Date.now() - startedAt,
        targetOrigin: activeOrigin ?? 'http://127.0.0.1:preview',
        flowId: plan.flowId,
        flowTitle: plan.flowTitle,
        entryPath: plan.entryPath,
        attestation:
          options.mode === 'local-live'
            ? `${preflight?.status ?? 'FAILED'} (${preflight?.detail ?? ''})`
            : 'ATTESTED_DIST_PREVIEW',
        allowMutations: options.allowMutations,
        syntheticFallback: options.syntheticFallback,
        executedSteps,
        navigations,
        apiTrace,
        fatal,
        networkFailures,
        missingMocks,
        syntheticFallbacks,
        blockedMutations,
        externalBlocked,
        backendLogs: failLogs,
        screenshots,
        artifacts: plan.artifacts,
      }
      assertSafeOutputFile(manifestPath)
      assertSafeOutputFile(summaryPath)
      writeFileSync(manifestPath, JSON.stringify(failReceipt, null, 2), {
        mode: 0o600,
      })
      writeFileSync(summaryPath, renderProbeSummary(failReceipt, loadOrBuildFeatureMap(webRoot)), {
        mode: 0o600,
      })
    }
    throw err
  } finally {
    if (browser) {
      await browser.close().catch(() => {})
    }
    if (previewServer?.httpServer) {
      previewServer.httpServer.closeAllConnections?.()
      await new Promise((accept) => previewServer.httpServer.close(() => accept())).catch(() => {})
    }
    if (releasePort) {
      try {
        releasePort()
      } catch {
        // Preserve lock diagnostics only if ownership changed unexpectedly.
      }
    }
  }
}

async function main() {
  const options = parseProbeArgs(process.argv.slice(2))
  const outcome = await executeProbe(options)
  if (options.json) {
    console.log(JSON.stringify(outcome, null, 2))
  } else if (outcome.status === 'dry-run') {
    console.log(
      `Probe dry-run [${outcome.mode}]: flow=${outcome.flowId ?? 'ad-hoc'}, entry=${outcome.entryPath}, steps=${outcome.steps.length}, summary=${outcome.artifacts.summary}`,
    )
  } else {
    console.log(
      `Probe ${outcome.result} (${Math.round(outcome.elapsedMs)} ms): ${outcome.artifacts.summary}`,
    )
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((error) => {
    console.error(`Browser probe failed: ${redactSecrets(error.message)}`)
    process.exit(1)
  })
}
