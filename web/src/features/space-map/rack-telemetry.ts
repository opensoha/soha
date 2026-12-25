import type { SpaceMapPlacement } from '@opensoha/contracts/gen/ts/sohaapi'

export interface RackCapacitySummary {
  rackId: string
  rackLabel: string
  usedUnits: number
  totalUnits: number
  freeUnits: number
  mountedCount: number
  utilizationPct: number
}

export function ratioColor(pct: number): string {
  if (pct >= 82) return '#ef4444'
  if (pct >= 65) return '#f59e0b'
  return '#10b981'
}

export function deriveRackCapacity(
  rack: Pick<SpaceMapPlacement, 'id' | 'label' | 'rackUnits'>,
  allPlacements: Array<Pick<SpaceMapPlacement, 'id' | 'rackId' | 'unitHeight'>>,
): RackCapacitySummary {
  const mounted = allPlacements.filter((item) => item.rackId === rack.id)
  const totalUnits = Math.max(1, rack.rackUnits ?? 42)
  const usedUnits = mounted.reduce((acc, item) => acc + Math.max(1, item.unitHeight ?? 1), 0)
  const freeUnits = Math.max(0, totalUnits - usedUnits)
  const utilizationPct = Math.min(100, Math.round((usedUnits / totalUnits) * 100))
  return {
    rackId: rack.id,
    rackLabel: rack.label,
    usedUnits,
    totalUnits,
    freeUnits,
    mountedCount: mounted.length,
    utilizationPct,
  }
}
