import { useMemo } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Spin } from 'antd'
import { ContextFeedback } from '@/components/context-feedback'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import {
  comparisonKinds,
  isComparisonKind,
  type ComparisonKind,
  type ComparisonTarget,
} from './kinds'
import ComparisonPanel from './panel'

export function ResourceComparisonPage() {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const [searchParams] = useSearchParams()
  const permissionQuery = usePermissionSnapshot()

  const kindParam = searchParams.get('kind')
  const requestedKind = isComparisonKind(kindParam) ? kindParam : undefined
  const permissions = readableQueryData(permissionQuery)?.data
  const permittedKind = useMemo(
    () =>
      permissions
        ? (Object.keys(comparisonKinds) as ComparisonKind[]).find((kind) =>
            hasPermission(permissions, comparisonKinds[kind].permission),
          )
        : undefined,
    [permissions],
  )
  const initialKind = requestedKind ?? permittedKind ?? (permissionQuery.isPending ? undefined : 'deployments')
  const clusterId = searchParams.get('clusterId')?.trim() || undefined
  const namespace = searchParams.get('namespace')?.trim() || undefined
  const name = searchParams.get('name')?.trim() || ''
  const noAccessibleKind = permissionQuery.isSuccess && !requestedKind && !permittedKind

  const initialTarget = useMemo<ComparisonTarget | undefined>(
    () => (clusterId || namespace || name ? { clusterId, namespace, name } : undefined),
    [clusterId, namespace, name],
  )
  const panelKey = `${initialKind ?? ''}:${clusterId ?? ''}:${namespace ?? ''}:${name}`

  return (
    <div className="soha-page soha-resource-comparison-page">
      <h1 className="soha-resource-comparison-sr-only">
        {zh ? '资源差异对比' : 'Resource Comparison'}
      </h1>
      <section className="soha-resource-comparison-surface">
        {noAccessibleKind ? (
          <ContextFeedback
            type="warning"
            showIcon
            message={zh ? '无可对比的资源读取权限' : 'No resource comparison access'}
          />
        ) : null}
        {initialKind ? (
          <ComparisonPanel
            key={panelKey}
            initialKind={initialKind}
            initialTarget={initialTarget}
            editorHeight="clamp(400px, 60vh, 760px)"
          />
        ) : (
          <div className="soha-section-center">
            <Spin />
          </div>
        )}
      </section>
    </div>
  )
}
