import type { ReactNode } from 'react'
import { useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { UNSAFE_LocationContext } from 'react-router-dom'
import { AdminTable, type AdminTableProps } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { useI18n } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import {
  normalizeSplitPathname,
  usePlatformSplitDetailStore,
} from '@/stores/platform-split-detail-store'
import { NamespaceScopeTag } from './namespace-scope-tag'
import { useOptionalResourceNamespaceContext } from './use-resource-namespaces'
import { useResourceListViewport } from './use-resource-list-viewport'
import { kubernetesTableIcons } from '../resource-icons'
import '../platform-shared.css'

type Column = AdminTableProps['columns'][number]
const columnId = (column: Column, index: number) =>
  String(
    column.key ??
      (Array.isArray(column.dataIndex) ? column.dataIndex.join('.') : column.dataIndex) ??
      index,
  )
const isAction = (column: Column) =>
  ['actions', '__actions'].includes(String(column.key ?? column.dataIndex))

export function resourceColumnWidths(columns: Column[], rows: Record<string, unknown>[]) {
  const primary = columns.findIndex((column) => !isAction(column))
  return Object.fromEntries(
    columns.map((column, index) => {
      const field = column.dataIndex
      let width = typeof column.width === 'number' ? column.width : 168
      if (typeof field === 'string' && (index === primary || !column.minWidth)) {
        const longest = rows.reduce((length, row) => {
          const value = row[field]
          return typeof value === 'string' || typeof value === 'number'
            ? Math.max(length, String(value).length)
            : length
        }, 0)
        if (index === primary) width = Math.max(260, Math.min(360, longest * 7 + 32))
        else if (field === 'namespace') width = Math.max(112, Math.min(176, longest * 7 + 32))
        else if (/ip$/i.test(field)) width = Math.max(104, Math.min(288, longest * 7 + 32))
        else if (column.width === undefined) width = Math.max(96, Math.min(240, longest * 7 + 32))
      }
      return [columnId(column, index), width]
    }),
  )
}

export type KubernetesResourceTableProps = Omit<
  AdminTableProps,
  | 'pagination'
  | 'pageSize'
  | 'virtual'
  | 'viewportScroll'
  | 'columnLayoutKey'
  | 'tableRef'
  | 'selectCurrentPageOnly'
  | 'currentPageSelectionLabel'
  | 'defaultHiddenColumnKeys'
> & {
  resourceKey: string
  selectionToolbar?: ReactNode
  toolbarLeading?: ReactNode
  resourceLabel: string
  /** Complete readable scope, before client filtering; never a server page. */
  allRows: Record<string, any>[]
  filterKey?: string
  scopeMode?: 'namespace' | 'cluster' | 'global'
  hideNamespaceWhenScoped?: boolean
}

/** K8s full-collection browsing; request and mutation ownership stays with each resource. */
export function KubernetesResourceTable({
  resourceKey,
  selectionToolbar,
  toolbarLeading,
  resourceLabel,
  allRows,
  filterKey = '',
  scopeMode = 'namespace',
  hideNamespaceWhenScoped = false,
  columns,
  dataSource,
  rowKey,
  title,
  onChange,
  onScroll,
  onFitColumns,
  onResetColumns,
  rowSelection,
  rowClassName,
  className,
  scroll,
  ...props
}: KubernetesResourceTableProps) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const icon = kubernetesTableIcons.get(resourceKey)
  const userId = useAuthStore((state) => state.user?.userId)
  const { clusterId, namespace } = usePlatformScopeStore()
  const routerPathname = useContext(UNSAFE_LocationContext)?.location?.pathname ?? null
  const splitBackgroundPathname = usePlatformSplitDetailStore(
    (state) => state.background?.pathname ?? null,
  )
  const splitDetailPathname = usePlatformSplitDetailStore((state) => state.detailPathname)
  const splitDetailSearch = usePlatformSplitDetailStore((state) => state.detailSearch)
  const resourceNamespaceContext = useOptionalResourceNamespaceContext()
  const activeNamespaceKey =
    resourceNamespaceContext !== null ? resourceNamespaceContext.selectedKey : namespace
  const scope = JSON.stringify([
    resourceKey,
    scopeMode === 'global' ? null : clusterId,
    scopeMode === 'namespace' ? activeNamespaceKey : null,
    localeCode,
  ])
  const rows = allRows ?? dataSource
  const [fitted, setFitted] = useState(() => ({
    scope,
    initialized: rows.length > 0,
    widths: resourceColumnWidths(columns, rows),
    contentFit: false,
  }))
  const measured = useMemo(
    () =>
      fitted.scope !== scope || (!fitted.initialized && rows.length)
        ? resourceColumnWidths(columns, rows)
        : fitted.widths,
    [columns, rows, scope, fitted],
  )
  useEffect(() => {
    if (fitted.scope !== scope || (!fitted.initialized && rows.length))
      setFitted({ scope, initialized: rows.length > 0, widths: measured, contentFit: false })
  }, [scope, measured, rows.length, fitted.scope, fitted.initialized])
  const widths = fitted.scope === scope ? fitted.widths : measured
  const shellRef = useRef<HTMLDivElement>(null)
  const [available, setAvailable] = useState(1100)
  useEffect(() => {
    const element = shellRef.current
    if (!element) return
    const measure = () => setAvailable(element.clientWidth - 32)
    measure()
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure)
    observer?.observe(element)
    return () => observer?.disconnect()
  }, [])
  const activeColumns = useMemo(() => {
    const primary = columns.findIndex((column) => !isAction(column))
    return columns.map((column, index) => ({
      ...column,
      render:
        column.render ??
        (column.dataIndex === 'namespace'
          ? (value: string) => <NamespaceScopeTag namespace={value} />
          : undefined),
      key: columnId(column, index),
      ellipsis: column.ellipsis ?? (index === primary ? true : undefined),
      width:
        index === primary && !(fitted.scope === scope && fitted.contentFit)
          ? Math.max(260, Math.min(360, Math.round(available * 0.34)))
          : widths[columnId(column, index)],
      minWidth: column.minWidth ?? (index === primary ? 180 : 64),
      fixed:
        index === primary
          ? available >= 640
            ? 'left'
            : undefined
          : isAction(column) && available < 640 && widths[columnId(column, index)] > 64
            ? false
            : column.fixed,
    }))
  }, [columns, available, widths, fitted.scope, fitted.contentFit, scope])
  const viewport = useResourceListViewport(dataSource, rowKey, `${scope}/${filterKey}`)
  const count = dataSource.length
  const scopeReady = scopeMode === 'global' || Boolean(clusterId)
  const countLabel = !scopeReady
    ? zh
      ? '请选择集群'
      : 'Select a cluster'
    : props.loading && !rows.length
      ? zh
        ? `正在加载 ${resourceLabel}`
        : `Loading ${resourceLabel}`
      : props.error && !rows.length
        ? zh
          ? `${resourceLabel} 未加载`
          : `${resourceLabel} unavailable`
        : count === rows.length
          ? zh
            ? `${count} 个 ${resourceLabel}`
            : `${count} ${resourceLabel}`
          : zh
            ? `匹配 ${count} / 共 ${rows.length} 个 ${resourceLabel}`
            : `${count} matches / ${rows.length} ${resourceLabel}`
  const selectionLabel = zh
    ? `选择全部匹配的 ${count} 个 ${resourceLabel}`
    : `Select all ${count} matching ${resourceLabel}`
  const defaultHiddenColumns = useMemo(
    () =>
      hideNamespaceWhenScoped &&
      scopeMode === 'namespace' &&
      Boolean(activeNamespaceKey) &&
      !activeNamespaceKey?.includes(',')
        ? columns.flatMap((column, index) =>
            column.dataIndex === 'namespace' ? [columnId(column, index)] : [],
          )
        : [],
    [hideNamespaceWhenScoped, scopeMode, activeNamespaceKey, columns],
  )
  const tableSelection = useMemo(
    () =>
      rowSelection
        ? {
            ...rowSelection,
            getTitleCheckboxProps: () => ({
              ...rowSelection.getTitleCheckboxProps?.(),
              'aria-label': selectionLabel,
              title: selectionLabel,
            }),
          }
        : undefined,
    [rowSelection, selectionLabel],
  )
  const handleScroll = useCallback<NonNullable<AdminTableProps['onScroll']>>(
    (event) => {
      viewport.onScroll(event)
      onScroll?.(event)
    },
    [viewport.onScroll, onScroll],
  )
  const handleChange = useCallback<NonNullable<AdminTableProps['onChange']>>(
    (pagination, filters, sorter, extra) => {
      if (extra.action === 'sort' || extra.action === 'filter') viewport.resetPosition()
      onChange?.(pagination, filters, sorter, extra)
    },
    [viewport.resetPosition, onChange],
  )
  const inspectedTarget = useMemo(() => {
    if (
      !routerPathname ||
      !splitDetailPathname ||
      splitBackgroundPathname !== routerPathname ||
      !splitDetailPathname.startsWith(`${routerPathname}/`)
    ) {
      return null
    }
    const targetSegment = normalizeSplitPathname(
      splitDetailPathname.slice(routerPathname.length + 1).split('/')[0],
    )
    if (!targetSegment) return null
    const targetNamespace = new URLSearchParams(splitDetailSearch).get('namespace')?.trim() || null
    return { targetSegment, targetNamespace }
  }, [routerPathname, splitBackgroundPathname, splitDetailPathname, splitDetailSearch])

  const mergedRowClassName = useMemo(() => {
    if (!inspectedTarget) return rowClassName
    return (record: Record<string, any>, index: number, indent: number) => {
      const base =
        typeof rowClassName === 'function'
          ? rowClassName(record, index, indent)
          : (rowClassName ?? '')
      const matchesKey =
        record?.name === inspectedTarget.targetSegment ||
        record?.id === inspectedTarget.targetSegment
      const matchesNamespace =
        !inspectedTarget.targetNamespace ||
        !record?.namespace ||
        record.namespace === inspectedTarget.targetNamespace
      if (!matchesKey || !matchesNamespace) return base
      return [base, 'soha-table-row-inspected'].filter(Boolean).join(' ')
    }
  }, [inspectedTarget, rowClassName])

  return (
    <div ref={shellRef} className="soha-kubernetes-resource-list">
      <AdminTable
        {...props}
        className={['soha-kubernetes-resource-table', className].filter(Boolean).join(' ')}
        rowClassName={mergedRowClassName}
        title={
          <>
            {toolbarLeading}
            {title ?? (
              <span className="soha-kubernetes-resource-count" role="status" aria-live="polite">
                {icon ? <AnimatedIcon name={icon} /> : null}
                {countLabel}
              </span>
            )}
            {selectionToolbar}
          </>
        }
        columns={activeColumns}
        dataSource={dataSource}
        rowKey={rowKey}
        pagination={false}
        virtual
        viewportScroll
        columnLayoutKey={`${resourceKey}:${userId || 'session'}:${localeCode}`}
        autoFitColumns={!(fitted.scope === scope && fitted.contentFit)}
        defaultHiddenColumnKeys={defaultHiddenColumns}
        onFitColumns={() => {
          onFitColumns?.()
          setFitted({
            scope,
            initialized: rows.length > 0,
            widths: resourceColumnWidths(columns, rows),
            contentFit: true,
          })
        }}
        onResetColumns={() => {
          onResetColumns?.()
          setFitted({
            scope,
            initialized: rows.length > 0,
            widths: resourceColumnWidths(columns, rows),
            contentFit: false,
          })
        }}
        tableRef={viewport.tableRef}
        scroll={{ ...scroll, x: undefined, scrollToFirstRowOnChange: false }}
        onScroll={handleScroll}
        onChange={handleChange}
        rowSelection={tableSelection}
      />
    </div>
  )
}
