import { useDeferredValue, useMemo, useState } from 'react'

export type SearchableField = string | number | boolean | null | undefined

const MAX_REGEX_LENGTH = 200
const MAX_QUANTIFIER_BOUND = 100
const NESTED_QUANTIFIER_RE =
  /\((?:[^()\\]|\\.)*(?:[+*]|\{\d+,?\d*\})(?:[^()\\]|\\.)*\)(?:[+*]|\{\d+)/
const OVERLAPPING_ALT_QUANTIFIER_RE =
  /\((?:[^()|]*\|)+[^()]*\)(?:[+*]|\{\d+,?\d*\})/
const BACKREFERENCE_RE = /\\[1-9]/
const LARGE_QUANTIFIER_RE = /\{(\d+)(?:,(\d*))?\}/g

function isUnsafeRegex(query: string): string | null {
  if (BACKREFERENCE_RE.test(query)) {
    return 'Backreferences are not supported'
  }
  if (NESTED_QUANTIFIER_RE.test(query) || OVERLAPPING_ALT_QUANTIFIER_RE.test(query)) {
    return 'Nested or repeated group quantifiers are not supported'
  }
  LARGE_QUANTIFIER_RE.lastIndex = 0
  let match: RegExpExecArray | null
  while ((match = LARGE_QUANTIFIER_RE.exec(query)) !== null) {
    const min = Number(match[1])
    const max = match[2] ? Number(match[2]) : min
    if (min > MAX_QUANTIFIER_BOUND || max > MAX_QUANTIFIER_BOUND) {
      return `Quantifier bounds must not exceed ${MAX_QUANTIFIER_BOUND}`
    }
  }
  return null
}

export interface CompiledResourceSearch {
  query: string
  regexMode: boolean
  regex: RegExp | null
  invalid: boolean
  error: string | null
}

export function compileResourceSearch(raw: string, regexMode: boolean): CompiledResourceSearch {
  const query = raw.trim()
  if (!query) {
    return { query: '', regexMode, regex: null, invalid: false, error: null }
  }
  if (!regexMode) {
    return {
      query: query.toLowerCase(),
      regexMode: false,
      regex: null,
      invalid: false,
      error: null,
    }
  }
  if (query.length > MAX_REGEX_LENGTH) {
    return {
      query,
      regexMode: true,
      regex: null,
      invalid: true,
      error: `Pattern exceeds ${MAX_REGEX_LENGTH} characters`,
    }
  }
  const unsafeReason = isUnsafeRegex(query)
  if (unsafeReason) {
    return {
      query,
      regexMode: true,
      regex: null,
      invalid: true,
      error: unsafeReason,
    }
  }
  try {
    return {
      query,
      regexMode: true,
      regex: new RegExp(query, 'i'),
      invalid: false,
      error: null,
    }
  } catch (err) {
    return {
      query,
      regexMode: true,
      regex: null,
      invalid: true,
      error: err instanceof Error ? err.message : 'Invalid regular expression',
    }
  }
}

export function matchesCompiledSearch(
  values: SearchableField[],
  compiled: CompiledResourceSearch,
): boolean {
  if (!compiled.query || compiled.invalid) return true
  if (compiled.regex) {
    return values.some((value) => compiled.regex!.test(String(value ?? '')))
  }
  return values.some((value) =>
    String(value ?? '')
      .toLowerCase()
      .includes(compiled.query),
  )
}

export function useResourceSearch(initialKeyword = '') {
  const [keyword, setKeyword] = useState(initialKeyword)
  const [regexMode, setRegexMode] = useState(false)
  const deferredKeyword = useDeferredValue(keyword)
  const compiled = useMemo(
    () => compileResourceSearch(deferredKeyword, regexMode),
    [deferredKeyword, regexMode],
  )
  const filterKey = useMemo(
    () => JSON.stringify([compiled.query, compiled.regexMode]),
    [compiled.query, compiled.regexMode],
  )
  return {
    keyword,
    setKeyword,
    regexMode,
    setRegexMode,
    compiled,
    filterKey,
  }
}
