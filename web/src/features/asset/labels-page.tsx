import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Input, message, Modal, Typography } from 'antd'
import { AdminTable } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { tableColumnPresets } from '@/utils/table-columns'
import { IDENTIFIER_KIND_LABELS, IDENTIFIER_STATUS_LABELS, labelOf, mapAssetStatusTone } from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import './asset.css'

const { Text } = Typography

export function AssetLabelsPage() {
  const [search, setSearch] = useState('')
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

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-labels-page">
      <WorkbenchListToolbar
        search={{
          value: search,
          onChange: setSearch,
          placeholder: '搜索标签编码、批次或类型',
          ariaLabel: '搜索标签库',
        }}
        summary={`共 ${filteredStock.length} 条`}
        onRefresh={() => void stockQuery.refetch()}
        refreshing={stockQuery.isFetching}
        refreshLabel="刷新标签库"
      />

      <div className="soha-asset-stock-import">
        <Input.TextArea
          className="soha-asset-inline-form__grow"
          rows={2}
          placeholder="批量导入预编码标签（每行 format: qrcode,A7K2P9 或 rfid_epc,3008...）"
          value={stockText}
          onChange={(e) => setStockText(e.target.value)}
        />
        <Button
          type="primary"
          icon={<AnimatedIcon name="upload" />}
          onClick={async () => {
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
            message.success(`已导入 ${res.created} 条标签`)
          }}
        >
          导入标签库
        </Button>
      </div>

      <AdminTable
        rowKey="id"
        shellClassName="soha-management-table-shell"
        columnSettingPlacement="header"
        columnSettingIconOnly
        localSorting
        viewportScroll
        columns={[
          {
            title: '类型',
            dataIndex: 'kind',
            key: 'kind',
            width: 120,
            render: (value: string) => (
              <MetadataTag label={labelOf(IDENTIFIER_KIND_LABELS, value)} tone="cyan" />
            ),
          },
          {
            title: '编码',
            dataIndex: 'value',
            key: 'value',
            render: (value: string) => <Text code>{value}</Text>,
          },
          {
            title: '批次',
            dataIndex: 'batchId',
            key: 'batchId',
            width: 180,
            render: (value?: string) => <TableCellText value={value || '—'} />,
          },
          {
            title: '状态',
            dataIndex: 'status',
            key: 'status',
            width: 110,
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
    </div>
  )
}
