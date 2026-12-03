import { DeleteOutlined, LayoutOutlined, PlusOutlined } from '@ant-design/icons'
import type {
  SpaceMapFloor,
  SpaceMapFloorInput,
  SpaceMapFloorKind,
  SpaceMapPlacementInput,
  SpaceMapPlacementKind,
  SpaceMapResourceKind,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useMutation, useQuery } from '@tanstack/react-query'
import {
  App,
  Button,
  Drawer,
  Dropdown,
  Empty,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Tag,
  Tooltip,
  Typography,
} from 'antd'
import { useEffect, useId, useMemo, useRef, useState } from 'react'
import { AdminTable } from '@/components/admin-table'
import { ContextFeedback } from '@/components/context-feedback'
import { useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { localeText, useI18n } from '@/i18n'
import { ApiError } from '@/services/api-client'
import { readableQueryData } from '@/utils/query-feedback'
import { spaceMapApi } from './api'
import {
  floorKindLabel,
  isRackMountedKind,
  placementKindLabel,
  resourceKindLabel,
  type Translate,
} from './labels'
import { spaceMapQueries } from './queries'
import { validateFloorDraft, type FloorDraft, type FloorDraftIssue } from './validation'

const { Text } = Typography

type EditorMode = 'create' | 'edit'

interface PlacementFormValues {
  label: string
  x: number
  y: number
  userId?: string
  rackUnits?: number
  rackId?: string
  startUnit?: number
  unitHeight?: number
  resourceKind?: SpaceMapResourceKind
  resourceId?: string
}

function newId() {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `space-map-${Date.now()}-${Math.random().toString(16).slice(2)}`
}

function newFloorId(kind: SpaceMapFloorKind) {
  return `${kind === 'office' ? 'office' : 'room'}-${newId()}`
}

function emptyDraft(): FloorDraft {
  return {
    id: newFloorId('office'),
    name: '',
    kind: 'office',
    version: 0,
    width: 20,
    depth: 15,
    placements: [],
  }
}

function draftFromFloor(floor: SpaceMapFloor): FloorDraft {
  return {
    id: floor.id,
    name: floor.name,
    kind: floor.kind,
    version: floor.version,
    width: floor.width,
    depth: floor.depth,
    placements: floor.placements.map((placement) => ({
      id: placement.id,
      label: placement.label,
      kind: placement.kind,
      x: placement.x,
      y: placement.y,
      ...(placement.userId ? { userId: placement.userId } : {}),
      ...(placement.rackId ? { rackId: placement.rackId } : {}),
      ...(placement.rackUnits !== undefined ? { rackUnits: placement.rackUnits } : {}),
      ...(placement.startUnit !== undefined ? { startUnit: placement.startUnit } : {}),
      ...(placement.unitHeight !== undefined ? { unitHeight: placement.unitHeight } : {}),
      ...(placement.resourceKind ? { resourceKind: placement.resourceKind } : {}),
      ...(placement.resourceId ? { resourceId: placement.resourceId } : {}),
    })),
  }
}

function inputFromDraft(draft: FloorDraft): SpaceMapFloorInput {
  return {
    name: draft.name.trim(),
    kind: draft.kind,
    version: draft.version,
    width: draft.width,
    depth: draft.depth,
    placements: draft.placements,
  }
}

function issueText(issue: FloorDraftIssue, text: Translate) {
  const messages: Record<FloorDraftIssue['code'], [string, string]> = {
    name_required: ['请填写楼层名称。', 'Enter a floor name.'],
    dimensions_invalid: ['楼层宽和深必须是正数米。', 'Floor width and depth must be positive meters.'],
    placements_limit: ['最多允许 500 个位置。', 'At most 500 placements are allowed.'],
    label_required: ['位置名称不能为空。', 'Placement labels cannot be empty.'],
    duplicate_placement_id: ['位置 ID 重复，请重新添加。', 'Duplicate placement identifier.'],
    coordinates_invalid: ['坐标必须是非负数米。', 'Coordinates must be nonnegative meters.'],
    seat_person_duplicate: ['同一人员只能有一个工位。', 'A person can have only one seat.'],
    seat_has_rack_data: ['工位不能设置机柜参数。', 'Seats cannot use rack fields.'],
    seat_has_resource: ['工位不能绑定资源。', 'Seats cannot bind resources.'],
    person_only_for_seat: ['只有工位可以分配人员。', 'Only seats accept a person.'],
    rack_units_invalid: ['机柜 U 位必须是 1–60 的整数。', 'Rack units must be an integer from 1 to 60.'],
    rack_has_rack_mount: ['机柜不能挂载在其他机柜中。', 'A rack cannot be mounted inside another rack.'],
    rack_has_resource: ['机柜不能绑定资源。', 'Racks cannot bind resources.'],
    rack_parent_required: ['设置 U 位前请选择父机柜。', 'Choose a parent rack before setting units.'],
    rack_parent_invalid: ['父机柜不存在或类型不正确。', 'The parent rack is missing or invalid.'],
    rack_mount_range_invalid: ['起始 U 位和高度必须是正整数。', 'Start unit and height must be positive integers.'],
    rack_mount_overflow: ['设备超出父机柜的 U 位范围。', 'The asset exceeds its parent rack capacity.'],
    rack_mount_overlap: ['同一机柜内的设备 U 位不能重叠。', 'Rack-mounted assets cannot overlap.'],
    rack_mount_only_asset: ['只有服务器、交换机或网络设备可以上架。', 'Only servers, switches and network devices mount in racks.'],
    resource_kind_invalid: [
      '资源类型与位置类型不匹配：服务器只能绑定 Docker 主机，网络设备只能绑定 NAS。',
      'Resource kind does not match: servers bind Docker hosts, network devices bind NAS.',
    ],
    resource_id_required: ['绑定资源时请填写资源 ID。', 'Enter a resource identifier when binding.'],
    resource_duplicate: ['同一资源只能绑定一次。', 'A resource can be bound only once.'],
  }
  const [zh, en] = messages[issue.code]
  return text(zh, en)
}

export function FloorLayoutEditor({
  open,
  mode,
  userId,
  floor,
  canViewMachineRoom,
  onClose,
  onSaved,
}: {
  open: boolean
  mode: EditorMode
  userId: string
  floor?: SpaceMapFloor
  canViewMachineRoom: boolean
  onClose: () => void
  onSaved: (floor: SpaceMapFloor) => void
}) {
  const { modal, message } = App.useApp()
  const { localeCode } = useI18n()
  const text: Translate = (zh, en) => localeText(localeCode, zh, en)
  const [draft, setDraft] = useState<FloorDraft>(() =>
    mode === 'edit' && floor ? draftFromFloor(floor) : emptyDraft(),
  )
  const [selectedPlacementId, setSelectedPlacementId] = useState<string>()
  const [issues, setIssues] = useState<FloorDraftIssue[]>([])
  const [conflict, setConflict] = useState(false)
  const [reloadPending, setReloadPending] = useState(false)
  const [personLabels, setPersonLabels] = useState<Record<string, string>>(() =>
    Object.fromEntries((floor?.people ?? []).map((person) => [person.userId, person.displayName])),
  )
  const [personSearch, setPersonSearch] = useState('')
  const [personQuery, setPersonQuery] = useState('')
  const initialSnapshot = useRef(JSON.stringify(draft))
  const [placementForm] = Form.useForm<PlacementFormValues>()
  const mountedRackId = Form.useWatch('rackId', placementForm)
  const mountedResourceKind = Form.useWatch('resourceKind', placementForm)
  const dirty = JSON.stringify(draft) !== initialSnapshot.current

  const selectedPlacement = draft.placements.find((item) => item.id === selectedPlacementId)
  const racks = draft.placements.filter((item) => item.kind === 'rack')

  useEffect(() => {
    const timer = window.setTimeout(() => setPersonQuery(personSearch.trim()), 300)
    return () => window.clearTimeout(timer)
  }, [personSearch])

  const peopleQuery = useQuery(
    spaceMapQueries.people(userId, personQuery, open && Boolean(userId)),
  )
  const people = peopleQuery.isError ? [] : (readableQueryData(peopleQuery)?.items ?? [])
  const personOptions = useMemo(() => {
    const options = new Map<string, string>()
    for (const person of floor?.people ?? []) options.set(person.userId, person.displayName)
    for (const person of people) options.set(person.userId, person.displayName)
    for (const [personId, name] of Object.entries(personLabels)) {
      if (!options.has(personId)) options.set(personId, name)
    }
    return [...options].map(([value, label]) => ({ value, label }))
  }, [floor?.people, people, personLabels])

  useEffect(() => {
    if (!selectedPlacement) {
      placementForm.resetFields()
      return
    }
    placementForm.resetFields()
    placementForm.setFieldsValue({
      label: selectedPlacement.label,
      x: selectedPlacement.x,
      y: selectedPlacement.y,
      userId: selectedPlacement.userId,
      rackUnits: selectedPlacement.rackUnits,
      rackId: selectedPlacement.rackId,
      startUnit: selectedPlacement.startUnit,
      unitHeight: selectedPlacement.unitHeight,
      resourceKind: selectedPlacement.resourceKind,
      resourceId: selectedPlacement.resourceId,
    })
  }, [placementForm, selectedPlacement])

  const saveMutation = useMutation({
    mutationFn: ({ floorId, input }: { floorId: string; input: SpaceMapFloorInput }) =>
      spaceMapApi.saveFloor(floorId, input),
    onSuccess: (envelope) => {
      const saved = envelope.item
      const next = draftFromFloor(saved)
      setDraft(next)
      initialSnapshot.current = JSON.stringify(next)
      setIssues([])
      setConflict(false)
      setSelectedPlacementId(undefined)
      personLabelsReset(saved)
      message.success(text('空间地图布局已保存。', 'Space map layout saved.'))
      onSaved(saved)
    },
    onError: (error) => {
      if (error instanceof ApiError && error.status === 409) setConflict(true)
    },
  })

  function personLabelsReset(saved: SpaceMapFloor) {
    setPersonLabels((previous) => ({
      ...previous,
      ...Object.fromEntries(saved.people.map((person) => [person.userId, person.displayName])),
    }))
  }

  function addPlacement(kind: SpaceMapPlacementKind) {
    if (draft.placements.length >= 500) {
      setIssues([{ code: 'placements_limit' }])
      return
    }
    const id = newId()
    const count = draft.placements.filter((item) => item.kind === kind).length + 1
    const placement: SpaceMapPlacementInput = {
      id,
      label: `${placementKindLabel(kind, text)} ${count}`,
      kind,
      x: 1,
      y: 1,
      ...(kind === 'rack' ? { rackUnits: 42 } : {}),
    }
    setDraft((current) => ({ ...current, placements: [...current.placements, placement] }))
    setSelectedPlacementId(id)
    setIssues([])
  }

  function removePlacement(placement: SpaceMapPlacementInput) {
    const children = draft.placements.filter((item) => item.rackId === placement.id)
    const remove = () => {
      setDraft((current) => ({
        ...current,
        placements: current.placements.filter(
          (item) => item.id !== placement.id && item.rackId !== placement.id,
        ),
      }))
      setSelectedPlacementId((current) => (current === placement.id ? undefined : current))
      setIssues([])
    }
    if (!children.length) {
      remove()
      return
    }
    modal.confirm({
      title: text('移除机柜及其设备？', 'Remove the rack and its assets?'),
      content: text(
        `该机柜内的 ${children.length} 个设备也会从草稿中移除。保存前不会影响服务器。`,
        `The ${children.length} mounted assets will also be removed from this draft. The server is unchanged until you save.`,
      ),
      okText: text('移除', 'Remove'),
      cancelText: text('取消', 'Cancel'),
      okButtonProps: { danger: true },
      onOk: remove,
    })
  }

  function applyPlacement() {
    if (!selectedPlacement) return
    const values = placementForm.getFieldsValue()
    const parent = values.rackId
      ? draft.placements.find((item) => item.id === values.rackId && item.kind === 'rack')
      : undefined
    const next: SpaceMapPlacementInput = {
      id: selectedPlacement.id,
      label: String(values.label ?? '').trim(),
      kind: selectedPlacement.kind,
      x: parent ? parent.x : Number(values.x ?? 0),
      y: parent ? parent.y : Number(values.y ?? 0),
    }
    if (selectedPlacement.kind === 'seat' && values.userId) next.userId = values.userId
    if (selectedPlacement.kind === 'rack' && values.rackUnits !== undefined) {
      next.rackUnits = Number(values.rackUnits)
    }
    if (isRackMountedKind(selectedPlacement.kind) && parent) {
      next.rackId = parent.id
      if (values.startUnit !== undefined) next.startUnit = Number(values.startUnit)
      if (values.unitHeight !== undefined) next.unitHeight = Number(values.unitHeight)
    }
    if (values.resourceKind && values.resourceId?.trim()) {
      next.resourceKind = values.resourceKind
      next.resourceId = values.resourceId.trim()
    }
    setDraft((current) => {
      const placements = current.placements.map((item) =>
        item.id === next.id ? next : item,
      )
      return {
        ...current,
        placements:
          next.kind === 'rack'
            ? placements.map((item) =>
                item.rackId === next.id ? { ...item, x: next.x, y: next.y } : item,
              )
            : placements,
      }
    })
    setIssues([])
  }

  function save() {
    const found = validateFloorDraft(draft)
    if (found.length) {
      setIssues(found)
      return
    }
    setIssues([])
    setConflict(false)
    saveMutation.mutate({ floorId: draft.id, input: inputFromDraft(draft) })
  }

  async function reloadServerVersion() {
    setReloadPending(true)
    try {
      const envelope = await spaceMapApi.floor(draft.id)
      const next = draftFromFloor(envelope.item)
      setDraft(next)
      initialSnapshot.current = JSON.stringify(next)
      setSelectedPlacementId(undefined)
      setIssues([])
      setConflict(false)
      personLabelsReset(envelope.item)
    } catch (error) {
      message.error(error instanceof Error ? error.message : text('读取失败。', 'Read failed.'))
    } finally {
      setReloadPending(false)
    }
  }

  function requestClose() {
    if (!dirty) {
      onClose()
      return
    }
    modal.confirm({
      title: text('放弃未保存的布局修改？', 'Discard unsaved layout changes?'),
      content: text(
        '当前草稿尚未保存，关闭后将丢失这些修改。',
        'This draft has not been saved; closing discards the changes.',
      ),
      okText: text('放弃修改', 'Discard'),
      cancelText: text('继续编辑', 'Keep editing'),
      okButtonProps: { danger: true },
      onOk: onClose,
      onCancel: () => setSplitSyncNonce((n) => n + 1),
    })
  }

  const resourceOptions: Array<{ value: SpaceMapResourceKind; label: string }> =
    selectedPlacement?.kind === 'server'
      ? [{ value: 'docker_host', label: resourceKindLabel('docker_host', text) }]
      : selectedPlacement?.kind === 'network_device' || selectedPlacement?.kind === 'switch'
        ? [{ value: 'nas_binding', label: resourceKindLabel('nas_binding', text) }]
        : []
  const placementKinds: SpaceMapPlacementKind[] =
    draft.kind === 'office' ? ['seat'] : ['rack', 'server', 'switch', 'network_device']

  const columns = [
    {
      title: text('位置', 'Placement'),
      dataIndex: 'label',
      width: 180,
      render: (_value: unknown, row: SpaceMapPlacementInput) => (
        <Space direction="vertical" size={2}>
          <span>{row.label || text('未命名', 'Untitled')}</span>
          <Tag>{placementKindLabel(row.kind, text)}</Tag>
        </Space>
      ),
    },
    {
      title: text('坐标 / 机柜', 'Position / rack'),
      key: 'position',
      width: 160,
      render: (_value: unknown, row: SpaceMapPlacementInput) => {
        const parent = row.rackId
          ? draft.placements.find((item) => item.id === row.rackId)
          : undefined
        if (parent) {
          return (
            <Space direction="vertical" size={2}>
              <span>{parent.label}</span>
              <Text type="secondary">
                U {row.startUnit ?? '-'} · {row.unitHeight ?? '-'}U
              </Text>
            </Space>
          )
        }
        return (
          <Text type="secondary">
            {row.x} × {row.y} m
          </Text>
        )
      },
    },
    {
      title: text('归属 / 资源', 'Owner / resource'),
      key: 'owner',
      render: (_value: unknown, row: SpaceMapPlacementInput) => {
        if (row.userId) {
          return personLabels[row.userId] ?? row.userId
        }
        if (row.resourceKind && row.resourceId) {
          return (
            <Space direction="vertical" size={2}>
              <Tag>{resourceKindLabel(row.resourceKind, text)}</Tag>
              <Text type="secondary">{row.resourceId}</Text>
            </Space>
          )
        }
        return <Text type="secondary">-</Text>
      },
    },
    {
      title: '',
      key: 'actions',
      width: 64,
      render: (_value: unknown, row: SpaceMapPlacementInput) => (
        <Button
          aria-label={text(`移除 ${row.label}`, `Remove ${row.label}`)}
          danger
          icon={<DeleteOutlined />}
          size="small"
          type="text"
          onClick={(event) => {
            event.stopPropagation()
            removePlacement(row)
          }}
        />
      ),
    },
  ]

  const drawerOwnerKey = useId()
  const hostMounted = useSplitCardDrawerStore((state) => state.hostMounted)
  const openSplitCard = useSplitCardDrawerStore((state) => state.openSplitCard)
  const resetSplitCard = useSplitCardDrawerStore((state) => state.resetSplitCard)
  const [floatingMode, setFloatingMode] = useState(false)
  const [, setSplitSyncNonce] = useState(0)

  useEffect(() => {
    if (!open) setFloatingMode(false)
  }, [open])

  const useSplitCard = hostMounted && !floatingMode
  const editorTitle =
    mode === 'create' ? text('新增楼层', 'Create floor') : text('编辑楼层布局', 'Edit floor layout')

  const editorFooter = (
    <div className="soha-space-map-editor-footer">
      <Text type="secondary">
        {mode === 'create'
          ? text(`楼层 ID：${draft.id}`, `Floor ID: ${draft.id}`)
          : text(`版本 ${draft.version}`, `Version ${draft.version}`)}
      </Text>
      <Space>
        <Button onClick={requestClose}>{text('取消', 'Cancel')}</Button>
        <Button loading={saveMutation.isPending} type="primary" onClick={save}>
          {text('保存布局', 'Save layout')}
        </Button>
      </Space>
    </div>
  )

  const editorBody = (
      <div className="soha-space-map-editor-stack">
        {conflict ? (
          <ContextFeedback
            type="warning"
            showIcon
            title={text('布局保存冲突', 'Layout conflict')}
            description={text(
              '服务器返回 409：可能是布局已被其他人修改，或人员工位、机柜 U 位、资源绑定等规则冲突。你的草稿仍保留。重新加载服务器版本会覆盖当前草稿。',
              'The server returned 409: the layout may have changed, or a person-seat, rack unit or resource binding rule conflicts. Your draft is preserved. Reloading the server version replaces this draft.',
            )}
            action={
              <Space>
                <Button loading={reloadPending} size="small" onClick={() => void reloadServerVersion()}>
                  {text('重新加载服务器版本', 'Reload server version')}
                </Button>
                <Button size="small" type="text" onClick={() => setConflict(false)}>
                  {text('继续编辑', 'Keep editing')}
                </Button>
              </Space>
            }
          />
        ) : null}
        {saveMutation.isError && !(saveMutation.error instanceof ApiError && saveMutation.error.status === 409) ? (
          <ContextFeedback
            type="error"
            showIcon
            title={text('保存布局失败', 'Saving the layout failed')}
            description={saveMutation.error.message}
          />
        ) : null}
        {issues.length ? (
          <ContextFeedback
            type="error"
            showIcon
            title={text('请先修正布局', 'Fix the layout before saving')}
            description={
              <ul className="soha-space-map-issue-list">
                {[...new Set(issues.map((issue) => issueText(issue, text)))].map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            }
          />
        ) : null}

        <div className="soha-space-map-editor-fields">
          <label>
            <span>{text('名称', 'Name')}</span>
            <Input
              value={draft.name}
              onChange={(event) => setDraft((current) => ({ ...current, name: event.target.value }))}
            />
          </label>
          <label>
            <span>{text('楼层类型', 'Floor kind')}</span>
            <Select<SpaceMapFloorKind>
              disabled={mode === 'edit' || draft.placements.length > 0}
              value={draft.kind}
              options={[
                { value: 'office', label: floorKindLabel('office', text) },
                ...(canViewMachineRoom
                  ? [{ value: 'machine_room' as const, label: floorKindLabel('machine_room', text) }]
                  : []),
              ]}
              onChange={(kind) => setDraft((current) => ({ ...current, kind, id: newFloorId(kind) }))}
            />
          </label>
          <label>
            <span>{text('宽度（米）', 'Width (m)')}</span>
            <InputNumber
              min={0.1}
              step={0.5}
              value={draft.width}
              onChange={(value) =>
                setDraft((current) => ({ ...current, width: Number(value ?? 0) }))
              }
            />
          </label>
          <label>
            <span>{text('深度（米）', 'Depth (m)')}</span>
            <InputNumber
              min={0.1}
              step={0.5}
              value={draft.depth}
              onChange={(value) =>
                setDraft((current) => ({ ...current, depth: Number(value ?? 0) }))
              }
            />
          </label>
        </div>

        <div className="soha-space-map-editor-placement-header">
          <div>
            <h3>{text('平面位置', 'Placements')}</h3>
            <Text type="secondary">
              {text(
                `共 ${draft.placements.length} 个位置。可直接编辑坐标，无需打开 3D 地图。`,
                `${draft.placements.length} placements. Edit coordinates without the 3D map.`,
              )}
            </Text>
          </div>
          <Dropdown
            menu={{
              items: placementKinds.map((kind) => ({
                key: kind,
                label: placementKindLabel(kind, text),
                onClick: () => addPlacement(kind),
              })),
            }}
            trigger={['click']}
          >
            <Button icon={<PlusOutlined />} type="primary">
              {text('添加位置', 'Add placement')}
            </Button>
          </Dropdown>
        </div>

        <AdminTable
          columnSettingPlacement="hidden"
          dataSource={draft.placements}
          enableColumnSelection={false}
          enableDensity={false}
          pagination={false}
          rowKey="id"
          rowSelection={{
            type: 'radio',
            selectedRowKeys: selectedPlacementId ? [selectedPlacementId] : [],
            onChange: (keys: Array<string | number>) =>
              setSelectedPlacementId(keys[0] ? String(keys[0]) : undefined),
          }}
          scroll={{ x: 720, y: 260 }}
          tableSize="small"
          columns={columns}
        />

        {selectedPlacement ? (
          <div className="soha-space-map-editor-placement-form">
            <h3>
              {text('编辑', 'Edit')} · {selectedPlacement.label}
            </h3>
            <Form form={placementForm} layout="vertical">
              <div className="soha-space-map-editor-grid">
                <Form.Item label={text('名称', 'Label')} name="label" rules={[{ required: true }]}>
                  <Input />
                </Form.Item>
                {selectedPlacement.kind === 'seat' ? (
                  <Form.Item label={text('员工', 'Person')} name="userId">
                    <Select
                      allowClear
                      filterOption={false}
                      options={personOptions}
                      placeholder={text('搜索在职员工', 'Search active employees')}
                      showSearch={{
                        filterOption: false,
                        onSearch: setPersonSearch,
                      }}
                      onChange={(value: string | undefined) => {
                        if (!value) return
                        const option = personOptions.find((item) => item.value === value)
                        if (option) {
                          setPersonLabels((current) => ({ ...current, [value]: option.label }))
                        }
                      }}
                    />
                  </Form.Item>
                ) : null}
                {selectedPlacement.kind === 'rack' ? (
                  <Form.Item
                    label={text('机柜 U 位', 'Rack units')}
                    name="rackUnits"
                    rules={[{ required: true }]}
                  >
                    <InputNumber max={60} min={1} precision={0} />
                  </Form.Item>
                ) : null}
                {isRackMountedKind(selectedPlacement.kind) ? (
                  <Form.Item label={text('父机柜', 'Parent rack')} name="rackId">
                    <Select
                      allowClear
                      options={racks
                        .filter((rack) => rack.id !== selectedPlacement.id)
                        .map((rack) => ({ value: rack.id, label: rack.label }))}
                      placeholder={text('独立摆放', 'Standalone')}
                    />
                  </Form.Item>
                ) : null}
                {isRackMountedKind(selectedPlacement.kind) && mountedRackId ? (
                  <>
                    <Form.Item
                      label={text('起始 U 位', 'Start unit')}
                      name="startUnit"
                      rules={[{ required: true }]}
                    >
                      <InputNumber min={1} precision={0} />
                    </Form.Item>
                    <Form.Item
                      label={text('占用高度（U）', 'Height (U)')}
                      name="unitHeight"
                      rules={[{ required: true }]}
                    >
                      <InputNumber min={1} precision={0} />
                    </Form.Item>
                  </>
                ) : null}
                <Form.Item label={text('X（米）', 'X (m)')} name="x">
                  <InputNumber disabled={Boolean(mountedRackId)} min={0} step={0.1} />
                </Form.Item>
                <Form.Item label={text('Y（米）', 'Y (m)')} name="y">
                  <InputNumber disabled={Boolean(mountedRackId)} min={0} step={0.1} />
                </Form.Item>
                {resourceOptions.length ? (
                  <>
                    <Form.Item label={text('资源类型', 'Resource kind')} name="resourceKind">
                      <Select allowClear options={resourceOptions} />
                    </Form.Item>
                    <Form.Item label={text('资源 ID', 'Resource ID')} name="resourceId">
                      <Input disabled={!mountedResourceKind} />
                    </Form.Item>
                  </>
                ) : null}
              </div>
              <Space>
                <Button type="primary" onClick={applyPlacement}>
                  {text('应用位置修改', 'Apply placement')}
                </Button>
                <Button danger type="text" onClick={() => removePlacement(selectedPlacement)}>
                  {text('移除位置', 'Remove placement')}
                </Button>
              </Space>
            </Form>
          </div>
        ) : draft.placements.length ? (
          <Empty
            description={text('选择上方位置以编辑坐标、人员或机柜信息。', 'Select a placement to edit it.')}
            image={Empty.PRESENTED_IMAGE_SIMPLE}
          />
        ) : null}
      </div>
  )

  const requestCloseRef = useRef(requestClose)
  requestCloseRef.current = requestClose

  useEffect(() => {
    if (!open || !useSplitCard) {
      if (useSplitCardDrawerStore.getState().payload?.ownerKey === drawerOwnerKey) {
        resetSplitCard()
      }
      return
    }
    openSplitCard({
      ownerKey: drawerOwnerKey,
      title: editorTitle,
      body: editorBody,
      footer: editorFooter,
      width: 540,
      onSwitchToFloating: () => setFloatingMode(true),
      onClose: () => requestCloseRef.current(),
    })
  })

  useEffect(
    () => () => {
      if (useSplitCardDrawerStore.getState().payload?.ownerKey === drawerOwnerKey) {
        resetSplitCard()
      }
    },
    [drawerOwnerKey, resetSplitCard],
  )

  if (useSplitCard) {
    return null
  }

  return (
    <Drawer
      className="soha-space-map-editor"
      destroyOnHidden
      maskClosable={false}
      open={open}
      title={editorTitle}
      extra={
        hostMounted ? (
          <Tooltip title={text('切换为右侧独立卡片', 'Dock as right card panel')}>
            <Button
              type="text"
              size="small"
              icon={<LayoutOutlined />}
              aria-label={text('切换为右侧独立卡片', 'Dock as right card panel')}
              onClick={() => setFloatingMode(false)}
            />
          </Tooltip>
        ) : undefined
      }
      width={760}
      onClose={requestClose}
      footer={editorFooter}
    >
      {editorBody}
    </Drawer>
  )
}
