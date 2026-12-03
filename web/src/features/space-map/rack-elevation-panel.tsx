import { DeleteOutlined, PlusOutlined } from '@ant-design/icons'
import type { SpaceMapPlacementInput, SpaceMapPlacementKind } from '@opensoha/contracts/gen/ts/sohaapi'
import { Button, Input, InputNumber, Select, Space, Tag, Typography } from 'antd'
import { useState } from 'react'
import { placementKindLabel, type Translate } from './labels'

const { Text } = Typography

type MountKind = 'server' | 'switch' | 'network_device'

/**
 * Visual interactive rack U-slot elevation panel used inside Machine Room draw mode.
 * Admins click any empty U slot to mount a server/switch/network device directly,
 * or click a mounted asset to inspect / delete it while watching the 3D rack update live.
 */
export function RackElevationPanel({
  rack,
  allPlacements,
  selectedId,
  text,
  onSelect,
  onMountAsset,
  onRemovePlacement,
}: {
  rack: SpaceMapPlacementInput
  allPlacements: SpaceMapPlacementInput[]
  selectedId?: string
  text: Translate
  onSelect: (id: string) => void
  onMountAsset: (asset: SpaceMapPlacementInput) => void
  onRemovePlacement: (id: string) => void
}) {
  const totalUnits = Math.max(1, Math.min(60, rack.rackUnits ?? 42))
  const mounted = allPlacements.filter((p) => p.rackId === rack.id && p.startUnit && p.unitHeight)
  const occupiedUnits = mounted.reduce((sum, item) => sum + (item.unitHeight ?? 1), 0)
  const [mountKind, setMountKind] = useState<MountKind>('server')
  const [unitHeight, setUnitHeight] = useState<number>(2)
  const [labelInput, setLabelInput] = useState('')

  // Map each U (1..totalUnits) to occupying placement
  const slotMap = new Map<number, SpaceMapPlacementInput>()
  for (const item of mounted) {
    const start = item.startUnit ?? 1
    const h = item.unitHeight ?? 1
    for (let u = start; u < start + h; u++) {
      slotMap.set(u, item)
    }
  }

  function canFit(startU: number, heightU: number) {
    if (startU < 1 || startU + heightU - 1 > totalUnits) return false
    for (let u = startU; u < startU + heightU; u++) {
      if (slotMap.has(u)) return false
    }
    return true
  }

  function handleQuickMount(startU: number) {
    if (!canFit(startU, unitHeight)) return
    const nextIdx = allPlacements.filter((p) => p.kind === mountKind).length + 1
    const defaultLabel = `${placementKindLabel(mountKind, text)} ${nextIdx}`
    const id = `asset-${Date.now()}-${Math.random().toString(16).slice(2, 6)}`
    onMountAsset({
      id,
      label: labelInput.trim() || defaultLabel,
      kind: mountKind,
      x: rack.x,
      y: rack.y,
      rackId: rack.id,
      startUnit: startU,
      unitHeight,
    })
    setLabelInput('')
  }

  const rows: Array<{ type: 'occupied'; item: SpaceMapPlacementInput; topU: number } | { type: 'free'; u: number }> = []
  let cursor = totalUnits
  while (cursor >= 1) {
    const occupant = slotMap.get(cursor)
    if (occupant) {
      const start = occupant.startUnit ?? cursor
      rows.push({ type: 'occupied', item: occupant, topU: cursor })
      cursor = start - 1
    } else {
      rows.push({ type: 'free', u: cursor })
      cursor -= 1
    }
  }

  return (
    <div className="soha-rack-elevation">
      <div className="soha-rack-elevation__head">
        <h3>
          {text('机柜 U 位绘制', 'Rack U-Slot Elevation')} · {rack.label}
        </h3>
        <Tag>{occupiedUnits}U / {totalUnits}U</Tag>
      </div>

      <div className="soha-rack-elevation__quick-add">
        <Select<MountKind>
          size="small"
          value={mountKind}
          style={{ width: 108 }}
          options={[
            { value: 'server', label: placementKindLabel('server', text) },
            { value: 'switch', label: placementKindLabel('switch', text) },
            { value: 'network_device', label: placementKindLabel('network_device', text) },
          ]}
          onChange={setMountKind}
        />
        <InputNumber
          size="small"
          min={1}
          max={12}
          value={unitHeight}
          suffix="U"
          style={{ width: 82 }}
          onChange={(v) => setUnitHeight(Math.max(1, Math.min(12, Number(v ?? 1))))}
        />
        <Input
          size="small"
          value={labelInput}
          placeholder={text('设备名（可选）', 'Asset label')}
          onChange={(e) => setLabelInput(e.target.value)}
        />
      </div>

      <Text type="secondary" style={{ fontSize: 11 }}>
        {text(
          `点击下方空闲 U 位即可上架 ${unitHeight}U ${placementKindLabel(mountKind, text)}`,
          `Click any green-ready U slot below to mount a ${unitHeight}U ${placementKindLabel(mountKind, text)}`,
        )}
      </Text>

      <div className="soha-rack-elevation__slots" role="list">
        {rows.map((row) => {
          if (row.type === 'occupied') {
            const item = row.item
            const h = item.unitHeight ?? 1
            const start = item.startUnit ?? 1
            const isSelected = item.id === selectedId
            return (
              <div
                key={item.id}
                role="listitem"
                className={`soha-rack-slot is-occupied is-${item.kind}${isSelected ? ' is-selected' : ''}`}
                style={{ minHeight: `${Math.min(Math.max(h * 20, 26), 68)}px` }}
                onClick={() => onSelect(item.id)}
              >
                <span className="soha-rack-slot__u">
                  U{start}{h > 1 ? `–${start + h - 1}` : ''}
                </span>
                <span className="soha-rack-slot__name">{item.label}</span>
                <Button
                  size="small"
                  type="text"
                  danger
                  icon={<DeleteOutlined />}
                  aria-label={text(`卸载 ${item.label}`, `Unmount ${item.label}`)}
                  onClick={(e) => {
                    e.stopPropagation()
                    onRemovePlacement(item.id)
                  }}
                />
              </div>
            )
          }
          const fits = canFit(row.u, unitHeight)
          return (
            <button
              key={`free-${row.u}`}
              type="button"
              disabled={!fits}
              className={`soha-rack-slot is-free${fits ? ' is-mountable' : ''}`}
              onClick={() => handleQuickMount(row.u)}
            >
              <span className="soha-rack-slot__u">U{row.u}</span>
              <span className="soha-rack-slot__hint">
                {fits ? (
                  <Space size={4}>
                    <PlusOutlined />
                    <span>{text(`上架 ${unitHeight}U`, `Mount ${unitHeight}U`)}</span>
                  </Space>
                ) : (
                  text('高度不足', 'Tight')
                )}
              </span>
            </button>
          )
        })}
      </div>
    </div>
  )
}

export function drawToolsForFloorKind(kind: 'office' | 'machine_room'): SpaceMapPlacementKind[] {
  return kind === 'machine_room'
    ? ['rack', 'server', 'switch', 'network_device']
    : ['seat']
}
