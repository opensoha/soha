import type { TLSItem, TLSRetryReceipt, TLSSource } from './api'

export type RetryTarget = {
  clusterId: string
  item: TLSItem & { manager: NonNullable<TLSItem['manager']> }
  source: TLSSource
}

export type RetryAttempt = {
  target: RetryTarget
  outcome: TLSRetryReceipt['outcome']
  acceptedAt: string
  submittedAt: number
}

export type TLSObservation = {
  item?: TLSItem
  observedAt?: string
  incomplete: boolean
}

export const observationDuration = 120_000

export const tlsItemKey = (item: TLSItem) => JSON.stringify([item.namespace, item.secretName])

export function retryTarget(clusterId: string, item: TLSItem): RetryTarget | undefined {
  const source = item.sources.find(({ referenceGrant }) =>
    ['same_namespace', 'allowed'].includes(referenceGrant),
  )
  if (!item.canRetry || !item.secretReadable || !item.manager || !source) return undefined
  return { clusterId, item: { ...item, manager: item.manager }, source }
}

export function retryStage(attempt: RetryAttempt, observation?: TLSObservation, now = Date.now()) {
  const previous = attempt.target.item
  const observed = observation?.item
  const manager =
    !observed?.managerStatus || observed.managerStatus === 'managed' ? observed?.manager : undefined
  if (observation && manager?.uid !== previous.manager.uid) return 'unknown'

  const previousCertificate = previous.certificate
  const certificate = observed?.secretReadable ? observed.certificate : undefined
  if (certificate?.status === 'available' && previousCertificate) {
    if (previousCertificate.status !== 'available') return 'new_secret'
    const replaced =
      certificate.fingerprint && previousCertificate.fingerprint
        ? certificate.fingerprint !== previousCertificate.fingerprint
        : Date.parse(certificate.notBefore ?? '') >
            Date.parse(previousCertificate.notBefore ?? '') ||
          Date.parse(certificate.notAfter ?? '') > Date.parse(previousCertificate.notAfter ?? '')
    if (replaced) return 'new_secret'
  }
  if (manager) {
    const newerIssuance =
      (manager.lastIssuedAt &&
        Date.parse(manager.lastIssuedAt) >
          (Date.parse(previous.manager.lastIssuedAt ?? '') || Date.parse(attempt.acceptedAt))) ||
      (manager.revision !== undefined &&
        previous.manager.revision !== undefined &&
        manager.revision > previous.manager.revision)
    if (newerIssuance && observed?.state !== 'failed') return 'issued'
    if (
      observed?.state === 'failed' &&
      Date.parse(manager.lastFailureTime ?? '') > Date.parse(attempt.acceptedAt) &&
      Date.parse(manager.lastFailureTime ?? '') >
        (Date.parse(previous.manager.lastFailureTime ?? '') || 0)
    )
      return 'failed'
  }
  if (now >= attempt.submittedAt + observationDuration) return 'unknown'
  if (manager?.issuing === 'True') return 'issuing'
  if (attempt.outcome === 'already_issuing') return 'issuing'
  return attempt.outcome
}
