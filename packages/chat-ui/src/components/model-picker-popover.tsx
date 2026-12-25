import { useMemo, useState, type ReactNode, type RefObject } from 'react'
import { Popover } from '@base-ui/react/popover'
import { Radio } from '@base-ui/react/radio'
import { RadioGroup } from '@base-ui/react/radio-group'
import { useChatStrings } from '../host-context'
import { CheckIcon, ChevronDownIcon, SearchIcon } from '../icons'
import { formatTokenCount, resolveEffectiveModelPreferences } from '../policy'
import type { ChatModelOption, ChatModelPreferences } from '../types'

const EFFORT_LABELS = { auto: '自动', low: '轻度', medium: '标准', high: '深度' } as const

export function ModelPickerPopover({
  preferences,
  profilePreferences,
  modelOptions = [],
  defaultPublicModel,
  modelError,
  catalogLoading = false,
  selectionEnabled = true,
  triggerLabel,
  modelAriaLabel = '模型',
  disabled = false,
  providerSlot,
  escapeFocusRef,
  onOpen,
  onChange,
}: {
  preferences: ChatModelPreferences
  profilePreferences?: ChatModelPreferences
  modelOptions?: readonly ChatModelOption[]
  defaultPublicModel?: string
  modelError?: string
  catalogLoading?: boolean
  selectionEnabled?: boolean
  triggerLabel?: string
  modelAriaLabel?: string
  disabled?: boolean
  providerSlot?: ReactNode
  escapeFocusRef?: RefObject<HTMLTextAreaElement>
  onOpen?: () => void
  onChange: (next: ChatModelPreferences) => void
}) {
  const strings = useChatStrings()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [closedByEscape, setClosedByEscape] = useState(false)

  const { effectiveModel, fallbackModel, effectiveEffort } = resolveEffectiveModelPreferences(
    preferences,
    profilePreferences,
    defaultPublicModel,
  )
  const modelOption = modelOptions.find((item) => item.publicModel === effectiveModel)
  const efforts = modelOption?.reasoningEfforts ?? []
  const configuredEffort = preferences.reasoningEffort
  const profileEffort = profilePreferences?.reasoningEffort
  const unsupportedEffort = effectiveEffort !== 'auto' && !efforts.includes(effectiveEffort)
  const capacity =
    typeof modelOption?.contextWindowTokens === 'number' &&
    Number.isSafeInteger(modelOption.contextWindowTokens) &&
    modelOption.contextWindowTokens >= 0
      ? modelOption.contextWindowTokens
      : undefined
  const label = selectionEnabled ? effectiveModel || '默认模型' : triggerLabel || '助手管理'

  const modelChoices = useMemo(() => {
    const defaultLabel = fallbackModel
      ? `${profilePreferences?.publicModel ? '配置' : '默认'} · ${fallbackModel}`
      : '默认模型'
    const base = [
      { value: '', label: defaultLabel, capacity: undefined as number | undefined },
      ...modelOptions.map((item) => ({
        value: item.publicModel,
        label: item.publicModel,
        capacity:
          typeof item.contextWindowTokens === 'number' &&
          Number.isSafeInteger(item.contextWindowTokens) &&
          item.contextWindowTokens >= 0
            ? item.contextWindowTokens
            : undefined,
      })),
    ]
    const needle = search.trim().toLowerCase()
    if (!needle) return base
    return base.filter((item) => item.label.toLowerCase().includes(needle))
  }, [fallbackModel, modelOptions, profilePreferences?.publicModel, search])

  const selectedModelValue = preferences.publicModel || ''
  const controlsDisabled = disabled || !selectionEnabled
  const effortDisabled = controlsDisabled || (!efforts.length && !unsupportedEffort && !profileEffort)
  const effortOptions = [
    ...(['auto' as const, ...efforts]).map((value) => ({
      value,
      label: EFFORT_LABELS[value],
      disabled: false,
    })),
    ...(profileEffort
      ? [{ value: 'inherit', label: `配置 · ${EFFORT_LABELS[profileEffort]}`, disabled: false }]
      : []),
    ...(unsupportedEffort && configuredEffort
      ? [{ value: effectiveEffort, label: EFFORT_LABELS[effectiveEffort], disabled: true }]
      : []),
  ]
  const currentEffortValue = profileEffort && !configuredEffort ? 'inherit' : effectiveEffort

  return (
    <Popover.Root
      modal={false}
      onOpenChange={(next, details) => {
        if (disabled && next) return
        setClosedByEscape(!next && details.reason === 'escape-key')
        setOpen(next)
        if (next) {
          setSearch('')
          onOpen?.()
        }
      }}
      open={open && !disabled}
    >
      <Popover.Trigger
        aria-expanded={open && !disabled}
        aria-label="模型与思考强度"
        className="soha-chat-model-trigger"
        disabled={disabled}
        type="button"
      >
        <span className="soha-chat-model-name app-assistant-model-name" title={label}>
          {label}
        </span>
        {selectionEnabled ? (
          <span className="soha-chat-model-effort app-assistant-model-effort">
            {EFFORT_LABELS[effectiveEffort]}
          </span>
        ) : null}
        <ChevronDownIcon className="soha-chat-model-caret" size={11} />
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner align="end" side="top" sideOffset={10}>
          <Popover.Popup
            className="soha-chat-model-menu app-assistant-model-menu soha-chat-popover soha-chat-glass"
            finalFocus={closedByEscape ? escapeFocusRef : undefined}
          >
            {providerSlot}

            {selectionEnabled ? (
              <>
                <div className="soha-chat-model-section-label">模型</div>
                <div className="soha-chat-model-search">
                  <SearchIcon className="soha-chat-model-search-icon" size={12} />
                  <input
                    aria-label={strings.searchModelsPlaceholder}
                    className="soha-chat-model-search-input"
                    disabled={controlsDisabled || catalogLoading || Boolean(modelError)}
                    onChange={(event) => setSearch(event.target.value)}
                    placeholder={strings.searchModelsPlaceholder}
                    type="text"
                    value={search}
                  />
                </div>

                <div aria-label={modelAriaLabel} className="soha-chat-model-list" role="listbox">
                  {modelChoices.length === 0 ? (
                    <div className="soha-chat-model-empty">{strings.noMatchingModels}</div>
                  ) : (
                    modelChoices.map((choice) => {
                      const selected = choice.value === selectedModelValue
                      return (
                        <button
                          aria-selected={selected}
                          className={`soha-chat-model-option${selected ? ' is-selected' : ''}`}
                          disabled={controlsDisabled || catalogLoading || Boolean(modelError)}
                          key={choice.value || '__default'}
                          onClick={() =>
                            onChange(
                              choice.value
                                ? { publicModel: choice.value, reasoningEffort: 'auto' }
                                : {},
                            )
                          }
                          role="option"
                          type="button"
                        >
                          <span className="soha-chat-model-option-label">{choice.label}</span>
                          <span className="soha-chat-model-option-meta">
                            {choice.capacity ? (
                              <span className="tabular-nums">{formatTokenCount(choice.capacity)}</span>
                            ) : null}
                            {selected ? <CheckIcon size={12} /> : null}
                          </span>
                        </button>
                      )
                    })
                  )}
                </div>

                <div className="soha-chat-model-section-label">思考强度</div>
                <RadioGroup
                  aria-label="思考强度"
                  className="soha-chat-effort-group"
                  disabled={effortDisabled}
                  onValueChange={(reasoningEffort) => {
                    if (typeof reasoningEffort !== 'string') return
                    onChange({
                      ...preferences,
                      reasoningEffort:
                        reasoningEffort === 'inherit'
                          ? undefined
                          : (reasoningEffort as ChatModelPreferences['reasoningEffort']),
                    })
                  }}
                  value={currentEffortValue}
                >
                  {effortOptions.map((opt) => (
                    <Radio.Root
                      className="soha-chat-effort-pill"
                      disabled={effortDisabled || opt.disabled}
                      key={opt.value}
                      nativeButton
                      render={<button type="button" />}
                      value={opt.value}
                    >
                      {opt.label}
                    </Radio.Root>
                  ))}
                </RadioGroup>

                {unsupportedEffort ? (
                  <p className="soha-chat-model-note is-warning">
                    当前模型未确认支持此思考强度，请调整模型或强度。
                  </p>
                ) : !efforts.length ? (
                  <p className="soha-chat-model-note">当前模型自动管理思考强度</p>
                ) : null}

                <p className="soha-chat-model-note tabular-nums">
                  配置窗口：{capacity ? `${formatTokenCount(capacity)} tokens` : '未配置'}
                </p>

                {modelError ? (
                  <div className="soha-chat-model-error" role="alert">
                    {modelError}
                  </div>
                ) : null}
              </>
            ) : (
              <p className="soha-chat-model-note">模型由助手管理</p>
            )}
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  )
}
