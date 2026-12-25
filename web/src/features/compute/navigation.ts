import type { RuntimeMenuNode } from '@/types'

const COMPUTE_MENU_ORDER = new Map(
  [
    'compute-workbench-overview',
    'virtualization-workbench',
    'virtualization-workbench-vms',
    'virtualization-workbench-clusters',
    'virtualization-workbench-images',
    'virtualization-workbench-storage',
    'virtualization-workbench-flavors',
    'docker-workbench',
    'docker-workbench-hosts',
    'docker-workbench-projects',
  ].map((id, index) => [id, index]),
)

const COMPUTE_MENU_GROUP_IDS = new Set(['virtualization-workbench', 'docker-workbench'])

const COMPUTE_MENU_LABELS: Record<string, { labelEn: string; labelZh: string }> = {
  'compute-workbench-overview': { labelZh: '总览', labelEn: 'Overview' },
  'virtualization-workbench': { labelZh: '虚拟化', labelEn: 'Virtualization' },
  'virtualization-workbench-vms': { labelZh: '虚拟机', labelEn: 'Virtual Machines' },
  'virtualization-workbench-clusters': { labelZh: '虚拟化平台', labelEn: 'Hypervisors' },
  'virtualization-workbench-images': { labelZh: '系统镜像', labelEn: 'VM Images' },
  'virtualization-workbench-storage': { labelZh: '虚拟化存储', labelEn: 'VM Storage' },
  'virtualization-workbench-flavors': { labelZh: '实例规格', labelEn: 'VM Flavors' },
  'docker-workbench': { labelZh: 'Docker', labelEn: 'Docker' },
  'docker-workbench-hosts': { labelZh: 'Docker 主机', labelEn: 'Docker Hosts' },
  'docker-workbench-projects': { labelZh: 'Docker 容器', labelEn: 'Docker Containers' },
}

const COMPUTE_MENU_ICONS: Record<string, string> = {
  'compute-workbench-overview': 'gauge',
  'virtualization-workbench': 'desktop',
  'virtualization-workbench-vms': 'desktop',
  'virtualization-workbench-clusters': 'cluster',
  'virtualization-workbench-images': 'image',
  'virtualization-workbench-storage': 'storage',
  'virtualization-workbench-flavors': 'flavor',
  'docker-workbench': 'docker',
  'docker-workbench-hosts': 'server',
  'docker-workbench-projects': 'docker',
}

export function normalizeComputeWorkbenchNav(nodes: RuntimeMenuNode[]): RuntimeMenuNode[] {
  return nodes
    .map((node) => {
      const labels = COMPUTE_MENU_LABELS[node.id]
      const fallbackIcon = COMPUTE_MENU_ICONS[node.id]
      const rawIcon = String(node.iconKey || '').trim()
      const iconKey = !rawIcon ? (fallbackIcon ?? node.iconKey) : node.iconKey
      const children = node.children ? normalizeComputeWorkbenchNav(node.children) : undefined
      return {
        ...node,
        ...labels,
        iconKey,
        children: children?.length ? children : undefined,
      }
    })
    .sort((left, right) => {
      const leftOrder = COMPUTE_MENU_ORDER.get(left.id) ?? Number.MAX_SAFE_INTEGER
      const rightOrder = COMPUTE_MENU_ORDER.get(right.id) ?? Number.MAX_SAFE_INTEGER
      return leftOrder - rightOrder || left.sortOrder - right.sortOrder
    })
}

export function isComputeWorkbenchMenuGroup(id: string) {
  return COMPUTE_MENU_GROUP_IDS.has(id)
}
