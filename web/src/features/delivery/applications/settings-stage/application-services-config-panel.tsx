import { App, Button, Space, Tabs, Typography } from 'antd'
import type { UseMutationResult, UseQueryResult } from '@tanstack/react-query'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementIconButton, ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { writeOutcomeUnknown } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import {
  summarizeBuildSource,
  type useApplicationCenterState,
} from '../../application-center-model'
import { DeliveryTable } from '../../delivery-table'
import { TemplateUpdateEntry } from '../../template-updates/entry'
import type {
  ApplicationServiceComponent,
  BuildSource,
  DeliveryApplication,
  DeliveryApplicationBindingSummary,
  DeliveryRepository,
} from '../../types'
import { serviceKindLabel } from '../service-workspace-model'
import { repositoryProviderLabel } from './settings-helpers'

const { Text } = Typography

export function ApplicationServicesConfigPanel({
  application,
  serviceSettingsTab,
  onChangeServiceSettingsTab,
  serviceSettings,
  serviceSettingsQuery,
  repositories,
  repositoriesQuery,
  bindings,
  canCreateService,
  canUpdateService,
  canManageRepositories,
  canUpdateApplication,
  updateAppMutation,
  deleteRepositoryMutation,
  modal,
  buildTemplateUpdateTargetId,
  onChangeBuildTemplateUpdateTargetId,
  onOpenServiceModal,
  onFocusService,
  onOpenRepositoryModal,
  onOpenBuildSourceModal,
}: {
  application: DeliveryApplication
  serviceSettingsTab: string
  onChangeServiceSettingsTab: (tab: string) => void
  serviceSettings: ApplicationServiceComponent[]
  serviceSettingsQuery: UseQueryResult<ApplicationServiceComponent[]>
  repositories: DeliveryRepository[]
  repositoriesQuery: UseQueryResult<DeliveryRepository[]>
  bindings: DeliveryApplicationBindingSummary[]
  canCreateService: boolean
  canUpdateService: boolean
  canManageRepositories: boolean
  canUpdateApplication: boolean
  updateAppMutation: ReturnType<typeof useApplicationCenterState>['updateAppMutation']
  deleteRepositoryMutation: UseMutationResult<void, Error, string>
  modal: ReturnType<typeof App.useApp>['modal']
  buildTemplateUpdateTargetId: string
  onChangeBuildTemplateUpdateTargetId: (id: string) => void
  onOpenServiceModal: (service?: ApplicationServiceComponent) => void
  onFocusService: (serviceId: string) => void
  onOpenRepositoryModal: (repositoryId?: string, bindingTarget?: number | null) => void
  onOpenBuildSourceModal: (source?: BuildSource) => void
}) {
  return (
    <Tabs
      className="soha-application-service-settings-tabs"
      activeKey={serviceSettingsTab}
      onChange={onChangeServiceSettingsTab}
      items={[
        {
          key: 'services',
          label: '服务组件',
          children: (
            <section className="soha-application-settings-summary soha-application-service-config-section">
              <div className="soha-service-settings-toolbar">
                {canCreateService ? (
                  <Button
                    type="primary"
                    icon={<AnimatedIcon name="plus" />}
                    onClick={() => onOpenServiceModal()}
                  >
                    新建服务
                  </Button>
                ) : null}
              </div>
              <ReadFeedback query={serviceSettingsQuery} label="服务档案" />
              {serviceSettings.length > 0 ? (
                <ul className="soha-service-settings-list" aria-label="服务配置列表">
                  {serviceSettings.map((service) => {
                    const repository = repositories.find(
                      (item) => item.id === service.repositoryId,
                    )
                    const buildSource = application.buildSources?.find(
                      (item) => item.id === service.buildSourceId,
                    )
                    const targets = bindings
                      .flatMap((binding) => binding.targets ?? [])
                      .filter((target) => target.metadata?.serviceId === service.id)
                    const helm = targets.find((target) => target.helm)
                    const source = targets.find(
                      (target) => target.metadata?.importSource === 'kubernetes',
                    )
                    const summary = helm
                      ? `Helm · ${helm.helm?.source.chart || helm.workloadName}`
                      : source
                        ? `${source.workloadKind} / ${source.workloadName} · ${source.namespace || '集群范围'}`
                        : [
                            repository?.name || service.repositoryPath,
                            buildSource?.name,
                            service.containers?.[0]?.imageRepository,
                          ]
                            .filter(Boolean)
                            .join(' · ') || '尚未配置来源'
                    return (
                      <li key={service.id}>
                        <div className="soha-service-settings-list__identity">
                          <div>
                            <Text strong>{service.name}</Text>
                            <MetadataTag label={serviceKindLabel(service.serviceKind)} />
                            <StatusTag value={service.enabled ? 'enabled' : 'disabled'} />
                          </div>
                          <Text type="secondary" title={summary}>
                            {summary}
                          </Text>
                        </div>
                        <Space size={2}>
                          {canUpdateService ? (
                            <ManagementIconButton
                              aria-label={`编辑服务 ${service.name}`}
                              icon={<AnimatedIcon name="pencil" />}
                              size="small"
                              tooltip="编辑服务"
                              onClick={() => onOpenServiceModal(service)}
                            />
                          ) : null}
                          <ManagementIconButton
                            aria-label={`查看服务 ${service.name}`}
                            icon={<AnimatedIcon name="arrow-right" />}
                            size="small"
                            tooltip="查看服务"
                            onClick={() => onFocusService(service.id)}
                          />
                        </Space>
                      </li>
                    )
                  })}
                </ul>
              ) : serviceSettingsQuery.isSuccess ? (
                <ManagementState
                  bordered={false}
                  compact
                  kind="not-configured"
                  description="尚未配置服务。"
                />
              ) : null}
            </section>
          ),
        },
        {
          key: 'repositories',
          label: '代码仓库',
          children: (
            <DeliveryTable
              title="共享代码仓库"
              actions={
                canManageRepositories ? (
                  <Button
                    type="primary"
                    icon={<AnimatedIcon name="plus" />}
                    onClick={() => onOpenRepositoryModal()}
                  >
                    添加仓库
                  </Button>
                ) : null
              }
              rowKey="id"
              pagination={false}
              dataSource={repositories}
              loading={repositoriesQuery.isLoading}
              columns={[
                {
                  title: '名称',
                  dataIndex: 'name',
                  render: (name: string, record: DeliveryRepository) =>
                    canManageRepositories ? (
                      <Button
                        type="link"
                        style={{ padding: 0, height: 'auto', fontWeight: 600 }}
                        onClick={() => onOpenRepositoryModal(record.id)}
                      >
                        {name}
                      </Button>
                    ) : (
                      <strong>{name}</strong>
                    ),
                },
                {
                  title: '提供方',
                  dataIndex: 'provider',
                  render: (value: string) => <MetadataTag label={repositoryProviderLabel(value)} />,
                },
                { title: '路径', dataIndex: 'path' },
                { title: '默认分支', dataIndex: 'defaultBranch' },
                { title: '协议', dataIndex: 'protocol' },
                ...(canManageRepositories
                  ? [
                      {
                        ...tableColumnPresets.action,
                        title: '操作',
                        key: 'actions',
                        dataIndex: 'id',
                        render: (id: string, record: DeliveryRepository) => (
                          <TableRowActionMenu
                            targetLabel={record.name}
                            items={[
                              {
                                key: 'edit',
                                label: '编辑代码仓库',
                                icon: <AnimatedIcon name="pencil" />,
                                onClick: () => onOpenRepositoryModal(id),
                              },
                              { type: 'divider' },
                              {
                                key: 'delete',
                                label: '删除代码仓库',
                                icon: <AnimatedIcon name="trash-2" />,
                                danger: true,
                                onClick: () => {
                                  modal.confirm({
                                    title: '确认删除该代码仓库？',
                                    content: `代码仓库：${record.name}`,
                                    okText: '确认删除',
                                    okButtonProps: { danger: true },
                                    onOk: () => deleteRepositoryMutation.mutate(id),
                                  })
                                },
                              },
                            ]}
                          />
                        ),
                      },
                    ]
                  : []),
              ]}
            />
          ),
        },
        {
          key: 'builds',
          label: '构建定义',
          children: (
            <>
              <DeliveryTable
                title="共享构建定义"
                actions={
                  canUpdateApplication ? (
                    <Button
                      type="primary"
                      icon={<AnimatedIcon name="plus" />}
                      onClick={() => onOpenBuildSourceModal()}
                    >
                      添加构建
                    </Button>
                  ) : null
                }
                rowKey="id"
                pagination={false}
                dataSource={application.buildSources ?? []}
                columns={[
                  {
                    title: '名称',
                    dataIndex: 'name',
                    render: (name: string, record: BuildSource) =>
                      canUpdateApplication ? (
                        <Button
                          type="link"
                          style={{ padding: 0, height: 'auto', fontWeight: 600 }}
                          onClick={() => onOpenBuildSourceModal(record)}
                        >
                          {name}
                        </Button>
                      ) : (
                        <strong>{name}</strong>
                      ),
                  },
                  {
                    title: '类型',
                    dataIndex: 'type',
                    render: (_: unknown, record: BuildSource) => {
                      const extProvider =
                        record.type === 'external_pipeline'
                          ? record.config?.externalPipeline?.provider
                          : undefined
                      const extLabel =
                        extProvider === 'github_actions'
                          ? 'GitHub Actions'
                          : extProvider === 'webhook'
                            ? 'Webhook'
                            : extProvider === 'gitlab'
                              ? 'GitLab CI'
                              : undefined
                      return <MetadataTag label={extLabel ?? summarizeBuildSource(record)} />
                    },
                  },
                  {
                    title: '镜像',
                    dataIndex: 'buildImage',
                    render: (value: string) => value || '-',
                  },
                  {
                    title: '默认 Tag',
                    dataIndex: 'defaultTag',
                    render: (value: string) => value || '-',
                  },
                  {
                    title: '默认',
                    dataIndex: 'isDefault',
                    render: (value: boolean) => (
                      <StatusTag value={value ? 'enabled' : 'disabled'} />
                    ),
                  },
                  {
                    title: '启用',
                    dataIndex: 'enabled',
                    render: (value: boolean) => (
                      <StatusTag value={value ? 'enabled' : 'disabled'} />
                    ),
                  },
                  ...(canUpdateApplication
                    ? [
                        {
                          ...tableColumnPresets.action,
                          title: '操作',
                          key: 'actions',
                          dataIndex: 'id',
                          render: (id: string, record: BuildSource) => {
                            const buildLocked =
                              updateAppMutation.isPending ||
                              writeOutcomeUnknown(updateAppMutation.error)
                            const templateId =
                              record.type === 'platform_build_template' &&
                              typeof record.config?.buildTemplateId === 'string'
                                ? record.config.buildTemplateId
                                : ''
                            return (
                              <TableRowActionMenu
                                targetLabel={record.name}
                                items={[
                                  templateId
                                    ? {
                                        key: 'adopt-template',
                                        label: '采用构建模板版本',
                                        icon: <AnimatedIcon name="diff" />,
                                        onClick: () =>
                                          onChangeBuildTemplateUpdateTargetId(templateId),
                                      }
                                    : null,
                                  {
                                    key: 'edit',
                                    label: '编辑构建源',
                                    icon: <AnimatedIcon name="pencil" />,
                                    onClick: () => onOpenBuildSourceModal(record),
                                  },
                                  { type: 'divider' },
                                  {
                                    key: 'delete',
                                    label: '删除构建源',
                                    icon: <AnimatedIcon name="trash-2" />,
                                    danger: true,
                                    disabled: buildLocked,
                                    onClick: () => {
                                      modal.confirm({
                                        title: '确认删除该构建源？',
                                        content: `构建源：${record.name}`,
                                        okText: '确认删除',
                                        okButtonProps: { danger: true },
                                        onOk: () => {
                                          if (
                                            updateAppMutation.isPending ||
                                            writeOutcomeUnknown(updateAppMutation.error)
                                          )
                                            return
                                          updateAppMutation.mutate({
                                            id: application.id,
                                            payload: {
                                              ...application,
                                              buildSources: (
                                                application.buildSources ?? []
                                              ).filter((item) => item.id !== id),
                                            },
                                          })
                                        },
                                      })
                                    },
                                  },
                                ]}
                              />
                            )
                          },
                        },
                      ]
                    : []),
                ]}
              />
              <TemplateUpdateEntry
                kind="build"
                templateId={buildTemplateUpdateTargetId}
                applicationId={application.id}
                hideTrigger
                open={Boolean(buildTemplateUpdateTargetId)}
                onOpenChange={(next) => {
                  if (!next) onChangeBuildTemplateUpdateTargetId('')
                }}
                label="采用构建模板版本"
              />
            </>
          ),
        },
      ]}
    />
  )
}
