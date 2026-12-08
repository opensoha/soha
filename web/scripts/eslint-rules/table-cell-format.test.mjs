import { describe, expect, it } from 'vitest'
import { Linter } from 'eslint'
import tseslint from 'typescript-eslint'
import { tableCellFormatRule } from './table-cell-format.mjs'

function lintTsx(code) {
  const linter = new Linter({ configType: 'flat' })
  return linter.verify(
    code,
    [
      {
        files: ['**/*.tsx'],
        languageOptions: {
          ecmaVersion: 'latest',
          sourceType: 'module',
          parser: tseslint.parser,
          parserOptions: { ecmaFeatures: { jsx: true } },
        },
        plugins: {
          'soha-ui': { rules: { 'table-cell-format': tableCellFormatRule } },
        },
        rules: { 'soha-ui/table-cell-format': 'error' },
      },
    ],
    'src/features/platform/example.tsx',
  )
}

function fixTsx(code) {
  const linter = new Linter({ configType: 'flat' })
  const result = linter.verifyAndFix(
    code,
    [
      {
        files: ['**/*.tsx'],
        languageOptions: {
          ecmaVersion: 'latest',
          sourceType: 'module',
          parser: tseslint.parser,
          parserOptions: { ecmaFeatures: { jsx: true } },
        },
        plugins: {
          'soha-ui': { rules: { 'table-cell-format': tableCellFormatRule } },
        },
        rules: { 'soha-ui/table-cell-format': 'error' },
      },
    ],
    'src/features/platform/example.tsx',
  )
  expect(result.output).toBeDefined()
  return result.output
}

describe('soha-ui/table-cell-format boundaries', () => {
  it('inserts ellipsis after JSX generic type arguments', () => {
    const output = fixTsx(`
      const columns = [{
        title: 'Name',
        render: (_, record) => (
          <Space orientation="vertical">
            <Text<T> type="secondary">{record.name}</Text>
          </Space>
        ),
      }]
    `)

    expect(output).toContain('<Text<T> ellipsis={{ tooltip: true }} type="secondary">')
    expect(() => tseslint.parser.parseForESLint(output, {
      ecmaVersion: 'latest',
      sourceType: 'module',
      ecmaFeatures: { jsx: true },
    })).not.toThrow()
  })

  it.each([
    [
      'named function expression',
      `render: function renderCell(_, record) {
        return <Space orientation="vertical"><Text>{record.name}</Text></Space>
      }`,
    ],
    [
      'object method shorthand',
      `render(_, record) {
        return <Space orientation="vertical"><Text>{record.name}</Text></Space>
      }`,
    ],
  ])('checks a table renderer declared as a %s', (_, renderer) => {
    const messages = lintTsx(`
      const columns = [{ title: 'Name', ${renderer} }]
    `)

    expect(messages).toHaveLength(1)
    expect(messages[0].message).toMatch(/must set ellipsis/)
  })

  it('ignores objects with a render property outside table column context', () => {
    const messages = lintTsx(`
      const component = {
        render: () => (
          <Space orientation="vertical"><Text>{value}</Text></Space>
        ),
      }
    `)

    expect(messages).toEqual([])
  })

  it('still checks a render property when the object has a column marker key', () => {
    const messages = lintTsx(`
      const column = {
        key: 'name',
        render: () => (
          <Space orientation="vertical"><Text>{value}</Text></Space>
        ),
      }
    `)

    expect(messages).toHaveLength(1)
  })
})
