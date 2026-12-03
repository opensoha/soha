import { createHash, randomUUID } from 'node:crypto'
import {
  existsSync,
  lstatSync,
  readFileSync,
  realpathSync,
  renameSync,
  rmSync,
  statSync,
  writeFileSync,
} from 'node:fs'
import { basename, dirname, isAbsolute, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

export const dependencyPatchPlan = JSON.parse(
  readFileSync(new URL('./dependency-patches.json', import.meta.url), 'utf8'),
)
const sha256 = (content) => createHash('sha256').update(content).digest('hex')
const fail = (message) => {
  throw new Error(`Dependency patch refused: ${message}`)
}

function packageParts(path) {
  const parts = path.split('/')
  if (parts[0] !== 'node_modules') fail(`invalid package path: ${path}`)
  const name = parts[1].startsWith('@') ? `${parts[1]}/${parts[2]}` : parts[1]
  return { name, file: parts.slice(name.startsWith('@') ? 3 : 2).join('/') }
}

function isWithin(parent, child) {
  const value = relative(parent, child)
  return value !== '' && !value.startsWith('..') && !isAbsolute(value)
}

function installedPackage(modules, name) {
  if (!modules) return null
  const path = join(modules, name)
  return existsSync(path) ? realpathSync(path) : null
}

function makeResolver(root) {
  const webModules = join(root, 'web/node_modules')
  const midsceneWeb = installedPackage(webModules, '@midscene/web')
  const midsceneModules = midsceneWeb && dirname(dirname(midsceneWeb))
  const jsdom = installedPackage(webModules, 'jsdom')
  const jsdomModules = jsdom && dirname(jsdom)
  return {
    jsdom,
    resolvePackage(name) {
      if (name === 'nwsapi') return installedPackage(jsdomModules, name)
      if (name.startsWith('@midscene/') && name !== '@midscene/web' && midsceneModules)
        return installedPackage(midsceneModules, name)
      return installedPackage(webModules, name)
    },
  }
}

function unquote(value) {
  if (
    (value.startsWith("'") && value.endsWith("'")) ||
    (value.startsWith('"') && value.endsWith('"'))
  )
    return value.slice(1, -1)
  return value
}

function lockedIntegrity(lock, name, version) {
  const prefix = `${name}@${version}`
  const found = new Set()
  let packages = false
  let key = ''
  for (const line of lock.split(/\r?\n/)) {
    if (!line) continue
    if (!line.startsWith(' ')) {
      packages = line === 'packages:'
      key = ''
    }
    if (!packages) continue
    if (line.startsWith('  ') && !line.startsWith('    ')) {
      const value = line.trim()
      if (value.endsWith(':')) key = unquote(value.slice(0, -1))
    }
    if (!key || !(key === prefix || key.startsWith(`${prefix}(`))) continue
    const match = /^\s+resolution:.*\bintegrity:\s*([^,}\s]+)/.exec(line)
    if (match) found.add(match[1])
  }
  if (found.size !== 1) fail(`pnpm lock integrity is missing or ambiguous: ${prefix}`)
  return [...found][0]
}

function replaceWithoutStoreWrite(path, content) {
  const temporary = join(dirname(path), `.${basename(path)}.soha-${process.pid}-${randomUUID()}`)
  try {
    writeFileSync(temporary, content, { mode: statSync(path).mode & 0o777 })
    renameSync(temporary, path)
  } finally {
    rmSync(temporary, { force: true })
  }
}

export function applyDependencyPatches(root) {
  const plan = dependencyPatchPlan
  for (const patch of Object.values(plan.pnpmPatches || {})) {
    if (sha256(readFileSync(join(root, patch.path))) !== patch.sha256)
      fail(`review patch digest changed: ${patch.path}`)
  }
  const lock = readFileSync(join(root, 'pnpm-lock.yaml'), 'utf8')
  const { jsdom, resolvePackage } = makeResolver(root)
  const roots = new Map()
  for (const pkg of plan.packages) {
    const name = packageParts(pkg.path).name
    roots.set(name, resolvePackage(name))
  }
  const midscene = plan.packages.filter((pkg) =>
    packageParts(pkg.path).name.startsWith('@midscene/'),
  )
  const installed = midscene.filter((pkg) => roots.get(packageParts(pkg.path).name))
  if (installed.length !== 0 && installed.length !== midscene.length)
    fail('partial Midscene installation')
  const omitMidscene = installed.length === 0
  const nwsapi = plan.packages.find((pkg) => pkg.path === 'node_modules/nwsapi')
  const omitDev =
    process.env.npm_config_omit?.split(/[\s,]+/).includes('dev') ||
    process.env.npm_config_production === 'true' ||
    process.env.NODE_ENV === 'production'
  const omitNwsapi = !roots.get('nwsapi') && omitDev && !jsdom
  if (!omitNwsapi && !roots.get('nwsapi')) fail('upstream package missing: nwsapi')

  const virtualStore = join(realpathSync(root), 'node_modules', '.pnpm')
  if (realpathSync(virtualStore) !== virtualStore)
    fail('pnpm virtual store must remain inside this checkout')
  for (const pkg of plan.packages) {
    const name = packageParts(pkg.path).name
    if (lockedIntegrity(lock, name, pkg.version) !== pkg.integrity)
      fail(`upstream package changed: ${pkg.path}`)
    if (omitMidscene && pkg.path.includes('@midscene/')) continue
    if (omitNwsapi && pkg.path === nwsapi.path) continue
    const directory = roots.get(name)
    if (!directory) fail(`upstream package missing: ${pkg.path}`)
    if (!isWithin(virtualStore, directory))
      fail(`package resolves outside the pnpm virtual store: ${pkg.path}`)
    const manifest = readFileSync(join(directory, 'package.json'), 'utf8')
    const identity = JSON.parse(manifest)
    if (
      identity.name !== name ||
      identity.version !== pkg.version ||
      sha256(manifest) !== pkg.manifestSha256
    )
      fail(`upstream package changed: ${pkg.path}`)
  }

  const bundles = new Set(plan.minifiedFiles)
  const writes = []
  let verified = 0
  for (const file of plan.files) {
    if (omitMidscene && file.path.includes('@midscene/')) continue
    if (omitNwsapi && file.path.startsWith(`${nwsapi.path}/`)) continue
    const { name, file: relativePath } = packageParts(file.path)
    const rootDirectory = roots.get(name)
    const path = join(rootDirectory, relativePath)
    if (lstatSync(path).isSymbolicLink()) fail(`patched file must not be a symlink: ${file.path}`)
    const resolvedPath = realpathSync(path)
    if (!isWithin(rootDirectory, resolvedPath))
      fail(`patched file escapes its package: ${file.path}`)
    const before = readFileSync(resolvedPath, 'utf8')
    const digest = sha256(before)
    if (digest === file.after) {
      verified++
      continue
    }
    if (!bundles.has(file.path)) fail(`native pnpm patch does not match: ${file.path}`)
    if (digest !== file.before) fail(`unknown file contents: ${file.path}`)
    let after = before
    for (const key of file.edits) {
      const edit = plan.edits[key]
      if (after.split(edit.before).length !== 2) fail(`patch context changed: ${file.path}`)
      after = after.replace(edit.before, edit.after)
    }
    if (sha256(after) !== file.after) fail(`patched digest mismatch: ${file.path}`)
    writes.push({ path: resolvedPath, after, digest: file.after })
  }
  // Validate every input before changing any file; pre/post hashes also permit interrupted installs.
  for (const { path, after } of writes) replaceWithoutStoreWrite(path, after)
  for (const { path, digest } of writes)
    if (sha256(readFileSync(path)) !== digest) fail(`patched file did not persist: ${path}`)
  return { patched: writes.length, verified, midscene: omitMidscene ? 'omitted' : 'patched' }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  console.log(
    JSON.stringify(applyDependencyPatches(fileURLToPath(new URL('../..', import.meta.url)))),
  )
}
