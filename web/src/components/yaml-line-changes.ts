import type { editor } from 'monaco-editor'

export interface YamlLineChange {
  start: number
  end: number
  before: string[]
  after: string[]
  originalLine: number
}

// Monaco uses the previous line and an end of zero for the empty side of an insertion/deletion.
export function yamlLineChanges(original: string, draft: string, hunks: editor.ILineChange[]) {
  const left = original.split(/\r?\n/)
  const right = draft.split(/\r?\n/)
  const changes: YamlLineChange[] = []
  let l = 0
  let r = 0
  const matches = (nextLeft: number, nextRight: number) => {
    if (nextLeft - l !== nextRight - r || nextLeft < l) return false
    while (l < nextLeft) if (left[l++] !== right[r++]) return false
    return true
  }
  for (const hunk of hunks) {
    const old = hunk.originalStartLineNumber - (hunk.originalEndLineNumber ? 1 : 0)
    const start = hunk.modifiedStartLineNumber - (hunk.modifiedEndLineNumber ? 1 : 0)
    const end = hunk.modifiedEndLineNumber || start
    const oldEnd = hunk.originalEndLineNumber || old
    // An asynchronous diff can finish after more typing. Never confirm an incomplete patch.
    if (!matches(old, start) || end > right.length || oldEnd > left.length) return []
    changes.push({
      start,
      end,
      before: left.slice(old, oldEnd),
      after: right.slice(start, end),
      originalLine: old + 1,
    })
    l = oldEnd
    r = end
  }
  return matches(left.length, right.length) ? changes : []
}

export function revertYamlChange(
  model: Pick<editor.ITextModel, 'getLineCount' | 'getLineMaxColumn' | 'getEOL'>,
  change: YamlLineChange,
) {
  const { start, end, before } = change
  const eol = model.getEOL()
  const atEnd = end === model.getLineCount()
  // At EOF the separator belongs to the preceding line, including for a missing final newline.
  const fromPrevious = atEnd && start > 0
  const startLineNumber = fromPrevious ? start : start + 1
  const endLineNumber = atEnd ? end : end + 1
  const text = before.join(eol)
  return {
    range: {
      startLineNumber,
      startColumn: fromPrevious ? model.getLineMaxColumn(startLineNumber) : 1,
      endLineNumber,
      endColumn: atEnd ? model.getLineMaxColumn(endLineNumber) : 1,
    },
    text: !before.length ? '' : fromPrevious ? eol + text : atEnd ? text : text + eol,
  }
}
