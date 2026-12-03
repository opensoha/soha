import type {
  SoftwarePackage,
  SoftwarePackageListEnvelope,
} from '@/features/identity/software/types'
import { api } from '@/services/api-client'
import { queryOptions } from '@tanstack/react-query'

export const SOFTWARE_CATALOG_PAGE_LIMIT = 200
export const SOFTWARE_CATALOG_MAX_PAGES = 10

export type SoftwareReleaseFormat = 'exe' | 'msi' | 'dmg' | 'deb' | 'rpm'

type RecognizedPackage = {
  package: SoftwarePackage
  format: SoftwareReleaseFormat
  historical: boolean
}

export interface SoftwareDownloadRelease {
  kind: 'release'
  key: string
  package: SoftwarePackage
  format: SoftwareReleaseFormat
  historical: boolean
}

export interface SoftwareDownloadConflict {
  kind: 'conflict'
  key: string
  label: string
  softwareId: string
  version: string
  platform: string
  arch: string
  format: SoftwareReleaseFormat
  historical: boolean
  packageIds: string[]
  fileNames: string[]
  sha256: string[]
}

export type SoftwareDownloadEntry = SoftwareDownloadRelease | SoftwareDownloadConflict

export interface SoftwareDownloadCatalog {
  entries: SoftwareDownloadEntry[]
  conflicts: SoftwareDownloadConflict[]
}

export interface AuthorizedSoftwareCatalog {
  items: SoftwarePackage[]
  complete: boolean
  pages: number
  nextCursor?: string
}

const WINDOWS_EXE_ID = 'soha-app-windows-exe'
const WINDOWS_MSI_ID = 'soha-app-windows-msi'
const HISTORICAL_ID = 'soha-app'
const SHA256_PATTERN = /^[0-9a-f]{64}$/i

export function isValidSHA256(value: string) {
  return SHA256_PATTERN.test(value)
}

function recognizePackage(item: SoftwarePackage): RecognizedPackage | null {
  const fileName = item.fileName.toLowerCase()
  if (item.softwareId === WINDOWS_EXE_ID && item.platform === 'windows') {
    return fileName.endsWith('.exe') ? { package: item, format: 'exe', historical: false } : null
  }
  if (item.softwareId === WINDOWS_MSI_ID && item.platform === 'windows') {
    return fileName.endsWith('.msi') ? { package: item, format: 'msi', historical: false } : null
  }
  if (item.softwareId !== HISTORICAL_ID) return null
  if (item.platform === 'windows' && fileName.endsWith('-installer.exe')) {
    return { package: item, format: 'exe', historical: true }
  }
  if (item.platform === 'darwin' && fileName.endsWith('.dmg')) {
    return { package: item, format: 'dmg', historical: true }
  }
  if (item.platform === 'linux' && fileName.endsWith('.deb')) {
    return { package: item, format: 'deb', historical: true }
  }
  if (item.platform === 'linux' && fileName.endsWith('.rpm')) {
    return { package: item, format: 'rpm', historical: true }
  }
  return null
}

const releaseKey = (item: SoftwarePackage, format: SoftwareReleaseFormat) =>
  `${item.softwareId}\0${item.version}\0${item.platform}\0${item.arch}\0${format}`

const windowsTargetKey = (item: SoftwarePackage) =>
  `${item.version}\0${item.platform}\0${item.arch}`

export function buildSoftwareDownloads(items: SoftwarePackage[]): SoftwareDownloadCatalog {
  const recognized = items
    .map(recognizePackage)
    .filter((item): item is RecognizedPackage => item !== null)
  const currentEXETargets = new Set(
    recognized
      .filter(
        (item) => !item.historical && item.format === 'exe' && item.package.platform === 'windows',
      )
      .map((item) => windowsTargetKey(item.package)),
  )

  const groups = new Map<string, RecognizedPackage[]>()
  for (const item of recognized) {
    if (
      item.historical &&
      item.package.platform === 'windows' &&
      currentEXETargets.has(windowsTargetKey(item.package))
    ) {
      continue
    }
    if (!isValidSHA256(item.package.sha256)) continue
    const key = releaseKey(item.package, item.format)
    const group = groups.get(key)
    if (group) group.push(item)
    else groups.set(key, [item])
  }

  const entries: SoftwareDownloadEntry[] = []
  const conflicts: SoftwareDownloadConflict[] = []
  for (const [key, group] of groups) {
    const distinct = new Map<string, RecognizedPackage>()
    for (const item of group) {
      const digest = item.package.sha256.toLowerCase()
      if (!distinct.has(digest)) distinct.set(digest, item)
    }
    const first = group[0]
    if (!first) continue
    if (distinct.size === 1) {
      entries.push({
        kind: 'release',
        key,
        package: first.package,
        format: first.format,
        historical: first.historical,
      })
      continue
    }
    const conflicting = [...distinct.values()]
    const conflict: SoftwareDownloadConflict = {
      kind: 'conflict',
      key,
      label: `${first.package.softwareId} ${first.package.version} · ${first.package.platform}/${first.package.arch} · ${first.format}`,
      softwareId: first.package.softwareId,
      version: first.package.version,
      platform: first.package.platform,
      arch: first.package.arch,
      format: first.format,
      historical: first.historical,
      packageIds: conflicting.map((item) => item.package.id),
      fileNames: conflicting.map((item) => item.package.fileName),
      sha256: conflicting.map((item) => item.package.sha256),
    }
    entries.push(conflict)
    conflicts.push(conflict)
  }
  return { entries, conflicts }
}

export async function loadAuthorizedSoftwareCatalog(
  maxPages = SOFTWARE_CATALOG_MAX_PAGES,
  signal?: AbortSignal,
): Promise<AuthorizedSoftwareCatalog> {
  const items: SoftwarePackage[] = []
  let cursor = ''
  let pages = 0
  while (pages < maxPages) {
    signal?.throwIfAborted()
    const params = new URLSearchParams({ limit: String(SOFTWARE_CATALOG_PAGE_LIMIT) })
    if (cursor) params.set('cursor', cursor)
    const path = `/software/packages?${params.toString()}`
    const page = signal
      ? await api.getEnvelope<SoftwarePackageListEnvelope>(path, { signal })
      : await api.getEnvelope<SoftwarePackageListEnvelope>(path)
    items.push(...(Array.isArray(page.items) ? page.items : []))
    pages += 1
    cursor = page.nextCursor?.trim() ?? ''
    if (!cursor) return { items, complete: true, pages }
  }
  return { items, complete: false, pages, nextCursor: cursor }
}

export function authorizedSoftwareCatalogQuery(enabled = true) {
  return queryOptions({
    queryKey: ['network-access', 'endpoint-onboarding', 'software-catalog'] as const,
    queryFn: ({ signal }) => loadAuthorizedSoftwareCatalog(SOFTWARE_CATALOG_MAX_PAGES, signal),
    enabled,
  })
}
