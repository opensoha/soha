import { useQuery } from '@tanstack/react-query'
import { Button, Card, Col, Flex, Row, Skeleton, Statistic, Tag, Typography } from 'antd'
import { useNavigate } from 'react-router-dom'
import { assetQueries } from './queries'
import { formatMoneyCents } from './types'

const { Title, Text } = Typography

export function AssetOverviewPage() {
  const navigate = useNavigate()
  const overviewQuery = useQuery(assetQueries.overview())
  const anomaliesQuery = useQuery(assetQueries.anomalies())
  const stats = overviewQuery.data
  const anomalies = anomaliesQuery.data ?? []

  if (overviewQuery.isLoading && !stats) {
    return <Skeleton active paragraph={{ rows: 6 }} />
  }

  return (
    <Flex vertical gap={16} data-testid="asset-overview-page">
      <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
        <div>
          <Title level={4} style={{ margin: 0 }}>
            资产总览
          </Title>
          <Text type="secondary">统一管控实物资产、IT 终端、租借设备、耗材库存与协同审批。</Text>
        </div>
        <Flex gap={8}>
          <Button onClick={() => navigate('/assets/audits')}>发起盘点</Button>
          <Button type="primary" onClick={() => navigate('/assets/items')}>
            进入资产台账
          </Button>
        </Flex>
      </Flex>

      <Row gutter={[12, 12]}>
        <Col xs={12} md={6}>
          <Card size="small">
            <Statistic title="在册资产总数" value={stats?.totalAssets ?? 0} />
          </Card>
        </Col>
        <Col xs={12} md={6}>
          <Card size="small">
            <Statistic
              title="资产原值合计"
              value={formatMoneyCents(stats?.totalPurchaseCents, stats?.financialRedacted)}
            />
          </Card>
        </Col>
        <Col xs={12} md={6}>
          <Card size="small">
            <Statistic
              title="估算净值合计"
              value={formatMoneyCents(stats?.totalNetValueCents, stats?.financialRedacted)}
            />
          </Card>
        </Col>
        <Col xs={12} md={6}>
          <Card size="small">
            <Statistic
              title="月度租赁支出"
              value={formatMoneyCents(stats?.monthlyLeaseCents, stats?.financialRedacted)}
            />
          </Card>
        </Col>
      </Row>

      <Row gutter={[12, 12]}>
        <Col xs={12} md={4}>
          <Card size="small">
            <Statistic title="在库" value={stats?.inStockCount ?? 0} />
          </Card>
        </Col>
        <Col xs={12} md={4}>
          <Card size="small">
            <Statistic title="领用中" value={stats?.assignedCount ?? 0} />
          </Card>
        </Col>
        <Col xs={12} md={4}>
          <Card size="small">
            <Statistic title="借出中" value={stats?.borrowedCount ?? 0} />
          </Card>
        </Col>
        <Col xs={12} md={4}>
          <Card size="small">
            <Statistic title="闲置" value={stats?.idleCount ?? 0} />
          </Card>
        </Col>
        <Col xs={12} md={4}>
          <Card size="small">
            <Statistic title="维修中" value={stats?.inRepairCount ?? 0} />
          </Card>
        </Col>
        <Col xs={12} md={4}>
          <Card size="small">
            <Statistic title="进行中盘点" value={stats?.openAuditCount ?? 0} />
          </Card>
        </Col>
      </Row>

      <Row gutter={[12, 12]}>
        <Col xs={24} md={12}>
          <Card
            size="small"
            title="待处理事项"
            extra={<Button type="link" onClick={() => navigate('/assets/requests')}>查看工单</Button>}
          >
            <Flex vertical gap={8}>
              <Flex justify="space-between">
                <Text>待审批 / 待履行工单</Text>
                <Tag color="gold">{stats?.pendingRequestCount ?? 0}</Tag>
              </Flex>
              <Flex justify="space-between">
                <Text>待员工手写签收</Text>
                <Tag color="blue">{stats?.pendingSignoffCount ?? 0}</Tag>
              </Flex>
              <Flex justify="space-between">
                <Text>逾期未归还借用</Text>
                <Tag color="red">{stats?.overdueBorrowCount ?? 0}</Tag>
              </Flex>
              <Flex justify="space-between">
                <Text>30 天内到期保修</Text>
                <Tag color="orange">{stats?.expiringWarrantyCount ?? 0}</Tag>
              </Flex>
              <Flex justify="space-between">
                <Text>30 天内到期合同/租赁</Text>
                <Tag color="purple">{stats?.expiringLeaseCount ?? 0}</Tag>
              </Flex>
            </Flex>
          </Card>
        </Col>
        <Col xs={24} md={12}>
          <Card
            size="small"
            title="终端核对异常"
            extra={<Button type="link" onClick={() => navigate('/assets/items?tab=discovery')}>去核对</Button>}
          >
            {anomalies.length === 0 ? (
              <Text type="secondary">当前暂无终端与台账核对异常。</Text>
            ) : (
              <Flex vertical gap={8}>
                {anomalies.slice(0, 5).map((item, idx) => (
                  <Flex key={`${item.kind}-${item.assetId ?? idx}`} justify="space-between" gap={8}>
                    <Text ellipsis>{item.summary}</Text>
                    <Tag color={item.severity === 'high' ? 'red' : 'gold'}>{item.kind}</Tag>
                  </Flex>
                ))}
              </Flex>
            )}
          </Card>
        </Col>
      </Row>
    </Flex>
  )
}
