import type {
  SpaceMapFloorInput,
  SpaceMapPlacementInput,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { isRackMountedKind } from './labels'

export type FloorDraft = SpaceMapFloorInput & { id: string }

export interface FloorDraftIssue {
  code:
    | 'name_required'
    | 'dimensions_invalid'
    | 'placements_limit'
    | 'label_required'
    | 'duplicate_placement_id'
    | 'coordinates_invalid'
    | 'seat_person_duplicate'
    | 'seat_has_rack_data'
    | 'seat_has_resource'
    | 'person_only_for_seat'
    | 'rack_units_invalid'
    | 'rack_has_rack_mount'
    | 'rack_has_resource'
    | 'rack_parent_required'
    | 'rack_parent_invalid'
    | 'rack_mount_range_invalid'
    | 'rack_mount_overflow'
    | 'rack_mount_overlap'
    | 'rack_mount_only_asset'
    | 'resource_kind_invalid'
    | 'resource_id_required'
    | 'resource_duplicate'
  placementId?: string
}

const MAX_PLACEMENTS = 500

function isPositiveNumber(value: number) {
  return Number.isFinite(value) && value > 0
}

function isNonNegativeNumber(value: number) {
  return Number.isFinite(value) && value >= 0
}

function isPositiveInteger(value: number | undefined) {
  return value !== undefined && Number.isInteger(value) && value > 0
}

function allowedResourceKind(kind: SpaceMapPlacementInput['kind']) {
  if (kind === 'server') return 'docker_host'
  if (kind === 'network_device' || kind === 'switch') return 'nas_binding'
  return undefined
}

export function validateFloorDraft(draft: FloorDraft): FloorDraftIssue[] {
  const issues: FloorDraftIssue[] = []
  if (!draft.name.trim()) issues.push({ code: 'name_required' })
  if (!isPositiveNumber(draft.width) || !isPositiveNumber(draft.depth)) {
    issues.push({ code: 'dimensions_invalid' })
  }
  if (draft.placements.length > MAX_PLACEMENTS) issues.push({ code: 'placements_limit' })
  if (draft.placements.length > MAX_PLACEMENTS) return issues

  const placements = new Map<string, SpaceMapPlacementInput>()
  for (const placement of draft.placements) {
    if (placements.has(placement.id)) {
      issues.push({ code: 'duplicate_placement_id', placementId: placement.id })
    }
    placements.set(placement.id, placement)
  }
  const seatPeople = new Set<string>()
  const resources = new Set<string>()

  for (const placement of draft.placements) {
    if (!placement.label.trim()) {
      issues.push({ code: 'label_required', placementId: placement.id })
    }
    if (!isNonNegativeNumber(placement.x) || !isNonNegativeNumber(placement.y)) {
      issues.push({ code: 'coordinates_invalid', placementId: placement.id })
    }
    if (placement.userId && placement.kind !== 'seat') {
      issues.push({ code: 'person_only_for_seat', placementId: placement.id })
    }
    if (placement.kind === 'seat') {
      if (
        placement.rackId ||
        placement.rackUnits !== undefined ||
        placement.startUnit !== undefined ||
        placement.unitHeight !== undefined
      ) {
        issues.push({ code: 'seat_has_rack_data', placementId: placement.id })
      }
      if (placement.resourceKind || placement.resourceId) {
        issues.push({ code: 'seat_has_resource', placementId: placement.id })
      }
      if (placement.userId) {
        if (seatPeople.has(placement.userId)) {
          issues.push({ code: 'seat_person_duplicate', placementId: placement.id })
        }
        seatPeople.add(placement.userId)
      }
      continue
    }
    if (placement.kind === 'rack') {
      if (placement.rackId || placement.startUnit !== undefined || placement.unitHeight !== undefined) {
        issues.push({ code: 'rack_has_rack_mount', placementId: placement.id })
      }
      if (placement.resourceKind || placement.resourceId) {
        issues.push({ code: 'rack_has_resource', placementId: placement.id })
      }
      if (
        placement.rackUnits === undefined ||
        !Number.isInteger(placement.rackUnits) ||
        placement.rackUnits < 1 ||
        placement.rackUnits > 60
      ) {
        issues.push({ code: 'rack_units_invalid', placementId: placement.id })
      }
      continue
    }

    if (placement.rackId) {
      const parent = placements.get(placement.rackId)
      if (!parent) {
        issues.push({ code: 'rack_parent_invalid', placementId: placement.id })
      } else if (parent.kind !== 'rack') {
        issues.push({ code: 'rack_parent_invalid', placementId: placement.id })
      } else if (!isPositiveInteger(placement.startUnit) || !isPositiveInteger(placement.unitHeight)) {
        issues.push({ code: 'rack_mount_range_invalid', placementId: placement.id })
      } else {
        const capacity = parent.rackUnits ?? 0
        if (placement.startUnit! + placement.unitHeight! - 1 > capacity) {
          issues.push({ code: 'rack_mount_overflow', placementId: placement.id })
        }
      }
    } else if (placement.startUnit !== undefined || placement.unitHeight !== undefined) {
      issues.push({ code: 'rack_parent_required', placementId: placement.id })
    }

    if (placement.resourceKind || placement.resourceId) {
      const expected = allowedResourceKind(placement.kind)
      if (!expected || placement.resourceKind !== expected) {
        issues.push({ code: 'resource_kind_invalid', placementId: placement.id })
      }
      if (!placement.resourceId?.trim()) {
        issues.push({ code: 'resource_id_required', placementId: placement.id })
      } else if (expected) {
        const key = `${placement.resourceKind}:${placement.resourceId.trim()}`
        if (resources.has(key)) {
          issues.push({ code: 'resource_duplicate', placementId: placement.id })
        }
        resources.add(key)
      }
    }
  }

  const byRack = new Map<string, SpaceMapPlacementInput[]>()
  for (const placement of draft.placements) {
    if (!isRackMountedKind(placement.kind) || !placement.rackId) continue
    const siblings = byRack.get(placement.rackId) ?? []
    siblings.push(placement)
    byRack.set(placement.rackId, siblings)
  }
  for (const siblings of byRack.values()) {
    for (let left = 0; left < siblings.length; left += 1) {
      for (let right = left + 1; right < siblings.length; right += 1) {
        const a = siblings[left]
        const b = siblings[right]
        if (!isPositiveInteger(a.startUnit) || !isPositiveInteger(a.unitHeight)) continue
        if (!isPositiveInteger(b.startUnit) || !isPositiveInteger(b.unitHeight)) continue
        const aEnd = a.startUnit! + a.unitHeight! - 1
        const bEnd = b.startUnit! + b.unitHeight! - 1
        if (a.startUnit! <= bEnd && b.startUnit! <= aEnd) {
          issues.push({ code: 'rack_mount_overlap', placementId: b.id })
        }
      }
    }
  }

  return issues
}
