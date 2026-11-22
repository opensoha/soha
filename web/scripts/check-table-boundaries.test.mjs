import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { mkdtempSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { test } from 'vitest'
import {
  FROZEN_RAW_TABLE_ALLOWLIST,
  checkRepository,
  lintFileTableBoundaries,
  scanTableImports,
} from './check-table-boundaries.mjs'

const projectRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const scriptPath = join(projectRoot, 'scripts/check-table-boundaries.mjs')
const page = 'src/features/example/list-page.tsx'
const scan = (text, file = page) => scanTableImports(text, file)

for (const source of [
  "import { Table } from 'antd'",
  "import { Table as DataGrid } from 'antd'",
  "import { Table } from 'antd/es'",
  "export { Table } from 'antd/lib/index.js'",
  "import Table from 'antd/es/table'",
  "import Grid from 'antd/lib/table/index'",
  "import Grid, { type TableProps } from 'antd/es/table'",
  "export { Table as Grid } from 'antd'",
  "export { default } from 'antd/es/table'",
  "import * as Antd from 'antd'",
  "import Antd from 'antd'",
  "export * from 'antd'",
  "const library = await import('antd')",
  "const library = await import('antd', {})",
  "export * from 'antd/lib'",
  "const library = require('antd/lib/table')",
  "import Antd = require('antd')",
]) {
  test(`rejects runtime bypass: ${source}`, () => {
    const violations = scan(source)
    assert.ok(violations.length > 0)
    assert.match(violations[0].message, /AdminTable/)
  })
}

for (const source of [
  "import type { TableProps } from 'antd'",
  "import { type TableProps, type Table } from 'antd'",
  "import type Table from 'antd/es/table'",
  "export type { TableProps } from 'antd'",
  "export { type TableProps } from 'antd/es/table'",
  "import { Button, type TableProps } from 'antd'",
  "import { AdminTable } from '@/components/admin-table'",
  'const text = "import { Table } from \'antd\'"',
  "// import { Table } from 'antd'",
  "import { Table } from './local-component'",
]) {
  test(`allows non-bypass: ${source}`, () => assert.equal(scan(source).length, 0))
}

test('only the exact shared implementation may own raw Table without ratchet entry', () => {
  const source = "import { Table } from 'antd'"
  assert.equal(scan(source, 'src/components/admin-table.tsx').length, 0)
  assert.equal(scan(source, 'src/components/new-wrapper.tsx').length, 1)
  assert.equal(scan(source, 'src/features/example/list-page.test.tsx').length, 0)
  assert.equal(scan(source, 'src/features/example/list-page.stories.tsx').length, 0)
})

test('downward ratchet rejects new files, extra occurrences, opaque imports, and stale allowlist entries', () => {
  const frozenFile = 'src/features/legacy/frozen-page.tsx'
  const allowlist = new Map([[frozenFile, 1]])

  const exactMatch = lintFileTableBoundaries(
    "import { Table } from 'antd'\n",
    frozenFile,
    allowlist,
  )
  assert.equal(exactMatch.unexpectedViolations.length, 0)
  assert.equal(exactMatch.staleEntry, undefined)

  const extraInFrozen = lintFileTableBoundaries(
    "import { Table } from 'antd'\nimport SubTable from 'antd/es/table'\n",
    frozenFile,
    allowlist,
  )
  assert.equal(extraInFrozen.unexpectedViolations.length, 1)

  const opaqueInFrozen = lintFileTableBoundaries(
    "import * as Antd from 'antd'\n",
    frozenFile,
    allowlist,
  )
  assert.equal(opaqueInFrozen.unexpectedViolations.length, 1)
  assert.ok(opaqueInFrozen.staleEntry)

  const migratedButUnremoved = lintFileTableBoundaries(
    "import { AdminTable } from '@/components/admin-table'\n",
    frozenFile,
    allowlist,
  )
  assert.equal(migratedButUnremoved.unexpectedViolations.length, 0)
  assert.match(migratedButUnremoved.staleEntry.message, /FROZEN_RAW_TABLE_ALLOWLIST/)
})

test('checkRepository enforces ratchet across disk files and detects deleted allowlisted files', () => {
  const root = mkdtempSync(join(tmpdir(), 'soha-table-ratchet-'))
  const write = (file, text) => {
    const full = join(root, file)
    mkdirSync(dirname(full), { recursive: true })
    writeFileSync(full, text, 'utf8')
  }
  const allowlist = new Map([['src/features/legacy/table-a.tsx', 1]])

  try {
    write('src/components/admin-table.tsx', "import { Table } from 'antd'\n")
    write('src/features/legacy/table-a.tsx', "import { Table } from 'antd'\n")

    const clean = checkRepository(root, { allowlist })
    assert.equal(clean.unexpectedViolations.length, 0)
    assert.equal(clean.staleAllowlistEntries.length, 0)

    write('src/features/new/page.tsx', "import { Table as Grid } from 'antd'\n")
    const added = checkRepository(root, { allowlist })
    assert.equal(added.unexpectedViolations.length, 1)

    write('src/features/new/page.tsx', "import { AdminTable } from '@/components/admin-table'\n")
    write(
      'src/features/legacy/table-a.tsx',
      "import { AdminTable } from '@/components/admin-table'\n",
    )
    const stale = checkRepository(root, { allowlist })
    assert.equal(stale.unexpectedViolations.length, 0)
    assert.equal(stale.staleAllowlistEntries.length, 1)

    const missingFileAllowlist = new Map([['src/features/legacy/deleted.tsx', 1]])
    const deleted = checkRepository(root, { allowlist: missingFileAllowlist })
    assert.equal(deleted.staleAllowlistEntries.length, 1)
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})

test('actual web repository matches FROZEN_RAW_TABLE_ALLOWLIST with zero unexpected or stale entries', () => {
  assert.equal(FROZEN_RAW_TABLE_ALLOWLIST.size, 7)
  const report = checkRepository(projectRoot)
  assert.equal(report.unexpectedViolations.length, 0)
  assert.equal(report.staleAllowlistEntries.length, 0)
  assert.equal(report.totalViolations, 7)

  const legacyFlagRun = spawnSync(process.execPath, [scriptPath, '--base', 'HEAD~1'], {
    cwd: projectRoot,
    encoding: 'utf8',
  })
  assert.equal(legacyFlagRun.status, 2)
  assert.match(legacyFlagRun.stderr, /FROZEN_RAW_TABLE_ALLOWLIST/)
})
