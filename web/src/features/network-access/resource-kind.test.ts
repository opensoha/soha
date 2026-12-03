import { describe, expect, it } from 'vitest'
import { NETWORK_RESOURCE_KINDS, resourceKindLabel, validateResourceTarget } from './resource-kind'

describe('network resource kinds', () => {
  it('exposes the four split-tunnel kinds in order', () => {
    expect(NETWORK_RESOURCE_KINDS).toEqual(['ip', 'cidr', 'fqdn', 'wildcard_domain'])
  })

  it('labels every kind in both locales', () => {
    expect(NETWORK_RESOURCE_KINDS.map((kind) => resourceKindLabel(kind, 'zh_CN'))).toEqual([
      '单 IP',
      'IP 网段',
      '精确域名',
      '泛域名',
    ])
    expect(NETWORK_RESOURCE_KINDS.map((kind) => resourceKindLabel(kind, 'en_US'))).toEqual([
      'Single IP',
      'CIDR subnet',
      'Exact FQDN',
      'Wildcard domain',
    ])
  })

  describe('wildcard_domain target validation', () => {
    it.each(['*.corp.internal', '*.example.corp', '*.dev.corp.internal'])(
      'accepts label-level prefix %s',
      (target) => {
        expect(validateResourceTarget('wildcard_domain', target)).toBeNull()
      },
    )

    it('rejects bare * with a dedicated error', () => {
      expect(validateResourceTarget('wildcard_domain', '*')).toBe('bare-wildcard')
    })

    it.each([
      '**',
      '**.corp.internal',
      '*corp.internal',
      'foo.*.corp.internal',
      '*.',
      '*.corp/internal',
      '*.corp internal',
    ])('rejects malformed wildcard %s', (target) => {
      expect(validateResourceTarget('wildcard_domain', target)).toBe('invalid-wildcard')
    })
  })

  it('validates ip, cidr and fqdn targets', () => {
    expect(validateResourceTarget('ip', '203.0.113.10')).toBeNull()
    expect(validateResourceTarget('ip', '2001:db8::1')).toBeNull()
    expect(validateResourceTarget('ip', '999.1.1.1')).toBe('invalid-ip')
    expect(validateResourceTarget('cidr', '10.0.0.0/24')).toBeNull()
    expect(validateResourceTarget('cidr', '10.0.0.0/33')).toBe('invalid-cidr')
    expect(validateResourceTarget('fqdn', 'git.corp.internal')).toBeNull()
    expect(validateResourceTarget('fqdn', 'not a domain')).toBe('invalid-fqdn')
  })
})
