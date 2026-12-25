import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import type { RuntimeMenuNode } from '@/types'
import { buildPlatformWorkbenchMenu } from './navigation'

function leafNode(id: string, path: string, labelZh: string, labelEn: string): RuntimeMenuNode {
  return {
    id,
    path,
    labelZh,
    labelEn,
    iconKey: 'layers',
    section: '',
    sortOrder: 0,
    enabled: true,
    workbenchId: 'platform',
    route: { path } as RuntimeMenuNode['route'],
  }
}

describe('buildPlatformWorkbenchMenu', () => {
  const resolveLabel = (node: RuntimeMenuNode) => node.labelZh

  it('places application manifests in the hub footer and orders resource groups', () => {
    const nodes: RuntimeMenuNode[] = [
      leafNode('clusters', '/clusters', '集群', 'Clusters'),
      leafNode('resource-comparison', '/resource-comparison', '差异对比', 'Resource Comparison'),
      leafNode('dashboard', '/', '总览', 'Overview'),
      leafNode('cluster-resources-nodes', '/nodes', '节点', 'Nodes'),
      leafNode('cluster-resources-namespaces', '/namespaces', '命名空间', 'Namespaces'),
      leafNode('extensions', '/extensions', 'CRD', 'CRDs'),
      leafNode('workloads-deployments', '/workloads/deployments', 'Deployments', 'Deployments'),
      leafNode('configuration-configmaps', '/configuration/configmaps', 'ConfigMaps', 'ConfigMaps'),
      leafNode('configuration-hpas', '/configuration/hpas', 'HPAs', 'HPAs'),
      leafNode(
        'configuration-priorityclasses',
        '/configuration/priorityclasses',
        'PriorityClasses',
        'PriorityClasses',
      ),
      leafNode('network-services', '/network/services', 'Services', 'Services'),
      leafNode(
        'network-ingressclasses',
        '/network/ingressclasses',
        'IngressClasses',
        'IngressClasses',
      ),
      leafNode('network-gateway-api-gateways', '/network/gateways', 'Gateways', 'Gateways'),
      leafNode('storage-pv', '/storage/pv', 'PersistentVolumes', 'PersistentVolumes'),
      leafNode(
        'platform-access-control-clusterroles',
        '/access-control/clusterroles',
        'ClusterRoles',
        'ClusterRoles',
      ),
      leafNode('helm-charts', '/helm/charts', 'Charts', 'Charts'),
      leafNode('platform-manifests', '/manifests', '应用清单', 'Application Manifests'),
      leafNode('custom-platform-leaf', '/custom/ext', '扩展页', 'Custom Ext'),
    ]

    const modelZh = buildPlatformWorkbenchMenu(nodes, 'zh_CN', resolveLabel)
    expect(modelZh.directItems.map((i) => i.id)).toEqual([
      'dashboard',
      'cluster-resources-nodes',
      'cluster-resources-namespaces',
      'extensions',
    ])
    expect(modelZh.bottomItems).toMatchObject([
      { id: 'platform-manifests', path: '/manifests', label: '应用清单' },
    ])
    expect(renderToStaticMarkup(modelZh.bottomItems?.[0].icon)).toContain('data-icon="book"')
    expect(modelZh.groups.map((g) => g.id)).toEqual([
      'platform-workloads',
      'platform-config',
      'platform-policy-scaling',
      'platform-scheduling-admission',
      'platform-network',
      'platform-gateway-api',
      'platform-storage',
      'platform-rbac',
      'platform-releases',
      'platform-other',
    ])
    expect(modelZh.groups.flatMap((g) => g.items.map((i) => i.id))).not.toContain('clusters')
    expect(modelZh.groups.flatMap((g) => g.items.map((i) => i.id))).not.toContain(
      'resource-comparison',
    )
    expect(
      modelZh.groups.find((g) => g.id === 'platform-releases')?.items.map((i) => i.id),
    ).toEqual(['helm-charts'])
    expect(
      modelZh.groups.find((g) => g.id === 'platform-scheduling-admission')?.items[0]?.title,
    ).toBe('PriorityClasses · 集群级')
    expect(modelZh.groups.find((g) => g.id === 'platform-network')?.items[1]?.title).toBe(
      'IngressClasses · 集群级',
    )
    expect(modelZh.groups.find((g) => g.id === 'platform-other')?.items.map((i) => i.id)).toEqual([
      'custom-platform-leaf',
    ])

    const modelEn = buildPlatformWorkbenchMenu(nodes, 'en_US', (n) => n.labelEn)
    expect(modelEn.bottomItems?.[0].label).toBe('Application Manifests')
    expect(modelEn.groups.find((g) => g.id === 'platform-storage')?.items[0]?.title).toBe(
      'PersistentVolumes · Cluster-scoped',
    )
  })

  it('omits empty groups when permissions filter out entries', () => {
    const model = buildPlatformWorkbenchMenu(
      [leafNode('workloads-pods', '/workloads/pods', 'Pods', 'Pods')],
      'zh_CN',
      resolveLabel,
    )
    expect(model.directItems).toEqual([])
    expect(model.groups.map((g) => g.id)).toEqual(['platform-workloads'])
    expect(model.bottomItems).toBeUndefined()
  })

  it('renders distinct workload icons even when the menu provides a shared icon key', () => {
    const menuItems = [
      ['workloads-deployments', 'layers'],
      ['workloads-pods', 'box'],
      ['workloads-statefulsets', 'database'],
      ['workloads-daemonsets', 'workflow'],
      ['workloads-jobs', 'clipboard-list'],
      ['workloads-cronjobs', 'calendar-clock'],
      ['workloads-replicasets', 'copy'],
      ['workloads-replicationcontrollers', 'repeat'],
    ] as const
    const nodes = menuItems.map(([id]) => ({
      ...leafNode(id, `/${id}`, id, id),
      iconKey: 'boxes',
    }))
    const customMenu = {
      ...leafNode('custom-resource', '/custom-resource', 'Custom', 'Custom'),
      iconKey: 'code',
    }
    const model = buildPlatformWorkbenchMenu([...nodes, customMenu], 'zh_CN', resolveLabel)
    const workloads = model.groups.find((group) => group.id === 'platform-workloads')?.items
    expect(workloads?.map((item) => item.id)).toEqual(menuItems.map(([id]) => id))
    expect(
      workloads?.map((item) => renderToStaticMarkup(item.icon).match(/data-icon="([^"]+)"/)?.[1]),
    ).toEqual(menuItems.map(([, icon]) => icon))
    expect(renderToStaticMarkup(model.groups.at(-1)?.items[0].icon)).toContain('data-icon="code"')
  })
})
