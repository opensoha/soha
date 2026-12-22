import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Form, Input, message, Select, Space, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { AssetAdminTable } from './asset-admin-table'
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
  const [search, setSearch] = useState('')
  const [catOpen, setCatOpen] = useState(false)
  const [locOpen, setLocOpen] = useState(false)
  const [catForm] = Form.useForm()
  const [locForm] = Form.useForm()

  const mutations = useAssetMutations()
  const categoriesQuery = useQuery(assetQueries.categories())
  const locationsQuery = useQuery(assetQueries.locations())

  const filteredCategories = useMemo(() => {
    const list = categoriesQuery.data ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return list
    return list.filter((it) =>
      [it.code, it.name, labelOf(TRACKING_MODE_LABELS, it.defaultTrackingMode)].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [categoriesQuery.data, search])

  const filteredLocations = useMemo(() => {
    const list = locationsQuery.data ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return list
    return list.filter((it) =>
      [it.code, it.name, it.fullPath, it.locationQrCode].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [locationsQuery.data, search])

  const sharedToolbar = (
    <WorkbenchListToolbar
      inline
      search={{
        value: search,
        onChange: setSearch,
        placeholder: tab === 'categories' ? '搜索分类编码或名称' : '搜索位置编码、路径或房间码',
        ariaLabel: tab === 'categories' ? '搜索资产分类' : '搜索位置',
      }}
      segments={{
        'aria-label': '分类与位置切换',
        value: tab,
        onChange: (value) => setTab(value as MasterDataTabKey),
        options: [
          { value: 'categories', label: '资产分类' },
          { value: 'locations', label: '位置与房间码' },
        ],
      }}
    />
  )

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-master-data-page">
      {tab === 'categories' ? (
        <AssetAdminTable
          tableId="categories"
          rowKey="id"
          toolbar={sharedToolbar}
          toolbarSummary={`共 ${filteredCategories.length} 项`}
          onRefresh={() => void categoriesQuery.refetch()}
          refreshing={categoriesQuery.isFetching}
          error={categoriesQuery.error}
          hasReadData={categoriesQuery.data !== undefined}
          onRetry={() => void categoriesQuery.refetch()}
          localSorting
          primaryActions={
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
          }
          columns={[
            {
              title: '编码',
              dataIndex: 'code',
              key: 'code',
              width: 160,
              minWidth: 120,
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '名称',
              dataIndex: 'name',
              key: 'name',
              width: 240,
              minWidth: 140,
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '默认追踪',
              dataIndex: 'defaultTrackingMode',
              key: 'defaultTrackingMode',
              width: 140,
              minWidth: 110,
              render: (value: string) => (
                <MetadataTag label={labelOf(TRACKING_MODE_LABELS, value)} tone="blue" />
              ),
            },
            {
              title: '默认盘点轨道',
              dataIndex: 'defaultAuditTrack',
              key: 'defaultAuditTrack',
              width: 150,
              minWidth: 116,
              render: (value: string) => (
                <MetadataTag label={labelOf(AUDIT_TRACK_LABELS, value)} tone="cyan" />
              ),
            },
          ]}
          dataSource={filteredCategories}
          loading={categoriesQuery.isLoading}
        />
      ) : (
        <AssetAdminTable
          tableId="locations"
          rowKey="id"
          toolbar={sharedToolbar}
          toolbarSummary={`共 ${filteredLocations.length} 项`}
          onRefresh={() => void locationsQuery.refetch()}
          refreshing={locationsQuery.isFetching}
          error={locationsQuery.error}
          hasReadData={locationsQuery.data !== undefined}
          onRetry={() => void locationsQuery.refetch()}
          localSorting
          primaryActions={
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
          }
          columns={[
            {
              title: '编码',
              dataIndex: 'code',
              key: 'code',
              width: 160,
              minWidth: 120,
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '完整路径',
              dataIndex: 'fullPath',
              key: 'fullPath',
              width: 280,
              minWidth: 160,
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '类型',
              dataIndex: 'kind',
              key: 'kind',
              width: 140,
              minWidth: 108,
              render: (value: string) => (
                <MetadataTag label={labelOf(LOCATION_KIND_LABELS, value)} tone="purple" />
              ),
            },
            {
              title: '房间二维码',
              dataIndex: 'locationQrCode',
              key: 'locationQrCode',
              width: 180,
              minWidth: 130,
              render: (value?: string) => (value ? <Text code>{value}</Text> : '—'),
            },
          ]}
          dataSource={filteredLocations}
          loading={locationsQuery.isLoading}
        />
      )}

      <SplitInspector
        open={catOpen}
        width={460}
        title="新建资产分类"
        onClose={() => setCatOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setCatOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createCategory.isPending}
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
        width={460}
        title="新建位置"
        onClose={() => setLocOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setLocOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createLocation.isPending}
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
