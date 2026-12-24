import { useQuery } from '@tanstack/react-query'
import { App, Button, Card, Empty, Flex, Space, Tag, Typography } from 'antd'
import { useParams } from 'react-router-dom'
import { assetQueries, useAssetMutations } from '@/features/asset'

const { Title, Text } = Typography

export function MobileAssetAuditPage() {
  const { message } = App.useApp()
  const { auditId = '' } = useParams()
  const itemsQuery = useQuery(assetQueries.auditItems(auditId, { mineOnly: true }))
  const mutations = useAssetMutations()
  const items = itemsQuery.data ?? []

  return (
    <Flex vertical gap={12} style={{ maxWidth: 520, margin: '0 auto', padding: 16 }} data-testid="mobile-audit-page">
      <Title level={4} style={{ margin: 0 }}>员工自助盘点</Title>
      <Text type="secondary">请逐项核对您当前名下的企业资产是否在手且外观完好。</Text>

      {items.length === 0 ? (
        <Card size="small">
          <Empty description="当前盘点任务下您没有待确认资产" />
        </Card>
      ) : (
        items.map((item) => (
          <Card key={item.id} size="small">
            <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
              <Flex vertical gap={2}>
                <Text strong>{item.assetName || item.assetCode}</Text>
                <Text code>{item.assetCode}</Text>
                <Tag color={item.resultStatus === 'matched' ? 'green' : 'gold'}>{item.resultStatus}</Tag>
              </Flex>
              {item.resultStatus !== 'matched' && (
                <Space>
                  <Button
                    size="small"
                    type="primary"
                    loading={mutations.selfConfirmAuditItem.isPending}
                    onClick={async () => {
                      try {
                        await mutations.selfConfirmAuditItem.mutateAsync({
                          auditItemId: item.id,
                          resultStatus: 'matched',
                          note: '员工移动端确认在手',
                        })
                        void message.success('已确认在手')
                      } catch (err) {
                        void message.error(err instanceof Error ? err.message : '提交失败')
                      }
                    }}
                  >
                    确认在手
                  </Button>
                  <Button
                    size="small"
                    danger
                    onClick={async () => {
                      try {
                        await mutations.selfConfirmAuditItem.mutateAsync({
                          auditItemId: item.id,
                          resultStatus: 'missing',
                          note: '员工报告不在手，待管理员核查',
                        })
                        void message.warning('已标记异常，管理员将联系您核查')
                      } catch (err) {
                        void message.error(err instanceof Error ? err.message : '提交失败')
                      }
                    }}
                  >
                    不在手/异常
                  </Button>
                </Space>
              )}
            </Flex>
          </Card>
        ))
      )}
    </Flex>
  )
}
