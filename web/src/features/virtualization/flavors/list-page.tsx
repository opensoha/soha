import { readableQueryData, writeOutcomeUnknown } from '@/utils/query-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import {
  ComputeFormInspector,
  ComputeFormSection,
  ComputeListToolbar,
  ComputeMutationFeedback,
  ComputeOperationFeedback,
  matchesComputeSearch,
} from '@/features/compute'
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { App, Button, Form, Input, InputNumber, Switch } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { hasAllowedAction } from '@/features/auth'
import { tableColumnPresets } from '@/utils/table-columns'
import { BooleanTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { localeText, useI18n } from '@/i18n'
import {
  virtualizationMutations,
  withVirtualizationMutationSuccess,
} from '@/features/virtualization/mutations'
import { virtualizationQueries } from '@/features/virtualization/queries'
import { useVirtualizationPermissions } from '@/features/virtualization/shared/use-virtualization-permissions'
import { VirtualizationAdminTable } from '@/features/virtualization/shared/ui'
import { TableCellText } from '@/components/table-cell-content'
import { localTableSummary } from '@/features/virtualization/virtualization-model'
import '@/features/virtualization/virtualization-workbench.css'
import type {
  VirtualizationFlavor,
  VirtualizationFlavorInput,
} from '@/features/virtualization/virtualization-types'
import { AnimatedIcon } from '@/components/animated-icon'

const tableEllipsis = { showTitle: false } as const

function tableTooltipText(value: unknown) {
  const text = String(value ?? '').trim() || '-'
  return <TableCellText className="soha-vrt-table-tooltip-text" value={text} />
}

export function VirtualizationFlavorsPage() {
  const [editing, setEditing] = useState<VirtualizationFlavor | null>(null)
  const [editorOpen, setEditorOpen] = useState(false)
  const [editorDirty, setEditorDirty] = useState(false)
  const [search, setSearch] = useState('')
  const [form] = Form.useForm<VirtualizationFlavorInput>()
  const { virtualizationModuleEnabled, canCreateFlavors, canUpdateFlavors, canDeleteFlavors } =
    useVirtualizationPermissions()
  const queryClient = useQueryClient()
  const { message, modal } = App.useApp()
  const { localeCode } = useI18n()
  const flavorsQuery = useQuery(virtualizationQueries.flavors(virtualizationModuleEnabled))
  const flavors = readableQueryData(flavorsQuery) ?? []
  const flavorRows = useMemo(() => {
    return flavors.filter((record) =>
      matchesComputeSearch(search, [
        record.id,
        record.name,
        record.description,
        record.provider,
        record.cpu,
        `${record.cpu} vcpu`,
        record.memoryMiB,
        `${Math.round((record.memoryMiB ?? 0) / 1024)} gib`,
        record.diskGiB,
        `${record.diskGiB} gib`,
        record.enabled !== false ? '启用 enabled' : '禁用 disabled',
      ]),
    )
  }, [flavors, search])

  const afterSave = () => {
    message.success(localeText(localeCode, '规格已保存', 'Flavor saved'))
    setEditorOpen(false)
    setEditorDirty(false)
    setEditing(null)
    form.resetFields()
  }
  const createMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.createFlavor(queryClient), afterSave),
  )
  const updateMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.updateFlavor(queryClient), afterSave),
  )
  const deleteMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.deleteFlavor(queryClient), () =>
      message.success(localeText(localeCode, '规格已删除', 'Flavor deleted')),
    ),
  )
  const savePending = createMutation.isPending || updateMutation.isPending

  function openEditor(record?: VirtualizationFlavor) {
    if (savePending) return
    if (!writeOutcomeUnknown(createMutation.error)) createMutation.reset()
    if (!writeOutcomeUnknown(updateMutation.error)) updateMutation.reset()
    setEditing(record ?? null)
    setEditorDirty(false)
    form.resetFields()
    form.setFieldsValue(record ?? { cpu: 2, memoryMiB: 4096, diskGiB: 40, enabled: true })
    setEditorOpen(true)
  }

  function closeEditor() {
    if (savePending) return
    setEditorOpen(false)
    setEditorDirty(false)
    setEditing(null)
    form.resetFields()
  }

  const columns: ColumnsType<VirtualizationFlavor> = [
    {
      title: localeText(localeCode, '名称', 'Name'),
      dataIndex: 'name',
      sorter: (left, right) => (left.name || '').localeCompare(right.name || ''),
      fixed: 'left',
      render: tableTooltipText,
      ellipsis: tableEllipsis,
      width: 180,
    },
    {
      title: 'CPU',
      dataIndex: 'cpu',
      sorter: (left, right) => (left.cpu ?? 0) - (right.cpu ?? 0),
      width: 90,
    },
    {
      title: localeText(localeCode, '内存 MiB', 'Memory MiB'),
      dataIndex: 'memoryMiB',
      sorter: (left, right) => (left.memoryMiB ?? 0) - (right.memoryMiB ?? 0),
      width: 120,
    },
    {
      title: localeText(localeCode, '磁盘 GiB', 'Disk GiB'),
      dataIndex: 'diskGiB',
      sorter: (left, right) => (left.diskGiB ?? 0) - (right.diskGiB ?? 0),
      width: 120,
    },
    {
      title: localeText(localeCode, '状态', 'Status'),
      dataIndex: 'enabled',
      sorter: (left, right) => Number(left.enabled !== false) - Number(right.enabled !== false),
      render: (value) => (
        <BooleanTag
          value={value !== false}
          trueLabel={localeText(localeCode, '启用', 'Enabled')}
          falseLabel={localeText(localeCode, '禁用', 'Disabled')}
        />
      ),
      width: 100,
    },
    {
      title: localeText(localeCode, '描述', 'Description'),
      dataIndex: 'description',
      sorter: (left, right) => (left.description || '').localeCompare(right.description || ''),
      render: (value) => tableTooltipText(value || '-'),
      ellipsis: tableEllipsis,
      width: 320,
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: localeText(localeCode, '操作', 'Actions'),
      render: (_value, record) => {
        const canUpdate = canUpdateFlavors && hasAllowedAction(record.allowedActions, 'update')
        const canDelete = canDeleteFlavors && hasAllowedAction(record.allowedActions, 'delete')
        return (
          <TableRowActionMenu
            targetLabel={record.name}
            items={[
              ...(canUpdate
                ? [
                    {
                      key: 'edit',
                      icon: <AnimatedIcon name="pencil" />,
                      label: localeText(localeCode, '编辑规格', 'Edit flavor'),
                      onClick: () => openEditor(record),
                    },
                  ]
                : []),
              { type: 'divider' as const },
              ...(canDelete
                ? [
                    {
                      key: 'delete',
                      icon: <AnimatedIcon name="trash-2" />,
                      label: localeText(localeCode, '删除规格', 'Delete flavor'),
                      danger: true,
                      onClick: () =>
                        modal.confirm({
                          title: localeText(localeCode, '确认删除规格？', 'Delete this flavor?'),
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

  return (
    <div className="soha-page soha-virtualization-page">
      <ReadFeedback query={flavorsQuery} label={localeText(localeCode, '规格', 'Flavors')} />
      <ComputeMutationFeedback
        operations={[
          {
            label: localeText(localeCode, '新增规格', 'Create flavor'),
            mutation: createMutation,
            target: createMutation.variables?.name,
            receipt: {
              message: localeText(localeCode, '规格记录已保存', 'Flavor record saved'),
            },
          },
          {
            label: localeText(localeCode, '更新规格', 'Update flavor'),
            mutation: updateMutation,
            target: updateMutation.variables?.id,
            receipt: {
              message: localeText(localeCode, '规格记录已保存', 'Flavor record saved'),
            },
          },
          {
            label: localeText(localeCode, '删除规格', 'Delete flavor'),
            mutation: deleteMutation,
            target: deleteMutation.variables,
            receipt: {
              message: localeText(localeCode, '规格记录已删除', 'Flavor record deleted'),
            },
          },
        ]}
      />
      <VirtualizationAdminTable
        rowKey="id"
        localSorting
        toolbar={
          <ComputeListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: localeText(
                localeCode,
                '搜索规格、CPU、内存或磁盘',
                'Search flavor, CPU, RAM, disk',
              ),
            }}
          />
        }
        toolbarExtra={
          <span className="soha-compute-toolbar__summary">
            {localeText(localeCode, `共 ${flavorRows.length} 条`, `${flavorRows.length} total`)}
          </span>
        }
        showRefresh
        refreshing={flavorsQuery.isFetching}
        onRefresh={() => void flavorsQuery.refetch()}
        primaryActions={
          canCreateFlavors ? (
            <Button type="primary" icon={<AnimatedIcon name="plus" />} onClick={() => openEditor()}>
              {localeText(localeCode, '新增规格', 'Add flavor')}
            </Button>
          ) : null
        }
        empty={
          flavorsQuery.isError
            ? localeText(localeCode, '数据读取失败，请先重试', 'Read failed; retry first')
            : undefined
        }
        loading={flavorsQuery.isLoading}
        dataSource={flavorRows}
        columns={columns}
        rowClassName={(record: VirtualizationFlavor) =>
          editorOpen && editing?.id === record.id ? 'soha-table-row-inspected' : ''
        }
        paginationSummary={localeText(
          localeCode,
          localTableSummary(flavorRows.length, flavors.length),
          `${flavorRows.length} of ${flavors.length}`,
        )}
        scroll={{ x: 1070 }}
      />
      <ComputeFormInspector
        open={editorOpen}
        width={480}
        dataTestId="virtualization-flavor-form-inspector"
        dirty={editorDirty}
        submitting={savePending}
        title={
          editing
            ? localeText(localeCode, '编辑规格', 'Edit flavor')
            : localeText(localeCode, '新增规格', 'Add flavor')
        }
        submitLabel={localeText(localeCode, '保存', 'Save')}
        cancelLabel={localeText(localeCode, '取消', 'Cancel')}
        onSubmit={() => form.submit()}
        onClose={closeEditor}
      >
        <ComputeOperationFeedback
          label={localeText(localeCode, '保存规格', 'Save record')}
          pending={createMutation.isPending || updateMutation.isPending}
          error={updateMutation.error || createMutation.error}
          target={
            updateMutation.error ? updateMutation.variables?.id : createMutation.variables?.name
          }
        />
        <Form<VirtualizationFlavorInput>
          form={form}
          layout="vertical"
          preserve={false}
          onValuesChange={() => setEditorDirty(true)}
          onFinish={(values) =>
            editing
              ? updateMutation.mutate({ id: editing.id, payload: values })
              : createMutation.mutate(values)
          }
          initialValues={editing ?? { cpu: 2, memoryMiB: 4096, diskGiB: 40, enabled: true }}
        >
          <ComputeFormSection title={localeText(localeCode, '基础信息', 'Basic information')}>
            <Form.Item
              name="name"
              label={localeText(localeCode, '名称', 'Name')}
              rules={[{ required: true }]}
            >
              <Input />
            </Form.Item>
            <Form.Item
              name="enabled"
              label={localeText(localeCode, '启用', 'Enabled')}
              valuePropName="checked"
            >
              <Switch />
            </Form.Item>
            <Form.Item name="description" label={localeText(localeCode, '描述', 'Description')}>
              <Input.TextArea rows={3} />
            </Form.Item>
          </ComputeFormSection>
          <ComputeFormSection title={localeText(localeCode, '资源配额', 'Resource allocation')}>
            <div className="soha-form-grid-2">
              <Form.Item name="cpu" label="CPU" rules={[{ required: true }]}>
                <InputNumber min={1} className="soha-vrt-fill" />
              </Form.Item>
              <Form.Item
                name="memoryMiB"
                label={localeText(localeCode, '内存 MiB', 'Memory MiB')}
                rules={[{ required: true }]}
              >
                <InputNumber min={128} className="soha-vrt-fill" />
              </Form.Item>
            </div>
            <Form.Item
              name="diskGiB"
              label={localeText(localeCode, '磁盘 GiB', 'Disk GiB')}
              rules={[{ required: true }]}
            >
              <InputNumber min={1} className="soha-vrt-fill" />
            </Form.Item>
          </ComputeFormSection>
        </Form>
      </ComputeFormInspector>
    </div>
  )
}
