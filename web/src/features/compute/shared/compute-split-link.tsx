import { useCallback, useContext, useMemo, type MouseEvent, type ReactNode } from 'react'
import { Button, Tooltip } from 'antd'
import { Link, UNSAFE_LocationContext, useNavigate } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { useSplitInspectorContext } from '@/components/split-card-drawer'
import { TableCellLink } from '@/components/table-cell-content'
import { localeText, useI18n } from '@/i18n'
import {
  armComputeSplitDetail,
  normalizeSplitPathname,
  useSplitDetailStore,
} from '@/stores/platform-split-detail-store'
import './compute-foundation.css'

export interface ComputeSplitLinkProps {
  to: string
  label?: ReactNode
  children?: ReactNode
  variant?: 'link' | 'table-cell'
  className?: string
  title?: string
  onClick?: (event: MouseEvent<HTMLElement>) => void
}

/** Link that arms Compute Pane-4 split detail navigation on plain left-click. */
export function ComputeSplitLink({
  to,
  label,
  children,
  variant = 'link',
  className,
  title,
  onClick,
}: ComputeSplitLinkProps) {
  const currentPathname = useContext(UNSAFE_LocationContext)?.location?.pathname ?? null
  const navigate = useNavigate()
  const content = label ?? children ?? to

  const handleCellClick = useCallback(
    (event: MouseEvent<HTMLElement>) => {
      armComputeSplitDetail(to, event, currentPathname)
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
      className={className}
      onClick={(event) => {
        armComputeSplitDetail(to, event, currentPathname)
        onClick?.(event)
      }}
    >
      {content}
    </Link>
  )
}

/** Return active Pane-4 resource ID and match predicate for a Compute list route. */
export function useComputeSplitSelection(basePathname?: string) {
  const routerPathname = useContext(UNSAFE_LocationContext)?.location?.pathname ?? null
  const splitDomain = useSplitDetailStore((state) => state.domain)
  const splitBackgroundPathname = useSplitDetailStore((state) => state.background?.pathname ?? null)
  const splitDetailPathname = useSplitDetailStore((state) => state.detailPathname)

  const resolvedBasePathname = basePathname ?? splitBackgroundPathname ?? routerPathname

  const activeResourceId = useMemo(() => {
    if (splitDomain !== 'compute' || !resolvedBasePathname || !splitDetailPathname) {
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

export interface ComputeInteractivePaneBarProps {
  hint?: ReactNode
  extra?: ReactNode
  className?: string
}

/** Action bar inside VNC/SSH/Logs/Terminal tabs offering 56% widen and full-page promotion. */
export function ComputeInteractivePaneBar({
  hint,
  extra,
  className,
}: ComputeInteractivePaneBarProps) {
  const { localeCode } = useI18n()
  const { inSplitInspector, isWide, toggleWide, openFull } = useSplitInspectorContext()

  if (!inSplitInspector) return null

  const wideLabel = isWide
    ? localeText(localeCode, '恢复默认宽度', 'Default width')
    : localeText(localeCode, '加宽至 56%', 'Widen to 56%')
  const fullLabel = localeText(localeCode, '打开完整页', 'Open full page')

  return (
    <div
      className={['soha-compute-interactive-bar', className].filter(Boolean).join(' ')}
      role="region"
      aria-label={localeText(localeCode, '分栏交互视图控制', 'Split pane view controls')}
    >
      {hint ? <span className="soha-compute-interactive-bar__hint">{hint}</span> : null}
      <div className="soha-compute-interactive-bar__actions">
        {extra}
        <Tooltip title={wideLabel}>
          <Button
            size="small"
            icon={isWide ? <AnimatedIcon name="minimize-2" /> : <AnimatedIcon name="maximize-2" />}
            aria-pressed={isWide}
            onClick={toggleWide}
          >
            {wideLabel}
          </Button>
        </Tooltip>
        {openFull ? (
          <Tooltip title={fullLabel}>
            <Button size="small" icon={<AnimatedIcon name="maximize" />} onClick={openFull}>
              {fullLabel}
            </Button>
          </Tooltip>
        ) : null}
      </div>
    </div>
  )
}
