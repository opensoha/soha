import { createHash } from 'node:crypto'
import {
  linkSync,
  mkdtempSync,
  mkdirSync,
  readFileSync,
  renameSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from 'node:fs'
import { createRequire } from 'node:module'
import { tmpdir } from 'node:os'
import { dirname, join, relative, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { afterEach, expect, it, vi } from 'vitest'
import { applyDependencyPatches, dependencyPatchPlan as plan } from './apply-dependency-patches.mjs'

const source = fileURLToPath(new URL('../..', import.meta.url))
const require = createRequire(join(source, 'web/package.json'))
const jsdomRequire = createRequire(require.resolve('jsdom'))
const directories = []
const sha256 = (content) => createHash('sha256').update(content).digest('hex')
const patchPath = (root, path) =>
  join(root, path.replace('node_modules/', 'node_modules/.pnpm/fixture/node_modules/'))
const firstBundle = plan.files.find((file) => file.path === plan.minifiedFiles[0])
const selector = plan.packages.find((pkg) => pkg.path === 'node_modules/nwsapi')

function installedDirectory(entry, name) {
  const marker = `${sep}node_modules${sep}${name.replaceAll('/', sep)}${sep}`
  return entry.slice(0, entry.lastIndexOf(marker) + marker.length)
}

function fixture() {
  const root = mkdtempSync(
    join(process.env.OPENSOHA_VERIFY_DIR || tmpdir(), 'soha-dependency-patches-'),
  )
  directories.push(root)
  const put = (path, content) => {
    mkdirSync(dirname(path), { recursive: true })
    writeFileSync(path, content)
  }
  const expose = (name) => {
    const link = join(root, 'web/node_modules', name)
    mkdirSync(dirname(link), { recursive: true })
    symlinkSync(patchPath(root, `node_modules/${name}`), link, 'dir')
  }
  for (const path of [
    'pnpm-lock.yaml',
    ...Object.values(plan.pnpmPatches).map((patch) => patch.path),
  ])
    put(join(root, path), readFileSync(join(source, path)))
  for (const pkg of plan.packages) {
    const name = pkg.path.slice('node_modules/'.length)
    const entry = (name === 'nwsapi' ? jsdomRequire : require).resolve(name)
    const directory = installedDirectory(entry, name)
    for (const file of ['package.json', relative(directory, entry)])
      put(patchPath(root, join(pkg.path, file)), readFileSync(join(directory, file)))
    for (const file of plan.files.filter((file) => file.path.startsWith(`${pkg.path}/`))) {
      let content = readFileSync(join(directory, relative(pkg.path, file.path)), 'utf8')
      const isBundle = plan.minifiedFiles.includes(file.path)
      if (isBundle && sha256(content) === file.after) {
        for (const key of [...file.edits].reverse()) {
          const edit = plan.edits[key]
          // The removed sourceMappingURL was the original file suffix.
          content = edit.after ? content.replace(edit.after, edit.before) : content + edit.before
        }
      }
      expect(sha256(content)).toBe(isBundle ? file.before : file.after)
      put(patchPath(root, file.path), content)
    }
  }
  put(patchPath(root, 'node_modules/jsdom/package.json'), '{"name":"jsdom"}')
  put(patchPath(root, 'node_modules/jsdom/index.js'), '')
  for (const name of ['zod', '@midscene/web', 'jsdom']) expose(name)
  return root
}

function driftIntegrity(root, pkg) {
  const path = join(root, 'pnpm-lock.yaml')
  const lock = readFileSync(path, 'utf8')
  writeFileSync(path, lock.replace(pkg.integrity, 'sha512-unexpected'))
}

afterEach(() => {
  vi.unstubAllEnvs()
  for (const directory of directories.splice(0)) rmSync(directory, { recursive: true, force: true })
})

it('verifies native patches, replaces all three bundles without changing their hardlinks, and is idempotent', () => {
  const root = fixture()
  const original = join(root, 'shared-store-file')
  linkSync(patchPath(root, firstBundle.path), original)
  expect(applyDependencyPatches(root)).toEqual({ patched: 3, verified: 47, midscene: 'patched' })
  for (const file of plan.files)
    expect(sha256(readFileSync(patchPath(root, file.path)))).toBe(file.after)
  expect(sha256(readFileSync(original))).toBe(firstBundle.before)
  expect(applyDependencyPatches(root)).toEqual({ patched: 0, verified: 50, midscene: 'patched' })
})

it.each(['unknown', 'missing'])('rejects a %s file before writing any bundle', (mode) => {
  const root = fixture()
  const path = patchPath(root, plan.files.at(-1).path)
  if (mode === 'unknown') writeFileSync(path, 'unexpected upstream content')
  else rmSync(path)
  expect(() => applyDependencyPatches(root)).toThrow()
  expect(sha256(readFileSync(patchPath(root, firstBundle.path)))).toBe(firstBundle.before)
})

it('rejects an unapplied native patch without writing it or a bundle', () => {
  const root = fixture()
  const path = patchPath(root, plan.files.at(-1).path)
  const file = plan.files.at(-1)
  const edit = plan.edits[file.edits[0]]
  writeFileSync(path, readFileSync(path, 'utf8').replace(edit.after, edit.before))
  expect(() => applyDependencyPatches(root)).toThrow('native pnpm patch does not match')
  expect(sha256(readFileSync(path))).toBe(file.before)
  expect(sha256(readFileSync(patchPath(root, firstBundle.path)))).toBe(firstBundle.before)
})

it.each([plan.packages[0], selector])(
  'rejects package and lock integrity drift for $path',
  (pkg) => {
    const root = fixture()
    const path = patchPath(root, `${pkg.path}/package.json`)
    const original = readFileSync(path, 'utf8')
    writeFileSync(path, original.replace(pkg.version, '0.0.0'))
    expect(() => applyDependencyPatches(root)).toThrow('upstream package changed')
    writeFileSync(path, original)
    driftIntegrity(root, pkg)
    expect(() => applyDependencyPatches(root)).toThrow('upstream package changed')
    expect(sha256(readFileSync(patchPath(root, firstBundle.path)))).toBe(firstBundle.before)
  },
)

it('rejects packages redirected outside the local virtual store', () => {
  const root = fixture()
  const path = patchPath(root, 'node_modules/@midscene/core')
  const external = join(root, 'outside-virtual-store')
  renameSync(path, external)
  symlinkSync(external, path, 'dir')
  expect(() => applyDependencyPatches(root)).toThrow('outside the pnpm virtual store')
  expect(sha256(readFileSync(join(external, 'dist/es/report-html-template.mjs')))).toBe(
    firstBundle.before,
  )
})

it('rejects a partial Midscene installation', () => {
  const root = fixture()
  rmSync(patchPath(root, 'node_modules/@midscene/shared'), { recursive: true })
  expect(() => applyDependencyPatches(root)).toThrow('partial Midscene installation')
})

it('verifies native Zod and selector patches when Midscene packages are omitted', () => {
  const root = fixture()
  rmSync(patchPath(root, 'node_modules/@midscene'), { recursive: true })
  expect(applyDependencyPatches(root)).toEqual({ patched: 0, verified: 3, midscene: 'omitted' })
})

it('permits selector absence only for an omit-dev install with jsdom also absent', () => {
  vi.stubEnv('NODE_ENV', 'test')
  vi.stubEnv('npm_config_omit', '')
  vi.stubEnv('npm_config_production', '')
  const root = fixture()
  rmSync(patchPath(root, 'node_modules/@midscene'), { recursive: true })
  rmSync(patchPath(root, 'node_modules/nwsapi'), { recursive: true })
  expect(() => applyDependencyPatches(root)).toThrow('upstream package missing: nwsapi')
  vi.stubEnv('npm_config_omit', 'dev')
  expect(() => applyDependencyPatches(root)).toThrow('upstream package missing: nwsapi')
  rmSync(patchPath(root, 'node_modules/jsdom'), { recursive: true })
  expect(applyDependencyPatches(root)).toEqual({ patched: 0, verified: 2, midscene: 'omitted' })
})
