import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import {
  existsSync,
  lstatSync,
  mkdirSync,
  readFileSync,
  readlinkSync,
  writeFileSync,
} from 'node:fs'
import { basename, dirname, join, posix, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'

const STAMP_SCHEMA = 1
const scriptDir = dirname(fileURLToPath(import.meta.url))
export const defaultWebDir = resolve(scriptDir, '..')

function sha256File(filePath) {
  return createHash('sha256').update(readFileSync(filePath)).digest('hex')
}

function isWebBundleInputPath(repoRelPosix, webPrefix) {
  if (repoRelPosix === 'package.json' || repoRelPosix === 'package-lock.json') return true
  if (repoRelPosix.startsWith('contracts/')) return true
  const prefix = webPrefix ? `${webPrefix}/` : ''
  if (!repoRelPosix.startsWith(prefix)) return false
  const sub = repoRelPosix.slice(prefix.length)
  if (
    sub.startsWith('dist/') ||
    sub.startsWith('.tmp/') ||
    sub.startsWith('test-results/') ||
    sub.startsWith('coverage/') ||
    sub.startsWith('node_modules/') ||
    sub.startsWith('e2e/') ||
    sub.startsWith('scripts/') ||
    sub.startsWith('docs/') ||
    sub === 'AGENTS.md' ||
    /\.(?:test|spec)\.[cm]?[jt]sx?$/.test(sub)
  ) {
    return false
  }
  return true
}

export function webBuildSourceEvidence(repoRoot, webRoot = defaultWebDir) {
  const git = (...args) =>
    execFileSync(
      'git',
      [
        '--literal-pathspecs',
        '-c',
        'core.fsmonitor=false',
        '-c',
        'diff.renames=false',
        '-C',
        repoRoot,
        ...args,
      ],
      { maxBuffer: 64 * 1024 * 1024 },
    )
  const webPrefix = posix.normalize(relative(repoRoot, webRoot).split(sep).join('/'))
  const normalizedPrefix = webPrefix === '.' ? '' : webPrefix
  const changedTracked = git('diff', '--name-only', '--no-ext-diff', '--no-renames', '-z', 'HEAD')
    .toString()
    .split('\0')
    .filter((p) => p && isWebBundleInputPath(p, normalizedPrefix))
    .sort()
  const untracked = git('ls-files', '--others', '--exclude-standard', '-z')
    .toString()
    .split('\0')
    .filter((p) => p && isWebBundleInputPath(p, normalizedPrefix))
    .sort()

  const digest = createHash('sha256')
  if (changedTracked.length > 0) {
    digest.update(
      git('diff', 'HEAD', '--binary', '--no-ext-diff', '--no-renames', '--', ...changedTracked),
    )
  }
  for (const relPath of untracked) {
    const abs = join(repoRoot, relPath)
    if (!existsSync(abs)) continue
    const st = lstatSync(abs)
    if (st.isSymbolicLink()) {
      digest.update(relPath).update('\0symlink\0').update(readlinkSync(abs))
    } else if (st.isFile()) {
      digest.update(relPath).update('\0').update(readFileSync(abs))
    }
  }
  return {
    commit: git('rev-parse', 'HEAD').toString().trim(),
    dirtyPatchDigest: digest.digest('hex'),
  }
}

export function defaultStampPath(webRoot = defaultWebDir) {
  return resolve(webRoot, '.tmp/build-stamp.json')
}

export function computeDistDigests(distDir) {
  const indexPath = join(distDir, 'index.html')
  const manifestPath = join(distDir, '.vite/manifest.json')
  if (!existsSync(indexPath) || !existsSync(manifestPath)) return null
  return {
    indexDigest: sha256File(indexPath),
    manifestDigest: sha256File(manifestPath),
  }
}

export function writeBuildStamp({
  webRoot = defaultWebDir,
  repoRoot = resolve(webRoot, '..'),
  stampPath = defaultStampPath(webRoot),
  source = null,
} = {}) {
  if (!source && !existsSync(join(repoRoot, '.git'))) return null
  const artifact = computeDistDigests(resolve(webRoot, 'dist'))
  if (!artifact) return null
  const resolvedSource = source ?? webBuildSourceEvidence(repoRoot, webRoot)
  const parent = dirname(stampPath)
  mkdirSync(parent, { recursive: true, mode: 0o700 })
  if (lstatSync(parent).isSymbolicLink()) {
    throw new Error('BLOCKED: build stamp parent directory must not be a symlink')
  }
  if (existsSync(stampPath) && lstatSync(stampPath).isSymbolicLink()) {
    throw new Error('BLOCKED: build stamp path must not be a symlink')
  }
  const stamp = {
    schema: STAMP_SCHEMA,
    builtAt: new Date().toISOString(),
    source: resolvedSource,
    artifact,
  }
  writeFileSync(stampPath, JSON.stringify(stamp, null, 2), { mode: 0o600 })
  return stamp
}

export function verifyBuildFreshness({
  webRoot = defaultWebDir,
  repoRoot = resolve(webRoot, '..'),
  stampPath = defaultStampPath(webRoot),
  currentSource = null,
} = {}) {
  const artifact = computeDistDigests(resolve(webRoot, 'dist'))
  const source =
    currentSource ??
    (existsSync(join(repoRoot, '.git')) ? webBuildSourceEvidence(repoRoot, webRoot) : null)
  if (!artifact) {
    return { fresh: false, reason: 'dist_missing', source, artifact: null, stamp: null }
  }
  if (!source) {
    return { fresh: false, reason: 'git_source_unavailable', source: null, artifact, stamp: null }
  }
  if (!existsSync(stampPath) || lstatSync(stampPath).isSymbolicLink()) {
    return { fresh: false, reason: 'stamp_missing', source, artifact, stamp: null }
  }
  let stamp
  try {
    stamp = JSON.parse(readFileSync(stampPath, 'utf8'))
  } catch {
    return { fresh: false, reason: 'stamp_corrupt', source, artifact, stamp: null }
  }
  if (stamp?.schema !== STAMP_SCHEMA) {
    return { fresh: false, reason: 'stamp_schema_mismatch', source, artifact, stamp }
  }
  if (
    stamp.artifact?.indexDigest !== artifact.indexDigest ||
    stamp.artifact?.manifestDigest !== artifact.manifestDigest
  ) {
    return { fresh: false, reason: 'dist_modified_outside_build', source, artifact, stamp }
  }
  if (
    stamp.source?.commit !== source.commit ||
    stamp.source?.dirtyPatchDigest !== source.dirtyPatchDigest
  ) {
    return { fresh: false, reason: 'source_changed_since_build', source, artifact, stamp }
  }
  return { fresh: true, reason: 'fresh', source, artifact, stamp }
}

function compilePatternRegex(routePattern) {
  if (!routePattern || routePattern === '*') return null
  const clean = routePattern.replace(/\/+$/, '') || '/'
  if (clean === '/') return /^\/$/
  const parts = clean
    .split('/')
    .filter(Boolean)
    .map((seg) =>
      seg === '*'
        ? '.*'
        : seg.startsWith(':')
          ? '[^/?#]+'
          : seg.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'),
    )
  return new RegExp(`^/${parts.join('/')}/?$`)
}

export function matchVisitedRoutes(visitedUrls, routes = []) {
  const matchers = routes
    .filter((r) => r.path !== '*')
    .map((route) => ({
      route,
      regexes: [route.path, ...(route.aliases ?? [])].map(compilePatternRegex).filter(Boolean),
    }))
  const matchedById = new Map()
  for (const rawUrl of visitedUrls) {
    const pathname = rawUrl.split(/[?#]/)[0] || '/'
    for (const entry of matchers) {
      if (entry.regexes.some((re) => re.test(pathname))) {
        matchedById.set(entry.route.id, entry.route)
      }
    }
  }
  return [...matchedById.values()].sort((a, b) => a.id.localeCompare(b.id))
}

function readableUrl(raw) {
  try {
    return decodeURIComponent(raw)
  } catch {
    return raw
  }
}

function escapeMermaidLabel(text) {
  return String(text)
    .replace(/"/g, "'")
    .replace(/[\r\n]+/g, ' ')
}

/**
 * @param {any} manifest
 * @param {any} [featureMap]
 * @param {{ fresh: boolean, reason: string } | null} [stampCheck]
 */
export function renderEvidenceSummary(manifest, featureMap, stampCheck) {
  const tests = Array.isArray(manifest?.tests) ? manifest.tests : []
  const allNavigations = []
  for (const t of tests) {
    for (const nav of t.trace?.navigations ?? []) {
      allNavigations.push(nav)
    }
  }
  const uniqueNavigations = [...new Set(allNavigations)]
  const matchedRoutes = featureMap?.routes
    ? matchVisitedRoutes(uniqueNavigations, featureMap.routes)
    : []

  const webCommit = manifest?.sources?.web?.commit ?? 'unknown'
  const dirtyDigest = manifest?.sources?.web?.dirtyPatchDigest ?? 'unknown'
  const indexDigest = manifest?.artifact?.indexDigest ?? 'unknown'
  const manifestDigest = manifest?.artifact?.manifestDigest ?? 'unknown'
  const attestation = stampCheck
    ? stampCheck.fresh
      ? 'ATTESTED (source == dist)'
      : `UNATTESTED (${stampCheck.reason})`
    : (manifest?.buildAttestation ?? 'UNSTAMPED')

  const lines = [
    '# Soha Web Runtime Browser Evidence Summary',
    '',
    '## 1. Execution & Build-to-Source Attestation',
    '',
    '| Field | Value |',
    '| --- | --- |',
    `| Result | **${manifest?.result ?? 'UNKNOWN'}** (${tests.length} test${tests.length === 1 ? '' : 's'}, ${Math.round(manifest?.elapsedMs ?? 0)} ms) |`,
    `| Task / Execution | \`${manifest?.taskId ?? 'legacy'}\` / \`${manifest?.executionId ?? 'unknown'}\` |`,
    `| Mode | \`${manifest?.mode ?? 'ui-mock'}\` |`,
    `| Source HEAD | \`${webCommit}\` |`,
    `| Source Dirty Digest | \`${dirtyDigest}\` |`,
    `| dist/index.html SHA-256 | \`${indexDigest}\` |`,
    `| dist/.vite/manifest.json SHA-256 | \`${manifestDigest}\` |`,
    `| Build Freshness | **${attestation}** |`,
    '',
  ]

  lines.push('## 2. Feature Map Coverage')
  lines.push('')
  if (matchedRoutes.length === 0) {
    lines.push('_No registered feature routes matched (synthetic or harness-only page)._')
  } else {
    lines.push('| Route ID | UI Title | Route Pattern | Domain | Permissions |')
    lines.push('| --- | --- | --- | --- | --- |')
    for (const r of matchedRoutes) {
      const perms = r.permissions?.length
        ? r.permissions.map((p) => `\`${p}\``).join(', ')
        : '_(public/shell)_'
      lines.push(`| \`${r.id}\` | ${r.title} | \`${r.path}\` | \`${r.domain}\` | ${perms} |`)
    }
    const matchedRouteIdSet = new Set(matchedRoutes.map((r) => r.id))
    const matchedFlows = (featureMap?.playbooks?.flows ?? []).filter((f) =>
      (f.routeIds ?? []).some((id) => matchedRouteIdSet.has(id)),
    )
    if (matchedFlows.length > 0) {
      lines.push('')
      lines.push('### Matched Product Playbook Flows')
      lines.push('')
      lines.push('| Flow ID | User Journey | Entry Path | Key UI Landmarks |')
      lines.push('| --- | --- | --- | --- |')
      for (const fl of matchedFlows) {
        const lms = (fl.landmarkIds ?? []).map((id) => `\`${id}\``).join(', ')
        lines.push(`| \`${fl.id}\` | ${fl.title} | \`${fl.entryPath}\` | ${lms} |`)
      }
    }
  }
  lines.push('')

  lines.push('## 3. User-Perspective Route & API State Trace')
  lines.push('')
  const edges = []
  const nodeDefs = new Map()
  const getNodeId = (key, displayLabel) => {
    if (!nodeDefs.has(key)) {
      nodeDefs.set(key, { id: `N${nodeDefs.size + 1}`, label: displayLabel })
    }
    return nodeDefs.get(key).id
  }

  for (const t of tests) {
    const navs = t.trace?.navigations ?? []
    let prev = getNodeId('BrowserStart', 'Start')
    for (const nav of navs.slice(0, 12)) {
      const displayNav = readableUrl(nav)
      const curr = getNodeId(`Route:${nav}`, displayNav)
      edges.push(`  ${prev} --> ${curr}`)
      prev = curr
    }
    const notableApis = (t.trace?.apiTrace ?? []).filter(
      (call) => call.method !== 'GET' || call.status >= 400,
    )
    for (const api of notableApis.slice(0, 10)) {
      const apiLabel = `${api.method} ${api.path} -> ${api.status}`
      const apiNode = getNodeId(`API:${apiLabel}`, apiLabel)
      edges.push(`  ${prev} -.-> ${apiNode}`)
    }
  }

  if (edges.length > 0) {
    const dedupedEdges = [...new Set(edges)]
    lines.push('```mermaid')
    lines.push('flowchart LR')
    for (const { id, label } of nodeDefs.values()) {
      lines.push(`  ${id}["${escapeMermaidLabel(label)}"]`)
    }
    for (const edge of dedupedEdges) {
      lines.push(edge)
    }
    lines.push('```')
  } else {
    lines.push('_No navigation or mutating/error API transitions recorded._')
  }
  lines.push('')

  lines.push('## 4. Per-Test Verification & Attachments')
  lines.push('')
  lines.push(
    '| Spec / Test | Status | Visited Routes | API Calls (Mutate / >=400) | Fatal / Network / Missing | Attachments |',
  )
  lines.push('| --- | --- | --- | --- | --- | --- |')
  for (const t of tests) {
    const navCount = t.trace?.navigations?.length ?? 0
    const apiTotal = t.trace?.apiTrace?.length ?? 0
    const notable = (t.trace?.apiTrace ?? []).filter(
      (c) => c.method !== 'GET' || c.status >= 400,
    ).length
    const guardCounts = t.trace
      ? `${t.trace.fatalCount ?? 0} / ${t.trace.failureCount ?? 0} / ${t.trace.missingCount ?? 0}`
      : 'n/a'
    const attachments = (t.attachments ?? []).length
      ? t.attachments.map((a) => `\`${basename(a)}\``).join(', ')
      : '—'
    const label = t.file ? `\`${t.file}\` · ${t.name}` : t.name
    lines.push(
      `| ${label.replace(/\|/g, '\\|')} | \`${t.result}\` | ${navCount} | ${apiTotal} (${notable}) | \`${guardCounts}\` | ${attachments} |`,
    )
  }
  lines.push('')

  return lines.join('\n')
}
