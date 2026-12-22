import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Input, message, Modal, Space, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { tableColumnPresets } from '@/utils/table-columns'
import { AssetAdminTable } from './asset-admin-table'
import {
  IDENTIFIER_KIND_LABELS,
  IDENTIFIER_STATUS_LABELS,
  labelOf,
  mapAssetStatusTone,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import './asset.css'

const { Text } = Typography

export function AssetLabelsPage() {
  const [search, setSearch] = useState('')
  const [importOpen, setImportOpen] = useState(false)
  const [stockText, setStockText] = useState('')
  const mutations = useAssetMutations()
  const stockQuery = useQuery(assetQueries.identifierStock())

  const filteredStock = useMemo(() => {
    const list = stockQuery.data ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return list
    return list.filter((it) =>
      [it.value, it.batchId, it.kind, it.printedCode].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [stockQuery.data, search])

  const handleImport = async () => {
    const items = stockText
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean)
      .map((line) => {
        const [kind, value, printedCode] = line.split(',').map((p) => p.trim())
        return { kind: kind || 'qrcode', value, printedCode }
      })
      .filter((i) => i.value)
    if (!items.length) return
    const res = await mutations.importIdentifierStock.mutateAsync({
      batchId: `BATCH-${Date.now()}`,
      items,
    })
    setStockText('')
    setImportOpen(false)
    message.success(`已导入 ${res.created} 条标签`)
  }

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-labels-page">
      <AssetAdminTable
        tableId="labels"
        rowKey="id"
        localSorting
        error={stockQuery.error}
        hasReadData={stockQuery.data !== undefined}
        onRetry={() => void stockQuery.refetch()}
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索标签编码、批次或类型',
              ariaLabel: '搜索标签库',
            }}
          />
        }
        toolbarSummary={`共 ${filteredStock.length} 条`}
        onRefresh={() => void stockQuery.refetch()}
        refreshing={stockQuery.isFetching}
        primaryActions={
          <Button
            type="primary"
            icon={<AnimatedIcon name="upload" />}
            onClick={() => setImportOpen(true)}
          >
            导入标签库
          </Button>
        }
        columns={[
          {
            title: '类型',
            dataIndex: 'kind',
            key: 'kind',
            width: 120,
            minWidth: 96,
            render: (value: string) => (
              <MetadataTag label={labelOf(IDENTIFIER_KIND_LABELS, value)} tone="cyan" />
            ),
          },
          {
            title: '编码',
            dataIndex: 'value',
            key: 'value',
            width: 240,
            minWidth: 160,
            render: (value: string) => <Text code>{value}</Text>,
          },
          {
            title: '批次',
            dataIndex: 'batchId',
            key: 'batchId',
            width: 180,
            minWidth: 130,
            render: (value?: string) => <TableCellText value={value || '—'} />,
          },
          {
            title: '状态',
            dataIndex: 'status',
            key: 'status',
            width: 110,
            minWidth: 88,
            render: (value: string) => (
              <StatusTag
                value={mapAssetStatusTone(value)}
                label={labelOf(IDENTIFIER_STATUS_LABELS, value)}
              />
            ),
          },
          {
            ...tableColumnPresets.action,
            render: (_: unknown, r: { id: string; value?: string; status: string }) =>
              r.status !== 'voided' ? (
                <TableRowActionMenu
                  targetLabel={r.value || r.id}
                  items={[
                    {
                      key: 'void',
                      icon: <AnimatedIcon name="trash-2" />,
                      label: '作废标签',
                      danger: true,
                      onClick: () => {
                        Modal.confirm({
                          title: '作废该标签？',
                          okButtonProps: { danger: true },
                          onOk: () =>
                            mutations.voidIdentifier.mutateAsync({
                              id: r.id,
                              reason: 'manual_void',
                            }),
                        })
                      },
                    },
                  ]}
                />
              ) : null,
          },
        ]}
        dataSource={filteredStock}
        loading={stockQuery.isLoading}
      />

      <SplitInspector
        open={importOpen}
        width={480}
        title="导入预编码标签库"
        onClose={() => setImportOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setImportOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.importIdentifierStock.isPending}
              icon={<AnimatedIcon name="upload" />}
              onClick={() => void handleImport()}
            >
              确认导入
            </Button>
          </Space>
        }
      >
        <div className="soha-asset-inspector-stack">
          <Text type="secondary">
            每行一条记录，格式为 `类型,编码[,可视编号]`。支持类型：`qrcode`、`barcode`、`rfid_epc`、`nfc_uid`。
          </Text>
          <Input.TextArea
            rows={10}
            placeholder={'qrcode,A7K2P9,SOHA-000001\nrfid_epc,300833B2DDD9014000000001,SOHA-000002'}
            value={stockText}
            onChange={(e) => setStockText(e.target.value)}
          />
        </div>
      </SplitInspector>
    </div>
  )
}
