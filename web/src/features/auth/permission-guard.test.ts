import fs from 'node:fs'
import path from 'node:path'
import permissionCatalogArtifact from '@opensoha/contracts/auth/permission-catalog.json'
import type { PermissionCatalog } from '@opensoha/contracts/gen/ts/sohaapi'
import { describe, expect, it } from 'vitest'

const permissionCatalog = permissionCatalogArtifact as PermissionCatalog

const LEGACY_KEYS = new Set(
  permissionCatalog.permissions
    .filter((permission) => permission.status !== 'active' || !permission.assignable)
    .map((permission) => permission.key),
)

// Files that legitimately define or map legacy permission metadata.
const CATALOG_META_ALLOWLIST = new Set([
  'src/features/auth/permission-catalog.ts',
  'src/features/auth/permission-snapshot.ts',
  'src/features/access/roles/permission-model.tsx',
])

// Temporary B4-R12 backward-compatibility checks (must shrink to empty once removed).
const TEMPORARY_LEGACY_COMPAT_ALLOWLIST = new Set([
  'src/features/observability/dashboards/detail-page.tsx::observe.alert-rules.manage',
  'src/features/observability/rules/page.tsx::observe.alert-rules.manage',
  'src/features/plugins/shared/permissions.ts::plugin.manage',
])

function collectSourceFiles(dir: string, out: string[] = []): string[] {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      collectSourceFiles(full, out)
      continue
    }
    if (!/\.(ts|tsx)$/.test(entry.name)) {
      continue
    }
    if (/\.(test|spec)\.(ts|tsx)$/.test(entry.name)) {
      continue
    }
    out.push(full)
  }
  return out
}

export function scanSourceForLegacyPermissions(source: string, legacyKeys: Set<string>): string[] {
  const found = new Set<string>()
  for (const match of source.matchAll(/['"]([a-z0-9_.-]+)['"]/g)) {
    const token = match[1]
    if (token && legacyKeys.has(token)) {
      found.add(token)
    }
  }
  return [...found].sort()
}

describe('web legacy permission guard', () => {
  it('blocks new direct legacy permission references across production web source', () => {
    const webRoot = path.resolve(__dirname, '../../..')
    const srcRoot = path.join(webRoot, 'src')
    const files = collectSourceFiles(srcRoot)
    const unexpected: string[] = []
    const observedAllowlisted = new Set<string>()

    for (const fullPath of files) {
      const rel = path.relative(webRoot, fullPath).split(path.sep).join('/')
      if (CATALOG_META_ALLOWLIST.has(rel)) {
        continue
      }
      const hits = scanSourceForLegacyPermissions(fs.readFileSync(fullPath, 'utf8'), LEGACY_KEYS)
      for (const key of hits) {
        const pair = `${rel}::${key}`
        if (TEMPORARY_LEGACY_COMPAT_ALLOWLIST.has(pair)) {
          observedAllowlisted.add(pair)
        } else {
          unexpected.push(pair)
        }
      }
    }

    expect(unexpected).toEqual([])
    expect([...observedAllowlisted].sort()).toEqual([...TEMPORARY_LEGACY_COMPAT_ALLOWLIST].sort())
  })

  it('catches synthetic legacy permission references in negative counterexamples', () => {
    expect(
      scanSourceForLegacyPermissions("const ok = hasPermission(snap, 'plugin.manage')", LEGACY_KEYS),
    ).toEqual(['plugin.manage'])
    expect(
      scanSourceForLegacyPermissions(
        'const ok = hasPermission(snap, "observe.alert-rules.manage")',
        LEGACY_KEYS,
      ),
    ).toEqual(['observe.alert-rules.manage'])
    expect(
      scanSourceForLegacyPermissions("const ok = hasPermission(snap, 'plugin.install')", LEGACY_KEYS),
    ).toEqual([])
  })
})
