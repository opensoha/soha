import { createElement } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import type {
  UnifiedNavGroup,
  UnifiedNavLeaf,
  UnifiedWorkbenchMenuModel,
} from '@/layouts/dual-rail-sidebar'
import { resolveMenuIcon } from '@/features/system'
import type { RuntimeMenuNode } from '@/types'
import { kubernetesNavIcons } from './resource-icons'

const HUB_PLATFORM_NODE_IDS = new Set(['clusters', 'resource-comparison', 'platform-manifests'])

const DIRECT_PLATFORM_NODE_IDS = [
  'dashboard',
  'cluster-resources-nodes',
  'cluster-resources-namespaces',
  'extensions',
] as const

const PLATFORM_CLUSTER_SCOPED_GROUP_NODE_IDS = new Set([
  'configuration-priorityclasses',
  'configuration-runtimeclasses',
  'configuration-mutatingwebhookconfigurations',
  'configuration-validatingwebhookconfigurations',
  'network-ingressclasses',
  'network-gateway-api-gatewayclasses',
  'storage-pv',
  'storage-classes',
  'platform-access-control-clusterroles',
  'platform-access-control-clusterrolebindings',
  'helm-charts',
])

const PLATFORM_GROUP_SPECS: ReadonlyArray<{
  id: string
  titleZh: string
  titleEn: string
  itemIds: readonly string[]
}> = [
  {
    id: 'platform-workloads',
    titleZh: '工作负载',
    titleEn: 'Workloads',
    itemIds: [
      'workloads-overview',
      'workloads-deployments',
      'workloads-pods',
      'workloads-statefulsets',
      'workloads-daemonsets',
      'workloads-jobs',
      'workloads-cronjobs',
      'workloads-replicasets',
      'workloads-replicationcontrollers',
    ],
  },
  {
    id: 'platform-config',
    titleZh: '配置',
    titleEn: 'Configuration',
    itemIds: ['configuration-configmaps', 'configuration-secrets'],
  },
  {
    id: 'platform-policy-scaling',
    titleZh: '资源策略',
    titleEn: 'Resource Policies',
    itemIds: [
      'configuration-resourcequotas',
      'configuration-limitranges',
      'configuration-hpas',
      'configuration-poddisruptionbudgets',
    ],
  },
  {
    id: 'platform-scheduling-admission',
    titleZh: '调度策略',
    titleEn: 'Scheduling Policies',
    itemIds: [
      'configuration-priorityclasses',
      'configuration-runtimeclasses',
      'configuration-leases',
      'configuration-mutatingwebhookconfigurations',
      'configuration-validatingwebhookconfigurations',
    ],
  },
  {
    id: 'platform-network',
    titleZh: '网络',
    titleEn: 'Network',
    itemIds: [
      'network-topology',
      'network-services',
      'network-ingresses',
      'network-ingressclasses',
      'network-tls-certificates',
      'network-networkpolicies',
      'network-endpointslices',
      'network-port-forward',
    ],
  },
  {
    id: 'platform-gateway-api',
    titleZh: 'Gateway API',
    titleEn: 'Gateway API',
    itemIds: [
      'network-gateway-api-gatewayclasses',
      'network-gateway-api-gateways',
      'network-gateway-api-httproutes',
      'network-gateway-api-grpcroutes',
      'network-gateway-api-backendtlspolicies',
      'network-gateway-api-referencegrants',
    ],
  },
  {
    id: 'platform-storage',
    titleZh: '存储',
    titleEn: 'Storage',
    itemIds: ['storage-pvc', 'storage-pv', 'storage-classes'],
  },
  {
    id: 'platform-rbac',
    titleZh: 'RBAC',
    titleEn: 'RBAC',
    itemIds: [
      'platform-access-control-serviceaccounts',
      'platform-access-control-roles',
      'platform-access-control-rolebindings',
      'platform-access-control-clusterroles',
      'platform-access-control-clusterrolebindings',
    ],
  },
  {
    id: 'platform-releases',
    titleZh: 'Helm',
    titleEn: 'Helm',
    itemIds: ['helm-releases', 'helm-charts'],
  },
]

function collectLeafNodes(
  nodes: RuntimeMenuNode[] | undefined,
  byId: Map<string, RuntimeMenuNode>,
) {
  if (!nodes?.length) return
  for (const node of nodes) {
    if (node.children?.length) {
      collectLeafNodes(node.children, byId)
      continue
    }
    if (!node.route || byId.has(node.id)) {
      continue
    }
    byId.set(node.id, node)
  }
}

function toPlatformNavLeaf(
  node: RuntimeMenuNode,
  localeCode: 'zh_CN' | 'en_US',
  resolveNodeLabel: (node: RuntimeMenuNode) => string,
  grouped = false,
): UnifiedNavLeaf {
  const path = node.route?.redirectTo ?? node.route?.path ?? '/'
  const label = resolveNodeLabel(node)
  const icon = kubernetesNavIcons.get(node.id)
  const title =
    grouped && PLATFORM_CLUSTER_SCOPED_GROUP_NODE_IDS.has(node.id)
      ? localeCode === 'en_US'
        ? `${label} · Cluster-scoped`
        : `${label} · 集群级`
      : undefined
  return {
    id: node.id,
    label,
    icon: icon ? createElement(AnimatedIcon, { name: icon }) : resolveMenuIcon(node.iconKey),
    path,
    ...(title ? { title } : {}),
  }
}

export function buildPlatformWorkbenchMenu(
  nodes: RuntimeMenuNode[],
  localeCode: 'zh_CN' | 'en_US',
  resolveNodeLabel: (node: RuntimeMenuNode) => string,
): UnifiedWorkbenchMenuModel {
  const leavesById = new Map<string, RuntimeMenuNode>()
  collectLeafNodes(nodes, leavesById)

  const consumedIds = new Set<string>()
  const directItems: UnifiedNavLeaf[] = []

  for (const id of DIRECT_PLATFORM_NODE_IDS) {
    const node = leavesById.get(id)
    if (!node) continue
    consumedIds.add(id)
    directItems.push(toPlatformNavLeaf(node, localeCode, resolveNodeLabel, false))
  }

  const groups: UnifiedNavGroup[] = []
  for (const spec of PLATFORM_GROUP_SPECS) {
    const items: UnifiedNavLeaf[] = []
    for (const id of spec.itemIds) {
      const node = leavesById.get(id)
      if (!node || consumedIds.has(id)) continue
      consumedIds.add(id)
      items.push(toPlatformNavLeaf(node, localeCode, resolveNodeLabel, true))
    }
    if (items.length > 0) {
      groups.push({
        id: spec.id,
        title: localeCode === 'en_US' ? spec.titleEn : spec.titleZh,
        items,
      })
    }
  }

  const remainingItems: UnifiedNavLeaf[] = []
  for (const [id, node] of leavesById) {
    if (consumedIds.has(id) || HUB_PLATFORM_NODE_IDS.has(id)) continue
    remainingItems.push(toPlatformNavLeaf(node, localeCode, resolveNodeLabel, true))
  }
  if (remainingItems.length > 0) {
    groups.push({
      id: 'platform-other',
      title: localeCode === 'en_US' ? 'Other' : '其他',
      items: remainingItems,
    })
  }

  const manifestNode = leavesById.get('platform-manifests')
  return {
    directItems,
    groups,
    ...(manifestNode
      ? { bottomItems: [toPlatformNavLeaf(manifestNode, localeCode, resolveNodeLabel)] }
      : {}),
  }
}
