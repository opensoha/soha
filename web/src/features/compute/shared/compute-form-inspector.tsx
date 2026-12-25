import { useCallback, useRef, useState, type ReactNode } from 'react'
import { App, Button } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector, type SplitInspectorProps } from '@/components/split-card-drawer'
import { localeText, useI18n } from '@/i18n'
import './compute-foundation.css'

export interface ComputeFormInspectorProps extends Pick<
  SplitInspectorProps,
  | 'open'
  | 'title'
  | 'extra'
  | 'footer'
  | 'width'
  | 'defaultWide'
  | 'ariaLabel'
  | 'dataTestId'
  | 'destroyOnHidden'
  | 'children'
> {
  dirty?: boolean
  submitting?: boolean
  submitDisabled?: boolean
  submitLabel?: ReactNode
  cancelLabel?: ReactNode
  onSubmit?: () => void
  onClose: () => void
}

/** Scheme-A maskless Pane-4 form inspector with unsaved-draft close protection. */
export function ComputeFormInspector({
  open,
  title,
  extra,
  footer,
  width = 480,
  defaultWide = false,
  ariaLabel,
  dataTestId,
  destroyOnHidden = true,
  dirty = false,
  submitting = false,
  submitDisabled = false,
  submitLabel,
  cancelLabel,
  onSubmit,
  onClose,
  children,
}: ComputeFormInspectorProps) {
  const { localeCode } = useI18n()
  const { modal } = App.useApp()
  const confirmOpenRef = useRef(false)

  const handleCanClose = useCallback(() => {
    if (submitting) return false
    if (!dirty) return true
    if (confirmOpenRef.current) return false
    confirmOpenRef.current = true
    modal.confirm({
      title: localeText(localeCode, '放弃未保存的修改？', 'Discard unsaved changes?'),
      content: localeText(
        localeCode,
        '当前表单内容尚未保存，关闭后将丢失已填写内容。',
        'Closing now will discard your unsaved form edits.',
      ),
      okText: localeText(localeCode, '放弃修改', 'Discard'),
      cancelText: localeText(localeCode, '继续编辑', 'Keep editing'),
      okButtonProps: { danger: true },
      onOk: () => {
        confirmOpenRef.current = false
        onClose()
      },
      onCancel: () => {
        confirmOpenRef.current = false
      },
    })
    return false
  }, [dirty, localeCode, modal, onClose, submitting])

  const handleCancelClick = useCallback(() => {
    if (handleCanClose()) onClose()
  }, [handleCanClose, onClose])

  const resolvedFooter =
    footer !== undefined ? (
      footer
    ) : onSubmit ? (
      <div className="soha-compute-form-footer">
        <Button disabled={submitting} onClick={handleCancelClick}>
          {cancelLabel ?? localeText(localeCode, '取消', 'Cancel')}
        </Button>
        <Button type="primary" loading={submitting} disabled={submitDisabled} onClick={onSubmit}>
          {submitLabel ?? localeText(localeCode, '保存', 'Save')}
        </Button>
      </div>
    ) : undefined

  return (
    <SplitInspector
      open={open}
      title={title}
      extra={extra}
      footer={resolvedFooter}
      width={width}
      defaultWide={defaultWide}
      ariaLabel={ariaLabel}
      dataTestId={dataTestId}
      destroyOnHidden={destroyOnHidden}
      canClose={handleCanClose}
      onClose={onClose}
    >
      {children}
    </SplitInspector>
  )
}

export interface ComputeFormSectionProps {
  title: ReactNode
  description?: ReactNode
  collapsible?: boolean
  defaultCollapsed?: boolean
  children: ReactNode
  className?: string
}

/** Grouped form section for compact single-screen or 2-step Pane-4 Scheme-A forms. */
export function ComputeFormSection({
  title,
  description,
  collapsible = false,
  defaultCollapsed = false,
  children,
  className,
}: ComputeFormSectionProps) {
  const { localeCode } = useI18n()
  const [collapsed, setCollapsed] = useState(collapsible && defaultCollapsed)

  return (
    <section className={['soha-compute-form-section', className].filter(Boolean).join(' ')}>
      <div className="soha-compute-form-section__header">
        <div className="soha-compute-form-section__heading">
          <span className="soha-compute-form-section__title">{title}</span>
          {description ? (
            <span className="soha-compute-form-section__description">{description}</span>
          ) : null}
        </div>
        {collapsible ? (
          <button
            type="button"
            className="soha-compute-form-section__toggle"
            aria-expanded={!collapsed}
            onClick={() => setCollapsed((current) => !current)}
          >
            <AnimatedIcon name={collapsed ? 'chevron-right' : 'chevron-down'} />
            <span>
              {collapsed
                ? localeText(localeCode, '展开', 'Expand')
                : localeText(localeCode, '收起', 'Collapse')}
            </span>
          </button>
        ) : null}
      </div>
      {!collapsed ? <div className="soha-compute-form-section__body">{children}</div> : null}
    </section>
  )
}
