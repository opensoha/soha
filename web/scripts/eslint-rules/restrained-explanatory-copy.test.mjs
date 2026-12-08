import { describe, expect, it } from 'vitest'
import { Linter } from 'eslint'
import tseslint from 'typescript-eslint'
import { restrainedExplanatoryCopyRule } from './restrained-explanatory-copy.mjs'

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
          'soha-ui': { rules: { 'restrained-explanatory-copy': restrainedExplanatoryCopyRule } },
        },
        rules: { 'soha-ui/restrained-explanatory-copy': 'error' },
      },
    ],
    'src/features/platform/example-page.tsx',
  )
}

describe('soha-ui/restrained-explanatory-copy shared exemptions', () => {
  it.each([
    'soha-portal-detail-hero__desc',
    'soha-workload-detail-page-header',
    'soha-identity-summary-page-subtitle',
  ])('uses the same detail-header exemption for %s', (className) => {
    const messages = lintTsx(`
      export const Detail = () => (
        <div className="${className}"><h1>Resource</h1></div>
      )
    `)

    expect(messages).toEqual([])
  })

  it.each([
    'soha-backup-page__eyebrow',
    'soha-backup-page-header',
    'soha-collection-page-description',
  ])('still flags the decorative class %s', (className) => {
    const messages = lintTsx(`export const Page = () => <div className="${className}" />`)

    expect(messages).toHaveLength(1)
    expect(messages[0].message).toMatch(/Avoid decorative title mastheads/)
  })
})
