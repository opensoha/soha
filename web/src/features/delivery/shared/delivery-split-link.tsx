import { useCallback, useContext, useMemo, type MouseEvent, type ReactNode } from 'react'
import { Link, UNSAFE_LocationContext, useNavigate } from 'react-router-dom'
import { TableCellLink } from '@/components/table-cell-content'
import {
  armDeliverySplitDetail,
  normalizeSplitPathname,
  useSplitDetailStore,
} from '@/stores/platform-split-detail-store'

export interface DeliverySplitLinkProps {
  to: string
  label?: ReactNode
  children?: ReactNode
  variant?: 'link' | 'table-cell'
  className?: string
  title?: string
  ariaLabel?: string
  onClick?: (event: MouseEvent<HTMLElement>) => void
}

/** Link that arms Delivery Pane-4 split detail navigation on plain left-click. */
export function DeliverySplitLink({
  to,
  label,
  children,
  variant = 'link',
  className,
  title,
  ariaLabel,
  onClick,
}: DeliverySplitLinkProps) {
  const currentPathname = useContext(UNSAFE_LocationContext)?.location?.pathname ?? null
  const navigate = useNavigate()
  const content = label ?? children ?? to

  const handleCellClick = useCallback(
    (event: MouseEvent<HTMLElement>) => {
      armDeliverySplitDetail(to, event, currentPathname)
      onClick?.(event)
      if (
        !event.defaultPrevented &&
        !event.metaKey &&
        !event.ctrlKey &&
        !event.shiftKey &&
        !event.altKey
      ) {
        navigate(to)
      }
    },
    [currentPathname, navigate, onClick, to],
  )

  if (variant === 'table-cell') {
    const cellLabel =
      typeof content === 'string' || typeof content === 'number' ? String(content) : (title ?? to)
    return <TableCellLink label={cellLabel} onClick={handleCellClick} />
  }

  return (
    <Link
      to={to}
      title={title}
      aria-label={ariaLabel}
      className={className}
      onClick={(event) => {
        armDeliverySplitDetail(to, event, currentPathname)
        onClick?.(event)
      }}
    >
      {content}
    </Link>
  )
}

/** Return active Pane-4 resource ID and match predicate for a Delivery list route. */
export function useDeliverySplitSelection(basePathname?: string) {
  const routerPathname = useContext(UNSAFE_LocationContext)?.location?.pathname ?? null
  const splitDomain = useSplitDetailStore((state) => state.domain)
  const splitBackgroundPathname = useSplitDetailStore((state) => state.background?.pathname ?? null)
  const splitDetailPathname = useSplitDetailStore((state) => state.detailPathname)

  const resolvedBasePathname = basePathname ?? splitBackgroundPathname ?? routerPathname

  const activeResourceId = useMemo(() => {
    if (splitDomain !== 'delivery' || !resolvedBasePathname || !splitDetailPathname) {
      return null
    }
    const normalizedBase = normalizeSplitPathname(resolvedBasePathname).replace(/\/+$/, '')
    const normalizedDetail = normalizeSplitPathname(splitDetailPathname)
    if (!normalizedDetail.startsWith(`${normalizedBase}/`)) {
      return null
    }
    const segment = normalizedDetail
      .slice(normalizedBase.length + 1)
      .split('/')[0]
      ?.trim()
    return segment || null
  }, [resolvedBasePathname, splitDetailPathname, splitDomain])

  const isResourceSelected = useCallback(
    (id?: string | null) => Boolean(id && activeResourceId && id === activeResourceId),
    [activeResourceId],
  )

  return {
    isSplitOpen: activeResourceId !== null,
    activeResourceId,
    isResourceSelected,
  }
}
