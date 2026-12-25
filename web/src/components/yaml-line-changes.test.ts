import { expect, it } from 'vitest'
import { revertYamlChange, yamlLineChanges } from './yaml-line-changes'

it.each([
  ['a\nb', 'new\na\nb', 0, 0, 1, 1],
  ['a\nb', 'a\nnew\nb', 1, 0, 2, 2],
  ['a\nb', 'a\nb\nnew', 2, 0, 3, 3],
  ['a\nb', 'b', 1, 1, 0, 0],
  ['a\nb\nc', 'a\nc', 2, 2, 1, 0],
  ['a\nb', 'a', 2, 2, 1, 0],
  ['a\nb\n', 'a\nb', 3, 3, 2, 0],
  ['a\r\nb', 'a\r\nc', 2, 2, 2, 2],
  ['a\nb', 'x', 1, 2, 1, 1],
] as const)('restores exactly one change from %j to %j', (original, draft, os, oe, ms, me) => {
  const [change] = yamlLineChanges(original, draft, [
    {
      charChanges: undefined,
      originalStartLineNumber: os,
      originalEndLineNumber: oe,
      modifiedStartLineNumber: ms,
      modifiedEndLineNumber: me,
    },
  ])
  const eol = draft.includes('\r') ? '\r\n' : '\n'
  const lines = draft.split(eol)
  const { range, text } = revertYamlChange(
    {
      getLineCount: () => lines.length,
      getLineMaxColumn: (n) => lines[n - 1].length + 1,
      getEOL: () => eol,
    },
    change,
  )
  const offset = (line: number, column: number) =>
    lines.slice(0, line - 1).reduce((sum, s) => sum + s.length + eol.length, 0) + column - 1
  expect(
    draft.slice(0, offset(range.startLineNumber, range.startColumn)) +
      text +
      draft.slice(offset(range.endLineNumber, range.endColumn)),
  ).toBe(original)
})
it('rejects outdated hunks that omit changes elsewhere', () => {
  expect(
    yamlLineChanges('a\nb', 'x\ny', [
      {
        charChanges: undefined,
        originalStartLineNumber: 1,
        originalEndLineNumber: 1,
        modifiedStartLineNumber: 1,
        modifiedEndLineNumber: 1,
      },
    ]),
  ).toEqual([])
})
