import { useMemo, useState, type RefObject } from 'react'
import { Dialog } from '@base-ui/react/dialog'
import { useChatStrings } from '../host-context'
import { ArchiveIcon, CloseIcon, CommentIcon, MessageIcon, PlusIcon, SearchIcon } from '../icons'
import { partitionSessions, resolveChatSurfacePolicy } from '../policy'
import type { ChatSessionItem, ChatSurfaceMode } from '../types'

function TopicListContent<T extends ChatSessionItem>({
  mode,
  sessions,
  mainSessionId,
  activeSessionId,
  isNewChatDraft,
  onSelectSession,
  onNewThread,
  onArchiveSession,
  archivingId,
  onClose,
  showCloseButton,
  showSearchButton,
  onOpenSearch,
}: {
  mode: ChatSurfaceMode
  sessions: readonly T[]
  mainSessionId?: string
  activeSessionId?: string
  isNewChatDraft?: boolean
  onSelectSession: (sessionId: string) => void
  onNewThread: () => void
  onArchiveSession?: (sessionId: string) => void
  archivingId?: string
  onClose?: () => void
  showCloseButton: boolean
  showSearchButton?: boolean
  onOpenSearch?: () => void
}) {
  const strings = useChatStrings()
  const policy = resolveChatSurfacePolicy(mode)
  const [filter, setFilter] = useState('')
  const { mainSession, sideSessions, historySessions } = useMemo(
    () => partitionSessions(sessions, policy.mode, mainSessionId),
    [mainSessionId, policy.mode, sessions],
  )

  const needle = filter.trim().toLowerCase()
  const filteredSide = useMemo(() => {
    if (!needle) return sideSessions
    return sideSessions.filter((item) => (item.title || strings.sideChats).toLowerCase().includes(needle))
  }, [needle, sideSessions, strings.sideChats])

  const filteredHistory = useMemo(() => {
    if (!needle) return historySessions
    return historySessions.filter((item) => (item.title || strings.newChat).toLowerCase().includes(needle))
  }, [historySessions, needle, strings.newChat])

  const resolvedMainId = mainSession?.id ?? mainSessionId

  return (
    <>
      <div className="soha-chat-drawer-head">
        <span className="soha-chat-drawer-title">{strings.topicsTitle}</span>
        <div className="soha-chat-drawer-head-actions">
          {showSearchButton && onOpenSearch ? (
            <button
              aria-label="搜索对话"
              className="soha-chat-icon-btn"
              onClick={onOpenSearch}
              title="搜索对话"
              type="button"
            >
              <SearchIcon size={14} />
            </button>
          ) : null}
          {!policy.allowsNewChatDraft ? (
            <button
              aria-label={strings.newSideChat}
              className="soha-chat-icon-btn"
              onClick={onNewThread}
              title={strings.newSideChat}
              type="button"
            >
              <PlusIcon size={14} />
            </button>
          ) : null}
          {showCloseButton && onClose ? (
            <button
              aria-label={strings.closeDrawer}
              className="soha-chat-icon-btn"
              onClick={onClose}
              type="button"
            >
              <CloseIcon size={14} />
            </button>
          ) : null}
        </div>
      </div>

      <div className="soha-chat-drawer-search">
        <SearchIcon className="soha-chat-drawer-search-icon" size={13} />
        <input
          aria-label={strings.filterTopicsPlaceholder}
          className="soha-chat-drawer-search-input"
          onChange={(event) => setFilter(event.target.value)}
          placeholder={strings.filterTopicsPlaceholder}
          type="text"
          value={filter}
        />
      </div>

      <div className="soha-chat-topics">
        {policy.usesPersistentMainSession ? (
          <>
            <button
              aria-label={strings.mainChat}
              className={`soha-chat-topic-item app-assistant-topic-item is-main${activeSessionId === resolvedMainId ? ' is-selected' : ''}`}
              disabled={!resolvedMainId}
              onClick={() => resolvedMainId && onSelectSession(resolvedMainId)}
              type="button"
            >
              <MessageIcon size={14} />
              <span className="soha-chat-topic-label">{strings.mainChat}</span>
            </button>

            <div className="soha-chat-topic-heading">
              <span>{strings.sideChats}</span>
            </div>

            {filteredSide.length === 0 ? (
              <div className="soha-chat-topic-empty">{strings.noMatchingTopics}</div>
            ) : (
              filteredSide.map((item) => {
                const title = item.title || strings.sideChats
                return (
                  <div className="soha-chat-topic-row" key={item.id}>
                    <button
                      className={`soha-chat-topic-item app-assistant-topic-item${item.id === activeSessionId ? ' is-selected' : ''}`}
                      onClick={() => onSelectSession(item.id)}
                      type="button"
                    >
                      <CommentIcon size={14} />
                      <span className="soha-chat-topic-label">{title}</span>
                    </button>
                    {onArchiveSession ? (
                      <button
                        aria-label={`${strings.archiveChat} ${title}`}
                        className="soha-chat-topic-archive-btn"
                        disabled={archivingId === item.id}
                        onClick={() => onArchiveSession(item.id)}
                        title={strings.archiveChat}
                        type="button"
                      >
                        <ArchiveIcon size={12} />
                      </button>
                    ) : null}
                  </div>
                )
              })
            )}
          </>
        ) : (
          <>
            <button
              aria-label={strings.newChat}
              className={`soha-chat-btn ${isNewChatDraft ? 'is-primary' : 'is-secondary'} soha-chat-new-draft-btn`}
              onClick={onNewThread}
              type="button"
            >
              <PlusIcon size={14} />
              <span>{strings.newChat}</span>
            </button>

            <div className="soha-chat-topic-heading">
              <span>{strings.historyChats}</span>
            </div>

            {filteredHistory.length === 0 ? (
              <div className="soha-chat-topic-empty">
                {sessions.length === 0 ? strings.emptyHistoryChats : strings.noMatchingTopics}
              </div>
            ) : (
              filteredHistory.map((item) => {
                const title = item.title || strings.newChat
                return (
                  <div className="soha-chat-topic-row" key={item.id}>
                    <button
                      className={`soha-chat-topic-item app-assistant-topic-item${item.id === activeSessionId ? ' is-selected' : ''}`}
                      onClick={() => onSelectSession(item.id)}
                      type="button"
                    >
                      <CommentIcon size={14} />
                      <span className="soha-chat-topic-label">{title}</span>
                    </button>
                    {onArchiveSession ? (
                      <button
                        aria-label={`${strings.archiveChat} ${title}`}
                        className="soha-chat-topic-archive-btn"
                        disabled={archivingId === item.id}
                        onClick={() => onArchiveSession(item.id)}
                        title={strings.archiveChat}
                        type="button"
                      >
                        <ArchiveIcon size={12} />
                      </button>
                    ) : null}
                  </div>
                )
              })
            )}
          </>
        )}
      </div>
    </>
  )
}

export function TopicDrawer<T extends ChatSessionItem>({
  mode,
  open,
  onOpenChange,
  portalContainer,
  mainSessionId,
  activeSessionId,
  isNewChatDraft,
  sessions,
  onSelectSession,
  onNewThread,
  onArchiveSession,
  archivingId,
  onOpenSearch,
}: {
  mode: ChatSurfaceMode
  open: boolean
  onOpenChange: (open: boolean) => void
  portalContainer?: RefObject<HTMLElement | null>
  mainSessionId?: string
  activeSessionId?: string
  isNewChatDraft?: boolean
  sessions: readonly T[]
  onSelectSession: (sessionId: string) => void
  onNewThread: () => void
  onArchiveSession?: (sessionId: string) => void
  archivingId?: string
  onOpenSearch?: () => void
}) {
  const strings = useChatStrings()

  return (
    <Dialog.Root modal={false} onOpenChange={onOpenChange} open={open}>
      <Dialog.Portal container={portalContainer}>
        <Dialog.Backdrop className="soha-chat-drawer-backdrop" />
        <Dialog.Popup
          aria-label={strings.topicsTitle}
          className="soha-chat-topic-drawer app-assistant-topic-drawer soha-chat-glass"
        >
          <TopicListContent
            activeSessionId={activeSessionId}
            archivingId={archivingId}
            isNewChatDraft={isNewChatDraft}
            mainSessionId={mainSessionId}
            mode={mode}
            onArchiveSession={onArchiveSession}
            onClose={() => onOpenChange(false)}
            onNewThread={onNewThread}
            onOpenSearch={onOpenSearch}
            onSelectSession={onSelectSession}
            sessions={sessions}
            showCloseButton
            showSearchButton={Boolean(onOpenSearch)}
          />
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

export function DockedTopicSidebar<T extends ChatSessionItem>(props: {
  mode: ChatSurfaceMode
  sessions: readonly T[]
  mainSessionId?: string
  activeSessionId?: string
  isNewChatDraft?: boolean
  onSelectSession: (sessionId: string) => void
  onNewThread: () => void
  onArchiveSession?: (sessionId: string) => void
  archivingId?: string
  onOpenSearch?: () => void
}) {
  return (
    <aside className="soha-chat-topic-sidebar">
      <TopicListContent {...props} showCloseButton={false} showSearchButton={Boolean(props.onOpenSearch)} />
    </aside>
  )
}

export function NewSideChatDialog({
  open,
  onOpenChange,
  title,
  onTitleChange,
  loading,
  onCreate,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  onTitleChange: (title: string) => void
  loading: boolean
  onCreate: () => void
}) {
  const strings = useChatStrings()

  return (
    <Dialog.Root onOpenChange={onOpenChange} open={open}>
      <Dialog.Portal>
        <Dialog.Backdrop className="soha-chat-dialog-backdrop" />
        <Dialog.Popup className="soha-chat-dialog-popup soha-chat-solid">
          <Dialog.Title className="soha-chat-dialog-title">{strings.newSideChat}</Dialog.Title>
          <div className="soha-chat-dialog-body">
            <input
              aria-label="旁聊名称"
              autoFocus
              className="soha-chat-text-input"
              maxLength={80}
              onChange={(event) => onTitleChange(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter' && title.trim() && !loading) {
                  event.preventDefault()
                  onCreate()
                }
              }}
              placeholder={strings.newThreadPlaceholder}
              type="text"
              value={title}
            />
          </div>
          <div className="soha-chat-dialog-footer">
            <Dialog.Close
              className="soha-chat-btn is-secondary"
              disabled={loading}
              type="button"
            >
              {strings.cancel}
            </Dialog.Close>
            <button
              className="soha-chat-btn is-primary"
              disabled={!title.trim() || loading}
              onClick={onCreate}
              type="button"
            >
              {strings.create}
            </button>
          </div>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
