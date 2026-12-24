import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  App,
  Button,
  Card,
  Descriptions,
  Empty,
  Popconfirm,
  Popover,
  QRCode,
  Space,
  Tag,
  Typography,
} from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { formatDateTime } from '@/utils/time'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import {
  channelEffectiveStatusMeta,
  channelExecutionStatusMeta,
  channelKindLabel,
  channelVerificationStatusMeta,
  formatArtifactBytes,
} from '../release-bundles/channel-status'
import type { DeliveryChannelPublication, ReleaseTarget } from '../types'

const { Text } = Typography

function primaryShareUrl(pub: DeliveryChannelPublication): string {
  return pub.downloadUrl || pub.previewUrl || pub.externalUrl || ''
}

function ChannelPublicationCard({
  publication,
  canPublish,
  reprobing,
  withdrawing,
  onReprobe,
  onWithdraw,
}: {
  publication: DeliveryChannelPublication
  canPublish: boolean
  reprobing: boolean
  withdrawing: boolean
  onReprobe: (publicationId: string) => void
  onWithdraw: (publicationId: string) => void
}) {
  const effective = channelEffectiveStatusMeta(publication.targetEffectiveStatus)
  const execution = channelExecutionStatusMeta(publication.executionStatus)
  const verification = channelVerificationStatusMeta(publication.verificationStatus)
  const shareUrl = primaryShareUrl(publication)
  const canReprobe =
    canPublish &&
    Boolean(publication.probeUrl) &&
    (publication.targetEffectiveStatus === 'pending_channel_ack' ||
      publication.targetEffectiveStatus === 'pending')
  const canWithdraw = canPublish && publication.targetEffectiveStatus !== 'withdrawn'

  return (
    <Card
      size="small"
      title={
        <Space size={8} wrap>
          <Text strong>
            {publication.channelName || publication.channelKey || publication.channelKind}
          </Text>
          <Tag>{channelKindLabel(publication.channelKind)}</Tag>
          <Tag color={effective.color}>{effective.label}</Tag>
          <Tag color={execution.color}>{execution.label}</Tag>
          <Tag color={verification.color}>{verification.label}</Tag>
        </Space>
      }
      extra={
        <Space size={6} wrap>
          {shareUrl ? (
            <Popover
              title="分发链接与二维码"
              content={
                <Space orientation="vertical" size={8} align="center">
                  <QRCode value={shareUrl} size={140} />
                  <Text copyable={{ text: shareUrl }} ellipsis={{ tooltip: true }}>
                    {shareUrl}
                  </Text>
                </Space>
              }
            >
              <Button size="small" icon={<AnimatedIcon name="qr-code" />}>
                分发二维码
              </Button>
            </Popover>
          ) : null}
          {canReprobe ? (
            <Button
              size="small"
              icon={<AnimatedIcon name="sync" />}
              loading={reprobing}
              onClick={() => onReprobe(publication.id)}
            >
              补查渠道状态
            </Button>
          ) : null}
          {canWithdraw ? (
            <Popconfirm
              title="确认撤回该渠道版本的对外展示？"
              okText="确认撤回"
              onConfirm={() => onWithdraw(publication.id)}
            >
              <Button size="small" danger icon={<AnimatedIcon name="rotate-ccw" />} loading={withdrawing}>
                撤回展示
              </Button>
            </Popconfirm>
          ) : null}
        </Space>
      }
    >
      <Space orientation="vertical" size={10} style={{ width: '100%' }}>
        {publication.targetEffectiveStatus === 'pending_channel_ack' ? (
          <ContextFeedback
            type="info"
            showIcon
            title="外部渠道已接收发布请求，正在等待渠道确认上架（pending_channel_ack），尚未标记为已对外可见。"
          />
        ) : null}
        {publication.errorMessage ? (
          <ContextFeedback type="error" showIcon title={publication.errorMessage} />
        ) : null}
        <Descriptions
          size="small"
          column={2}
          items={[
            { key: 'version', label: '渠道版本', children: publication.version || '-' },
            {
              key: 'manifest',
              label: '清单 SHA-256',
              children: publication.manifestDigest ? (
                <Text
                  code
                  copyable={{ text: publication.manifestDigest }}
                  ellipsis={{ tooltip: true }}
                >
                  {publication.manifestDigest}
                </Text>
              ) : (
                '-'
              ),
            },
            {
              key: 'publishedAt',
              label: '对外可见时间',
              children: publication.publishedAt ? formatDateTime(publication.publishedAt) : '-',
            },
            {
              key: 'lastProbeAt',
              label: '最近探测时间',
              children: publication.lastProbeAt ? formatDateTime(publication.lastProbeAt) : '-',
            },
          ]}
        />
        <Space orientation="vertical" size={6} style={{ width: '100%' }}>
          <Text strong>已分发平台文件</Text>
          {publication.selectedFileDigests?.length ? (
            publication.selectedFileDigests.map((file) => (
              <Space
                key={`${file.path}:${file.sha256}`}
                size={8}
                wrap
                style={{ justifyContent: 'space-between', width: '100%' }}
              >
                <Space size={6} wrap>
                  <Text strong>{file.path}</Text>
                  {file.platform || file.arch ? (
                    <Tag>{[file.platform, file.arch].filter(Boolean).join(' / ')}</Tag>
                  ) : null}
                  {file.appVersion ? <Tag>{file.appVersion}</Tag> : null}
                  <Text type="secondary">{formatArtifactBytes(file.sizeBytes)}</Text>
                </Space>
                <Space size={6} wrap>
                  <Text code copyable={{ text: file.sha256 }} ellipsis={{ tooltip: true }}>
                    {file.sha256.slice(0, 20)}...
                  </Text>
                  {file.downloadUrl &&
                  ((file.downloadUrl.trim().startsWith('/') &&
                    !file.downloadUrl.trim().startsWith('//')) ||
                    /^https?:\/\//i.test(file.downloadUrl.trim())) ? (
                    <a href={file.downloadUrl.trim()} target="_blank" rel="noopener noreferrer">
                      <Button size="small" icon={<AnimatedIcon name="download" />}>
                        下载
                      </Button>
                    </a>
                  ) : null}
                </Space>
              </Space>
            ))
          ) : (
            <Text type="secondary">暂无文件摘要记录。</Text>
          )}
        </Space>
      </Space>
    </Card>
  )
}

export function AppChannelServicePanel({
  applicationId,
  applicationEnvironmentId,
  serviceId,
  targets,
  canPublish = false,
  onOpenChannelHub,
}: {
  applicationId: string
  applicationEnvironmentId: string
  serviceId: string
  targets: ReleaseTarget[]
  canPublish?: boolean
  onOpenChannelHub?: () => void
}) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const pubQuery = useQuery(
    deliveryQueries.channelPublications.list({
      applicationId,
      applicationEnvironmentId,
      serviceId,
      limit: 20,
    }),
  )

  const reprobeBase = deliveryMutations.channelPublications.reprobe(queryClient)
  const reprobeMutation = useMutation({
    ...reprobeBase,
    onSuccess: async (updated, variables, onMutateResult, context) => {
      await reprobeBase.onSuccess?.(updated, variables, onMutateResult, context)
      message.success(
        updated.targetEffectiveStatus === 'published_visible'
          ? '渠道探测已确认对外可见'
          : '已刷新渠道探测状态',
      )
    },
    onError: (error) => {
      message.error(error instanceof Error ? error.message : '补查渠道状态失败')
    },
  })

  const withdrawBase = deliveryMutations.channelPublications.withdraw(queryClient)
  const withdrawMutation = useMutation({
    ...withdrawBase,
    onSuccess: async (updated, variables, onMutateResult, context) => {
      await withdrawBase.onSuccess?.(updated, variables, onMutateResult, context)
      message.success('已撤回渠道展示')
    },
    onError: (error) => {
      message.error(error instanceof Error ? error.message : '撤回渠道展示失败')
    },
  })

  const publications = pubQuery.data ?? []

  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <Space style={{ justifyContent: 'space-between', width: '100%' }} wrap>
        <Space size={6} wrap>
          <Text strong>绑定分发渠道</Text>
          {targets.map((target) => (
            <Tag key={target.id} color="blue">
              {target.artifactPublish?.channelName ||
                target.artifactPublish?.channelKey ||
                target.workloadName}
            </Tag>
          ))}
        </Space>
        <Space size={8} wrap>
          <Button
            size="small"
            icon={<AnimatedIcon name="refresh-cw" />}
            loading={pubQuery.isFetching}
            onClick={() => void pubQuery.refetch()}
          >
            刷新渠道状态
          </Button>
          {onOpenChannelHub ? (
            <Button size="small" type="primary" onClick={onOpenChannelHub}>
              前往渠道分发中心
            </Button>
          ) : null}
        </Space>
      </Space>

      <ReadFeedback query={pubQuery} label="渠道版本" />
      {pubQuery.isPending && publications.length === 0 ? (
        <ManagementState compact kind="loading" title="正在读取渠道分发记录" />
      ) : null}

      {publications.length > 0 ? (
        <Space orientation="vertical" size={10} style={{ width: '100%' }}>
          {publications.map((pub) => (
            <ChannelPublicationCard
              key={pub.id}
              publication={pub}
              canPublish={canPublish}
              reprobing={reprobeMutation.isPending && reprobeMutation.variables === pub.id}
              withdrawing={
                withdrawMutation.isPending && withdrawMutation.variables?.publicationId === pub.id
              }
              onReprobe={(id) => reprobeMutation.mutate(id)}
              onWithdraw={(id) =>
                withdrawMutation.mutate({ publicationId: id, input: { reason: '服务页手动撤回' } })
              }
            />
          ))}
        </Space>
      ) : !pubQuery.isPending ? (
        <Empty
          image={Empty.PRESENTED_IMAGE_SIMPLE}
          description="当前服务尚未向分发渠道发布版本。"
        >
          {onOpenChannelHub ? (
            <Button type="primary" onClick={onOpenChannelHub}>
              前往渠道分发中心发布
            </Button>
          ) : null}
        </Empty>
      ) : null}
    </Space>
  )
}
