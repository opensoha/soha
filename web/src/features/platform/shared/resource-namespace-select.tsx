import { useState } from 'react'
import { App, Checkbox, Select, type SelectProps } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementQueryField } from '@/components/management-list'
import { useI18n } from '@/i18n'
import {
  ALL_NAMESPACES_VALUE,
  MAX_SELECTED_NAMESPACES,
  type ResourceNamespaceSelection,
} from '@/stores/platform-namespace-helpers'

export interface ResourceNamespaceSelectProps {
  clusterId: string | null
  selectedList: string[]
  isAll: boolean
  namespaces: Array<{ name: string }>
  namespacesLoading?: boolean
  onChange: (next: ResourceNamespaceSelection) => void
  bare?: boolean
  size?: 'small' | 'middle'
}

export function ResourceNamespaceSelect({
  clusterId,
  selectedList,
  isAll,
  namespaces,
  namespacesLoading = false,
  onChange,
  bare = false,
  size = 'middle',
}: ResourceNamespaceSelectProps) {
  const { localeCode } = useI18n()
  const { message } = App.useApp()
  const zh = localeCode === 'zh_CN'
  const allLabel = zh ? 'All（全部）' : 'All'
  const placeholder = zh ? '选择命名空间' : 'Select namespace'
  const fieldLabel = zh ? '命名空间' : 'Namespace'
  const [open, setOpen] = useState(false)
  const [searchValue, setSearchValue] = useState('')

  const options = [
    { value: ALL_NAMESPACES_VALUE, label: allLabel },
    ...namespaces.map((item) => ({ value: item.name, label: item.name })),
  ]
  const value = isAll ? [ALL_NAMESPACES_VALUE] : selectedList

  const handleSelectSingle = (optionValue: string) => {
    if (optionValue === ALL_NAMESPACES_VALUE) {
      onChange('all')
    } else {
      onChange([optionValue])
    }
    setSearchValue('')
    setOpen(false)
  }

  const handleToggleNamespace = (optionValue: string) => {
    if (optionValue === ALL_NAMESPACES_VALUE) {
      onChange('all')
      return
    }
    if (isAll) {
      onChange([optionValue])
      return
    }
    if (selectedList.includes(optionValue)) {
      const next = selectedList.filter((item) => item !== optionValue)
      onChange(next.length === 0 ? 'all' : next)
      return
    }
    if (selectedList.length >= MAX_SELECTED_NAMESPACES) {
      message.warning(
        zh
          ? `单次最多选择 ${MAX_SELECTED_NAMESPACES} 个命名空间`
          : `Select at most ${MAX_SELECTED_NAMESPACES} namespaces`,
      )
      return
    }
    onChange([...selectedList, optionValue])
  }

  const renderTag: SelectProps['tagRender'] = (tagProps) => {
    const tagValue = String(tagProps.value ?? '')
    const isAllTag = tagValue === ALL_NAMESPACES_VALUE
    return (
      <span
        className={`ant-select-selection-item soha-resource-ns-tag${isAllTag ? ' is-all' : ''}`}
        title={typeof tagProps.label === 'string' ? tagProps.label : undefined}
      >
        <span className="ant-select-selection-item-content">{tagProps.label}</span>
        {!isAllTag && tagProps.closable ? (
          <button
            type="button"
            className="ant-select-selection-item-remove soha-resource-ns-tag__close"
            aria-label={zh ? `移除命名空间 ${tagValue}` : `Remove namespace ${tagValue}`}
            onMouseDown={(event) => {
              event.preventDefault()
              event.stopPropagation()
            }}
            onClick={(event) => {
              event.preventDefault()
              event.stopPropagation()
              handleToggleNamespace(tagValue)
            }}
          >
            <AnimatedIcon name="x" />
          </button>
        ) : null}
      </span>
    )
  }

  const select = (
    <Select<string[]>
      mode="multiple"
      size={size}
      variant="outlined"
      open={open}
      onOpenChange={(nextOpen) => {
        setOpen(nextOpen)
        if (!nextOpen) setSearchValue('')
      }}
      value={value}
      options={options}
      maxTagCount={1}
      maxTagPlaceholder={(omitted) => `+${omitted.length}`}
      allowClear={!isAll}
      menuItemSelectedIcon={null}
      showSearch={{
        optionFilterProp: 'label',
        searchValue,
        onSearch: setSearchValue,
        autoClearSearchValue: true,
      }}
      popupMatchSelectWidth={220}
      classNames={{ popup: { root: 'soha-resource-namespace-popup' } }}
      prefix={<AnimatedIcon name="layers" />}
      disabled={!clusterId}
      loading={namespacesLoading}
      placeholder={placeholder}
      aria-label={placeholder}
      className="soha-platform-compact-field soha-resource-namespace-select"
      tagRender={renderTag}
      onSelect={handleToggleNamespace}
      onDeselect={handleToggleNamespace}
      onClear={() => onChange('all')}
      optionRender={(option) => {
        const optionValue = String(option.value ?? '')
        const isAllOption = optionValue === ALL_NAMESPACES_VALUE
        const checked = isAllOption ? isAll : !isAll && selectedList.includes(optionValue)
        return (
          <div
            className={`soha-resource-ns-option${isAllOption ? ' is-all' : ''}`}
            onMouseDown={(event) => event.preventDefault()}
            onClick={(event) => {
              event.stopPropagation()
              handleSelectSingle(optionValue)
            }}
          >
            <span
              className="soha-resource-ns-option__check"
              onMouseDown={(event) => {
                event.preventDefault()
                event.stopPropagation()
              }}
              onClick={(event) => event.stopPropagation()}
            >
              <Checkbox
                checked={checked}
                tabIndex={-1}
                aria-label={
                  isAllOption
                    ? zh
                      ? '勾选全部命名空间'
                      : 'Select all namespaces'
                    : zh
                      ? `多选命名空间 ${optionValue}`
                      : `Toggle namespace ${optionValue}`
                }
                onChange={() => handleToggleNamespace(optionValue)}
              />
            </span>
            <span className="soha-resource-ns-option__label">{option.label}</span>
          </div>
        )
      }}
    />
  )

  if (bare) return select

  return <ManagementQueryField label={fieldLabel}>{select}</ManagementQueryField>
}
