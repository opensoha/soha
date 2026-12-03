import { Link } from 'react-router-dom'
import { useI18n } from '@/i18n'
import type { SpatialTelemetryNode } from './r3f/overview-r3f-theme'
import './platform-overview-telemetry.css'

export function PlatformOverviewTelemetry({
  nodes,
  unavailable,
}: {
  nodes: SpatialTelemetryNode[]
  unavailable: boolean
}) {
  const { localeCode } = useI18n()
  const chinese = localeCode === 'zh_CN'
  const statusNames = {
    primary: '',
    healthy: chinese ? '正常' : 'Healthy',
    warning: chinese ? '需关注' : 'Warning',
    critical: chinese ? '严重' : 'Critical',
    unknown: chinese ? '未知' : 'Unknown',
  }

  return (
    <div className="soha-platform-telemetry">
      {unavailable ? (
        <p role="status">
          {chinese ? '3D 不可用，已切换到 2D。' : '3D is unavailable. Showing 2D.'}
        </p>
      ) : null}
      <ul aria-label={chinese ? '集群拓扑节点' : 'Cluster topology nodes'}>
        {nodes.map((node) => {
          const status = node.status ?? 'unknown'
          const content = (
            <>
              <strong>{node.title ?? node.label}</strong>
              <span>{node.metric}</span>
              {statusNames[status] ? <span>{statusNames[status]}</span> : null}
            </>
          )
          return (
            <li key={node.id} data-node={node.id} data-tone={status}>
              {node.path ? <Link to={node.path}>{content}</Link> : <div>{content}</div>}
            </li>
          )
        })}
      </ul>
    </div>
  )
}
