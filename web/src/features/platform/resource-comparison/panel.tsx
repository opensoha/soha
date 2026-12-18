import { AutoComplete, Button, Select, Spin, Typography } from 'antd'
import { lazy, Suspense, useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ReadFeedback } from '@/components/request-feedback'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { toScopeKey } from '@/types'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { namespaceQueries } from '../cluster-resources/queries'
import { toClusterScope } from '../cluster-resources/scope'
import { clusterQueries } from '../clusters/queries'
import { comparisonKinds, type ComparisonKind, type ComparisonTarget } from './kinds'
import { ComparisonManifestError, omittedAnnotations, omittedMetadataFields } from './normalize'
import { comparisonQueries } from './queries'
import './styles.css'

const K8sYamlEditor = lazy(async () => {
  const module = await import('@/components/k8s-yaml-editor')
  return { default: module.K8sYamlEditor }
})

const { Text } = Typography

interface Selection {
  environment?: string
  clusterId?: string
  namespace: string
  name: string
}

function useComparisonSide({
  initialTarget,
  kind,
  permissionEpoch,
  authorized,
  sessionGeneration,
}: {
  initialTarget?: ComparisonTarget
  kind: ComparisonKind
  permissionEpoch: number
  authorized: boolean
  sessionGeneration: number
}) {
  const id = useId()
  const [selection, setSelection] = useState<Selection>({
    clusterId: initialTarget?.clusterId || undefined,
    namespace: initialTarget?.namespace || '',
    name: initialTarget?.name || '',
  })
  const [namespace, setNamespace] = useState(selection.namespace)
  const [confirmed, setConfirmed] = useState(() =>
    initialTarget?.clusterId && initialTarget.namespace && initialTarget.name ? selection : null,
  )
  const [revision, setRevision] = useState(0)
  const scope = toScopeKey(selection.clusterId, namespace)
  const names = useQuery(comparisonQueries.names(kind, scope, permissionEpoch, authorized))
  const namespaces = useQuery({
    ...namespaceQueries.list(toClusterScope(selection.clusterId)),
    enabled: authorized && Boolean(selection.clusterId),
  })
  const query = useQuery(
    comparisonQueries.manifest(
      kind,
      toScopeKey(confirmed?.clusterId, confirmed?.namespace),
      confirmed?.name.trim() ?? '',
      [id, sessionGeneration, permissionEpoch, revision],
      authorized && Boolean(confirmed),
    ),
  )

  function change(next: Selection) {
    setConfirmed(null)
    setSelection(next)
    if (next.namespace !== selection.namespace || next.clusterId !== selection.clusterId) {
      setNamespace('')
    }
  }

  function confirm() {
    if (confirmed) {
      void query.refetch()
      return
    }
    setNamespace(selection.namespace.trim())
    setRevision((value) => value + 1)
    setConfirmed(selection)
  }

  // Keep the last authorized snapshot while a same-target refetch is pending.
  const result = confirmed && authorized && query.isSuccess ? readableQueryData(query) : undefined
  return { selection, change, confirm, namespaces, names, setNamespace, query, result, confirmed }
}

type Side = ReturnType<typeof useComparisonSide>

function options(values: string[]) {
  return [...new Set(values)].sort().map((value) => ({ value, label: value }))
}

function manifestError(error: Error | null, zh: boolean) {
  if (error instanceof ComparisonManifestError) {
    switch (error.code) {
      case 'wrongIdentity':
        return zh
          ? '返回的资源与所选目标不一致。'
          : 'The returned resource does not match the selection.'
      case 'invalidBinary':
        return zh ? 'ConfigMap 二进制数据格式错误。' : 'ConfigMap contains invalid binary data.'
      case 'conflictingKey':
        return zh
          ? 'ConfigMap 的同一个键同时存在于文本和二进制数据中。'
          : 'The same ConfigMap key appears in both text and binary data.'
      default:
        return zh ? '无法解析资源清单。' : 'The resource manifest could not be parsed.'
    }
  }
  return zh ? '读取失败。' : 'Resource read failed.'
}

function ComparisonSide({
  side,
  clusters,
  clusterLoading,
  label,
  authorized,
  checkingPermission,
  permissionUnavailable,
  zh,
}: {
  side: Side
  clusters: { id: string; name: string; environment: string }[]
  clusterLoading: boolean
  label: string
  authorized: boolean
  checkingPermission: boolean
  permissionUnavailable: boolean
  zh: boolean
}) {
  const { selection, change, confirm, namespaces, names, setNamespace, query, result } = side
  const environmentLabel = zh ? '环境' : 'Environment'
  const clusterLabel = zh ? '集群' : 'Cluster'
  const namespaceLabel = zh ? '命名空间' : 'Namespace'
  const nameLabel = zh ? '资源名称' : 'Resource name'
  const environment =
    selection.environment ?? clusters.find((item) => item.id === selection.clusterId)?.environment
  const matchingClusters = clusters.filter(
    (item) => !environment || item.environment === environment,
  )
  const enabled =
    authorized &&
    Boolean(selection.clusterId && selection.namespace.trim() && selection.name.trim())
  return (
    <section className="soha-resource-comparison-side" aria-label={label}>
      <h3>{label}</h3>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (enabled && !query.isFetching) confirm()
        }}
      >
        <div className="soha-resource-comparison-fields">
          <label>
            <span>{environmentLabel}</span>
            <Select
              aria-label={`${label} · ${environmentLabel}`}
              value={environment || ''}
              options={[
                { value: '', label: zh ? '所有环境' : 'All environments' },
                ...options(clusters.map((item) => item.environment).filter(Boolean)),
              ]}
              onChange={(value) => change({ environment: value, namespace: '', name: '' })}
              disabled={!authorized}
            />
          </label>
          <label>
            <span>{clusterLabel}</span>
            <Select
              aria-label={`${label} · ${clusterLabel}`}
              value={selection.clusterId}
              options={matchingClusters.map((item) => ({ value: item.id, label: item.name }))}
              onChange={(clusterId) => change({ ...selection, clusterId, namespace: '', name: '' })}
              placeholder={zh ? '选择集群' : 'Select cluster'}
              showSearch={{ optionFilterProp: 'label' }}
              disabled={!authorized}
              loading={clusterLoading}
            />
          </label>
          <label>
            <span>{namespaceLabel}</span>
            <AutoComplete
              aria-label={`${label} · ${namespaceLabel}`}
              value={selection.namespace}
              options={options((readableQueryData(namespaces) ?? []).map((item) => item.name))}
              onChange={(value) => change({ ...selection, namespace: value, name: '' })}
              onBlur={() => setNamespace(selection.namespace.trim())}
              onSelect={setNamespace}
              placeholder={zh ? '选择或输入命名空间' : 'Select or enter namespace'}
              disabled={!authorized || !selection.clusterId}
              showSearch={{ filterOption: true }}
            />
          </label>
          <label>
            <span>{nameLabel}</span>
            <AutoComplete
              aria-label={`${label} · ${nameLabel}`}
              value={selection.name}
              options={options((readableQueryData(names) ?? []).map((item) => item.name))}
              onChange={(value) => change({ ...selection, name: value })}
              placeholder={zh ? '选择或输入资源名称' : 'Select or enter name'}
              disabled={!authorized || !selection.namespace.trim()}
              showSearch={{ filterOption: true }}
            />
          </label>
        </div>
        <div className="soha-resource-comparison-side-status" aria-live="polite">
          <Button htmlType="submit" disabled={!enabled} loading={authorized && query.isFetching}>
            {side.confirmed
              ? zh
                ? '重新读取'
                : 'Reload resource'
              : zh
                ? '读取资源'
                : 'Load resource'}
          </Button>
          {checkingPermission ? (
            <Text type="secondary">{zh ? '正在确认读取权限…' : 'Checking access…'}</Text>
          ) : permissionUnavailable ? (
            <Text type="danger" role="alert">
              {zh ? '无法确认读取权限' : 'Read access could not be verified'}
            </Text>
          ) : !authorized ? (
            <Text type="danger" role="alert">
              {zh ? '无权读取所选类型' : 'No read access to this kind'}
            </Text>
          ) : result ? (
            <Text type="secondary">
              {[
                [selection.namespace, selection.name].join('/'),
                result.uid ? `UID ${result.uid}` : undefined,
                result.resourceVersion ? `RV ${result.resourceVersion}` : undefined,
              ]
                .filter(Boolean)
                .join(' · ')}
            </Text>
          ) : side.confirmed && query.isError && !queryAccessDenied(query) ? (
            <Text type="danger" role="alert">
              {manifestError(query.error, zh)}
            </Text>
          ) : null}
        </div>
      </form>
      <ReadFeedback query={query} label={label} />
      <ReadFeedback query={namespaces} label={`${label} · ${namespaceLabel}`} />
      <ReadFeedback query={names} label={`${label} · ${nameLabel}`} />
    </section>
  )
}

export default function ComparisonPanel({
  initialKind,
  initialTarget,
  editorHeight = 'clamp(280px, 45vh, 580px)',
}: {
  initialKind: ComparisonKind
  initialTarget?: ComparisonTarget
  editorHeight?: string
}) {
  const { localeCode } = useI18n()
  const [kind, setKind] = useState(initialKind)
  return (
    <ComparisonWorkspace
      key={kind}
      kind={kind}
      onKindChange={setKind}
      initialTarget={kind === initialKind ? initialTarget : undefined}
      editorHeight={editorHeight}
      zh={localeCode === 'zh_CN'}
    />
  )
}

function ComparisonWorkspace({
  kind,
  onKindChange,
  initialTarget,
  editorHeight,
  zh,
}: {
  kind: ComparisonKind
  onKindChange: (kind: ComparisonKind) => void
  initialTarget?: ComparisonTarget
  editorHeight: string
  zh: boolean
}) {
  const snapshot = usePermissionSnapshot()
  const permissions = snapshot.data?.data
  const sessionGeneration = useAuthStore((state) => state.sessionGeneration)
  const authenticated = useAuthStore((state) => state.isAuthenticated())
  const checkingPermission = authenticated && (snapshot.isPending || snapshot.isFetching)
  const permissionEpoch = snapshot.dataUpdatedAt
  const authorized =
    authenticated &&
    snapshot.isSuccess &&
    !checkingPermission &&
    hasPermission(permissions, comparisonKinds[kind].permission)
  const clustersQuery = useQuery(clusterQueries.list(authenticated))
  const clusters = readableQueryData(clustersQuery) ?? []
  const left = useComparisonSide({
    initialTarget,
    kind,
    authorized,
    permissionEpoch,
    sessionGeneration,
  })
  const right = useComparisonSide({ kind, authorized, permissionEpoch, sessionGeneration })
  const same = left.result?.content === right.result?.content
  const comparisonTime = new Date(Math.max(left.query.dataUpdatedAt, right.query.dataUpdatedAt))
  const sideProps = {
    clusters,
    clusterLoading: clustersQuery.isFetching,
    authorized,
    checkingPermission,
    permissionUnavailable: snapshot.isError && !queryAccessDenied(snapshot),
    zh,
  }
  return (
    <div className="soha-resource-comparison">
      <label className="soha-resource-comparison-kind">
        <span>{zh ? '两侧资源类型' : 'Resource kind for both sides'}</span>
        <Select
          aria-label={zh ? '两侧资源类型' : 'Resource kind for both sides'}
          value={kind}
          onChange={onKindChange}
          options={(Object.keys(comparisonKinds) as ComparisonKind[]).map((value) => ({
            value,
            label: comparisonKinds[value].kind,
            disabled:
              value !== kind && !hasPermission(permissions, comparisonKinds[value].permission),
          }))}
        />
      </label>
      <ReadFeedback query={snapshot} label={zh ? '读取权限' : 'Read access'} />
      <ReadFeedback query={clustersQuery} label={zh ? '集群列表' : 'Cluster list'} />
      <div className="soha-resource-comparison-sides">
        <ComparisonSide side={left} label={zh ? '左侧' : 'Left'} {...sideProps} />
        <ComparisonSide side={right} label={zh ? '右侧' : 'Right'} {...sideProps} />
      </div>
      {left.result && right.result ? (
        <section aria-label={zh ? '对比结果' : 'Comparison result'}>
          <div className="soha-resource-comparison-result">
            <Text type="secondary">
              {zh ? '读取完成时间' : 'Read completed'}{' '}
              <time dateTime={comparisonTime.toISOString()}>
                {comparisonTime.toLocaleString(zh ? 'zh-CN' : 'en-US')}
              </time>
            </Text>
          </div>
          {same ? (
            <div className="soha-resource-comparison-empty" role="status">
              {zh ? '未发现语义差异' : 'No semantic differences'}
            </div>
          ) : (
            <Suspense fallback={<Spin />}>
              <K8sYamlEditor
                key={JSON.stringify([sessionGeneration, kind, left.confirmed, right.confirmed])}
                readOnly
                mode="comparison"
                original={left.result.content}
                value={right.result.content}
                editorHeight={editorHeight}
              />
            </Suspense>
          )}
        </section>
      ) : (
        <div className="soha-resource-comparison-empty" role="status">
          {left.query.isFetching || right.query.isFetching
            ? zh
              ? '正在读取所选资源…'
              : 'Reading selected resources…'
            : zh
              ? '两侧资源均读取成功后显示差异。'
              : 'A comparison appears after both resources are loaded.'}
        </div>
      )}
      <details className="soha-resource-comparison-rules">
        <summary>{zh ? '查看归一化规则' : 'View normalization rules'}</summary>
        <p>
          {zh
            ? '忽略状态、所选命名空间、运行时元数据与部署历史注解。卷和挂载按标识排序，保留容器、环境变量、命令和参数顺序。ConfigMap 二进制键只显示解码字节数和 SHA-256。'
            : 'The comparison excludes status, the selected namespace, runtime metadata and deployment-history annotations. Volumes and mounts use stable ordering. Containers, environment variables, commands and arguments retain their order. ConfigMap binary keys display decoded byte counts and SHA-256.'}
        </p>
        <code>{omittedMetadataFields.map((field) => `metadata.${field}`).join(', ')}</code>
        <br />
        <code>{omittedAnnotations.join(', ')}</code>
      </details>
    </div>
  )
}
