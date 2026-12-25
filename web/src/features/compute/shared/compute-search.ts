function collectSearchText(value: unknown, out: string[]) {
  if (value === null || value === undefined || typeof value === 'boolean') return
  if (typeof value === 'string' || typeof value === 'number') {
    const text = String(value).trim()
    if (text) out.push(text.toLowerCase())
    return
  }
  if (Array.isArray(value)) {
    for (const item of value) collectSearchText(item, out)
    return
  }
  if (typeof value === 'object') {
    for (const [key, nested] of Object.entries(value as Record<string, unknown>)) {
      if (key.trim()) out.push(key.trim().toLowerCase())
      collectSearchText(nested, out)
    }
  }
}

/** Case-insensitive multi-token AND fuzzy matcher across any visible field, array, or object. */
export function matchesComputeSearch(
  query: string | undefined,
  values: ReadonlyArray<unknown>,
): boolean {
  const tokens = (query ?? '').trim().toLowerCase().split(/\s+/).filter(Boolean)
  if (tokens.length === 0) return true
  const parts: string[] = []
  for (const value of values) collectSearchText(value, parts)
  const haystack = parts.join(' ')
  return tokens.every((token) => haystack.includes(token))
}
