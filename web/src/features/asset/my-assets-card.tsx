import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { App, Button, Card, Flex, Form, Input, Select, Space, Tag, Typography } from 'antd'
import { Link } from 'react-router-dom'
import { SplitInspector } from '@/components/split-card-drawer'
import { useWorkbenchModuleEnabled } from '@/features/modules'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'

const { Text } = Typography

export function PortalMyAssetsCard() {
  const { message } = App.useApp()
  const { moduleEnabled } = useWorkbenchModuleEnabled('asset')
  const [reqOpen, setReqOpen] = useState(false)
  const [form] = Form.useForm()
  const myQuery = useQuery({ ...assetQueries.myPortal(), enabled: moduleEnabled })
  const mutations = useAssetMutations()

  if (!moduleEnabled) return null
  const data = myQuery.data
  const held = data?.heldAssets ?? []
  const signoffs = data?.pendingSignoffs ?? []
  const auditItems = data?.pendingAuditItems ?? []

  return (
    <Card
      size="small"
      title="我的资产"
      data-testid="portal-my-assets-card"
      extra={
        <Button size="small" type="link" onClick={() => { form.resetFields(); setReqOpen(true) }}>
          发起申请/报修
        </Button>
      }
      style={{ marginBottom: 16 }}
    >
      <Flex vertical gap={8}>
        <Space wrap>
          <Tag color="blue">持有 {held.length}</Tag>
          <Tag color="gold">待签收 {signoffs.length}</Tag>
          <Tag color="purple">待自盘 {auditItems.length}</Tag>
        </Space>
        {signoffs.map((req) => (
          <Flex key={req.id} justify="space-between" align="center">
            <Text>待签收工单 {req.requestNo}</Text>
            <Link to={`/m/assets/signoff/${req.id}`}>
              <Button size="small" type="primary">去手写签收</Button>
            </Link>
          </Flex>
        ))}
        {auditItems.slice(0, 3).map((it) => (
          <Flex key={it.id} justify="space-between" align="center">
            <Text>{it.assetCode} {it.assetName}</Text>
            <Button
              size="small"
              onClick={async () => {
                try {
                  await mutations.selfConfirmAuditItem.mutateAsync({
                    auditItemId: it.id,
                    resultStatus: 'matched',
                    note: '员工门户确认在用',
                  })
                  void message.success('已确认盘点一致')
                } catch (err) {
                  void message.error(err instanceof Error ? err.message : '确认失败')
                }
              }}
            >
              确认在手
            </Button>
          </Flex>
        ))}
        {held.slice(0, 3).map((a) => (
          <Flex key={a.id} justify="space-between">
            <Text>{a.assetCode} · {a.name}</Text>
            <Tag>{a.usageStatus}</Tag>
          </Flex>
        ))}
        {held.length === 0 && signoffs.length === 0 && auditItems.length === 0 && (
          <Text type="secondary">当前名下暂无登记资产或待办盘点。</Text>
        )}
      </Flex>

      <SplitInspector
        open={reqOpen}
        title="员工自助资产申请"
        onClose={() => setReqOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setReqOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createMyPortalRequest.isPending}
              onClick={async () => {
                try {
                  const vals = await form.validateFields()
                  await mutations.createMyPortalRequest.mutateAsync(vals)
                  void message.success('申请已提交')
                  setReqOpen(false)
                } catch (err) {
                  if (err && typeof err === 'object' && 'errorFields' in err) return
                  void message.error(err instanceof Error ? err.message : '申请提交失败')
                }
              }}
            >
              提交
            </Button>
          </Space>
        }
      >
        <Form form={form} layout="vertical">
          <Form.Item name="requestKind" label="申请类型" rules={[{ required: true }]}>
            <Select
              options={[
                { value: 'claim', label: '领用申请' },
                { value: 'borrow', label: '临时借用' },
                { value: 'repair', label: '设备报修' },
                { value: 'replace', label: '以旧换新' },
                { value: 'return', label: '主动退库' },
              ]}
            />
          </Form.Item>
          <Form.Item name="oldAssetId" label="关联持有资产">
            <Select allowClear options={held.map((a) => ({ value: a.id, label: `${a.assetCode} ${a.name}` }))} />
          </Form.Item>
          <Form.Item name="reason" label="原因说明" rules={[{ required: true }]}>
            <Input.TextArea rows={3} />
          </Form.Item>
        </Form>
      </SplitInspector>
    </Card>
  )
}
