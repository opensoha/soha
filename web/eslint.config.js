import { existsSync, realpathSync } from 'node:fs'
import { basename, dirname, isAbsolute, join, posix, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import js from '@eslint/js'
import globals from 'globals'
import reactHooks from 'eslint-plugin-react-hooks'
import tseslint from 'typescript-eslint'
import { scanSingleSourceFile } from './scripts/check-frontend-boundaries.mjs'
import { lintFileTableBoundaries } from './scripts/check-table-boundaries.mjs'

const defaultConfigDir = dirname(fileURLToPath(import.meta.url))
const defaultWebRoot = realpathSync(defaultConfigDir)
const cssSpecifierPattern = /\.css(?:$|\?)/i
const antdEntryPaths = [
  'antd',
  'antd/es',
  'antd/es/index',
  'antd/es/index.js',
  'antd/lib',
  'antd/lib/index',
  'antd/lib/index.js',
]

function canonicalizePath(targetPath) {
  let current = resolve(targetPath)
  const suffix = []
  while (!existsSync(current)) {
    const parent = dirname(current)
    if (parent === current) return resolve(targetPath)
    suffix.unshift(basename(current))
    current = parent
  }
  return join(realpathSync(current), ...suffix)
}

export function normalizeWebRelativePath(
  filename,
  { configDir = defaultConfigDir, webRoot = defaultWebRoot } = {},
) {
  if (!filename || filename.startsWith('<')) return ''
  if (!isAbsolute(filename)) {
    const normalized = filename.split(sep).join(posix.sep).replace(/^\.\//, '')
    return normalized.startsWith('src/') && !normalized.split('/').includes('..') ? normalized : ''
  }

  const directRel = relative(configDir, filename).split(sep).join(posix.sep)
  if (directRel.startsWith('src/') && !directRel.startsWith('..')) {
    return directRel
  }

  const canonicalFile = canonicalizePath(filename)
  const canonicalRel = relative(webRoot, canonicalFile).split(sep).join(posix.sep)
  if (
    canonicalRel.startsWith('src/') &&
    !canonicalRel.startsWith('..') &&
    !isAbsolute(canonicalRel)
  ) {
    return canonicalRel
  }
  return ''
}

function buildAntdRestrictedImports({ allowAlert = false, allowConfigProvider = false } = {}) {
  const paths = []
  const patterns = [
    {
      group: [
        'antd/es/message',
        'antd/es/message/*',
        'antd/lib/message',
        'antd/lib/message/*',
        'antd/es/notification',
        'antd/es/notification/*',
        'antd/lib/notification',
        'antd/lib/notification/*',
      ],
      allowTypeImports: true,
      message:
        'Do not import static Ant Design message/notification APIs directly. Use OperationFeedback, useOperationMutation, or shared helpers from "@/components/request-feedback".',
    },
  ]

  for (const name of antdEntryPaths) {
    paths.push({
      name,
      importNames: ['message', 'notification'],
      allowTypeImports: true,
      message:
        'Do not import static Ant Design message/notification APIs directly. Use OperationFeedback, useOperationMutation, or shared helpers from "@/components/request-feedback".',
    })
    if (!allowAlert) {
      paths.push({
        name,
        importNames: ['Alert'],
        allowTypeImports: true,
        message:
          'Use ContextFeedback for persistent context, ReadFeedback for reads, or OperationFeedback for request notifications.',
      })
    }
    if (!allowConfigProvider) {
      paths.push({
        name,
        importNames: ['ConfigProvider'],
        allowTypeImports: true,
        message:
          'Keep the single app-level ConfigProvider in src/main.tsx; customize tokens via src/theme/app-theme.ts instead of nesting ConfigProvider in feature/component modules.',
      })
    }
  }

  if (!allowAlert) {
    patterns.push({
      group: ['antd/es/alert', 'antd/es/alert/*', 'antd/lib/alert', 'antd/lib/alert/*'],
      allowTypeImports: true,
      message:
        'Use ContextFeedback for persistent context, ReadFeedback for reads, or OperationFeedback for request notifications.',
    })
  }

  if (!allowConfigProvider) {
    patterns.push({
      group: [
        'antd/es/config-provider',
        'antd/es/config-provider/*',
        'antd/lib/config-provider',
        'antd/lib/config-provider/*',
      ],
      allowTypeImports: true,
      message:
        'Keep the single app-level ConfigProvider in src/main.tsx; customize tokens via src/theme/app-theme.ts instead of nesting ConfigProvider in feature/component modules.',
    })
  }

  return ['error', { paths, patterns }]
}

const sohaBoundariesPlugin = {
  rules: {
    architecture: {
      meta: {
        type: 'problem',
        docs: {
          description:
            'Enforce Soha Web feature, route, query-key, and api-client ownership boundaries.',
        },
        schema: [],
      },
      create(context) {
        const relPath = normalizeWebRelativePath(context.filename)
        if (!relPath.startsWith('src/')) return {}
        return {
          Program() {
            const violations = scanSingleSourceFile(relPath, context.sourceCode.text, {
              projectRoot: defaultWebRoot,
            })
            for (const violation of violations) {
              context.report({
                loc: {
                  start: { line: violation.line, column: violation.column - 1 },
                  end: { line: violation.endLine, column: violation.endColumn - 1 },
                },
                message: violation.message,
              })
            }
          },
        }
      },
    },
    'raw-antd-table': {
      meta: {
        type: 'problem',
        docs: {
          description:
            'Require AdminTable instead of raw Ant Design Table runtime imports, enforcing the downward ratchet.',
        },
        schema: [],
      },
      create(context) {
        const relPath = normalizeWebRelativePath(context.filename)
        if (!relPath.startsWith('src/')) return {}
        return {
          Program(programNode) {
            const { unexpectedViolations, staleEntry } = lintFileTableBoundaries(
              context.sourceCode.text,
              relPath,
            )
            for (const violation of unexpectedViolations) {
              context.report({
                loc: {
                  start: { line: violation.line, column: violation.column - 1 },
                  end: { line: violation.endLine, column: violation.endColumn - 1 },
                },
                message: violation.message,
              })
            }
            if (staleEntry) {
              context.report({
                node: programNode,
                message: staleEntry.message,
              })
            }
          },
        }
      },
    },
    'no-non-ui-css-import': {
      meta: {
        type: 'problem',
        docs: {
          description:
            'Disallow CSS imports in API, key, query, mutation, type, model, and utility modules.',
        },
        schema: [],
      },
      create(context) {
        const relPath = normalizeWebRelativePath(context.filename)
        if (!relPath.startsWith('src/')) return {}
        function checkSpecifier(node, specifier) {
          if (typeof specifier === 'string' && cssSpecifierPattern.test(specifier)) {
            context.report({
              node,
              message: `Non-UI module "${relPath}" must not import CSS ("${specifier}"). Import styles from the owning leaf page or UI component entry instead.`,
            })
          }
        }
        return {
          ImportDeclaration(node) {
            checkSpecifier(node.source, node.source?.value)
          },
          ExportAllDeclaration(node) {
            checkSpecifier(node.source, node.source?.value)
          },
          ExportNamedDeclaration(node) {
            if (node.source) checkSpecifier(node.source, node.source.value)
          },
          ImportExpression(node) {
            if (node.source?.type === 'Literal') checkSpecifier(node.source, node.source.value)
          },
        }
      },
    },
  },
}

export default tseslint.config(
  {
    ignores: ['coverage/**', 'dist/**', 'node_modules/**'],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ['**/*.{ts,tsx}'],
    languageOptions: {
      ecmaVersion: 'latest',
      sourceType: 'module',
      globals: {
        ...globals.browser,
        ...globals.es2022,
      },
    },
    plugins: {
      'react-hooks': reactHooks,
    },
    rules: {
      '@typescript-eslint/no-explicit-any': 'off',
      '@typescript-eslint/no-unused-vars': [
        'error',
        {
          argsIgnorePattern: '^_',
          caughtErrorsIgnorePattern: '^_',
          varsIgnorePattern: '^_',
        },
      ],
      'no-undef': 'off',
      'react-hooks/rules-of-hooks': 'error',
    },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    ignores: [
      'src/components/context-feedback.tsx',
      'src/main.tsx',
      '**/*.test.*',
      '**/*.spec.*',
      '**/*.stories.*',
      '**/*.d.ts',
    ],
    rules: {
      '@typescript-eslint/no-restricted-imports': buildAntdRestrictedImports(),
    },
  },
  {
    files: ['src/components/context-feedback.tsx'],
    rules: {
      '@typescript-eslint/no-restricted-imports': buildAntdRestrictedImports({
        allowAlert: true,
      }),
    },
  },
  {
    files: ['src/main.tsx'],
    rules: {
      '@typescript-eslint/no-restricted-imports': buildAntdRestrictedImports({
        allowConfigProvider: true,
      }),
    },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    ignores: [
      'src/components/admin-table.tsx',
      '**/*.test.*',
      '**/*.spec.*',
      '**/*.stories.*',
      '**/*.d.ts',
    ],
    plugins: {
      'soha-boundaries': sohaBoundariesPlugin,
    },
    rules: {
      'soha-boundaries/raw-antd-table': 'error',
    },
  },
  {
    files: ['src/features/**/*.{ts,tsx}', 'src/routes/**/*.{ts,tsx}'],
    ignores: ['**/*.test.*', '**/*.spec.*', '**/*.stories.*', '**/*.d.ts'],
    plugins: {
      'soha-boundaries': sohaBoundariesPlugin,
    },
    rules: {
      'soha-boundaries/architecture': 'error',
    },
  },
  {
    files: [
      'src/**/{api,keys,queries,mutations,types,model,models}.{ts,tsx}',
      'src/**/*-{api,keys,queries,mutations,types,model,models}.{ts,tsx}',
      'src/**/*.keys.{ts,tsx}',
      'src/utils/**/*.{ts,tsx}',
    ],
    ignores: ['**/*.test.*', '**/*.spec.*', '**/*.stories.*', '**/*.d.ts'],
    plugins: {
      'soha-boundaries': sohaBoundariesPlugin,
    },
    rules: {
      'soha-boundaries/no-non-ui-css-import': 'error',
    },
  },
  {
    files: ['*.config.js', '*.config.ts', 'eslint.config.js', 'scripts/**/*.mjs'],
    languageOptions: {
      globals: {
        ...globals.node,
        ...globals.es2022,
      },
    },
  },
)
