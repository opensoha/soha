import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Card, Tooltip, type TableColumnsType } from 'antd'
import { Link } from 'react-router-dom'
import { AdminTable } from '@/components/admin-table'
import { ManagementTableToolbar, ManagementToolbarSearch } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { TableCellText } from '@/components/table-cell-content'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { accessControlQueries } from '../shared/queries'
import { accessControlScopeFromSelection } from '../shared/scope'
import { splitAccessControlRoleRef } from '../shared/relationships'
import type { AccessControlBindingRecord } from '../shared/types'
import { AnimatedIcon } from '@/components/animated-icon'

function BindingSection({
  name,
  clusterId,
  kind,
}: {
  name: string
  clusterId: string
  kind: 'rolebindings' | 'clusterrolebindings'
}) {
  const zh = useI18n().localeCode === 'zh_CN'
  const permissions = readableQueryData(usePermissionSnapshot())?.data
  const cluster = kind === 'clusterrolebindings'
  const permission = cluster ? 'cluster-role-bindings' : 'role-bindings'
  const canRead = hasPermission(permissions, `platform.access-control.${permission}.view`)
  const options = accessControlQueries.list<AccessControlBindingRecord>(
    kind,
    accessControlScopeFromSelection(kind, clusterId, null),
  )
  const result = useQuery({
    ...options,
    enabled: canRead && Boolean(name) && options.enabled,
  })
  const returnedRows = canRead ? readableQueryData(result) : undefined
  const rows = returnedRows?.filter((row) => {
    const ref = splitAccessControlRoleRef(row.roleRef)
    return ref?.kind === 'ClusterRole' && ref.name === name
  })
  const [search, setSearch] = useState('')
  useEffect(() => setSearch(''), [name, clusterId])
  const query = search.trim().toLocaleLowerCase()
  const shown = (rows ?? []).filter((row) =>
    [row.name, row.namespace, row.roleRef].some((value) =>
      value?.toLocaleLowerCase().includes(query),
    ),
  )
  const link = (
    resource: string,
    target: string,
    ns: string | undefined,
    allowed: boolean,
    label = target,
  ) =>
    allowed && clusterId && ((resource !== 'roles' && resource !== 'rolebindings') || ns) ? (
      <Link
        to={`/platform-access-control/${resource}/${encodeURIComponent(target)}?${new URLSearchParams({ clusterId, ...(ns ? { namespace: ns } : {}) })}`}
      >
        <TableCellText value={label} />
      </Link>
    ) : (
      <TableCellText value={label} />
    )
  const columns: TableColumnsType<AccessControlBindingRecord> = [
    {
      title: zh ? '名称' : 'Name',
      dataIndex: 'name',
      width: 260,
      render: (value: string, row) =>
        link(kind, value, cluster ? undefined : row.namespace, canRead),
    },
    ...(!cluster
      ? [
          {
            title: 'Namespace',
            dataIndex: 'namespace',
            width: 180,
            render: (value: string) => <TableCellText value={value} />,
          },
        ]
      : []),
    {
      title: 'RoleRef',
      dataIndex: 'roleRef',
      width: 280,
      render: (value: string) => {
        const ref = splitAccessControlRoleRef(value)
        if (!ref || ref.kind !== 'ClusterRole') return <TableCellText value={value} />
        return link(
          'clusterroles',
          ref.name,
          undefined,
          hasPermission(permissions, 'platform.access-control.cluster-roles.view'),
          value,
        )
      },
    },
  ]
  const label = cluster ? 'ClusterRoleBindings' : 'RoleBindings'
  return (
    <Card
      className="soha-detail-card"
      title={
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
          {label}
          <Tooltip
            trigger={['hover', 'focus', 'click']}
            title={
              zh
                ? '从当前有权读取的绑定列表中按 ClusterRole 类型和名称精确匹配。RoleBinding 仅在其所在命名空间授予权限；ClusterRoleBinding 为集群级绑定。数量仅反映当前返回范围，权限过滤或读取失败可能限制覆盖范围，不能据此推断完整有效权限。'
                : 'Matches the exact ClusterRole kind and name within authorized returned binding lists. RoleBindings grant access only in the binding namespace; ClusterRoleBindings are cluster scoped. Counts reflect returned coverage only; permission filtering or read failures can limit coverage and do not establish complete effective access.'
            }
          >
            <Button
              type="text"
              size="small"
              icon={<AnimatedIcon name="circle-help" />}
              aria-label={zh ? '绑定范围说明' : 'Binding scope information'}
            />
          </Tooltip>
        </span>
      }
      extra={
        rows
          ? zh
            ? `显示 ${shown.length} / 当前返回范围内引用 ${rows.length} 条`
            : `${shown.length} shown / ${rows.length} references in returned scope`
          : zh
            ? '数量未知'
            : 'Count unknown'
      }
    >
      <ReadFeedback canRead={canRead} query={result} label={label} />
      {canRead && (
        <>
          <div style={{ marginBottom: 16 }}>
            <ManagementTableToolbar>
              <ManagementToolbarSearch
                aria-label={zh ? '搜索当前返回的绑定' : 'Search returned bindings'}
                placeholder={
                  zh ? '搜索名称、Namespace、RoleRef' : 'Search name, namespace, roleRef'
                }
                value={search}
                onChange={setSearch}
              />
            </ManagementTableToolbar>
          </div>
          <AdminTable
            columns={columns}
            dataSource={shown}
            rowKey={(row) => `${row.namespace ?? ''}/${row.name}`}
            pagination={false}
            enableColumnSelection={false}
            tableSize="small"
            loading={result.isLoading}
            scroll={{ x: cluster ? 540 : 720 }}
            empty={
              rows === undefined
                ? zh
                  ? result.isError
                    ? '读取失败，结果未知'
                    : '尚无可用结果'
                  : result.isError
                    ? 'Read failed; results unknown'
                    : 'No available results'
                : query
                  ? zh
                    ? '当前返回范围内无匹配绑定'
                    : 'No matches in returned scope'
                  : zh
                    ? '当前未返回绑定'
                    : 'No bindings returned'
            }
          />
        </>
      )}
    </Card>
  )
}
export function ClusterRoleBindings(props: { name: string; clusterId: string }) {
  return (
    <div style={{ display: 'grid', gap: 16 }}>
      <BindingSection {...props} kind="rolebindings" />
      <BindingSection {...props} kind="clusterrolebindings" />
    </div>
  )
}
