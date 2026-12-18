import { analyzeK8sYaml } from '@/components/k8s-yaml-analysis'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { clusterQueries } from '@/features/platform/clusters/queries'
import { usePlatformMutation } from '@/features/platform/shared/use-platform-mutation'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { createUUID } from '@/utils/uuid'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Select, Spin, Typography } from 'antd'
import {
  lazy,
  Suspense,
  useDeferredValue,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from 'react'
import { isMap, isScalar, isSeq, parseAllDocuments, visit } from 'yaml'
import { ResourceRows, type GeneratedYaml } from './resource-rows'
import { buildResourceCreateRequest, resolveCreateEntryAvailability } from '../model'
import { resourceCreationMutations } from '../mutations'
import { resourceCreationQueries } from '../queries'
import '../styles.css'
import type { ResourceCreateContext, ResourceCreateRequest, ResourcePreflight } from '../types'
import { ResourcePreflightTable } from './preflight-table'
import { ResourceCreateResultTable } from './result-table'

const { Text, Title } = Typography

const K8sYamlEditor = lazy(async () => {
  const module = await import('@/components/k8s-yaml-editor')
  return { default: module.K8sYamlEditor }
})

interface CreateShellProps {
  readonly allowGlobalYaml: boolean
  readonly context: ResourceCreateContext
  readonly targets: readonly ResourceCreateContext[]
  readonly onClose?: () => void
}

interface CreateReview {
  request: ResourceCreateRequest
  preflight: ResourcePreflight
  idempotencyKey: string
}

function maskedPreview(content: string) {
  const documents = parseAllDocuments(content)
  let masked = false
  for (const document of documents) {
    if (document.errors.length) return undefined
    const kind = document.get('kind', true)
    if (isScalar(kind) && kind.value === 'Secret') {
      for (const section of ['data', 'stringData']) {
        const fields = document.get(section, true)
        if (!isMap(fields)) continue
        for (const { key } of fields.items) {
          if (!isScalar(key)) continue
          document.setIn([section, key.value], '••••')
          masked = true
        }
      }
    }
    visit(document, {
      Pair: (_key, pair) => {
        if (!isScalar(pair.key) || pair.key.value !== 'env' || !isSeq(pair.value)) return
        for (const variable of pair.value.items) {
          if (!isMap(variable) || !variable.has('value')) continue
          variable.set('value', '••••')
          masked = true
        }
      },
    })
  }
  return masked ? documents.map((document) => document.toString()).join('') : undefined
}

function scopeOptions(
  clusterId: string,
  target: Pick<ResourceCreateRequest, 'expectedKind' | 'expectedApiVersion' | 'resourceGroup'>,
  namespace?: string,
) {
  return resourceCreationQueries.scopeDecision(clusterId, {
    action: 'create',
    kind: target.expectedKind ?? '',
    resourceGroup: target.resourceGroup || 'platform',
    apiVersion: target.expectedApiVersion,
    namespace,
  })
}

export function CreateShell({ context, allowGlobalYaml, targets, onClose }: CreateShellProps) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const queryClient = useQueryClient()
  const namespaceId = useId()
  const { clusterId } = context
  const [draft, setDraft] = useState('')
  const [generated, setGenerated] = useState<GeneratedYaml>()
  const [generating, setGenerating] = useState(false)
  const [pendingRows, setPendingRows] = useState(false)
  const [revealed, setRevealed] = useState(false)
  const [namespaceOverride, setNamespaceOverride] = useState<{ kind?: string; value?: string }>()
  const baseline = generated?.content ?? ''
  const deferredDraft = useDeferredValue(draft)
  const analysis = useMemo(() => analyzeK8sYaml(deferredDraft, zh), [deferredDraft, zh])
  const { resources, issues } = analysis
  const first = resources[0]
  const template = targets.find(
    (item) => item.expectedKind === first?.kind && item.expectedApiVersion === first?.apiVersion,
  )
  const prepared = generated?.prepared
  const usePrepared =
    prepared &&
    first?.kind === prepared.expectedKind &&
    first.apiVersion === prepared.expectedApiVersion &&
    targets.some((item) => item.expectedKind === generated.context.expectedKind)
  const scoped = usePrepared ? generated.context : template
  const target = usePrepared ? prepared : scoped
  const globalYaml = resources.length > 1 || !target
  const namespaced = scoped?.scopeMode === 'namespace'
  const namespaceTarget = globalYaml
    ? targets.find(
        (item) =>
          item.scopeMode === 'namespace' &&
          resources.some(
            (resource) =>
              !resource.namespace &&
              resource.kind === item.expectedKind &&
              resource.apiVersion === item.expectedApiVersion,
          ),
      )
    : namespaced && !first?.namespace
      ? scoped
      : undefined
  const yamlNamespace =
    namespaceOverride && namespaceOverride.kind === namespaceTarget?.expectedKind
      ? namespaceOverride.value
      : (namespaceTarget ?? scoped)?.defaultNamespace
  const list = resources.find((resource) => resource.kind === 'List')
  const yamlBlock = list
    ? zh
      ? '请用 --- 分隔资源，不支持 kind: List。'
      : 'Separate resources with --- instead of kind: List.'
    : resources.length > 20
      ? zh
        ? '每次最多创建 20 个资源。'
        : 'Create up to 20 resources at a time.'
      : resources.length > 0 && globalYaml && !allowGlobalYaml
        ? zh
          ? '当前权限仅支持创建已授权的单个资源。'
          : 'Only a single authorized resource is allowed.'
        : undefined
  // Namespace authorization needs the resource name, which only preflight receives.
  const needsScopeDecision = !globalYaml && target?.expectedKind !== 'Namespace'
  const masked = useMemo(
    () => (!revealed && baseline && draft === baseline ? maskedPreview(baseline) : undefined),
    [revealed, draft, baseline],
  )
  const [review, setReview] = useState<CreateReview>()
  const [reviewing, setReviewing] = useState(false)
  const reviewInFlight = useRef(false)
  const revision = useRef(0)
  const summary = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (generated) summary.current?.scrollIntoView?.({ block: 'start' })
  }, [generated])
  const reviewPanel = useRef<HTMLElement>(null)
  useEffect(() => {
    if (review) reviewPanel.current?.scrollIntoView?.({ block: 'nearest' })
  }, [review])
  const clustersQuery = useQuery({ ...clusterQueries.list(), enabled: Boolean(clusterId) })
  const clusterName = readableQueryData(clustersQuery)?.find(
    (cluster) => cluster.id === clusterId,
  )?.name
  const namespacesQuery = useQuery({
    ...resourceCreationQueries.namespaces(clusterId),
    enabled: Boolean(clusterId && targets.some((target) => target.scopeMode === 'namespace')),
  })
  const namespaceOptions = (readableQueryData(namespacesQuery) ?? []).map((item) => item.name)

  const defaultNamespace = globalYaml
    ? yamlNamespace
    : namespaced
      ? first?.namespace || yamlNamespace
      : undefined
  const needsNamespace = !globalYaml && namespaced && !defaultNamespace
  const decision = useQuery({
    ...scopeOptions(clusterId, target ?? context, defaultNamespace),
    enabled: Boolean(clusterId && needsScopeDecision && !needsNamespace),
  })
  const availability = resolveCreateEntryAvailability({
    clusterId,
    decision: readableQueryData(decision),
    error: decision.isError ? decision.error : null,
    isLoading: decision.isPending,
    localeCode,
  })
  const scopeAllowed = !needsScopeDecision || (!needsNamespace && !availability.disabled)

  const preflightMutation = usePlatformMutation(resourceCreationMutations.preflight(), {
    label: ['资源预检', 'Resource preflight'],
    target: (v) =>
      [v.clusterId, v.request.defaultNamespace, v.request.expectedKind || 'Kubernetes']
        .filter(Boolean)
        .join(' / '),
    readOnly: true,
  })
  const executeMutation = usePlatformMutation(resourceCreationMutations.execute(queryClient), {
    label: ['创建资源', 'Create resources'],
    target: (v) =>
      [v.clusterId, v.request.defaultNamespace, v.request.expectedKind || 'Kubernetes']
        .filter(Boolean)
        .join(' / '),
  })
  const blocked = executeMutation.blocked || generating
  useEffect(
    () => () => {
      revision.current += 1
    },
    [],
  )
  function clearReview() {
    revision.current += 1
    setReview(undefined)
    preflightMutation.reset()
    executeMutation.reset()
  }

  async function canCreate(
    target: Pick<ResourceCreateRequest, 'expectedKind' | 'expectedApiVersion' | 'resourceGroup'>,
    namespace?: string,
  ) {
    if (!target.expectedKind || target.expectedKind === 'Namespace') return true
    try {
      const current = await queryClient.fetchQuery(scopeOptions(clusterId, target, namespace))
      return !resolveCreateEntryAvailability({
        clusterId,
        decision: current,
        isLoading: false,
        localeCode,
      }).disabled
    } catch {
      return false
    }
  }

  const yamlReady =
    !pendingRows &&
    draft === deferredDraft &&
    resources.length > 0 &&
    issues.length === 0 &&
    !yamlBlock &&
    scopeAllowed

  async function runPreflight() {
    if (!clusterId || blocked || reviewInFlight.current || !yamlReady) return
    clearReview()
    const currentRevision = revision.current
    reviewInFlight.current = true
    setReviewing(true)
    try {
      const request = globalYaml
        ? buildResourceCreateRequest(
            { clusterId, source: 'global_yaml' },
            draft,
            'yaml',
            defaultNamespace,
          )
        : buildResourceCreateRequest(
            scoped ?? context,
            draft,
            generated && generated.context.expectedKind === scoped?.expectedKind ? 'form' : 'yaml',
            defaultNamespace,
            usePrepared ? prepared : undefined,
          )
      if (!(await canCreate(request, defaultNamespace)) || currentRevision !== revision.current)
        return
      const preflight = await preflightMutation
        .mutateAsync({ clusterId, request })
        .catch(() => undefined)
      if (preflight && currentRevision === revision.current) {
        setReview({ request, preflight, idempotencyKey: createUUID() })
      }
    } finally {
      reviewInFlight.current = false
      if (currentRevision !== revision.current) preflightMutation.reset()
      setReviewing(false)
    }
  }

  const canExecute = Boolean(
    review?.preflight?.ready &&
    review.request.defaultNamespace === defaultNamespace &&
    (review.request.source === 'global_yaml') === globalYaml &&
    review.preflight.contentHash &&
    !reviewing &&
    yamlReady &&
    !blocked &&
    !executeMutation.isSuccess,
  )
  function execute() {
    if (!review || !canExecute) return
    executeMutation.mutate({
      clusterId,
      idempotencyKey: review.idempotencyKey,
      request: review.request,
    })
  }

  if (!clusterId) {
    return (
      <ManagementState
        compact
        description={zh ? '请先选择集群。' : 'Select a cluster first.'}
        kind="select-scope"
      />
    )
  }

  return (
    <div className="soha-resource-create-shell">
      <ReadFeedback
        canRead={clustersQuery.isEnabled}
        query={clustersQuery}
        label={zh ? '集群目录' : 'Clusters'}
      />
      <ReadFeedback
        canRead={namespacesQuery.isEnabled}
        query={namespacesQuery}
        label={zh ? '命名空间' : 'Namespaces'}
      />
      <ReadFeedback
        canRead={decision.isEnabled}
        query={decision}
        label={zh ? '创建权限' : 'Create permission'}
      />

      {preflightMutation.feedback}
      {executeMutation.feedback}

      <div className="soha-resource-create-toolbar">
        {targets.length > 0 && <Text strong>{zh ? '表单创建' : 'Form builder'}</Text>}
        <Text className="soha-resource-create-cluster-hint" type="secondary">
          {zh ? '集群' : 'Cluster'} · {clusterName || clusterId}
        </Text>
      </div>

      <ResourceRows
        targets={targets}
        initialKind={context.expectedKind}
        allowGlobalYaml={allowGlobalYaml}
        namespaceOptions={namespaceOptions}
        namespaceLoading={namespacesQuery.isLoading}
        disabled={blocked || reviewing}
        edited={draft !== baseline}
        canCreate={canCreate}
        onChange={(hasRows) => {
          clearReview()
          setPendingRows(hasRows)
        }}
        onGenerating={(active) => {
          if (active) clearReview()
          setGenerating(active)
        }}
        onGenerated={(result) => {
          setGenerated(result)
          setDraft(result.content)
          setNamespaceOverride(undefined)
          setRevealed(false)
          setPendingRows(false)
        }}
      />
      {pendingRows && draft && (
        <div className="soha-resource-create-discard">
          <span>{zh ? '表单变更尚未生成到 YAML。' : 'Form changes are not in the YAML yet.'}</span>
          <Button size="small" disabled={blocked} onClick={() => setPendingRows(false)}>
            {zh ? '仅使用当前 YAML' : 'Use current YAML only'}
          </Button>
        </div>
      )}
      <div ref={summary} className="soha-create-yaml-summary" role="status">
        {resources.length ? (
          <>
            <Text strong>
              {zh ? `识别到 ${resources.length} 个资源` : `Resources: ${resources.length}`}
            </Text>
            {resources.slice(0, 20).map(({ line, kind, name, namespace }) => (
              <span key={line} className="soha-create-yaml-resource">
                {kind} ·{' '}
                {[namespace || (!globalYaml ? defaultNamespace : undefined), name]
                  .filter(Boolean)
                  .join('/') || '—'}
              </span>
            ))}
          </>
        ) : (
          <Text type="secondary">
            {zh
              ? '输入 Kubernetes YAML，多个资源用 --- 分隔。'
              : 'Enter Kubernetes YAML. Separate resources with ---.'}
          </Text>
        )}
      </div>

      {namespaceTarget ? (
        <div className="soha-resource-create-namespace">
          <label htmlFor={namespaceId}>{zh ? '默认命名空间' : 'Default namespace'}</label>
          <Select
            allowClear
            disabled={blocked}
            id={namespaceId}
            loading={namespacesQuery.isLoading}
            options={namespaceOptions.map((name) => ({ label: name, value: name }))}
            placeholder={zh ? '请选择命名空间' : 'Select a namespace'}
            showSearch={{ optionFilterProp: 'label' }}
            value={yamlNamespace}
            onChange={(value) => {
              if (blocked) return
              setNamespaceOverride({ kind: namespaceTarget.expectedKind, value })
              clearReview()
            }}
          />
        </div>
      ) : null}

      {decision.isEnabled && !scopeAllowed ? (
        <ManagementState
          compact
          kind={decision.isPending ? 'loading' : decision.isError ? 'error' : 'no-permission'}
          description={availability.reason}
          actions={
            decision.isError ? (
              <Button loading={decision.isFetching} onClick={() => void decision.refetch()}>
                {zh ? '重试读取创建权限' : 'Retry create permission lookup'}
              </Button>
            ) : undefined
          }
        />
      ) : null}

      {masked ? (
        <section className="soha-resource-create-section">
          <Text>
            {zh ? '生成的 YAML（敏感值已隐藏）' : 'Generated YAML (sensitive values hidden)'}
          </Text>
          <pre className="soha-resource-create-manifest-preview">
            <code>{masked}</code>
          </pre>
          <div className="soha-resource-create-submit">
            <Button disabled={blocked || reviewing} onClick={() => setRevealed(true)}>
              {zh ? '显示并编辑 YAML' : 'Reveal and edit YAML'}
            </Button>
            <Button
              type="primary"
              disabled={!yamlReady || blocked}
              loading={reviewing}
              onClick={() => void runPreflight()}
            >
              {zh ? '预检' : 'Preflight'}
            </Button>
          </div>
        </section>
      ) : (
        <Suspense
          fallback={
            <div className="soha-resource-create-loading">
              <Spin size="large" />
            </div>
          }
        >
          <K8sYamlEditor
            mode="create"
            analysis={analysis}
            applyDisabled={blocked || !yamlReady || reviewing}
            applyDisabledReason={
              yamlBlock ??
              (needsNamespace
                ? zh
                  ? '请选择命名空间。'
                  : 'Select a namespace.'
                : needsScopeDecision && !scopeAllowed
                  ? availability.reason
                  : undefined)
            }
            applyLabel={zh ? '预检' : 'Preflight'}
            applying={reviewing}
            editorHeight="min(44vh, 460px)"
            readOnly={blocked}
            onApply={() => void runPreflight()}
            onChange={(value) => {
              if (blocked) return
              setDraft(value)
              clearReview()
            }}
            onReset={() => {
              if (blocked) return
              setDraft(baseline)
              setRevealed(false)
              clearReview()
            }}
            saveDisabled
            value={draft}
          />
        </Suspense>
      )}

      {review?.preflight ? (
        <section ref={reviewPanel} className="soha-resource-create-section">
          <div className="soha-resource-create-section-heading">
            <Title level={5}>{zh ? '预检结果' : 'Preflight result'}</Title>
            <Text type={review.preflight.ready ? 'success' : 'danger'}>
              {review.preflight.ready ? (zh ? '全部通过' : 'Ready') : zh ? '存在阻止项' : 'Blocked'}
            </Text>
          </div>
          <ResourcePreflightTable items={review.preflight.items} />
          <div className="soha-resource-create-submit">
            <Button
              disabled={!canExecute}
              icon={<AnimatedIcon name="check-circle" />}
              loading={executeMutation.isPending}
              onClick={execute}
              type="primary"
            >
              {zh ? '确认创建' : 'Create resources'}
            </Button>
          </div>
        </section>
      ) : null}

      {executeMutation.data ? (
        <section className="soha-resource-create-section">
          <div className="soha-resource-create-section-heading">
            <Title level={5}>{zh ? '创建结果' : 'Creation result'}</Title>
            <Text type="secondary">Operation {executeMutation.data.operationId}</Text>
          </div>
          <ResourceCreateResultTable items={executeMutation.data.items} />
          {onClose ? (
            <Button type="primary" onClick={onClose}>
              {zh ? '完成' : 'Done'}
            </Button>
          ) : null}
        </section>
      ) : null}
    </div>
  )
}
