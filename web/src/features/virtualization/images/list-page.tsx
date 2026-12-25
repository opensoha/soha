import { readableQueryData, writeOutcomeUnknown } from '@/utils/query-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import {
  antdSortOrder,
  ComputeFormInspector,
  ComputeFormSection,
  ComputeListToolbar,
  ComputeMutationFeedback,
  ComputeOperationFeedback,
  extractTableSort,
} from '@/features/compute'
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  App,
  Button,
  Checkbox,
  Descriptions,
  Form,
  Input,
  InputNumber,
  Select,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { hasAllowedAction } from '@/features/auth'
import { formatDateTime } from '@/utils/time'
import { tableColumnPresets } from '@/utils/table-columns'
import { BooleanTag, MetadataTag, StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { localeText, useI18n } from '@/i18n'
import {
  virtualizationMutations,
  withVirtualizationMutationSuccess,
} from '@/features/virtualization/mutations'
import { virtualizationQueries } from '@/features/virtualization/queries'
import { useVirtualizationPermissions } from '@/features/virtualization/shared/use-virtualization-permissions'
import { VirtualizationAdminTable } from '@/features/virtualization/shared/ui'
import { TableCellLink, TableCellText } from '@/components/table-cell-content'
import {
  buildImagePayload,
  normalizePage,
  providerLabel,
  virtualizationPageSummary,
} from '@/features/virtualization/virtualization-model'
import '@/features/virtualization/virtualization-workbench.css'
import type {
  VirtualizationImageCategory,
  VirtualizationImage,
  VirtualizationImageInput,
  VirtualizationListParams,
  VirtualizationPage,
} from '@/features/virtualization/virtualization-types'
import { AnimatedIcon } from '@/components/animated-icon'

const { Text } = Typography

const tableEllipsis = { showTitle: false } as const

function statusTag(value?: string) {
  if (!value) return <Text type="secondary">-</Text>
  return <StatusTag value={value} />
}

function tableTooltipText(value: unknown) {
  const text = String(value ?? '').trim() || '-'
  return <TableCellText className="soha-vrt-table-tooltip-text" value={text} />
}

function imageResourceType(record: VirtualizationImage, localeCode: 'zh_CN' | 'en_US') {
  const sourceKind = String(record.assetKind || record.sourceKind || record.source || '')
    .trim()
    .toLowerCase()
  const contentType = String(record.config?.contentType || '')
    .trim()
    .toLowerCase()
  if (sourceKind === 'template') return localeText(localeCode, 'VM 模板', 'VM template')
  if (sourceKind === 'cloud_image') return 'Cloud image'
  if (sourceKind === 'lxc_template' || contentType === 'vztmpl')
    return localeText(localeCode, 'CT 模板', 'CT template')
  if (sourceKind === 'iso' || contentType === 'iso')
    return localeText(localeCode, 'ISO 镜像', 'ISO image')
  if (contentType === 'images') return localeText(localeCode, 'VM 磁盘', 'VM disk')
  if (contentType === 'rootdir') return localeText(localeCode, 'CT 根卷', 'CT root volume')
  return (
    {
      datasource: 'DataSource',
      pvc: localeText(localeCode, 'PVC 镜像源', 'PVC image source'),
      storage: localeText(localeCode, '存储池', 'Storage pool'),
      storage_content: localeText(localeCode, '存储内容', 'Storage content'),
      image: localeText(localeCode, '磁盘/卷', 'Disk / Volume'),
      images: localeText(localeCode, 'VM 磁盘', 'VM disk'),
      rootdir: localeText(localeCode, 'CT 根卷', 'CT root volume'),
      datavolume: 'DataVolume',
      persistentvolumeclaim: localeText(localeCode, 'PVC 卷', 'PVC volume'),
    }[sourceKind] ||
    sourceKind ||
    '-'
  )
}

function pageTablePagination<T>(
  page: VirtualizationPage<T>,
  setFilters: React.Dispatch<React.SetStateAction<VirtualizationListParams>>,
) {
  return {
    current: page.page,
    pageSize: page.pageSize,
    total: page.total,
    onPageChange: (pageNumber: number) =>
      setFilters((current) => ({ ...current, page: pageNumber })),
    onPageSizeChange: (pageSize: number) =>
      setFilters((current) => ({ ...current, page: 1, pageSize })),
  }
}

interface VirtualizationImagesPageProps {
  category?: VirtualizationImageCategory
}

function imageFormValues(record?: VirtualizationImage | null) {
  return record
    ? {
        name: record.name,
        provider: record.provider ?? 'kubevirt',
        connectionId: record.connectionId,
        namespace: record.namespace,
        sourceKind: record.sourceKind ?? record.source,
        sourceRef: record.sourceRef,
        source: record.source,
        osType: record.osType,
        sizeGiB: record.sizeGiB,
        config: record.config,
        description: record.description,
      }
    : { provider: 'kubevirt', sourceKind: 'datasource' }
}

export function VirtualizationImagesPage({
  category: imageCategory = 'catalog',
}: VirtualizationImagesPageProps = {}) {
  const { localeCode } = useI18n()
  const [editing, setEditing] = useState<VirtualizationImage | null>(null)
  const [editorOpen, setEditorOpen] = useState(false)
  const [editorDirty, setEditorDirty] = useState(false)
  const [inspectedItem, setInspectedItem] = useState<VirtualizationImage | null>(null)
  const [filters, setFilters] = useState<VirtualizationListParams>({ page: 1, pageSize: 15 })
  const [form] = Form.useForm<VirtualizationImageInput>()
  const { virtualizationModuleEnabled, canCreateImages, canUpdateImages, canDeleteImages } =
    useVirtualizationPermissions()
  const queryClient = useQueryClient()
  const { message, modal } = App.useApp()
  const imageProvider = Form.useWatch('provider', form) ?? 'kubevirt'
  const imagesQuery = useQuery(
    virtualizationQueries.images(
      { ...filters, category: imageCategory },
      virtualizationModuleEnabled,
    ),
  )
  const clustersQuery = useQuery(virtualizationQueries.clusters(virtualizationModuleEnabled))
  const imagesPage = normalizePage(
    readableQueryData(imagesQuery),
    filters.page ?? 1,
    filters.pageSize ?? 15,
  )
  const clusters = readableQueryData(clustersQuery) ?? []

  const afterSave = () => {
    message.success(localeText(localeCode, '镜像入口已保存', 'Image entry saved'))
    setEditorOpen(false)
    setEditorDirty(false)
    setEditing(null)
    form.resetFields()
  }
  const createMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.createImage(queryClient), afterSave),
  )
  const updateMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.updateImage(queryClient), afterSave),
  )
  const deleteMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.deleteImage(queryClient), () =>
      message.success(localeText(localeCode, '镜像入口已删除', 'Image entry deleted')),
    ),
  )
  const savePending = createMutation.isPending || updateMutation.isPending

  function canEditImage(record: VirtualizationImage) {
    return (
      imageCategory === 'catalog' &&
      canUpdateImages &&
      hasAllowedAction(record.allowedActions, 'update')
    )
  }

  function openImageEditor(record?: VirtualizationImage) {
    if (savePending) return
    if (!writeOutcomeUnknown(createMutation.error)) createMutation.reset()
    if (!writeOutcomeUnknown(updateMutation.error)) updateMutation.reset()
    setInspectedItem(null)
    setEditing(record ?? null)
    setEditorDirty(false)
    form.resetFields()
    form.setFieldsValue(imageFormValues(record))
    setEditorOpen(true)
  }

  function closeImageEditor() {
    if (savePending) return
    setEditorOpen(false)
    setEditorDirty(false)
    setEditing(null)
    form.resetFields()
  }

  const extraConfigEntries = useMemo(() => {
    if (!inspectedItem?.config) return []
    return Object.entries(inspectedItem.config).filter(
      ([key, value]) =>
        value !== undefined &&
        value !== null &&
        value !== '' &&
        !['description', 'sourceKind', 'sourceRef', 'namespace'].includes(key),
    )
  }, [inspectedItem])

  const columns: ColumnsType<VirtualizationImage> = [
    {
      key: 'name',
      title: localeText(localeCode, '名称', 'Name'),
      dataIndex: 'name',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'name'),
      fixed: 'left',
      render: (value: string, record) => (
        <TableCellLink
          label={value || '-'}
          onClick={() => {
            setEditorOpen(false)
            setInspectedItem(record)
          }}
        />
      ),
      ellipsis: tableEllipsis,
      width: 180,
    },
    {
      key: 'provider',
      title: localeText(localeCode, '提供方', 'Provider'),
      dataIndex: 'provider',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'provider'),
      render: (value: string) => (
        <MetadataTag label={providerLabel(value)} tone={value === 'pve' ? 'gold' : 'blue'} />
      ),
      width: 120,
    },
    {
      key: 'connectionName',
      title: localeText(localeCode, '连接', 'Connection'),
      dataIndex: 'connectionName',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'connectionName'),
      render: (value, record) => tableTooltipText(value || record.connectionId || '-'),
      ellipsis: tableEllipsis,
      width: 200,
    },
    {
      key: 'type',
      title: localeText(localeCode, '类型', 'Type'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'type'),
      render: (_value, record) => (
        <MetadataTag
          label={imageResourceType(record, localeCode)}
          tone={imageCategory === 'storage' ? 'gold' : 'blue'}
        />
      ),
      width: 160,
    },
    {
      key: 'sourceRef',
      title: localeText(localeCode, '引用', 'Reference'),
      dataIndex: 'sourceRef',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'sourceRef'),
      render: (value) => tableTooltipText(value || '-'),
      ellipsis: tableEllipsis,
      width: 280,
    },
    {
      key: 'ready',
      title: localeText(localeCode, '可用性', 'Availability'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'ready'),
      render: (_value, record) => (
        <BooleanTag
          value={record.ready !== false}
          trueLabel={localeText(localeCode, '可用', 'Available')}
          falseLabel={localeText(localeCode, '不可用', 'Unavailable')}
          falseColor="error"
        />
      ),
      width: 110,
    },
    {
      key: 'sizeGiB',
      title: localeText(localeCode, '大小', 'Size'),
      dataIndex: 'sizeGiB',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'sizeGiB'),
      render: (value) => (value ? `${value} GiB` : '-'),
      width: 100,
    },
    {
      key: 'status',
      title: localeText(localeCode, '状态', 'Status'),
      dataIndex: 'status',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'status'),
      render: statusTag,
      width: 120,
    },
    {
      ...tableColumnPresets.datetime,
      key: 'updatedAt',
      title: localeText(localeCode, '更新时间', 'Updated at'),
      dataIndex: 'updatedAt',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'updatedAt'),
      render: formatDateTime,
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: localeText(localeCode, '操作', 'Actions'),
      render: (_value, record) => {
        const canUpdate = canUpdateImages && hasAllowedAction(record.allowedActions, 'update')
        const canDelete = canDeleteImages && hasAllowedAction(record.allowedActions, 'delete')
        return (
          <TableRowActionMenu
            targetLabel={record.name}
            items={[
              ...(canUpdate
                ? [
                    {
                      key: 'edit',
                      icon: <AnimatedIcon name="pencil" />,
                      label: localeText(localeCode, '编辑镜像', 'Edit image'),
                      onClick: () => openImageEditor(record),
                    },
                  ]
                : []),
              { type: 'divider' as const },
              ...(canDelete
                ? [
                    {
                      key: 'delete',
                      icon: <AnimatedIcon name="trash-2" />,
                      label: localeText(localeCode, '删除镜像', 'Delete image'),
                      danger: true,
                      onClick: () =>
                        modal.confirm({
                          title: localeText(
                            localeCode,
                            '确认删除镜像入口？',
                            'Delete this image entry?',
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
        )
      },
    },
  ]
  if (imageCategory === 'storage') columns.splice(-1)

  const inspectedRowId = inspectedItem?.id ?? (editorOpen ? editing?.id : undefined)

  return (
    <div className="soha-page soha-virtualization-page">
      <ReadFeedback
        query={imagesQuery}
        label={localeText(
          localeCode,
          imageCategory === 'storage' ? '存储卷' : '镜像模板',
          imageCategory === 'storage' ? 'Storage' : 'Images',
        )}
      />
      <ComputeMutationFeedback
        operations={[
          {
            label: localeText(localeCode, '新增资源入口', 'Create resource entry'),
            mutation: createMutation,
            target: createMutation.variables?.name,
            receipt: {
              message: localeText(localeCode, '资源入口记录已保存', 'Resource entry saved'),
            },
          },
          {
            label: localeText(localeCode, '更新资源入口', 'Update resource entry'),
            mutation: updateMutation,
            target: updateMutation.variables?.id,
            receipt: {
              message: localeText(localeCode, '资源入口记录已保存', 'Resource entry saved'),
            },
          },
          {
            label: localeText(localeCode, '删除资源入口', 'Delete resource entry'),
            mutation: deleteMutation,
            target: deleteMutation.variables,
            receipt: {
              message: localeText(localeCode, '资源入口记录已删除', 'Resource entry deleted'),
            },
          },
        ]}
      />
      <VirtualizationAdminTable
        rowKey="id"
        toolbar={
          <ComputeListToolbar
            inline
            search={{
              value: filters.search ?? '',
              onChange: (value) =>
                setFilters((current) => ({ ...current, search: value || undefined, page: 1 })),
              placeholder:
                imageCategory === 'catalog'
                  ? localeText(
                      localeCode,
                      '搜索镜像、平台、系统或架构',
                      'Search image, platform, or arch',
                    )
                  : localeText(
                      localeCode,
                      '搜索存储、平台、节点或类型',
                      'Search storage, node, or type',
                    ),
            }}
          />
        }
        toolbarExtra={
          <span className="soha-compute-toolbar__summary">
            {localeText(localeCode, `共 ${imagesPage.total} 条`, `${imagesPage.total} total`)}
          </span>
        }
        showRefresh
        refreshing={imagesQuery.isFetching}
        onRefresh={() => void imagesQuery.refetch()}
        primaryActions={
          canCreateImages && imageCategory === 'catalog' ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="plus" />}
              onClick={() => openImageEditor()}
            >
              {localeText(localeCode, '新增镜像入口', 'Add image entry')}
            </Button>
          ) : null
        }
        empty={
          imagesQuery.isError
            ? localeText(localeCode, '数据读取失败，请先重试', 'Read failed; retry first')
            : undefined
        }
        loading={imagesQuery.isLoading}
        dataSource={imagesPage.items}
        columns={columns}
        onChange={(_pagination, _filters, sorter) => {
          const next = extractTableSort(sorter)
          setFilters((current) =>
            current.sortBy === next.sortBy && current.sortOrder === next.sortOrder
              ? current
              : { ...current, sortBy: next.sortBy, sortOrder: next.sortOrder, page: 1 },
          )
        }}
        rowClassName={(record: VirtualizationImage) =>
          inspectedRowId === record.id ? 'soha-table-row-inspected' : ''
        }
        scroll={{ x: 1546 }}
        pagination={pageTablePagination(imagesPage, setFilters)}
        paginationSummary={(total, range) =>
          localeText(
            localeCode,
            virtualizationPageSummary(total, range),
            total > 0 ? `${range[0]}-${range[1]} of ${total}` : '0 of 0',
          )
        }
      />
      <SplitInspector
        open={Boolean(inspectedItem) && !editorOpen}
        width={480}
        destroyOnHidden
        dataTestId="virtualization-image-inspector"
        title={
          inspectedItem
            ? inspectedItem.name
            : localeText(
                localeCode,
                imageCategory === 'storage' ? '存储详情' : '镜像详情',
                imageCategory === 'storage' ? 'Storage details' : 'Image details',
              )
        }
        extra={
          inspectedItem && canEditImage(inspectedItem) ? (
            <Button
              size="small"
              icon={<AnimatedIcon name="pencil" />}
              onClick={() => openImageEditor(inspectedItem)}
            >
              {localeText(localeCode, '编辑', 'Edit')}
            </Button>
          ) : undefined
        }
        onClose={() => setInspectedItem(null)}
      >
        {inspectedItem ? (
          <Descriptions size="small" bordered column={1}>
            <Descriptions.Item label={localeText(localeCode, '名称', 'Name')}>
              {inspectedItem.name}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '提供方', 'Provider')}>
              <MetadataTag
                label={providerLabel(inspectedItem.provider)}
                tone={inspectedItem.provider === 'pve' ? 'gold' : 'blue'}
              />
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '连接', 'Connection')}>
              {inspectedItem.connectionName || inspectedItem.connectionId || '-'}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '类型', 'Type')}>
              {imageResourceType(inspectedItem, localeCode)}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '状态', 'Status')}>
              {statusTag(inspectedItem.status)}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '命名空间', 'Namespace')}>
              {inspectedItem.namespace || '-'}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '操作系统', 'Operating system')}>
              {inspectedItem.osType || '-'}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '节点', 'Node')}>
              {inspectedItem.node || '-'}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '存储', 'Storage')}>
              {inspectedItem.storage || '-'}
            </Descriptions.Item>
            <Descriptions.Item label="StorageClass">
              {inspectedItem.storageClass || '-'}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '大小', 'Size')}>
              {inspectedItem.sizeGiB ? `${inspectedItem.sizeGiB} GiB` : '-'}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '来源类型', 'Source type')}>
              {inspectedItem.sourceKind || inspectedItem.source || '-'}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '来源引用', 'Source reference')}>
              {inspectedItem.sourceRef || '-'}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '校验和', 'Checksum')}>
              {typeof inspectedItem.config?.checksum === 'string'
                ? inspectedItem.config.checksum
                : '-'}
            </Descriptions.Item>
            <Descriptions.Item label={localeText(localeCode, '描述', 'Description')}>
              {inspectedItem.description || '-'}
            </Descriptions.Item>
            {extraConfigEntries.map(([key, value]) => (
              <Descriptions.Item key={key} label={key}>
                {typeof value === 'object' ? JSON.stringify(value) : String(value)}
              </Descriptions.Item>
            ))}
          </Descriptions>
        ) : null}
      </SplitInspector>
      <ComputeFormInspector
        open={editorOpen}
        width={480}
        dataTestId="virtualization-image-form-inspector"
        dirty={editorDirty}
        submitting={savePending}
        title={
          editing
            ? localeText(localeCode, '编辑镜像入口', 'Edit image entry')
            : localeText(localeCode, '新增镜像入口', 'Add image entry')
        }
        submitLabel={localeText(localeCode, '保存', 'Save')}
        cancelLabel={localeText(localeCode, '取消', 'Cancel')}
        onSubmit={() => form.submit()}
        onClose={closeImageEditor}
      >
        <ComputeOperationFeedback
          label={localeText(localeCode, '保存资源入口', 'Save record')}
          pending={createMutation.isPending || updateMutation.isPending}
          error={updateMutation.error || createMutation.error}
          target={
            updateMutation.error ? updateMutation.variables?.id : createMutation.variables?.name
          }
        />
        <ReadFeedback
          query={clustersQuery}
          label={localeText(localeCode, '连接选项', 'Connection options')}
        />
        <Form<VirtualizationImageInput>
          form={form}
          layout="vertical"
          preserve={false}
          onValuesChange={() => setEditorDirty(true)}
          onFinish={(values) => {
            const payload = buildImagePayload(values)
            if (editing) updateMutation.mutate({ id: editing.id, payload })
            else createMutation.mutate(payload)
          }}
          initialValues={imageFormValues(editing)}
        >
          <ComputeFormSection title={localeText(localeCode, '基础与来源', 'Source & target')}>
            <Form.Item
              name="name"
              label={localeText(localeCode, '名称', 'Name')}
              rules={[{ required: true }]}
            >
              <Input />
            </Form.Item>
            <div className="soha-form-grid-2">
              <Form.Item
                name="provider"
                label={localeText(localeCode, '提供方', 'Provider')}
                rules={[{ required: true }]}
              >
                <Select
                  options={[
                    { value: 'kubevirt', label: 'KubeVirt' },
                    { value: 'pve', label: 'PVE' },
                  ]}
                />
              </Form.Item>
              <Form.Item
                name="connectionId"
                label={localeText(localeCode, '连接', 'Connection')}
                rules={[{ required: true }]}
              >
                <Select
                  showSearch={{ optionFilterProp: 'label' }}
                  loading={clustersQuery.isFetching}
                  notFoundContent={
                    clustersQuery.isError
                      ? localeText(
                          localeCode,
                          '连接选项读取失败，请重试',
                          'Connection options could not be read; retry',
                        )
                      : undefined
                  }
                  options={clusters
                    .filter((item) => !imageProvider || item.provider === imageProvider)
                    .map((item) => ({ value: item.id, label: item.name }))}
                />
              </Form.Item>
            </div>
            <div className="soha-form-grid-2">
              <Form.Item
                name="sourceKind"
                label={localeText(localeCode, '来源类型', 'Source type')}
                rules={[{ required: true }]}
              >
                <Select
                  options={
                    imageProvider === 'pve'
                      ? [
                          { value: 'cloud_image', label: 'PVE cloud image (QCOW2)' },
                          { value: 'template', label: 'PVE template' },
                          { value: 'iso', label: 'PVE ISO' },
                        ]
                      : [
                          { value: 'datasource', label: 'KubeVirt DataSource' },
                          { value: 'pvc', label: 'PVC' },
                        ]
                  }
                />
              </Form.Item>
              <Form.Item
                name="sourceRef"
                label={localeText(localeCode, '来源引用', 'Source reference')}
                rules={[{ required: true }]}
              >
                <Input
                  placeholder={
                    imageProvider === 'pve' ? 'VMID 或 storage:volume' : 'namespace/name'
                  }
                />
              </Form.Item>
            </div>
            {imageProvider === 'kubevirt' ? (
              <Form.Item name="namespace" label={localeText(localeCode, '命名空间', 'Namespace')}>
                <Input />
              </Form.Item>
            ) : null}
          </ComputeFormSection>
          <ComputeFormSection title={localeText(localeCode, '系统与校验', 'System & metadata')}>
            <Form.Item name={['config', 'cloudInitSupported']} valuePropName="checked">
              <Checkbox>
                {localeText(localeCode, '已确认镜像支持 cloud-init', 'Cloud-init support verified')}
              </Checkbox>
            </Form.Item>
            <div className="soha-form-grid-2">
              <Form.Item
                name="osType"
                label={localeText(localeCode, '操作系统', 'Operating system')}
              >
                <Input placeholder="alpine / ubuntu / windows" />
              </Form.Item>
              <Form.Item name="sizeGiB" label={localeText(localeCode, '大小 GiB', 'Size GiB')}>
                <InputNumber min={1} className="soha-vrt-fill" />
              </Form.Item>
            </div>
            <Form.Item name="description" label={localeText(localeCode, '描述', 'Description')}>
              <Input.TextArea rows={3} />
            </Form.Item>
          </ComputeFormSection>
        </Form>
      </ComputeFormInspector>
    </div>
  )
}
