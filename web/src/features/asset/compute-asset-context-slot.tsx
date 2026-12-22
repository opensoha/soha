import { useQuery } from '@tanstack/react-query'
import { Card, Descriptions, Empty, Tag, Typography } from 'antd'
import { Link } from 'react-router-dom'
import { assetQueries } from './queries'

const { Text } = Typography

export function ComputeAssetContextSlot({
  targetDomain,
  targetId,
}: {
  targetDomain: 'docker_host' | 'virt_node' | 'k8s_cluster'
  targetId: string
}) {
  const { data } = useQuery(assetQueries.items({ search: targetId, pageSize: 5 }))
  const matched = data?.items?.[0]

  return (
    <Card
      size="small"
      title="关联物理资产"
      extra={<Link to="/assets/fixed">进入资产台账</Link>}
      data-testid="compute-asset-context-slot"
    >
      {matched ? (
        <Descriptions size="small" column={2}>
          <Descriptions.Item label="资产编号">
            <Text code>{matched.assetCode}</Text>
          </Descriptions.Item>
          <Descriptions.Item label="名称">{matched.name}</Descriptions.Item>
          <Descriptions.Item label="位置">{matched.locationPath || '—'}</Descriptions.Item>
          <Descriptions.Item label="状态">
            <Tag color="blue">{matched.usageStatus}</Tag>
          </Descriptions.Item>
          <Descriptions.Item label="维保截止">{matched.warrantyExpiresAt || '—'}</Descriptions.Item>
          <Descriptions.Item label="资源域">{targetDomain}</Descriptions.Item>
        </Descriptions>
      ) : (
        <Empty
          image={Empty.PRESENTED_IMAGE_SIMPLE}
          description={`暂未关联 ${targetDomain} / ${targetId} 的实物资产`}
        />
      )}
    </Card>
  )
}
