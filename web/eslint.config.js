import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import js from '@eslint/js'
import globals from 'globals'
import reactHooks from 'eslint-plugin-react-hooks'
import tseslint from 'typescript-eslint'
import { tableRowActionMenuRule } from './scripts/eslint-rules/table-row-action-menu.mjs'
import { tableCellFormatRule } from './scripts/eslint-rules/table-cell-format.mjs'
import {
  consistentWorkbenchToolbarRule,
  noCardWrappedStandaloneTableRule,
  noToolbarSmallControlsRule,
  standardPageShellRule,
} from './scripts/eslint-rules/layout-safety.mjs'
import { restrainedExplanatoryCopyRule } from './scripts/eslint-rules/restrained-explanatory-copy.mjs'

const ROW_ACTION_MENU_ENFORCED_FILES = [
  'src/utils/table-columns.ts',
  'src/features/platform/**/*.{ts,tsx}',
  'src/features/compute/**/*.{ts,tsx}',
  'src/features/virtualization/**/*.{ts,tsx}',
  'src/features/docker/**/*.{ts,tsx}',
  'src/features/delivery/**/*.{ts,tsx}',
  'src/features/observability/**/*.{ts,tsx}',
  'src/features/copilot/**/*.{ts,tsx}',
  'src/features/companion/**/*.{ts,tsx}',
  'src/features/settings/**/*.{ts,tsx}',
  'src/features/access/**/*.{ts,tsx}',
  'src/features/secrets/**/*.{ts,tsx}',
  'src/features/plugins/**/*.{ts,tsx}',
  'src/features/system/**/*.{ts,tsx}',
  'src/features/identity/**/*.{ts,tsx}',
  'src/features/network-access/**/*.{ts,tsx}',
  'src/features/asset/**/*.{ts,tsx}',
]

const WORKBENCH_TOOLBAR_ENFORCED_FILES = [
  'src/features/platform/**/*.{ts,tsx}',
  'src/features/compute/**/*.{ts,tsx}',
  'src/features/virtualization/**/*.{ts,tsx}',
  'src/features/docker/**/*.{ts,tsx}',
  'src/features/delivery/**/*.{ts,tsx}',
  'src/features/provider-portal/**/*.{ts,tsx}',
  'src/features/space-map/**/*.{ts,tsx}',
  'src/features/auth/**/*.{ts,tsx}',
  'src/features/asset/**/*.{ts,tsx}',
]

const webRoot = dirname(fileURLToPath(import.meta.url))
const definedCssClasses = (() => {
  const classes = new Set()
  const walkCss = (dir) => {
    for (const entry of readdirSync(dir)) {
      const fullPath = join(dir, entry)
      if (statSync(fullPath).isDirectory()) walkCss(fullPath)
      else if (entry.endsWith('.css')) {
        for (const match of readFileSync(fullPath, 'utf8').matchAll(/\.([a-zA-Z0-9_-]+)/g)) {
          classes.add(match[1])
        }
      }
    }
  }
  walkCss(join(webRoot, 'src'))
  return classes
})()

const utilityClassPattern =
  /^(?:(?:sm|md|lg|xl|2xl|hover|focus|active|disabled|dark|first|last):)+|.*\[|^(?:grid|inline-grid|inline-flex|flex-(?:row|col|wrap|nowrap|1|auto|initial|none)|items-(?:start|end|center|baseline|stretch)|justify-(?:start|end|center|between|around|evenly)|grid-cols-\S+|col-span-\S+|gap(?:-[xy])?-\S+|space-[xy]-\S+|p[trblxy]?-\d\S*|m[trblxy]?-\d\S*|w-(?:full|screen|auto|fit|min|max|\d\S*)|h-(?:full|screen|auto|fit|min|max|\d\S*)|min-[wh]-\S+|max-[wh]-\S+|text-(?:xs|sm|base|lg|xl|\dxl|left|center|right)|font-(?:thin|light|normal|medium|semibold|bold)|bg-\S+|border(?:-[trblxy0248]|-solid|-dashed|-none)?|rounded(?:-(?:none|sm|md|lg|xl|2xl|full))?|shadow(?:-(?:none|sm|md|lg|xl))?|overflow-(?:auto|hidden|visible|scroll|[xy]-\S+)|list-(?:none|disc|decimal)|relative|absolute|fixed|sticky)$/

const allowedClassPrefixes = [
  'soha-',
  'ant-',
  'anticon',
  'xterm',
  'react-flow',
  'monaco',
  'is-',
  'has-',
]

const sohaStylePlugin = {
  rules: {
    'no-undefined-utility-class': {
      meta: {
        type: 'problem',
        docs: {
          description:
            'Disallow uncompiled Tailwind/atomic utility classes that have no matching CSS rule in src/**/*.css.',
        },
        schema: [],
      },
      create(context) {
        function checkClassString(node, rawValue) {
          const invalid = rawValue
            .split(/\s+/)
            .filter(Boolean)
            .filter(
              (token) =>
                !definedCssClasses.has(token) &&
                !allowedClassPrefixes.some((prefix) => token.startsWith(prefix)) &&
                utilityClassPattern.test(token),
            )
          if (invalid.length > 0) {
            context.report({
              node,
              message: `Undefined utility class(es): ${invalid.join(', ')}. Tailwind is not compiled in soha/web; use semantic .soha-* classes, Ant Design layout components, or CSS rules defined in src/styles/.`,
            })
          }
        }

        return {
          JSXAttribute(node) {
            if (
              node.name?.type !== 'JSXIdentifier' ||
              node.name.name !== 'className' ||
              !node.value
            ) {
              return
            }
            if (node.value.type === 'Literal' && typeof node.value.value === 'string') {
              checkClassString(node.value, node.value.value)
            } else if (
              node.value.type === 'JSXExpressionContainer' &&
              node.value.expression.type === 'Literal' &&
              typeof node.value.expression.value === 'string'
            ) {
              checkClassString(node.value.expression, node.value.expression.value)
            }
          },
        }
      },
    },
  },
}

const sohaUiPlugin = {
  rules: {
    'consistent-workbench-toolbar': consistentWorkbenchToolbarRule,
    'restrained-explanatory-copy': restrainedExplanatoryCopyRule,
    'table-row-action-menu': tableRowActionMenuRule,
    'table-cell-format': tableCellFormatRule,
    'no-toolbar-small-controls': noToolbarSmallControlsRule,
    'no-card-wrapped-standalone-table': noCardWrappedStandaloneTableRule,
    'standard-page-shell': standardPageShellRule,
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
    ignores: ['src/components/context-feedback.tsx', '**/*.test.*', '**/*.spec.*'],
    plugins: {
      'soha-ui': sohaUiPlugin,
    },
    rules: {
      'soha-ui/restrained-explanatory-copy': 'error',
      'soha-ui/no-toolbar-small-controls': 'error',
      'soha-ui/no-card-wrapped-standalone-table': 'error',
      'soha-ui/standard-page-shell': 'error',
      'soha-ui/table-cell-format': 'error',
      'no-restricted-imports': [
        'error',
        {
          paths: [
            'antd',
            'antd/es',
            'antd/es/index',
            'antd/es/index.js',
            'antd/lib',
            'antd/lib/index',
            'antd/lib/index.js',
          ].map((name) => ({
            name,
            importNames: ['Alert'],
            message:
              'Use ContextFeedback for persistent context, ReadFeedback for reads, or OperationFeedback for request notifications.',
          })),
          patterns: ['antd/es/alert', 'antd/es/alert/*', 'antd/lib/alert', 'antd/lib/alert/*'],
        },
      ],
    },
  },
  {
    files: ['src/**/*.tsx'],
    ignores: ['**/*.test.*', '**/*.spec.*', '**/*.stories.*'],
    plugins: {
      'soha-style': sohaStylePlugin,
    },
    rules: {
      'soha-style/no-undefined-utility-class': 'error',
    },
  },
  {
    files: ROW_ACTION_MENU_ENFORCED_FILES,
    ignores: [
      '**/*.test.*',
      '**/*.spec.*',
      // YAML apply result summary dialog links directly to created resources rather than row CRUD actions.
      'src/features/platform/resource-creation/components/result-table.tsx',
    ],
    plugins: {
      'soha-ui': sohaUiPlugin,
    },
    rules: {
      'soha-ui/table-row-action-menu': 'error',
    },
  },
  {
    files: WORKBENCH_TOOLBAR_ENFORCED_FILES,
    ignores: ['**/*.test.*', '**/*.spec.*', '**/*.stories.*'],
    plugins: {
      'soha-ui': sohaUiPlugin,
    },
    rules: {
      'soha-ui/consistent-workbench-toolbar': 'error',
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
