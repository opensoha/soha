import type {
  ChatCitationSource,
  ChatContextUsage,
  ChatModelOption,
  ChatModelPreferences,
  ChatRuntimeAssembly,
  ChatRuntimeHookOutcome,
  ChatRuntimeProfile,
  ChatSessionItem,
  ChatSlashCommand,
  ChatSurfaceMode,
  ChatSurfacePolicy,
} from './types'

const CHAT_POLICY: ChatSurfacePolicy = {
  mode: 'chat',
  runtimeScope: 'chat',
  defaultRuntimeProfileId: 'chat-default',
  showRuntimeProfilePicker: false,
  usesPersistentMainSession: false,
  allowsNewChatDraft: true,
  allowsArchiveLegacyMain: true,
}

const HEYA_POLICY: ChatSurfacePolicy = {
  mode: 'heya',
  runtimeScope: 'heya',
  defaultRuntimeProfileId: 'heya-default',
  showRuntimeProfilePicker: true,
  usesPersistentMainSession: true,
  allowsNewChatDraft: false,
  allowsArchiveLegacyMain: false,
}

export function resolveChatSurfacePolicy(mode: ChatSurfaceMode): ChatSurfacePolicy {
  return mode === 'heya' ? HEYA_POLICY : CHAT_POLICY
}

export function resolveEffectiveRuntimeProfile(
  profiles: readonly ChatRuntimeProfile[] | undefined,
  mode: ChatSurfaceMode,
  sessionProfileId?: string,
): ChatRuntimeProfile | undefined {
  if (!profiles?.length) return undefined
  const policy = resolveChatSurfacePolicy(mode)
  const targetId = sessionProfileId || policy.defaultRuntimeProfileId
  return profiles.find(
    (profile) => profile.enabled && profile.scope === policy.runtimeScope && profile.id === targetId,
  )
}

export function resolveEffectiveModelPreferences(
  sessionPrefs?: ChatModelPreferences,
  profilePrefs?: ChatModelPreferences,
  defaultPublicModel?: string,
): {
  effectiveModel?: string
  fallbackModel?: string
  effectiveEffort: NonNullable<ChatModelPreferences['reasoningEffort']>
} {
  const fallbackModel = profilePrefs?.publicModel || defaultPublicModel
  const effectiveModel = sessionPrefs?.publicModel || fallbackModel
  const effectiveEffort = sessionPrefs?.reasoningEffort || profilePrefs?.reasoningEffort || 'auto'
  return { effectiveModel, fallbackModel, effectiveEffort }
}

export function deriveChatSessionTitle(content: string, maxLength = 36): string {
  const normalized = content.trim().replace(/\s+/g, ' ')
  if (!normalized) return '新对话'
  return normalized.length > maxLength ? `${normalized.slice(0, maxLength)}…` : normalized
}

export function partitionSessions<T extends ChatSessionItem>(
  sessions: readonly T[],
  mode: ChatSurfaceMode,
  mainSessionId?: string,
): {
  mainSession?: T
  sideSessions: T[]
  historySessions: T[]
} {
  const policy = resolveChatSurfacePolicy(mode)
  if (!policy.usesPersistentMainSession) {
    // In ordinary Chat, legacy "main" sessions are unified into regular archivable history.
    return {
      mainSession: undefined,
      sideSessions: [],
      historySessions: [...sessions],
    }
  }
  const isPersonalMain = (session: T) => {
    if (mainSessionId && session.id === mainSessionId) return true
    const kind = session.conversationKind ?? session.metadata?.conversationKind
    return kind === 'personal_main'
  }
  const mainSession = sessions.find(isPersonalMain)
  const sideSessions = sessions.filter((item) => item.id !== mainSession?.id)
  return {
    mainSession,
    sideSessions,
    historySessions: [...sessions],
  }
}

export const runtimeAssemblyLabels: Record<ChatRuntimeAssembly['status'], string> = {
  preparing: '准备中',
  confirmed: '装配已确认',
  degraded: '已降级',
  rejected: '已拒绝',
}

export const runtimeHookOutcomeLabels: Record<ChatRuntimeHookOutcome['outcome'], string> = {
  completed: '已完成',
  denied: '已拒绝',
  failed: '失败',
  canceled: '已取消',
  unknown: '结果未知',
}

const VALID_ASSET_KINDS = new Set(['mcp', 'skill', 'hook'])

export function runtimeHookOutcomes(value: unknown): ChatRuntimeHookOutcome[] {
  if (!Array.isArray(value)) return []
  return value.filter(
    (item): item is ChatRuntimeHookOutcome =>
      Boolean(item) &&
      typeof item === 'object' &&
      typeof (item as ChatRuntimeHookOutcome).id === 'string' &&
      /^[a-z0-9][a-z0-9-]{0,47}$/.test((item as ChatRuntimeHookOutcome).id) &&
      typeof (item as ChatRuntimeHookOutcome).version === 'string' &&
      /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test((item as ChatRuntimeHookOutcome).version) &&
      typeof (item as ChatRuntimeHookOutcome).callId === 'string' &&
      (item as ChatRuntimeHookOutcome).callId.length > 0 &&
      typeof (item as ChatRuntimeHookOutcome).toolName === 'string' &&
      /^[A-Za-z0-9_.:/-]{1,128}$/.test((item as ChatRuntimeHookOutcome).toolName) &&
      typeof (item as ChatRuntimeHookOutcome).outcome === 'string' &&
      Object.prototype.hasOwnProperty.call(
        runtimeHookOutcomeLabels,
        (item as ChatRuntimeHookOutcome).outcome,
      ),
  )
}

export function runtimeAssemblyFromMetadata(value: unknown): ChatRuntimeAssembly | undefined {
  if (!value || typeof value !== 'object') return undefined
  const assembly = value as Partial<ChatRuntimeAssembly>
  if (
    typeof assembly.profileId === 'string' &&
    Number.isSafeInteger(assembly.revision) &&
    typeof assembly.status === 'string' &&
    Object.prototype.hasOwnProperty.call(runtimeAssemblyLabels, assembly.status) &&
    Array.isArray(assembly.assets) &&
    assembly.assets.every(
      (asset) =>
        asset &&
        VALID_ASSET_KINDS.has(asset.kind) &&
        typeof asset.id === 'string' &&
        typeof asset.version === 'string' &&
        ['loaded', 'unavailable'].includes(asset.status),
    )
  ) {
    return assembly as ChatRuntimeAssembly
  }
  return undefined
}

export function parseSafeHttpUrl(raw: unknown, allowMailto = false): string | undefined {
  if (typeof raw !== 'string') return undefined
  const trimmed = raw.trim()
  if (!trimmed) return undefined
  try {
    const parsed = new URL(trimmed)
    const allowedProtocols = allowMailto ? ['http:', 'https:', 'mailto:'] : ['http:', 'https:']
    if (!allowedProtocols.includes(parsed.protocol)) return undefined
    if (parsed.username || parsed.password) return undefined
    return parsed.href
  } catch {
    return undefined
  }
}

export function findCitationSource(
  citationId: string,
  sources: readonly ChatCitationSource[] = [],
): { index: number; source?: ChatCitationSource } {
  const encoded = encodeURIComponent(citationId)
  const index = sources.findIndex(
    (source) =>
      source.id === citationId ||
      source.id === `citation:${citationId}` ||
      encodeURIComponent(source.id) === encoded ||
      encodeURIComponent(source.id) === `citation%3A${encoded}`,
  )
  return { index, source: index >= 0 ? sources[index] : undefined }
}

export function formatTokenCount(value: number, locale = 'zh-CN'): string {
  return value >= 1000
    ? `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(value / 1000)}K`
    : value.toLocaleString(locale)
}

export function summarizeModelContextUsage(value: unknown, fallbackModel?: ChatModelOption): {
  input?: number
  output?: number
  capacity?: number
  estimated: boolean
  measured: boolean
  model?: string
  percent?: number
  label: string
} {
  const rec =
    value && typeof value === 'object' && !Array.isArray(value)
      ? (value as ChatContextUsage)
      : ({} as ChatContextUsage)
  const readCount = (raw: unknown) =>
    typeof raw === 'number' && Number.isSafeInteger(raw) && raw >= 0 ? raw : undefined
  const measured = rec.measurement === 'reported' || rec.measurement === 'estimated'
  const input = measured ? readCount(rec.inputTokens) : undefined
  const output = measured ? readCount(rec.outputTokens) : undefined
  const capacity =
    readCount(rec.contextWindowTokens) || readCount(fallbackModel?.contextWindowTokens) || undefined
  const estimated = rec.measurement === 'estimated'
  const percent = input !== undefined && capacity ? Math.min(100, (input / capacity) * 100) : undefined
  const label = `上下文 ${input === undefined ? '未知' : (estimated ? '约 ' : '') + formatTokenCount(input)}${capacity ? ' / ' + formatTokenCount(capacity) : ''}`
  return {
    input,
    output,
    capacity,
    estimated,
    measured,
    model: typeof rec.model === 'string' ? rec.model : undefined,
    percent,
    label,
  }
}

export function extractMentionQuery(draft: string): string | null {
  const match = /(?:^|\s)@([^\s@]{0,24})$/.exec(draft)
  return match ? match[1] : null
}

export function extractSlashQuery(draft: string): string | null {
  const match = /(?:^|\s)\/([a-zA-Z0-9_:-]{0,32})$/.exec(draft)
  return match ? match[1] : null
}

export function replaceSlashToken(value: string, replacement: string): string {
  const match = /(?:^|\s)\/([^\s/]*)$/.exec(value)
  if (!match) return value
  const start = value.length - match[1].length - 1
  return value.slice(0, start) + replacement
}

export function filterSlashCommands(
  query: string | null,
  commands: readonly ChatSlashCommand[],
): ChatSlashCommand[] {
  if (query === null) return []
  const needle = query.trim().toLowerCase()
  if (!needle) return [...commands]
  return commands.filter(
    (item) =>
      item.id.toLowerCase().includes(needle) ||
      item.command.toLowerCase().includes(needle) ||
      item.label.toLowerCase().includes(needle) ||
      (item.description ? item.description.toLowerCase().includes(needle) : false),
  )
}
