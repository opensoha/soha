import assert from 'node:assert/strict'
import { test } from 'node:test'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { selectConsumerRepository, selectConsumerRevision } from './select-consumer-revision.mjs'

const sha = '1234567890abcdef1234567890abcdef12345678'
const revisions = { soha: sha, 'soha-web': sha }

test('pinned is the default and latest is explicit', () => {
  assert.equal(selectConsumerRevision(revisions, 'soha'), sha)
  assert.equal(selectConsumerRevision(revisions, 'soha-web', 'latest'), 'main')
})

test('App is included with an immutable baseline and explicit latest mode', () => {
  const manifest = JSON.parse(readFileSync(new URL('../compat/consumer-revisions.json', import.meta.url), 'utf8'))
  assert.match(selectConsumerRevision(manifest, 'soha-connect'), /^[a-f0-9]{40}$/)
  assert.equal(selectConsumerRevision(manifest, 'soha-connect', 'latest'), 'main')
})

test('missing consumers never silently fall back to main', () => {
  for (const mode of ['pinned', 'latest']) {
    assert.throws(() => selectConsumerRevision(revisions, 'soha-agent', mode), /Missing reviewed/)
    assert.throws(() => selectConsumerRevision(revisions, undefined, mode), /Missing reviewed/)
  }
})

test('rejects malformed manifests and modes', () => {
  for (const value of [null, [], 'main']) {
    assert.throws(() => selectConsumerRevision(value, 'soha'), /must be an object/)
  }
  assert.throws(() => selectConsumerRevision(revisions, 'soha', 'auto'), /Unsupported/)
})

test('all recorded revisions must be full immutable commits', () => {
  for (const ref of ['main', 'v0.1.18', '1234567', '0'.repeat(40), 'g'.repeat(40), null]) {
    assert.throws(() => selectConsumerRevision({ ...revisions, other: ref }, 'soha'), /commit SHA/)
  }
})

test('prototype keys are not consumers', () => {
  assert.throws(() => selectConsumerRevision(revisions, 'toString'), /Missing reviewed/)
})

test('external consumer manifest pins only external consumers and maps to their repositories', () => {
  const manifest = JSON.parse(readFileSync(new URL('../compat/consumer-revisions.json', import.meta.url), 'utf8'))
  assert.deepEqual(manifest, {
    'soha-connect': '34d071373eba31d1e328dca9255a61a8cbc6fc53',
  })
  assert.equal(selectConsumerRepository('soha-connect'), 'opensoha/soha-connect')
  assert.equal(selectConsumerRevision(manifest, 'soha-connect'), manifest['soha-connect'])
  for (const unknown of ['soha', 'soha-web', 'other', 'toString']) {
    assert.throws(() => selectConsumerRepository(unknown), /Unknown consumer/)
  }
})

test('trusted selector reads the original source pins and always emits App repository', (t) => {
  const directory = mkdtempSync(join(tmpdir(), 'consumer-original-pins-'))
  t.after(() => rmSync(directory, { recursive: true, force: true }))
  const manifest = join(directory, 'original-pins.json')
  const output = join(directory, 'output')
  const original = 'c'.repeat(40)
  writeFileSync(manifest, JSON.stringify({ 'soha-connect': original }))
  const script = fileURLToPath(new URL('./select-consumer-revision.mjs', import.meta.url))
  const run = (args) => spawnSync(process.execPath, [script, ...args], { encoding: 'utf8',
    env: { ...process.env, CONSUMER: 'soha-connect', CONSUMER_REVISION_MODE: 'pinned', GITHUB_OUTPUT: output } })
  const result = run(['--revisions-file', manifest])
  assert.equal(result.status, 0, result.stderr)
  assert.equal(readFileSync(output, 'utf8'), `ref=${original}\nrepository=opensoha/soha-connect\n`)
  for (const args of [['--revisions-file'], ['--revisions-file', manifest, '--other'], ['--revisions-file', join(directory, 'missing')]]) {
    writeFileSync(output, '')
    assert.notEqual(run(args).status, 0)
    assert.equal(readFileSync(output, 'utf8'), '')
  }
  for (const pins of [{}, { 'soha-connect': 'main' }, { 'soha-connect': '0'.repeat(40) }]) {
    writeFileSync(manifest, JSON.stringify(pins))
    assert.notEqual(run(['--revisions-file', manifest]).status, 0)
    assert.equal(readFileSync(output, 'utf8'), '')
  }
})
