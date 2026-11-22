#!/usr/bin/env node
import { existsSync, readFileSync, readdirSync, realpathSync, statSync } from 'node:fs'
import { dirname, join, posix, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import ts from 'typescript'

const tableModule = /^antd\/(?:es|lib)\/table(?:\/|$)/
const antdBarrel = /^antd(?:\/(?:es|lib)(?:\/index(?:\.js)?)?)?$/

export const TABLE_IMPLEMENTATION = 'src/components/admin-table.tsx'

// Explicit downward-only ratchet: new raw Table imports are forbidden, and
// removing raw Table from a listed file requires deleting its entry here.
export const FROZEN_RAW_TABLE_ALLOWLIST = new Map([
  ['src/features/delivery/manifests/operations-panel.tsx', 1],
  ['src/features/identity/software/components/object-storage-config.tsx', 1],
  ['src/features/identity/software/page.tsx', 1],
  ['src/features/observability/dashboards/detail-page.tsx', 1],
  ['src/features/platform/configuration/shared/detail-tables.tsx', 1],
  ['src/features/platform/resource-creation/components/preflight-table.tsx', 1],
  ['src/features/platform/resource-creation/components/result-table.tsx', 1],
])

export function isProductionSource(file) {
  return (
    /^src\/.*\.tsx?$/.test(file) &&
    !file.endsWith('.d.ts') &&
    !/\.(?:test|spec|stories)\./.test(file)
  )
}

export function formatTableViolationMessage(rule, file) {
  if (rule === 'opaque-antd-runtime') {
    return `Avoid opaque Ant Design default/namespace/star imports in "${file}" because they bypass shared component boundaries. Use named imports, and use AdminTable from "@/components/admin-table" for tables.`
  }
  return `Do not import raw Ant Design Table in "${file}". Use AdminTable from "@/components/admin-table" (or KubernetesResourceTable for full-array K8s resource lists); type-only imports such as "import type { TableProps } from 'antd'" remain allowed.`
}

export function formatStaleAllowlistMessage(file, allowedCount, actualCount) {
  return `Stale raw-antd-table ratchet entry for "${file}" (allowed ${allowedCount}, found ${actualCount}). Remove or lower "${file}" in FROZEN_RAW_TABLE_ALLOWLIST in scripts/check-table-boundaries.mjs to lock in the cleanup.`
}

// Check module origins, not the local JSX name: aliases must not bypass ownership.
export function scanTableImports(text, file) {
  if (!isProductionSource(file) || file === TABLE_IMPLEMENTATION) return []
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
      message: formatTableViolationMessage(rule, file),
      fingerprint: JSON.stringify([file, module, rule]),
    })
  }
  const inspectBindings = (node, module, bindings, opaque) => {
    if (tableModule.test(module)) {
      if (!opaque && bindings && bindings.every((item) => item.isTypeOnly)) return
      add(node, module, 'raw-antd-table')
    } else if (antdBarrel.test(module)) {
      if (opaque) add(node, module, 'opaque-antd-runtime')
      for (const item of bindings ?? []) {
        const name = (item.propertyName ?? item.name).text
        if (!item.isTypeOnly && (name === 'Table' || name === 'default')) {
          add(item, module, name === 'Table' ? 'raw-antd-table' : 'opaque-antd-runtime')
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

export function lintFileTableBoundaries(text, file, allowlist = FROZEN_RAW_TABLE_ALLOWLIST) {
  if (!isProductionSource(file) || file === TABLE_IMPLEMENTATION) {
    return { unexpectedViolations: [], staleEntry: undefined }
  }
  const violations = scanTableImports(text, file)
  const allowedRawCount = allowlist.get(file) ?? 0
  let remainingRawAllowance = allowedRawCount
  const unexpectedViolations = []
  let actualRawCount = 0

  for (const violation of violations) {
    if (violation.rule === 'raw-antd-table') {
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
          message: formatStaleAllowlistMessage(file, allowedRawCount, actualRawCount),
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

export function checkRepository(root, { allowlist = FROZEN_RAW_TABLE_ALLOWLIST } = {}) {
  root = realpathSync(root)
  const currentFiles = collectProductionFiles(root)
  const currentFileSet = new Set(currentFiles)
  const allViolations = []
  const unexpectedViolations = []
  const staleAllowlistEntries = []

  for (const file of currentFiles) {
    const text = readFileSync(resolve(root, file), 'utf8')
    const fileViolations = scanTableImports(text, file)
    allViolations.push(...fileViolations)
    const result = lintFileTableBoundaries(text, file, allowlist)
    unexpectedViolations.push(...result.unexpectedViolations)
    if (result.staleEntry) staleAllowlistEntries.push(result.staleEntry)
  }

  for (const [file, allowedCount] of allowlist.entries()) {
    if (!currentFileSet.has(file)) {
      staleAllowlistEntries.push({
        file,
        allowedCount,
        actualCount: 0,
        message: formatStaleAllowlistMessage(file, allowedCount, 0),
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
    if (arg === '--base') {
      console.error(
        'Dynamic Git --base waivers have been replaced by FROZEN_RAW_TABLE_ALLOWLIST in scripts/check-table-boundaries.mjs.',
      )
      process.exit(2)
    }
    console.error(`Usage: node scripts/check-table-boundaries.mjs [--json] (got ${arg})`)
    process.exit(2)
  }

  const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
  const report = checkRepository(root)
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
    console.error(`Table boundary check failed: ${error.message}`)
    process.exit(2)
  }
}
