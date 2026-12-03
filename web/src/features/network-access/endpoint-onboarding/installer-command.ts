import type { SoftwareDownloadRelease } from './software-releases'

const RELEASE_VERSION = /^[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9]+(?:[.-][a-z0-9]+)*)?$/i
const SERVER_ORIGIN = /^https?:\/\/[a-z0-9.:[\]-]+$/i

export function windowsInstallerCommand(entry: SoftwareDownloadRelease, origin: string) {
  const { arch, fileName, platform, version } = entry.package
  if (entry.historical || platform !== 'windows' || !RELEASE_VERSION.test(version)) return null
  if (entry.format !== 'msi' && entry.format !== 'exe') return null
  if (!SERVER_ORIGIN.test(origin)) return null
  try {
    if (new URL(origin).origin !== origin) return null
  } catch {
    return null
  }
  const architecture = arch === 'x64' || arch === 'amd64' ? 'amd64' : arch
  if (architecture !== 'amd64' && architecture !== 'arm64') return null
  if (fileName !== `soha-app-v${version}-windows-${architecture}-installer.${entry.format}`) {
    return null
  }
  const path = `'.\\${fileName}'`
  return entry.format === 'msi'
    ? `msiexec.exe /i ${path} /qn /norestart 'SERVERURL=${origin}'`
    : `& ${path} '/S' '/SERVER=${origin}'`
}
