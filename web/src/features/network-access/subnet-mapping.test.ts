import { describe, expect, it } from 'vitest'
import {
  checkSubnetMapping,
  cidrsOverlap,
  findVirtualCidrConflict,
  isFakeIpCidr,
  parseCidr,
} from './subnet-mapping'

describe('subnet mapping helpers', () => {
  it('parses IPv4 and IPv6 CIDRs', () => {
    expect(parseCidr('192.168.1.0/24')).toMatchObject({ family: 4, prefix: 24 })
    expect(parseCidr('2001:db8::/32')).toMatchObject({ family: 6, prefix: 32 })
    expect(parseCidr('192.168.1.0/33')).toBeNull()
    expect(parseCidr('2001:db8::/129')).toBeNull()
    expect(parseCidr('192.168.1.1')).toBeNull()
  })

  it('requires equal prefix length and address family', () => {
    expect(checkSubnetMapping('192.168.1.0/24', '100.96.1.0/25')).toEqual({
      error: 'prefix-mismatch',
      fakeIpCollision: false,
    })
    expect(checkSubnetMapping('192.168.1.0/24', '2001:db8::/24')).toEqual({
      error: 'family-mismatch',
      fakeIpCollision: false,
    })
    expect(checkSubnetMapping('192.168.1.0/24', '100.96.1.0/24')).toEqual({
      fakeIpCollision: false,
    })
  })

  it('detects overlapping virtual CIDRs', () => {
    const left = parseCidr('100.96.1.0/24')!
    const right = parseCidr('100.96.1.128/25')!
    expect(cidrsOverlap(left, right)).toBe(true)
    expect(
      findVirtualCidrConflict(
        [{ virtualCidr: '100.96.1.0/24' }, { virtualCidr: '100.96.2.0/24' }],
        0,
      ),
    ).toBeNull()
    expect(
      findVirtualCidrConflict(
        [{ virtualCidr: '100.96.1.0/24' }, { virtualCidr: '100.96.1.128/25' }],
        0,
      ),
    ).toBe(1)
  })

  it('flags the 198.18.0.0/15 Fake-IP range', () => {
    expect(isFakeIpCidr('198.18.0.0/15')).toBe(true)
    expect(isFakeIpCidr('198.19.10.0/24')).toBe(true)
    expect(isFakeIpCidr('198.20.0.0/15')).toBe(false)
    expect(isFakeIpCidr('100.96.1.0/24')).toBe(false)
  })
})
