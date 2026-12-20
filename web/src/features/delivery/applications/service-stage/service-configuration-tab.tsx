import { lazy, Suspense } from 'react'
import { Button, Popconfirm, Space, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import type { UseQueryResult } from '@tanstack/react-query'
import { TemplateUpdateEntry } from '../../template-updates/entry'
import type {
  ApplicationEnvironment,
  ApplicationRuntimeEnvironment,
  ApplicationRuntimeWorkload,
  ApplicationServiceComponent,
  DeliveryRepository,
} from '../../types'
import { ServiceReferenceEntry } from '../service-reference-drawer'
import { serviceKindLabel } from '../service-workspace-model'

const ImportedSourceBrowser = lazy(async () => {
  const module = await import('../imported-source-browser')
  return { default: module.ImportedSourceBrowser }
})

const { Text } = Typography

export function ServiceConfigurationTab({
  applicationId,
  activeEnvironmentId,
  selectionValue,
  focusedService,
  configuredService,
  configuredServiceQuery,
  focusedRepository,
  activeRuntimeBinding,
  selectedWorkloads,
  selectedNativeImports,
  productionIds,
  canUpdateService,
  canDeleteService,
  canUpdateApplicationEnvironment,
  canTriggerRelease,
  onEditService,
  onOpenBindingEdit,
  onSetActiveTab,
  onOpenServiceTab,
  onOpenManifestRelease,
  onDeleteService,
}: {
  applicationId: string
  activeEnvironmentId: string
  selectionValue?: string
  focusedService?: { id: string; key: string; name: string }
  configuredService?: ApplicationServiceComponent
  configuredServiceQuery: UseQueryResult<ApplicationServiceComponent | undefined>
  focusedRepository?: DeliveryRepository
  activeRuntimeBinding?: ApplicationEnvironment | ApplicationRuntimeEnvironment
  selectedWorkloads: ApplicationRuntimeWorkload[]
  selectedNativeImports: boolean
  productionIds: string[]
  canUpdateService: boolean
  canDeleteService: boolean
  canUpdateApplicationEnvironment: boolean
  canTriggerRelease: boolean
  onEditService: (service: ApplicationServiceComponent) => void
  onOpenBindingEdit: (binding: ApplicationEnvironment) => void
  onSetActiveTab: (tab: string, environmentId?: string) => void
  onOpenServiceTab: (tab: string) => void
  onOpenManifestRelease: (targetId?: string, revision?: number) => void
  onDeleteService: (serviceId: string) => void
}) {
  return (
    <section className="soha-service-configuration" aria-label="配置与模板">
      <div className="soha-service-section-heading">
        <h2>服务配置</h2>
        <Space wrap>
          {configuredService && canUpdateService ? (
            <Button onClick={() => onEditService(configuredService)}>编辑服务配置</Button>
          ) : null}
          {focusedService && activeEnvironmentId && canUpdateApplicationEnvironment ? (
            <ServiceReferenceEntry
              key={`${activeEnvironmentId}/${focusedService.id}`}
              applicationId={applicationId}
              bindingId={activeEnvironmentId}
              serviceId={focusedService.id}
              serviceName={focusedService.name}
              canEditReference={canUpdateService}
              onConfigureLocal={onOpenBindingEdit}
              onOpenSource={(bindingId) => onSetActiveTab('services', bindingId)}
            />
          ) : null}
          {configuredService?.deploymentTemplate &&
          !configuredService.deploymentTemplate.detached ? (
            <TemplateUpdateEntry
              kind="deployment"
              templateId={configuredService.deploymentTemplate.templateId}
              applicationId={applicationId}
              serviceId={focusedService?.id}
              environmentId={activeEnvironmentId}
            />
          ) : null}
          <Button onClick={() => onOpenServiceTab('resources')}>资源清单</Button>
        </Space>
      </div>
      {configuredService ? (
        <dl className="soha-service-summary__facts">
          <div>
            <dt>服务 Key</dt>
            <dd>{configuredService.key}</dd>
          </div>
          <div>
            <dt>状态</dt>
            <dd>
              <StatusTag value={configuredService.enabled ? 'enabled' : 'disabled'} />
            </dd>
          </div>
          <div>
            <dt>类型</dt>
            <dd>{serviceKindLabel(configuredService.serviceKind)}</dd>
          </div>
          <div>
            <dt>负责人 / 团队</dt>
            <dd>{configuredService.ownerTeam || '未设置'}</dd>
          </div>
          <div>
            <dt>代码仓库</dt>
            <dd>
              {focusedRepository?.path ||
                configuredService.repositoryPath ||
                focusedRepository?.name ||
                configuredService.repositoryId ||
                '未关联'}
            </dd>
          </div>
          <div>
            <dt>分支</dt>
            <dd>
              {configuredService.defaultBranch ||
                focusedRepository?.defaultBranch ||
                '未配置'}
            </dd>
          </div>
        </dl>
      ) : null}
      <ReadFeedback query={configuredServiceQuery} label="服务配置" />
      <p>
        <Text type="secondary">
          更新模板绑定或变量与实际部署分开；发布继续经过原 Plan、预检和审批。外部来源保持原控制权。
        </Text>
      </p>
      {selectedNativeImports ? (
        <Suspense fallback={<ManagementState compact kind="loading" />}>
          <ImportedSourceBrowser
            key={`${activeEnvironmentId}/${selectionValue}/configuration`}
            workloads={selectedWorkloads}
            binding={activeRuntimeBinding as ApplicationEnvironment | undefined}
            onOpenPlan={canTriggerRelease ? onOpenManifestRelease : undefined}
          />
        </Suspense>
      ) : null}
      <div className="soha-service-configuration__danger">
        {' '}
        {focusedService && canDeleteService ? (
          <Popconfirm
            title={`确认删除服务组件 ${focusedService.name || focusedService.key}？`}
            description={`${productionIds.length ? '此应用包含生产环境。' : ''}这是应用级服务配置，删除范围不限于当前环境。`}
            okText="删除服务组件"
            onConfirm={() => onDeleteService(focusedService.id)}
          >
            <Button danger icon={<AnimatedIcon name="trash-2" />}>
              删除
            </Button>
          </Popconfirm>
        ) : null}
      </div>
    </section>
  )
}
