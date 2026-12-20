import { useCallback, useRef, type ReactNode } from 'react'
import { App, Button } from 'antd'
import { SplitInspector, type SplitInspectorProps } from '@/components/split-card-drawer'
import { localeText, useI18n } from '@/i18n'
import '../styles/shared.css'

export interface DeliveryFormInspectorProps extends Pick<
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

/** Maskless Pane-4 form inspector for Delivery with unsaved-draft close protection. */
export function DeliveryFormInspector({
  open,
  title,
  extra,
  footer,
  width = 520,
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
}: DeliveryFormInspectorProps) {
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
      <div className="soha-delivery-form-footer">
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
