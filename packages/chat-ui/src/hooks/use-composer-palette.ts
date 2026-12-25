import { useEffect, useMemo, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react'
import { extractMentionQuery, extractSlashQuery, filterSlashCommands } from '../policy'
import type { ChatMentionTarget, ChatSlashCommand } from '../types'

export function useComposerPalette({
  draft,
  disabled,
  mentionEnabled,
  mentionTargets,
  slashCommands,
  mentionMatcher = extractMentionQuery,
  slashMatcher = extractSlashQuery,
  onPickMention,
  onExecuteSlash,
}: {
  draft: string
  disabled: boolean
  mentionEnabled: boolean
  mentionTargets: readonly ChatMentionTarget[]
  slashCommands: readonly ChatSlashCommand[]
  mentionMatcher?: (draft: string) => string | null
  slashMatcher?: (draft: string) => string | null
  onPickMention: (target: ChatMentionTarget) => void
  onExecuteSlash: (command: ChatSlashCommand) => void
}) {
  const mentionQuery = !disabled && mentionEnabled ? mentionMatcher(draft) : null
  const slashQuery = !disabled && mentionQuery === null ? slashMatcher(draft) : null
  const mentionActive = mentionQuery !== null
  const slashActive = slashQuery !== null

  const mentionMatches = useMemo(() => {
    if (!mentionActive) return []
    const needle = (mentionQuery ?? '').trim().toLowerCase()
    return mentionTargets
      .filter((item) => {
        if (!needle) return true
        return (
          item.name.toLowerCase().includes(needle) ||
          (item.intro ? item.intro.toLowerCase().includes(needle) : false) ||
          (item.topics?.some((topic) => topic.toLowerCase().includes(needle)) ?? false)
        )
      })
      .slice(0, 6)
  }, [mentionActive, mentionQuery, mentionTargets])

  const slashItems = useMemo(
    () => (slashActive ? filterSlashCommands(slashQuery, slashCommands) : []),
    [slashActive, slashCommands, slashQuery],
  )

  const itemsCount = mentionActive ? mentionMatches.length : slashActive ? slashItems.length : 0
  const [activeIndex, setActiveIndex] = useState(0)
  const [dismissedKey, setDismissedKey] = useState<string | null>(null)
  const currentTriggerKey = mentionActive
    ? `@${mentionQuery}`
    : slashActive
      ? `/${slashQuery}`
      : null

  useEffect(() => {
    setActiveIndex(0)
  }, [currentTriggerKey])

  useEffect(() => {
    if (dismissedKey && dismissedKey !== currentTriggerKey) {
      setDismissedKey(null)
    }
  }, [currentTriggerKey, dismissedKey])

  const isOpen =
    Boolean(currentTriggerKey) &&
    dismissedKey !== currentTriggerKey &&
    ((mentionActive && mentionMatches.length > 0) || (slashActive && slashItems.length > 0))

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLTextAreaElement>): boolean => {
    if (!isOpen || itemsCount === 0) return false
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      setActiveIndex((idx) => (idx + 1) % itemsCount)
      return true
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault()
      setActiveIndex((idx) => (idx - 1 + itemsCount) % itemsCount)
      return true
    }
    if (event.key === 'Escape') {
      event.preventDefault()
      setDismissedKey(currentTriggerKey)
      return true
    }
    if (event.key === 'Enter' || event.key === 'Tab') {
      event.preventDefault()
      const safeIdx = activeIndex % itemsCount
      if (mentionActive && mentionMatches[safeIdx]) {
        onPickMention(mentionMatches[safeIdx])
        return true
      }
      if (slashActive && slashItems[safeIdx]) {
        onExecuteSlash(slashItems[safeIdx])
        return true
      }
    }
    return false
  }

  return {
    isOpen,
    mode: mentionActive ? ('mention' as const) : ('slash' as const),
    mentionQuery,
    slashQuery,
    mentionMatches,
    slashItems,
    activeIndex: itemsCount > 0 ? activeIndex % itemsCount : 0,
    setActiveIndex,
    dismiss: () => setDismissedKey(currentTriggerKey),
    handleKeyDown,
  }
}
