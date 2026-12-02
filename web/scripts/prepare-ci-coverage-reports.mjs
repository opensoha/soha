import assert from 'node:assert/strict'
import { copyFileSync, mkdirSync, readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'

const [download, merge, artifactPrefix, shardCount] = process.argv.slice(2)
const count = Number(shardCount)
assert(Number.isSafeInteger(count) && count > 0, 'Expected a positive coverage shard count')

const shards = Array.from({ length: count }, (_, index) => index + 1)
const expected = shards.map((shard) => `${artifactPrefix}-${shard}`).sort()
assert.deepEqual(readdirSync(download).sort(), expected, 'Expected exactly one artifact per shard')

mkdirSync(merge)
for (const shard of shards) {
  const directory = join(download, `${artifactPrefix}-${shard}`)
  const filename = `blob-${shard}-${count}.json`
  assert.deepEqual(readdirSync(directory), [filename], `Expected one blob for shard ${shard}`)
  const source = join(directory, filename)
  const blob = JSON.parse(readFileSync(source, 'utf8'))
  // The Vitest blob is a flatted array whose root references tests and coverage at slots 1 and 3.
  const tests = blob[blob[0]?.[1]]
  const coverage = blob[blob[0]?.[3]]
  assert(Array.isArray(tests) && tests.length > 0, `Missing test results from ${filename}`)
  assert(
    coverage &&
      typeof coverage === 'object' &&
      !Array.isArray(coverage) &&
      Object.keys(coverage).length > 0,
    `Missing coverage data from ${filename}`,
  )
  copyFileSync(source, join(merge, filename))
}
