import { AnimatedIcon } from '@/components/animated-icon'
import { Button } from 'antd'
import './cursor-pager.css'

export interface CursorPagerProps {
  pageNumber: number
  hasPrev: boolean
  hasNext: boolean
  loading?: boolean
  ariaLabel: string
  prevLabel?: string
  nextLabel?: string
  pageLabel?: string
  onPrev: () => void
  onNext: () => void
  className?: string
}

export function CursorPager({
  pageNumber,
  hasPrev,
  hasNext,
  loading = false,
  ariaLabel,
  prevLabel = '上一页',
  nextLabel = '下一页',
  pageLabel,
  onPrev,
  onNext,
  className,
}: CursorPagerProps) {
  if (!hasPrev && !hasNext) return null

  return (
    <nav
      className={className ? `soha-cursor-pager ${className}` : 'soha-cursor-pager'}
      aria-label={ariaLabel}
    >
      <Button
        type="text"
        className="soha-cursor-pager__btn"
        aria-label={prevLabel}
        icon={<AnimatedIcon name="chevron-left" />}
        disabled={!hasPrev || loading}
        onClick={onPrev}
      />
      <span
        className="soha-cursor-pager__page"
        aria-current="page"
        aria-label={pageLabel ?? `第 ${pageNumber} 页`}
      >
        {pageNumber}
      </span>
      <Button
        type="text"
        className="soha-cursor-pager__btn"
        aria-label={nextLabel}
        icon={<AnimatedIcon name="chevron-right" />}
        disabled={!hasNext || loading}
        loading={loading}
        onClick={onNext}
      />
    </nav>
  )
}
