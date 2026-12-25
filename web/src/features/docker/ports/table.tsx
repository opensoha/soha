import { readableQueryData } from '@/utils/query-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import {
  antdSortOrder,
  ComputeFormInspector,
  ComputeFormSection,
  ComputeListToolbar,
  ComputeMutationFeedback,
  ComputeOperationFeedback,
  extractTableSort,
} from '@/features/compute'
import { useState } from 'react'
import {
  App,
  Button,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { tableColumnPresets } from '@/utils/table-columns'
import { dockerApi } from '../docker-api'
import { dockerQueries } from '../queries'
import type { DockerPortMapping, DockerPortMappingInput } from '../docker-types'
import {
  DockerAdminTable,
  compactRecord,
  formatAccessURL,
  formatPort,
  normalizePage,
  pageTablePagination,
  refreshDocker,
  statusTag,
  type DockerFilterState,
  useDockerOptions,
  useDockerPermissions,
} from '../shared/ui'
import { formatDateTime } from '@/utils/time'
import { localeText, useI18n } from '@/i18n'
import { formatStatusLabel } from '@/i18n/status'
import { AnimatedIcon } from '@/components/animated-icon'

const { Text } = Typography

interface DockerPortFormValues extends Omit<DockerPortMappingInput, 'expiresAt'> {
  expiresAt?: string
}

function buildPortPayload(values: DockerPortFormValues): DockerPortMappingInput {
  return compactRecord({
    ...values,
    protocol: values.protocol || 'tcp',
    exposureScope: values.exposureScope || 'internal',
    status: values.status || 'active',
  })
}

export function PortsTable({
  embedded = false,
  fixedHostId,
  fixedProjectId,
}: {
  embedded?: boolean
  fixedHostId?: string
  fixedProjectId?: string
}) {
  const [filters, setFilters] = useState<DockerFilterState>({
    page: 1,
    pageSize: embedded ? 5 : 15,
    hostId: fixedHostId,
    projectId: fixedProjectId,
  })
  const [form] = Form.useForm<DockerPortFormValues>()
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editing, setEditing] = useState<DockerPortMapping | null>(null)
  const [dirty, setDirty] = useState(false)
  const showToolbar = !embedded && !fixedProjectId
  const { dockerModuleEnabled, canCreatePorts, canUpdatePorts, canDeletePorts, canViewServices } =
    useDockerPermissions()
  const { localeCode } = useI18n()
  const { hostOptions, projectOptions, serviceOptions } = useDockerOptions({
    includeServices: canViewServices,
  })
  const queryClient = useQueryClient()
  const { message, modal } = App.useApp()
  const portsQuery = useQuery(dockerQueries.ports(filters, dockerModuleEnabled))
  const saveMutation = useMutation({
    mutationFn: (values: DockerPortFormValues) =>
      editing
        ? dockerApi.updatePort(editing.id, buildPortPayload(values))
        : dockerApi.createPort(buildPortPayload(values)),
    onSuccess: () => {
      message.success(
        editing
          ? localeText(localeCode, '端口映射已更新', 'Port mapping updated')
          : localeText(localeCode, '端口映射已创建', 'Port mapping created'),
      )
      setDrawerOpen(false)
      setEditing(null)
      setDirty(false)
      form.resetFields()
      refreshDocker(queryClient)
    },
  })
  const deleteMutation = useMutation({
    mutationFn: dockerApi.deletePort,
    onSuccess: () => {
      message.success(localeText(localeCode, '端口映射已删除', 'Port mapping deleted'))
      refreshDocker(queryClient)
    },
  })
  const page = normalizePage(
    readableQueryData(portsQuery),
    filters.page ?? 1,
    filters.pageSize ?? (embedded ? 5 : 15),
  )
  const columns: ColumnsType<DockerPortMapping> = [
    {
      key: 'name',
      title: localeText(localeCode, '名称', 'Name'),
      dataIndex: 'name',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'name'),
      fixed: 'left',
      width: 180,
      render: (value) => <Text strong>{value}</Text>,
    },
    {
      key: 'status',
      title: localeText(localeCode, '状态', 'Status'),
      dataIndex: 'status',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'status'),
      width: 105,
      render: (value) => statusTag(value, localeCode),
    },
    {
      key: 'hostPort',
      title: localeText(localeCode, '映射', 'Mapping'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'hostPort'),
      width: 220,
      render: (_value, record) => formatPort(record),
    },
    {
      key: 'domainName',
      title: localeText(localeCode, '域名', 'Domain'),
      dataIndex: 'domainName',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'domainName'),
      width: 220,
      render: (value, record) =>
        value ? (
          <Space>
            <Text>{value}</Text>
            {record.domainTlsEnabled ? <Tag color="green">TLS</Tag> : null}
          </Space>
        ) : (
          '-'
        ),
    },
    {
      key: 'exposureScope',
      title: localeText(localeCode, '暴露范围', 'Exposure'),
      dataIndex: 'exposureScope',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'exposureScope'),
      width: 110,
      render: (value) => {
        const scope = value || 'internal'
        return scope === 'internal'
          ? localeText(localeCode, '内部', 'Internal')
          : scope === 'vpn'
            ? 'VPN'
            : scope === 'public'
              ? localeText(localeCode, '公网', 'Public')
              : scope
      },
    },
    {
      key: 'accessUrl',
      title: localeText(localeCode, '访问地址', 'Access URL'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'accessUrl'),
      width: 250,
      render: (_value, record) => {
        const url = formatAccessURL(record)
        return url ? (
          <Typography.Link href={url} target="_blank" rel="noopener noreferrer">
            {url}
          </Typography.Link>
        ) : (
          '-'
        )
      },
    },
    {
      key: 'hostId',
      title: localeText(localeCode, '主机', 'Host'),
      dataIndex: 'hostId',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'hostId'),
      width: 170,
      render: (value) => hostOptions.find((item) => item.value === value)?.label || value,
    },
    {
      key: 'projectId',
      title: localeText(localeCode, '项目/服务', 'Project / Service'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'projectId'),
      width: 190,
      render: (_value, record) =>
        [
          projectOptions.find((item) => item.value === record.projectId)?.label || record.projectId,
          serviceOptions.find((item) => item.value === record.serviceId)?.label || record.serviceId,
        ]
          .filter(Boolean)
          .join(' / ') || '-',
    },
    {
      key: 'owner',
      title: localeText(localeCode, '负责人', 'Owner'),
      dataIndex: 'owner',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'owner'),
      width: 120,
      render: (value) => value || '-',
    },
    {
      key: 'expiresAt',
      title: localeText(localeCode, '到期', 'Expires at'),
      dataIndex: 'expiresAt',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'expiresAt'),
      width: 155,
      render: formatDateTime,
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: localeText(localeCode, '操作', 'Actions'),
      render: (_value, record) => (
        <TableRowActionMenu
          targetLabel={record.name}
          items={[
            ...(canUpdatePorts
              ? [
                  {
                    key: 'edit',
                    icon: <AnimatedIcon name="pencil" />,
                    label: localeText(localeCode, '编辑端口映射', 'Edit port mapping'),
                    onClick: () => {
                      setEditing(record)
                      setDirty(false)
                      form.setFieldsValue(record)
                      setDrawerOpen(true)
                    },
                  },
                ]
              : []),
            { type: 'divider' as const },
            ...(canDeletePorts
              ? [
                  {
                    key: 'delete',
                    icon: <AnimatedIcon name="trash-2" />,
                    label: localeText(localeCode, '删除端口映射', 'Delete port mapping'),
                    danger: true,
                    onClick: () =>
                      modal.confirm({
                        title: localeText(
                          localeCode,
                          '确认删除端口映射？',
                          'Delete this port mapping?',
                        ),
                        content: record.name,
                        okButtonProps: { danger: true },
                        onOk: () => deleteMutation.mutateAsync(record.id),
                      }),
                  },
                ]
              : []),
          ]}
        />
      ),
    },
  ]
  const openCreateInspector = () => {
    setEditing(null)
    setDirty(false)
    form.setFieldsValue({
      hostId: fixedHostId,
      projectId: fixedProjectId,
      protocol: 'tcp',
      exposureScope: 'internal',
      status: 'active',
      domainScheme: 'http',
      domainTlsEnabled: false,
    })
    setDrawerOpen(true)
  }
  const createButton =
    canCreatePorts && !embedded ? (
      <Button type="primary" icon={<AnimatedIcon name="plus" />} onClick={openCreateInspector}>
        {localeText(localeCode, '新增映射', 'Add mapping')}
      </Button>
    ) : null
  return (
    <>
      <ReadFeedback
        query={portsQuery}
        label={localeText(localeCode, '端口映射', 'Port mappings')}
      />
      <ComputeMutationFeedback
        operations={[
          {
            label: localeText(localeCode, '保存端口映射', 'Save port mapping'),
            mutation: saveMutation,
            target: saveMutation.variables?.name,
            receipt: {
              message: localeText(localeCode, '端口映射记录已保存', 'Port mapping saved'),
            },
          },
          {
            label: localeText(localeCode, '删除端口映射', 'Delete port mapping'),
            mutation: deleteMutation,
            target: deleteMutation.variables,
            receipt: {
              message: localeText(localeCode, '端口映射记录已删除', 'Port mapping deleted'),
            },
          },
        ]}
      />
      <DockerAdminTable
        rowKey="id"
        toolbar={
          showToolbar ? (
            <ComputeListToolbar
              inline
              search={{
                value: filters.search ?? '',
                onChange: (value) =>
                  setFilters((current) => ({ ...current, search: value || undefined, page: 1 })),
                placeholder: localeText(
                  localeCode,
                  '搜索端口、域名、地址或范围',
                  'Search port, domain, or scope',
                ),
              }}
            />
          ) : undefined
        }
        enableColumnSelection={!embedded}
        loading={portsQuery.isLoading}
        dataSource={page.items}
        columns={columns}
        onChange={(_pagination, _filters, sorter) => {
          const next = extractTableSort(sorter)
          setFilters((current) =>
            current.sortBy === next.sortBy && current.sortOrder === next.sortOrder
              ? current
              : { ...current, sortBy: next.sortBy, sortOrder: next.sortOrder, page: 1 },
          )
        }}
        scroll={{ x: 1470 }}
        pagination={pageTablePagination(page, embedded, setFilters)}
        primaryActions={showToolbar ? createButton : undefined}
        actions={!showToolbar ? createButton : undefined}
        enableDensity={!embedded}
        refreshing={portsQuery.isFetching}
        showColumnSettings={!embedded}
        showRefresh={!embedded}
        onRefresh={() => portsQuery.refetch()}
      />
      <ComputeFormInspector
        title={
          editing
            ? localeText(localeCode, '编辑端口映射', 'Edit port mapping')
            : localeText(localeCode, '新增端口映射', 'Add port mapping')
        }
        open={drawerOpen}
        width={480}
        dirty={dirty}
        submitting={saveMutation.isPending}
        submitLabel={localeText(localeCode, '保存', 'Save')}
        cancelLabel={localeText(localeCode, '取消', 'Cancel')}
        dataTestId="docker-port-form-inspector"
        onSubmit={() => form.submit()}
        onClose={() => {
          setDrawerOpen(false)
          setDirty(false)
        }}
      >
        <ComputeOperationFeedback
          label={localeText(localeCode, '保存端口映射', 'Save port mapping')}
          pending={saveMutation.isPending}
          error={saveMutation.error}
        />
        <Form<DockerPortFormValues>
          form={form}
          layout="vertical"
          preserve={false}
          initialValues={
            editing ?? {
              hostId: fixedHostId,
              projectId: fixedProjectId,
              protocol: 'tcp',
              exposureScope: 'internal',
              status: 'active',
              domainScheme: 'http',
              domainTlsEnabled: false,
            }
          }
          onValuesChange={() => setDirty(true)}
          onFinish={(values) => saveMutation.mutate(values)}
        >
          <ComputeFormSection title={localeText(localeCode, '基础与端口', 'Basics & ports')}>
            <Form.Item
              name="name"
              label={localeText(localeCode, '名称', 'Name')}
              rules={[{ required: true }]}
            >
              <Input />
            </Form.Item>
            <div className="soha-docker-form-grid">
              <Form.Item
                name="hostId"
                label={localeText(localeCode, 'Docker 主机', 'Docker host')}
                rules={[{ required: true }]}
                hidden={Boolean(fixedHostId)}
              >
                <Select showSearch={{ optionFilterProp: 'label' }} options={hostOptions} />
              </Form.Item>
              <Form.Item name="hostIp" label={localeText(localeCode, '监听 IP', 'Listen IP')}>
                <Input placeholder="0.0.0.0" />
              </Form.Item>
              <Form.Item
                name="hostPort"
                label={localeText(localeCode, '主机端口', 'Host port')}
                rules={[{ required: true }]}
              >
                <InputNumber min={1} max={65535} style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item
                name="containerPort"
                label={localeText(localeCode, '容器端口', 'Container port')}
                rules={[{ required: true }]}
              >
                <InputNumber min={1} max={65535} style={{ width: '100%' }} />
              </Form.Item>
              <Form.Item name="protocol" label={localeText(localeCode, '协议', 'Protocol')}>
                <Select
                  options={[
                    { value: 'tcp', label: 'tcp' },
                    { value: 'udp', label: 'udp' },
                  ]}
                />
              </Form.Item>
              <Form.Item name="status" label={localeText(localeCode, '状态', 'Status')}>
                <Select
                  options={['active', 'reserved', 'released', 'expired'].map((item) => ({
                    value: item,
                    label: formatStatusLabel(item, localeCode),
                  }))}
                />
              </Form.Item>
            </div>
          </ComputeFormSection>
          <ComputeFormSection title={localeText(localeCode, '暴露与域名', 'Exposure & domain')}>
            <Form.Item name="exposureScope" label={localeText(localeCode, '暴露范围', 'Exposure')}>
              <Select
                options={['internal', 'vpn', 'public'].map((item) => ({
                  value: item,
                  label:
                    item === 'internal'
                      ? localeText(localeCode, '内部', 'Internal')
                      : item === 'vpn'
                        ? 'VPN'
                        : localeText(localeCode, '公网', 'Public'),
                }))}
              />
            </Form.Item>
            <div className="soha-docker-form-grid is-access">
              <Form.Item name="domainName" label={localeText(localeCode, '访问域名', 'Domain name')}>
                <Input placeholder="preview.internal.example.com" />
              </Form.Item>
              <Form.Item name="domainScheme" label={localeText(localeCode, '域名协议', 'Scheme')}>
                <Select
                  options={[
                    { value: 'http', label: 'http' },
                    { value: 'https', label: 'https' },
                  ]}
                />
              </Form.Item>
              <Form.Item name="domainTlsEnabled" label="TLS" valuePropName="checked">
                <Switch />
              </Form.Item>
            </div>
            <Form.Item name="accessUrl" label={localeText(localeCode, '访问地址', 'Access URL')}>
              <Input placeholder="http://10.0.0.10:8080" />
            </Form.Item>
          </ComputeFormSection>
          <ComputeFormSection title={localeText(localeCode, '归属', 'Ownership')}>
            <div className="soha-docker-form-grid">
              <Form.Item name="owner" label={localeText(localeCode, '负责人', 'Owner')}>
                <Input />
              </Form.Item>
              <Form.Item
                name="projectId"
                label={localeText(localeCode, '项目', 'Project')}
                hidden={Boolean(fixedProjectId)}
              >
                <Select
                  allowClear
                  showSearch={{ optionFilterProp: 'label' }}
                  options={projectOptions}
                />
              </Form.Item>
              <Form.Item name="serviceId" label={localeText(localeCode, '服务', 'Service')}>
                <Select
                  allowClear
                  showSearch={{ optionFilterProp: 'label' }}
                  options={serviceOptions}
                />
              </Form.Item>
            </div>
            <Form.Item name="expiresAt" label={localeText(localeCode, '到期时间', 'Expires at')}>
              <Input placeholder="2026-06-01T10:00:00Z" />
            </Form.Item>
          </ComputeFormSection>
        </Form>
      </ComputeFormInspector>
    </>
  )
}
