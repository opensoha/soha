import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { readFileSync, writeFileSync } from 'node:fs'

const [shardNumber, shardCount, listPath] = process.argv.slice(2)
const shard = Number(shardNumber)
const count = Number(shardCount)
assert(
  Number.isSafeInteger(shard) && Number.isSafeInteger(count) && shard > 0 && shard <= count,
  'Expected a valid browser shard number and total',
)

const listing = execFileSync('npm', ['run', 'test:e2e', '--', '--list'], {
  cwd: new URL('..', import.meta.url),
  encoding: 'utf8',
  env: { ...process.env, FORCE_COLOR: '0' },
})
const specEntries = [...listing.matchAll(/^ {2}(?:\[[^\]]+\] › )?(.+?):\d+:\d+ › /gm)]
const testCounts = new Map()
for (const [, spec] of specEntries) testCounts.set(spec, (testCounts.get(spec) ?? 0) + 1)
const totals = listing.match(/^Total: (\d+) tests? in (\d+) files?$/m)
assert(
  totals && specEntries.length === Number(totals[1]) && testCounts.size === Number(totals[2]),
  'Could not account for the complete Playwright test collection',
)
assert(testCounts.size >= count, 'Expected at least one browser spec per shard')

const seconds = JSON.parse(
  readFileSync(new URL('./baselines/playwright-ci-seconds.json', import.meta.url), 'utf8'),
)
const sorted = [...testCounts].map(([spec, tests]) => ({
  spec,
  // Allow for runner overhead per test and estimate runtime for newly added files.
  weight: (seconds[`e2e/${spec}`] ?? tests * 3) + tests,
}))
sorted.sort((a, b) => b.weight - a.weight || a.spec.localeCompare(b.spec, 'en'))

const buckets = Array.from({ length: count }, () => ({ specs: [], weight: 0 }))
for (const { spec, weight } of sorted) {
  const lightest = buckets.reduce((best, bucket) => (bucket.weight < best.weight ? bucket : best))
  lightest.specs.push(spec)
  lightest.weight += weight
}

const selected = buckets[shard - 1]
console.log(
  `Browser shard ${shard}/${count}: ${selected.specs.length} specs, weight ${selected.weight}s`,
)
writeFileSync(listPath, selected.specs.sort().join('\n') + '\n')
