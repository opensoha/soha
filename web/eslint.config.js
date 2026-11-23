import { existsSync, realpathSync } from 'node:fs'
import { basename, dirname, isAbsolute, join, posix, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import js from '@eslint/js'
import globals from 'globals'
import reactHooks from 'eslint-plugin-react-hooks'
import tseslint from 'typescript-eslint'
import { scanSingleSourceFile } from './scripts/check-frontend-boundaries.mjs'
import { lintFileTableBoundaries } from './scripts/check-table-boundaries.mjs'
import { lintFileTagBoundaries } from './scripts/check-tag-boundaries.mjs'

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
const antdModalStaticSubpathPattern =
  /^antd\/(?:es|lib)\/modal\/(confirm|info|success|error|warning)(?:$|\/|\.)/
const antdModalComponentSubpathPattern =
  /^antd\/(?:es|lib)\/modal(?:\/(?:index(?:\.js)?|Modal(?:\.js)?))?$/
const BLOCKING_DIALOG_NAMES = new Set(['confirm', 'alert', 'prompt'])
const GLOBAL_OBJECT_NAMES = new Set(['window', 'globalThis', 'self'])
const STATIC_MODAL_METHODS = new Set(['confirm', 'info', 'success', 'error', 'warning'])
const RAW_FETCH_TRANSPORT_OWNERS = new Set([
  'src/services/api-client.ts',
  'src/features/auth/auth-api.ts',
  'src/features/companion/api.ts',
  'src/features/copilot/workbench/stream.ts',
])

function isUnshadowedGlobalIdentifier(sourceCode, node, name) {
  let scope = sourceCode.getScope(node)
  while (scope) {
    const variable = scope.set?.get(name)
    if (variable && variable.defs.length > 0) {
      return false
    }
    scope = scope.upper
  }
  return true
}

function isModuleLevelBinding(sourceCode, node, name) {
  let scope = sourceCode.getScope(node)
  while (scope) {
    const variable = scope.set?.get(name)
    if (variable && variable.defs.length > 0) {
      return variable.defs.every((def) => def.type === 'ImportBinding')
    }
    scope = scope.upper
  }
  return false
}

function getMemberPropertyName(memberExpr) {
  if (!memberExpr.computed && memberExpr.property.type === 'Identifier') {
    return memberExpr.property.name
  }
  if (memberExpr.computed && memberExpr.property.type === 'Literal') {
    return String(memberExpr.property.value)
  }
  return null
}

function unwrapChain(expr) {
  return expr?.type === 'ChainExpression' ? expr.expression : expr
}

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
    'raw-antd-tag': {
      meta: {
        type: 'problem',
        docs: {
          description:
            'Require StatusTag, MetadataTag, or BooleanTag instead of raw Ant Design Tag runtime imports, enforcing the downward ratchet.',
        },
        schema: [],
      },
      create(context) {
        const relPath = normalizeWebRelativePath(context.filename)
        if (!relPath.startsWith('src/')) return {}
        return {
          Program(programNode) {
            const { unexpectedViolations, staleEntry } = lintFileTagBoundaries(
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
    'no-blocking-or-static-dialogs': {
      meta: {
        type: 'problem',
        docs: {
          description:
            'Disallow blocking browser confirm/alert/prompt dialogs and static Ant Design Modal.confirm/info/success/error/warning calls.',
        },
        schema: [],
      },
      create(context) {
        const relPath = normalizeWebRelativePath(context.filename)
        if (!relPath.startsWith('src/')) return {}
        const modalLocals = new Set()
        const antdNamespaces = new Set()

        function isStaticModalObject(rawObj) {
          const obj = unwrapChain(rawObj)
          if (!obj) return false
          if (
            obj.type === 'Identifier' &&
            modalLocals.has(obj.name) &&
            isModuleLevelBinding(context.sourceCode, obj, obj.name)
          ) {
            return true
          }
          if (obj.type === 'MemberExpression' && getMemberPropertyName(obj) === 'Modal') {
            const ns = unwrapChain(obj.object)
            return Boolean(
              ns?.type === 'Identifier' &&
              antdNamespaces.has(ns.name) &&
              isModuleLevelBinding(context.sourceCode, ns, ns.name),
            )
          }
          return false
        }

        return {
          ImportDeclaration(node) {
            if (node.importKind === 'type') return
            const sourceVal = String(node.source?.value ?? '')
            const staticSubpathMatch = sourceVal.match(antdModalStaticSubpathPattern)
            if (staticSubpathMatch) {
              context.report({
                node,
                message: `Do not import static Modal.${staticSubpathMatch[1]} helper from "${sourceVal}" because it renders outside the root ConfigProvider theme and router context. Use useConfirmDialog() from "@/components/use-confirm-dialog" or const { modal } = App.useApp() instead.`,
              })
              return
            }
            if (antdEntryPaths.includes(sourceVal)) {
              for (const spec of node.specifiers) {
                if (spec.type === 'ImportNamespaceSpecifier') {
                  antdNamespaces.add(spec.local.name)
                } else if (
                  spec.type === 'ImportSpecifier' &&
                  spec.importKind !== 'type' &&
                  (spec.imported.type === 'Identifier'
                    ? spec.imported.name
                    : spec.imported.value) === 'Modal'
                ) {
                  modalLocals.add(spec.local.name)
                }
              }
            } else if (antdModalComponentSubpathPattern.test(sourceVal)) {
              for (const spec of node.specifiers) {
                if (spec.type === 'ImportDefaultSpecifier') {
                  modalLocals.add(spec.local.name)
                }
              }
            }
          },
          VariableDeclarator(node) {
            const init = unwrapChain(node.init)
            if (!init) return
            if (node.id.type === 'ObjectPattern' && isStaticModalObject(init)) {
              for (const prop of node.id.properties) {
                if (prop.type !== 'Property') continue
                const keyName =
                  !prop.computed && prop.key.type === 'Identifier'
                    ? prop.key.name
                    : prop.key.type === 'Literal'
                      ? String(prop.key.value)
                      : null
                if (keyName && STATIC_MODAL_METHODS.has(keyName)) {
                  context.report({
                    node: prop,
                    message: `Do not destructure static Modal.${keyName} directly because it renders outside the root ConfigProvider theme and router context. Use useConfirmDialog() from "@/components/use-confirm-dialog" or const { modal } = App.useApp() instead.`,
                  })
                }
              }
              return
            }
            if (init.type === 'MemberExpression') {
              const propName = getMemberPropertyName(init)
              if (
                propName &&
                STATIC_MODAL_METHODS.has(propName) &&
                isStaticModalObject(init.object)
              ) {
                context.report({
                  node: init,
                  message: `Do not reference static Modal.${propName} directly because it renders outside the root ConfigProvider theme and router context. Use useConfirmDialog() from "@/components/use-confirm-dialog" or const { modal } = App.useApp() instead.`,
                })
              }
            }
          },
          CallExpression(node) {
            const callee = unwrapChain(node.callee)
            if (!callee) return

            if (
              callee.type === 'Identifier' &&
              BLOCKING_DIALOG_NAMES.has(callee.name) &&
              isUnshadowedGlobalIdentifier(context.sourceCode, callee, callee.name)
            ) {
              context.report({
                node,
                message: `Do not call blocking browser dialog "${callee.name}()"; it freezes the main thread, bypasses Ant Design theme tokens, and breaks desktop WebViews. Use useConfirmDialog() from "@/components/use-confirm-dialog" or App.useApp().modal instead.`,
              })
              return
            }

            if (callee.type !== 'MemberExpression') return
            const propName = getMemberPropertyName(callee)
            if (!propName) return
            const obj = unwrapChain(callee.object)

            if (
              obj?.type === 'Identifier' &&
              GLOBAL_OBJECT_NAMES.has(obj.name) &&
              BLOCKING_DIALOG_NAMES.has(propName) &&
              isUnshadowedGlobalIdentifier(context.sourceCode, obj, obj.name)
            ) {
              context.report({
                node,
                message: `Do not call blocking browser dialog "${obj.name}.${propName}()"; it freezes the main thread, bypasses Ant Design theme tokens, and breaks desktop WebViews. Use useConfirmDialog() from "@/components/use-confirm-dialog" or App.useApp().modal instead.`,
              })
              return
            }

            if (STATIC_MODAL_METHODS.has(propName) && isStaticModalObject(obj)) {
              context.report({
                node,
                message: `Do not call static Modal.${propName}() directly because it renders outside the root ConfigProvider theme and router context. Use useConfirmDialog() from "@/components/use-confirm-dialog" or const { modal } = App.useApp() instead.`,
              })
            }
          },
        }
      },
    },
    'no-raw-fetch': {
      meta: {
        type: 'problem',
        docs: {
          description:
            'Require @/services/api-client instead of raw fetch() outside dedicated low-level transport owners.',
        },
        schema: [],
      },
      create(context) {
        const relPath = normalizeWebRelativePath(context.filename)
        if (!relPath.startsWith('src/') || RAW_FETCH_TRANSPORT_OWNERS.has(relPath)) return {}
        return {
          CallExpression(node) {
            const callee = unwrapChain(node.callee)
            if (!callee) return
            const isBareFetch =
              callee.type === 'Identifier' &&
              callee.name === 'fetch' &&
              isUnshadowedGlobalIdentifier(context.sourceCode, callee, 'fetch')
            const obj = callee.type === 'MemberExpression' ? unwrapChain(callee.object) : null
            const isGlobalFetch =
              obj?.type === 'Identifier' &&
              GLOBAL_OBJECT_NAMES.has(obj.name) &&
              getMemberPropertyName(callee) === 'fetch' &&
              isUnshadowedGlobalIdentifier(context.sourceCode, obj, obj.name)
            if (isBareFetch || isGlobalFetch) {
              context.report({
                node,
                message: `Do not call raw fetch() in "${relPath}"; it bypasses automatic 401 token refresh, base-path prefixing, and ApiError normalization. Use apiClient from "@/services/api-client" in feature api.ts modules (or XRequest via same-origin proxy for AI streaming).`,
              })
            }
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
    files: ['src/**/*.{ts,tsx}'],
    ignores: [
      'src/components/status-tag.tsx',
      '**/*.test.*',
      '**/*.spec.*',
      '**/*.stories.*',
      '**/*.d.ts',
    ],
    plugins: {
      'soha-boundaries': sohaBoundariesPlugin,
    },
    rules: {
      'soha-boundaries/raw-antd-tag': 'error',
    },
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    ignores: ['**/*.test.*', '**/*.spec.*', '**/*.stories.*', '**/*.d.ts'],
    plugins: {
      'soha-boundaries': sohaBoundariesPlugin,
    },
    rules: {
      'soha-boundaries/no-blocking-or-static-dialogs': 'error',
      'soha-boundaries/no-raw-fetch': 'error',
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
