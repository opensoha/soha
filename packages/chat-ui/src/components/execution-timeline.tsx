import { useState, type RefObject } from 'react'
import { Collapsible } from '@base-ui/react/collapsible'
import { Popover } from '@base-ui/react/popover'
import { Select } from '@base-ui/react/select'
import { useChatStrings } from '../host-context'
import {
  CheckCircleIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  ClockIcon,
  CloseCircleIcon,
  SpinnerIcon,
} from '../icons'
import {
  runtimeAssemblyFromMetadata,
  runtimeAssemblyLabels,
  runtimeHookOutcomeLabels,
  runtimeHookOutcomes,
} from '../policy'
import type { ChatRuntimeProfile, ChatSurfaceMode, ChatToolStep } from '../types'

const ASSEMBLY_TONES = {
  preparing: 'info',
  confirmed: 'success',
  degraded: 'warning',
  rejected: 'error',
} as const

const ASSET_KINDS = { mcp: 'MCP', skill: 'Skill', hook: 'Hook' } as const

const UNAVAILABLE_REASONS = new Map([
  ['asset_unavailable', '指定版本不可用'],
  ['asset_initialization_failed', '初始化失败'],
  ['dependency_unavailable', '所需依赖不可用'],
])

function stepIcon(status?: string) {
  if (status === 'completed' || status === 'succeeded' || status === 'success') {
    return <CheckCircleIcon className="soha-chat-step-icon is-success" size={14} />
  }
  if (status === 'failed' || status === 'error') {
    return <CloseCircleIcon className="soha-chat-step-icon is-error" size={14} />
  }
  if (status === 'running' || status === 'queued') {
    return <SpinnerIcon className="soha-chat-step-icon is-running" size={14} />
  }
  return <ClockIcon className="soha-chat-step-icon" size={14} />
}

function stepOutputPreview(step: ChatToolStep): string | undefined {
  if (step.output === undefined || step.output === null) return undefined
  if (typeof step.output === 'string') return step.output
  try {
    return JSON.stringify(step.output, null, 2)
  } catch {
    return undefined
  }
}

export function RuntimeAssemblyBadge({
  value,
  fallback,
  hookOutcomes,
  toolExecutions,
}: {
  value: unknown
  fallback?: unknown
  hookOutcomes?: unknown
  toolExecutions?: readonly ChatToolStep[]
}) {
  const assembly = runtimeAssemblyFromMetadata(value) ?? runtimeAssemblyFromMetadata(fallback)
  const hooks = runtimeHookOutcomes(hookOutcomes)
  if (!assembly && !hooks.length) return null

  const tone = assembly ? ASSEMBLY_TONES[assembly.status] : undefined
  const identity = assembly
    ? `${assembly.profileId}${assembly.revision ? ` · v${assembly.revision}` : ''}`
    : ''

  return (
    <div className="soha-chat-timeline-row">
      {assembly && tone ? (
        <span className={`soha-chat-pill is-${tone}`}>{runtimeAssemblyLabels[assembly.status]}</span>
      ) : null}
      <Popover.Root modal={false}>
        <Popover.Trigger
          aria-label="查看本轮装配详情"
          className="soha-chat-timeline-chip"
          type="button"
        >
          <span>{identity || 'Hook 执行结果'}</span>
          {hooks.length > 0 ? <span className="tabular-nums"> · {hooks.length} 条 Hook 记录</span> : null}
        </Popover.Trigger>
        <Popover.Portal>
          <Popover.Positioner align="start" side="top" sideOffset={8}>
            <Popover.Popup className="soha-chat-assembly-popover app-assistant-assembly-popover soha-chat-popover soha-chat-glass">
              <div className="soha-chat-popover-title">本轮运行装配</div>
              <div className="soha-chat-assembly-list">
                {identity ? <span className="soha-chat-assembly-meta">{identity}</span> : null}
                {assembly?.assets.map((asset) => {
                  const loadedSkillBody =
                    asset.kind === 'skill' &&
                    asset.status === 'loaded' &&
                    toolExecutions?.some(
                      (tool) =>
                        tool.adapterId === asset.id &&
                        tool.toolName === `skill_${asset.id.replace(/-/g, '_')}_load` &&
                        tool.status === 'completed',
                    )
                  return (
                    <span
                      className="soha-chat-assembly-line"
                      data-assembly-asset="true"
                      key={`${asset.kind}:${asset.id}`}
                    >
                      {ASSET_KINDS[asset.kind]} · {asset.id} @ {asset.version} ·{' '}
                      {asset.status !== 'loaded'
                        ? (UNAVAILABLE_REASONS.get(asset.code ?? '') ?? '不可用')
                        : asset.kind === 'skill'
                          ? '目录已注册'
                          : '已加载'}
                      {loadedSkillBody ? ' · 正文已加载' : ''}
                    </span>
                  )
                })}
                {assembly?.status === 'rejected' ? (
                  <span className="soha-chat-assembly-line">
                    运行配置或必需能力不可用，请检查配置后重试。
                  </span>
                ) : null}
                {assembly?.status === 'confirmed' && !assembly.assets.length ? (
                  <span className="soha-chat-assembly-line">本轮无附加能力</span>
                ) : null}
                {hooks.length > 0 ? (
                  <div className="soha-chat-popover-subtitle">Hook 执行结果</div>
                ) : null}
                {hooks.map((hook, index) => (
                  <span
                    className="soha-chat-assembly-line"
                    key={`${hook.id}:${hook.callId}:${index}`}
                  >
                    {hook.id} @ {hook.version} · {hook.toolName} · {runtimeHookOutcomeLabels[hook.outcome]}
                  </span>
                ))}
              </div>
            </Popover.Popup>
          </Popover.Positioner>
        </Popover.Portal>
      </Popover.Root>
    </div>
  )
}

export function ExecutionTimeline({
  value,
  fallback,
  hookOutcomes,
  toolExecutions,
  defaultExpanded = false,
  thinkingSummary,
  showStepOutputs = false,
}: {
  value?: unknown
  fallback?: unknown
  hookOutcomes?: unknown
  toolExecutions?: readonly ChatToolStep[]
  defaultExpanded?: boolean
  thinkingSummary?: string
  showStepOutputs?: boolean
}) {
  const strings = useChatStrings()
  const [stepsOpen, setStepsOpen] = useState(defaultExpanded)
  const assembly = runtimeAssemblyFromMetadata(value) ?? runtimeAssemblyFromMetadata(fallback)
  const hooks = runtimeHookOutcomes(hookOutcomes)
  const visibleTools = (toolExecutions ?? []).filter((tool) => tool && typeof tool.toolName === 'string')

  if (!assembly && !hooks.length && !visibleTools.length && !thinkingSummary) return null

  return (
    <div className="soha-chat-timeline">
      <RuntimeAssemblyBadge
        fallback={fallback}
        hookOutcomes={hookOutcomes}
        toolExecutions={toolExecutions}
        value={value}
      />

      {thinkingSummary || visibleTools.length > 0 ? (
        <Collapsible.Root
          className="soha-chat-steps-box"
          onOpenChange={setStepsOpen}
          open={stepsOpen}
        >
          <Collapsible.Trigger
            className="soha-chat-steps-trigger app-assistant-steps-trigger"
            type="button"
          >
            {stepsOpen ? <ChevronDownIcon size={12} /> : <ChevronRightIcon size={12} />}
            <span>{strings.executionSteps}</span>
            {visibleTools.length > 0 ? (
              <span className="soha-chat-steps-count tabular-nums">
                {visibleTools.length} {strings.toolsExecuted}
              </span>
            ) : null}
          </Collapsible.Trigger>
          <Collapsible.Panel className="soha-chat-steps-panel app-assistant-steps-panel">
            {thinkingSummary ? <div className="soha-chat-thinking-summary">{thinkingSummary}</div> : null}
            {visibleTools.map((tool, index) => {
              const preview = showStepOutputs ? stepOutputPreview(tool) : undefined
              return (
                <div className="soha-chat-step-row" key={tool.id || `${tool.toolName}-${index}`}>
                  <div className="soha-chat-step-item">
                    {stepIcon(tool.status)}
                    <code className="soha-chat-step-name">{tool.toolName}</code>
                    {tool.summary || tool.adapterId ? (
                      <span className="soha-chat-step-adapter">
                        {tool.summary || tool.adapterId}
                      </span>
                    ) : null}
                    <span className="soha-chat-step-status">{tool.status || 'completed'}</span>
                  </div>
                  {preview ? <pre className="soha-chat-step-output">{preview}</pre> : null}
                </div>
              )
            })}
          </Collapsible.Panel>
        </Collapsible.Root>
      ) : null}
    </div>
  )
}

const DEFAULT_PROFILE_SENTINEL = '__default__'

export function RuntimeProfileSelect({
  profiles,
  scope,
  profileId,
  selected,
  disabled,
  loading,
  onChange,
  onManage,
  portalContainer,
}: {
  profiles?: readonly ChatRuntimeProfile[]
  scope: ChatSurfaceMode
  profileId: string
  selected?: ChatRuntimeProfile
  disabled: boolean
  loading: boolean
  onChange: (profileId: string) => void
  onManage?: (profileId: string) => void
  portalContainer?: RefObject<HTMLElement | null>
}) {
  const strings = useChatStrings()
  const defaultId = `${scope}-default`
  const defaultLabel = scope === 'chat' ? 'Chat 默认配置' : 'Heya 默认配置'
  const allowed = (profiles ?? []).filter((item) => item.enabled && item.scope === scope)
  const unavailable = Boolean(profiles && profileId && !selected)
  const options = [
    { value: DEFAULT_PROFILE_SENTINEL, label: defaultLabel },
    ...allowed
      .filter((item) => item.id !== defaultId || profileId === defaultId)
      .map((item) => ({ value: item.id, label: `${item.name} · v${item.revision}` })),
    ...(unavailable ? [{ value: profileId, label: `不可用 · ${profileId}`, disabled: true }] : []),
  ]
  const currentValue = profileId || DEFAULT_PROFILE_SENTINEL
  const currentLabel = options.find((opt) => opt.value === currentValue)?.label ?? defaultLabel

  return (
    <div className="soha-chat-profile-control">
      <Select.Root
        disabled={disabled}
        items={options}
        modal={false}
        onValueChange={(nextValue) => {
          if (typeof nextValue !== 'string') return
          onChange(nextValue === DEFAULT_PROFILE_SENTINEL ? '' : nextValue)
        }}
        value={currentValue}
      >
        <Select.Trigger
          aria-busy={loading}
          aria-label={strings.runtimeProfileAria}
          className="soha-chat-select-trigger"
          type="button"
        >
          <Select.Value>{() => currentLabel}</Select.Value>
          <Select.Icon className="soha-chat-select-caret">
            <ChevronDownIcon size={11} />
          </Select.Icon>
        </Select.Trigger>
        <Select.Portal container={portalContainer}>
          <Select.Positioner align="start" sideOffset={6}>
            <Select.Popup className="soha-chat-select-popup soha-chat-glass">
              <Select.List className="soha-chat-select-list">
                {options.map((opt) => (
                  <Select.Item
                    className="soha-chat-select-item"
                    disabled={Boolean('disabled' in opt && opt.disabled)}
                    key={opt.value}
                    value={opt.value}
                  >
                    <Select.ItemIndicator className="soha-chat-select-check">
                      <CheckIcon size={12} />
                    </Select.ItemIndicator>
                    <Select.ItemText>{opt.label}</Select.ItemText>
                  </Select.Item>
                ))}
              </Select.List>
            </Select.Popup>
          </Select.Positioner>
        </Select.Portal>
      </Select.Root>
      {onManage ? (
        <button
          className="soha-chat-ghost-btn"
          disabled={disabled}
          onClick={() => onManage(profileId || defaultId)}
          type="button"
        >
          {strings.runtimeProfileManage}
        </button>
      ) : null}
    </div>
  )
}
