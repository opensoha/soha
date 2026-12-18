import {
  BuildOutlined,
  CheckOutlined,
  CloseOutlined,
  DeleteOutlined,
  EditOutlined,
  InfoCircleOutlined,
  PlusOutlined,
  RedoOutlined,
  ReloadOutlined,
  RobotOutlined,
  SearchOutlined,
  SmileOutlined,
  UndoOutlined,
  UserOutlined,
} from '@ant-design/icons'
import type {
  SpaceMapActivityState,
  SpaceMapFloor,
  SpaceMapFloorKind,
  SpaceMapFloorSummary,
  SpaceMapPerson,
  SpaceMapPlacement,
  SpaceMapPlacementInput,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { keepPreviousData, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  App,
  Avatar,
  Button,
  Empty,
  Input,
  InputNumber,
  Select,
  Skeleton,
  Space,
  Spin,
  Tag,
  Typography,
} from 'antd'
import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { localeText, useI18n } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { AvatarCustomizerModal } from './avatar-customizer-modal'
import { FloorLayoutEditor } from './floor-layout-editor'
import {
  deriveDeviceTelemetry,
  deriveRackTelemetry,
  ratioColor,
  telemetryColor,
} from './rack-telemetry'
import {
  activityLabel,
  floorKindLabel,
  isRackMountedKind,
  placementKindLabel,
  resourceKindLabel,
  resourceLocationHref,
  type Translate,
} from './labels'
import { spaceMapKeys } from './keys'
import { getAllOfficeHQFloors, getEnterpriseHQFloors } from './office-building'
import { RackElevationPanel, drawToolsForFloorKind } from './rack-elevation-panel'
import { SPACE_OFFICE_PATH, spaceFloorPath } from './routes'
import { spaceMapQueries } from './queries'
import type { SceneDrawTool, ScenePlacement } from './scene'
import { SeatMapImportModal } from './seat-map-import-modal'
import { SeatShowcase } from './seat-showcase'
import { useInteractiveFloorDraft } from './use-floor-draft'
import './space-map.css'

const SpaceMapScene = lazy(() => import('./scene'))
const { Text } = Typography

const PLACEMENT_KINDS = ['seat', 'rack', 'server', 'switch', 'network_device'] as const

function moveListFocus(event: KeyboardEvent<HTMLButtonElement>, index: number, length: number) {
  const positions: Partial<Record<string, number>> = {
    ArrowDown: Math.min(index + 1, length - 1),
    ArrowUp: Math.max(index - 1, 0),
    Home: 0,
    End: length - 1,
  }
  const next = positions[event.key]
  if (next === undefined) return
  event.preventDefault()
  event.currentTarget.closest('ul')?.querySelectorAll('button').item(next)?.focus()
}

function ActivityTag({ activity, text }: { activity: SpaceMapActivityState; text: Translate }) {
  if (activity === 'active') return <Tag color="success">{activityLabel(activity, text)}</Tag>
  if (activity === 'inactive') return <Tag>{activityLabel(activity, text)}</Tag>
  return <Tag color="warning">{activityLabel(activity, text)}</Tag>
}

function emptyActivity(text: Translate) {
  return text('未分配', 'Unassigned')
}

export function PortalSpaceMapPage() {
  return <SpaceMapPage />
}

export function SpaceOfficePage() {
  return <SpaceMapPage scenario="office" />
}

export function SpaceMachineRoomPage() {
  return <SpaceMapPage scenario="machine_room" />
}

function SpaceMapPage({ scenario }: { scenario?: SpaceMapFloorKind }) {
  const { message } = App.useApp()
  const { localeCode } = useI18n()
  const text: Translate = useCallback((zh, en) => localeText(localeCode, zh, en), [localeCode])
  const queryClient = useQueryClient()
  const location = useLocation()
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const userId = useAuthStore((state) => state.user?.userId) ?? ''
  const permissionQuery = usePermissionSnapshot()
  const permission = readableQueryData(permissionQuery)?.data
  const canReadMachineRoom = hasPermission(permission, 'space_map.machine_room.view')
  const canUseAI = hasPermission(permission, 'observe.ai.chat')
  const canRead =
    hasPermission(permission, 'identity.portal.view') &&
    (scenario !== 'machine_room' || canReadMachineRoom)
  const routeFloorId = searchParams.get('floorId')?.trim() || undefined
  const routePlacementId = searchParams.get('placementId')?.trim() || undefined

  const [searchText, setSearchText] = useState('')
  const [committedSearch, setCommittedSearch] = useState('')
  const [selectedId, setSelectedId] = useState<string>()
  const [focusRequest, setFocusRequest] = useState(0)
  const [selectionNotice, setSelectionNotice] = useState<string>()
  const [editor, setEditor] = useState<{ mode: 'create' | 'edit'; nonce: number }>()
  const [importModalOpen, setImportModalOpen] = useState(false)
  const [avatarModalOpen, setAvatarModalOpen] = useState(false)
  const [compactDetails, setCompactDetails] = useState(false)
  const [detailsOpen, setDetailsOpen] = useState(false)
  const pageRef = useRef<HTMLDivElement>(null)
  const [officeViewScope, setOfficeViewScope] = useState<'building' | 'floor'>(() =>
    routeFloorId ? 'floor' : 'building',
  )
  const [drawTool, setDrawTool] = useState<SceneDrawTool>('select')
  const [snapStep, setSnapStep] = useState<number>(0.5)
  const appliedRoute = useRef('')

  const setLocation = useCallback(
    (next: { floorId?: string; placementId?: string }, pathname = location.pathname) => {
      const params = new URLSearchParams(searchParams)
      if ('floorId' in next) {
        if (next.floorId) params.set('floorId', next.floorId)
        else params.delete('floorId')
      }
      if ('placementId' in next) {
        if (next.placementId) params.set('placementId', next.placementId)
        else params.delete('placementId')
      }
      navigate({ pathname, search: params.toString(), hash: location.hash }, { replace: true })
    },
    [location.hash, location.pathname, navigate, searchParams],
  )

  const floorsQuery = useQuery(spaceMapQueries.floors(userId, canRead))
  const floorsData = readableQueryData(floorsQuery)
  const floors = floorsData?.floors ?? []
  const canManage = floorsData?.canManage ?? false
  const canViewMachineRoom = canReadMachineRoom && Boolean(floorsData?.canViewMachineRoom)
  const floorsDenied = queryAccessDenied(floorsQuery)
  const floorsFailed = floorsQuery.isError && !floorsDenied

  const scenarioFloors = floors.filter(
    (floor) => floor.kind === scenario && (floor.kind !== 'machine_room' || canViewMachineRoom),
  )
  const routeFloor = scenarioFloors.find((floor) => floor.id === routeFloorId)
  const selectedFloorId = routeFloorId ? routeFloor?.id : scenarioFloors[0]?.id
  const routeFloorUnknown = Boolean(routeFloorId) && floorsQuery.isSuccess && !routeFloor

  const floorQuery = useQuery({
    ...spaceMapQueries.floor(
      userId,
      selectedFloorId ?? '',
      canRead && Boolean(selectedFloorId) && !routeFloorUnknown,
    ),
    // Keep previous floor mounted while switching 1F/2F/3F so WebGL Canvas never unmounts!
    placeholderData: keepPreviousData,
  })
  const floorEnvelope = floorQuery.isError ? undefined : readableQueryData(floorQuery)
  const floor = floorEnvelope?.item
  const floorDenied = queryAccessDenied(floorQuery)

  const handleSavedFloor = useCallback(
    (saved: SpaceMapFloor) => {
      message.success(text('空间地图布局已保存。', 'Space map layout saved.'))
      setLocation({ floorId: saved.id, placementId: undefined }, spaceFloorPath(saved.kind))
      void queryClient.invalidateQueries({ queryKey: spaceMapKeys.floors(userId) })
      void queryClient.invalidateQueries({ queryKey: spaceMapKeys.floor(userId, saved.id) })
    },
    [message, queryClient, setLocation, text, userId],
  )

  const draw = useInteractiveFloorDraft({
    text,
    onSaved: handleSavedFloor,
  })

  const activeFloor = useMemo<SpaceMapFloor | undefined>(() => {
    if (draw.draft) {
      return {
        id: draw.draft.id,
        name: draw.draft.name,
        kind: draw.draft.kind,
        version: draw.draft.version,
        width: draw.draft.width,
        depth: draw.draft.depth,
        placements: draw.draft.placements,
        people: floor?.id === draw.draft.id ? floor.people : [],
      }
    }
    return floor
  }, [draw.draft, floor])

  useEffect(() => {
    const node = pageRef.current
    if (!node || typeof ResizeObserver === 'undefined') return undefined
    const syncCompact = (width: number) => {
      if (width <= 0) return
      const nextCompact = width <= 960
      setCompactDetails(nextCompact)
      if (!nextCompact) setDetailsOpen(false)
    }
    syncCompact(node.getBoundingClientRect().width)
    const observer = new ResizeObserver((entries) => {
      for (const entry of entries) {
        syncCompact(entry.contentRect.width)
      }
    })
    observer.observe(node)
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    const timer = window.setTimeout(() => setCommittedSearch(searchText.trim()), 350)
    return () => window.clearTimeout(timer)
  }, [searchText])

  useEffect(() => {
    const onVisibility = () => {
      if (document.visibilityState !== 'visible') return
      void queryClient.invalidateQueries({ queryKey: spaceMapKeys.all })
    }
    document.addEventListener('visibilitychange', onVisibility)
    return () => document.removeEventListener('visibilitychange', onVisibility)
  }, [queryClient])

  useEffect(() => {
    if (!floor) {
      setSelectedId(undefined)
      return
    }
    const key = `${floor.id}:${routePlacementId ?? ''}`
    if (appliedRoute.current === key) return
    appliedRoute.current = key
    if (!routePlacementId) {
      setSelectedId(undefined)
      return
    }
    if (!floor.placements.some((placement) => placement.id === routePlacementId)) {
      setSelectedId(undefined)
      setSelectionNotice(
        text(
          '链接中的位置不存在，或你无权查看该位置。',
          'The linked placement does not exist or you cannot view it.',
        ),
      )
      setLocation({ placementId: undefined })
      return
    }
    setSelectedId(routePlacementId)
    setSelectionNotice(undefined)
    setFocusRequest((current) => current + 1)
  }, [floor, routePlacementId, setLocation, text])

  useEffect(() => {
    if (draw.active) return
    if (!floor || !selectedId) return
    if (floor.placements.some((placement) => placement.id === selectedId)) return
    setSelectedId(undefined)
    setSelectionNotice(
      text('所选位置已被移除或不再可见。', 'The selected placement was removed or is no longer visible.'),
    )
    setLocation({ placementId: undefined })
  }, [draw.active, floor, selectedId, setLocation, text])

  const peopleById = useMemo(() => {
    const map = new Map<string, SpaceMapPerson>()
    for (const person of activeFloor?.people ?? []) map.set(person.userId, person)
    return map
  }, [activeFloor?.people])

  const scenePlacements = useMemo<ScenePlacement[]>(
    () =>
      (activeFloor?.placements ?? []).map((placement) => {
        const person = placement.userId ? peopleById.get(placement.userId) : undefined
        return {
          id: placement.id,
          label: placement.label,
          kind: placement.kind,
          x: placement.x,
          y: placement.y,
          ...(placement.userId ? { userId: placement.userId } : {}),
          ...(person?.displayName ? { personName: person.displayName } : {}),
          ...(placement.rackId ? { rackId: placement.rackId } : {}),
          ...(placement.rackUnits !== undefined ? { rackUnits: placement.rackUnits } : {}),
          ...(placement.startUnit !== undefined ? { startUnit: placement.startUnit } : {}),
          ...(placement.unitHeight !== undefined ? { unitHeight: placement.unitHeight } : {}),
          ...(placement.userId ? { activity: person?.activity ?? 'unknown' } : {}),
        }
      }),
    [activeFloor?.placements, peopleById],
  )

  const keyword = searchText.trim().toLocaleLowerCase()
  const filteredPlacements = useMemo(() => {
    const placements = activeFloor?.placements ?? []
    if (!keyword) return placements
    return placements.filter((placement) => {
      const person = placement.userId ? peopleById.get(placement.userId) : undefined
      return [
        placement.label,
        placement.kind,
        placementKindLabel(placement.kind, text),
        person?.displayName,
        person?.userId,
      ].some((value) => value?.toLocaleLowerCase().includes(keyword))
    })
  }, [activeFloor?.placements, keyword, peopleById, text])

  const otherOfficeFloors = useMemo(
    () => floors.filter((item) => item.kind === 'office' && item.id !== floor?.id),
    [floors, floor?.id],
  )
  const lookupQueries = useQueries({
    queries: otherOfficeFloors.map((item) =>
      spaceMapQueries.floorForLookup(
        userId,
        item.id,
        canRead && Boolean(committedSearch) && Boolean(floor),
      ),
    ),
  })
  const crossFloorMatches = useMemo(() => {
    if (!committedSearch) return []
    const term = committedSearch.toLocaleLowerCase()
    const matches: Array<{
      floor: SpaceMapFloorSummary
      placement: SpaceMapPlacement
      personName?: string
    }> = []
    lookupQueries.forEach((query, index) => {
      const item = query.isError ? undefined : readableQueryData(query)?.item
      const summary = otherOfficeFloors[index]
      if (!item || !summary) return
      const people = new Map(item.people.map((person) => [person.userId, person]))
      for (const placement of item.placements) {
        const person = placement.userId ? people.get(placement.userId) : undefined
        const haystack = [placement.label, person?.displayName, person?.userId]
          .filter(Boolean)
          .join(' ')
          .toLocaleLowerCase()
        if (haystack.includes(term)) {
          matches.push({ floor: summary, placement, personName: person?.displayName })
        }
      }
    })
    return matches.slice(0, 30)
  }, [committedSearch, lookupQueries, otherOfficeFloors])
  const crossFloorPending = lookupQueries.some((query) => query.isLoading)

  const selectedPlacement = activeFloor?.placements.find((placement) => placement.id === selectedId)
  const selectedDraftPlacement = draw.draft?.placements.find((placement) => placement.id === selectedId)
  const selectedPerson = selectedPlacement?.userId
    ? peopleById.get(selectedPlacement.userId)
    : undefined
  const rackParent =
    selectedPlacement?.rackId && activeFloor
      ? activeFloor.placements.find((placement) => placement.id === selectedPlacement.rackId)
      : undefined
  const selectedDraftRack =
    draw.draft && selectedDraftPlacement
      ? selectedDraftPlacement.kind === 'rack'
        ? selectedDraftPlacement
        : selectedDraftPlacement.rackId
          ? draw.draft.placements.find(
              (item) => item.id === selectedDraftPlacement.rackId && item.kind === 'rack',
            )
          : undefined
      : undefined

  function openEditor(mode: 'create' | 'edit') {
    setDetailsOpen(false)
    setEditor({ mode, nonce: Date.now() })
  }

  function selectFloor(floorId: string) {
    if (draw.active) draw.cancel()
    setDetailsOpen(false)
    setOfficeViewScope('floor')
    setSelectionNotice(undefined)
    setLocation({ floorId, placementId: undefined })
  }

  function selectPlacement(placementId: string) {
    setSelectionNotice(undefined)
    if (compactDetails && !editor) {
      setDetailsOpen(true)
    }
    if (draw.active) {
      setSelectedId(placementId)
      return
    }
    setLocation({ floorId: floor?.id, placementId })
  }

  function enterDrawMode() {
    if (floor) {
      draw.startFromFloor(floor)
      setDrawTool(floor.kind === 'machine_room' ? 'rack' : 'select')
    } else if (scenario) {
      draw.startNewFloor(
        scenario,
        scenario === 'machine_room' ? text('新建机房', 'New Machine Room') : text('新建办公区', 'New Office'),
      )
      setDrawTool(scenario === 'machine_room' ? 'rack' : 'seat')
    }
  }

  if (!scenario && canRead && (!routeFloorId || floorsQuery.isSuccess)) {
    const legacyFloor = floors.find((floor) => floor.id === routeFloorId)
    const pathname =
      legacyFloor?.kind === 'machine_room' && canViewMachineRoom
        ? spaceFloorPath(legacyFloor.kind)
        : SPACE_OFFICE_PATH
    return <Navigate replace to={{ pathname, search: location.search, hash: location.hash }} />
  }

  const floorSelector = (
    <Select
      aria-label={text('选择楼层', 'Select floor')}
      className="soha-space-map-floor-select"
      loading={floorsQuery.isLoading}
      options={scenarioFloors.map((item) => ({ value: item.id, label: item.name }))}
      placeholder={text('选择楼层', 'Select floor')}
      value={selectedFloorId}
      onChange={selectFloor}
    />
  )

  const headerActions = (
    <div className="soha-space-map-toolbar__actions">
      {scenario !== 'machine_room' && !draw.active && userId ? (
        <Button
          icon={<SmileOutlined />}
          onClick={() => setAvatarModalOpen(true)}
        >
          {text('形象', 'Avatar')}
        </Button>
      ) : null}
      {compactDetails && !editor && Boolean(activeFloor) ? (
        <Button
          aria-pressed={detailsOpen}
          icon={<InfoCircleOutlined />}
          onClick={() => setDetailsOpen((current) => !current)}
        >
          {text('详情', 'Details')}
        </Button>
      ) : null}
      <Button
        aria-label={text('刷新空间地图', 'Refresh space map')}
        title={text('刷新空间地图', 'Refresh space map')}
        disabled={draw.active}
        icon={<ReloadOutlined />}
        loading={floorsQuery.isFetching || floorQuery.isFetching}
        onClick={() => {
          void floorsQuery.refetch()
          if (selectedFloorId) void floorQuery.refetch()
        }}
      />
      {canManage ? (
        <>
          {scenario !== 'machine_room' && canUseAI && !draw.active ? (
            <Button
              icon={<RobotOutlined />}
              type="primary"
              onClick={() => setImportModalOpen(true)}
            >
              {text('AI 导入', 'AI Import')}
            </Button>
          ) : null}
          {!draw.active ? (
            <Button
              icon={<BuildOutlined />}
              type={scenario === 'machine_room' ? 'primary' : 'default'}
              onClick={enterDrawMode}
            >
              {text('3D 绘制', '3D Draw')}
            </Button>
          ) : null}
          <Button
            disabled={draw.active}
            icon={<PlusOutlined />}
            onClick={() => openEditor('create')}
          >
            {text('新增', 'New')}
          </Button>
          <Button
            disabled={!floor || draw.active}
            icon={<EditOutlined />}
            onClick={() => openEditor('edit')}
          >
            {text('编辑', 'Edit')}
          </Button>
        </>
      ) : null}
    </div>
  )

  const detailsContent = activeFloor ? (
    draw.active && draw.draft ? (
      <DrawInspectorPanel
        draftPlacements={draw.draft.placements}
        floor={activeFloor}
        selected={selectedDraftPlacement}
        selectedRack={selectedDraftRack}
        text={text}
        onMountAsset={(asset) => {
          draw.addMountedAsset(asset)
          setSelectedId(asset.id)
        }}
        onRemove={(id) => {
          draw.removePlacement(id)
          if (selectedId === id) setSelectedId(undefined)
        }}
        onSelect={setSelectedId}
        onUpdate={draw.updatePlacement}
      />
    ) : selectedPlacement ? (
      <SelectedPlacementDetails
        floor={activeFloor}
        peopleById={peopleById}
        person={selectedPerson}
        placement={selectedPlacement}
        rackParent={rackParent}
        text={text}
        userId={userId}
        onSelectPlacement={selectPlacement}
      />
    ) : (
      <FloorSummary floor={activeFloor} text={text} />
    )
  ) : null

  return (
    <div ref={pageRef} className="soha-page soha-space-map-page">
      <ReadFeedback
        query={floorsQuery}
        canRead={canRead}
        label={text('空间地图楼层', 'Space map floors')}
      />
      <ReadFeedback
        query={floorQuery}
        canRead={Boolean(selectedFloorId) && !routeFloorUnknown}
        label={text('楼层布局', 'Floor layout')}
      />

      {!canRead ? (
        permissionQuery.isPending ? (
          <div className="soha-space-map-loading" role="status" aria-busy="true">
            <Spin size="small" /> {text('正在检查门户权限', 'Checking portal permissions')}
          </div>
        ) : (
          <ContextFeedback
            type={permissionQuery.isError ? 'error' : 'warning'}
            showIcon
            title={
              permissionQuery.isError
                ? text('门户权限读取失败', 'Could not read portal permissions')
                : text('无法访问空间地图', 'Space map unavailable')
            }
            description={
              permissionQuery.isError
                ? permissionQuery.error?.message
                : scenario === 'machine_room'
                  ? text(
                      '需要组织门户访问权限和机房查看权限。',
                      'Organization portal access and machine-room view permission are required.',
                    )
                  : text(
                      '需要组织门户访问权限（identity.portal.view）。',
                      'Organization portal access (identity.portal.view) is required.',
                    )
            }
          />
        )
      ) : floorsQuery.isLoading ? (
        <div className="soha-space-map-loading" aria-busy="true">
          <Skeleton active paragraph={{ rows: 6 }} />
        </div>
      ) : floorsDenied ? (
        <ContextFeedback
          type="error"
          showIcon
          title={text('无法访问空间地图', 'Space map unavailable')}
          description={text(
            '需要组织门户访问权限（identity.portal.view）。',
            'Organization portal access (identity.portal.view) is required.',
          )}
        />
      ) : floorsFailed ? (
        <ContextFeedback
          type="error"
          showIcon
          title={text('无法加载楼层列表', 'Could not load floors')}
          description={floorsQuery.error?.message}
          action={<Button onClick={() => void floorsQuery.refetch()}>{text('重试', 'Retry')}</Button>}
        />
      ) : (
        <>
          <div className="soha-space-map-toolbar">
            {floorSelector}
            <Input
              allowClear
              aria-label={text('筛选位置或人员', 'Filter placements or people')}
              className="soha-space-map-search"
              placeholder={text('筛选工位、设备或人员', 'Filter seats, devices or people')}
              prefix={<SearchOutlined />}
              value={searchText}
              onChange={(event) => setSearchText(event.target.value)}
            />
            {headerActions}
          </div>

          {routeFloorUnknown && !draw.active ? (
            <ContextFeedback
              type="warning"
              showIcon
              title={text('无法打开该楼层', 'Floor unavailable')}
              description={text(
                '链接中的楼层不存在，或你的账号无权查看该楼层（机房需要单独授权）。',
                'The linked floor does not exist, or your account cannot view it (machine rooms need a separate grant).',
              )}
              action={
                <Button
                  onClick={() => {
                    setLocation({ floorId: undefined, placementId: undefined })
                  }}
                >
                  {text('返回可用楼层', 'Go to available floors')}
                </Button>
              }
            />
          ) : !floors.length && !draw.active ? (
            <div className="soha-space-map-empty">
              <Empty
                description={text(
                  '还没有任何楼层。管理员可以先创建办公区或机房。',
                  'No floors yet. An administrator can create an office or machine room.',
                )}
              >
                {canManage ? (
                  <Space wrap>
                    {scenario !== 'machine_room' ? (
                      canUseAI ? (
                        <Button
                          icon={<RobotOutlined />}
                          type="primary"
                          onClick={() => setImportModalOpen(true)}
                        >
                          {text('AI 导入座位图', 'AI Import Seat Map')}
                        </Button>
                      ) : null
                    ) : (
                      <Button
                        icon={<BuildOutlined />}
                        type="primary"
                        onClick={enterDrawMode}
                      >
                        {text('3D 绘制第一个机房', 'Draw First Machine Room')}
                      </Button>
                    )}
                    <Button
                      icon={<PlusOutlined />}
                      onClick={() => openEditor('create')}
                    >
                      {text('创建第一个楼层', 'Create the first floor')}
                    </Button>
                  </Space>
                ) : null}
              </Empty>
            </div>
          ) : !selectedFloorId && !draw.active ? (
            <div className="soha-space-map-empty">
              <Empty
                description={text(
                  '该区域还没有楼层。',
                  'This area does not have any floors yet.',
                )}
              >
                {canManage ? (
                  <Space wrap>
                    {scenario !== 'machine_room' ? (
                      canUseAI ? (
                        <Button
                          icon={<RobotOutlined />}
                          type="primary"
                          onClick={() => setImportModalOpen(true)}
                        >
                          {text('AI 导入座位图', 'AI Import Seat Map')}
                        </Button>
                      ) : null
                    ) : (
                      <Button
                        icon={<BuildOutlined />}
                        type="primary"
                        onClick={enterDrawMode}
                      >
                        {text('3D 绘制机房', 'Draw Machine Room')}
                      </Button>
                    )}
                    <Button
                      icon={<PlusOutlined />}
                      onClick={() => openEditor('create')}
                    >
                      {text('新增楼层', 'Create floor')}
                    </Button>
                  </Space>
                ) : null}
              </Empty>
            </div>
          ) : floorQuery.isLoading && !draw.active ? (
            <div className="soha-space-map-loading" aria-busy="true">
              <Skeleton active paragraph={{ rows: 8 }} />
            </div>
          ) : (floorQuery.isError || !activeFloor) && !draw.active ? (
            <ContextFeedback
              type="error"
              showIcon
              title={
                floorDenied
                  ? text('无权查看该楼层', 'You cannot view this floor')
                  : text('无法加载楼层布局', 'Could not load the floor layout')
              }
              description={
                floorDenied
                  ? text(
                      '机房楼层需要 space_map.machine_room.view 权限，管理布局权限不会自动授予该权限。',
                      'Machine-room floors require space_map.machine_room.view; layout management does not grant it.',
                    )
                  : floorQuery.error?.message
              }
              action={
                <Space>
                  <Button onClick={() => void floorQuery.refetch()}>{text('重试', 'Retry')}</Button>
                  {floorDenied ? (
                    <Button
                      onClick={() => {
                        const next = floors.find((item) => item.kind === 'office')
                        setLocation({ floorId: next?.id, placementId: undefined }, SPACE_OFFICE_PATH)
                      }}
                    >
                      {text('返回办公区', 'Back to office')}
                    </Button>
                  ) : null}
                </Space>
              }
            />
          ) : activeFloor ? (
            <>
              {selectionNotice ? (
                <ContextFeedback
                  type="warning"
                  showIcon
                  title={text('位置不可用', 'Placement unavailable')}
                  description={selectionNotice}
                  closable
                  onClose={() => setSelectionNotice(undefined)}
                />
              ) : null}

              {draw.active && draw.draft ? (
                <div className="soha-space-map-drawbar" role="region" aria-label={text('3D 布局绘制工具栏', '3D layout drawing bar')}>
                  <div className="soha-space-map-drawbar__row">
                    <div className="soha-space-map-drawbar__tools">
                      <Tag color="blue">
                        {draw.draft.kind === 'machine_room'
                          ? text('机房绘制模式', 'Machine Room Draw')
                          : text('办公区 3D 图层草稿', 'Office 3D Draft')}
                      </Tag>
                      <Button
                        size="small"
                        type={drawTool === 'select' ? 'primary' : 'default'}
                        onClick={() => setDrawTool('select')}
                      >
                        {text('选择 / 拖拽', 'Select / Drag')}
                      </Button>
                      {drawToolsForFloorKind(draw.draft.kind).map((kind) => (
                        <Button
                          key={kind}
                          size="small"
                          type={drawTool === kind ? 'primary' : 'default'}
                          onClick={() => setDrawTool(kind)}
                        >
                          + {placementKindLabel(kind, text)}
                        </Button>
                      ))}
                    </div>

                    <div className="soha-space-map-drawbar__actions">
                      <Space size={6} wrap>
                        <Input
                          size="small"
                          style={{ width: 140 }}
                          aria-label={text('楼层名称', 'Floor name')}
                          value={draw.draft.name}
                          onChange={(e) => draw.updateFloorMeta({ name: e.target.value })}
                        />
                        <InputNumber
                          size="small"
                          min={2}
                          max={500}
                          step={1}
                          prefix={text('宽', 'W')}
                          suffix="m"
                          style={{ width: 100 }}
                          value={draw.draft.width}
                          onChange={(v) => draw.updateFloorMeta({ width: Number(v ?? draw.draft?.width ?? 14) })}
                        />
                        <InputNumber
                          size="small"
                          min={2}
                          max={500}
                          step={1}
                          prefix={text('深', 'D')}
                          suffix="m"
                          style={{ width: 100 }}
                          value={draw.draft.depth}
                          onChange={(v) => draw.updateFloorMeta({ depth: Number(v ?? draw.draft?.depth ?? 10) })}
                        />
                        <Select<number>
                          size="small"
                          style={{ width: 96 }}
                          aria-label={text('吸附网格', 'Grid snap')}
                          value={snapStep}
                          options={[
                            { value: 0.25, label: '0.25m' },
                            { value: 0.5, label: '0.5m' },
                            { value: 1, label: '1.0m' },
                          ]}
                          onChange={setSnapStep}
                        />
                        <Button
                          size="small"
                          icon={<UndoOutlined />}
                          disabled={!draw.canUndo}
                          aria-label={text('撤销', 'Undo')}
                          onClick={draw.undo}
                        />
                        <Button
                          size="small"
                          icon={<RedoOutlined />}
                          disabled={!draw.canRedo}
                          aria-label={text('重做', 'Redo')}
                          onClick={draw.redo}
                        />
                        <Button
                          size="small"
                          icon={<CloseOutlined />}
                          onClick={draw.cancel}
                        >
                          {text('退出绘制', 'Cancel')}
                        </Button>
                        <Button
                          size="small"
                          type="primary"
                          icon={<CheckOutlined />}
                          loading={draw.saving}
                          onClick={draw.save}
                        >
                          {text('保存布局', 'Save layout')}
                        </Button>
                      </Space>
                    </div>
                  </div>
                  {draw.aiSourceNote ? (
                    <Text type="secondary" style={{ fontSize: 12 }}>
                      {draw.aiSourceNote}
                    </Text>
                  ) : null}
                  {draw.conflict ? (
                    <ContextFeedback
                      type="warning"
                      showIcon
                      title={text('布局版本冲突（409）', 'Layout version conflict (409)')}
                      description={text(
                        '楼层已被其他人更新，或存在人员/机柜/资源冲突。请调整或退出后刷新重试。',
                        'This floor changed elsewhere or has a seat/rack/resource conflict. Review and retry.',
                      )}
                    />
                  ) : null}
                  {draw.saveError ? (
                    <ContextFeedback
                      type="error"
                      showIcon
                      title={text('保存布局失败', 'Failed to save layout')}
                      description={draw.saveError.message}
                    />
                  ) : null}
                  {draw.issues.length ? (
                    <ContextFeedback
                      type="error"
                      showIcon
                      title={text(`草稿存在 ${draw.issues.length} 项校验问题，请修正后再保存。`, `${draw.issues.length} validation issue(s) found before saving.`)}
                    />
                  ) : null}
                </div>
              ) : null}

              <div className="soha-space-map-workspace">
                <aside className="soha-space-map-list-panel" aria-label={text('楼层位置列表', 'Floor placements')}>
                  <div className="soha-space-map-section-heading">
                    <h2>{activeFloor.name}</h2>
                    <Text type="secondary">
                      {floorKindLabel(activeFloor.kind, text)} · {activeFloor.width} × {activeFloor.depth} m
                    </Text>
                  </div>
                  {filteredPlacements.length ? (
                    <ul className="soha-space-map-placement-list">
                      {filteredPlacements.map((placement, index) => {
                        const person = placement.userId
                          ? peopleById.get(placement.userId)
                          : undefined
                        const activity = person?.activity ?? (placement.userId ? 'unknown' : undefined)
                        return (
                          <li key={placement.id}>
                            <button
                              aria-pressed={placement.id === selectedId}
                              className={`soha-space-map-placement${
                                placement.id === selectedId ? ' is-selected' : ''
                              }`}
                              type="button"
                              onClick={() => selectPlacement(placement.id)}
                              onKeyDown={(event) =>
                                moveListFocus(event, index, filteredPlacements.length)
                              }
                            >
                              <span className="soha-space-map-placement-main">
                                <span className="soha-space-map-placement-title">
                                  {placement.label}
                                </span>
                                <Tag>{placementKindLabel(placement.kind, text)}</Tag>
                              </span>
                              <span className="soha-space-map-placement-meta">
                                {person ? (
                                  <span>{person.displayName}</span>
                                ) : placement.userId ? (
                                  <span>{text('人员不可见', 'Person not visible')}</span>
                                ) : (
                                  <span>{emptyActivity(text)}</span>
                                )}
                                {activity ? <ActivityTag activity={activity} text={text} /> : null}
                                <span className="soha-space-map-coordinates">
                                  {placement.rackId
                                    ? `U ${placement.startUnit ?? '-'} · ${placement.unitHeight ?? '-'}U`
                                    : `${placement.x} × ${placement.y} m`}
                                </span>
                              </span>
                            </button>
                          </li>
                        )
                      })}
                    </ul>
                  ) : (
                    <Empty
                      description={
                        keyword
                          ? text('当前楼层没有匹配的位置。', 'No placements match on this floor.')
                          : text('该楼层还没有位置。', 'This floor has no placements yet.')
                      }
                      image={Empty.PRESENTED_IMAGE_SIMPLE}
                    />
                  )}
                  {committedSearch && !draw.active ? (
                    <section
                      className="soha-space-map-cross-floor"
                      aria-labelledby="space-map-cross-floor-title"
                    >
                      <h3 id="space-map-cross-floor-title">{text('其他办公楼层', 'Other office floors')}</h3>
                      {crossFloorPending ? <Spin size="small" /> : null}
                      {crossFloorMatches.length ? (
                        <ul>
                          {crossFloorMatches.map((match) => (
                            <li key={`${match.floor.id}:${match.placement.id}`}>
                              <button
                                type="button"
                                onClick={() =>
                                  setLocation(
                                    { floorId: match.floor.id, placementId: match.placement.id },
                                    SPACE_OFFICE_PATH,
                                  )
                                }
                              >
                                <span>{match.floor.name}</span>
                                <span>
                                  {match.personName ?? match.placement.label} ·{' '}
                                  {match.placement.label}
                                </span>
                              </button>
                            </li>
                          ))}
                        </ul>
                      ) : !crossFloorPending ? (
                        <Text type="secondary">
                          {text(
                            '其他办公楼层没有匹配的人员或位置。',
                            'No matching people or placements on other office floors.',
                          )}
                        </Text>
                      ) : null}
                    </section>
                  ) : null}
                </aside>

                <div className="soha-space-map-stage">
                  <Suspense
                    fallback={
                      <div className="soha-space-map-scene-loading">
                        <Spin />
                      </div>
                    }
                  >
                    <SpaceMapScene
                      activeTool={drawTool}
                      buildingFloors={
                        activeFloor.kind === 'office' && scenarioFloors.length >= 2
                          ? scenarioFloors.some((f) => f.id === 'hq-12f')
                            ? getAllOfficeHQFloors()
                            : getEnterpriseHQFloors()
                          : undefined
                      }
                      currentUserId={userId}
                      depth={activeFloor.depth}
                      drawMode={draw.active}
                      floorId={activeFloor.id}
                      floorKind={activeFloor.kind}
                      focusRequest={focusRequest}
                      placements={scenePlacements}
                      selectedId={selectedId}
                      snapStep={snapStep}
                      viewScope={officeViewScope}
                      width={activeFloor.width}
                      onClearSelection={() => {
                        setDetailsOpen(false)
                        setSelectedId(undefined)
                      }}
                      onMovePlacement={draw.movePlacement}
                      onPlaceAt={(x, y) => {
                        if (drawTool === 'select') return
                        const newId = draw.placeAt(drawTool, x, y)
                        if (newId) setSelectedId(newId)
                      }}
                      onSelect={selectPlacement}
                      onSelectFloor={(nextId) => {
                        setDetailsOpen(false)
                        setOfficeViewScope('floor')
                        setSelectedId(undefined)
                        setLocation({ floorId: nextId, placementId: undefined })
                      }}
                      onViewScopeChange={setOfficeViewScope}
                    />
                  </Suspense>
                </div>

                <aside className="soha-space-map-details" aria-label={text('位置详情', 'Placement details')}>
                  {compactDetails ? null : detailsContent}
                </aside>
              </div>
            </>
          ) : null}
        </>
      )}

      {editor ? (
        <FloorLayoutEditor
          key={`${editor.mode}:${floor?.id ?? 'new'}:${editor.nonce}`}
          canViewMachineRoom={canViewMachineRoom}
          floor={editor.mode === 'edit' ? floorEnvelope?.item : undefined}
          mode={editor.mode}
          open
          userId={userId}
          onClose={() => setEditor(undefined)}
          onSaved={(saved) => {
            setEditor(undefined)
            setLocation({ floorId: saved.id, placementId: undefined }, spaceFloorPath(saved.kind))
            void queryClient.invalidateQueries({ queryKey: spaceMapKeys.floors(userId) })
            void queryClient.invalidateQueries({ queryKey: spaceMapKeys.floor(userId, saved.id) })
          }}
        />
      ) : null}

      <SplitInspector
        ariaLabel={text('位置详情', 'Placement details')}
        dataTestId="space-map-details-inspector"
        destroyOnHidden
        open={compactDetails && !editor && detailsOpen && Boolean(activeFloor)}
        title={
          draw.active
            ? text('绘制助手', 'Draw Inspector')
            : selectedPlacement
              ? selectedPlacement.label
              : activeFloor?.name ?? text('楼层概览', 'Floor overview')
        }
        width={400}
        onClose={() => setDetailsOpen(false)}
      >
        {detailsContent}
      </SplitInspector>

      <SeatMapImportModal
        open={importModalOpen}
        defaultFloorName={floor?.kind === 'office' ? floor.name : undefined}
        defaultWidth={floor?.kind === 'office' ? floor.width : undefined}
        defaultDepth={floor?.kind === 'office' ? floor.depth : undefined}
        onClose={() => setImportModalOpen(false)}
        onApplyDraft={(result) => {
          draw.startFromAIImport(result, floor)
          setDrawTool('select')
          setSelectedId(result.placements[0]?.id)
        }}
      />

      {userId ? (
        <AvatarCustomizerModal
          open={avatarModalOpen}
          userId={userId}
          displayName={peopleById.get(userId)?.displayName}
          canUseAI={canUseAI}
          onClose={() => setAvatarModalOpen(false)}
        />
      ) : null}
    </div>
  )
}

function DrawInspectorPanel({
  floor,
  draftPlacements,
  selected,
  selectedRack,
  text,
  onSelect,
  onUpdate,
  onRemove,
  onMountAsset,
}: {
  floor: SpaceMapFloor
  draftPlacements: SpaceMapPlacementInput[]
  selected?: SpaceMapPlacementInput
  selectedRack?: SpaceMapPlacementInput
  text: Translate
  onSelect: (id: string) => void
  onUpdate: (id: string, patch: Partial<SpaceMapPlacementInput>) => void
  onRemove: (id: string) => void
  onMountAsset: (asset: SpaceMapPlacementInput) => void
}) {
  if (!selected) {
    return (
      <div className="soha-space-map-detail-stack">
        <div className="soha-space-map-section-heading">
          <h2>{text('绘制助手', 'Draw Inspector')}</h2>
          <Tag color="blue">{floor.placements.length}</Tag>
        </div>
        <Text type="secondary">
          {floor.kind === 'machine_room'
            ? text(
                '在上方选择「机柜 / 服务器 / 交换机 / 网络设备」后点击 3D 地板放置；切回「选择 / 拖拽」可拖动位置，点击机柜可直观进行 U 位上架。',
                'Pick Rack / Server / Switch / Network Device above and click the 3D floor to place. Select a rack to visually mount U-slot equipment.',
              )
            : text(
                '可点击「+ 工位」在 3D 地板新增工位，或在「选择 / 拖拽」模式下直接拖动任意工位微调坐标。完成后点击「保存布局」。',
                'Add seats by clicking the 3D floor or drag existing seats to refine coordinates before saving.',
              )}
        </Text>
      </div>
    )
  }

  return (
    <div className="soha-space-map-detail-stack">
      <div className="soha-space-map-detail-heading">
        <div>
          <h2>{selected.label || text('未命名对象', 'Untitled')}</h2>
          <Tag>{placementKindLabel(selected.kind, text)}</Tag>
        </div>
        <Button
          danger
          size="small"
          icon={<DeleteOutlined />}
          onClick={() => onRemove(selected.id)}
        >
          {text('删除', 'Delete')}
        </Button>
      </div>

      <div className="soha-space-map-draw-props">
        <label>
          <span>{text('名称 / 编号', 'Label')}</span>
          <Input
            size="small"
            value={selected.label}
            onChange={(e) => onUpdate(selected.id, { label: e.target.value })}
          />
        </label>
        {!selected.rackId ? (
          <div className="soha-space-map-draw-coords">
            <label>
              <span>X (m)</span>
              <InputNumber
                size="small"
                min={0}
                max={floor.width}
                step={0.25}
                value={selected.x}
                onChange={(v) => onUpdate(selected.id, { x: Number(v ?? 0) })}
              />
            </label>
            <label>
              <span>Y (m)</span>
              <InputNumber
                size="small"
                min={0}
                max={floor.depth}
                step={0.25}
                value={selected.y}
                onChange={(v) => onUpdate(selected.id, { y: Number(v ?? 0) })}
              />
            </label>
          </div>
        ) : null}
        {selected.kind === 'rack' ? (
          <label>
            <span>{text('机柜容量 (U)', 'Rack capacity (U)')}</span>
            <InputNumber
              size="small"
              min={1}
              max={60}
              precision={0}
              value={selected.rackUnits ?? 42}
              onChange={(v) => onUpdate(selected.id, { rackUnits: Number(v ?? 42) })}
            />
          </label>
        ) : null}
      </div>

      {selectedRack ? (
        <RackElevationPanel
          rack={selectedRack}
          allPlacements={draftPlacements}
          selectedId={selected.id}
          text={text}
          onSelect={onSelect}
          onMountAsset={onMountAsset}
          onRemovePlacement={onRemove}
        />
      ) : null}
    </div>
  )
}

function FloorSummary({ floor, text }: { floor: SpaceMapFloor; text: Translate }) {
  const counts = new Map<string, number>()
  for (const placement of floor.placements) {
    counts.set(placement.kind, (counts.get(placement.kind) ?? 0) + 1)
  }
  const assigned = floor.placements.filter((placement) => placement.userId).length
  return (
    <div className="soha-space-map-detail-stack">
      <div className="soha-space-map-section-heading">
        <h2>{floor.name}</h2>
        <Text type="secondary">
          {floorKindLabel(floor.kind, text)} · {text(`版本 ${floor.version}`, `Version ${floor.version}`)}
        </Text>
      </div>
      <dl className="soha-space-map-summary-grid">
        <div>
          <dt>{text('尺寸', 'Dimensions')}</dt>
          <dd>
            {floor.width} × {floor.depth} m
          </dd>
        </div>
        <div>
          <dt>{text('位置', 'Placements')}</dt>
          <dd>{floor.placements.length}</dd>
        </div>
        <div>
          <dt>{text('已分配工位', 'Assigned seats')}</dt>
          <dd>{assigned}</dd>
        </div>
        <div>
          <dt>{text('人员', 'People')}</dt>
          <dd>{floor.people.length}</dd>
        </div>
      </dl>
      <div>
        <h3>{text('位置构成', 'Placement mix')}</h3>
        <ul className="soha-space-map-kind-counts">
          {PLACEMENT_KINDS.map((kind) => (
            <li key={kind}>
              <span>{placementKindLabel(kind, text)}</span>
              <Text type="secondary">{counts.get(kind) ?? 0}</Text>
            </li>
          ))}
        </ul>
      </div>
      <div>
        <h3>{text('活动状态', 'Activity')}</h3>
        <ul className="soha-space-map-legend">
          <li>
            <ActivityTag activity="active" text={text} />
            <span>{text('最近 5 分钟内有 Soha Web 前台交互', 'Soha Web interaction in the last 5 minutes')}</span>
          </li>
          <li>
            <ActivityTag activity="inactive" text={text} />
            <span>{text('最近 5 分钟内暂无活动记录', 'No Soha Web activity recorded in the last 5 minutes')}</span>
          </li>
          <li>
            <ActivityTag activity="unknown" text={text} />
            <span>{text('暂时无法读取活动状态', 'Activity data is temporarily unavailable')}</span>
          </li>
        </ul>
      </div>
      <Text type="secondary">
        {text(
          '选择左侧列表或地图中的对象以查看详情。',
          'Select an item in the list or on the map to see details.',
        )}
      </Text>
    </div>
  )
}

function TelemetryMeterRow({
  label,
  valueText,
  pct,
}: {
  label: string
  valueText: string
  pct: number
}) {
  const clamped = Math.max(4, Math.min(100, Math.round(pct)))
  return (
    <div className="soha-rack-meter">
      <div className="soha-rack-meter__head">
        <span>{label}</span>
        <strong>{valueText}</strong>
      </div>
      <div className="soha-rack-meter__track">
        <div
          className="soha-rack-meter__fill"
          style={{ width: `${clamped}%`, backgroundColor: ratioColor(clamped) }}
        />
      </div>
    </div>
  )
}

function SelectedPlacementDetails({
  floor,
  placement,
  person,
  rackParent,
  peopleById,
  userId,
  text,
  onSelectPlacement,
}: {
  floor: SpaceMapFloor
  placement: SpaceMapPlacement
  person?: SpaceMapPerson
  rackParent?: SpaceMapPlacement
  peopleById: Map<string, SpaceMapPerson>
  userId: string
  text: Translate
  onSelectPlacement?: (id: string) => void
}) {
  const activity: SpaceMapActivityState = person?.activity ?? (placement.userId ? 'unknown' : 'unknown')
  const href = resourceLocationHref(placement)
  const isRack = placement.kind === 'rack'
  const isInfraDevice =
    placement.kind === 'server' ||
    placement.kind === 'switch' ||
    placement.kind === 'network_device'
  const rackSummary = useMemo(
    () => (isRack ? deriveRackTelemetry(placement, floor.placements) : null),
    [floor.placements, isRack, placement],
  )
  const rackMountedItems = useMemo(
    () =>
      isRack
        ? floor.placements
            .filter((item) => item.rackId === placement.id)
            .sort((a, b) => (b.startUnit ?? 0) - (a.startUnit ?? 0))
        : [],
    [floor.placements, isRack, placement.id],
  )
  const deviceTelemetry = useMemo(
    () => (isInfraDevice ? deriveDeviceTelemetry(placement) : null),
    [isInfraDevice, placement],
  )

  return (
    <div className="soha-space-map-detail-stack">
      <div className="soha-space-map-detail-heading">
        <div>
          <h2>{placement.label}</h2>
          <Space size={4} wrap>
            <Tag>{placementKindLabel(placement.kind, text)}</Tag>
            {rackParent ? <Tag>{rackParent.label}</Tag> : null}
            {rackSummary ? (
              <Tag color={rackSummary.health === 'critical' ? 'red' : rackSummary.health === 'warning' ? 'orange' : 'green'}>
                {rackSummary.health === 'critical'
                  ? text('高负载告警', 'High Load')
                  : rackSummary.health === 'warning'
                    ? text('偏高', 'Elevated')
                    : text('正常', 'Healthy')}
              </Tag>
            ) : null}
            {deviceTelemetry ? (
              <Tag color={deviceTelemetry.health === 'critical' ? 'red' : deviceTelemetry.health === 'warning' ? 'orange' : 'green'}>
                {deviceTelemetry.snmpStatus.toUpperCase()}
              </Tag>
            ) : null}
          </Space>
        </div>
        {placement.kind === 'seat' ? (
          <div className="soha-space-map-detail-person">
            <Avatar icon={<UserOutlined />} size={32} src={person?.avatarUrl} />
            <div>
              <strong>{person?.displayName ?? text('人员不可见', 'Person not visible')}</strong>
              <ActivityTag activity={activity} text={text} />
            </div>
          </div>
        ) : null}
      </div>

      <dl className="soha-space-map-summary-grid">
        <div>
          <dt>{text('坐标', 'Coordinates')}</dt>
          <dd>
            {placement.rackId
              ? text('随父机柜', 'Follows parent rack')
              : `${placement.x} × ${placement.y} m`}
          </dd>
        </div>
        {isRackMountedKind(placement.kind) && placement.rackId ? (
          <>
            <div>
              <dt>{text('机柜位置', 'Rack position')}</dt>
              <dd>
                U {placement.startUnit ?? '-'} · {placement.unitHeight ?? '-'}U
              </dd>
            </div>
            <div>
              <dt>{text('父机柜', 'Parent rack')}</dt>
              <dd>{rackParent?.label ?? placement.rackId}</dd>
            </div>
          </>
        ) : null}
        {placement.kind === 'rack' ? (
          <div>
            <dt>{text('容量', 'Capacity')}</dt>
            <dd>
              {rackSummary
                ? `${rackSummary.usedUnits} / ${rackSummary.totalUnits}U`
                : `${placement.rackUnits ?? '-'}U`}
            </dd>
          </div>
        ) : null}
      </dl>

      {rackSummary ? (
        <>
          <div className="soha-rack-telemetry-card">
            <div className="soha-rack-telemetry-card__head">
              <h3>{text('算力与环境遥测', 'Compute & Thermal')}</h3>
              <Tag color="geekblue">Prometheus</Tag>
            </div>
            <TelemetryMeterRow
              label={text('平均 CPU 负载', 'Avg CPU Load')}
              valueText={`${rackSummary.avgCpuPct}%`}
              pct={rackSummary.avgCpuPct}
            />
            <TelemetryMeterRow
              label={text('平均内存占用', 'Avg Memory')}
              valueText={`${rackSummary.avgMemPct}%`}
              pct={rackSummary.avgMemPct}
            />
            <TelemetryMeterRow
              label={text('机柜实时功耗', 'Rack Power')}
              valueText={`${rackSummary.powerKw} / ${rackSummary.powerCapKw} kW`}
              pct={(rackSummary.powerKw / rackSummary.powerCapKw) * 100}
            />
            <dl className="soha-rack-kv-grid">
              <div>
                <dt>{text('进 / 出风温', 'In / Out Temp')}</dt>
                <dd>{rackSummary.inletTempC}°C → {rackSummary.outletTempC}°C</dd>
              </div>
              <div>
                <dt>{text('供电 / 风扇', 'PSU / Fan')}</dt>
                <dd>{rackSummary.psuStatus}</dd>
              </div>
            </dl>
          </div>

          <div className="soha-rack-telemetry-card">
            <div className="soha-rack-telemetry-card__head">
              <h3>{text('网络与硬件传感器', 'Network & Sensors')}</h3>
              <Tag color="cyan">SNMP v3</Tag>
            </div>
            <dl className="soha-rack-kv-grid">
              <div>
                <dt>{text('活跃端口', 'Ports Up')}</dt>
                <dd>{rackSummary.portsUp} / {rackSummary.portsTotal}</dd>
              </div>
              <div>
                <dt>{text('吞吐 RX / TX', 'Traffic RX / TX')}</dt>
                <dd>{rackSummary.rxGbps} / {rackSummary.txGbps} Gbps</dd>
              </div>
              <div>
                <dt>{text('错包 / 丢包', 'Packet Errors')}</dt>
                <dd>{rackSummary.packetErrors}</dd>
              </div>
              <div>
                <dt>{text('风扇转速', 'Fan Speed')}</dt>
                <dd>{rackSummary.fanStatus}</dd>
              </div>
            </dl>
          </div>

          <div className="soha-rack-telemetry-card">
            <div className="soha-rack-telemetry-card__head">
              <h3>{text('机柜 U 位设备（点击查看指标）', 'Rack Mounted Devices')}</h3>
              <Text type="secondary">{rackMountedItems.length}</Text>
            </div>
            {rackMountedItems.length > 0 ? (
              <div className="soha-rack-device-list">
                {rackMountedItems.map((dev) => {
                  const m = deriveDeviceTelemetry(dev)
                  const uSpan =
                    dev.startUnit !== undefined
                      ? `U${dev.startUnit}${dev.unitHeight && dev.unitHeight > 1 ? `–${dev.startUnit + dev.unitHeight - 1}` : ''}`
                      : '-'
                  return (
                    <button
                      key={dev.id}
                      type="button"
                      className="soha-rack-device-row"
                      onClick={() => onSelectPlacement?.(dev.id)}
                    >
                      <span
                        className="soha-rack-device-row__dot"
                        style={{ backgroundColor: telemetryColor(m.health) }}
                      />
                      <span className="soha-rack-device-row__u">{uSpan}</span>
                      <span className="soha-rack-device-row__name">{dev.label}</span>
                      <span className="soha-rack-device-row__metric">
                        {dev.kind === 'switch'
                          ? `${(m.rxMbps / 1000).toFixed(1)}G`
                          : `${m.cpuPct}%`}
                      </span>
                    </button>
                  )
                })}
              </div>
            ) : (
              <Text type="secondary">{text('当前机柜暂无已上架设备。', 'No mounted devices yet.')}</Text>
            )}
          </div>
        </>
      ) : null}

      {deviceTelemetry ? (
        <div className="soha-rack-telemetry-card">
          <div className="soha-rack-telemetry-card__head">
            <h3>{text('节点监控指标', 'Device Telemetry')}</h3>
            <Space size={4}>
              <Tag color="geekblue">Prometheus</Tag>
              <Tag color="cyan">SNMP</Tag>
            </Space>
          </div>
          <TelemetryMeterRow
            label="CPU"
            valueText={`${deviceTelemetry.cpuPct}%`}
            pct={deviceTelemetry.cpuPct}
          />
          <TelemetryMeterRow
            label={text('内存', 'Memory')}
            valueText={`${deviceTelemetry.memPct}%`}
            pct={deviceTelemetry.memPct}
          />
          <dl className="soha-rack-kv-grid">
            <div>
              <dt>{text('温度 / 功耗', 'Temp / Power')}</dt>
              <dd>{deviceTelemetry.tempC}°C · {deviceTelemetry.powerW}W</dd>
            </div>
            <div>
              <dt>{text('SNMP 端口', 'SNMP Ports')}</dt>
              <dd>{deviceTelemetry.portsUp}/{deviceTelemetry.portsTotal} UP</dd>
            </div>
            <div>
              <dt>{text('网卡 RX / TX', 'NIC RX / TX')}</dt>
              <dd>{deviceTelemetry.rxMbps} / {deviceTelemetry.txMbps} Mbps</dd>
            </div>
            <div>
              <dt>{text('1m Load / 错包', 'Load / Err')}</dt>
              <dd>{deviceTelemetry.load1m} · {deviceTelemetry.packetErrors}</dd>
            </div>
          </dl>
          <Text type="secondary" style={{ fontSize: 12, fontFamily: 'var(--soha-font-mono)' }}>
            target: {deviceTelemetry.prometheusTarget}
          </Text>
        </div>
      ) : null}

      {placement.resourceKind ? (
        <div className="soha-space-map-resource">
          <h3>{text('关联资源', 'Linked resource')}</h3>
          <Space orientation="vertical" size={4}>
            <span>
              <Tag>{resourceKindLabel(placement.resourceKind, text)}</Tag>
              {placement.resourceStatus ? (
                <Text type="secondary">{placement.resourceStatus}</Text>
              ) : null}
            </span>
            {href ? (
              <Link to={href}>{text('打开资源详情', 'Open resource details')}</Link>
            ) : (
              <Text type="secondary">
                {text('当前账号无权读取该资源详情。', 'Your account cannot read this resource.')}
              </Text>
            )}
          </Space>
        </div>
      ) : null}

      {placement.kind === 'seat' ? (
        placement.userId ? (
          <SeatShowcase
            enabled
            floorId={floor.id}
            seatId={placement.id}
            userId={userId}
          />
        ) : (
          <Text type="secondary">
            {text('该工位尚未分配人员。', 'This seat is not assigned to a person.')}
          </Text>
        )
      ) : null}

      {placement.userId && !peopleById.has(placement.userId) ? (
        <Text type="secondary">
          {text(
            '该人员不在当前可见的在职人员清单中。',
            'This person is not in the visible active employee roster.',
          )}
        </Text>
      ) : null}
    </div>
  )
}
