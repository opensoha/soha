import { describe, expect, it } from 'vitest'
import { compileResourceSearch, matchesCompiledSearch } from './resource-search'

describe('compileResourceSearch & matchesCompiledSearch', () => {
  it('matches case-insensitive substrings when regexMode is off', () => {
    const compiled = compileResourceSearch('  Api-Server  ', false)
    expect(compiled.invalid).toBe(false)
    expect(compiled.regex).toBeNull()
    expect(matchesCompiledSearch(['my-api-server-1', 'default'], compiled)).toBe(true)
    expect(matchesCompiledSearch(['worker-node', 'kube-system'], compiled)).toBe(false)
  })

  it('matches case-insensitive regular expressions when regexMode is on', () => {
    const compiled = compileResourceSearch('^api-(1|2)$', true)
    expect(compiled.invalid).toBe(false)
    expect(compiled.regex).toBeInstanceOf(RegExp)
    expect(matchesCompiledSearch(['API-2'], compiled)).toBe(true)
    expect(matchesCompiledSearch(['api-3'], compiled)).toBe(false)
  })

  it('marks invalid regex patterns and keeps rows unfiltered mid-typing', () => {
    const compiled = compileResourceSearch('[unclosed', true)
    expect(compiled.invalid).toBe(true)
    expect(compiled.error).toBeTruthy()
    expect(matchesCompiledSearch(['anything'], compiled)).toBe(true)
  })

  it('rejects nested quantifiers and overly long patterns', () => {
    const nested = compileResourceSearch('(a+)+$', true)
    expect(nested.invalid).toBe(true)
    expect(matchesCompiledSearch(['aaaa'], nested)).toBe(true)

    const tooLong = compileResourceSearch('a'.repeat(201), true)
    expect(tooLong.invalid).toBe(true)
    expect(matchesCompiledSearch(['bbb'], tooLong)).toBe(true)
  })

  it('treats empty queries as matching everything', () => {
    const plainEmpty = compileResourceSearch('   ', false)
    const regexEmpty = compileResourceSearch('', true)
    expect(matchesCompiledSearch([], plainEmpty)).toBe(true)
    expect(matchesCompiledSearch(['pod-1'], regexEmpty)).toBe(true)
  })
})
