import { describe, expect, it } from 'vitest'
import {
  buildRuntimeConfigChanges,
  ENUM_OPTIONS_BY_KEY,
  HIGH_RISK_CONFIG_KEYS,
  isHighRiskChange,
  orderCategories,
  summarizeRuntimeConfigChanges,
  summarizeRuntimeConfigOverview,
} from './runtime-config-model'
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

  it('summarizes global and per-category overview counts', () => {
    const items = [
      {
        key: 'logger.level',
        category: '系统',
        source: 'runtime_override',
        editable: true,
      },
      {
        key: 'swagger.enabled',
        category: '系统',
        source: 'environment',
        editable: false,
      },
      {
        key: 'ai_gateway.relay.allow_private_upstream_hosts',
        category: 'AI Gateway',
        source: 'default',
        editable: true,
      },
    ] as RuntimeConfigItem[]

    const summary = summarizeRuntimeConfigOverview(
      items,
      [{ key: 'logger.level', value: 'debug' }],
      new Set(['swagger.enabled']),
    )

    expect(summary).toEqual({
      total: 3,
      overridden: 1,
      changed: 1,
      pendingRestart: 1,
      locked: 1,
      byCategory: {
        系统: { total: 2, overridden: 1, changed: 1, pendingRestart: 1 },
        'AI Gateway': { total: 1, overridden: 0, changed: 0, pendingRestart: 0 },
      },
    })
  })

  it('defines enum options, category ordering, and directional high-risk detection', () => {
    expect(ENUM_OPTIONS_BY_KEY['logger.level'].map((o) => o.value)).toEqual([
      'debug',
      'info',
      'warn',
      'error',
    ])
    expect(ENUM_OPTIONS_BY_KEY['kubernetes.read_cache_mode'].map((o) => o.value)).toEqual([
      'informer',
      'live',
    ])
    expect(orderCategories(['连接', '系统', '计算资源', '自定义扩展', '模块', 'AI 特性'])).toEqual([
      '系统',
      '模块',
      '计算资源',
      'AI 特性',
      '连接',
      '自定义扩展',
    ])

    expect(HIGH_RISK_CONFIG_KEYS['ai_gateway.relay.allow_private_upstream_hosts']).toBeTruthy()
    expect(HIGH_RISK_CONFIG_KEYS['auth.cli.allow_password']).toBeUndefined()
    expect(isHighRiskChange('ai_gateway.relay.allow_private_upstream_hosts', true)).toBe(true)
    expect(isHighRiskChange('ai_gateway.relay.allow_private_upstream_hosts', false)).toBe(false)
    expect(isHighRiskChange('auth.login_verification.slider_enabled', false)).toBe(true)
    expect(isHighRiskChange('auth.login_verification.slider_enabled', true)).toBe(false)
  })
})
