import { describe, expect, it } from 'vitest'
import { computeQueries } from './queries'

describe('compute polling boundaries', () => {
  it('stops automatic reads after failure and resumes after a successful manual read', () => {
    for (const options of [computeQueries.overview(), computeQueries.providerInstances()]) {
      const interval = options.refetchInterval
      expect(typeof interval).toBe('function')
      if (typeof interval !== 'function') throw new Error('Expected an interval callback')
      expect(interval({ state: { status: 'error' } } as never)).toBe(false)
      expect(interval({ state: { status: 'success' } } as never)).toBeGreaterThan(0)
    }
  })
})
