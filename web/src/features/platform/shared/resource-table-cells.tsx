import { memo, useCallback, type MouseEvent } from 'react'
import { StatusTag } from '@/components/status-tag'
import { TableCellLink } from '@/components/table-cell-content'
import { armPlatformSplitDetail } from '@/stores/platform-split-detail-store'
import { NamespaceScopeTag } from './namespace-scope-tag'

export const ResourceNameLink = memo(function ResourceNameLink({
  name,
  to,
  onNavigate,
}: {
  name: string
  to: string
  onNavigate: (path: string) => void
}) {
  const open = useCallback(
    (event: MouseEvent<HTMLElement>) => {
      armPlatformSplitDetail(to, event)
      onNavigate(to)
    },
    [onNavigate, to],
  )
  return <TableCellLink label={name} onClick={open} />
})

export const ResourceStatusCell = memo(StatusTag)
export const ResourceNamespaceCell = memo(NamespaceScopeTag)
