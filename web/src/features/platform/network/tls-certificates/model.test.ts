import { describe, expect, it } from 'vitest'
import type { TLSItem } from './api'
import { retryStage, retryTarget, type RetryAttempt } from './model'

const acceptedAt = '2026-12-01T11:00:00Z'
const submittedAt = Date.parse(acceptedAt)
const item: TLSItem = {
  namespace: 'certs',
  secretName: 'web',
  sources: [
    { kind: 'Gateway', namespace: 'other', name: 'denied', referenceGrant: 'denied' },
    { kind: 'Gateway', namespace: 'apps', name: 'web', referenceGrant: 'allowed' },
  ],
  secretReadable: true,
  manager: {
    name: 'certificate',
    namespace: 'certs',
    uid: 'manager',
    resourceVersion: '20',
    revision: 3,
    lastFailureTime: '2026-12-01T10:00:00Z',
  },
  certificate: {
    name: 'web',
    namespace: 'certs',
    status: 'available',
    fingerprint: 'original',
    notBefore: '2026-11-01T00:00:00Z',
    notAfter: '2027-11-01T00:00:00Z',
  },
  state: 'failed',
  canRetry: true,
}
const target = retryTarget('test', item)!
const attempt: RetryAttempt = { target, outcome: 'accepted', acceptedAt, submittedAt }
const observe = (observed: TLSItem) =>
  retryStage(attempt, { item: observed, observedAt: acceptedAt, incomplete: false }, submittedAt)

describe('TLS retry evidence', () => {
  it('uses an authorized source and only targets a retryable manager', () => {
    expect(target.source.name).toBe('web')
    expect(retryTarget('test', { ...item, canRetry: false })).toBeUndefined()
    expect(retryTarget('test', { ...item, secretReadable: false })).toBeUndefined()
    expect(retryTarget('test', { ...item, sources: item.sources.slice(0, 1) })).toBeUndefined()
  })

  it('uses fresh issuance and public Secret evidence as separate states', () => {
    expect(observe({ ...item, manager: { ...target.item.manager, resourceVersion: '21' } })).toBe(
      'accepted',
    )
    expect(
      observe({ ...item, state: 'issuing', manager: { ...target.item.manager, issuing: 'True' } }),
    ).toBe('issuing')
    expect(
      observe({ ...item, state: 'issued', manager: { ...target.item.manager, revision: 4 } }),
    ).toBe('issued')
    expect(
      observe({ ...item, certificate: { ...item.certificate!, fingerprint: 'replacement' } }),
    ).toBe('new_secret')
    expect(
      observe({
        ...item,
        secretReadable: false,
        certificate: { ...item.certificate!, fingerprint: 'replacement' },
      }),
    ).toBe('accepted')
  })

  it('requires a new failure timestamp and preserves uncertainty when evidence is missing', () => {
    expect(
      observe({
        ...item,
        manager: { ...target.item.manager, lastFailureTime: '2026-12-01T11:00:01Z' },
      }),
    ).toBe('failed')
    expect(retryStage(attempt, undefined, submittedAt + 120_000)).toBe('unknown')
    expect(retryStage({ ...attempt, outcome: 'unknown' }, undefined, submittedAt)).toBe('unknown')
  })

  it('requires the same Certificate UID before accepting a changed Secret as retry evidence', () => {
    const changedSecret = {
      ...item,
      certificate: { ...item.certificate!, fingerprint: 'replacement' },
    }
    expect(
      observe({
        ...changedSecret,
        manager: { ...target.item.manager, uid: 'replacement-manager' },
      }),
    ).toBe('unknown')
    expect(observe({ ...changedSecret, manager: undefined })).toBe('unknown')
    expect(observe({ ...changedSecret, managerStatus: 'unavailable' })).toBe('unknown')
    expect(observe(changedSecret)).toBe('new_secret')
  })

  it('can compare dates when the older observation lacks a fingerprint', () => {
    expect(
      observe({
        ...item,
        certificate: {
          ...item.certificate!,
          fingerprint: undefined,
          notAfter: '2027-12-01T00:00:00Z',
        },
      }),
    ).toBe('new_secret')
    expect(
      observe({
        ...item,
        certificate: { ...item.certificate!, notAfter: '2027-12-01T00:00:00Z' },
      }),
    ).toBe('accepted')
  })
})
