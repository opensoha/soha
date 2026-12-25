import { describe, expect, it } from 'vitest'
import type { RuntimeMenuNode } from '@/types'
import { isComputeWorkbenchMenuGroup, normalizeComputeWorkbenchNav } from './navigation'

function menuNode(id: string, children?: RuntimeMenuNode[]): RuntimeMenuNode {
  return {
    id,
    path: `/${id}`,
    labelZh: id,
    labelEn: id,
    iconKey: 'server',
    section: 'ops',
    sortOrder: 1,
    enabled: true,
    children,
  }
}

describe('compute workbench navigation', () => {
  it('matches the unified information architecture', () => {
    const result = normalizeComputeWorkbenchNav([
      menuNode('virtualization-workbench', [
        menuNode('virtualization-workbench-clusters'),
        menuNode('virtualization-workbench-storage'),
        menuNode('virtualization-workbench-vms'),
        menuNode('virtualization-workbench-images'),
        menuNode('virtualization-workbench-flavors'),
      ]),
      menuNode('docker-workbench', [
        menuNode('docker-workbench-hosts'),
        menuNode('docker-workbench-projects'),
      ]),
      menuNode('compute-workbench-overview'),
    ])

    expect(result.map((node) => node.labelZh)).toEqual(['总览', '虚拟化', 'Docker'])
    expect(result[1].children?.map((node) => node.labelZh)).toEqual([
      '虚拟机',
      '虚拟化平台',
      '系统镜像',
      '虚拟化存储',
      '实例规格',
    ])
    expect(result[2].children?.map((node) => node.labelZh)).toEqual([
      'Docker 主机',
      'Docker 容器',
    ])
    expect(isComputeWorkbenchMenuGroup(result[1].id)).toBe(true)
    expect(isComputeWorkbenchMenuGroup(result[2].id)).toBe(true)
  })

  it('fills fallback icon keys aligned with ux spec when node iconKey is blank', () => {
    const emptyIconNode = (id: string): RuntimeMenuNode => ({
      ...menuNode(id),
      iconKey: '',
    })
    const result = normalizeComputeWorkbenchNav([
      {
        ...emptyIconNode('virtualization-workbench'),
        children: [emptyIconNode('virtualization-workbench-storage')],
      },
      {
        ...emptyIconNode('docker-workbench'),
        children: [
          emptyIconNode('docker-workbench-hosts'),
          emptyIconNode('docker-workbench-projects'),
        ],
      },
    ])

    expect(result[0].children?.[0].iconKey).toBe('storage')
    expect(result[1].iconKey).toBe('docker')
    expect(result[1].children?.map((node) => node.iconKey)).toEqual(['server', 'docker'])
  })
})
