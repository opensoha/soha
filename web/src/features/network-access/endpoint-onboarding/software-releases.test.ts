import { describe, expect, it, vi } from 'vitest'
import type { SoftwarePackage } from '@/features/identity/software/types'
import { windowsInstallerCommand } from './installer-command'
import {
  buildSoftwareDownloads,
  loadAuthorizedSoftwareCatalog,
  SOFTWARE_CATALOG_PAGE_LIMIT,
} from './software-releases'

const apiMocks = vi.hoisted(() => ({ getEnvelope: vi.fn() }))
vi.mock('@/services/api-client', () => ({ api: apiMocks }))

let nextPackage = 0

function softwarePackage(overrides: Partial<SoftwarePackage> = {}): SoftwarePackage {
  nextPackage += 1
  return {
    id: `pkg-${nextPackage}`,
    softwareId: 'soha-app-windows-exe',
    name: 'Soha App',
    publisher: 'OpenSoha',
    version: '1.0.0',
    platform: 'windows',
    arch: 'x64',
    fileName: 'soha-app-x64.exe',
    sizeBytes: 1024,
    sha256: 'a'.repeat(64),
    downloadPath: `/api/v1/software/packages/pkg-${nextPackage}/download`,
    createdAt: '2026-11-26T00:00:00Z',
    updatedAt: '2026-11-26T00:00:00Z',
    ...overrides,
  }
}

describe('software download catalog model', () => {
  it('generates commands for canonical full packages and a plain server origin', () => {
    const exe = softwarePackage({ fileName: 'soha-app-v1.0.0-windows-amd64-installer.exe' })
    const msi = softwarePackage({
      softwareId: 'soha-app-windows-msi',
      arch: 'arm64',
      fileName: 'soha-app-v1.0.0-windows-arm64-installer.msi',
    })
    const [exeEntry, msiEntry] = buildSoftwareDownloads([exe, msi]).entries
    if (exeEntry?.kind !== 'release' || msiEntry?.kind !== 'release') {
      throw new Error('Expected two Windows releases')
    }
    expect(windowsInstallerCommand(exeEntry, 'https://soha.example.com')).toBe(
      "& '.\\soha-app-v1.0.0-windows-amd64-installer.exe' '/S' '/SERVER=https://soha.example.com'",
    )
    expect(windowsInstallerCommand(msiEntry, 'https://[::1]:8443')).toBe(
      "msiexec.exe /i '.\\soha-app-v1.0.0-windows-arm64-installer.msi' /qn /norestart 'SERVERURL=https://[::1]:8443'",
    )
    for (const origin of ['https://soha.example.com/path', 'https://user@soha.example.com', "https://host';bad", 'null']) {
      expect(windowsInstallerCommand(exeEntry, origin)).toBeNull()
    }
    const unsafe = { ...exeEntry, package: { ...exe, fileName: "installer';bad.exe" } }
    expect(windowsInstallerCommand(unsafe, 'https://soha.example.com')).toBeNull()
    expect(windowsInstallerCommand({ ...exeEntry, historical: true }, 'https://soha.example.com')).toBeNull()
  })

  it('keeps current EXE and MSI releases separate by architecture and version', () => {
    const model = buildSoftwareDownloads([
      softwarePackage({
        id: 'exe-x64',
        arch: 'x64',
        fileName: 'soha-app-x64.exe',
        sha256: '1'.repeat(64),
      }),
      softwarePackage({
        id: 'msi-x64',
        softwareId: 'soha-app-windows-msi',
        arch: 'x64',
        fileName: 'soha-app-x64.msi',
        sha256: '2'.repeat(64),
      }),
      softwarePackage({
        id: 'exe-arm64',
        arch: 'arm64',
        version: '1.1.0',
        fileName: 'soha-app-arm64.exe',
        sha256: '3'.repeat(64),
      }),
    ])

    expect(model.conflicts).toEqual([])
    expect(model.entries).toHaveLength(3)
    expect(
      model.entries.map((entry) =>
        entry.kind === 'release'
          ? `${entry.format}/${entry.package.arch}/${entry.package.version}`
          : entry.kind,
      ),
    ).toEqual(['exe/x64/1.0.0', 'msi/x64/1.0.0', 'exe/arm64/1.1.0'])
  })

  it('reports a named conflict for one format without hiding another format', () => {
    const model = buildSoftwareDownloads([
      softwarePackage({
        id: 'exe-a',
        name: 'Soha App EXE',
        fileName: 'soha-app-x64.exe',
        sha256: '1'.repeat(64),
      }),
      softwarePackage({
        id: 'exe-b',
        name: 'Soha App EXE duplicate',
        fileName: 'soha-app-x64-new.exe',
        sha256: '2'.repeat(64),
      }),
      softwarePackage({
        id: 'msi-a',
        softwareId: 'soha-app-windows-msi',
        fileName: 'soha-app-x64.msi',
        sha256: '3'.repeat(64),
      }),
    ])

    expect(model.conflicts).toHaveLength(1)
    expect(model.conflicts[0]).toMatchObject({
      label: 'soha-app-windows-exe 1.0.0 · windows/x64 · exe',
      softwareId: 'soha-app-windows-exe',
      version: '1.0.0',
      platform: 'windows',
      arch: 'x64',
      format: 'exe',
      packageIds: ['exe-a', 'exe-b'],
      sha256: ['1'.repeat(64), '2'.repeat(64)],
    })
    expect(model.entries.map((entry) => entry.kind)).toEqual(['conflict', 'release'])
    const release = model.entries[1]
    expect(release?.kind === 'release' ? release.format : null).toBe('msi')
  })

  it('deduplicates equivalent packages deterministically by catalog order', () => {
    const model = buildSoftwareDownloads([
      softwarePackage({
        id: 'first',
        fileName: 'soha-app-x64.exe',
        sha256: 'A'.repeat(64),
      }),
      softwarePackage({
        id: 'second',
        fileName: 'soha-app-x64-copy.exe',
        sha256: 'a'.repeat(64),
      }),
    ])

    expect(model.conflicts).toEqual([])
    expect(model.entries).toHaveLength(1)
    expect(model.entries[0]?.kind === 'release' ? model.entries[0].package.id : null).toBe('first')
  })

  it('uses historical EXE only when no current EXE exists for that architecture and version', () => {
    const historical = softwarePackage({
      id: 'historical',
      softwareId: 'soha-app',
      fileName: 'soha-app-x64-installer.exe',
      sha256: '4'.repeat(64),
    })
    const current = softwarePackage({
      id: 'current',
      fileName: 'soha-app-x64.exe',
      sha256: '5'.repeat(64),
    })

    const withoutCurrent = buildSoftwareDownloads([historical])
    expect(withoutCurrent.entries).toHaveLength(1)
    expect(withoutCurrent.entries[0]).toMatchObject({ kind: 'release', historical: true })

    const withCurrent = buildSoftwareDownloads([historical, current])
    expect(withCurrent.entries).toHaveLength(1)
    expect(
      withCurrent.entries[0]?.kind === 'release' ? withCurrent.entries[0].package.id : null,
    ).toBe('current')

    const otherVersion = buildSoftwareDownloads([
      historical,
      softwarePackage({
        id: 'current-new',
        version: '1.1.0',
        fileName: 'soha-app-x64-1.1.exe',
        sha256: '6'.repeat(64),
      }),
    ])
    expect(
      otherVersion.entries.map((entry) =>
        entry.kind === 'release' ? entry.package.id : entry.kind,
      ),
    ).toEqual(['historical', 'current-new'])
  })

  it('does not fall back to historical when the registered EXE conflicts', () => {
    const model = buildSoftwareDownloads([
      softwarePackage({
        id: 'exe-a',
        fileName: 'soha-app-x64.exe',
        sha256: '7'.repeat(64),
      }),
      softwarePackage({
        id: 'exe-b',
        fileName: 'soha-app-x64-new.exe',
        sha256: '8'.repeat(64),
      }),
      softwarePackage({
        id: 'historical',
        softwareId: 'soha-app',
        fileName: 'soha-app-x64-installer.exe',
        sha256: '9'.repeat(64),
      }),
    ])

    expect(model.conflicts).toHaveLength(1)
    expect(model.entries).toHaveLength(1)
    expect(model.entries[0]?.kind).toBe('conflict')
  })

  it('preserves allowed non-Windows historical downloads and exact formats', () => {
    const model = buildSoftwareDownloads([
      softwarePackage({
        id: 'dmg',
        softwareId: 'soha-app',
        platform: 'darwin',
        arch: 'arm64',
        fileName: 'soha-app-arm64.dmg',
      }),
      softwarePackage({
        id: 'deb',
        softwareId: 'soha-app',
        platform: 'linux',
        arch: 'amd64',
        fileName: 'soha-app-amd64.deb',
        sha256: 'b'.repeat(64),
      }),
      softwarePackage({
        id: 'rpm',
        softwareId: 'soha-app',
        platform: 'linux',
        arch: 'amd64',
        fileName: 'soha-app-amd64.rpm',
        sha256: 'c'.repeat(64),
      }),
      softwarePackage({
        id: 'wrong-format',
        softwareId: 'soha-app-windows-exe',
        fileName: 'soha-app-x64.msi',
      }),
    ])

    expect(model.conflicts).toEqual([])
    expect(
      model.entries.map((entry) => (entry.kind === 'release' ? entry.format : entry.kind)),
    ).toEqual(['dmg', 'deb', 'rpm'])
  })

  it('rejects malformed SHA-256 values', () => {
    const model = buildSoftwareDownloads([
      softwarePackage({ id: 'invalid', sha256: 'not-a-checksum' }),
      softwarePackage({
        id: 'historical-invalid',
        softwareId: 'soha-app',
        version: '2.0.0',
        fileName: 'soha-app-x64-installer.exe',
        sha256: 'a'.repeat(63),
      }),
    ])

    expect(model.entries).toEqual([])
  })
})

describe('authorized software catalog loader', () => {
  it('follows cursor pages and reports an incomplete bounded result', async () => {
    apiMocks.getEnvelope
      .mockResolvedValueOnce({ items: [softwarePackage({ id: 'page-1' })], nextCursor: 'next-1' })
      .mockResolvedValueOnce({ items: [softwarePackage({ id: 'page-2' })], nextCursor: 'next-2' })

    const catalog = await loadAuthorizedSoftwareCatalog(2)

    expect(catalog).toMatchObject({
      complete: false,
      pages: 2,
      nextCursor: 'next-2',
    })
    expect(catalog.items.map((item) => item.id)).toEqual(['page-1', 'page-2'])
    expect(apiMocks.getEnvelope).toHaveBeenNthCalledWith(
      1,
      `/software/packages?limit=${SOFTWARE_CATALOG_PAGE_LIMIT}`,
    )
    expect(apiMocks.getEnvelope).toHaveBeenNthCalledWith(
      2,
      `/software/packages?limit=${SOFTWARE_CATALOG_PAGE_LIMIT}&cursor=next-1`,
    )
  })

  it('marks the catalog complete when the last page has no cursor', async () => {
    apiMocks.getEnvelope.mockResolvedValueOnce({
      items: [softwarePackage({ id: 'only' })],
      nextCursor: ' ',
    })

    await expect(loadAuthorizedSoftwareCatalog()).resolves.toMatchObject({
      complete: true,
      pages: 1,
      items: [{ id: 'only' }],
    })
  })
})
