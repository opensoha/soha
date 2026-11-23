#!/usr/bin/env node

import { existsSync, readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, posix, relative, resolve, sep } from 'node:path'
import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { format, resolveConfig } from 'prettier'
import ts from 'typescript'

const SCHEMA_VERSION = 1
const scriptDirectory = dirname(fileURLToPath(import.meta.url))
export const defaultWebRoot = resolve(scriptDirectory, '..')
export const defaultBaselinePath = resolve(scriptDirectory, 'baselines/feature-map.json')

export const DOMAIN_CLI_HINTS = {
  access: [
    'soha token list --profile local',
    'soha service-account list --profile local',
    'soha approval list --profile local',
    'soha audit list --profile local',
  ],
  auth: ['soha auth status --profile local --json', 'soha whoami --profile local --json'],
  companion: [
    'soha ai assistant access get --profile local',
    'soha ai assistant runtime get --profile local',
  ],
  compute: [
    'soha compute overview --profile local',
    'soha compute vms list --profile local',
    'soha docker hosts list --profile local',
    'soha docker projects list --profile local',
  ],
  copilot: [
    'soha ai chat sessions list --profile local',
    'soha ai assistant sessions list --profile local',
    'soha knowledge bases list --profile local',
    'soha skill list',
  ],
  delivery: [
    'soha delivery applications list --profile local',
    'soha delivery environments list --profile local',
    'soha delivery tasks list --profile local',
    'soha delivery manifests list --profile local',
  ],
  identity: ['soha whoami --profile local --json', 'soha directory runs list --profile local'],
  'network-access': [
    'soha network-access telemetry get --profile local',
    'soha network-access policy snapshot --profile local',
  ],
  observability: [
    'soha observe summary --profile local',
    'soha observe alerts list --profile local',
    'soha logs query --source cluster --profile local',
  ],
  platform: [
    'soha k8s clusters list --profile local',
    'soha k8s namespaces list --cluster-id local --profile local',
    'soha k8s events list --cluster-id local --profile local',
  ],
  plugins: ['soha plugin list --profile local', 'soha plugin search --profile local'],
  'provider-portal': ['soha cloud fleet diagnostics --help'],
  secrets: ['soha secret list --profile local'],
  settings: ['soha governance status --profile local --json', 'soha diagnose --profile local'],
  system: [
    'soha governance status --profile local --json',
    'soha capabilities --profile local --output names',
  ],
  fallback: ['soha diagnose --profile local'],
}

const HARNESS_SPECS = new Set([
  'e2e/ui-mock/browser-evidence.spec.ts',
  'e2e/ui-mock/guards.spec.ts',
  'e2e/ui-mock/native-harness.spec.ts',
  'e2e/ui-mock/parallel-isolation.spec.ts',
])

const SHARED_UI_FALLBACK_SPECS = ['e2e/ui-mock/baseline.spec.ts', 'e2e/visual/catalog.spec.ts']

const API_PREFIX_DOMAIN_HINTS = [
  ['/api/v1/clusters', 'platform'],
  ['/api/v1/applications', 'delivery'],
  ['/api/v1/delivery', 'delivery'],
  ['/api/v1/delivery-batches', 'delivery'],
  ['/api/v1/observability', 'observability'],
  ['/api/v1/logs', 'observability'],
  ['/api/v1/alerts', 'observability'],
  ['/api/v1/compute', 'compute'],
  ['/api/v1/docker', 'compute'],
  ['/api/v1/vms', 'compute'],
  ['/api/v1/virtualization', 'compute'],
  ['/api/v1/network-access', 'network-access'],
  ['/api/v1/plugins', 'plugins'],
  ['/api/v1/marketplace', 'plugins'],
  ['/api/v1/secrets', 'secrets'],
  ['/api/v1/assistant', 'copilot'],
  ['/api/v1/chat', 'copilot'],
  ['/api/v1/heya', 'copilot'],
  ['/api/v1/ai', 'copilot'],
  ['/api/v1/knowledge', 'copilot'],
  ['/api/v1/companion', 'companion'],
  ['/api/v1/identity', 'identity'],
  ['/api/v1/users', 'identity'],
  ['/api/v1/directory', 'identity'],
  ['/api/v1/software', 'identity'],
  ['/api/v1/announcements', 'identity'],
  ['/api/v1/access', 'access'],
  ['/api/v1/roles', 'access'],
  ['/api/v1/tokens', 'access'],
  ['/api/v1/service-accounts', 'access'],
  ['/api/v1/approvals', 'access'],
  ['/api/v1/audit', 'access'],
  ['/api/v1/settings', 'settings'],
  ['/api/v1/system', 'system'],
  ['/api/v1/auth/login', 'auth'],
  ['/api/v1/auth/mfa', 'auth'],
  ['/api/v1/auth/oidc', 'auth'],
]

function toPosixPath(webRoot, filePath) {
  return relative(webRoot, filePath).split(sep).join('/')
}

function collectFiles(directory, predicate) {
  if (!existsSync(directory)) return []
  const files = []
  for (const entry of readdirSync(directory).sort()) {
    const filePath = join(directory, entry)
    const stats = statSync(filePath)
    if (stats.isDirectory()) files.push(...collectFiles(filePath, predicate))
    else if (predicate(filePath)) files.push(filePath)
  }
  return files
}

function parseSource(webRoot, filePath) {
  return ts.createSourceFile(
    toPosixPath(webRoot, filePath),
    readFileSync(filePath, 'utf8'),
    ts.ScriptTarget.Latest,
    true,
    filePath.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
  )
}

function propertyName(name) {
  if (ts.isIdentifier(name) || ts.isStringLiteralLike(name)) return name.text
  return undefined
}

function unwrapExpression(expression) {
  let current = expression
  while (
    current &&
    (ts.isAsExpression(current) ||
      ts.isSatisfiesExpression(current) ||
      ts.isParenthesizedExpression(current) ||
      ts.isTypeAssertionExpression(current))
  ) {
    current = current.expression
  }
  return current
}

function stringProp(obj, name) {
  const prop = obj.properties.find(
    (candidate) => ts.isPropertyAssignment(candidate) && propertyName(candidate.name) === name,
  )
  return prop && ts.isPropertyAssignment(prop) && ts.isStringLiteralLike(prop.initializer)
    ? prop.initializer.text
    : undefined
}

function boolProp(obj, name) {
  const prop = obj.properties.find(
    (candidate) => ts.isPropertyAssignment(candidate) && propertyName(candidate.name) === name,
  )
  if (!prop || !ts.isPropertyAssignment(prop)) return undefined
  if (prop.initializer.kind === ts.SyntaxKind.TrueKeyword) return true
  if (prop.initializer.kind === ts.SyntaxKind.FalseKeyword) return false
  return undefined
}

function stringArrayProp(obj, name) {
  const prop = obj.properties.find(
    (candidate) => ts.isPropertyAssignment(candidate) && propertyName(candidate.name) === name,
  )
  if (!prop || !ts.isPropertyAssignment(prop)) return []
  const init = unwrapExpression(prop.initializer)
  if (!init || !ts.isArrayLiteralExpression(init)) return []
  return init.elements.filter(ts.isStringLiteralLike).map((item) => item.text)
}

function dynamicImportSource(node) {
  let source
  function visit(current) {
    if (
      ts.isCallExpression(current) &&
      current.expression.kind === ts.SyntaxKind.ImportKeyword &&
      current.arguments.length === 1 &&
      ts.isStringLiteralLike(current.arguments[0])
    ) {
      source = current.arguments[0].text
    }
    if (!source) ts.forEachChild(current, visit)
  }
  visit(node)
  return source
}

function resolveModuleFile(webRoot, manifestFile, rawSpecifier) {
  if (!rawSpecifier) return null
  let relBase
  if (rawSpecifier.startsWith('@/')) {
    relBase = posix.join('src', rawSpecifier.slice(2))
  } else if (rawSpecifier.startsWith('.')) {
    relBase = posix.normalize(
      posix.join(posix.dirname(toPosixPath(webRoot, manifestFile)), rawSpecifier),
    )
  } else {
    return null
  }
  for (const candidate of [
    relBase,
    `${relBase}.tsx`,
    `${relBase}.ts`,
    posix.join(relBase, 'index.tsx'),
    posix.join(relBase, 'index.ts'),
  ]) {
    const abs = resolve(webRoot, candidate)
    if (existsSync(abs) && statSync(abs).isFile()) return candidate
  }
  return relBase
}

function domainFromManifestPath(relPath) {
  const parts = relPath.split('/')
  if (parts[0] === 'src' && parts[1] === 'features' && parts[2]) return parts[2]
  return 'fallback'
}

function featureDirFromModulePath(relPath, fallbackDomain) {
  if (!relPath) return fallbackDomain
  const parts = relPath.split('/')
  if (parts[0] === 'src' && parts[1] === 'features' && parts[2]) return parts[2]
  return fallbackDomain
}

function collectRawRoutesFromManifest(webRoot, manifestFile) {
  const sf = parseSource(webRoot, manifestFile)
  const relManifest = toPosixPath(webRoot, manifestFile)
  const manifestDomain = domainFromManifestPath(relManifest)
  const rawRoutes = []

  function visit(node) {
    const arg0 =
      ts.isCallExpression(node) && node.arguments[0]
        ? unwrapExpression(node.arguments[0])
        : undefined
    if (
      ts.isCallExpression(node) &&
      ts.isIdentifier(node.expression) &&
      node.expression.text === 'defineRoutes' &&
      arg0 &&
      ts.isArrayLiteralExpression(arg0)
    ) {
      for (const element of arg0.elements) {
        if (!ts.isObjectLiteralExpression(element)) continue
        const metaProp = element.properties.find(
          (prop) => ts.isPropertyAssignment(prop) && propertyName(prop.name) === 'meta',
        )
        if (
          !metaProp ||
          !ts.isPropertyAssignment(metaProp) ||
          !ts.isObjectLiteralExpression(metaProp.initializer)
        ) {
          continue
        }
        const metaObj = metaProp.initializer
        const path = stringProp(metaObj, 'path')
        if (!path) continue
        const id = stringProp(metaObj, 'id') ?? path
        const importSpecifier = dynamicImportSource(element)
        const lazyModule = resolveModuleFile(webRoot, manifestFile, importSpecifier)
        rawRoutes.push({
          id,
          path,
          aliases: stringArrayProp(element, 'aliases'),
          shell: stringProp(element, 'shell') ?? 'app',
          redirectTo: stringProp(element, 'redirectTo') ?? null,
          inheritMetaFrom: stringProp(element, 'inheritMetaFrom') ?? null,
          manifestFile: relManifest,
          domain: manifestDomain,
          lazyModule,
          featureDir: featureDirFromModulePath(lazyModule, manifestDomain),
          rawMeta: {
            title: stringProp(metaObj, 'title') ?? id,
            workbenchId: stringProp(metaObj, 'workbenchId') ?? null,
            group: stringProp(metaObj, 'group') ?? null,
            navVisible: boolProp(metaObj, 'navVisible'),
            requiresAuth: boolProp(metaObj, 'requiresAuth'),
            permissionKey: stringProp(metaObj, 'permissionKey') ?? null,
            permissionKeysAny: stringArrayProp(metaObj, 'permissionKeysAny'),
            permissionKeysAll: stringArrayProp(metaObj, 'permissionKeysAll'),
          },
        })
      }
      return
    }
    ts.forEachChild(node, visit)
  }

  visit(sf)
  return rawRoutes
}

function resolveInheritedRoutes(rawRoutes) {
  const byId = new Map(rawRoutes.map((route) => [route.id, route]))
  const resolvedById = new Map()
  const visiting = new Set()

  function resolveOne(route) {
    if (resolvedById.has(route.id)) return resolvedById.get(route.id)
    if (visiting.has(route.id)) return route
    visiting.add(route.id)
    const parent = route.inheritMetaFrom ? byId.get(route.inheritMetaFrom) : undefined
    const resolvedParent = parent ? resolveOne(parent) : undefined

    const defaultRequiresAuth = route.shell !== 'public'
    const requiresAuth =
      route.rawMeta.requiresAuth ?? resolvedParent?.requiresAuth ?? defaultRequiresAuth
    const navVisible = route.rawMeta.navVisible ?? false
    const workbenchId = route.rawMeta.workbenchId ?? resolvedParent?.workbenchId ?? null
    const group = route.rawMeta.group ?? resolvedParent?.group ?? null

    const hasOwnPerm =
      Boolean(route.rawMeta.permissionKey) ||
      route.rawMeta.permissionKeysAny.length > 0 ||
      route.rawMeta.permissionKeysAll.length > 0
    const permissions = hasOwnPerm
      ? [
          ...new Set([
            ...(route.rawMeta.permissionKey ? [route.rawMeta.permissionKey] : []),
            ...route.rawMeta.permissionKeysAny,
            ...route.rawMeta.permissionKeysAll,
          ]),
        ].sort()
      : [...(resolvedParent?.permissions ?? [])]

    const resolved = {
      id: route.id,
      path: route.path,
      aliases: [...route.aliases].sort(),
      title: route.rawMeta.title,
      shell: route.shell,
      domain: route.domain,
      featureDir: route.featureDir,
      workbenchId,
      group,
      navVisible,
      requiresAuth,
      permissions,
      redirectTo: route.redirectTo,
      manifestFile: route.manifestFile,
      lazyModule: route.lazyModule,
    }
    visiting.delete(route.id)
    resolvedById.set(route.id, resolved)
    return resolved
  }

  return rawRoutes.map(resolveOne).sort((a, b) => a.id.localeCompare(b.id))
}

function compileRouteMatcher(routePattern) {
  if (!routePattern || routePattern === '*') return null
  const clean = routePattern.replace(/\/+$/, '') || '/'
  if (clean === '/') {
    return {
      exactRegex: /^\/$/,
      prefixSegments: [],
    }
  }
  const segments = clean.split('/').filter(Boolean)
  const regexParts = segments.map((seg) => {
    if (seg === '*') return '.*'
    if (seg.startsWith(':')) return '[^/?#]+'
    return seg.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
  })
  const staticPrefix = []
  for (const seg of segments) {
    if (seg.startsWith(':') || seg === '*') break
    staticPrefix.push(seg)
  }
  return {
    exactRegex: new RegExp(`^/${regexParts.join('/')}/?$`),
    staticPrefix: staticPrefix.length > 0 ? `/${staticPrefix.join('/')}` : null,
    segmentCount: segments.length,
  }
}

function extractSpecAstSignals(webRoot, filePath, visitedFixtures = new Set()) {
  const sf = parseSource(webRoot, filePath)
  const titles = []
  const routeCandidates = new Set()
  const apiPaths = new Set()
  const importedFixtures = []

  function recordUrlCandidate(rawText, isPrefix = false) {
    if (!rawText || !rawText.startsWith('/')) return
    if (rawText.startsWith('//') || rawText.startsWith('/assets/') || rawText.startsWith('/src/'))
      return
    const pathname = rawText.split(/[?#]/)[0]
    if (!pathname.startsWith('/')) return
    if (pathname.startsWith('/api/')) {
      apiPaths.add(pathname)
      return
    }
    if (pathname.length > 1 && /^\/[a-z0-9/_:.-]+$/i.test(pathname)) {
      routeCandidates.add(isPrefix ? `${pathname.replace(/\/+$/, '')}/*` : pathname)
    } else if (pathname === '/') {
      routeCandidates.add('/')
    }
  }

  function visit(node) {
    if (ts.isImportDeclaration(node) && ts.isStringLiteralLike(node.moduleSpecifier)) {
      const spec = node.moduleSpecifier.text
      if (spec.startsWith('.')) {
        const resolvedRel = resolveModuleFile(webRoot, filePath, spec)
        if (
          resolvedRel &&
          resolvedRel.startsWith('e2e/fixtures/') &&
          !visitedFixtures.has(resolvedRel)
        ) {
          visitedFixtures.add(resolvedRel)
          importedFixtures.push(resolvedRel)
        }
      }
    }
    if (
      ts.isCallExpression(node) &&
      node.arguments.length >= 2 &&
      (ts.isArrowFunction(node.arguments[node.arguments.length - 1]) ||
        ts.isFunctionExpression(node.arguments[node.arguments.length - 1])) &&
      ((ts.isIdentifier(node.expression) && node.expression.text === 'test') ||
        (ts.isPropertyAccessExpression(node.expression) &&
          ts.isIdentifier(node.expression.expression) &&
          node.expression.expression.text === 'test' &&
          !['describe', 'beforeEach', 'afterEach', 'beforeAll', 'afterAll', 'step'].includes(
            node.expression.name.text,
          )))
    ) {
      titles.push(node.arguments[0].getText(sf))
    }
    if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
      recordUrlCandidate(node.text, false)
    } else if (ts.isTemplateExpression(node)) {
      const rebuilt =
        node.head.text + node.templateSpans.map((span) => `:param${span.literal.text}`).join('')
      if (rebuilt.startsWith('/')) {
        const cleanPath = rebuilt.split(/[?#]/)[0]
        if (cleanPath.startsWith('/api/')) {
          apiPaths.add(cleanPath.split('/:param')[0].replace(/\/+$/, ''))
        } else if (cleanPath.length > 1) {
          recordUrlCandidate(cleanPath, false)
        }
      }
    }
    ts.forEachChild(node, visit)
  }

  visit(sf)

  for (const fixtureRel of importedFixtures) {
    if (
      fixtureRel === 'e2e/fixtures/mock-app.ts' ||
      fixtureRel === 'e2e/fixtures/baseline-data.ts'
    ) {
      continue
    }
    const fixtureSignals = extractSpecAstSignals(
      webRoot,
      resolve(webRoot, fixtureRel),
      visitedFixtures,
    )
    for (const candidate of fixtureSignals.routeCandidates) routeCandidates.add(candidate)
    for (const api of fixtureSignals.apiPaths) apiPaths.add(api)
  }

  return {
    titles,
    routeCandidates: [...routeCandidates].sort(),
    apiPaths: [...apiPaths].sort(),
    importedFixtures: importedFixtures.sort(),
  }
}

function matchCandidatesToRoutes(candidates, routesWithMatchers) {
  const matchedRouteIds = new Set()
  for (const candidate of candidates) {
    if (candidate.endsWith('/*')) {
      const prefix = candidate.slice(0, -2)
      if (prefix && prefix !== '/') {
        for (const entry of routesWithMatchers) {
          if (entry.patterns.some((pat) => pat === prefix || pat.startsWith(`${prefix}/`))) {
            matchedRouteIds.add(entry.route.id)
          }
        }
      }
      continue
    }
    let exactMatched = false
    for (const entry of routesWithMatchers) {
      for (const matcher of entry.matchers) {
        if (matcher.exactRegex.test(candidate)) {
          matchedRouteIds.add(entry.route.id)
          exactMatched = true
        }
      }
    }
    if (!exactMatched && candidate !== '/' && candidate.split('/').filter(Boolean).length >= 2) {
      for (const entry of routesWithMatchers) {
        if (entry.patterns.some((pat) => pat.startsWith(`${candidate}/`))) {
          matchedRouteIds.add(entry.route.id)
        }
      }
    }
  }
  return [...matchedRouteIds].sort()
}

export function buildFeatureMap(webRoot = defaultWebRoot) {
  const manifestFiles = [
    ...collectFiles(resolve(webRoot, 'src/features'), (fp) =>
      /^routes\.tsx?$/.test(posix.basename(toPosixPath(webRoot, fp))),
    ),
    resolve(webRoot, 'src/routes/fallback-routes.ts'),
  ].sort()

  const rawRoutes = manifestFiles.flatMap((fp) => collectRawRoutesFromManifest(webRoot, fp))
  const routes = resolveInheritedRoutes(rawRoutes)

  const runtimePaths = [
    ...new Set(routes.flatMap((route) => [route.path, ...route.aliases])),
  ].sort()

  const routesWithMatchers = routes
    .filter((route) => route.path !== '*')
    .map((route) => {
      const patterns = [route.path, ...route.aliases].filter((p) => p && p !== '*')
      return {
        route,
        patterns,
        matchers: patterns.map(compileRouteMatcher).filter(Boolean),
      }
    })

  const routeById = new Map(routes.map((route) => [route.id, route]))

  const vitestFiles = collectFiles(resolve(webRoot, 'src/features'), (fp) =>
    /\.(?:test|spec)\.tsx?$/.test(fp),
  ).map((fp) => toPosixPath(webRoot, fp))

  const vitestByFeatureDir = new Map()
  for (const vf of vitestFiles) {
    const dir = vf.split('/')[2]
    if (!vitestByFeatureDir.has(dir)) vitestByFeatureDir.set(dir, [])
    vitestByFeatureDir.get(dir).push(vf)
  }

  const specDirs = [
    ['e2e/ui-mock', 'ui-mock'],
    ['e2e/visual', 'visual'],
    ['e2e/flows', 'real-flow'],
    ['e2e/api', 'real-api'],
  ]

  const specs = []
  for (const [subDir, mode] of specDirs) {
    const files = collectFiles(resolve(webRoot, subDir), (fp) => fp.endsWith('.spec.ts'))
    for (const fp of files) {
      const relSpec = toPosixPath(webRoot, fp)
      const signals = extractSpecAstSignals(webRoot, fp)
      const isHarness = HARNESS_SPECS.has(relSpec)
      const matchedRouteIds = isHarness
        ? []
        : matchCandidatesToRoutes(signals.routeCandidates, routesWithMatchers)

      const domains = new Set()
      const featureDirs = new Set()
      for (const routeId of matchedRouteIds) {
        const route = routeById.get(routeId)
        if (route && route.domain !== 'fallback') {
          domains.add(route.domain)
          featureDirs.add(route.featureDir)
        }
      }

      if (!isHarness && domains.size === 0) {
        for (const apiPath of signals.apiPaths) {
          for (const [prefix, domain] of API_PREFIX_DOMAIN_HINTS) {
            if (apiPath === prefix || apiPath.startsWith(`${prefix}/`)) {
              domains.add(domain)
              featureDirs.add(domain)
            }
          }
        }
      }

      const scope = isHarness
        ? 'harness'
        : mode === 'visual'
          ? 'visual-shared'
          : domains.size > 0
            ? 'feature'
            : 'shared'

      specs.push({
        spec: relSpec,
        mode,
        scope,
        testCount: signals.titles.length,
        domains: [...domains].sort(),
        featureDirs: [...featureDirs].sort(),
        routeIds: matchedRouteIds,
      })
    }
  }
  specs.sort((a, b) => a.spec.localeCompare(b.spec))

  const domainNames = [
    ...new Set(routes.map((r) => r.domain).filter((d) => d !== 'fallback')),
  ].sort()
  const domains = domainNames.map((domain) => {
    const domainRoutes = routes.filter((r) => r.domain === domain)
    const featureDirs = [...new Set([domain, ...domainRoutes.map((r) => r.featureDir)])].sort()
    const uiMockSpecs = specs
      .filter((s) => (s.mode === 'ui-mock' || s.mode === 'visual') && s.domains.includes(domain))
      .map((s) => s.spec)
    const realSpecs = specs
      .filter(
        (s) => (s.mode === 'real-flow' || s.mode === 'real-api') && s.domains.includes(domain),
      )
      .map((s) => s.spec)
    const unitTests = [
      ...new Set(featureDirs.flatMap((dir) => vitestByFeatureDir.get(dir) ?? [])),
    ].sort()
    const sampleTitles = [
      ...new Set(domainRoutes.filter((r) => r.navVisible).map((r) => r.title)),
    ].slice(0, 8)

    return {
      domain,
      featureDirs,
      routeCount: domainRoutes.length,
      navTitles: sampleTitles,
      unitTestCount: unitTests.length,
      uiMockSpecs,
      realSpecs,
      cliHints: DOMAIN_CLI_HINTS[domain] ?? ['soha diagnose --profile local'],
    }
  })

  return {
    schemaVersion: SCHEMA_VERSION,
    summary: {
      domainCount: domains.length,
      routeCount: routes.length,
      runtimePathCount: runtimePaths.length,
      playwrightSpecCount: specs.length,
      uiMockAndVisualSpecCount: specs.filter((s) => s.mode === 'ui-mock' || s.mode === 'visual')
        .length,
      realSpecCount: specs.filter((s) => s.mode === 'real-flow' || s.mode === 'real-api').length,
      vitestFeatureSpecCount: vitestFiles.length,
    },
    domains,
    routes,
    specs,
  }
}

export function validateFeatureMapIntegrity(featureMap, webRoot = defaultWebRoot) {
  const issues = []
  const routeBaselinePath = resolve(webRoot, 'scripts/baselines/route-baseline.json')
  if (existsSync(routeBaselinePath)) {
    const routeBaseline = JSON.parse(readFileSync(routeBaselinePath, 'utf8'))
    const expectedRuntimeCount = routeBaseline?.paths?.runtime?.length
    if (
      typeof expectedRuntimeCount === 'number' &&
      featureMap.summary.runtimePathCount !== expectedRuntimeCount
    ) {
      issues.push(
        `Runtime path count (${featureMap.summary.runtimePathCount}) diverges from route-baseline.json (${expectedRuntimeCount}).`,
      )
    }
  }

  for (const route of featureMap.routes) {
    if (route.lazyModule && !existsSync(resolve(webRoot, route.lazyModule))) {
      issues.push(
        `Route ${route.id} (${route.path}) points to missing lazyModule ${route.lazyModule}.`,
      )
    }
    if (!existsSync(resolve(webRoot, route.manifestFile))) {
      issues.push(`Route ${route.id} points to missing manifest ${route.manifestFile}.`)
    }
  }

  for (const spec of featureMap.specs) {
    if (!existsSync(resolve(webRoot, spec.spec))) {
      issues.push(`Mapped Playwright spec does not exist on disk: ${spec.spec}.`)
    }
    if (spec.testCount === 0) {
      issues.push(`Playwright spec ${spec.spec} registered 0 test() blocks.`)
    }
    if (spec.scope === 'shared') {
      issues.push(
        `Playwright spec ${spec.spec} could not be mapped to any feature domain/route and is not listed in HARNESS_SPECS.`,
      )
    }
  }

  const cliDocsPath = resolve(webRoot, '../cli/docs/commands.md')
  if (existsSync(cliDocsPath)) {
    const cliDocs = readFileSync(cliDocsPath, 'utf8')
    const validTopCommands = new Set(
      [...cliDocs.matchAll(/^\| `([a-z0-9-]+)(?: [a-z0-9-]+)*` \|/gm)].map((m) => m[1]),
    )
    for (const domain of featureMap.domains) {
      for (const hint of domain.cliHints) {
        const match = hint.match(/^soha\s+([a-z0-9-]+)/)
        if (!match || !validTopCommands.has(match[1])) {
          issues.push(
            `Domain ${domain.domain} references unknown CLI top-level command in '${hint}' (check cli/docs/commands.md).`,
          )
        }
      }
    }
  }

  return issues
}

export function queryFeatureMap(featureMap, rawQuery, webRoot = defaultWebRoot) {
  const query = rawQuery.trim().toLowerCase()
  const matchedRoutes = featureMap.routes.filter(
    (route) =>
      route.id.toLowerCase().includes(query) ||
      route.path.toLowerCase().includes(query) ||
      route.title.toLowerCase().includes(query) ||
      route.domain.toLowerCase().includes(query) ||
      route.featureDir.toLowerCase().includes(query) ||
      route.aliases.some((a) => a.toLowerCase().includes(query)) ||
      route.permissions.some((p) => p.toLowerCase().includes(query)),
  )
  const routeIdSet = new Set(matchedRoutes.map((r) => r.id))
  const domainSet = new Set(matchedRoutes.map((r) => r.domain).filter((d) => d !== 'fallback'))
  for (const d of featureMap.domains) {
    if (
      d.domain.toLowerCase().includes(query) ||
      d.featureDirs.some((fd) => fd.toLowerCase().includes(query))
    ) {
      domainSet.add(d.domain)
    }
  }

  const candidateSpecs = new Set(
    featureMap.specs
      .filter(
        (spec) =>
          (spec.mode === 'ui-mock' || spec.mode === 'visual') &&
          (spec.spec.toLowerCase().includes(query) ||
            spec.routeIds.some((id) => routeIdSet.has(id))),
      )
      .map((spec) => spec.spec),
  )

  if (candidateSpecs.size === 0 && domainSet.size > 0) {
    for (const domain of [...domainSet].sort()) {
      const domainSpecs = featureMap.specs
        .filter(
          (spec) =>
            (spec.mode === 'ui-mock' || spec.mode === 'visual') && spec.domains.includes(domain),
        )
        .map((spec) => spec.spec)
      for (const spec of domainSpecs.slice(0, 2)) candidateSpecs.add(spec)
    }
  }

  if (candidateSpecs.size === 0 && (matchedRoutes.length > 0 || domainSet.size > 0)) {
    for (const fallbackSpec of SHARED_UI_FALLBACK_SPECS) {
      if (existsSync(resolve(webRoot, fallbackSpec))) candidateSpecs.add(fallbackSpec)
    }
  }

  const cliHints = [
    ...new Set(
      featureMap.domains.filter((d) => domainSet.has(d.domain)).flatMap((d) => d.cliHints),
    ),
  ]

  return {
    query: rawQuery,
    domains: [...domainSet].sort(),
    routes: matchedRoutes,
    playwrightSpecs: [...candidateSpecs].sort(),
    cliHints,
  }
}

export function selectImpactForChangedFiles(featureMap, rawPaths, webRoot = defaultWebRoot) {
  const normalized = rawPaths
    .map((input) => {
      const trimmed = input.trim().replace(/\\/g, '/')
      if (!trimmed) return null
      if (trimmed.startsWith('web/')) return trimmed.slice(4)
      const abs = resolve(webRoot, trimmed)
      if (abs.startsWith(webRoot + sep)) return toPosixPath(webRoot, abs)
      return trimmed.replace(/^\.\//, '')
    })
    .filter(Boolean)

  const matchedRouteIds = new Set()
  const matchedDomains = new Set()
  const matchedFeatureDirs = new Set()
  const directSpecs = new Set()
  const directVitests = new Set()
  let sharedShellTouched = false
  let harnessTouched = false

  const featureDirToDomain = new Map()
  for (const d of featureMap.domains) {
    for (const fd of d.featureDirs) featureDirToDomain.set(fd, d.domain)
  }

  for (const rel of normalized) {
    if (/^e2e\/(?:ui-mock|visual)\/.*\.spec\.ts$/.test(rel) && existsSync(resolve(webRoot, rel))) {
      directSpecs.add(rel)
      continue
    }
    if (/^(?:e2e\/fixtures\/|scripts\/.*e2e|playwright\.config\.ts)/.test(rel)) {
      harnessTouched = true
      sharedShellTouched = true
      continue
    }
    if (rel.startsWith('src/features/')) {
      const parts = rel.split('/')
      const featureDir = parts[2]
      if (featureDir) {
        matchedFeatureDirs.add(featureDir)
        const mappedDomain = featureDirToDomain.get(featureDir) ?? featureDir
        matchedDomains.add(mappedDomain)
      }
      if (/\.(?:test|spec)\.tsx?$/.test(rel) && existsSync(resolve(webRoot, rel))) {
        directVitests.add(rel)
      } else {
        const stem = rel.replace(/\.tsx?$/, '')
        for (const ext of ['.test.tsx', '.test.ts']) {
          if (existsSync(resolve(webRoot, `${stem}${ext}`))) directVitests.add(`${stem}${ext}`)
        }
      }
      const exactRoutes = featureMap.routes.filter(
        (route) => route.lazyModule === rel || route.manifestFile === rel,
      )
      if (exactRoutes.length > 0) {
        for (const route of exactRoutes) matchedRouteIds.add(route.id)
      } else {
        for (const route of featureMap.routes) {
          if (!route.lazyModule) continue
          const lazyDir = posix.dirname(route.lazyModule)
          if (
            lazyDir === posix.dirname(rel) ||
            (lazyDir.split('/').length >= 4 && rel.startsWith(`${lazyDir}/`))
          ) {
            matchedRouteIds.add(route.id)
          }
        }
      }
      continue
    }
    const isRootBundleInput =
      rel.startsWith('src/') ||
      rel.startsWith('public/') ||
      rel === 'index.html' ||
      rel === 'package.json' ||
      /^(?:vite|tailwind|postcss)\.config\.[cm]?[jt]s$/.test(rel) ||
      /^tsconfig(?:\..+)?\.json$/.test(rel)
    if (isRootBundleInput) {
      sharedShellTouched = true
    }
  }

  const candidateSpecs = new Set(directSpecs)
  const coveredDomains = new Set()
  if (matchedRouteIds.size > 0) {
    for (const spec of featureMap.specs) {
      if (
        (spec.mode === 'ui-mock' || spec.mode === 'visual') &&
        spec.routeIds.some((id) => matchedRouteIds.has(id))
      ) {
        candidateSpecs.add(spec.spec)
        for (const d of spec.domains) coveredDomains.add(d)
      }
    }
  }
  for (const domain of matchedDomains) {
    if (coveredDomains.has(domain)) continue
    const domainSpecs = featureMap.specs
      .filter(
        (spec) =>
          (spec.mode === 'ui-mock' || spec.mode === 'visual') && spec.domains.includes(domain),
      )
      .map((spec) => spec.spec)
    // Select up to 2 representative domain smoke specs when the edited sub-page has no dedicated route spec.
    for (const spec of domainSpecs.slice(0, 2)) {
      candidateSpecs.add(spec)
      coveredDomains.add(domain)
    }
  }
  if (
    sharedShellTouched ||
    (candidateSpecs.size === 0 && normalized.some((p) => p.startsWith('src/')))
  ) {
    for (const fallbackSpec of SHARED_UI_FALLBACK_SPECS) {
      if (existsSync(resolve(webRoot, fallbackSpec))) candidateSpecs.add(fallbackSpec)
    }
  }
  if (harnessTouched) {
    for (const harnessSpec of HARNESS_SPECS) {
      if (existsSync(resolve(webRoot, harnessSpec))) candidateSpecs.add(harnessSpec)
    }
  }

  const cliHints = [
    ...new Set(
      featureMap.domains.filter((d) => matchedDomains.has(d.domain)).flatMap((d) => d.cliHints),
    ),
  ]

  return {
    changedFiles: normalized,
    domains: [...matchedDomains].sort(),
    featureDirs: [...matchedFeatureDirs].sort(),
    routeIds: [...matchedRouteIds].sort(),
    vitestSpecs: [...directVitests].sort(),
    playwrightSpecs: [...candidateSpecs].sort(),
    cliHints,
  }
}

export function gitChangedWebFiles(webRoot = defaultWebRoot) {
  const repoRoot = resolve(webRoot, '..')
  const tracked = execFileSync(
    'git',
    [
      '--literal-pathspecs',
      '-c',
      'core.fsmonitor=false',
      '-c',
      'diff.renames=false',
      '-C',
      repoRoot,
      'diff',
      '--name-only',
      '--no-ext-diff',
      '--no-renames',
      '-z',
      'HEAD',
      '--',
      'web/',
    ],
    { encoding: 'utf8' },
  )
    .split('\0')
    .filter(Boolean)
  const untracked = execFileSync(
    'git',
    [
      '--literal-pathspecs',
      '-c',
      'core.fsmonitor=false',
      '-C',
      repoRoot,
      'ls-files',
      '--others',
      '--exclude-standard',
      '-z',
      '--',
      'web/',
    ],
    { encoding: 'utf8' },
  )
    .split('\0')
    .filter(Boolean)
  return [...new Set([...tracked, ...untracked])].sort()
}

function parseCliArgs(argv) {
  const options = {
    baseline: defaultBaselinePath,
    check: false,
    write: false,
    json: false,
    query: null,
    changed: [],
    gitChanged: false,
  }
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i]
    if (arg === '--check') options.check = true
    else if (arg === '--write') options.write = true
    else if (arg === '--json') options.json = true
    else if (arg === '--git-changed') options.gitChanged = true
    else if (arg === '--baseline') {
      const val = argv[++i]
      if (!val) throw new Error('--baseline requires a path')
      options.baseline = resolve(process.cwd(), val)
    } else if (arg === '--query') {
      const val = argv[++i]
      if (!val) throw new Error('--query requires a search term')
      options.query = val
    } else if (arg === '--changed') {
      while (i + 1 < argv.length && !argv[i + 1].startsWith('--')) {
        options.changed.push(argv[++i])
      }
      if (options.changed.length === 0) throw new Error('--changed requires at least one path')
    } else if (arg === '--help' || arg === '-h') {
      console.log(`Usage: node scripts/feature-map.mjs [options]

Options:
  --check                  Verify feature-map.json matches AST routes, Playwright specs, and CLI docs.
  --write                  Regenerate scripts/baselines/feature-map.json from source.
  --query <term>           Look up UI titles, routes, permissions, Playwright specs, and CLI hints.
  --changed <path...>      Resolve affected domains, Vitest specs, and Playwright specs for files.
  --git-changed            Resolve affected specs from uncommitted git changes under web/.
  --json                   Emit machine-readable JSON.`)
      process.exit(0)
    } else {
      throw new Error(`Unknown option: ${arg}`)
    }
  }
  return options
}

async function runCli() {
  const options = parseCliArgs(process.argv.slice(2))
  const featureMap = buildFeatureMap(defaultWebRoot)
  const issues = validateFeatureMapIntegrity(featureMap, defaultWebRoot)
  if (issues.length > 0) {
    for (const issue of issues) console.error(`Feature map integrity error: ${issue}`)
    process.exit(1)
  }

  if (options.write) {
    const formatted = await format(JSON.stringify(featureMap, null, 2), {
      ...(await resolveConfig(options.baseline)),
      filepath: options.baseline,
    })
    writeFileSync(options.baseline, formatted, 'utf8')
    console.log(
      `Wrote ${toPosixPath(defaultWebRoot, options.baseline)} (${featureMap.summary.domainCount} domains, ${featureMap.summary.runtimePathCount} runtime paths, ${featureMap.summary.uiMockAndVisualSpecCount} browser specs).`,
    )
    return
  }

  if (options.check) {
    if (!existsSync(options.baseline)) {
      console.error(
        `Missing feature map baseline: ${toPosixPath(defaultWebRoot, options.baseline)}. Run 'npm run update:feature-map'.`,
      )
      process.exit(1)
    }
    const saved = JSON.parse(readFileSync(options.baseline, 'utf8'))
    if (JSON.stringify(saved) !== JSON.stringify(featureMap)) {
      console.error(
        `Feature map is out of sync with current routes/specs: ${toPosixPath(defaultWebRoot, options.baseline)}. Run 'npm run update:feature-map' in web/.`,
      )
      process.exit(1)
    }
    console.log(
      `Feature map verified: ${featureMap.summary.domainCount} domains, ${featureMap.summary.runtimePathCount} runtime paths, ${featureMap.summary.uiMockAndVisualSpecCount} ui-mock/visual specs, ${featureMap.summary.realSpecCount} real specs.`,
    )
    return
  }

  if (options.query) {
    const result = queryFeatureMap(featureMap, options.query)
    if (options.json) {
      console.log(JSON.stringify(result, null, 2))
    } else {
      console.log(`Query: ${result.query}`)
      console.log(`Domains (${result.domains.length}): ${result.domains.join(', ') || 'none'}`)
      console.log(`Routes (${result.routes.length}):`)
      for (const r of result.routes.slice(0, 15)) {
        console.log(
          `  - [${r.id}] ${r.title} -> ${r.path} (${r.lazyModule ?? `redirect:${r.redirectTo}`})`,
        )
      }
      console.log(`Playwright specs (${result.playwrightSpecs.length}):`)
      for (const s of result.playwrightSpecs) console.log(`  - ${s}`)
      if (result.cliHints.length > 0) {
        console.log(`CLI hints:`)
        for (const c of result.cliHints) console.log(`  - ${c}`)
      }
    }
    return
  }

  if (options.gitChanged || options.changed.length > 0) {
    const inputPaths = options.gitChanged ? gitChangedWebFiles(defaultWebRoot) : options.changed
    const result = selectImpactForChangedFiles(featureMap, inputPaths, defaultWebRoot)
    if (options.json) {
      console.log(JSON.stringify(result, null, 2))
    } else {
      console.log(`Changed files: ${result.changedFiles.length}`)
      console.log(`Domains: ${result.domains.join(', ') || 'none'}`)
      console.log(
        `Targeted Vitest specs (${result.vitestSpecs.length}): ${result.vitestSpecs.join(' ') || 'none'}`,
      )
      console.log(`Targeted Playwright specs (${result.playwrightSpecs.length}):`)
      for (const s of result.playwrightSpecs) console.log(`  - ${s}`)
      if (result.cliHints.length > 0) {
        console.log(`Related CLI commands: ${result.cliHints.join(' | ')}`)
      }
    }
    return
  }

  if (options.json) {
    console.log(JSON.stringify(featureMap.summary, null, 2))
  } else {
    console.log('Soha Web Feature Map Summary')
    for (const [k, v] of Object.entries(featureMap.summary)) {
      console.log(`  ${k}: ${v}`)
    }
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCli().catch((error) => {
    console.error(`Feature map failed: ${error.message}`)
    process.exit(2)
  })
}
