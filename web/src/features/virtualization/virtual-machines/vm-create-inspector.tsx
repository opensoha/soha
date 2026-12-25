import { useEffect, useState, type ReactNode } from 'react'
import {
  AutoComplete,
  Button,
  Collapse,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Steps,
  Switch,
} from 'antd'
import type { FormInstance } from 'antd'
import type { OperationalPlan } from '@opensoha/contracts/gen/ts/sohaapi'
import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { ManagementIconButton } from '@/components/management-list'
import { OperationalPlanContent } from '@/components/operational-plan-modal'
import { ReadFeedback } from '@/components/request-feedback'
import {
  ComputeFormInspector,
  ComputeFormSection,
  ComputeMutationFeedback,
} from '@/features/compute'
import { localeText, useI18n } from '@/i18n'
import type {
  VirtualMachine,
  VirtualizationCluster,
  VirtualizationFlavor,
  VirtualizationImage,
} from '@/features/virtualization/virtualization-types'
import type { VirtualMachineFormValues } from '@/features/virtualization/virtualization-model'

const VM_CAPABILITIES = {
  diskAdd: 'vm.resource.disk.add',
  networkAdd: 'vm.resource.network.add',
} as const

interface VmCreateInspectorProps {
  open: boolean
  currentStep: number
  onCurrentStepChange: (step: number) => void
  form: FormInstance<VirtualMachineFormValues>
  initialValues: Partial<VirtualMachineFormValues>
  cloneSource: VirtualMachine | null
  createProvider: string
  createSourceMode: string
  enableCloudInit: boolean
  managedGuestAccess: boolean
  registerRuntimeHost: boolean
  kubevirtNetworkType: string
  canCreateRuntimeHosts: boolean
  selectedCluster?: VirtualizationCluster
  selectedFlavor?: VirtualizationFlavor
  providerOptions: Array<{ value: string; label: string }>
  clusters: VirtualizationCluster[]
  compatibleFlavors: VirtualizationFlavor[]
  images: VirtualizationImage[]
  pveCloneSources: VirtualMachine[]
  pveCloneSourcesLoading: boolean
  pveNodeOptions: Array<{ value: string; label: string }>
  pveStorageOptions: Array<{ value: string; label: string }>
  pveSnippetStorageOptions: Array<{ value: string; label: string }>
  pveBridgeOptions: Array<{ value: string; label: string }>
  pveVMSourceRef: (item: VirtualMachine) => string
  guestCredentialFields: ReactNode
  clustersQuery: Parameters<typeof ReadFeedback>[0]['query']
  imagesQuery: Parameters<typeof ReadFeedback>[0]['query']
  flavorsQuery: Parameters<typeof ReadFeedback>[0]['query']
  createPlanMutation: Parameters<
    typeof ComputeMutationFeedback
  >[0]['operations'][number]['mutation']
  runtimePlanMutation: Parameters<
    typeof ComputeMutationFeedback
  >[0]['operations'][number]['mutation']
  createPlan: OperationalPlan | null
  planKind: 'vm' | 'runtime' | null
  submitting: boolean
  onGeneratePlan: (values: VirtualMachineFormValues) => void
  onConfirmCreate: () => void
  onInvalidatePlan: () => void
  onClose: () => void
}

export function VmCreateInspector({
  open,
  currentStep,
  onCurrentStepChange,
  form,
  initialValues,
  cloneSource,
  createProvider,
  createSourceMode,
  enableCloudInit,
  managedGuestAccess,
  registerRuntimeHost,
  kubevirtNetworkType,
  canCreateRuntimeHosts,
  selectedCluster,
  selectedFlavor,
  providerOptions,
  clusters,
  compatibleFlavors,
  images,
  pveCloneSources,
  pveCloneSourcesLoading,
  pveNodeOptions,
  pveStorageOptions,
  pveSnippetStorageOptions,
  pveBridgeOptions,
  pveVMSourceRef,
  guestCredentialFields,
  clustersQuery,
  imagesQuery,
  flavorsQuery,
  createPlanMutation,
  runtimePlanMutation,
  createPlan,
  planKind,
  submitting,
  onGeneratePlan,
  onConfirmCreate,
  onInvalidatePlan,
  onClose,
}: VmCreateInspectorProps) {
  const { localeCode } = useI18n()
  const [dirty, setDirty] = useState(false)
  const [approvalConfirmed, setApprovalConfirmed] = useState(false)

  useEffect(() => {
    setApprovalConfirmed(false)
  }, [createPlan])

  useEffect(() => {
    if (!open) {
      setDirty(false)
      setApprovalConfirmed(false)
    }
  }, [open])

  const planning = createPlanMutation.isPending || runtimePlanMutation.isPending
  const approvalRequired = Boolean(createPlan?.requiresApproval)
  const canConfirm = Boolean(createPlan?.ready) && (!approvalRequired || approvalConfirmed)

  const handleNextFromStep0 = async () => {
    try {
      await form.validateFields([
        'name',
        'provider',
        'connectionId',
        'sourceMode',
        'flavorId',
        createSourceMode === 'vm_clone' ? 'templateId' : 'bootImageId',
        'cpu',
        'memoryMiB',
        'diskGiB',
      ])
      onCurrentStepChange(1)
    } catch {
      /* Antd highlights invalid fields inline. */
    }
  }

  const handleGeneratePlan = async () => {
    try {
      await form.validateFields()
      const values = form.getFieldsValue(true) as VirtualMachineFormValues
      onGeneratePlan(values)
    } catch {
      /* Antd highlights invalid fields inline. */
    }
  }

  const footer = (
    <div className="soha-compute-form-footer">
      {currentStep === 0 ? (
        <>
          <Button disabled={planning || submitting} onClick={onClose}>
            {localeText(localeCode, '取消', 'Cancel')}
          </Button>
          <Button type="primary" onClick={() => void handleNextFromStep0()}>
            {localeText(localeCode, '下一步', 'Next')}
          </Button>
        </>
      ) : null}
      {currentStep === 1 ? (
        <>
          <Button disabled={planning} onClick={() => onCurrentStepChange(0)}>
            {localeText(localeCode, '上一步', 'Back')}
          </Button>
          <Button type="primary" loading={planning} onClick={() => void handleGeneratePlan()}>
            {registerRuntimeHost
              ? localeText(localeCode, '生成创建与接入计划', 'Generate plan')
              : localeText(localeCode, '生成计划并预览', 'Preview plan')}
          </Button>
        </>
      ) : null}
      {currentStep === 2 ? (
        <>
          <Button
            disabled={submitting || planning}
            onClick={() => {
              onCurrentStepChange(1)
            }}
          >
            {localeText(localeCode, '上一步修改', 'Back to edit')}
          </Button>
          <Button
            type="primary"
            loading={submitting}
            disabled={!canConfirm || planning}
            onClick={onConfirmCreate}
          >
            {planKind === 'runtime'
              ? localeText(localeCode, '确认创建并接入', 'Create and connect')
              : localeText(localeCode, '确认并创建', 'Confirm & create')}
          </Button>
        </>
      ) : null}
    </div>
  )

  return (
    <ComputeFormInspector
      open={open}
      width={560}
      dataTestId="virtualization-vm-create-inspector"
      dirty={dirty}
      submitting={submitting || planning}
      title={localeText(
        localeCode,
        cloneSource ? '克隆虚拟机' : '创建虚拟机',
        cloneSource ? 'Clone virtual machine' : 'Create virtual machine',
      )}
      footer={footer}
      onClose={() => {
        if (!submitting && !planning) {
          setDirty(false)
          onClose()
        }
      }}
    >
      <div className="soha-vm-form-context">
        <AnimatedIcon name="copy" />
        <div>
          <strong>
            {cloneSource
              ? localeText(localeCode, '克隆来源', 'Clone source')
              : localeText(localeCode, '创建计算实例', 'Create a compute instance')}
          </strong>
          <p>
            {cloneSource
              ? cloneSource.name
              : localeText(
                  localeCode,
                  '配置资源与初始化方式，在第 3 步内嵌核对创建计划。',
                  'Configure resources and initialization, then review the plan inline in step 3.',
                )}
          </p>
        </div>
      </div>

      <Steps
        size="small"
        current={currentStep}
        style={{ marginBottom: 16 }}
        items={[
          { title: localeText(localeCode, '平台与规格', 'Platform & spec') },
          { title: localeText(localeCode, '网络与初始化', 'Network & init') },
          { title: localeText(localeCode, '确认变更计划', 'Review plan') },
        ]}
      />

      <ReadFeedback
        query={clustersQuery}
        label={localeText(localeCode, '连接选项', 'Connections')}
      />
      <ReadFeedback query={imagesQuery} label={localeText(localeCode, '镜像选项', 'Images')} />
      <ReadFeedback query={flavorsQuery} label={localeText(localeCode, '规格选项', 'Flavors')} />
      <ComputeMutationFeedback
        operations={[
          {
            readOnly: true,
            label: localeText(localeCode, '创建预检', 'Create preflight'),
            mutation: createPlanMutation,
          },
          {
            readOnly: true,
            label: localeText(localeCode, '主机创建预检', 'Host preflight'),
            mutation: runtimePlanMutation,
          },
        ]}
      />

      <Form<VirtualMachineFormValues>
        form={form}
        layout="vertical"
        preserve
        initialValues={initialValues}
        onValuesChange={() => {
          setDirty(true)
          if (createPlan) onInvalidatePlan()
        }}
      >
        <div hidden={currentStep !== 0}>
          <ComputeFormSection title={localeText(localeCode, '平台与来源', 'Platform & source')}>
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
                  options={providerOptions}
                  onChange={(provider) =>
                    form.setFieldsValue({
                      connectionId: undefined,
                      sourceMode: provider === 'pve' ? 'template_clone' : 'datasource_clone',
                      flavorId: undefined,
                      bootImageId: undefined,
                      templateId: undefined,
                    })
                  }
                />
              </Form.Item>
              <Form.Item
                name="connectionId"
                label={localeText(localeCode, '连接', 'Connection')}
                rules={[{ required: true }]}
              >
                <Select
                  showSearch={{ optionFilterProp: 'label' }}
                  options={clusters
                    .filter((item) => !createProvider || item.provider === createProvider)
                    .map((item) => ({ value: item.id, label: item.name }))}
                />
              </Form.Item>
            </div>
            <Form.Item
              name="sourceMode"
              label={localeText(localeCode, '创建模式', 'Creation mode')}
              rules={[{ required: true }]}
            >
              <Select
                onChange={() =>
                  form.setFieldsValue({ bootImageId: undefined, templateId: undefined })
                }
                options={
                  createProvider === 'pve'
                    ? [
                        {
                          value: 'cloud_image',
                          label: localeText(localeCode, 'Cloud image 创建', 'Cloud image'),
                        },
                        {
                          value: 'template_clone',
                          label: localeText(localeCode, '模板克隆', 'Template clone'),
                        },
                        {
                          value: 'vm_clone',
                          label: localeText(localeCode, '虚拟机完整克隆', 'Full VM clone'),
                        },
                        {
                          value: 'iso_install',
                          label: localeText(localeCode, 'ISO 安装', 'ISO install'),
                        },
                      ]
                    : [
                        {
                          value: 'datasource_clone',
                          label: localeText(localeCode, 'DataSource 克隆', 'DataSource clone'),
                        },
                        {
                          value: 'pvc_clone',
                          label: localeText(localeCode, 'PVC 克隆', 'PVC clone'),
                        },
                      ]
                }
              />
            </Form.Item>
            <Form.Item
              name={createSourceMode === 'vm_clone' ? 'templateId' : 'bootImageId'}
              label={
                createProvider === 'pve'
                  ? createSourceMode === 'iso_install'
                    ? localeText(localeCode, '安装 ISO', 'Install ISO')
                    : createSourceMode === 'vm_clone'
                      ? localeText(localeCode, '源虚拟机', 'Source VM')
                      : createSourceMode === 'cloud_image'
                        ? localeText(localeCode, 'Cloud image', 'Cloud image')
                        : localeText(localeCode, '模板', 'Template')
                  : localeText(localeCode, '启动镜像', 'Boot image')
              }
              rules={[{ required: true }]}
            >
              <Select
                showSearch={{ optionFilterProp: 'label' }}
                loading={createSourceMode === 'vm_clone' && pveCloneSourcesLoading}
                onChange={(sourceRef) => {
                  if (createSourceMode !== 'vm_clone') return
                  const source = pveCloneSources.find((item) => pveVMSourceRef(item) === sourceRef)
                  form.setFieldsValue({
                    node: source?.node,
                    pveBridge:
                      source?.network ||
                      (typeof selectedCluster?.config?.defaultBridge === 'string'
                        ? selectedCluster.config.defaultBridge
                        : undefined),
                  })
                }}
                options={
                  createSourceMode === 'vm_clone'
                    ? pveCloneSources.map((item) => ({
                        value: pveVMSourceRef(item),
                        label: localeText(
                          localeCode,
                          `${item.name || pveVMSourceRef(item)} / 虚拟机（完整克隆）`,
                          `${item.name || pveVMSourceRef(item)} / VM (full clone)`,
                        ),
                      }))
                    : images
                        .filter(
                          (item) =>
                            !createProvider || item.provider === createProvider || !item.provider,
                        )
                        .filter(
                          (item) =>
                            createProvider !== 'pve' ||
                            (createSourceMode === 'iso_install'
                              ? item.assetKind === 'iso' || item.sourceKind === 'iso'
                              : createSourceMode === 'cloud_image'
                                ? item.sourceKind === 'cloud_image'
                                : item.assetKind === 'template' || item.sourceKind === 'template'),
                        )
                        .map((item) => ({
                          value: item.id,
                          label: item.connectionName
                            ? `${item.name} (${item.connectionName})`
                            : item.name,
                        }))
                }
              />
            </Form.Item>
          </ComputeFormSection>

          <ComputeFormSection
            title={localeText(localeCode, '计算规格', 'Compute specification')}
            description={localeText(
              localeCode,
              '可保留规格模板值，也可在此覆盖 CPU、内存和系统盘。',
              'Keep flavor values or override CPU, memory, and system disk here.',
            )}
          >
            <Form.Item name="flavorId" label={localeText(localeCode, '规格', 'Flavor')}>
              <Select
                allowClear
                placeholder={localeText(
                  localeCode,
                  '可选；未选择时使用下方计算规格',
                  'Optional; use the resource fields below when empty',
                )}
                showSearch={{ optionFilterProp: 'label' }}
                options={compatibleFlavors
                  .filter((item) => item.enabled !== false)
                  .map((item) => ({
                    value: item.id,
                    label: `${item.name} (${item.cpu}C / ${item.memoryMiB}MiB / ${item.diskGiB}GiB)`,
                  }))}
              />
            </Form.Item>
            {selectedFlavor ? (
              <ContextFeedback
                className="soha-mb-md"
                type="info"
                showIcon
                title={`已选择 ${selectedFlavor.name}: ${selectedFlavor.cpu}C / ${selectedFlavor.memoryMiB}MiB / ${selectedFlavor.diskGiB}GiB`}
              />
            ) : null}
            <div className="soha-vrt-form-grid soha-vrt-form-grid--3">
              <Form.Item name="cpu" label={localeText(localeCode, 'CPU 核数', 'CPU cores')}>
                <InputNumber min={1} precision={0} className="soha-vrt-fill" />
              </Form.Item>
              <Form.Item name="memoryMiB" label={localeText(localeCode, '内存 MiB', 'Memory MiB')}>
                <InputNumber min={128} step={128} precision={0} className="soha-vrt-fill" />
              </Form.Item>
              <Form.Item
                name="diskGiB"
                label={localeText(localeCode, '系统盘 GiB', 'System disk GiB')}
              >
                <InputNumber min={1} precision={0} className="soha-vrt-fill" />
              </Form.Item>
            </div>
          </ComputeFormSection>
        </div>

        <div hidden={currentStep !== 1}>
          <ComputeFormSection title={localeText(localeCode, '存储网络', 'Storage and network')}>
            <div className="soha-form-grid-2">
              <Form.Item name="namespace" label={localeText(localeCode, '命名空间', 'Namespace')}>
                <Input />
              </Form.Item>
              <Form.Item name="node" label={localeText(localeCode, '节点', 'Node')}>
                {createProvider === 'pve' ? (
                  <AutoComplete
                    allowClear
                    options={pveNodeOptions}
                    placeholder={localeText(
                      localeCode,
                      '选择或输入 PVE 节点',
                      'Select or enter a PVE node',
                    )}
                  />
                ) : (
                  <Input
                    disabled
                    placeholder={localeText(localeCode, '当前由集群调度', 'Scheduled by cluster')}
                  />
                )}
              </Form.Item>
            </div>
            {createProvider === 'pve' ? (
              <div className="soha-form-grid-2">
                <Form.Item
                  name="pveStorage"
                  label={localeText(localeCode, 'PVE 存储', 'PVE storage')}
                >
                  {pveStorageOptions.length > 0 ? (
                    <Select allowClear options={pveStorageOptions} />
                  ) : (
                    <Input placeholder="local-lvm" />
                  )}
                </Form.Item>
                <Form.Item
                  name="pveBridge"
                  label={localeText(localeCode, 'PVE 网桥', 'PVE bridge')}
                >
                  {pveBridgeOptions.length > 0 ? (
                    <Select
                      allowClear
                      options={pveBridgeOptions}
                      placeholder={localeText(
                        localeCode,
                        '选择已同步网桥',
                        'Select a synchronized bridge',
                      )}
                    />
                  ) : (
                    <Input placeholder="vmbr0" />
                  )}
                </Form.Item>
                {createSourceMode === 'iso_install' ? (
                  <>
                    <Form.Item
                      name="pveIso"
                      label={localeText(localeCode, '安装 ISO', 'Install ISO')}
                    >
                      <Input placeholder="local:iso/ubuntu.iso" />
                    </Form.Item>
                    <Form.Item
                      name="pveOsType"
                      label={localeText(localeCode, '客体系统类型', 'Guest OS type')}
                      initialValue="l26"
                    >
                      <Select
                        options={[
                          {
                            value: 'l26',
                            label: localeText(localeCode, 'Linux 2.6+ 内核', 'Linux 2.6+ kernel'),
                          },
                          {
                            value: 'l24',
                            label: localeText(localeCode, 'Linux 2.4 内核', 'Linux 2.4 kernel'),
                          },
                          { value: 'win11', label: 'Windows 11 / Server 2022' },
                          { value: 'win10', label: 'Windows 10 / Server 2016-2019' },
                          { value: 'other', label: localeText(localeCode, '其他系统', 'Other') },
                        ]}
                      />
                    </Form.Item>
                  </>
                ) : null}
              </div>
            ) : (
              <div className="soha-form-grid-2">
                <Form.Item name="kubevirtStorageClass" label="StorageClass">
                  <Input placeholder="fast-ssd" />
                </Form.Item>
                {createSourceMode === 'pvc_clone' ? (
                  <Form.Item
                    name="kubevirtDataVolumeName"
                    label={localeText(localeCode, 'PVC 名称', 'PVC name')}
                  >
                    <Input placeholder="existing-root-pvc" />
                  </Form.Item>
                ) : (
                  <Form.Item
                    name="kubevirtDataVolumeName"
                    label={localeText(localeCode, 'DataVolume 名称', 'DataVolume name')}
                  >
                    <Input placeholder="demo-rootdisk" />
                  </Form.Item>
                )}
                <Form.Item
                  name="kubevirtNetworkType"
                  label={localeText(localeCode, 'KubeVirt 网络类型', 'KubeVirt network type')}
                >
                  <Select
                    options={[
                      {
                        value: 'pod',
                        label: localeText(localeCode, 'Pod 默认网络', 'Default Pod network'),
                      },
                      { value: 'multus', label: 'Multus' },
                    ]}
                  />
                </Form.Item>
                <Form.Item
                  name="network"
                  label={
                    kubevirtNetworkType === 'multus'
                      ? 'NetworkAttachmentDefinition'
                      : localeText(localeCode, '网络', 'Network')
                  }
                >
                  <Input
                    placeholder={kubevirtNetworkType === 'multus' ? 'namespace/nad-name' : 'pod'}
                  />
                </Form.Item>
                {kubevirtNetworkType === 'multus' ? (
                  <Form.Item
                    name="kubevirtNetworkAttachmentDefinition"
                    label={localeText(localeCode, 'NAD 引用', 'NAD reference')}
                  >
                    <Input placeholder="apps/docker-build-net" />
                  </Form.Item>
                ) : null}
                <Form.Item name="kubevirtInterfaceModel" label="Interface Model">
                  <Input placeholder="virtio" />
                </Form.Item>
                <Form.Item name="kubevirtInterfaceBinding" label="Interface Binding">
                  <Select
                    allowClear
                    options={[
                      { value: 'bridge', label: 'bridge' },
                      { value: 'masquerade', label: 'masquerade' },
                      { value: 'sriov', label: 'sriov' },
                    ]}
                  />
                </Form.Item>
                <Form.Item name="kubevirtInterfaceName" label="Interface Name">
                  <Input placeholder="net1" />
                </Form.Item>
              </div>
            )}
          </ComputeFormSection>

          <ComputeFormSection
            collapsible
            defaultCollapsed
            title={localeText(localeCode, '附加磁盘与网卡', 'Additional disks & interfaces')}
          >
            <Form.List name="disks">
              {(fields, { add, remove }) => (
                <Space orientation="vertical" className="soha-vrt-fill">
                  {fields.map(({ key, name }) => (
                    <div key={key} className="soha-vrt-form-grid soha-vrt-form-grid--disk-row">
                      <div className="soha-vrt-form-row-hint">
                        {localeText(localeCode, '自动分配标识', 'Auto ID')}
                      </div>
                      <Form.Item
                        name={[name, 'storage']}
                        rules={[
                          {
                            required: true,
                            message: localeText(localeCode, '请选择存储', 'Select storage'),
                          },
                        ]}
                      >
                        <Select
                          showSearch
                          placeholder={localeText(localeCode, '选择存储', 'Select storage')}
                          options={pveStorageOptions}
                        />
                      </Form.Item>
                      <Form.Item name={[name, 'sizeGiB']} rules={[{ required: true }]}>
                        <Space.Compact block>
                          <InputNumber min={1} style={{ width: '100%' }} />
                          <Space.Addon>GiB</Space.Addon>
                        </Space.Compact>
                      </Form.Item>
                      <ManagementIconButton
                        aria-label={localeText(localeCode, '移除附加磁盘', 'Remove disk')}
                        tooltip={localeText(localeCode, '移除', 'Remove')}
                        icon={<AnimatedIcon name="trash-2" />}
                        onClick={() => remove(name)}
                      />
                    </div>
                  ))}
                  <Button
                    icon={<AnimatedIcon name="plus" />}
                    onClick={() => add({ add: true })}
                    disabled={!selectedCluster?.capabilities?.includes(VM_CAPABILITIES.diskAdd)}
                  >
                    {localeText(localeCode, '新增附加磁盘', 'Add disk')}
                  </Button>
                </Space>
              )}
            </Form.List>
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
                          placeholder={localeText(localeCode, '选择网络', 'Select network')}
                          options={pveBridgeOptions}
                        />
                      </Form.Item>
                      <Form.Item name={[name, 'model']}>
                        <Input placeholder="virtio" />
                      </Form.Item>
                      <ManagementIconButton
                        aria-label={localeText(localeCode, '移除附加网卡', 'Remove interface')}
                        tooltip={localeText(localeCode, '移除', 'Remove')}
                        icon={<AnimatedIcon name="trash-2" />}
                        onClick={() => remove(name)}
                      />
                    </div>
                  ))}
                  <Button
                    icon={<AnimatedIcon name="plus" />}
                    onClick={() => add({ add: true, model: 'virtio' })}
                    disabled={!selectedCluster?.capabilities?.includes(VM_CAPABILITIES.networkAdd)}
                  >
                    {localeText(localeCode, '新增网卡', 'Add network interface')}
                  </Button>
                </Space>
              )}
            </Form.List>
          </ComputeFormSection>

          <ComputeFormSection title="Cloud-Init">
            <Form.Item
              name="registerRuntimeHost"
              label={localeText(localeCode, '同时接入为运行时主机', 'Connect as a runtime host')}
              tooltip={
                canCreateRuntimeHosts
                  ? localeText(
                      localeCode,
                      '创建 VM 后安装 Soha Agent，并登记到运行时主机。',
                      'Install Soha Agent after VM creation and register it as a runtime host.',
                    )
                  : localeText(
                      localeCode,
                      '需要启用容器运行时模块并具备运行时主机创建权限。',
                      'Requires the container runtime module and runtime host create permission.',
                    )
              }
              valuePropName="checked"
            >
              <Switch
                disabled={!canCreateRuntimeHosts}
                onChange={(checked) => {
                  if (checked) form.setFieldsValue({ startAfterCreate: true })
                }}
              />
            </Form.Item>
            {registerRuntimeHost ? (
              <>
                {guestCredentialFields}
                <Form.Item
                  name="runtimeControlPlaneBaseURL"
                  label={localeText(localeCode, 'Soha 控制面地址', 'Soha control plane URL')}
                  rules={[
                    {
                      required: true,
                      message: localeText(
                        localeCode,
                        '请输入虚拟机可访问的 Soha 控制面地址',
                        'Enter a control plane URL reachable by the VM',
                      ),
                    },
                  ]}
                >
                  <Input placeholder="http://soha.internal:8080" />
                </Form.Item>
                <div className="soha-vrt-form-grid soha-vrt-form-grid--3">
                  <Form.Item
                    name="runtimeEnvironment"
                    label={localeText(localeCode, '运行环境', 'Environment')}
                  >
                    <Input placeholder="dev / test" />
                  </Form.Item>
                  <Form.Item
                    name="runtimeAvailablePortStart"
                    label={localeText(localeCode, '端口池起始', 'Port pool start')}
                  >
                    <InputNumber min={1} max={65535} className="soha-vrt-fill" />
                  </Form.Item>
                  <Form.Item
                    name="runtimeAvailablePortEnd"
                    label={localeText(localeCode, '端口池结束', 'Port pool end')}
                  >
                    <InputNumber min={1} max={65535} className="soha-vrt-fill" />
                  </Form.Item>
                </div>
                <Collapse
                  ghost
                  size="small"
                  items={[
                    {
                      key: 'runtime-advanced',
                      label: localeText(localeCode, '运行时高级设置', 'Advanced runtime settings'),
                      children: (
                        <>
                          {createProvider === 'pve' ? (
                            <Form.Item name="runtimeSnippetStorage" label="PVE Snippet Storage">
                              {pveSnippetStorageOptions.length > 0 ? (
                                <Select allowClear options={pveSnippetStorageOptions} />
                              ) : (
                                <Input placeholder="local" />
                              )}
                            </Form.Item>
                          ) : null}
                          <Form.Item
                            name="runtimeEndpoint"
                            label={localeText(
                              localeCode,
                              'Agent 对外地址',
                              'Agent public endpoint',
                            )}
                          >
                            <Input placeholder="http://__SOHA_VM_IP__:18080" />
                          </Form.Item>
                          <Form.Item
                            name="runtimeAgentInstallScript"
                            label={localeText(localeCode, 'Agent 安装脚本', 'Agent install script')}
                          >
                            <Input.TextArea rows={3} spellCheck={false} />
                          </Form.Item>
                          <div className="soha-form-grid-2">
                            <Form.Item
                              name="runtimeOwner"
                              label={localeText(localeCode, '负责人', 'Owner')}
                            >
                              <Input />
                            </Form.Item>
                            <Form.Item
                              name="runtimeTeam"
                              label={localeText(localeCode, '团队', 'Team')}
                            >
                              <Input />
                            </Form.Item>
                          </div>
                          <Form.Item
                            name="runtimeTTLSeconds"
                            label={localeText(localeCode, '有效期秒数', 'TTL seconds')}
                          >
                            <InputNumber min={0} className="soha-vrt-fill" />
                          </Form.Item>
                        </>
                      ),
                    },
                  ]}
                />
              </>
            ) : (
              <>
                <Form.Item
                  name="enableCloudInit"
                  label={localeText(localeCode, '启用 Cloud-Init', 'Enable Cloud-Init')}
                  valuePropName="checked"
                >
                  <Switch />
                </Form.Item>
                {enableCloudInit ? (
                  <>
                    {guestCredentialFields}
                    {!managedGuestAccess ? (
                      <>
                        {createProvider === 'pve' ? (
                          <div className="soha-form-grid-2">
                            <Form.Item
                              name="pveCloudInitUser"
                              label={localeText(localeCode, 'Cloud-Init 用户名', 'Cloud-Init user')}
                            >
                              <Input placeholder="ubuntu" />
                            </Form.Item>
                            <Form.Item name="pveSnippetStorage" label="Snippet Storage">
                              {pveSnippetStorageOptions.length > 0 ? (
                                <Select allowClear options={pveSnippetStorageOptions} />
                              ) : (
                                <Input placeholder="local" />
                              )}
                            </Form.Item>
                            <Form.Item name="pveCloudInitSSHKeys" label="SSH Keys">
                              <Input.TextArea rows={3} placeholder="ssh-rsa AAAA..." />
                            </Form.Item>
                            <Form.Item
                              name="pveCICustom"
                              label={localeText(localeCode, 'cicustom 引用', 'cicustom reference')}
                            >
                              <Input placeholder="user=local:snippets/bootstrap.yaml" />
                            </Form.Item>
                          </div>
                        ) : null}
                        <Form.Item
                          name="cloudInit"
                          label={
                            createProvider === 'pve'
                              ? 'Raw Cloud-Init user-data'
                              : 'Cloud-Init userData'
                          }
                        >
                          <Input.TextArea rows={5} placeholder="#cloud-config" />
                        </Form.Item>
                      </>
                    ) : null}
                  </>
                ) : (
                  <ContextFeedback
                    type="info"
                    showIcon
                    title={localeText(
                      localeCode,
                      '本次创建不使用 Cloud-Init',
                      'Cloud-Init is disabled for this creation',
                    )}
                  />
                )}
              </>
            )}
          </ComputeFormSection>
        </div>

        <div hidden={currentStep !== 2}>
          <Form.Item
            name="startAfterCreate"
            label={localeText(localeCode, '创建后启动', 'Start after creation')}
            valuePropName="checked"
          >
            <Switch disabled={registerRuntimeHost} />
          </Form.Item>
          {createPlan ? (
            <OperationalPlanContent
              compact
              plan={createPlan}
              approvalConfirmed={approvalConfirmed}
              onApprovalChange={setApprovalConfirmed}
              feedback={
                <Button size="small" loading={planning} onClick={() => void handleGeneratePlan()}>
                  {localeText(localeCode, '重新生成计划', 'Regenerate plan')}
                </Button>
              }
            />
          ) : (
            <ContextFeedback
              type="info"
              showIcon
              title={localeText(
                localeCode,
                '请先生成变更计划以核对目标与风险。',
                'Generate a change plan first to review target and risks.',
              )}
              action={
                <Button
                  size="small"
                  type="primary"
                  loading={planning}
                  onClick={() => void handleGeneratePlan()}
                >
                  {localeText(localeCode, '生成计划', 'Generate plan')}
                </Button>
              }
            />
          )}
        </div>
      </Form>
    </ComputeFormInspector>
  )
}
