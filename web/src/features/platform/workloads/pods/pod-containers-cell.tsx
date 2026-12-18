import { Popover } from 'antd'
import { memo, useEffect, useRef, useState } from 'react'
import { useDeferredOverlay } from '@/components/use-deferred-overlay'
import type { PodContainerStatus } from './types'
import { containerLabel, containerTone } from './container-status'

export const PodContainersCell = memo(function PodContainersCell({
  statuses,
  readyContainers,
  zh,
}: {
  statuses?: PodContainerStatus[]
  readyContainers: string
  zh: boolean
}) {
  const {
    triggerRef: buttonRef,
    activated,
    open,
    setOpen,
    activate,
    activateOnHover,
    cancelHover,
  } = useDeferredOverlay<HTMLButtonElement>()
  const detailRef = useRef<HTMLDivElement>(null)
  const focusFrame = useRef(0)
  const [hiddenByResize, setHiddenByResize] = useState(false)
  useEffect(
    () => () => {
      cancelAnimationFrame(focusFrame.current)
    },
    [],
  )
  useEffect(() => {
    if (!activated) return
    const handleResize = () => {
      cancelAnimationFrame(focusFrame.current)
      setHiddenByResize(true)
      setOpen(false)
    }
    window.addEventListener('resize', handleResize)
    return () => window.removeEventListener('resize', handleResize)
  }, [activated, setOpen])
  const closeDetails = () => {
    cancelAnimationFrame(focusFrame.current)
    setOpen(false)
  }
  const label = zh ? '容器状态' : 'Container states'
  const summary = `${zh ? '常规容器就绪' : 'App containers ready'} ${readyContainers || '—'}`
  const details = (
    <div
      ref={detailRef}
      className="soha-pod-container-details"
      role="region"
      aria-label={label}
      tabIndex={0}
      onKeyDown={(event) => {
        if (event.key !== 'Escape') return
        event.preventDefault()
        event.stopPropagation()
        closeDetails()
        buttonRef.current?.focus()
      }}
    >
      <div>{summary}</div>
      {statuses?.length ? (
        statuses.map((status) => (
          <div key={status.name} className="soha-pod-container-detail">
            <span className={`soha-pod-container-square is-${containerTone(status)}`} aria-hidden />
            <span>{containerLabel(status, zh)}</span>
          </div>
        ))
      ) : (
        <div>{zh ? '当前后端未提供逐容器状态' : 'Per-container states were not provided'}</div>
      )}
    </div>
  )
  const trigger = (
    <button
      ref={buttonRef}
      type="button"
      className="soha-pod-container-cell"
      aria-label={`${label}：${summary}；${statuses?.length ? statuses.map((status) => containerLabel(status, zh)).join('；') : zh ? '逐容器状态未知' : 'Per-container states unknown'}`}
      aria-expanded={open}
      onMouseEnter={activated ? undefined : activateOnHover}
      onMouseLeave={activated ? undefined : cancelHover}
      onClick={activated ? undefined : activate}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.preventDefault()
          closeDetails()
          return
        }
        if (!['Enter', ' '].includes(event.key)) return
        event.preventDefault()
        setHiddenByResize(false)
        activate()
        cancelAnimationFrame(focusFrame.current)
        focusFrame.current = requestAnimationFrame(() => {
          if (document.activeElement === buttonRef.current) detailRef.current?.focus()
        })
      }}
    >
      {statuses?.length ? (
        statuses
          .slice(0, 6)
          .map((status) => (
            <span
              key={status.name}
              className={`soha-pod-container-square is-${containerTone(status)}`}
              aria-hidden
            />
          ))
      ) : (
        <span className="soha-pod-container-square is-unknown" aria-hidden />
      )}
      {(statuses?.length ?? 0) > 6 ? (
        <span className="soha-pod-container-overflow" aria-hidden>
          …
        </span>
      ) : null}
    </button>
  )
  if (!activated) return trigger
  return (
    <Popover
      open={open}
      onOpenChange={(nextOpen) => {
        if (nextOpen) setHiddenByResize(false)
        else cancelAnimationFrame(focusFrame.current)
        setOpen(nextOpen)
      }}
      trigger={['hover', 'click']}
      motion={hiddenByResize ? { motionName: '' } : undefined}
      styles={{
        root: {
          maxWidth: 'calc(100vw - 16px)',
          ...(hiddenByResize && !open ? { display: 'none' } : undefined),
        },
      }}
      content={details}
    >
      {trigger}
    </Popover>
  )
})
