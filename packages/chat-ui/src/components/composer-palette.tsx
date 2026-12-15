import { useChatStrings } from '../host-context'
import { RobotIcon, ToolIcon } from '../icons'
import type { ChatMentionTarget, ChatSlashCommand } from '../types'

export function ComposerPalette({
  isOpen,
  mode,
  mentionMatches,
  slashItems,
  activeIndex,
  onHoverIndex,
  onPickMention,
  onExecuteSlash,
}: {
  isOpen: boolean
  mode: 'mention' | 'slash'
  mentionMatches: readonly ChatMentionTarget[]
  slashItems: readonly ChatSlashCommand[]
  activeIndex: number
  onHoverIndex: (index: number) => void
  onPickMention: (target: ChatMentionTarget) => void
  onExecuteSlash: (command: ChatSlashCommand) => void
}) {
  const strings = useChatStrings()
  if (!isOpen) return null

  if (mode === 'mention') {
    return (
      <div
        aria-label={strings.mentionHeading}
        className="soha-chat-palette assistant-mention-popover soha-chat-glass"
        role="listbox"
      >
        <div className="soha-chat-palette-heading">{strings.mentionHeading}</div>
        {mentionMatches.map((colleague, index) => {
          const selected = index === activeIndex
          return (
            <button
              aria-selected={selected}
              className={`soha-chat-palette-item${selected ? ' is-active' : ''}`}
              key={colleague.ownerId}
              onClick={() => onPickMention(colleague)}
              onMouseEnter={() => onHoverIndex(index)}
              role="option"
              type="button"
            >
              <span className="soha-chat-palette-icon">
                <RobotIcon size={14} />
              </span>
              <span className="soha-chat-palette-meta">
                <strong>@{colleague.name}</strong>
                {colleague.intro ? <small>{colleague.intro}</small> : null}
              </span>
              <span className="soha-chat-palette-action">{strings.mentionAskAction}</span>
            </button>
          )
        })}
      </div>
    )
  }

  return (
    <div
      aria-label={strings.slashHeading}
      className="soha-chat-palette assistant-mention-popover soha-chat-glass"
      role="listbox"
    >
      <div className="soha-chat-palette-heading">{strings.slashHeading}</div>
      {slashItems.map((item, index) => {
        const selected = index === activeIndex
        return (
          <button
            aria-selected={selected}
            className={`soha-chat-palette-item${selected ? ' is-active' : ''}`}
            key={item.id}
            onClick={() => onExecuteSlash(item)}
            onMouseEnter={() => onHoverIndex(index)}
            role="option"
            type="button"
          >
            <span className="soha-chat-palette-icon">{item.icon ?? <ToolIcon size={14} />}</span>
            <span className="soha-chat-palette-meta">
              <strong>{item.label}</strong>
              {item.description ? <small>{item.description}</small> : null}
            </span>
            <span className="soha-chat-palette-cmd">{item.command}</span>
          </button>
        )
      })}
    </div>
  )
}
