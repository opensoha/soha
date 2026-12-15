import { ExperimentOutlined, ToolOutlined } from '@ant-design/icons'
import {
  ChatComposer,
  type ChatComposerExtraMenuItem,
  type ChatComposerHandle,
  type ChatSlashCommand,
  type ChatSurfaceMode,
} from '@opensoha/chat-ui'
import type {
  WorkbenchImageAttachment,
  WorkbenchModelOption,
  WorkbenchModelPreferences,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { App, Select } from 'antd'
import { useMemo, useState, type ReactNode, type RefObject } from 'react'
import { agentUnavailableReason, isDefaultRunProvider } from '../agent-selection'
import { prepareAssistantAvatar, prepareChatImage } from '../avatar-image'
import {
  CHAT_COMMANDS,
  matchingSkillCommands,
  replaceSlashToken,
  slashToken,
} from '../composer-commands'
import type {
  AssistantChatTask,
  WorkbenchAgentProvider,
  WorkbenchMode,
  WorkbenchSkill,
} from '../types'

function parseAssistantMention(value: string) {
  const match = value.match(/^\s*@([^\s@]{0,120})(?:\s+([\s\S]*))?$/)
  return match ? { query: match[1], question: match[2]?.trim() || '' } : null
}

const DISCOVERY_TARGET = [{ ownerId: 'assistant-discovery', name: '查找同事助手', intro: '@' }]

export function WorkbenchComposer({
  heldValue,
  onRestoreDraft,
  assistantTask,
  onAssistantTaskChange,
  images = [],
  onImagesChange,
  agentProviders,
  agentProviderId,
  agentMode,
  surfaceMode = 'chat',
  onAgentChange,
  preferences,
  profilePreferences,
  onPreferencesChange,
  modelOptions,
  defaultPublicModel,
  modelError,
  modelSelectionEnabled,
  contextSummary,
  usedContextSummary = [],
  contextSource,
  contextUsage,
  contextControls,
  menuItems,
  selectedContext,
  value,
  onChange,
  onSubmit,
  onCancel,
  onAttachFiles,
  onAttachFolder,
  fileAccept,
  disabled: unavailable,
  contextParsing = false,
  readOnly = false,
  loading,
  senderRef,
  resetVersion,
  onTools,
  onSettings,
  onAnalysis,
  onSession,
  onAssistantMention,
  skills = [],
}: {
  heldValue?: string
  onRestoreDraft?: () => void
  assistantTask?: AssistantChatTask
  onAssistantTaskChange?: (task?: AssistantChatTask) => void
  images?: WorkbenchImageAttachment[]
  onImagesChange?: (images: WorkbenchImageAttachment[]) => void
  agentProviders: WorkbenchAgentProvider[]
  agentProviderId: string
  agentMode: WorkbenchMode
  surfaceMode?: ChatSurfaceMode
  onAgentChange: (id: string) => void
  preferences: WorkbenchModelPreferences
  profilePreferences?: WorkbenchModelPreferences
  onPreferencesChange: (value: WorkbenchModelPreferences) => void
  modelOptions: WorkbenchModelOption[]
  defaultPublicModel?: string
  modelError?: string
  modelSelectionEnabled: boolean
  contextSummary: { label: string; value: string }[]
  usedContextSummary?: { label: string; value: string }[]
  contextSource?: ReactNode
  contextUsage?: unknown
  contextControls?: ReactNode
  menuItems?: ChatComposerExtraMenuItem[]
  selectedContext?: ReactNode
  value: string
  onChange: (value: string) => void
  onSubmit: (value: string) => void
  onCancel: () => void
  onAttachFiles?: (files: File[]) => void | Promise<void>
  onAttachFolder?: (files: File[]) => void | Promise<void>
  fileAccept?: string
  disabled: boolean
  contextParsing?: boolean
  readOnly?: boolean
  loading: boolean
  senderRef: RefObject<ChatComposerHandle>
  resetVersion: number
  onTools: () => void
  onSettings: () => void
  onAnalysis: () => void
  onSession: (id?: string) => void
  onAssistantMention?: (query: string, question: string) => void
  skills?: WorkbenchSkill[]
}) {
  const { message } = App.useApp()
  const disabled = unavailable || contextParsing
  const [contextOpen, setContextOpen] = useState(false)
  const [preparing, setPreparing] = useState(false)

  const attach = async (file: File) => {
    if (disabled || loading || preparing) return
    if (!isDefaultRunProvider(agentProviderId)) {
      void message.warning('当前助手不支持图片，请选择内置助手')
      return
    }
    setPreparing(true)
    try {
      if (assistantTask?.kind === 'avatar') {
        const image = await prepareAssistantAvatar(file)
        onAssistantTaskChange?.({ ...assistantTask, image })
        if (!value.trim() || value.trim() === '把虚拟形象改成') onChange('用这张图片作为你的头像')
      } else {
        onImagesChange?.([await prepareChatImage(file)])
      }
      senderRef.current?.focus()
    } catch (cause) {
      void message.error(cause instanceof Error ? cause.message : '图片处理失败')
    } finally {
      setPreparing(false)
    }
  }

  const provider = agentProviders.find((item) => item.id === agentProviderId)

  const skillCommands = useMemo(() => matchingSkillCommands(value, skills), [skills, value])

  const slashCommands = useMemo<ChatSlashCommand[]>(
    () => [
      ...CHAT_COMMANDS.map((item) => ({
        id: item.value,
        command: `/${item.value}`,
        label: item.label,
        icon: item.icon,
        description: 'description' in item ? item.description : undefined,
        prompt: 'prompt' in item ? item.prompt : undefined,
        action: 'action' in item ? item.action : undefined,
      })),
      ...skillCommands.map((item) => ({
        id: item.value,
        command: item.extra,
        label: item.label,
        description: item.description,
        icon: item.icon,
        prompt: item.prompt,
      })),
    ],
    [skillCommands],
  )

  const extraMenuItems = useMemo<ChatComposerExtraMenuItem[]>(
    () => [
      ...(menuItems ?? []),
      {
        id: 'analysis',
        label: '专业分析任务',
        description: '发起带步骤与成果产出的深度任务',
        icon: <ExperimentOutlined aria-hidden="true" />,
        disabled: disabled || loading,
        onSelect: onAnalysis,
      },
      {
        id: 'tools',
        label: '工具与技能',
        description: '查看和启用当前可用工具与技能',
        icon: <ToolOutlined aria-hidden="true" />,
        disabled: disabled || loading,
        onSelect: onTools,
      },
    ],
    [disabled, loading, menuItems, onAnalysis, onTools],
  )

  const providerSlot = (
    <div className="soha-ai-workbench__provider-slot">
      <label className="soha-ai-workbench__menu-label">助手</label>
      <Select
        aria-label="选择助手"
        disabled={disabled || loading}
        onChange={onAgentChange}
        options={agentProviders.map((item) => ({
          value: item.id,
          label: isDefaultRunProvider(item.id)
            ? '模型直连（兼容）'
            : item.name +
              (agentUnavailableReason(item, agentMode)
                ? ' · ' + agentUnavailableReason(item, agentMode)
                : ''),
          disabled: Boolean(agentUnavailableReason(item, agentMode)),
        }))}
        style={{ width: '100%' }}
        value={agentProviderId}
      />
    </div>
  )

  return (
    <div className="soha-ai-workbench__composer">
      <ChatComposer
        addContentAriaLabel="添加内容"
        appearanceDraft={
          assistantTask?.kind === 'avatar'
            ? {
                hasImage: Boolean(assistantTask.image),
                imageUrl: assistantTask.image?.avatarPosterUrl || assistantTask.image?.avatarUrl,
                continueExisting: Boolean(assistantTask.useCurrentAvatar),
              }
            : undefined
        }
        contextChips={selectedContext}
        contextOpen={contextOpen}
        contextSource={contextSource}
        contextSummary={contextSummary}
        contextUsage={contextUsage}
        defaultPublicModel={defaultPublicModel}
        disabled={disabled}
        draft={value}
        extraMenuContent={contextControls}
        extraMenuItems={extraMenuItems}
        fileAccept={fileAccept}
        heldDraft={heldValue}
        images={images}
        key={resetVersion}
        maxHeightPx={260}
        mentionEnabled={Boolean(onAssistantMention)}
        mentionMatcher={
          onAssistantMention
            ? (draftText) => (parseAssistantMention(draftText) !== null ? '' : null)
            : undefined
        }
        mentionTargets={onAssistantMention ? DISCOVERY_TARGET : []}
        mode={surfaceMode}
        modelAriaLabel="选择模型"
        modelError={modelError}
        modelOptions={modelOptions}
        modelSelectionEnabled={modelSelectionEnabled}
        modelTriggerLabel={provider?.name || '助手管理'}
        onAttachFiles={onAttachFiles}
        onAttachFolder={onAttachFolder}
        onAttachImage={onImagesChange ? attach : undefined}
        onClearAppearanceDraft={() => onAssistantTaskChange?.(undefined)}
        onContextOpenChange={setContextOpen}
        onDraftChange={onChange}
        onExecuteSlash={(command) => {
          onChange(replaceSlashToken(value, command.prompt ?? ''))
          if (command.action === 'session') onSession()
          else if (command.action === 'tools') onTools()
          else if (command.action === 'context') setContextOpen(true)
          else if (command.action === 'analysis') onAnalysis()
          else if (command.action === 'settings') onSettings()
        }}
        onPickMention={() => {
          const mention = parseAssistantMention(value)
          if (mention) onAssistantMention?.(mention.query, mention.question)
        }}
        onPreferencesChange={onPreferencesChange}
        onRemoveImage={() => onImagesChange?.([])}
        onRestoreHeldDraft={onRestoreDraft}
        onStop={onCancel}
        onSubmit={(text) => {
          const mention = onAssistantMention ? parseAssistantMention(text) : null
          if (mention) {
            onAssistantMention?.(mention.query, mention.question)
            return
          }
          const reference = text.trim().match(/^\/session\s+(\S+)(?:\s+([\s\S]*))?$/)
          if (reference) {
            onChange(reference[2] || '')
            onSession(reference[1])
          } else {
            onSubmit(text)
          }
        }}
        pending={loading}
        placeholder="消息"
        preferences={preferences}
        preparingFiles={contextParsing}
        preparingImage={preparing}
        preserveDraftOnMention
        profilePreferences={profilePreferences}
        providerSlot={providerSlot}
        readOnly={readOnly}
        ref={senderRef}
        sendAriaLabel="发送消息"
        showStop={loading}
        slashCommands={slashCommands}
        slashMatcher={(draftText) => slashToken(draftText)?.query ?? null}
        stopAriaLabel="停止回复"
        usedContextSummary={usedContextSummary}
      />
    </div>
  )
}
