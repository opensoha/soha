import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { App, Button, Card, Descriptions, Empty, Popconfirm, Space, Tag, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { Link } from 'react-router-dom'
import { ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { formatDateTime } from '@/utils/time'
import { deliveryQueries } from '../queries'
import { deliveryMutations } from '../mutations'
import { formatArtifactBytes } from '../release-bundles/channel-status'
import type { DeliveryComposeContainer, DeliveryComposeEndpoint } from '../types'

const { Text } = Typography

function endpointScopeTag(scope: DeliveryComposeEndpoint['scope']) {
  switch (scope) {
    case 'external':
      return <Tag color="blue">外部访问</Tag>
    case 'internal':
    default:
      return <Tag color="geekblue">内网</Tag>
  }
}

function safeLinkHref(raw?: string): string | null {
  const value = raw?.trim()
  if (!value) return null
  if (value.startsWith('/') && !value.startsWith('//')) return value
  try {
    const parsed = new URL(value)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:' ? parsed.toString() : null
  } catch {
    return null
  }
}

function ComposeEndpointRow({ endpoint }: { endpoint: DeliveryComposeEndpoint }) {
  const href = safeLinkHref(endpoint.url)
  return (
    <Space size={6} wrap>
      {endpointScopeTag(endpoint.scope)}
      {endpoint.domainName ? <Tag>{endpoint.domainName}</Tag> : null}
      {endpoint.hostPort || endpoint.containerPort ? (
        <Tag>
          {endpoint.hostPort ? `${endpoint.hostPort}->` : ''}
          {endpoint.containerPort || '-'}
          {endpoint.protocol ? `/${endpoint.protocol}` : ''}
        </Tag>
      ) : null}
      {href ? (
        <a href={href} target="_blank" rel="noopener noreferrer">
          <AnimatedIcon name="link" /> {endpoint.url}
        </a>
      ) : (
        <Text type="secondary">{endpoint.url || endpoint.name || '-'}</Text>
      )}
    </Space>
  )
}

function ComposeContainerCard({
  projectId,
  container,
  canViewLogs,
  canOpenTerminal,
}: {
  projectId: string
  container: DeliveryComposeContainer
  canViewLogs: boolean
  canOpenTerminal: boolean
}) {
  const projectPath = `/compute/runtimes/projects/${encodeURIComponent(projectId)}`
  const serviceQuery = `?service=${encodeURIComponent(container.serviceName)}`
  return (
    <Card
      size="small"
      title={
        <Space size={8} wrap>
          <Text strong>{container.serviceName}</Text>
          <StatusTag value={container.status} />
          {container.healthStatus ? <Tag>{container.healthStatus}</Tag> : null}
        </Space>
      }
      extra={
        <Space size={6} wrap>
          {canViewLogs && container.logsStreamUrl ? (
            <Link to={`${projectPath}${serviceQuery}&tab=logs`}>
              <Button size="small" icon={<AnimatedIcon name="results" />}>
                查看日志
              </Button>
            </Link>
          ) : null}
          {canOpenTerminal && container.terminalUrl ? (
            <Link to={`${projectPath}${serviceQuery}&tab=terminal`}>
              <Button size="small" icon={<AnimatedIcon name="code" />}>
                进入终端
              </Button>
            </Link>
          ) : null}
        </Space>
      }
    >
      <Space orientation="vertical" size={8} style={{ width: '100%' }}>
        <Descriptions
          size="small"
          column={2}
          items={[
            {
              key: 'image',
              label: '运行镜像',
              children: (
                <Text code ellipsis={{ tooltip: true }}>
                  {container.image || '-'}
                </Text>
              ),
            },
            {
              key: 'digest',
              label: '镜像摘要',
              children: container.imageDigest ? (
                <Text code copyable={{ text: container.imageDigest }} ellipsis={{ tooltip: true }}>
                  {container.imageDigest}
                </Text>
              ) : (
                '-'
              ),
            },
            {
              key: 'restarts',
              label: '重启次数',
              children: container.restartCount,
            },
            {
              key: 'usage',
              label: '资源占用',
              children: `CPU ${(container.cpuPercent ?? 0).toFixed(1)}% · 内存 ${formatArtifactBytes(container.memoryBytes)}`,
            },
            {
              key: 'seen',
              label: '最近观测',
              children: container.lastSeenAt ? formatDateTime(container.lastSeenAt) : '-',
            },
          ]}
        />
        {container.ports?.length ? (
          <Space orientation="vertical" size={4} style={{ width: '100%' }}>
            <Text type="secondary">端口与访问入口</Text>
            {container.ports.map((port, idx) => (
              <ComposeEndpointRow key={`${port.name}:${port.url}:${idx}`} endpoint={port} />
            ))}
          </Space>
        ) : null}
      </Space>
    </Card>
  )
}

export function ComposeServicePanel({
  applicationId,
  applicationEnvironmentId,
  serviceId,
  canViewDockerRuntime = true,
}: {
  applicationId: string
  applicationEnvironmentId: string
  serviceId: string
  canViewDockerRuntime?: boolean
}) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const permissions = usePermissionSnapshot().data?.data
  const canRollback = hasPermission(permissions, 'delivery.releases.trigger')
  const runtimeQuery = useQuery(
    deliveryQueries.workloads.composeRuntime(
      applicationId,
      applicationEnvironmentId,
      serviceId,
      canViewDockerRuntime,
    ),
  )
  const revisionsQuery = useQuery(
    deliveryQueries.workloads.composeRevisions(
      applicationId,
      applicationEnvironmentId,
      serviceId,
      canViewDockerRuntime,
    ),
  )
  const rollbackMutation = useMutation({
    ...deliveryMutations.workloads.composeRollback(queryClient),
    onSuccess: (result) => {
      message.success(`Compose 回滚任务已创建：${result.operationId}`)
    },
    onError: (err: Error) => {
      message.error(err.message)
    },
  })

  if (!canViewDockerRuntime) {
    return (
      <ManagementState
        compact
        bordered={false}
        kind="no-permission"
        title="无 Docker 运行态查看权限"
      />
    )
  }

  const runtime = runtimeQuery.data

  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <ReadFeedback query={runtimeQuery} label="Compose 运行态" />
      {runtimeQuery.isPending && !runtime ? (
        <ManagementState compact kind="loading" title="正在读取 Compose 容器状态" />
      ) : null}
      {runtime ? (
        <>
          <Card
            size="small"
            title={
              <Space size={8} wrap>
                <Text strong>{runtime.projectName || runtime.projectSlug || runtime.projectId}</Text>
                <StatusTag value={runtime.projectStatus} />
                {runtime.hostName ? <Tag>宿主机: {runtime.hostName}</Tag> : null}
                {runtime.hostStatus ? <StatusTag value={runtime.hostStatus} /> : null}
              </Space>
            }
            extra={
              <Button
                size="small"
                icon={<AnimatedIcon name="refresh-cw" />}
                loading={runtimeQuery.isFetching}
                onClick={() => void runtimeQuery.refetch()}
              >
                刷新容器
              </Button>
            }
          >
            <Descriptions
              size="small"
              column={3}
              items={[
                { key: 'project', label: 'Compose 项目 ID', children: runtime.projectId },
                {
                  key: 'deployed',
                  label: '最近部署时间',
                  children: runtime.lastDeployedAt ? formatDateTime(runtime.lastDeployedAt) : '-',
                },
                {
                  key: 'configs',
                  label: '受控配置文件挂载',
                  children: runtime.configFileMounts?.length
                    ? `${runtime.configFileMounts.length} 项`
                    : '未配置',
                },
              ]}
            />
            {runtime.configFileMounts?.length ? (
              <Space size={6} wrap style={{ marginTop: 8 }}>
                {runtime.configFileMounts.map((mount) => (
                  <Tag key={mount.targetRelativePath}>
                    {mount.releaseBundleFilePath} → {mount.targetRelativePath}
                    {mount.mode ? ` (${mount.mode})` : ''}
                  </Tag>
                ))}
              </Space>
            ) : null}
          </Card>

          {runtime.endpoints.length > 0 ? (
            <Card size="small" title="服务访问端点">
              <Space orientation="vertical" size={6} style={{ width: '100%' }}>
                {runtime.endpoints.map((endpoint, idx) => (
                  <ComposeEndpointRow key={`${endpoint.url}:${idx}`} endpoint={endpoint} />
                ))}
              </Space>
            </Card>
          ) : null}

          {revisionsQuery.data?.length ? (
            <Card size="small" title="历史版本与原生回滚">
              <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                {revisionsQuery.data.map((revision) => (
                  <Space
                    key={revision.deliveryPlanId}
                    wrap
                    style={{ justifyContent: 'space-between', width: '100%' }}
                  >
                    <Space size={6} wrap>
                      <Text strong>{revision.bundleVersion || revision.releaseBundleId}</Text>
                      {revision.current ? <Tag color="blue">当前版本</Tag> : null}
                      <Text type="secondary">{formatDateTime(revision.confirmedAt)}</Text>
                      <Text code ellipsis={{ tooltip: true }}>
                        {revision.renderedDigest.slice(0, 18)}
                      </Text>
                    </Space>
                    {!revision.current && canRollback ? (
                      <Popconfirm
                        title="确认回滚到此 Compose 快照？"
                        description="将回放该版本冻结的镜像摘要与配置文件挂载。"
                        okText="确认回滚"
                        cancelText="取消"
                        onConfirm={() =>
                          rollbackMutation.mutate({
                            applicationId,
                            applicationEnvironmentId,
                            serviceId,
                            input: {
                              targetDeliveryPlanId: revision.deliveryPlanId,
                              releaseBundleId: revision.releaseBundleId,
                              reason: '用户从 Compose 运行态面板发起原生回滚',
                            },
                          })
                        }
                      >
                        <Button
                          size="small"
                          icon={<AnimatedIcon name="rotate-ccw" />}
                          loading={rollbackMutation.isPending}
                        >
                          回滚到此版本
                        </Button>
                      </Popconfirm>
                    ) : null}
                  </Space>
                ))}
              </Space>
            </Card>
          ) : null}

          {runtime.containers.length > 0 ? (
            <Space orientation="vertical" size={10} style={{ width: '100%' }}>
              {runtime.containers.map((container) => (
                <ComposeContainerCard
                  key={container.id || container.serviceName}
                  projectId={runtime.projectId}
                  container={container}
                  canViewLogs={Boolean(runtime.canViewLogs)}
                  canOpenTerminal={Boolean(runtime.canOpenTerminal)}
                />
              ))}
            </Space>
          ) : (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description="当前 Compose 项目暂未观测到运行容器。"
            />
          )}
        </>
      ) : null}
    </Space>
  )
}
