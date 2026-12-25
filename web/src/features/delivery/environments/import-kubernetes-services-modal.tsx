import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { readableQueryData } from '@/utils/query-feedback'
import { useMemo, useState, type Key } from 'react'
import {
  App,
  Button,
  Form,
  Input,
  Result,
  Segmented,
  Select,
  Space,
  Steps,
  Typography,
  type TableColumnsType,
} from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AdminTable } from '@/components/admin-table'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { clusterQueries, namespaceQueries } from '@/features/platform'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import type {
  ApplicationEnvironment,
  DeliveryApplication,
  DeliveryTargetCandidate,
  HelmReleaseCandidate,
  HelmReleaseImportResult,
  KubernetesServiceImportResult,
  KubernetesImportKind,
} from '../types'

type ImportSource = 'kubernetes' | 'helm'
type OwnershipMode = 'observe_only' | 'managed'

interface ImportKubernetesServicesModalProps {
  applications: DeliveryApplication[]
  bindings: ApplicationEnvironment[]
  open: boolean
  onClose: () => void
  canCreateApplication?: boolean
  canCreateService?: boolean
  canMapExistingService?: boolean
}

interface ImportFormValues {
  clusterId?: string
  namespace?: string
  workloadKind?: KubernetesImportKind
  crdName?: string
  applicationKey?: string[]
  environmentKey?: string[]
  serviceMappings?: Record<string, string>
}

function workloadKey(item: DeliveryTargetCandidate) {
  return [
    item.source?.crdName,
    item.workloadKind,
    item.workloadName,
    item.source?.resource.uid,
    item.source?.specDigest,
  ].join('/')
}

const MANAGED_NATIVE_IMPORT_KINDS = new Set<string>([
  'Deployment',
  'StatefulSet',
  'DaemonSet',
  'CronJob',
  'Job',
])

function isEligibleForManagedHandoff(item: DeliveryTargetCandidate) {
  const externallyManaged = (item.source as { externallyManaged?: boolean } | undefined)
    ?.externallyManaged
  return (
    MANAGED_NATIVE_IMPORT_KINDS.has(item.workloadKind) &&
    Boolean(item.source?.resource.uid) &&
    Boolean(item.source?.specDigest) &&
    !externallyManaged &&
    !(item.source?.owners?.length)
  )
}

function singleTag(value?: string[]) {
  return String(value?.[0] ?? '').trim()
}

export function ImportKubernetesServicesModal({
  applications,
  bindings,
  open,
  onClose,
  canCreateApplication = true,
  canCreateService = true,
  canMapExistingService = false,
}: ImportKubernetesServicesModalProps) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [form] = Form.useForm<ImportFormValues>()
  const [step, setStep] = useState(0)
  const [source, setSource] = useState<ImportSource>('kubernetes')
  const [ownershipMode, setOwnershipMode] = useState<OwnershipMode>('observe_only')
  const [search, setSearch] = useState('')
  const [selectedKeys, setSelectedKeys] = useState<Key[]>([])
  const [selectedWorkloads, setSelectedWorkloads] = useState<DeliveryTargetCandidate[]>([])
  const clearSelection = () => {
    setSelectedKeys([])
    setSelectedWorkloads([])
    form.setFieldValue('serviceMappings', {})
  }
  const [result, setResult] = useState<
    KubernetesServiceImportResult | HelmReleaseImportResult | null
  >(null)
  const clusterId = Form.useWatch('clusterId', { form, preserve: true })
  const namespace = Form.useWatch('namespace', { form, preserve: true })
  const workloadKind = Form.useWatch('workloadKind', { form, preserve: true }) ?? 'Deployment'
  const crdName = Form.useWatch('crdName', { form, preserve: true })?.trim()
  const applicationKeyValue = Form.useWatch('applicationKey', { form, preserve: true })
  const serviceMappings = Form.useWatch('serviceMappings', { form, preserve: true }) ?? {}
  const selectedApplication = applications.find(
    (item) => item.key === singleTag(applicationKeyValue),
  )
  const servicesQuery = useQuery(
    deliveryQueries.applications.services(
      selectedApplication?.id ?? '',
      open && step === 2 && canMapExistingService,
    ),
  )
  const mappedServices = Object.values(serviceMappings).some(Boolean)

  const clustersQuery = useQuery({ ...clusterQueries.list(), enabled: open })
  const namespacesQuery = useQuery({
    ...namespaceQueries.list({ clusterId: clusterId || null, namespace: null }),
    enabled: open && Boolean(clusterId),
  })
  const candidatesQuery = useQuery(
    deliveryQueries.environments.targetCandidates(
      {
        clusterId: clusterId ?? '',
        namespace: namespace ?? '',
        workloadKind,
        crdName: workloadKind === 'CustomResource' ? crdName : undefined,
        search,
        limit: 200,
      },
      open &&
        step >= 1 &&
        source === 'kubernetes' &&
        (workloadKind !== 'CustomResource' || Boolean(crdName)),
    ),
  )
  const helmReleasesQuery = useQuery(
    deliveryQueries.environments.helmReleases(
      clusterId ?? '',
      namespace ?? '',
      open && step >= 1 && source === 'helm',
    ),
  )
  const candidateData = readableQueryData(candidatesQuery)
  const helmReleaseData = readableQueryData(helmReleasesQuery)
  const services = readableQueryData(servicesQuery)
  const candidates = candidateData?.items ?? []
  const helmReleases = useMemo(() => {
    const keyword = search.trim().toLowerCase()
    return (helmReleaseData ?? []).filter(
      (item) =>
        !keyword ||
        item.name.toLowerCase().includes(keyword) ||
        item.chart?.toLowerCase().includes(keyword),
    )
  }, [helmReleaseData, search])
  const selectedHelmReleases = useMemo(() => {
    const keys = new Set(selectedKeys.map(String))
    return helmReleases.filter((item) => keys.has(item.name))
  }, [helmReleases, selectedKeys])
  const selectedCount = source === 'helm' ? selectedHelmReleases.length : selectedWorkloads.length
  const managedKubernetesAllowed =
    selectedWorkloads.length > 0 && selectedWorkloads.every(isEligibleForManagedHandoff)
  const effectiveOwnershipMode: OwnershipMode =
    ownershipMode === 'managed' &&
    (mappedServices || (source === 'kubernetes' && !managedKubernetesAllowed))
      ? 'observe_only'
      : ownershipMode

  const environmentOptions = useMemo(
    () =>
      Array.from(
        new Set(bindings.map((item) => item.environmentKey || item.environmentId).filter(Boolean)),
      ).map((key) => ({ value: key, label: key })),
    [bindings],
  )
  const importMutation = useMutation(
    deliveryMutations.environments.importKubernetesServices(queryClient),
  )
  const helmImportMutation = useMutation(
    deliveryMutations.environments.importHelmReleases(queryClient),
  )

  const close = () => {
    form.resetFields()
    setStep(0)
    setSource('kubernetes')
    setOwnershipMode('observe_only')
    setSearch('')
    clearSelection()
    setResult(null)
    onClose()
  }

  const columns: TableColumnsType<DeliveryTargetCandidate> = [
    {
      title: '工作负载',
      key: 'workload',
      render: (_, item) => (
        <Space size={8}>
          <MetadataTag label={item.source?.resource.kind || item.workloadKind} />
          <Typography.Text strong>{item.workloadName}</Typography.Text>
        </Space>
      ),
    },
    {
      title: '就绪',
      key: 'ready',
      width: 90,
      render: (_, item) =>
        ['Job', 'CronJob', 'CustomResource'].includes(item.workloadKind) ? (
          <Typography.Text type="secondary">待观测</Typography.Text>
        ) : (
          <StatusTag
            value={item.readyReplicas === item.desiredReplicas ? 'success' : 'warning'}
            label={`${item.readyReplicas}/${item.desiredReplicas}`}
          />
        ),
    },
    {
      title: '关联资源',
      dataIndex: 'relatedResources',
      render: (items: DeliveryTargetCandidate['relatedResources']) =>
        items.length ? (
          <Space size={[4, 4]} wrap>
            {items.map((item) => (
              <MetadataTag key={`${item.kind}/${item.name}`} label={`${item.kind}/${item.name}`} />
            ))}
          </Space>
        ) : (
          '-'
        ),
    },
  ]

  const helmColumns: TableColumnsType<HelmReleaseCandidate> = [
    {
      title: 'Release',
      dataIndex: 'name',
      render: (value: string) => <Typography.Text strong>{value}</Typography.Text>,
    },
    { title: 'Chart', dataIndex: 'chart', render: (value: string) => value || '-' },
    {
      title: 'Revision',
      dataIndex: 'revision',
      width: 100,
      render: (value: string) => value || '-',
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 110,
      render: (value: string) => (
        <StatusTag
          value={value === 'deployed' ? 'success' : 'warning'}
          label={value || 'unknown'}
        />
      ),
    },
  ]

  const next = async () => {
    if (step === 0) {
      const valid = await form
        .validateFields([
          'clusterId',
          'namespace',
          'workloadKind',
          ...(workloadKind === 'CustomResource' ? ['crdName'] : []),
        ])
        .then(
          () => true,
          () => false,
        )
      if (!valid) return
      setStep(1)
      return
    }
    if (step === 1) {
      if (source === 'kubernetes' && ownershipMode === 'managed' && !managedKubernetesAllowed) {
        setOwnershipMode('observe_only')
      }
      setStep(2)
    }
  }

  const submit = async () => {
    if (
      source === 'kubernetes' &&
      (!selectedWorkloads.length ||
        selectedWorkloads.some((item) => !item.source?.resource.uid || !item.source.specDigest))
    ) {
      message.error('请重新选择有完整资源身份的工作负载')
      return
    }
    const values = await form.validateFields().catch(() => null)
    if (!values) return
    const mappings = values.serviceMappings ?? {}
    const selectedItems =
      source === 'helm'
        ? selectedHelmReleases.map((item) => item.name)
        : selectedWorkloads.map(workloadKey)
    for (const key of selectedItems) {
      const serviceId = mappings[key]
      if (
        serviceId &&
        (!canMapExistingService ||
          !services?.some((service) => service.id === serviceId && service.enabled))
      ) {
        message.error('服务目录已变化或不可用，请重新选择已有服务')
        return
      }
      if (!serviceId && !canCreateService) {
        message.error('请选择已有服务；当前没有创建服务权限')
        return
      }
    }
    const applicationKey = singleTag(values.applicationKey)
    const environmentKey = singleTag(values.environmentKey)
    const applicationName =
      applications.find((item) => item.key === applicationKey)?.name || applicationKey
    const scope = {
      clusterId: clusterId ?? '',
      namespace: namespace ?? '',
      applicationKey,
      applicationName,
      environmentKey,
      environmentName: environmentKey,
      ownershipMode: effectiveOwnershipMode,
    }
    if (source === 'helm') {
      helmImportMutation.mutate(
        {
          ...scope,
          releases: selectedHelmReleases.map((item) => ({
            releaseName: item.name,
            serviceId: mappings[item.name] || undefined,
          })),
        },
        {
          onSuccess: setResult,
          onError: (error) => message.error(error.message),
        },
      )
      return
    }
    importMutation.mutate(
      {
        ...scope,
        workloads: selectedWorkloads.map((item) => ({
          serviceId: mappings[workloadKey(item)] || undefined,
          workloadKind: item.workloadKind as KubernetesImportKind,
          expectedUid: item.source!.resource.uid,
          expectedSpecDigest: item.source!.specDigest,
          crdName: item.source?.crdName,
          workloadName: item.workloadName,
        })),
      },
      {
        onSuccess: setResult,
        onError: (error) => message.error(error.message),
      },
    )
  }

  return (
    <SplitInspector
      title="导入集群服务"
      open={open}
      onClose={close}
      width={720}
      defaultWide
      destroyOnHidden
      footer={
        result ? (
          <div className="soha-delivery-form-footer">
            <Button type="primary" onClick={close}>
              完成
            </Button>
          </div>
        ) : (
          <div className="soha-delivery-form-footer">
            <Button onClick={step === 0 ? close : () => setStep((value) => value - 1)}>
              {step === 0 ? '取消' : '上一步'}
            </Button>
            {step < 2 ? (
              <Button
                type="primary"
                onClick={() => void next()}
                disabled={step === 1 && !selectedCount}
              >
                下一步
              </Button>
            ) : (
              <Button
                type="primary"
                loading={importMutation.isPending || helmImportMutation.isPending}
                onClick={() => void submit()}
              >
                导入 {selectedCount} 个服务
              </Button>
            )}
          </div>
        )
      }
    >
      {result ? (
        <Result
          status="success"
          title={`${source === 'helm' ? 'Helm Release' : 'Kubernetes 服务'}已接入`}
          subTitle={`应用${result.application.created ? '已创建' : '已复用'}，环境${result.environment.created ? '已创建' : '已复用'}，已关联 ${result.services.length} 个服务和 ${result.targets.length} 个${result.ownershipMode === 'managed' ? '托管' : '观察'}目标。`}
        />
      ) : (
        <>
          <Steps
            current={step}
            size="small"
            items={[
              { title: '选择来源' },
              { title: source === 'helm' ? '选择 Release' : '选择工作负载' },
              { title: '确认归属' },
            ]}
            style={{ marginBottom: 24 }}
          />
          <Form form={form} layout="vertical" initialValues={{ workloadKind: 'Deployment' }}>
            {step === 0 ? (
              <Space orientation="vertical" size={16} style={{ width: '100%' }}>
                <Segmented
                  block
                  value={source}
                  options={[
                    { value: 'kubernetes', label: 'Kubernetes 工作负载' },
                    {
                      value: 'helm',
                      label: 'Helm Release',
                      disabled: !canCreateService && !canMapExistingService,
                    },
                  ]}
                  onChange={(value) => {
                    setSource(value as ImportSource)
                    setSearch('')
                    clearSelection()
                    setOwnershipMode('observe_only')
                  }}
                />
                {source === 'kubernetes' ? (
                  <>
                    <Form.Item name="workloadKind" label="资源类型" rules={[{ required: true }]}>
                      <Select
                        options={[
                          'Deployment',
                          'StatefulSet',
                          'DaemonSet',
                          'Job',
                          'CronJob',
                          'CustomResource',
                        ].map((value) => ({
                          value,
                          label: value === 'CustomResource' ? 'Operator CR / 自定义资源' : value,
                        }))}
                        onChange={clearSelection}
                      />
                    </Form.Item>
                    {workloadKind === 'CustomResource' ? (
                      <Form.Item
                        name="crdName"
                        label="CRD 完整名称"
                        rules={[
                          { required: true, whitespace: true, message: '请输入要查询的 CRD 名称' },
                        ]}
                        extra="仅查询所选集群与命名空间内的该类实例，不扫描全部 CRD。"
                      >
                        <Input
                          placeholder="例如 elasticsearches.elasticsearch.k8s.elastic.co"
                          onChange={clearSelection}
                        />
                      </Form.Item>
                    ) : null}
                  </>
                ) : null}
                <div
                  style={{
                    display: 'grid',
                    gap: 16,
                    gridTemplateColumns: 'repeat(auto-fit, minmax(240px, 1fr))',
                  }}
                >
                  <Form.Item
                    name="clusterId"
                    label="集群"
                    rules={[{ required: true, message: '请选择集群' }]}
                  >
                    <Select
                      showSearch={{ optionFilterProp: 'label' }}
                      loading={clustersQuery.isLoading}
                      options={(readableQueryData(clustersQuery) ?? []).map((item) => ({
                        value: item.id,
                        label: `${item.name} (${item.id})`,
                      }))}
                      onChange={() => {
                        form.setFieldValue('namespace', undefined)
                        clearSelection()
                      }}
                    />
                  </Form.Item>
                  <Form.Item
                    name="namespace"
                    label="命名空间"
                    rules={[{ required: true, message: '请选择命名空间' }]}
                  >
                    <Select
                      showSearch={{ optionFilterProp: 'label' }}
                      disabled={!clusterId}
                      loading={namespacesQuery.isLoading}
                      options={(readableQueryData(namespacesQuery) ?? []).map((item) => ({
                        value: item.name,
                        label: item.name,
                      }))}
                      onChange={() => clearSelection()}
                    />
                  </Form.Item>
                </div>
              </Space>
            ) : null}
            {step === 1 ? (
              <Space orientation="vertical" size={12} style={{ width: '100%' }}>
                <Input.Search
                  allowClear
                  placeholder={source === 'helm' ? '搜索 Release 或 Chart' : '搜索 Kind 或名称'}
                  onSearch={(value) => {
                    setSearch(value.trim())
                    clearSelection()
                  }}
                />
                {source === 'helm' ? (
                  <ReadFeedback query={helmReleasesQuery} label="Helm Release" />
                ) : (
                  <ReadFeedback query={candidatesQuery} label="工作负载" />
                )}
                {candidateData?.truncated ? (
                  <ContextFeedback
                    type="warning"
                    showIcon
                    title="结果已限制为前 200 个工作负载，请缩小搜索范围。"
                  />
                ) : null}
                {source === 'helm' ? (
                  <AdminTable
                    tableSize="small"
                    columns={helmColumns}
                    dataSource={helmReleases}
                    rowKey="name"
                    loading={helmReleasesQuery.isLoading || helmReleasesQuery.isFetching}
                    pagination={false}
                    scroll={{ x: 680, y: 360 }}
                    rowSelection={{ selectedRowKeys: selectedKeys, onChange: setSelectedKeys }}
                    empty="当前命名空间没有可导入的 Helm Release"
                  />
                ) : (
                  <AdminTable
                    tableSize="small"
                    columns={columns}
                    dataSource={candidates}
                    rowKey={workloadKey}
                    loading={candidatesQuery.isLoading || candidatesQuery.isFetching}
                    pagination={false}
                    scroll={{ x: 680, y: 360 }}
                    rowSelection={{
                      selectedRowKeys: selectedKeys,
                      onChange: (keys: Key[], rows: DeliveryTargetCandidate[]) => {
                        setSelectedKeys(keys)
                        setSelectedWorkloads(rows)
                      },
                      getCheckboxProps: (item: DeliveryTargetCandidate) => ({
                        disabled: !item.source?.resource.uid || !item.source.specDigest,
                      }),
                    }}
                    empty="当前命名空间没有可导入的工作负载"
                  />
                )}
              </Space>
            ) : null}
            {step === 2 ? (
              <Space orientation="vertical" size={16} style={{ width: '100%' }}>
                <ContextFeedback
                  type="info"
                  showIcon
                  title={effectiveOwnershipMode === 'managed' ? '托管发布' : '仅观察模式'}
                  description={
                    effectiveOwnershipMode === 'managed'
                      ? source === 'helm'
                        ? '导入后可通过完整 Values YAML 发布 Helm Release。'
                        : '导入前将实时核验 live UID 与 specDigest，并确认无外部控制器归属后再开启托管发布。'
                      : '导入后目标禁用，不会修改集群资源。'
                  }
                />
                {source === 'kubernetes' ? (
                  <div aria-label="源身份预览">
                    {selectedWorkloads.map((item) => (
                      <div key={workloadKey(item)}>
                        <Typography.Text strong>
                          {item.source?.resource.kind || item.workloadKind} / {item.workloadName}
                        </Typography.Text>
                        <div>
                          <Typography.Text type="secondary">
                            UID {item.source?.resource.uid} · 摘要{' '}
                            {item.source?.specDigest.slice(0, 12)}
                          </Typography.Text>
                        </div>
                        {item.source?.owners?.length ? (
                          <Typography.Text type="secondary">
                            拥有者{' '}
                            {item.source.owners
                              .map((owner) => `${owner.kind}/${owner.name}`)
                              .join('、')}{' '}
                            · 保留控制器管理权
                          </Typography.Text>
                        ) : null}
                      </div>
                    ))}
                  </div>
                ) : null}
                {source === 'kubernetes' ? (
                  <Typography.Text type="secondary">
                    {managedKubernetesAllowed
                      ? '所选工作负载均无外部控制器归属，可直接选择“托管发布”（服务端将强校验 live UID 与 specDigest），或保持“只读观察”。'
                      : '含外部控制器归属或自定义资源时仅支持只读观察，防止双写冲突。'}
                  </Typography.Text>
                ) : null}
                <Form.Item label="管理方式">
                  <Segmented
                    block
                    value={effectiveOwnershipMode}
                    options={[
                      { value: 'observe_only', label: '只读观察' },
                      {
                        value: 'managed',
                        label: '托管发布',
                        disabled:
                          mappedServices || (source === 'kubernetes' && !managedKubernetesAllowed),
                      },
                    ]}
                    onChange={(value) => setOwnershipMode(value as OwnershipMode)}
                  />
                </Form.Item>
                <div
                  style={{
                    display: 'grid',
                    gap: 16,
                    gridTemplateColumns: 'repeat(auto-fit, minmax(240px, 1fr))',
                  }}
                >
                  <Form.Item
                    name="applicationKey"
                    label="应用"
                    rules={[{ required: true, message: '请选择或输入应用' }]}
                  >
                    <Select
                      mode={canCreateApplication && canCreateService ? 'tags' : 'multiple'}
                      maxCount={1}
                      showSearch={{ optionFilterProp: 'label' }}
                      placeholder={
                        canCreateApplication && canCreateService
                          ? '选择现有应用或输入新 Key'
                          : '选择有权修改的现有应用'
                      }
                      onChange={() => {
                        form.setFieldValue('serviceMappings', {})
                        setOwnershipMode('observe_only')
                      }}
                      options={applications.map((item) => ({
                        value: item.key,
                        label: `${item.name} (${item.key})`,
                      }))}
                    />
                  </Form.Item>
                  <Form.Item
                    name="environmentKey"
                    label="环境"
                    rules={[{ required: true, message: '请选择或输入环境' }]}
                  >
                    <Select
                      mode="tags"
                      maxCount={1}
                      showSearch={{ optionFilterProp: 'label' }}
                      placeholder="dev / test / prod"
                      options={environmentOptions}
                    />
                  </Form.Item>
                </div>
                <div aria-label="逻辑服务映射">
                  <Typography.Text strong>服务归属</Typography.Text>
                  <p>
                    每个资源可以创建新服务，或关联此应用已有服务。同一服务可在不同环境使用不同
                    namespace。
                  </p>
                  <ReadFeedback query={servicesQuery} label="服务目录" />
                  {(source === 'helm'
                    ? selectedHelmReleases.map((item) => ({
                        key: item.name,
                        label: `Helm Release / ${item.name}`,
                      }))
                    : selectedWorkloads.map((item) => ({
                        key: workloadKey(item),
                        label: `${item.source?.resource.kind || item.workloadKind} / ${item.workloadName}`,
                      }))
                  ).map((item) => (
                    <Form.Item
                      key={`${selectedApplication?.id ?? 'new'}/${item.key}`}
                      name={['serviceMappings', item.key]}
                      label={item.label}
                      rules={
                        canCreateService ? [] : [{ required: true, message: '请选择已有服务' }]
                      }
                    >
                      <Select
                        allowClear={canCreateService}
                        showSearch={{ optionFilterProp: 'label' }}
                        loading={servicesQuery.isFetching}
                        disabled={
                          !selectedApplication || !canMapExistingService || servicesQuery.isError
                        }
                        placeholder={canCreateService ? '创建新服务（按资源身份）' : '选择已有服务'}
                        options={(services ?? [])
                          .filter((service) => service.enabled)
                          .map((service) => ({
                            value: service.id,
                            label: `${service.name} · ${service.key}`,
                          }))}
                        onChange={() => setOwnershipMode('observe_only')}
                      />
                    </Form.Item>
                  ))}
                  {mappedServices ? (
                    <Typography.Text type="secondary">
                      保留已有服务的构建、模板和控制权配置，仅建立只读目标关联。
                    </Typography.Text>
                  ) : null}
                </div>
                <Typography.Text type="secondary">
                  {clusterId} / {namespace} · {selectedCount} 个
                  {source === 'helm' ? ' Helm Release' : '工作负载'}
                </Typography.Text>
              </Space>
            ) : null}
          </Form>
        </>
      )}
    </SplitInspector>
  )
}
