import type { ReactNode, RefObject } from 'react'
import { useChatStrings } from '../host-context'
import {
  ChevronDownIcon,
  FileTextIcon,
  ListIcon,
  MenuIcon,
  MessageIcon,
  PlusIcon,
  RobotIcon,
  UserIcon,
} from '../icons'
import { resolveChatSurfacePolicy } from '../policy'
import type { ChatInspectorTab, ChatRuntimeProfile, ChatSurfaceMode } from '../types'
import { RuntimeProfileSelect } from './execution-timeline'

export function ChatHeader({
  mode,
  topicTitle,
  topicsOpen = false,
  onToggleTopics,
  onNewThread,
  newThreadDisabled = false,
  assistantName = 'heya',
  avatarUrl = '/heya-avatar.svg',
  inspectorTab,
  onToggleInspector,
  showTasksTab = true,
  activeRunCount = 0,
  meshEnabled = false,
  meshPending = 0,
  usesDsh = true,
  canUseSession = true,
  conversationDenied = false,
  archived = false,
  runtimeProfiles,
  runtimeProfilesLoading = false,
  runtimeProfilesSuccess = false,
  profileId = '',
  runtimeProfile,
  selectingProfile = false,
  profileCheckStatus,
  composerLocked = false,
  canManageProfile = false,
  onSelectProfile,
  onManageProfile,
  portalContainer,
  statusStrip,
  extraActions,
}: {
  mode: ChatSurfaceMode
  topicTitle?: string
  topicsOpen?: boolean
  onToggleTopics: () => void
  onNewThread: () => void
  newThreadDisabled?: boolean
  assistantName?: string
  avatarUrl?: string
  inspectorTab: ChatInspectorTab | null
  onToggleInspector: (tab: ChatInspectorTab) => void
  showTasksTab?: boolean
  activeRunCount?: number
  meshEnabled?: boolean
  meshPending?: number
  usesDsh?: boolean
  canUseSession?: boolean
  conversationDenied?: boolean
  archived?: boolean
  runtimeProfiles?: readonly ChatRuntimeProfile[]
  runtimeProfilesLoading?: boolean
  runtimeProfilesSuccess?: boolean
  profileId?: string
  runtimeProfile?: ChatRuntimeProfile
  selectingProfile?: boolean
  profileCheckStatus?: 'checking' | 'saved' | 'observed' | 'unavailable'
  composerLocked?: boolean
  canManageProfile?: boolean
  onSelectProfile?: (profileId: string) => void
  onManageProfile?: (profileId: string) => void
  portalContainer?: RefObject<HTMLElement | null>
  statusStrip?: ReactNode
  extraActions?: ReactNode
}) {
  const strings = useChatStrings()
  const policy = resolveChatSurfacePolicy(mode)
  const isChat = policy.mode === 'chat'
  const displayTopic = topicTitle || (isChat ? strings.newChat : strings.mainChat)
  const showProfileSelect =
    policy.showRuntimeProfilePicker &&
    usesDsh &&
    canUseSession &&
    !conversationDenied &&
    Boolean(onSelectProfile)
  const newButtonLabel = policy.allowsNewChatDraft ? strings.newChat : strings.newSideChat

  return (
    <div className="soha-chat-header-wrap">
      <header className="soha-chat-header">
        <div className="soha-chat-header-left">
          <button
            aria-expanded={topicsOpen}
            aria-label={strings.toggleTopics}
            className="soha-chat-topic-pill"
            onClick={onToggleTopics}
            title={strings.shortcutTopics}
            type="button"
          >
            <MenuIcon className="soha-chat-topic-pill-menu" size={12} />
            {isChat ? (
              <MessageIcon className="soha-chat-header-mode-icon" size={14} />
            ) : (
              <img alt="" className="soha-chat-header-avatar" src={avatarUrl} />
            )}
            <span className="soha-chat-header-identity">
              {isChat ? strings.modeTagChat : assistantName}
            </span>
            <span aria-hidden="true" className="soha-chat-header-sep">
              /
            </span>
            <span className="soha-chat-header-topic">{displayTopic}</span>
            <ChevronDownIcon className="soha-chat-topic-pill-caret" size={11} />
          </button>

          <button
            aria-label={newButtonLabel}
            className="soha-chat-icon-btn"
            disabled={newThreadDisabled}
            onClick={onNewThread}
            title={newButtonLabel}
            type="button"
          >
            <PlusIcon size={14} />
          </button>

          {showProfileSelect && onSelectProfile ? (
            <div className="soha-chat-header-profile">
              <RuntimeProfileSelect
                disabled={
                  composerLocked ||
                  selectingProfile ||
                  !runtimeProfilesSuccess ||
                  archived
                }
                loading={
                  runtimeProfilesLoading ||
                  selectingProfile ||
                  profileCheckStatus === 'checking'
                }
                onChange={onSelectProfile}
                onManage={canManageProfile ? onManageProfile : undefined}
                portalContainer={portalContainer}
                profileId={profileId}
                profiles={runtimeProfilesSuccess ? runtimeProfiles : undefined}
                scope={policy.runtimeScope}
                selected={runtimeProfile}
              />
            </div>
          ) : null}
        </div>

        <div className="soha-chat-header-actions">
          {extraActions}

          {showTasksTab ? (
            <button
              aria-label={strings.inspectorTasks}
              aria-pressed={inspectorTab === 'tasks'}
              className={`soha-chat-header-tab${inspectorTab === 'tasks' ? ' is-active' : ''}`}
              onClick={() => onToggleInspector('tasks')}
              type="button"
            >
              <ListIcon size={13} />
              <span>{strings.inspectorTasks}</span>
              {activeRunCount > 0 ? (
                <span className="soha-chat-tab-badge tabular-nums">{activeRunCount}</span>
              ) : null}
            </button>
          ) : null}

          {!isChat ? (
            <>
              <button
                aria-label={strings.inspectorResults}
                aria-pressed={inspectorTab === 'results'}
                className={`soha-chat-header-tab${inspectorTab === 'results' ? ' is-active' : ''}`}
                onClick={() => onToggleInspector('results')}
                type="button"
              >
                <FileTextIcon size={13} />
                <span>{strings.inspectorResults}</span>
              </button>

              {meshEnabled ? (
                <button
                  aria-label={strings.meshButtonAria}
                  aria-pressed={inspectorTab === 'mesh'}
                  className={`soha-chat-header-tab${inspectorTab === 'mesh' ? ' is-active' : ''}`}
                  onClick={() => onToggleInspector('mesh')}
                  type="button"
                >
                  <RobotIcon size={13} />
                  <span>{strings.inspectorMesh}</span>
                  {meshPending > 0 ? (
                    <span className="soha-chat-tab-badge tabular-nums">{meshPending}</span>
                  ) : null}
                </button>
              ) : null}

              <button
                aria-label={strings.inspectorMe}
                aria-pressed={inspectorTab === 'me'}
                className={`soha-chat-header-tab${inspectorTab === 'me' ? ' is-active' : ''}`}
                onClick={() => onToggleInspector('me')}
                type="button"
              >
                <UserIcon size={13} />
                <span>{strings.inspectorMe}</span>
              </button>
            </>
          ) : null}
        </div>
      </header>

      {statusStrip ? <div className="soha-chat-profile-status-strip">{statusStrip}</div> : null}
    </div>
  )
}
