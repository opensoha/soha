import { describe, expect, it } from 'vitest'
import type { SpaceMapPlacementInput } from '@opensoha/contracts/gen/ts/sohaapi'
import { validateFloorDraft, type FloorDraft } from './validation'

function draft(placements: SpaceMapPlacementInput[]): FloorDraft {
  return {
    id: 'floor-1',
    name: 'Office',
    kind: 'office',
    version: 0,
    width: 20,
    depth: 15,
    placements,
  }
}

function codes(draftValue: FloorDraft) {
  return validateFloorDraft(draftValue).map((issue) => issue.code)
}

describe('validateFloorDraft', () => {
  it('accepts a coherent office layout', () => {
    const result = validateFloorDraft(
      draft([
        { id: 'rack-1', label: 'Rack A', kind: 'rack', x: 1, y: 1, rackUnits: 42 },
        {
          id: 'server-1',
          label: 'Server',
          kind: 'server',
          x: 1,
          y: 1,
          rackId: 'rack-1',
          startUnit: 1,
          unitHeight: 2,
          resourceKind: 'docker_host',
          resourceId: 'host-1',
        },
        { id: 'seat-1', label: 'Seat 1', kind: 'seat', x: 3, y: 4, userId: 'u-1' },
      ]),
    )
    expect(result).toEqual([])
  })

  it('rejects empty names, non-positive dimensions and negative coordinates', () => {
    const issueCodes = codes({
      ...draft([{ id: 'seat-1', label: ' ', kind: 'seat', x: -1, y: 2 }]),
      name: '   ',
      width: 0,
      depth: -3,
    })
    expect(issueCodes).toEqual(
      expect.arrayContaining(['name_required', 'dimensions_invalid', 'label_required', 'coordinates_invalid']),
    )
  })

  it('rejects duplicate seat people and people on non-seat placements', () => {
    const issueCodes = codes(
      draft([
        { id: 'seat-1', label: 'Seat 1', kind: 'seat', x: 1, y: 1, userId: 'u-1' },
        { id: 'seat-2', label: 'Seat 2', kind: 'seat', x: 2, y: 1, userId: 'u-1' },
        { id: 'server-1', label: 'Server', kind: 'server', x: 3, y: 1, userId: 'u-2' },
      ]),
    )
    expect(issueCodes).toContain('seat_person_duplicate')
    expect(issueCodes).toContain('person_only_for_seat')
  })

  it('enforces rack capacity, mount ranges and overlap checks', () => {
    const issueCodes = codes(
      draft([
        { id: 'rack-1', label: 'Rack', kind: 'rack', x: 1, y: 1, rackUnits: 10 },
        {
          id: 'server-1',
          label: 'Server 1',
          kind: 'server',
          x: 1,
          y: 1,
          rackId: 'rack-1',
          startUnit: 1,
          unitHeight: 4,
        },
        {
          id: 'server-2',
          label: 'Server 2',
          kind: 'server',
          x: 1,
          y: 1,
          rackId: 'rack-1',
          startUnit: 3,
          unitHeight: 2,
        },
        {
          id: 'server-3',
          label: 'Server 3',
          kind: 'server',
          x: 1,
          y: 1,
          rackId: 'rack-1',
          startUnit: 10,
          unitHeight: 3,
        },
        { id: 'server-4', label: 'Server 4', kind: 'server', x: 2, y: 2 },
        { id: 'switch-1', label: 'Switch', kind: 'switch', x: 3, y: 2, startUnit: 1, unitHeight: 1 },
      ]),
    )
    expect(issueCodes).toContain('rack_mount_overlap')
    expect(issueCodes).toContain('rack_mount_overflow')
    expect(issueCodes).toContain('rack_parent_required')
    expect(issueCodes).not.toContain('rack_mount_range_invalid')
  })

  it('rejects rack units outside 1..60', () => {
    expect(
      codes(draft([{ id: 'rack-1', label: 'Rack', kind: 'rack', x: 1, y: 1, rackUnits: 61 }])),
    ).toContain('rack_units_invalid')
    expect(
      codes(draft([{ id: 'rack-1', label: 'Rack', kind: 'rack', x: 1, y: 1, rackUnits: 0 }])),
    ).toContain('rack_units_invalid')
  })

  it('binds resources only to matching kinds and at most once', () => {
    const issueCodes = codes(
      draft([
        {
          id: 'server-1',
          label: 'Server',
          kind: 'server',
          x: 1,
          y: 1,
          resourceKind: 'docker_host',
          resourceId: 'host-1',
        },
        {
          id: 'server-2',
          label: 'Server 2',
          kind: 'server',
          x: 2,
          y: 1,
          resourceKind: 'docker_host',
          resourceId: 'host-1',
        },
        {
          id: 'switch-1',
          label: 'Switch',
          kind: 'switch',
          x: 3,
          y: 1,
          resourceKind: 'docker_host',
          resourceId: 'host-2',
        },
      ]),
    )
    expect(issueCodes).toContain('resource_duplicate')
    expect(issueCodes).toContain('resource_kind_invalid')
  })

  it('rejects layouts over the 500 placement limit', () => {
    const placements: SpaceMapPlacementInput[] = Array.from({ length: 501 }, (_value, index) => ({
      id: `seat-${index}`,
      label: `Seat ${index}`,
      kind: 'seat',
      x: index,
      y: index,
    }))
    expect(codes(draft(placements))).toContain('placements_limit')
  })
})
