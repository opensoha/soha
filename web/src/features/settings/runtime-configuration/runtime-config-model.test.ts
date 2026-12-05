import { describe, expect, it } from 'vitest'
import { buildRuntimeConfigChanges, summarizeRuntimeConfigChanges } from './runtime-config-model'
import type { RuntimeConfigItem } from './types'

describe('runtime configuration model', () => {
  it('emits reset changes without retaining a draft value', () => {
    const items = [
      { key: 'modules.docker.enabled', effectiveValue: true, source: 'runtime_override' },
      { key: 'modules.ai.enabled', effectiveValue: false, source: 'default' },
    ] as RuntimeConfigItem[]

    expect(
      buildRuntimeConfigChanges(
        { 'modules.docker.enabled': false, 'modules.ai.enabled': true },
        new Set(['modules.docker.enabled']),
        items,
      ),
    ).toEqual([
      { key: 'modules.docker.enabled', reset: true },
      { key: 'modules.ai.enabled', value: true },
    ])
  })

  it('summarizes changed settings by apply mode', () => {
    const items = [
      { key: 'hot', applyMode: 'hot' },
      { key: 'module', applyMode: 'lifecycle' },
      { key: 'restart', applyMode: 'restart' },
    ] as RuntimeConfigItem[]

    expect(
      summarizeRuntimeConfigChanges(
        [
          { key: 'hot', value: true },
          { key: 'module', reset: true },
          { key: 'restart', value: 1 },
        ],
        items,
      ),
    ).toEqual({ hot: 1, reconfigure: 0, lifecycle: 1, restart: 1 })
  })
})
