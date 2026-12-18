import { useQuery } from '@tanstack/react-query'
import { Button, Card, Descriptions, Empty, Space, Tag, Typography } from 'antd'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { releaseBundleSignatureStatus, summarizeReleaseBundleArtifact } from '../delivery-status'
import { deliveryQueries } from '../queries'
import { channelEffectiveStatusMeta, channelKindLabel } from './channel-status'
import type {
  DeliveryArtifactTraceMatch,
  DeliveryBundlePackageFile,
  DeliveryTestRun as DeliveryTestRunContract,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { formatDateTime } from '@/utils/time'

const { Text } = Typography

function TraceTestRunTag({ run }: { run: DeliveryTestRunContract }) {
  if (run.status === 'passed' && run.verdictScope === 'promotion_eligible') {
    return <Tag color="success">可晋级</Tag>
  }
  return <Tag color={run.status === 'failed' ? 'error' : 'warning'}>仅排障</Tag>
}

function PackageFileDetails({ file }: { file: DeliveryBundlePackageFile }) {
  return (
    <Descriptions
      size="small"
      column={1}
      items={[
        { key: 'path', label: '文件路径', children: file.path },
        {
          key: 'sha256',
          label: '文件 SHA-256',
          children: (
            <Text copyable={{ text: file.sha256 }} code ellipsis={{ tooltip: true }}>
              {file.sha256}
            </Text>
          ),
        },
        {
          key: 'platform',
          label: '平台架构',
          children: [file.platform, file.arch].filter(Boolean).join(' / ') || '-',
        },
        { key: 'version', label: '应用版本', children: file.appVersion || '-' },
      ]}
    />
  )
}

function TraceMatch({ match }: { match: DeliveryArtifactTraceMatch }) {
  const signature = releaseBundleSignatureStatus(match.releaseBundle)
  return (
    <Card size="small" title={`版本包 ${match.releaseBundle.version}`}>
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        <Descriptions
          size="small"
          column={1}
          items={[
            { key: 'application', label: '应用', children: match.releaseBundle.applicationId },
            {
              key: 'artifact',
              label: '产物摘要',
              children: summarizeReleaseBundleArtifact(match.releaseBundle),
            },
            {
              key: 'manifest',
              label: '清单 SHA-256',
              children: (
                <Text
                  code
                  copyable={{
                    text:
                      match.releaseBundle.manifestDigest ||
                      match.releaseBundle.artifactDigest ||
                      '',
                  }}
                  ellipsis={{ tooltip: true }}
                >
                  {match.releaseBundle.manifestDigest || match.releaseBundle.artifactDigest || '-'}
                </Text>
              ),
            },
            {
              key: 'signature',
              label: '签名状态',
              children: (
                <Space size={4} wrap>
                  <Tag color={signature.color}>{signature.label}</Tag>
                  {match.releaseBundle.signatureKeyId ? (
                    <Tag>{match.releaseBundle.signatureKeyId}</Tag>
                  ) : null}
                </Space>
              ),
            },
          ]}
        />
        {match.packageFile ? <PackageFileDetails file={match.packageFile} /> : null}
        {match.build ? (
          <Descriptions
            size="small"
            column={1}
            title="来源构建"
            items={[
              { key: 'build', label: '构建 ID', children: match.build.buildId || '-' },
              {
                key: 'task',
                label: '执行任务',
                children: match.build.executionTaskId || '-',
              },
              {
                key: 'commit',
                label: '解析提交',
                children: match.build.resolvedCommit ? (
                  <Text code copyable={{ text: match.build.resolvedCommit }}>
                    {match.build.resolvedCommit}
                  </Text>
                ) : (
                  '-'
                ),
              },
              { key: 'ref', label: '代码引用', children: match.build.refName || '-' },
              { key: 'status', label: '构建状态', children: match.build.status || '-' },
              {
                key: 'finished',
                label: '完成时间',
                children: match.build.finishedAt ? formatDateTime(match.build.finishedAt) : '-',
              },
            ]}
          />
        ) : null}
        <Space orientation="vertical" size={6} style={{ width: '100%' }}>
          <Text strong>关联测试运行</Text>
          {match.testRuns?.length ? (
            match.testRuns.map((run) => (
              <Space key={run.id} size={6} wrap>
                <TraceTestRunTag run={run} />
                <Text>{run.testPlanId}</Text>
                <Text type="secondary">
                  {run.passedCases}/{run.totalCases} 通过
                </Text>
              </Space>
            ))
          ) : (
            <Text type="secondary">暂无关联测试运行。</Text>
          )}
        </Space>
        <Space orientation="vertical" size={6} style={{ width: '100%' }}>
          <Text strong>关联审批</Text>
          {match.approvals?.length ? (
            match.approvals.map((approval) => (
              <Space key={`${approval.planId}:${approval.approvedAt ?? approval.status}`} wrap>
                <Tag color={approval.status === 'approved' ? 'success' : 'default'}>
                  {approval.status}
                </Tag>
                <Text>{approval.planId}</Text>
                <Text type="secondary">{approval.approverId || '审批人未返回'}</Text>
              </Space>
            ))
          ) : (
            <Text type="secondary">暂无审批记录。</Text>
          )}
        </Space>
        <Space orientation="vertical" size={6} style={{ width: '100%' }}>
          <Text strong>渠道分发记录</Text>
          {match.channelPublications?.length ? (
            match.channelPublications.map((pub) => {
              const statusMeta = channelEffectiveStatusMeta(pub.targetEffectiveStatus)
              return (
                <Space key={pub.id} size={6} wrap>
                  <Tag color={statusMeta.color}>{statusMeta.label}</Tag>
                  <Tag>{channelKindLabel(pub.channelKind)}</Tag>
                  <Text strong>{pub.channelName || pub.channelKey || pub.channelKind}</Text>
                  <Text type="secondary">{pub.version || '-'}</Text>
                  {pub.publishedAt ? (
                    <Text type="secondary">{formatDateTime(pub.publishedAt)}</Text>
                  ) : null}
                </Space>
              )
            })
          ) : (
            <Text type="secondary">暂无渠道分发记录。</Text>
          )}
        </Space>
      </Space>
    </Card>
  )
}

export function ArtifactTraceDrawer({
  sha256,
  applicationId,
  onClose,
}: {
  sha256: string
  applicationId?: string
  onClose: () => void
}) {
  const traceQuery = useQuery(deliveryQueries.artifacts.trace(sha256, applicationId))
  const matches = traceQuery.data?.matches ?? []

  return (
    <SplitInspector
      width={440}
      destroyOnHidden
      open
      title="按 SHA-256 反查溯源"
      onClose={onClose}
      dataTestId="delivery-artifact-trace-inspector"
      extra={
        <Button loading={traceQuery.isFetching} onClick={() => void traceQuery.refetch()}>
          刷新溯源
        </Button>
      }
    >
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        <Text code copyable={{ text: sha256 }}>
          {sha256}
        </Text>
        <ReadFeedback query={traceQuery} label="制品溯源" />
        {traceQuery.isSuccess && !matches.length ? (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description="当前授权范围内没有匹配的版本包或构建记录。"
          />
        ) : null}
        {matches.map((match, index) => (
          <TraceMatch key={`${match.releaseBundle.id}:${index}`} match={match} />
        ))}
      </Space>
    </SplitInspector>
  )
}
