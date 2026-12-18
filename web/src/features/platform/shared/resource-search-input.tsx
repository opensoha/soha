import { Input, Tooltip } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { useI18n } from '@/i18n'

export interface ResourceSearchInputProps {
  value: string
  onChange: (value: string) => void
  onPressEnter?: () => void
  placeholder: string
  allowRegex?: boolean
  regexMode?: boolean
  onRegexModeChange?: (next: boolean) => void
  invalid?: boolean
  invalidMessage?: string | null
  ariaLabel?: string
}

export function ResourceSearchInput({
  value,
  onChange,
  onPressEnter,
  placeholder,
  allowRegex = true,
  regexMode = false,
  onRegexModeChange,
  invalid = false,
  invalidMessage,
  ariaLabel,
}: ResourceSearchInputProps) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const regexLabel = zh ? '使用正则表达式' : 'Use regular expression'
  const tooltipTitle = invalid
    ? zh
      ? `正则表达式无效${invalidMessage ? `：${invalidMessage}` : ''}`
      : `Invalid regular expression${invalidMessage ? `: ${invalidMessage}` : ''}`
    : regexLabel

  const suffix = allowRegex ? (
    <Tooltip title={tooltipTitle} styles={{ root: { pointerEvents: 'none' } }}>
      <button
        type="button"
        aria-label={regexLabel}
        aria-pressed={regexMode}
        className={['soha-regex-toggle', regexMode ? 'is-active' : '', invalid ? 'is-invalid' : '']
          .filter(Boolean)
          .join(' ')}
        onMouseDown={(event) => event.preventDefault()}
        onClick={() => onRegexModeChange?.(!regexMode)}
      >
        .*
      </button>
    </Tooltip>
  ) : undefined

  return (
    <Input
      allowClear
      size="middle"
      status={invalid ? 'error' : undefined}
      prefix={<AnimatedIcon name="search" />}
      suffix={suffix}
      placeholder={placeholder}
      aria-label={ariaLabel ?? placeholder}
      className="soha-platform-search-input soha-platform-compact-field soha-workload-search-input"
      value={value}
      onChange={(event) => onChange(event.target.value)}
      onPressEnter={onPressEnter}
    />
  )
}
