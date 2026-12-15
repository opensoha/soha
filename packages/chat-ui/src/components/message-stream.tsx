import type { ReactNode } from 'react'
import { useChatStrings } from '../host-context'
import type { useSmartScroll } from '../hooks/use-smart-scroll'
import { ArrowDownIcon, SpinnerIcon } from '../icons'
import type { ChatStarterPrompt, ChatSurfaceMode } from '../types'
import { ChatMarkdown } from './chat-markdown'

export function ChatMessageStream({
  mode,
  loading = false,
  error = false,
  onRetry,
  empty = false,
  isHeroEmpty = false,
  welcomeIcon,
  welcomeTitle,
  welcomeDescription,
  heroComposerSlot,
  starters = [],
  onSelectStarter,
  children,
  streaming = false,
  streamingAuthorLabel,
  streamingAuthorAvatar,
  liveText = '',
  streamingTimelineNode,
  trailingNode,
  smartScroll,
  anchorBanner,
}: {
  mode: ChatSurfaceMode
  loading?: boolean
  error?: boolean
  onRetry?: () => void
  empty?: boolean
  isHeroEmpty?: boolean
  welcomeIcon?: ReactNode
  welcomeTitle?: string
  welcomeDescription?: string
  heroComposerSlot?: ReactNode
  starters?: readonly ChatStarterPrompt[]
  onSelectStarter?: (starter: ChatStarterPrompt) => void
  children?: ReactNode
  streaming?: boolean
  streamingAuthorLabel?: string
  streamingAuthorAvatar?: ReactNode
  liveText?: string
  streamingTimelineNode?: ReactNode
  trailingNode?: ReactNode
  smartScroll: ReturnType<typeof useSmartScroll>
  anchorBanner?: ReactNode
}) {
  const strings = useChatStrings()
  const isChat = mode === 'chat'
  const resolvedTitle =
    welcomeTitle ?? (isChat ? strings.welcomeTitleChat : strings.welcomeTitleHeya)
  const resolvedDesc = welcomeDescription ?? strings.emptyChat

  return (
    <div className="soha-chat-stream-wrap">
      {anchorBanner}
      <div
        aria-live="polite"
        className="soha-chat-messages app-assistant-messages"
        onScroll={smartScroll.handleScroll}
        ref={smartScroll.scrollContainerRef}
      >
        {loading ? (
          <div className="soha-chat-stream-loading" role="status">
            <SpinnerIcon size={20} />
          </div>
        ) : null}

        {error && onRetry ? (
          <div className="soha-chat-inline-banner is-error" role="alert">
            <span>{strings.messagesLoadError}</span>
            <button className="soha-chat-btn is-secondary" onClick={onRetry} type="button">
              {strings.retry}
            </button>
          </div>
        ) : null}

        {empty ? (
          <div className={`soha-chat-welcome${isHeroEmpty ? ' is-hero-empty' : ''}`}>
            {welcomeIcon ? <div className="soha-chat-welcome-icon">{welcomeIcon}</div> : null}
            <h2 className="soha-chat-welcome-title">{resolvedTitle}</h2>
            <p className="soha-chat-welcome-sub">{resolvedDesc}</p>
            {isHeroEmpty && heroComposerSlot ? (
              <div className="soha-chat-hero-composer">{heroComposerSlot}</div>
            ) : null}
            {starters.length > 0 && onSelectStarter ? (
              <div className={`soha-chat-starters${starters.length >= 2 ? ' is-grid' : ''}`}>
                {starters.map((starter) => (
                  <button
                    className={starters.length >= 2 ? 'soha-chat-starter-card' : 'soha-chat-starter-chip'}
                    key={starter.key}
                    onClick={() => onSelectStarter(starter)}
                    type="button"
                  >
                    {starter.icon}
                    {starter.description ? (
                      <span className="soha-chat-starter-body">
                        <span className="soha-chat-starter-title">{starter.label}</span>
                        <span className="soha-chat-starter-desc">{starter.description}</span>
                      </span>
                    ) : (
                      <span>{starter.label}</span>
                    )}
                  </button>
                ))}
              </div>
            ) : null}
          </div>
        ) : null}

        {children}

        {streaming || liveText ? (
          <div className="soha-chat-message app-assistant-message is-assistant is-streaming">
            <div className="soha-chat-message-author">
              <span className="soha-chat-message-author-label">
                {streamingAuthorAvatar}
                <span>{streamingAuthorLabel ?? (isChat ? strings.modeTagChat : 'heya')}</span>
              </span>
            </div>
            <div className="soha-chat-message-content">
              {liveText ? (
                <ChatMarkdown content={liveText} streaming />
              ) : (
                <div className="soha-chat-streaming-placeholder">
                  <span>{strings.replying}</span>
                  <span aria-hidden="true" className="md-streaming-caret" />
                </div>
              )}
            </div>
            {streamingTimelineNode}
          </div>
        ) : null}

        {trailingNode}

        <div ref={smartScroll.bottomSentinelRef} />
      </div>

      {!smartScroll.isPinned ? (
        <button
          aria-label={strings.scrollToBottom}
          className="soha-chat-scroll-bottom-btn app-assistant-scroll-bottom-btn soha-chat-glass"
          onClick={() => smartScroll.scrollToBottom('smooth')}
          type="button"
        >
          <ArrowDownIcon size={13} />
          <span>{smartScroll.hasNewContent ? strings.streamingJumpHint : strings.scrollToBottom}</span>
        </button>
      ) : null}
    </div>
  )
}
