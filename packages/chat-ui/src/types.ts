import type { ReactNode, RefObject } from 'react'

export type ChatLocale = 'zh_CN' | 'en_US'
export type ChatSurfaceMode = 'chat' | 'heya'
export type ChatConversationKind = 'main' | 'side' | 'personal_main' | 'personal_side' | string
export type ChatReasoningEffort = 'auto' | 'low' | 'medium' | 'high'

export interface ChatSurfacePolicy {
  mode: ChatSurfaceMode
  runtimeScope: ChatSurfaceMode
  defaultRuntimeProfileId: 'chat-default' | 'heya-default'
  showRuntimeProfilePicker: boolean
  usesPersistentMainSession: boolean
  allowsNewChatDraft: boolean
  allowsArchiveLegacyMain: boolean
}

export interface ChatModelPreferences {
  publicModel?: string
  reasoningEffort?: ChatReasoningEffort
}

export interface ChatModelOption {
  publicModel: string
  reasoningEfforts?: ChatReasoningEffort[]
  contextWindowTokens?: number
}

export interface ChatRuntimeAssetReference {
  kind: 'mcp' | 'skill' | 'hook'
  id: string
  version: string
  required: boolean
}

export interface ChatRuntimeProfile {
  id: string
  revision: number
  name: string
  scope: ChatSurfaceMode
  enabled: boolean
  assets: ChatRuntimeAssetReference[]
  modelPreferences?: ChatModelPreferences
  maxOutputTokens?: number
}

export interface ChatRuntimeAssetStatus {
  kind: 'mcp' | 'skill' | 'hook'
  id: string
  version: string
  status: 'loaded' | 'unavailable'
  code?: string
  capabilities?: string[]
}

export interface ChatRuntimeAssembly {
  profileId: string
  revision: number
  status: 'preparing' | 'confirmed' | 'degraded' | 'rejected'
  assets: ChatRuntimeAssetStatus[]
}

export interface ChatRuntimeHookOutcome {
  id: string
  version: string
  callId: string
  toolName: string
  outcome: 'completed' | 'denied' | 'failed' | 'canceled' | 'unknown'
}

export interface ChatToolStep {
  id?: string
  toolName: string
  adapterId?: string
  status?: string
  summary?: string
  output?: unknown
  startedAt?: string
  completedAt?: string
}

export interface ChatCitationSource {
  id: string
  kind?: string
  title: string
  summary?: string
  url?: string
  uri?: string
  documentVersionId?: string
}

export interface ChatImageAttachment {
  id: string
  name: string
  mimeType?: string
  sizeBytes?: number
  dataUrl: string
}

export interface ChatSessionItem {
  id: string
  title?: string
  updatedAt?: string
  archivedAt?: string
  conversationKind?: ChatConversationKind
  metadata?: {
    conversationKind?: ChatConversationKind
    runtimeProfileId?: string
    archivedAt?: string
    [key: string]: unknown
  }
}

export interface ChatContextUsage {
  measurement?: string
  model?: string
  inputTokens?: number
  outputTokens?: number
  totalTokens?: number
  contextWindowTokens?: number
  estimatedTokens?: boolean
  taskTokenLimit?: number
}

export interface ChatContextSummaryRow {
  label: string
  value: string
}

export interface ChatMentionTarget {
  ownerId: string
  name: string
  intro?: string
  away?: boolean
  topics?: string[]
}

export interface ChatSlashCommand {
  id: string
  command: string
  label: string
  description?: string
  icon?: ReactNode
  prompt?: string
  action?: string
}

export interface ChatStarterPrompt {
  key: string
  label: string
  prompt: string
  icon?: ReactNode
  description?: string
}

export interface ChatApprovalData {
  id: string
  toolName: string
  status: 'pending' | 'approved' | 'executed' | 'failed' | 'rejected' | 'canceled' | 'expired' | string
  summary?: string
  toolInput?: unknown
  output?: unknown
  expiresAt?: string
}

export interface ChatComposerHandle {
  focus: (options?: { cursor?: 'end' }) => void
  clear: () => void
  nativeElement: HTMLTextAreaElement | null
}

export type ChatInspectorTab = 'tasks' | 'results' | 'mesh' | 'me' | string

export interface ChatStrings {
  topicsTitle: string
  closeDrawer: string
  filterTopicsPlaceholder: string
  noMatchingTopics: string
  newChat: string
  newSideChat: string
  newThreadPlaceholder: string
  cancel: string
  create: string
  mainChat: string
  sideChats: string
  historyChats: string
  emptyHistoryChats: string
  archiveChat: string
  modeTagChat: string
  toggleTopics: string
  shortcutTopics: string
  inspectorTasks: string
  inspectorResults: string
  inspectorMesh: string
  inspectorMe: string
  meshButtonAria: string
  closeInspector: string
  scrollToBottom: string
  streamingJumpHint: string
  messagesLoadError: string
  retry: string
  emptyChat: string
  welcomeTitleChat: string
  welcomeTitleHeya: string
  replying: string
  you: string
  copyCode: string
  copyMessage: string
  copied: string
  quoteReply: string
  refineAsset: string
  saveMemory: string
  expandCode: string
  collapseCode: string
  mentionHeading: string
  mentionAskAction: string
  mentionChipPrefix: string
  removeMention: string
  slashHeading: string
  composerAria: string
  composerPlaceholder: string
  composerPlaceholderChat: string
  addContentAria: string
  addImage: string
  addImageDesc: string
  addImageAria: string
  addFile: string
  addFileDesc: string
  addFileAria: string
  addFolder: string
  addFolderDesc: string
  addFolderAria: string
  dropImageHint: string
  dropFilesHint: string
  emoji: string
  send: string
  stop: string
  stopCancelTitle: string
  stopRetryTitle: string
  searchModelsPlaceholder: string
  noMatchingModels: string
  executionSteps: string
  toolsExecuted: string
  showRawPayload: string
  actualOutputResult: string
  contextUsageTitle: string
  nextSendLabel: string
  recentUsedLabel: string
  backgroundAndSources: string
  noBackgroundSnapshot: string
  runtimeProfileAria: string
  runtimeProfileManage: string
  starterSummarize: string
  starterDebug: string
  starterScript: string
  starterPulse: string
  starterTasks: string
  starterAsset: string
}

export interface ChatHostAdapter {
  locale: ChatLocale
  strings?: Partial<ChatStrings>
  portalContainer?: RefObject<HTMLElement | null>
  openExternalUrl: (url: string) => void | Promise<void>
  copyText?: (text: string) => Promise<void>
  notifySuccess?: (text: string) => void
  notifyWarning?: (text: string) => void
  notifyError?: (text: string) => void
}
