const collator = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' })

const SEVERITY_RANK: Record<string, number> = {
  critical: 4,
  high: 3,
  medium: 2,
  low: 1,
}

export function compareText(a?: string | null, b?: string | null): number {
  const left = (a ?? '').trim()
  const right = (b ?? '').trim()
  if (!left && !right) return 0
  if (!left) return 1
  if (!right) return -1
  return collator.compare(left, right)
}

export function compareNumber(a?: number | null, b?: number | null): number {
  const leftValid = typeof a === 'number' && Number.isFinite(a)
  const rightValid = typeof b === 'number' && Number.isFinite(b)
  if (!leftValid && !rightValid) return 0
  if (!leftValid) return 1
  if (!rightValid) return -1
  return a - b
}

export function compareBoolean(a?: boolean | null, b?: boolean | null): number {
  const left = Boolean(a)
  const right = Boolean(b)
  if (left === right) return 0
  return left ? 1 : -1
}

export function compareDate(a?: string | null, b?: string | null): number {
  const left = (a ?? '').trim()
  const right = (b ?? '').trim()
  if (!left && !right) return 0
  if (!left) return 1
  if (!right) return -1
  const leftMs = Date.parse(left)
  const rightMs = Date.parse(right)
  if (Number.isFinite(leftMs) && Number.isFinite(rightMs)) {
    return leftMs - rightMs
  }
  return collator.compare(left, right)
}

export function compareMoney(
  aCents?: number | null,
  aRedacted?: boolean,
  bCents?: number | null,
  bRedacted?: boolean,
): number {
  const left = aRedacted ? null : aCents
  const right = bRedacted ? null : bCents
  return compareNumber(left, right)
}

export function compareSeverity(a?: string | null, b?: string | null): number {
  const leftRank = SEVERITY_RANK[String(a ?? '').toLowerCase()] ?? 0
  const rightRank = SEVERITY_RANK[String(b ?? '').toLowerCase()] ?? 0
  if (leftRank !== rightRank) return leftRank - rightRank
  return compareText(a, b)
}

export function formatMatchSummary(matched: number, total: number, unit = '项'): string {
  return matched === total ? `共 ${total} ${unit}` : `匹配 ${matched} / 共 ${total} ${unit}`
}
