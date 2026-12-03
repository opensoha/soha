import type {
  SpaceMapActivityState,
  SpaceMapFloorKind,
  SpaceMapPlacement,
  SpaceMapPlacementKind,
  SpaceMapResourceKind,
  SpaceMapShowcaseSource,
} from '@opensoha/contracts/gen/ts/sohaapi'

export type Translate = (zh: string, en: string) => string

export function floorKindLabel(kind: SpaceMapFloorKind, text: Translate) {
  return kind === 'machine_room' ? text('机房', 'Machine room') : text('办公区', 'Office')
}

export function placementKindLabel(kind: SpaceMapPlacementKind, text: Translate) {
  const labels: Record<SpaceMapPlacementKind, [string, string]> = {
    seat: ['工位', 'Seat'],
    rack: ['机柜', 'Rack'],
    server: ['服务器', 'Server'],
    switch: ['交换机', 'Switch'],
    network_device: ['网络设备', 'Network device'],
  }
  const [zh, en] = labels[kind]
  return text(zh, en)
}

export function activityLabel(activity: SpaceMapActivityState, text: Translate) {
  const labels: Record<SpaceMapActivityState, [string, string]> = {
    active: ['Soha 最近活跃', 'Recently active in Soha'],
    inactive: ['近期未活跃', 'No recent activity'],
    unknown: ['活动未知', 'Activity unknown'],
  }
  const [zh, en] = labels[activity]
  return text(zh, en)
}

export function resourceKindLabel(kind: SpaceMapResourceKind, text: Translate) {
  return kind === 'docker_host' ? text('Docker 主机', 'Docker host') : text('NAS 绑定', 'NAS binding')
}

export function showcaseSourceLabel(source: SpaceMapShowcaseSource, text: Translate) {
  return source === 'assistant_mesh' ? text('知识助手', 'Assistant knowledge') : text('应用托管', 'App hosting')
}

export function isRackMountedKind(kind: SpaceMapPlacementKind) {
  return kind === 'server' || kind === 'switch' || kind === 'network_device'
}

export function isSafeInternalHref(href?: string) {
  if (!href || !href.startsWith('/') || href.startsWith('//')) return undefined
  try {
    const url = new URL(href, window.location.origin)
    if (url.origin !== window.location.origin) return undefined
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return undefined
    if (url.username || url.password) return undefined
    return `${url.pathname}${url.search}${url.hash}`
  } catch {
    return undefined
  }
}

export function resourceLocationHref(
  placement: Pick<SpaceMapPlacement, 'resourceKind' | 'resourceId' | 'resourceHref'>,
) {
  const href = isSafeInternalHref(placement.resourceHref)
  if (!href || !placement.resourceKind || !placement.resourceId) return undefined
  if (placement.resourceKind === 'docker_host') {
    return href.startsWith('/compute/runtimes/hosts/') ? href : undefined
  }
  if (!href.startsWith('/network-access/nas-bindings')) return undefined
  const url = new URL(href, window.location.origin)
  url.searchParams.set('bindingId', placement.resourceId)
  return `${url.pathname}${url.search}`
}
