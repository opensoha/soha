import { describe, expect, it } from 'vitest'
import { compileResourceSearch, matchesCompiledSearch } from './resource-search'

describe('compileResourceSearch ReDoS hardening', () => {
  it('allows safe regular expressions', () => {
    for (const pattern of ['^mac.*pro$', 'err|warn', 'node-\\d{1,4}', 'SOHA-IT-00\\d+']) {
      const compiled = compileResourceSearch(pattern, true)
      expect(compiled.invalid).toBe(false)
      expect(compiled.regex).toBeInstanceOf(RegExp)
    }
    expect(matchesCompiledSearch(['MacBook Pro 14'], compileResourceSearch('^mac.*pro', true))).toBe(true)
  })

  it('rejects nested quantifiers, repeated alternations, large bounds and backreferences', () => {
    for (const pattern of ['(a+)+', '([a-z]+)*', '(a|a)+', '(a|aa)+$', '(.*a){2,}', 'a{101}', 'a{1,200}', '(a)\\1']) {
      const compiled = compileResourceSearch(pattern, true)
      expect(compiled.invalid).toBe(true)
      expect(compiled.regex).toBeNull()
      expect(compiled.error).toBeTruthy()
    }
  })

  it('rejects overly long regex patterns', () => {
    const compiled = compileResourceSearch('a'.repeat(201), true)
    expect(compiled.invalid).toBe(true)
    expect(compiled.error).toContain('200')
  })
})
