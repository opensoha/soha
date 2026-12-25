import { useCallback, useEffect, useRef, useState } from 'react'

const PIN_THRESHOLD_PX = 72

export function useSmartScroll({
  sessionId,
  messageCount,
  liveText,
  disabled = false,
}: {
  sessionId: string
  messageCount: number
  liveText: string
  disabled?: boolean
}) {
  const scrollContainerRef = useRef<HTMLDivElement>(null)
  const bottomSentinelRef = useRef<HTMLDivElement>(null)
  const isPinnedRef = useRef(true)
  const savedScrollTopRef = useRef<number | null>(null)
  const prevStateRef = useRef({ sessionId, messageCount, liveText })
  const [isPinned, setIsPinned] = useState(true)
  const [hasNewContent, setHasNewContent] = useState(false)

  const handleScroll = useCallback(() => {
    const el = scrollContainerRef.current
    if (!el) return
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight
    const pinned = distanceFromBottom <= PIN_THRESHOLD_PX
    isPinnedRef.current = pinned
    setIsPinned(pinned)
    if (pinned) {
      setHasNewContent(false)
    }
  }, [])

  const scrollToBottom = useCallback((behavior: ScrollBehavior = 'auto') => {
    isPinnedRef.current = true
    setIsPinned(true)
    setHasNewContent(false)
    const el = scrollContainerRef.current
    if (el && typeof el.scrollTo === 'function') {
      el.scrollTo({ top: el.scrollHeight, behavior })
    }
    bottomSentinelRef.current?.scrollIntoView?.({ block: 'end', behavior })
  }, [])

  const saveScrollPosition = useCallback(() => {
    savedScrollTopRef.current = scrollContainerRef.current?.scrollTop ?? null
  }, [])

  const restoreScrollPosition = useCallback(() => {
    const saved = savedScrollTopRef.current
    if (saved === null) return
    savedScrollTopRef.current = null
    window.requestAnimationFrame(() => {
      if (scrollContainerRef.current) {
        scrollContainerRef.current.scrollTop = saved
      }
    })
  }, [])

  useEffect(() => {
    isPinnedRef.current = true
    setIsPinned(true)
    setHasNewContent(false)
    prevStateRef.current = { sessionId, messageCount, liveText }
    if (!disabled) {
      bottomSentinelRef.current?.scrollIntoView?.({ block: 'end' })
    }
    // Only reset scroll pin when switching sessions
  }, [sessionId, disabled])

  useEffect(() => {
    const prev = prevStateRef.current
    const grew =
      prev.sessionId === sessionId &&
      (messageCount > prev.messageCount ||
        (liveText.length > 0 && liveText !== prev.liveText))
    prevStateRef.current = { sessionId, messageCount, liveText }

    if (disabled) return
    if (isPinnedRef.current) {
      bottomSentinelRef.current?.scrollIntoView?.({ block: 'end' })
      setHasNewContent(false)
    } else if (grew) {
      setHasNewContent(true)
    }
  }, [disabled, liveText, messageCount, sessionId])

  return {
    scrollContainerRef,
    bottomSentinelRef,
    isPinned,
    hasNewContent,
    handleScroll,
    scrollToBottom,
    saveScrollPosition,
    restoreScrollPosition,
  }
}
