import { describe, expect, it } from 'vitest'
import {
  getK8sPrimaryAlias,
  getK8sRouteAliases,
  matchesK8sFilter,
  normalizeCommandQuery,
  scoreCommandMatch,
} from './k8s-command-aliases'

describe('k8s-command-aliases', () => {
  it('normalizes optional k9s colon prefixes', () => {
    expect(normalizeCommandQuery('  po  ')).toBe('po')
    expect(normalizeCommandQuery(':svc')).toBe('svc')
    expect(normalizeCommandQuery('  :DEPLOY ')).toBe('deploy')
  })

  it('provides primary and secondary kubectl shortnames for core K8s routes', () => {
    expect(getK8sPrimaryAlias('/workloads/pods')).toBe('po')
    expect(getK8sRouteAliases('/workloads/deployments')).toContain('deploy')
    expect(getK8sPrimaryAlias('/network/services?clusterId=c1')).toBe('svc')
    expect(getK8sPrimaryAlias('/storage/persistentvolumeclaims')).toBe('pvc')
  })

  it('ranks exact alias matches above partial label matches (po -> Pods beats PodDisruptionBudgets)', () => {
    const podsScore = scoreCommandMatch(
      {
        label: '工作负载 / Pods',
        meta: '/workloads/pods',
        aliases: getK8sRouteAliases('/workloads/pods'),
      },
      ':po',
    )
    const pdbScore = scoreCommandMatch(
      {
        label: '配置 / PodDisruptionBudgets',
        meta: '/configuration/poddisruptionbudgets',
        aliases: getK8sRouteAliases('/configuration/poddisruptionbudgets'),
      },
      ':po',
    )
    expect(podsScore).toBe(0)
    expect(pdbScore).toBe(1)
    expect(podsScore).toBeLessThan(pdbScore)
  })

  it('filters K8s navigation leaves by Chinese label or kubectl shortname', () => {
    expect(matchesK8sFilter('ConfigMaps', '/configuration/configmaps', 'cm')).toBe(true)
    expect(matchesK8sFilter('Deployments', '/workloads/deployments', ':deploy')).toBe(true)
    expect(matchesK8sFilter('Services', '/network/services', 'svc')).toBe(true)
    expect(matchesK8sFilter('ConfigMaps', '/configuration/configmaps', 'svc')).toBe(false)
  })
})
