import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Form, Input, message, Select, Space, Typography } from 'antd'
import { AdminTable } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import {
  AUDIT_TRACK_LABELS,
  LOCATION_KIND_LABELS,
  TRACKING_MODE_LABELS,
  labelOf,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import './asset.css'

const { Text } = Typography

type MasterDataTabKey = 'categories' | 'locations'

export function AssetMasterDataPage() {
  const [tab, setTab] = useState<MasterDataTabKey>('categories')
  const [catOpen, setCatOpen] = useState(false)
  const [locOpen, setLocOpen] = useState(false)
  const [catForm] = Form.useForm()
  const [locForm] = Form.useForm()

  const mutations = useAssetMutations()
  const categoriesQuery = useQuery(assetQueries.categories())
  const locationsQuery = useQuery(assetQueries.locations())

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-master-data-page">
      <WorkbenchListToolbar
        segments={{
          'aria-label': '分类与位置切换',
          value: tab,
          onChange: (value) => setTab(value as MasterDataTabKey),
          options: [
            { value: 'categories', label: '资产分类' },
            { value: 'locations', label: '位置与房间码' },
          ],
        }}
        summary={`共 ${tab === 'categories' ? (categoriesQuery.data?.length ?? 0) : (locationsQuery.data?.length ?? 0)} 项`}
        onRefresh={() =>
          void (tab === 'categories' ? categoriesQuery.refetch() : locationsQuery.refetch())
        }
        refreshing={tab === 'categories' ? categoriesQuery.isFetching : locationsQuery.isFetching}
        refreshLabel="刷新数据"
        actions={
          tab === 'categories' ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="plus" />}
              onClick={() => {
                catForm.resetFields()
                setCatOpen(true)
              }}
            >
              新建分类
            </Button>
          ) : (
            <Button
              type="primary"
              icon={<AnimatedIcon name="plus" />}
              onClick={() => {
                locForm.resetFields()
                setLocOpen(true)
              }}
            >
              新建位置
            </Button>
          )
        }
      />

      {tab === 'categories' ? (
        <AdminTable
          rowKey="id"
          shellClassName="soha-management-table-shell"
          columnSettingPlacement="header"
          columnSettingIconOnly
          localSorting
          viewportScroll
          columns={[
            {
              title: '编码',
              dataIndex: 'code',
              key: 'code',
              width: 160,
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '名称',
              dataIndex: 'name',
              key: 'name',
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '默认追踪',
              dataIndex: 'defaultTrackingMode',
              key: 'defaultTrackingMode',
              width: 140,
              render: (value: string) => (
                <MetadataTag label={labelOf(TRACKING_MODE_LABELS, value)} tone="blue" />
              ),
            },
            {
              title: '默认盘点轨道',
              dataIndex: 'defaultAuditTrack',
              key: 'defaultAuditTrack',
              width: 150,
              render: (value: string) => (
                <MetadataTag label={labelOf(AUDIT_TRACK_LABELS, value)} tone="cyan" />
              ),
            },
          ]}
          dataSource={categoriesQuery.data ?? []}
          loading={categoriesQuery.isLoading}
        />
      ) : (
        <AdminTable
          rowKey="id"
          shellClassName="soha-management-table-shell"
          columnSettingPlacement="header"
          columnSettingIconOnly
          localSorting
          viewportScroll
          columns={[
            {
              title: '编码',
              dataIndex: 'code',
              key: 'code',
              width: 160,
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '完整路径',
              dataIndex: 'fullPath',
              key: 'fullPath',
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '类型',
              dataIndex: 'kind',
              key: 'kind',
              width: 140,
              render: (value: string) => (
                <MetadataTag label={labelOf(LOCATION_KIND_LABELS, value)} tone="purple" />
              ),
            },
            {
              title: '房间二维码',
              dataIndex: 'locationQrCode',
              key: 'locationQrCode',
              width: 180,
              render: (value?: string) => (value ? <Text code>{value}</Text> : '—'),
            },
          ]}
          dataSource={locationsQuery.data ?? []}
          loading={locationsQuery.isLoading}
        />
      )}

      <SplitInspector
        open={catOpen}
        title="新建资产分类"
        onClose={() => setCatOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setCatOpen(false)}>取消</Button>
            <Button
              type="primary"
              onClick={async () => {
                const vals = await catForm.validateFields()
                await mutations.createCategory.mutateAsync({ ...vals, enabled: true })
                message.success('分类已创建')
                setCatOpen(false)
              }}
            >
              保存
            </Button>
          </Space>
        }
      >
        <Form form={catForm} layout="vertical">
          <Form.Item name="code" label="分类编码" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="name" label="名称" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="defaultTrackingMode" label="默认追踪" initialValue="serialized">
            <Select
              options={Object.entries(TRACKING_MODE_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="defaultAuditTrack" label="默认盘点轨道" initialValue="im_self">
            <Select
              options={Object.entries(AUDIT_TRACK_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
        </Form>
      </SplitInspector>

      <SplitInspector
        open={locOpen}
        title="新建位置"
        onClose={() => setLocOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setLocOpen(false)}>取消</Button>
            <Button
              type="primary"
              onClick={async () => {
                const vals = await locForm.validateFields()
                await mutations.createLocation.mutateAsync({ ...vals, enabled: true })
                message.success('位置已创建')
                setLocOpen(false)
              }}
            >
              保存
            </Button>
          </Space>
        }
      >
        <Form form={locForm} layout="vertical">
          <Form.Item name="code" label="编码" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="name" label="名称" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="kind" label="类型" initialValue="room">
            <Select
              options={Object.entries(LOCATION_KIND_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="fullPath" label="完整路径" rules={[{ required: true }]}>
            <Input placeholder="上海办公室 / 3F / 会议室 A" />
          </Form.Item>
        </Form>
      </SplitInspector>
    </div>
  )
}
