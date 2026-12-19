import { useEffect, useState } from 'react'
import { Button, Form, Input, InputNumber, Select, Space } from 'antd'
import type { FormInstance } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { ManagementIconButton } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import {
  ComputeFormInspector,
  ComputeFormSection,
  ComputeOperationFeedback,
} from '@/features/compute'
import { localeText, useI18n } from '@/i18n'
import type {
  VirtualMachine,
  VirtualMachineDevice,
  VirtualMachineDiskChange,
  VirtualMachineResizeInput,
} from '@/features/virtualization/virtualization-types'
import { virtualMachineRootDiskGiB } from '@/features/virtualization/virtualization-model'

export interface VirtualMachineResizeFormValues {
  cpu?: number
  memoryMiB?: number
  rootDiskId?: string
  rootDiskSizeGiB?: number
  disks?: VirtualMachineDiskChange[]
  networks?: Array<{ network: string; model?: string; add?: boolean }>
}

const VM_CAPABILITIES = {
  cpu: 'vm.resource.cpu.resize',
  memory: 'vm.resource.memory.resize',
  diskAdd: 'vm.resource.disk.add',
  diskResize: 'vm.resource.disk.resize',
  networkAdd: 'vm.resource.network.add',
} as const

function memoryLabel(memoryMiB?: number) {
  if (!memoryMiB) return ''
  return memoryMiB % 1024 === 0 ? `${memoryMiB / 1024} GiB` : `${memoryMiB} MiB`
}

interface VmResizeInspectorProps {
  form: FormInstance<VirtualMachineResizeFormValues>
  resizeTarget: VirtualMachine | null
  resizeDevicesQuery: {
    data?: VirtualMachineDevice[]
    isFetching: boolean
    isError: boolean
    isLoading?: boolean
    error?: unknown
    refetch?: () => unknown
  }
  discoveredDisks: VirtualMachineDevice[]
  discoveredStorageOptions: Array<{ value: string; label: string }>
  discoveredNetworkOptions: Array<{ value: string; label: string }>
  defaultRootDisk: (
    disks: VirtualMachineDevice[],
    currentSizeGiB?: number,
  ) => VirtualMachineDevice | undefined
  pending: boolean
  error?: Error | null
  errorTarget?: string
  onSubmit: (payload: VirtualMachineResizeInput) => void
  onClose: () => void
}

export function VmResizeInspector({
  form,
  resizeTarget,
  resizeDevicesQuery,
  discoveredDisks,
  discoveredStorageOptions,
  discoveredNetworkOptions,
  defaultRootDisk,
  pending,
  error,
  errorTarget,
  onSubmit,
  onClose,
}: VmResizeInspectorProps) {
  const { localeCode } = useI18n()
  const [dirty, setDirty] = useState(false)
  const resizeDisks = Form.useWatch('disks', form) ?? []
  const selectedRootDiskId = Form.useWatch('rootDiskId', form)
  const selectedRootDisk = discoveredDisks.find((item) => item.id === selectedRootDiskId)

  useEffect(() => {
    if (!resizeTarget) {
      setDirty(false)
      return
    }
    setDirty(false)
    form.resetFields()
    form.setFieldsValue({
      cpu: resizeTarget.cpu,
      memoryMiB: resizeTarget.memoryMiB,
      rootDiskId: undefined,
      rootDiskSizeGiB: undefined,
      disks: [],
      networks: [],
    })
  }, [form, resizeTarget])

  useEffect(() => {
    if (!resizeTarget || discoveredDisks.length === 0 || form.getFieldValue('rootDiskId')) {
      return
    }
    const disk = defaultRootDisk(discoveredDisks, virtualMachineRootDiskGiB(resizeTarget))
    if (!disk) return
    form.setFieldsValue({
      rootDiskId: disk.id,
      rootDiskSizeGiB: disk.sizeGiB,
    })
  }, [defaultRootDisk, discoveredDisks, form, resizeTarget])

  return (
    <ComputeFormInspector
      open={Boolean(resizeTarget)}
      width={480}
      dataTestId="virtualization-vm-resize-inspector"
      dirty={dirty}
      submitting={pending}
      title={localeText(
        localeCode,
        `调整规格：${resizeTarget?.name ?? ''}`,
        `Resize: ${resizeTarget?.name ?? ''}`,
      )}
      submitLabel={localeText(localeCode, '提交调整', 'Submit resize')}
      cancelLabel={localeText(localeCode, '取消', 'Cancel')}
      onSubmit={() => form.submit()}
      onClose={() => {
        if (!pending) {
          setDirty(false)
          onClose()
        }
      }}
    >
      <div className="soha-vm-form-context">
        <AnimatedIcon name="settings" />
        <div>
          <strong>{resizeTarget?.name}</strong>
          <p>
            {localeText(localeCode, '当前配置', 'Current allocation')} · {resizeTarget?.cpu ?? '-'}{' '}
            vCPU / {memoryLabel(resizeTarget?.memoryMiB) || '-'} / {resizeTarget?.diskGiB ?? '-'}{' '}
            GiB
          </p>
        </div>
      </div>
      <ReadFeedback
        query={resizeDevicesQuery as Parameters<typeof ReadFeedback>[0]['query']}
        label={localeText(localeCode, '设备配置', 'Devices')}
      />
      <ComputeOperationFeedback
        label={localeText(localeCode, '调整规格', 'Resize VM')}
        pending={pending}
        error={error}
        target={errorTarget}
      />
      <Form<VirtualMachineResizeFormValues>
        form={form}
        layout="vertical"
        preserve={false}
        onValuesChange={() => setDirty(true)}
        initialValues={{
          cpu: resizeTarget?.cpu,
          memoryMiB: resizeTarget?.memoryMiB,
          disks: [],
          networks: [],
        }}
        onFinish={(payload) => {
          if (!resizeTarget) return
          const rootDiskChange =
            resizeTarget.capabilities?.includes(VM_CAPABILITIES.diskResize) &&
            payload.rootDiskId &&
            payload.rootDiskSizeGiB &&
            selectedRootDisk?.sizeGiB &&
            payload.rootDiskSizeGiB > selectedRootDisk.sizeGiB
              ? [{ id: payload.rootDiskId, sizeGiB: payload.rootDiskSizeGiB, add: false }]
              : []
          const diskChanges = [
            ...rootDiskChange,
            ...(payload.disks ?? []).filter(
              (disk) => !rootDiskChange.some((root) => root.id === disk.id),
            ),
          ]
          onSubmit({
            cpu: payload.cpu,
            memoryMiB: payload.memoryMiB,
            disks: resizeTarget.capabilities?.some(
              (item) => item === VM_CAPABILITIES.diskAdd || item === VM_CAPABILITIES.diskResize,
            )
              ? diskChanges
              : undefined,
            networks: resizeTarget.capabilities?.includes(VM_CAPABILITIES.networkAdd)
              ? payload.networks
              : undefined,
          })
        }}
      >
        <ComputeFormSection
          title={localeText(localeCode, '计算资源', 'Compute resources')}
          description={localeText(
            localeCode,
            'CPU 和内存可调高或调低，是否支持热变更由 Provider 决定。',
            'CPU and memory changes depend on provider hot-resize support.',
          )}
        >
          <div className="soha-form-grid-2">
            <Form.Item
              name="cpu"
              label={localeText(localeCode, 'CPU 核数', 'vCPUs')}
              rules={[{ required: true }]}
            >
              <InputNumber
                min={1}
                precision={0}
                className="soha-vrt-fill"
                disabled={!resizeTarget?.capabilities?.includes(VM_CAPABILITIES.cpu)}
              />
            </Form.Item>
            <Form.Item
              name="memoryMiB"
              label={localeText(localeCode, '内存 MiB', 'Memory MiB')}
              rules={[{ required: true }]}
            >
              <InputNumber
                min={128}
                step={128}
                precision={0}
                className="soha-vrt-fill"
                disabled={!resizeTarget?.capabilities?.includes(VM_CAPABILITIES.memory)}
              />
            </Form.Item>
          </div>
        </ComputeFormSection>

        <ComputeFormSection
          title={localeText(localeCode, '磁盘配置', 'Disk configuration')}
          description={localeText(
            localeCode,
            '磁盘不可缩容。关机要求与热插拔限制由 Provider Adapter 执行并返回。',
            'Disks cannot be shrunk. Hot-plug rules are enforced by the provider adapter.',
          )}
        >
          <Form.Item
            name="rootDiskId"
            label={localeText(localeCode, '系统盘设备', 'Root disk device')}
            rules={
              resizeTarget?.capabilities?.includes(VM_CAPABILITIES.diskResize)
                ? [
                    {
                      required: true,
                      message: localeText(
                        localeCode,
                        '请选择要扩容的系统盘设备',
                        'Select the root disk to expand',
                      ),
                    },
                  ]
                : []
            }
          >
            <Select
              loading={resizeDevicesQuery.isFetching}
              placeholder={localeText(
                localeCode,
                '选择实际启动盘设备',
                'Select the boot disk device',
              )}
              options={discoveredDisks.map((item) => ({
                value: item.id,
                label: `${item.id}${item.sizeGiB ? ` (${item.sizeGiB} GiB)` : ''}`,
              }))}
              onChange={(id) => {
                const disk = discoveredDisks.find((item) => item.id === id)
                form.setFieldValue('rootDiskSizeGiB', disk?.sizeGiB)
              }}
            />
          </Form.Item>
          <Form.Item
            name="rootDiskSizeGiB"
            label={localeText(localeCode, '系统盘目标容量 GiB', 'Target root disk size GiB')}
          >
            <InputNumber
              min={selectedRootDisk?.sizeGiB ?? 1}
              precision={0}
              className="soha-vrt-fill"
              disabled={
                !resizeTarget?.capabilities?.includes(VM_CAPABILITIES.diskResize) ||
                !selectedRootDisk?.sizeGiB
              }
            />
          </Form.Item>
          <Form.List name="disks">
            {(fields, { add, remove }) => (
              <Space orientation="vertical" className="soha-vrt-fill">
                {fields.map(({ key, name }) => (
                  <div key={key} className="soha-vrt-form-grid soha-vrt-form-grid--resize-disk-row">
                    <Form.Item name={[name, 'add']} initialValue={true}>
                      <Select
                        options={[
                          {
                            value: true,
                            label: localeText(localeCode, '新增磁盘', 'Add disk'),
                          },
                          {
                            value: false,
                            label: localeText(localeCode, '扩容磁盘', 'Expand disk'),
                          },
                        ]}
                      />
                    </Form.Item>
                    {resizeDisks[name]?.add === false ? (
                      <Form.Item name={[name, 'id']} rules={[{ required: true }]}>
                        <Select
                          placeholder={localeText(
                            localeCode,
                            '选择已有磁盘',
                            'Select existing disk',
                          )}
                          options={discoveredDisks.map((item) => ({
                            value: item.id,
                            label: `${item.id}${item.sizeGiB ? ` (${item.sizeGiB} GiB)` : ''}`,
                          }))}
                        />
                      </Form.Item>
                    ) : (
                      <div className="soha-vrt-form-row-hint">
                        {localeText(localeCode, '自动分配标识', 'Auto ID')}
                      </div>
                    )}
                    <Form.Item
                      name={[name, 'storage']}
                      rules={
                        resizeDisks[name]?.add === false
                          ? []
                          : [
                              {
                                required: true,
                                message: localeText(
                                  localeCode,
                                  '请选择虚拟化存储',
                                  'Select virtualization storage',
                                ),
                              },
                            ]
                      }
                    >
                      {resizeDisks[name]?.add === false ? (
                        <div className="soha-vrt-form-row-hint">
                          {localeText(localeCode, '沿用原存储', 'Keep storage')}
                        </div>
                      ) : (
                        <Select
                          showSearch
                          placeholder={localeText(localeCode, '选择存储', 'Select storage')}
                          options={discoveredStorageOptions}
                          loading={resizeDevicesQuery.isFetching}
                        />
                      )}
                    </Form.Item>
                    <Form.Item name={[name, 'sizeGiB']} rules={[{ required: true }]}>
                      <Space.Compact block>
                        <InputNumber
                          min={
                            resizeDisks[name]?.add === false
                              ? (discoveredDisks.find((item) => item.id === resizeDisks[name]?.id)
                                  ?.sizeGiB ?? 1)
                              : 1
                          }
                          precision={0}
                          style={{ width: '100%' }}
                        />
                        <Space.Addon>GiB</Space.Addon>
                      </Space.Compact>
                    </Form.Item>
                    <ManagementIconButton
                      aria-label={localeText(localeCode, '移除磁盘变更', 'Remove disk change')}
                      tooltip={localeText(localeCode, '移除', 'Remove')}
                      icon={<AnimatedIcon name="trash-2" />}
                      onClick={() => remove(name)}
                    />
                  </div>
                ))}
                <Button
                  icon={<AnimatedIcon name="plus" />}
                  onClick={() => add({ add: true })}
                  disabled={
                    !resizeTarget?.capabilities?.includes(VM_CAPABILITIES.diskAdd) &&
                    !resizeTarget?.capabilities?.includes(VM_CAPABILITIES.diskResize)
                  }
                >
                  {localeText(localeCode, '添加磁盘操作', 'Add disk operation')}
                </Button>
              </Space>
            )}
          </Form.List>
        </ComputeFormSection>

        <ComputeFormSection
          collapsible
          defaultCollapsed={false}
          title={localeText(localeCode, '网络配置', 'Network configuration')}
        >
          <Form.List name="networks">
            {(fields, { add, remove }) => (
              <Space orientation="vertical" className="soha-vrt-fill">
                {fields.map(({ key, name }) => (
                  <div key={key} className="soha-vrt-form-grid soha-vrt-form-grid--network-row">
                    <div className="soha-vrt-form-row-hint">
                      {localeText(localeCode, '自动分配标识', 'Auto ID')}
                    </div>
                    <Form.Item name={[name, 'network']} rules={[{ required: true }]}>
                      <Select
                        showSearch
                        placeholder={localeText(
                          localeCode,
                          '选择虚拟化网络',
                          'Select a virtualization network',
                        )}
                        options={discoveredNetworkOptions}
                        loading={resizeDevicesQuery.isFetching}
                      />
                    </Form.Item>
                    <Form.Item name={[name, 'model']} initialValue="virtio">
                      <Input placeholder={localeText(localeCode, '接口型号', 'Interface model')} />
                    </Form.Item>
                    <ManagementIconButton
                      aria-label={localeText(
                        localeCode,
                        '移除网卡变更',
                        'Remove network interface change',
                      )}
                      tooltip={localeText(localeCode, '移除', 'Remove')}
                      icon={<AnimatedIcon name="trash-2" />}
                      onClick={() => remove(name)}
                    />
                  </div>
                ))}
                <Button
                  icon={<AnimatedIcon name="plus" />}
                  onClick={() => add({ add: true, model: 'virtio' })}
                  disabled={!resizeTarget?.capabilities?.includes(VM_CAPABILITIES.networkAdd)}
                >
                  {localeText(localeCode, '新增网卡', 'Add network interface')}
                </Button>
              </Space>
            )}
          </Form.List>
          <ContextFeedback
            showIcon
            type="warning"
            title={localeText(
              localeCode,
              '确认提交后将异步应用资源变更',
              'Resource changes apply asynchronously after submission',
            )}
          />
        </ComputeFormSection>
      </Form>
    </ComputeFormInspector>
  )
}
