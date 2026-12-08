import { describe, expect, it } from 'vitest'
import { Linter } from 'eslint'
import tseslint from 'typescript-eslint'
import { noCardWrappedStandaloneTableRule } from './layout-safety.mjs'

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
          'soha-ui': { rules: { 'no-card-wrapped-standalone-table': noCardWrappedStandaloneTableRule } },
        },
        rules: { 'soha-ui/no-card-wrapped-standalone-table': 'error' },
      },
    ],
    'src/features/platform/example-page.tsx',
  )
}

describe('soha-ui/no-card-wrapped-standalone-table static attribute boundaries', () => {
  it.each([
    ['a JSX string expression', '{"header"}'],
    ['a no-substitution template expression', '{`header`}'],
  ])('checks columnSettingPlacement supplied as %s', (_, placement) => {
    const messages = lintTsx(`
      export const Page = () => <Card><AdminTable columnSettingPlacement=${placement} /></Card>
    `)

    expect(messages).toHaveLength(1)
    expect(messages[0].message).toMatch(/Do not wrap a standalone full-toolbar AdminTable/)
  })

  it('accepts a header table outside a Card', () => {
    const messages = lintTsx(
      'export const Page = () => <AdminTable columnSettingPlacement={`header`} />',
    )

    expect(messages).toEqual([])
  })
})
