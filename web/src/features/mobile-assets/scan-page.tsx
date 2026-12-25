import { useQuery } from '@tanstack/react-query'
import { App, Button, Card, Descriptions, Empty, Flex, Tag, Typography } from 'antd'
import { useParams } from 'react-router-dom'
import { ReadFeedback } from '@/components/request-feedback'
import { assetQueries, useAssetMutations } from '@/features/asset'

const { Title, Text } = Typography

export function MobileAssetScanPage() {
  const { message } = App.useApp()
  const { code = '' } = useParams()
  const scanQuery = useQuery(assetQueries.scanMyAsset(code))
  const mutations = useAssetMutations()
  const asset = scanQuery.data

  return (
    <Flex vertical gap={12} style={{ maxWidth: 520, margin: '0 auto', padding: 16 }} data-testid="mobile-scan-page">
      <Title level={4} style={{ margin: 0 }}>扫码资产卡片</Title>
      <Text type="secondary">识别码：<Text code>{code}</Text></Text>
      <ReadFeedback query={scanQuery} label="扫码查询" />

      {asset ? (
        <Card size="small" title={`${asset.assetCode} · ${asset.name}`}>
          <Descriptions size="small" column={1}>
            <Descriptions.Item label="使用状态"><Tag color="blue">{asset.usageStatus}</Tag></Descriptions.Item>
            <Descriptions.Item label="使用人">{asset.holderUserId || '—'}</Descriptions.Item>
            <Descriptions.Item label="所在位置">{asset.locationPath || '—'}</Descriptions.Item>
            <Descriptions.Item label="品牌/型号">{[asset.brand, asset.model].filter(Boolean).join(' ') || '—'}</Descriptions.Item>
            <Descriptions.Item label="维保截止">{asset.warrantyExpiresAt || '—'}</Descriptions.Item>
          </Descriptions>
          <Flex gap={8} style={{ marginTop: 12 }}>
            <Button
              type="primary"
              loading={mutations.createMyPortalRequest.isPending}
              onClick={async () => {
                try {
                  await mutations.createMyPortalRequest.mutateAsync({
                    requestKind: 'repair',
                    oldAssetId: asset.id,
                    reason: `扫码报修：${asset.assetCode}`,
                  })
                  void message.success('报修工单已提交')
                } catch (err) {
                  void message.error(err instanceof Error ? err.message : '报修提交失败')
                }
              }}
            >
              一键报修
            </Button>
          </Flex>
        </Card>
      ) : !scanQuery.isLoading && !scanQuery.isError ? (
        <Card size="small">
          <Empty description={`未找到与 ${code} 匹配的资产记录`} />
        </Card>
      ) : null}
    </Flex>
  )
}
