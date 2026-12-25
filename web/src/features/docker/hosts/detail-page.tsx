import { readableQueryData } from '@/utils/query-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { useState, type ReactNode } from 'react'
import { Button, Card, Descriptions, Space, Tabs, Typography } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useQuery } from '@tanstack/react-query'
import { Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { ManagementRefreshButton, ManagementState } from '@/components/management-list'
import { MetadataTag } from '@/components/status-tag'
import {
  ComputeRelationsPanel,
  ComputeSplitLink,
  fromDockerOperation,
  latestTaskForResource,
  ResourceTaskActions,
} from '@/features/compute'
import { useAIPageContext } from '@/features/copilot'
import { useWorkbenchModuleEnabled } from '@/features/modules'
import { localeText, useI18n } from '@/i18n'
import { SpaceMapLocateButton } from '@/features/space-map'
import { formatDateTime } from '@/utils/time'
import { dockerQueries } from '../queries'
import type { DockerProject } from '../docker-types'
import {
  architectureTag,
  DockerAdminTable,
  DockerTableHeader,
  formatBytes,
  normalizePage,
  statusTag,
  useDockerPermissions,
} from '../shared/ui'
import { RuntimeHostModal } from './create-page'
import { extractHostHardwareFingerprint } from './hardware-fingerprint'
import { AnimatedIcon } from '@/components/animated-icon'

const { Text } = Typography
const VALID_HOST_TABS = new Set(['overview', 'projects', 'relations', 'tasks'])

function resolveHostTab(search: string, allowed: { projects: boolean; tasks: boolean }) {
  const tab = new URLSearchParams(search).get('tab')
  if (tab && VALID_HOST_TABS.has(tab)) {
    if (tab === 'projects' && !allowed.projects) return 'overview'
    if (tab === 'tasks' && !allowed.tasks) return 'overview'
    return tab
  }
  return 'overview'
}

export interface DockerHostDetailPageProps {
  /** Optional extension slot supplied when a separate asset module is enabled. */
  assetContextSlot?: ReactNode
}

export function DockerHostDetailPage({ assetContextSlot }: DockerHostDetailPageProps = {}) {
  const { id = '' } = useParams()
  const [searchParams, setSearchParams] = useSearchParams()
  const navigate = useNavigate()
  const { localeCode } = useI18n()
  const [editing, setEditing] = useState(false)
  const { moduleEnabled: assetModuleEnabled } = useWorkbenchModuleEnabled('asset')
  const {
    dockerModuleEnabled,
    canUpdateHosts,
    canViewOperations,
    canViewProjects,
    canCreateProjects,
    canDeployProjects,
    canCreatePorts,
  } = useDockerPermissions()
  const canStartContainer = canCreateProjects && canDeployProjects && canCreatePorts

  const activeTab = resolveHostTab(searchParams.toString(), {
    projects: canViewProjects,
    tasks: canViewOperations,
  })

  const hostQuery = useQuery(dockerQueries.host(id, dockerModuleEnabled))
  const tasksQuery = useQuery({
    ...dockerQueries.operations({ hostId: id, page: 1, pageSize: 20 }),
    enabled: dockerModuleEnabled && canViewOperations && Boolean(id),
  })
  const projectsQuery = useQuery(
    dockerQueries.projects(
      { hostId: id, page: 1, pageSize: 50 },
      dockerModuleEnabled && canViewProjects && Boolean(id),
    ),
  )

  const host = readableQueryData(hostQuery)
  const fingerprint = extractHostHardwareFingerprint(host)
  const projectPage = normalizePage(readableQueryData(projectsQuery), 1, 50)
  const latestTask = latestTaskForResource(
    canViewOperations
      ? (readableQueryData(tasksQuery)?.items ?? []).map(fromDockerOperation)
      : [],
    'runtime_host',
    id,
  )

  useAIPageContext({
    sourceWorkbench: 'compute',
    sourceTitle: host?.name
      ? localeText(localeCode, `运行时主机 ${host.name}`, `Runtime host ${host.name}`)
      : localeText(localeCode, '运行时主机详情', 'Runtime host details'),
    entityKind: 'docker.host',
    entityName: host?.name ?? id,
    dockerHostId: id,
    pinnedData: {
      status: host?.status,
      environment: host?.environment,
      vmId: host?.vmId,
    },
  })

  if (!id) return <Navigate to="/compute/runtimes/hosts" replace />

  const projectColumns: ColumnsType<DockerProject> = [
    {
      title: localeText(localeCode, '名称', 'Name'),
      dataIndex: 'name',
      render: (value: string, record) => (
        <ComputeSplitLink
          to={`/compute/runtimes/projects/${encodeURIComponent(record.id)}`}
          label={value || record.id}
        />
      ),
    },
    {
      title: localeText(localeCode, '类型', 'Type'),
      dataIndex: 'sourceKind',
      width: 110,
      render: (value?: string) => (
        <MetadataTag
          label={
            value === 'single_container'
              ? localeText(localeCode, '单容器', 'Single container')
              : 'Compose'
          }
          tone="purple"
        />
      ),
    },
    {
      title: localeText(localeCode, '状态', 'Status'),
      dataIndex: 'status',
      width: 100,
      render: (value?: string) => statusTag(value, localeCode),
    },
    {
      title: localeText(localeCode, '环境', 'Environment'),
      dataIndex: 'environment',
      width: 100,
      render: (value?: string) => value || '-',
    },
    {
      title: localeText(localeCode, '部署时间', 'Deployed at'),
      dataIndex: 'lastDeployedAt',
      width: 150,
      render: formatDateTime,
    },
  ]

  return (
    <div className="soha-page soha-docker-page">
      <ReadFeedback
        query={hostQuery}
        label={localeText(localeCode, '运行时主机', 'Runtime host')}
      />
      <DockerTableHeader
        title={host?.name || localeText(localeCode, '运行时主机', 'Runtime host')}
        status={host?.status}
        tone={host?.status === 'online' || host?.status === 'ready' ? 'success' : 'warning'}
        meta={[
          host?.environment || localeText(localeCode, '未设置环境', 'Environment not set'),
          host?.endpoint || host?.ipAddress || id,
        ]}
        actions={
          <Space>
            <SpaceMapLocateButton resourceId={id} resourceKind="docker_host" />
            <ManagementRefreshButton
              tooltip={localeText(localeCode, '刷新', 'Refresh')}
              aria-label={localeText(localeCode, '刷新主机', 'Refresh host')}
              loading={hostQuery.isFetching}
              onClick={() => void hostQuery.refetch()}
            />
            {canUpdateHosts && host ? (
              <Button icon={<AnimatedIcon name="pencil" />} onClick={() => setEditing(true)}>
                {localeText(localeCode, '编辑', 'Edit')}
              </Button>
            ) : null}
          </Space>
        }
      />
      {!host && hostQuery.isError ? null : !host && !hostQuery.isLoading ? (
        <Card size="small" variant="outlined" className="soha-management-panel-card">
          <ManagementState
            compact
            kind="not-found"
            title={localeText(localeCode, '未找到运行时主机', 'Runtime host not found')}
            description={localeText(
              localeCode,
              '目标主机不存在，或当前账号无法访问该资源。',
              'The host does not exist or your account cannot access it.',
            )}
          />
        </Card>
      ) : (
        <Tabs
          size="small"
          activeKey={activeTab}
          onChange={(nextKey) => {
            const next = new URLSearchParams(searchParams)
            if (nextKey === 'overview') next.delete('tab')
            else next.set('tab', nextKey)
            setSearchParams(next, { replace: true })
          }}
          className="soha-resource-tabs soha-workload-detail-tabs"
          items={[
            {
              key: 'overview',
              label: localeText(localeCode, '概览', 'Overview'),
              children: (
                <div className="soha-detail-stack">
                  <Card size="small" className="soha-detail-card" loading={hostQuery.isLoading}>
                    <dl className="soha-docker-spec-tiles">
                      <div>
                        <dt>CPU</dt>
                        <dd>
                          {host?.cpuCoreCount
                            ? localeText(
                                localeCode,
                                `${host.cpuCoreCount} 核`,
                                `${host.cpuCoreCount} cores`,
                              )
                            : '-'}
                        </dd>
                      </div>
                      <div>
                        <dt>{localeText(localeCode, '内存', 'Memory')}</dt>
                        <dd>{formatBytes(host?.memoryBytes)}</dd>
                      </div>
                      <div>
                        <dt>{localeText(localeCode, '磁盘', 'Disk')}</dt>
                        <dd>{formatBytes(host?.diskBytes)}</dd>
                      </div>
                      <div>
                        <dt>{localeText(localeCode, '端口池', 'Port pool')}</dt>
                        <dd>
                          {host?.availablePortStart && host?.availablePortEnd
                            ? `${host.availablePortStart}-${host.availablePortEnd}`
                            : '-'}
                        </dd>
                      </div>
                    </dl>
                  </Card>
                  <div className="soha-docker-overview-grid">
                    <Card
                      size="small"
                      className="soha-detail-card"
                      loading={hostQuery.isLoading}
                      title={localeText(localeCode, '主机与节点归属', 'Host & node ownership')}
                    >
                      <Descriptions size="small" column={1}>
                        <Descriptions.Item label={localeText(localeCode, '载体形态', 'Carrier')}>
                          {host?.vmId ? (
                            <Space size={6} wrap>
                              <MetadataTag
                                label={localeText(localeCode, 'VM 承载', 'VM-backed')}
                                tone="cyan"
                              />
                              <ComputeSplitLink
                                to={`/compute/virtualization/vms/${encodeURIComponent(host.vmId)}`}
                                label={host.vmName || host.vmId}
                              />
                            </Space>
                          ) : (
                            <MetadataTag
                              label={localeText(
                                localeCode,
                                '独立物理/云主机',
                                'Standalone host',
                              )}
                              tone="blue"
                            />
                          )}
                        </Descriptions.Item>
                        <Descriptions.Item label={localeText(localeCode, '状态', 'Status')}>
                          {statusTag(host?.status)}
                        </Descriptions.Item>
                        <Descriptions.Item label={localeText(localeCode, '架构', 'Architecture')}>
                          {architectureTag(host?.architecture)}
                        </Descriptions.Item>
                        <Descriptions.Item label="Endpoint">
                          {host?.endpoint || host?.ipAddress || '-'}
                        </Descriptions.Item>
                        <Descriptions.Item label={localeText(localeCode, '环境', 'Environment')}>
                          {host?.environment || '-'}
                        </Descriptions.Item>
                        <Descriptions.Item label={localeText(localeCode, '归属', 'Owner')}>
                          {host?.owner || host?.team || '-'}
                        </Descriptions.Item>
                      </Descriptions>
                    </Card>
                    <Card
                      size="small"
                      className="soha-detail-card"
                      loading={hostQuery.isLoading}
                      title={localeText(
                        localeCode,
                        '引擎版本与连接心跳',
                        'Runtime engine & heartbeat',
                      )}
                    >
                      <Descriptions size="small" column={1}>
                        <Descriptions.Item label="Docker">
                          {host?.dockerVersion || '-'}
                        </Descriptions.Item>
                        <Descriptions.Item label="Compose">
                          {host?.composeVersion || '-'}
                        </Descriptions.Item>
                        <Descriptions.Item label="Agent">
                          {host?.agentVersion || '-'}
                        </Descriptions.Item>
                        <Descriptions.Item
                          label={localeText(localeCode, '虚拟化连接', 'Virtualization connection')}
                        >
                          {host?.virtualizationConnectionId || '-'}
                        </Descriptions.Item>
                        <Descriptions.Item
                          label={localeText(localeCode, '最近心跳', 'Last heartbeat')}
                        >
                          {formatDateTime(host?.lastHeartbeatAt)}
                        </Descriptions.Item>
                        <Descriptions.Item label={localeText(localeCode, '主机 ID', 'Host ID')}>
                          {host?.id || id}
                        </Descriptions.Item>
                      </Descriptions>
                    </Card>
                  </div>
                  <Card
                    size="small"
                    className="soha-detail-card"
                    data-testid="docker-host-hardware-fingerprint"
                    loading={hostQuery.isLoading}
                    title={localeText(
                      localeCode,
                      '硬件指纹（只读观测）',
                      'Hardware fingerprint (read-only)',
                    )}
                  >
                    {fingerprint ? (
                      <Descriptions size="small" column={1}>
                        <Descriptions.Item
                          label={localeText(localeCode, '序列号', 'Product serial')}
                        >
                          {fingerprint.productSerial ? (
                            <Text code copyable>
                              {fingerprint.productSerial}
                            </Text>
                          ) : (
                            '-'
                          )}
                        </Descriptions.Item>
                        <Descriptions.Item
                          label={localeText(localeCode, '系统 UUID', 'System UUID')}
                        >
                          {fingerprint.productUuid ? (
                            <Text code copyable>
                              {fingerprint.productUuid}
                            </Text>
                          ) : (
                            '-'
                          )}
                        </Descriptions.Item>
                        <Descriptions.Item
                          label={localeText(localeCode, '厂商 / 型号', 'Vendor / Model')}
                        >
                          {[fingerprint.sysVendor, fingerprint.productName]
                            .filter(Boolean)
                            .join(' / ') || '-'}
                        </Descriptions.Item>
                        <Descriptions.Item
                          label={localeText(localeCode, '物理网卡 MAC', 'MAC addresses')}
                        >
                          {fingerprint.macAddresses?.length ? (
                            <Text code>{fingerprint.macAddresses.join(', ')}</Text>
                          ) : (
                            '-'
                          )}
                        </Descriptions.Item>
                        <Descriptions.Item
                          label={localeText(localeCode, '最近观测时间', 'Observed at')}
                        >
                          {formatDateTime(fingerprint.observedAt)}
                        </Descriptions.Item>
                      </Descriptions>
                    ) : (
                      <Text type="secondary">
                        {localeText(
                          localeCode,
                          '等待 Agent 上报（仅只读硬件观测事实，不自动覆写资产权属）',
                          'Waiting for Agent report (read-only observation; never overwrites asset ownership)',
                        )}
                      </Text>
                    )}
                  </Card>
                  {assetModuleEnabled && assetContextSlot ? (
                    <div data-testid="docker-host-asset-slot">{assetContextSlot}</div>
                  ) : null}
                </div>
              ),
            },
            ...(canViewProjects
              ? [
                  {
                    key: 'projects',
                    label: localeText(localeCode, '容器项目', 'Projects'),
                    children: (
                      <Card
                        size="small"
                        className="soha-detail-card"
                        title={localeText(localeCode, '承载的容器项目', 'Hosted projects')}
                        extra={
                          canStartContainer ? (
                            <Button
                              size="small"
                              type="primary"
                              icon={<AnimatedIcon name="play-circle" />}
                              onClick={() =>
                                navigate(
                                  `/compute/runtimes/projects?hostId=${encodeURIComponent(id)}&quickStart=1`,
                                )
                              }
                            >
                              {localeText(localeCode, '在此主机快速启动', 'Quick start on host')}
                            </Button>
                          ) : undefined
                        }
                      >
                        <ReadFeedback
                          query={projectsQuery}
                          label={localeText(localeCode, '容器项目', 'Projects')}
                        />
                        <DockerAdminTable
                          rowKey="id"
                          loading={projectsQuery.isLoading}
                          dataSource={projectPage.items}
                          columns={projectColumns}
                          pagination={false}
                          showRefresh={false}
                          showColumnSettings={false}
                          enableDensity={false}
                          enableColumnSelection={false}
                        />
                      </Card>
                    ),
                  },
                ]
              : []),
            {
              key: 'relations',
              label: localeText(localeCode, '资源关系', 'Relations'),
              children: (
                <Card size="small" className="soha-detail-card">
                  <ComputeRelationsPanel
                    domain="container_runtime"
                    kind="runtime_host"
                    resourceId={id}
                  />
                </Card>
              ),
            },
            ...(canViewOperations
              ? [
                  {
                    key: 'tasks',
                    label: localeText(localeCode, '最近任务', 'Latest task'),
                    children: (
                      <Card size="small" className="soha-detail-card">
                        <ReadFeedback
                          query={tasksQuery}
                          label={localeText(localeCode, '最近任务', 'Latest tasks')}
                        />
                        <ResourceTaskActions
                          task={latestTask}
                          resourceKind="runtime_host"
                          resourceId={id}
                        />
                      </Card>
                    ),
                  },
                ]
              : []),
          ]}
        />
      )}
      <RuntimeHostModal
        editing={host ?? null}
        open={editing && Boolean(host) && canUpdateHosts}
        onClose={() => setEditing(false)}
      />
    </div>
  )
}
