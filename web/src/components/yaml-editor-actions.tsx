import { Button, Modal, Tooltip } from 'antd'
import type { editor } from 'monaco-editor'
import { useEffect, useState, type ReactNode } from 'react'
import { useI18n } from '@/i18n'
import { AnimatedIcon, type AnimatedIconName } from './animated-icon'
import { operationModalStyles, viewportModalStyle } from './modal-styles'
import { revertYamlChange, type YamlLineChange } from './yaml-line-changes'

export function YamlIconButton({
  icon,
  label,
  disabled,
  onClick,
  className,
}: {
  icon: AnimatedIconName
  label: string
  disabled?: boolean
  onClick: () => void
  className?: string
}) {
  return (
    <Tooltip title={label}>
      <Button
        className={className}
        type="text"
        size="small"
        aria-label={label}
        icon={<AnimatedIcon name={icon} />}
        disabled={disabled}
        onClick={onClick}
      />
    </Tooltip>
  )
}

export function YamlEditorActions({
  comparison,
  draftEditor,
  diagnostics,
  status,
  disabled,
  busy,
  applying,
  onApply,
  applyLabel,
  fullscreenHost,
  children,
}: {
  comparison?: {
    instance: editor.IStandaloneDiffEditor | null
    changes: YamlLineChange[]
    draft: string
    original: string
    target?: string
  }
  draftEditor?: editor.IStandaloneCodeEditor | null
  diagnostics?: ReactNode
  status?: string
  disabled: boolean
  busy: boolean
  applying?: boolean
  onApply?: () => void
  applyLabel: string
  fullscreenHost: HTMLElement | null
  children: ReactNode
}) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const [position, setPosition] = useState({ lineNumber: 1, column: 1 })
  const [review, setReview] = useState<{ draft: string; original: string } | null>(null)
  const instance = comparison?.instance
  const changes = comparison?.changes ?? []
  const current = instance?.getModifiedEditor()
  const lineCount = current?.getModel()?.getLineCount() ?? 1
  const selected = changes.find(({ start, end }) =>
    end === start
      ? Math.min(lineCount, start + 1) === position.lineNumber
      : start < position.lineNumber && end >= position.lineNumber,
  )
  const added = changes.reduce((n, c) => n + c.after.length, 0)
  const removed = changes.reduce((n, c) => n + c.before.length, 0)
  const changed = comparison?.draft !== comparison?.original
  const canApply = !disabled && Boolean(onApply) && (!comparison || changes.length > 0)
  const reviewing =
    review &&
    comparison &&
    canApply &&
    review.draft === comparison.draft &&
    review.original === comparison.original
  useEffect(() => {
    if (!reviewing) setReview(null)
  }, [reviewing])
  useEffect(() => {
    const ed = instance?.getModifiedEditor() ?? draftEditor
    if (!ed) return
    const subscription = ed.onDidChangeCursorPosition(({ position }) => setPosition(position))
    setPosition(ed.getPosition() ?? { lineNumber: 1, column: 1 })
    return () => subscription.dispose()
  }, [draftEditor, instance])
  const isCurrent = () =>
    comparison &&
    current?.getValue() === comparison.draft &&
    instance?.getOriginalEditor().getValue() === comparison.original
  const undo = () => {
    const model = current?.getModel()
    if (!current || !model || !selected || busy || !isCurrent()) return
    current.pushUndoStop()
    current.executeEdits('soha-revert-yaml-change', [revertYamlChange(model, selected)])
    current.pushUndoStop()
    current.focus()
  }
  const apply = () => {
    if (!canApply) return
    if (!comparison) onApply?.()
    else if (isCurrent()) setReview({ draft: comparison.draft, original: comparison.original })
  }
  return (
    <>
      <div className="soha-yaml-inline-toolbar">
        {comparison ? (
          <div className="soha-yaml-inline-tools">
            <span
              role="status"
              className="soha-k8s-yaml-counts"
              aria-label={
                changed && changes.length
                  ? zh
                    ? `新增 ${added} 行，删除 ${removed} 行`
                    : `${added} lines added, ${removed} lines removed`
                  : undefined
              }
            >
              {changed && !changes.length ? (
                zh ? (
                  '计算中…'
                ) : (
                  'Comparing…'
                )
              ) : changed ? (
                <>
                  <span className="is-added">+{added}</span>
                  <span className="is-removed">−{removed}</span>
                </>
              ) : zh ? (
                '无变更'
              ) : (
                'No changes'
              )}
            </span>
            <YamlIconButton
              label={zh ? '上一处' : 'Previous'}
              icon="arrow-up"
              disabled={!changes.length}
              onClick={() => instance?.goToDiff('previous')}
            />
            <YamlIconButton
              label={zh ? '下一处' : 'Next'}
              icon="arrow-down"
              disabled={!changes.length}
              onClick={() => instance?.goToDiff('next')}
            />
            <YamlIconButton
              label={zh ? '撤销此处变更' : 'Revert this change'}
              icon="undo-2"
              disabled={busy || !selected}
              onClick={undo}
            />
          </div>
        ) : (
          <span className="soha-k8s-yaml-counts">YAML</span>
        )}
        <div className="soha-yaml-inline-tools">
          {children}
          {diagnostics}
          <Button
            type="primary"
            size="small"
            autoInsertSpace={false}
            aria-label={applyLabel}
            disabled={!canApply}
            loading={applying}
            onClick={apply}
          >
            {applyLabel}
          </Button>
        </div>
      </div>
      <div className="soha-k8s-yaml-footer">
        <span>{status}</span>
        <span>
          Ln {position.lineNumber}, Col {position.column}
        </span>
      </div>
      {reviewing && (
        <Modal
          open
          title={zh ? '确认应用 YAML' : 'Confirm YAML changes'}
          getContainer={fullscreenHost ?? undefined}
          style={viewportModalStyle}
          styles={operationModalStyles}
          width={640}
          cancelText={zh ? '取消' : 'Cancel'}
          okText={zh ? '确认应用' : 'Confirm apply'}
          onCancel={() => setReview(null)}
          onOk={() => {
            setReview(null)
            if (isCurrent()) onApply?.()
          }}
        >
          {comparison?.target && <div className="soha-yaml-review-target">{comparison.target}</div>}
          <div className="soha-yaml-review-patch">
            {changes.map(({ start, originalLine, before, after }) => (
              <section key={start}>
                <div className="soha-yaml-review-location">
                  @@ −{originalLine},{before.length} +{start + 1},{after.length} @@
                </div>
                {before.length > 0 && (
                  <pre className="is-removed">{before.map((line) => '− ' + line).join('\n')}</pre>
                )}
                {after.length > 0 && (
                  <pre className="is-added">{after.map((line) => '+ ' + line).join('\n')}</pre>
                )}
              </section>
            ))}
          </div>
        </Modal>
      )}
    </>
  )
}
