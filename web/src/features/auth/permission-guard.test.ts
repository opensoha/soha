import fs from 'node:fs'
import path from 'node:path'
import permissionCatalogArtifact from '@opensoha/contracts/auth/permission-catalog.json'
import type { PermissionCatalog } from '@opensoha/contracts/gen/ts/sohaapi'
import { describe, expect, it } from 'vitest'

const permissionCatalog = permissionCatalogArtifact as PermissionCatalog

const ACTIVE_KEYS = new Set(permissionCatalog.permissions.map((permission) => permission.key))

const RETIRED_LEGACY_KEYS = new Set([
  'plugin.manage',
  'observe.alert-rules.manage',
  'virtualization.vms.manage',
  'docker.projects.manage',
  'access.directory.manage',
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

export function scanSourceForLegacyPermissions(source: string, retiredKeys: Set<string>): string[] {
  const found = new Set<string>()
  for (const match of source.matchAll(/['"]([a-z0-9_.-]+)['"]/g)) {
    const token = match[1]
    if (token && (retiredKeys.has(token) || (token.endsWith('.manage') && !ACTIVE_KEYS.has(token)))) {
      found.add(token)
    }
  }
  return [...found].sort()
}

describe('web legacy permission guard', () => {
  it('verifies the canonical permission catalog contains only active permissions', () => {
    const nonActive = permissionCatalog.permissions.filter((permission) => permission.status !== 'active')
    expect(nonActive).toEqual([])
  })

  it('blocks retired legacy permission references across production web source', () => {
    const webRoot = path.resolve(__dirname, '../../..')
    const srcRoot = path.join(webRoot, 'src')
    const files = collectSourceFiles(srcRoot)
    const unexpected: string[] = []

    for (const fullPath of files) {
      const rel = path.relative(webRoot, fullPath).split(path.sep).join('/')
      const hits = scanSourceForLegacyPermissions(fs.readFileSync(fullPath, 'utf8'), RETIRED_LEGACY_KEYS)
      for (const key of hits) {
        unexpected.push(`${rel}::${key}`)
      }
    }

    expect(unexpected).toEqual([])
  })

  it('catches synthetic legacy permission references in negative counterexamples', () => {
    expect(
      scanSourceForLegacyPermissions("const ok = hasPermission(snap, 'plugin.manage')", RETIRED_LEGACY_KEYS),
    ).toEqual(['plugin.manage'])
    expect(
      scanSourceForLegacyPermissions(
        'const ok = hasPermission(snap, "observe.alert-rules.manage")',
        RETIRED_LEGACY_KEYS,
      ),
    ).toEqual(['observe.alert-rules.manage'])
    expect(
      scanSourceForLegacyPermissions("const ok = hasPermission(snap, 'plugin.install')", RETIRED_LEGACY_KEYS),
    ).toEqual([])
  })
})
