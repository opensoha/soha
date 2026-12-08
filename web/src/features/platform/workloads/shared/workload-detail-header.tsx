import { KubernetesResourceActionsMenu } from '@/features/platform/shared/kubernetes-resource-actions-menu'
import {
  buildResourceComparisonPath,
  comparisonKindFromName,
} from '../../resource-comparison/kinds'
import { WorkloadFinOpsEntry } from '../../workload-finops/entry'
import { isFinOpsKind } from '../../workload-finops/kinds'
import { ArrowLeftOutlined } from '@ant-design/icons'
import type { MenuProps } from 'antd'
import { Typography } from 'antd'
import type { ReactNode } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { MetadataTag } from '@/components/status-tag'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { resourceCollectionPath } from '../../shared/resource-collection-path'
import './workload-detail-layout.css'

const COMPARE_ACTION_KEY = '__soha_compare_resource__'

/** Presentation only: resource owners retain refresh, permissions and operation lifecycles. */
export function WorkloadDetailHeader({
  kind,
  clusterId,
  name,
  namespace,
  namespaceContent,
  status,
  facts,
  actions,
  overflowActions,
  overflowMenuItems,
  onOverflowMenuSelect,
  backTo,
  backLabel,
}: {
  kind: string
  clusterId?: string | null
  name: string
  namespace?: string | null
  namespaceContent?: ReactNode
  status?: ReactNode
  facts?: ReactNode
  actions?: ReactNode
  overflowActions?: ReactNode
  overflowMenuItems?: MenuProps['items']
  onOverflowMenuSelect?: (key: string) => void
  backTo?: string
  backLabel?: string
}) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const location = useLocation()
  const navigate = useNavigate()
  const comparisonKind = comparisonKindFromName(kind)
  const hasNamespace = namespace && namespace !== '—' && namespace !== '-'
  const resourceTarget =
    clusterId && hasNamespace && name ? { clusterId, namespace, name } : undefined
  const resourceKey = resourceTarget
    ? JSON.stringify([comparisonKind, clusterId, namespace, name])
    : undefined
  const { namespace: listNamespace } = usePlatformScopeStore()
  const collection = backTo ?? location.pathname.split('/').slice(0, -1).join('/')
  const href = resourceCollectionPath(
    collection,
    location.search,
    namespace && namespace !== '-' && namespace !== '—' ? listNamespace : null,
  )
  const mergedOverflowItems: NonNullable<MenuProps['items']> = [
    ...(overflowMenuItems ?? []),
    ...(comparisonKind && resourceTarget
      ? [{ key: COMPARE_ACTION_KEY, label: zh ? '差异对比' : 'Compare' }]
      : []),
  ]
  return (
    <header className="soha-workload-detail-header">
      <div className="soha-workload-detail-header-surface">
        <div className="soha-workload-detail-title-row">
          <div className="soha-workload-detail-title">
            <Link
              className="soha-workload-detail-back"
              to={href}
              aria-label={backLabel ?? (zh ? `返回${kind}列表` : `Back to ${kind} list`)}
            >
              <ArrowLeftOutlined />
            </Link>
            <span className="soha-workload-detail-kind-pill">{kind}</span>
            <h1>{name}</h1>
            <Typography.Text copyable={{ text: name }} />
          </div>
          <div className="soha-workload-detail-actions">
            {actions}
            {comparisonKind && isFinOpsKind(comparisonKind) && resourceTarget ? (
              <WorkloadFinOpsEntry
                key={`finops:${resourceKey}`}
                kind={comparisonKind}
                target={resourceTarget}
              />
            ) : null}
            {overflowActions}
            {mergedOverflowItems.length > 0 ? (
              <KubernetesResourceActionsMenu
                resourceLabel={kind}
                name={name}
                localeCode={localeCode}
                items={mergedOverflowItems}
                onSelect={(key) => {
                  if (key === COMPARE_ACTION_KEY && comparisonKind && resourceTarget) {
                    navigate(buildResourceComparisonPath(comparisonKind, resourceTarget))
                    return
                  }
                  onOverflowMenuSelect?.(key)
                }}
              />
            ) : null}
          </div>
        </div>
        <div className="soha-workload-detail-meta">
          {status}
          {namespace && namespace !== '—' && namespace !== '-' && (
            <MetadataTag
              tone="blue"
              title={namespace}
              className="soha-workload-detail-namespace"
              label={<span>{namespaceContent ?? namespace}</span>}
            />
          )}
          {facts}
        </div>
      </div>
    </header>
  )
}
