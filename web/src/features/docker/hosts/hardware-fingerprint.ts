import type { DockerHost, DockerHostHardwareFingerprint } from '../docker-types'

function readNonEmptyString(value: unknown): string | undefined {
  if (typeof value !== 'string') return undefined
  const trimmed = value.trim()
  return trimmed ? trimmed : undefined
}

/** Safely parse read-only hardware fingerprint observations from `host.config.hardwareFingerprint`. */
export function extractHostHardwareFingerprint(
  host?: Pick<DockerHost, 'config'> | null,
): DockerHostHardwareFingerprint | null {
  const raw = host?.config?.hardwareFingerprint
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    return null
  }
  const record = raw as Record<string, unknown>
  const productSerial = readNonEmptyString(record.productSerial)
  const productUuid = readNonEmptyString(record.productUuid)
  const productName = readNonEmptyString(record.productName)
  const sysVendor = readNonEmptyString(record.sysVendor)
  const observedAt = readNonEmptyString(record.observedAt)
  const macAddresses = Array.isArray(record.macAddresses)
    ? record.macAddresses
        .map((item) => readNonEmptyString(item))
        .filter((item): item is string => Boolean(item))
    : undefined

  if (
    !productSerial &&
    !productUuid &&
    !productName &&
    !sysVendor &&
    (!macAddresses || macAddresses.length === 0)
  ) {
    return null
  }

  return {
    ...(productSerial ? { productSerial } : {}),
    ...(productUuid ? { productUuid } : {}),
    ...(productName ? { productName } : {}),
    ...(sysVendor ? { sysVendor } : {}),
    ...(macAddresses && macAddresses.length > 0 ? { macAddresses } : {}),
    ...(observedAt ? { observedAt } : {}),
  }
}
