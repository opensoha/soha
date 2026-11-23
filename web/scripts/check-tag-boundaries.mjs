#!/usr/bin/env node
import { existsSync, readFileSync, readdirSync, realpathSync, statSync } from 'node:fs'
import { dirname, join, posix, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import ts from 'typescript'

const tagModule = /^antd\/(?:es|lib)\/tag(?:\/|$)/
const antdBarrel = /^antd(?:\/(?:es|lib)(?:\/index(?:\.js)?)?)?$/

export const TAG_IMPLEMENTATION = 'src/components/status-tag.tsx'

// Explicit downward-only ratchet: new files must use StatusTag, MetadataTag, or BooleanTag
// from "@/components/status-tag". Migrated files must be removed from this Map immediately.
export const FROZEN_RAW_TAG_ALLOWLIST = new Map([
  ['src/components/platform-scope-toolbar.tsx', 1],
  ['src/components/pod-exec-panel.tsx', 1],
  ['src/components/pod-log-viewer.tsx', 1],
  ['src/components/pod-terminal.tsx', 1],
  ['src/components/release-flow-dag-editor.tsx', 1],
  ['src/components/yaml-draft-diff-editor.tsx', 1],
  ['src/features/access/directory-sync/change-preview.tsx', 1],
  ['src/features/access/directory-sync/page.tsx', 1],
  ['src/features/access/shared/scope-grant-manager.tsx', 1],
  ['src/features/announcements/announcement-center.tsx', 1],
  ['src/features/auth/about-page.tsx', 1],
  ['src/features/auth/user-profile-page.tsx', 1],
  ['src/features/copilot/global-assistant/ai-floating-assistant-panel.tsx', 1],
  ['src/features/copilot/workbench/components/context-selection.tsx', 1],
  ['src/features/copilot/workbench/components/message-activity.tsx', 1],
  ['src/features/copilot/workbench/components/message-approval.tsx', 1],
  ['src/features/copilot/workbench/components/message-specialist.tsx', 1],
  ['src/features/copilot/workbench/controller.tsx', 1],
  ['src/features/delivery/build-templates/page.tsx', 1],
  ['src/features/delivery/delivery-gateway-readiness.tsx', 1],
  ['src/features/delivery/execution-tasks/list-page.tsx', 1],
  ['src/features/delivery/runtime-detail/shared-page.tsx', 1],
  ['src/features/delivery/template-usage-impact.tsx', 1],
  ['src/features/docker/ports/table.tsx', 1],
  ['src/features/docker/projects/detail-page.tsx', 1],
  ['src/features/network-access/proxy-runtime/context.tsx', 1],
  ['src/features/observability/integrations/page.tsx', 1],
  ['src/features/observability/logs/data-sources-page.tsx', 1],
  ['src/features/observability/oncall/board-page.tsx', 1],
  ['src/features/observability/oncall/settings-page.tsx', 1],
  ['src/features/platform/access-control/serviceaccounts/effective-access-panel.tsx', 1],
  ['src/features/platform/access-control/shared/relationships.tsx', 1],
  ['src/features/platform/clusters/log-collection-card.tsx', 1],
  ['src/features/platform/extensions/crds/list-page.tsx', 1],
  ['src/features/platform/extensions/helm/charts/chart-drawer.tsx', 1],
  ['src/features/platform/network/shared/renderers.tsx', 1],
  ['src/features/platform/network/topology/runtime-page.tsx', 1],
  ['src/features/platform/workloads/pods/pod-identity-cells.tsx', 1],
  ['src/features/platform/workloads/shared/detail-events.tsx', 1],
  ['src/features/plugins/marketplace/install-action.tsx', 1],
  ['src/features/plugins/shared/extension-list.tsx', 1],
  ['src/features/plugins/shared/formatters.tsx', 1],
  ['src/features/provider-portal/application-detail/page.tsx', 1],
  ['src/features/provider-portal/shared/application-ui.tsx', 1],
  ['src/features/settings/identity/page.tsx', 1],
  ['src/features/system/announcements/page.tsx', 1],
  ['src/features/system/menus/page.tsx', 1],
  ['src/features/system/usage-snapshot.tsx', 1],
])

export function isProductionSource(file) {
  return (
    /^src\/.*\.tsx?$/.test(file) &&
    !file.endsWith('.d.ts') &&
    !/\.(?:test|spec|stories)\./.test(file)
  )
}

export function formatTagViolationMessage(rule, file) {
  if (rule === 'opaque-antd-runtime') {
    return `Avoid opaque Ant Design default/namespace/star imports in "${file}" because they bypass shared component boundaries. Use StatusTag, MetadataTag, or BooleanTag from "@/components/status-tag" for tags.`
  }
  return `Do not import raw Ant Design Tag in "${file}". Use StatusTag for lifecycle/health states, MetadataTag for categories/counts, or BooleanTag for boolean labels from "@/components/status-tag" (ordinary IDs/addresses use plain text); type-only imports such as "import type { TagProps } from 'antd'" remain allowed.`
}

export function formatStaleTagAllowlistMessage(file, allowedCount, actualCount) {
  return `Stale raw-antd-tag ratchet entry for "${file}" (allowed ${allowedCount}, found ${actualCount}). Remove or lower "${file}" in FROZEN_RAW_TAG_ALLOWLIST in scripts/check-tag-boundaries.mjs to lock in the cleanup.`
}

export function scanTagImports(text, file) {
  if (!isProductionSource(file) || file === TAG_IMPLEMENTATION) return []
  const source = ts.createSourceFile(
    file,
    text,
    ts.ScriptTarget.Latest,
    true,
    file.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
  )
  const violations = []
  const add = (node, module, rule) => {
    const start = source.getLineAndCharacterOfPosition(node.getStart(source))
    const end = source.getLineAndCharacterOfPosition(node.getEnd())
    violations.push({
      file,
      line: start.line + 1,
      column: start.character + 1,
      endLine: end.line + 1,
      endColumn: end.character + 1,
      rule,
      message: formatTagViolationMessage(rule, file),
      fingerprint: JSON.stringify([file, module, rule]),
    })
  }
  const inspectBindings = (node, module, bindings, opaque) => {
    if (tagModule.test(module)) {
      if (!opaque && bindings && bindings.every((item) => item.isTypeOnly)) return
      add(node, module, 'raw-antd-tag')
    } else if (antdBarrel.test(module)) {
      if (opaque) add(node, module, 'opaque-antd-runtime')
      for (const item of bindings ?? []) {
        const name = (item.propertyName ?? item.name).text
        if (!item.isTypeOnly && (name === 'Tag' || name === 'default')) {
          add(item, module, name === 'Tag' ? 'raw-antd-tag' : 'opaque-antd-runtime')
        }
      }
    }
  }
  const visit = (node) => {
    if (ts.isImportDeclaration(node) && ts.isStringLiteralLike(node.moduleSpecifier)) {
      const clause = node.importClause
      if (!clause?.isTypeOnly) {
        const bindings =
          clause?.namedBindings && ts.isNamedImports(clause.namedBindings)
            ? [...clause.namedBindings.elements]
            : undefined
        inspectBindings(
          node,
          node.moduleSpecifier.text,
          bindings,
          Boolean(
            clause?.name || (clause?.namedBindings && ts.isNamespaceImport(clause.namedBindings)),
          ),
        )
      }
    } else if (
      ts.isExportDeclaration(node) &&
      node.moduleSpecifier &&
      ts.isStringLiteralLike(node.moduleSpecifier) &&
      !node.isTypeOnly
    ) {
      const bindings =
        node.exportClause && ts.isNamedExports(node.exportClause)
          ? [...node.exportClause.elements]
          : undefined
      inspectBindings(node, node.moduleSpecifier.text, bindings, !bindings)
    } else if (
      ts.isImportEqualsDeclaration(node) &&
      !node.isTypeOnly &&
      ts.isExternalModuleReference(node.moduleReference)
    ) {
      const value = node.moduleReference.expression
      if (value && ts.isStringLiteralLike(value)) inspectBindings(node, value.text, undefined, true)
    } else if (
      ts.isCallExpression(node) &&
      (node.expression.kind === ts.SyntaxKind.ImportKeyword ||
        (ts.isIdentifier(node.expression) && node.expression.text === 'require'))
    ) {
      const value = node.arguments[0]
      if (value && ts.isStringLiteralLike(value)) inspectBindings(node, value.text, undefined, true)
    }
    ts.forEachChild(node, visit)
  }
  visit(source)
  return violations
}

export function lintFileTagBoundaries(text, file, allowlist = FROZEN_RAW_TAG_ALLOWLIST) {
  if (!isProductionSource(file) || file === TAG_IMPLEMENTATION) {
    return { unexpectedViolations: [], staleEntry: undefined }
  }
  const violations = scanTagImports(text, file)
  const allowedRawCount = allowlist.get(file) ?? 0
  let remainingRawAllowance = allowedRawCount
  const unexpectedViolations = []
  let actualRawCount = 0

  for (const violation of violations) {
    if (violation.rule === 'raw-antd-tag') {
      actualRawCount += 1
      if (remainingRawAllowance > 0) {
        remainingRawAllowance -= 1
      } else {
        unexpectedViolations.push(violation)
      }
    } else {
      unexpectedViolations.push(violation)
    }
  }

  const staleEntry =
    allowlist.has(file) && actualRawCount < allowedRawCount
      ? {
          file,
          allowedCount: allowedRawCount,
          actualCount: actualRawCount,
          message: formatStaleTagAllowlistMessage(file, allowedRawCount, actualRawCount),
        }
      : undefined

  return { unexpectedViolations, staleEntry }
}

function collectProductionFiles(root) {
  const srcRoot = join(root, 'src')
  if (!existsSync(srcRoot)) return []
  const files = []
  const walk = (directory) => {
    for (const entry of readdirSync(directory)) {
      const fullPath = join(directory, entry)
      if (statSync(fullPath).isDirectory()) {
        walk(fullPath)
      } else {
        const relPath = relative(root, fullPath).split(sep).join(posix.sep)
        if (isProductionSource(relPath)) files.push(relPath)
      }
    }
  }
  walk(srcRoot)
  return files.sort()
}

export function checkTagRepository(root, { allowlist = FROZEN_RAW_TAG_ALLOWLIST } = {}) {
  root = realpathSync(root)
  const currentFiles = collectProductionFiles(root)
  const currentFileSet = new Set(currentFiles)
  const allViolations = []
  const unexpectedViolations = []
  const staleAllowlistEntries = []

  for (const file of currentFiles) {
    const text = readFileSync(resolve(root, file), 'utf8')
    const fileViolations = scanTagImports(text, file)
    allViolations.push(...fileViolations)
    const result = lintFileTagBoundaries(text, file, allowlist)
    unexpectedViolations.push(...result.unexpectedViolations)
    if (result.staleEntry) staleAllowlistEntries.push(result.staleEntry)
  }

  for (const [file, allowedCount] of allowlist.entries()) {
    if (!currentFileSet.has(file)) {
      staleAllowlistEntries.push({
        file,
        allowedCount,
        actualCount: 0,
        message: formatStaleTagAllowlistMessage(file, allowedCount, 0),
      })
    }
  }

  return {
    filesScanned: currentFiles.length,
    frozenAllowlistFiles: allowlist.size,
    totalViolations: allViolations.length,
    unexpectedViolations,
    staleAllowlistEntries,
  }
}

function main() {
  const args = process.argv.slice(2)
  for (const arg of args) {
    if (arg === '--json') continue
    console.error(`Usage: node scripts/check-tag-boundaries.mjs [--json] (got ${arg})`)
    process.exit(2)
  }

  const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
  const report = checkTagRepository(root)
  console.log(JSON.stringify(report, null, 2))
  if (report.unexpectedViolations.length > 0 || report.staleAllowlistEntries.length > 0) {
    for (const violation of report.unexpectedViolations) {
      console.error(`${violation.file}:${violation.line}:${violation.column}: ${violation.message}`)
    }
    for (const stale of report.staleAllowlistEntries) {
      console.error(`${stale.file}: ${stale.message}`)
    }
    process.exitCode = 1
  }
}

if (
  process.argv[1] &&
  existsSync(process.argv[1]) &&
  realpathSync(process.argv[1]) === fileURLToPath(import.meta.url)
) {
  try {
    main()
  } catch (error) {
    console.error(`Tag boundary check failed: ${error.message}`)
    process.exit(2)
  }
}
