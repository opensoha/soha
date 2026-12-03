import {
  AimOutlined,
  ApartmentOutlined,
  EditOutlined,
  GlobalOutlined,
  ImportOutlined,
  RightOutlined,
  SafetyOutlined,
  SaveOutlined,
  WifiOutlined,
} from '@ant-design/icons'
import { Button, Tag } from 'antd'
import { useId, useState } from 'react'
import { Link } from 'react-router-dom'
import { ContextFeedback } from '@/components/context-feedback'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { localeText, useI18n } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { readableQueryData } from '@/utils/query-feedback'
import { EditDeviceDialog, ImportNetworkDialog } from './dialogs'
import {
  loadNetwork,
  machineRoomLocation,
  storageKey,
} from './model'
import type { NetworkGraph, NetworkNode, Translate } from './model'
import './network-preview.css'

const NODE_ICONS: Record<NetworkNode['kind'], typeof GlobalOutlined> = {
  gateway: GlobalOutlined,
  firewall: SafetyOutlined,
  switch: ApartmentOutlined,
  'access-point': WifiOutlined,
}

function kindLabel(kind: NetworkNode['kind'], text: Translate) {
  return {
    gateway: text('出口网关', 'Gateway'),
    firewall: text('防火墙', 'Firewall'),
    switch: text('交换机', 'Switch'),
    'access-point': text('无线接入点', 'Access point'),
  }[kind]
}

function DeviceStatus({ node, text }: { node: NetworkNode; text: Translate }) {
  return (
    <span className="soha-network-device-status" data-status={node.status}>
      {node.status === 'configured' ? text('已配置', 'Configured') : text('待配置', 'Planned')}
    </span>
  )
}

interface DeviceSelection {
  graph: NetworkGraph
  selectedId?: string
  onSelect: (id: string) => void
  text: Translate
}

function TopologyCanvas({ graph, selectedId, onSelect, text }: DeviceSelection) {
  const gridPattern = useId()
  return (
    <div className="soha-network-canvas-scroll">
      <div className="soha-network-canvas">
        <svg className="soha-network-diagram-grid" width="100%" height="100%" aria-hidden="true">
          <defs>
            <pattern id={gridPattern} width="18" height="18" patternUnits="userSpaceOnUse">
              <circle cx="1" cy="1" r="0.75" />
            </pattern>
          </defs>
          <rect width="100%" height="100%" fill={`url(#${gridPattern})`} />
        </svg>
        <svg
          className="soha-network-diagram-links"
          viewBox="0 0 100 100"
          preserveAspectRatio="none"
          aria-hidden="true"
        >
          {graph.links.map((link) => {
            const source = graph.nodes.find((node) => node.id === link.sourceId)
            const target = graph.nodes.find((node) => node.id === link.targetId)
            if (!source || !target) return null
            const midY = (source.y + target.y) / 2
            return (
              <polyline
                key={link.id}
                data-selected={source.id === selectedId || target.id === selectedId}
                points={`${source.x},${source.y} ${source.x},${midY} ${target.x},${midY} ${target.x},${target.y}`}
                vectorEffect="non-scaling-stroke"
              />
            )
          })}
        </svg>
        {graph.nodes.map((node) => {
          const Icon = NODE_ICONS[node.kind]
          return (
            <button
              key={node.id}
              type="button"
              className="soha-network-map-node"
              style={{ left: `${node.x}%`, top: `${node.y}%` }}
              aria-pressed={node.id === selectedId}
              onClick={() => onSelect(node.id)}
              title={node.name}
            >
              <Icon aria-hidden="true" className="soha-network-device-icon" />
              <span className="soha-network-map-node-text">
                <strong>{node.name}</strong>
                <small>{kindLabel(node.kind, text)}</small>
              </span>
            </button>
          )
        })}
        {graph.nodes.length === 0 && (
          <p className="soha-network-empty">{text('暂无设备，可以离线导入。', 'Import a topology to add devices.')}</p>
        )}
      </div>
    </div>
  )
}

function DeviceList({ graph, selectedId, onSelect, text }: DeviceSelection) {
  return (
    <section className="soha-network-device-list" aria-label={text('设备列表', 'Device list')}>
      <div className="soha-network-panel-head">
        <h2>{text('设备', 'Devices')}</h2>
        <span>{graph.nodes.length}</span>
      </div>
      <ul>
        {graph.nodes.map((node) => {
          const Icon = NODE_ICONS[node.kind]
          return (
            <li key={node.id}>
              <button
                type="button"
                className="soha-network-device-row"
                aria-pressed={node.id === selectedId}
                onClick={() => onSelect(node.id)}
                title={node.name}
              >
                <Icon aria-hidden="true" className="soha-network-device-icon" />
                <span className="soha-network-device-row-text">
                  <strong>{node.name}</strong>
                  <DeviceStatus node={node} text={text} />
                </span>
              </button>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

function DeviceInspector({
  graph, node, canLocate, onSelect, onEdit, text,
}: {
  graph: NetworkGraph
  node: NetworkNode
  canLocate: boolean
  onSelect: (id: string) => void
  onEdit: () => void
  text: Translate
}) {
  const location = canLocate ? machineRoomLocation(node.id) : undefined
  const adjacent = graph.links.filter((link) => link.sourceId === node.id || link.targetId === node.id)

  return (
    <>
      <div className="soha-network-inspector-content">
        <div className="soha-network-inspector-identity">
          <h3>{node.name}</h3>
          <DeviceStatus node={node} text={text} />
        </div>
        <dl className="soha-network-device-facts">
          <div><dt>{text('设备 ID', 'Device ID')}</dt><dd>{node.id}</dd></div>
          <div><dt>{text('类型', 'Type')}</dt><dd>{kindLabel(node.kind, text)}</dd></div>
        </dl>
        <div className="soha-network-inspector-actions">
          <Button icon={<EditOutlined />} onClick={onEdit}>{text('编辑设备', 'Edit device')}</Button>
          {location && (
            <Link className="soha-network-locator" to={location}>
              <AimOutlined aria-hidden="true" />
              {text('在机柜中定位', 'Locate in rack')}
            </Link>
          )}
        </div>
      </div>
      <section className="soha-network-neighbours" aria-label={text('直连设备', 'Direct connections')}>
        <div className="soha-network-panel-head">
          <h3>{text('直连设备', 'Direct connections')}</h3>
          <span>{adjacent.length}</span>
        </div>
        {adjacent.length === 0 ? (
          <p>{text('暂无直连设备。', 'No direct connections.')}</p>
        ) : (
          <ul>
            {adjacent.map((link) => {
              const otherId = link.sourceId === node.id ? link.targetId : link.sourceId
              const other = graph.nodes.find((item) => item.id === otherId)
              if (!other) return null
              return (
                <li key={link.id}>
                  <button type="button" className="soha-network-neighbour" onClick={() => onSelect(otherId)}>
                    <span className="soha-network-neighbour-text">
                      <strong>{other.name}</strong>
                      <small>{link.label}</small>
                    </span>
                    <RightOutlined aria-hidden="true" className="soha-network-device-icon" />
                  </button>
                </li>
              )
            })}
          </ul>
        )}
      </section>
    </>
  )
}

function NetworkWorkspace({ userId, text }: { userId: string; text: Translate }) {
  const [saved, setSaved] = useState(() => loadNetwork(userId))
  const [draft, setDraft] = useState<NetworkGraph>()
  const [selectedId, setSelectedId] = useState('core-switch')
  const [dialog, setDialog] = useState<{ type: 'edit' | 'import'; open: boolean }>()
  const [storageError, setStorageError] = useState<'failed' | 'conflict'>()
  const permissionQuery = usePermissionSnapshot()
  const canLocate = hasPermission(readableQueryData(permissionQuery)?.data, 'space_map.machine_room.view')
  const graph = draft ?? saved.graph
  const dirty = !!draft && JSON.stringify(draft) !== JSON.stringify(saved.graph)
  const selected = graph.nodes.find((node) => node.id === selectedId) ?? graph.nodes[0]
  const selection = { graph, selectedId: selected?.id, onSelect: setSelectedId, text }

  function closeDialog() {
    setDialog((current) => current && { ...current, open: false })
  }

  function saveDraft() {
    if (!dirty) return
    try {
      const storage = window.localStorage
      const key = storageKey(userId)
      if (storage.getItem(key) !== (saved.raw ?? null)) {
        setStorageError('conflict')
        return
      }
      const raw = JSON.stringify(graph)
      storage.setItem(key, raw)
      setSaved({ graph, state: 'saved', raw })
      setDraft(undefined)
      setStorageError(undefined)
    } catch {
      setStorageError('failed')
    }
  }

  const saveStatus = dirty
    ? text('有未保存的草稿', 'Unsaved draft')
    : saved.state === 'saved'
      ? text('已保存到本机', 'Saved on this browser')
      : text('示例拓扑', 'Example topology')

  const storageWarning = storageError === 'conflict'
    ? text(
      '其他标签页已修改本机记录。请在刷新页面前保留所需的草稿内容。',
      'Another tab changed the local copy. Keep any draft details you need before reloading.',
    )
    : storageError === 'failed'
      ? text('保存失败，草稿仍在当前页面。请检查浏览器本地存储后重试。', 'Saving failed. Your draft is still open. Check browser storage and retry.')
      : saved.state === 'corrupt'
        ? text('本机记录损坏，已载入示例。下一次保存将替换该记录。', 'The local copy is corrupt. The example is open and the next save will replace the local copy.')
        : saved.state === 'unavailable'
          ? text('浏览器本地存储不可用，已载入示例。', 'Browser storage is unavailable. The example is open.')
          : undefined

  return (
    <div className="soha-network-preview" data-ui>
      <header className="soha-network-preview-header">
        <div>
          <div className="soha-network-site-heading">
            <h1>{text('总部网络', 'Headquarters network')}</h1>
            <Tag>{text('模拟数据', 'Synthetic data')}</Tag>
          </div>
          <p>{text('此站点仅用于演示。变更保存在当前浏览器。', 'This is a demonstration site. Changes are stored in this browser.')}</p>
        </div>
        <div className="soha-network-toolbar">
          <span className="soha-network-save-status" role="status">{saveStatus}</span>
          <div className="soha-network-actions">
            {dirty && (
              <Button onClick={() => setDraft(undefined)}>{text('放弃草稿', 'Discard draft')}</Button>
            )}
            <Button icon={<ImportOutlined />} onClick={() => setDialog({ type: 'import', open: true })}>
              {text('离线导入', 'Offline import')}
            </Button>
            <Button type="primary" icon={<SaveOutlined />} onClick={saveDraft} disabled={!dirty}>
              {text('保存到本机', 'Save locally')}
            </Button>
          </div>
        </div>
      </header>
      {storageWarning && <ContextFeedback type="warning" title={storageWarning} />}
      <div className="soha-network-workspace">
        <DeviceList {...selection} />
        <section className="soha-network-topology" aria-label={text('站点拓扑', 'Site topology')}>
          <div className="soha-network-panel-head">
            <h2>{text('站点拓扑', 'Site topology')}</h2>
            <span>{text(`${graph.links.length} 条链路`, `${graph.links.length} links`)}</span>
          </div>
          <TopologyCanvas {...selection} />
        </section>
        <aside className="soha-network-inspector" aria-label={text('设备详情', 'Device details')}>
          <div className="soha-network-panel-head"><h2>{text('设备详情', 'Device details')}</h2></div>
          {selected ? (
            <DeviceInspector
              graph={graph}
              node={selected}
              canLocate={canLocate}
              onSelect={setSelectedId}
              onEdit={() => setDialog({ type: 'edit', open: true })}
              text={text}
            />
          ) : <p className="soha-network-no-selection">{text('暂无可检查的设备。', 'No devices to inspect.')}</p>}
        </aside>
      </div>
      {dialog?.type === 'edit' && selected && (
        <EditDeviceDialog
          node={selected}
          text={text}
          open={dialog.open}
          onApply={(node) => {
            setDraft({ ...graph, nodes: graph.nodes.map((item) => item.id === node.id ? node : item) })
            closeDialog()
          }}
          onCancel={closeDialog}
          afterClose={() => setDialog(undefined)}
        />
      )}
      {dialog?.type === 'import' && (
        <ImportNetworkDialog
          base={graph}
          text={text}
          open={dialog.open}
          onApply={(next) => {
            setDraft(next)
            closeDialog()
          }}
          onCancel={closeDialog}
          afterClose={() => setDialog(undefined)}
        />
      )}
    </div>
  )
}

export function SpaceNetworkPreviewPage() {
  const userId = useAuthStore((state) => state.user?.userId)
  const { localeCode } = useI18n()
  const text: Translate = (zh, en) => localeText(localeCode, zh, en)
  if (!userId) return <ContextFeedback title={text('请先登录以使用站点预览。', 'Sign in to use the site preview.')} />
  return <NetworkWorkspace key={userId} userId={userId} text={text} />
}
