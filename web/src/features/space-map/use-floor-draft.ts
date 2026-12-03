import type {
  SpaceMapFloor,
  SpaceMapFloorInput,
  SpaceMapFloorKind,
  SpaceMapPlacementInput,
  SpaceMapPlacementKind,
  SpaceMapSeatMapImportEnvelope,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useMutation } from '@tanstack/react-query'
import { useCallback, useState } from 'react'
import { ApiError } from '@/services/api-client'
import { spaceMapApi } from './api'
import { placementKindLabel, type Translate } from './labels'
import { validateFloorDraft, type FloorDraft, type FloorDraftIssue } from './validation'

function generateId(prefix: string) {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `${prefix}-${crypto.randomUUID().slice(0, 8)}`
  }
  return `${prefix}-${Date.now()}-${Math.random().toString(16).slice(2, 6)}`
}

export function createDraftFromFloor(floor: SpaceMapFloor): FloorDraft {
  return {
    id: floor.id,
    name: floor.name,
    kind: floor.kind,
    version: floor.version,
    width: floor.width,
    depth: floor.depth,
    placements: floor.placements.map((p) => ({
      id: p.id,
      label: p.label,
      kind: p.kind,
      x: p.x,
      y: p.y,
      ...(p.userId ? { userId: p.userId } : {}),
      ...(p.rackId ? { rackId: p.rackId } : {}),
      ...(p.rackUnits !== undefined ? { rackUnits: p.rackUnits } : {}),
      ...(p.startUnit !== undefined ? { startUnit: p.startUnit } : {}),
      ...(p.unitHeight !== undefined ? { unitHeight: p.unitHeight } : {}),
      ...(p.resourceKind ? { resourceKind: p.resourceKind } : {}),
      ...(p.resourceId ? { resourceId: p.resourceId } : {}),
    })),
  }
}

export function createDraftFromAIImport(
  imported: SpaceMapSeatMapImportEnvelope,
  existingFloor?: SpaceMapFloor,
): FloorDraft {
  const reuseExisting = existingFloor && existingFloor.kind === 'office'
  return {
    id: reuseExisting ? existingFloor.id : generateId('office'),
    name: imported.name.trim() || existingFloor?.name || 'Imported Office',
    kind: 'office',
    version: reuseExisting ? existingFloor.version : 0,
    width: imported.width,
    depth: imported.depth,
    placements: imported.placements,
  }
}

export function createEmptyMachineRoomDraft(name: string): FloorDraft {
  return {
    id: generateId('room'),
    name: name.trim() || '机房 1F',
    kind: 'machine_room',
    version: 0,
    width: 14,
    depth: 10,
    placements: [],
  }
}

export function useInteractiveFloorDraft({
  text,
  onSaved,
}: {
  text: Translate
  onSaved: (floor: SpaceMapFloor) => void
}) {
  const [draft, setDraft] = useState<FloorDraft>()
  const [past, setPast] = useState<FloorDraft[]>([])
  const [future, setFuture] = useState<FloorDraft[]>([])
  const [issues, setIssues] = useState<FloorDraftIssue[]>([])
  const [conflict, setConflict] = useState(false)
  const [aiSourceNote, setAiSourceNote] = useState<string>()

  const pushDraft = useCallback((updater: (current: FloorDraft) => FloorDraft) => {
    setDraft((current) => {
      if (!current) return current
      const next = updater(current)
      setPast((prev) => [...prev.slice(-29), current])
      setFuture([])
      setIssues([])
      return next
    })
  }, [])

  const startFromFloor = useCallback((floor: SpaceMapFloor) => {
    setDraft(createDraftFromFloor(floor))
    setPast([])
    setFuture([])
    setIssues([])
    setConflict(false)
    setAiSourceNote(undefined)
  }, [])

  const startFromAIImport = useCallback(
    (imported: SpaceMapSeatMapImportEnvelope, existingFloor?: SpaceMapFloor) => {
      setDraft(createDraftFromAIImport(imported, existingFloor))
      setPast([])
      setFuture([])
      setIssues([])
      setConflict(false)
      setAiSourceNote(
        imported.model
          ? text(
              `AI 模型 ${imported.model} 已生成 ${imported.placements.length} 个工位草稿，可直接在 3D 中拖拽微调后保存。`,
              `Generated ${imported.placements.length} seats with ${imported.model}. Drag to adjust in 3D before saving.`,
            )
          : text(
              `已生成 ${imported.placements.length} 个工位草稿，可直接在 3D 中拖拽微调后保存。`,
              `Generated ${imported.placements.length} seats. Drag to adjust in 3D before saving.`,
            ),
      )
    },
    [text],
  )

  const startNewFloor = useCallback((kind: SpaceMapFloorKind, name: string) => {
    setDraft(
      kind === 'machine_room'
        ? createEmptyMachineRoomDraft(name)
        : {
            id: generateId('office'),
            name: name.trim() || '办公区',
            kind: 'office',
            version: 0,
            width: 18,
            depth: 12,
            placements: [],
          },
    )
    setPast([])
    setFuture([])
    setIssues([])
    setConflict(false)
    setAiSourceNote(undefined)
  }, [])

  const cancel = useCallback(() => {
    setDraft(undefined)
    setPast([])
    setFuture([])
    setIssues([])
    setConflict(false)
    setAiSourceNote(undefined)
  }, [])

  const undo = useCallback(() => {
    setPast((prev) => {
      if (!prev.length || !draft) return prev
      const previous = prev[prev.length - 1]
      setFuture((f) => [draft, ...f.slice(0, 29)])
      setDraft(previous)
      setIssues([])
      return prev.slice(0, -1)
    })
  }, [draft])

  const redo = useCallback(() => {
    setFuture((prev) => {
      if (!prev.length || !draft) return prev
      const next = prev[0]
      setPast((p) => [...p.slice(-29), draft])
      setDraft(next)
      setIssues([])
      return prev.slice(1)
    })
  }, [draft])

  const placeAt = useCallback(
    (kind: SpaceMapPlacementKind, x: number, y: number): string | undefined => {
      if (!draft || draft.placements.length >= 500) return undefined
      const id = generateId(kind)
      const count = draft.placements.filter((item) => item.kind === kind).length + 1
      const placement: SpaceMapPlacementInput = {
        id,
        label: `${placementKindLabel(kind, text)} ${String(count).padStart(2, '0')}`,
        kind,
        x,
        y,
        ...(kind === 'rack' ? { rackUnits: 42 } : {}),
      }
      pushDraft((current) => ({
        ...current,
        placements: [...current.placements, placement],
      }))
      return id
    },
    [draft, pushDraft, text],
  )

  const movePlacement = useCallback(
    (id: string, x: number, y: number) => {
      pushDraft((current) => ({
        ...current,
        placements: current.placements.map((item) => {
          if (item.id === id) return { ...item, x, y }
          if (item.rackId === id) return { ...item, x, y }
          return item
        }),
      }))
    },
    [pushDraft],
  )

  const updatePlacement = useCallback(
    (id: string, patch: Partial<SpaceMapPlacementInput>) => {
      pushDraft((current) => ({
        ...current,
        placements: current.placements.map((item) => {
          if (item.id === id) return { ...item, ...patch }
          if (item.rackId === id && (patch.x !== undefined || patch.y !== undefined)) {
            return {
              ...item,
              x: patch.x ?? item.x,
              y: patch.y ?? item.y,
            }
          }
          return item
        }),
      }))
    },
    [pushDraft],
  )

  const addMountedAsset = useCallback(
    (asset: SpaceMapPlacementInput) => {
      pushDraft((current) => ({
        ...current,
        placements: [...current.placements, asset],
      }))
    },
    [pushDraft],
  )

  const removePlacement = useCallback(
    (id: string) => {
      pushDraft((current) => ({
        ...current,
        placements: current.placements.filter((item) => item.id !== id && item.rackId !== id),
      }))
    },
    [pushDraft],
  )

  const updateFloorMeta = useCallback(
    (patch: Partial<Pick<FloorDraft, 'name' | 'width' | 'depth'>>) => {
      pushDraft((current) => ({ ...current, ...patch }))
    },
    [pushDraft],
  )

  const saveMutation = useMutation({
    mutationFn: ({ floorId, input }: { floorId: string; input: SpaceMapFloorInput }) =>
      spaceMapApi.saveFloor(floorId, input),
    onSuccess: (envelope) => {
      setDraft(undefined)
      setPast([])
      setFuture([])
      setIssues([])
      setConflict(false)
      setAiSourceNote(undefined)
      onSaved(envelope.item)
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) {
        setConflict(true)
      }
    },
  })

  const save = useCallback(() => {
    if (!draft) return
    const found = validateFloorDraft(draft)
    if (found.length) {
      setIssues(found)
      return
    }
    setIssues([])
    setConflict(false)
    saveMutation.mutate({
      floorId: draft.id,
      input: {
        name: draft.name.trim(),
        kind: draft.kind,
        version: draft.version,
        width: draft.width,
        depth: draft.depth,
        placements: draft.placements,
      },
    })
  }, [draft, saveMutation])

  return {
    draft,
    active: Boolean(draft),
    canUndo: past.length > 0,
    canRedo: future.length > 0,
    issues,
    conflict,
    aiSourceNote,
    saving: saveMutation.isPending,
    saveError: saveMutation.isError && !conflict ? saveMutation.error : undefined,
    startFromFloor,
    startFromAIImport,
    startNewFloor,
    cancel,
    undo,
    redo,
    placeAt,
    movePlacement,
    updatePlacement,
    addMountedAsset,
    removePlacement,
    updateFloorMeta,
    save,
  }
}
