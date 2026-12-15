import { useState, type ReactNode } from 'react'
import { AlertDialog } from '@base-ui/react/alert-dialog'
import { useChatStrings } from '../host-context'
import type { ChatApprovalData } from '../types'

function summarizeToolInput(input: unknown): { key: string; value: string }[] {
  if (!input || typeof input !== 'object' || Array.isArray(input)) return []
  return Object.entries(input as Record<string, unknown>)
    .slice(0, 6)
    .map(([key, raw]) => ({
      key,
      value: typeof raw === 'string' ? raw : JSON.stringify(raw),
    }))
}

const STATUS_LABELS: Record<string, string> = {
  pending: '等待审批',
  approved: '已批准，执行中',
  executed: '已执行',
  failed: '执行失败',
  rejected: '已拒绝',
  canceled: '已取消',
  expired: '已过期',
}

export function ApprovalCard({
  approval,
  canView = true,
  loading = false,
  error = false,
  actionBlocked = false,
  actionPending = false,
  canApprove = true,
  canReject = true,
  canCancel = true,
  continuesTask = false,
  readOnly = false,
  feedbackSlot,
  onRetry,
  onDecide,
}: {
  approval?: ChatApprovalData
  canView?: boolean
  loading?: boolean
  error?: boolean
  actionBlocked?: boolean
  actionPending?: boolean
  canApprove?: boolean
  canReject?: boolean
  canCancel?: boolean
  continuesTask?: boolean
  readOnly?: boolean
  feedbackSlot?: ReactNode
  onRetry?: () => void
  onDecide?: (action: 'approve' | 'reject' | 'cancel') => void | Promise<unknown>
}) {
  const strings = useChatStrings()
  const [confirmOpen, setConfirmOpen] = useState(false)

  if (!canView) {
    return (
      <>
        {feedbackSlot}
        <p className="soha-chat-approval-note">申请已提交，当前账号没有审批查看权限。</p>
      </>
    )
  }

  if (error) {
    return (
      <div className="soha-chat-approval app-assistant-approval">
        {feedbackSlot}
        {onRetry && !readOnly ? (
          <button className="soha-chat-btn is-secondary" onClick={onRetry} type="button">
            审批读取失败，重试
          </button>
        ) : (
          <p className="soha-chat-approval-note">审批状态未确认</p>
        )}
      </div>
    )
  }

  if (!approval) {
    return (
      <>
        {feedbackSlot}
        <p className="soha-chat-approval-note">
          {loading ? '正在读取审批…' : '审批记录不可用'}
        </p>
      </>
    )
  }

  const fields = summarizeToolInput(approval.toolInput)
  const rawPayload = JSON.stringify(approval.toolInput ?? {}, null, 2)
  const rawOutput =
    approval.output && approval.status !== 'pending' ? JSON.stringify(approval.output, null, 2) : ''
  const pending = approval.status === 'pending'
  const canAct = !readOnly && pending && Boolean(onDecide)
  const pillTone =
    approval.status === 'approved' || approval.status === 'executed'
      ? 'success'
      : approval.status === 'rejected' || approval.status === 'failed'
        ? 'error'
        : 'warning'

  const allowedActions = (['approve', 'reject', 'cancel'] as const).filter((action) =>
    action === 'approve' ? canApprove : action === 'reject' ? canReject : canCancel,
  )

  return (
    <div className="soha-chat-approval app-assistant-approval">
      {feedbackSlot}
      <div className="soha-chat-approval-head">
        <code className="soha-chat-approval-tool">{approval.toolName}</code>
        <span className={`soha-chat-pill is-${pillTone}`}>
          {STATUS_LABELS[approval.status] ?? approval.status}
        </span>
      </div>

      {approval.summary ? <p className="soha-chat-approval-summary">{approval.summary}</p> : null}

      {fields.length > 0 ? (
        <dl className="soha-chat-approval-fields">
          {fields.map((field) => (
            <div className="soha-chat-approval-field" key={field.key}>
              <dt>{field.key}</dt>
              <dd>{field.value}</dd>
            </div>
          ))}
        </dl>
      ) : null}

      <details className="soha-chat-approval-raw" open={!readOnly && pending}>
        <summary>{strings.showRawPayload}</summary>
        <pre>{rawPayload}</pre>
      </details>

      {rawOutput ? (
        <details className="soha-chat-approval-raw">
          <summary>{strings.actualOutputResult}</summary>
          <pre>{rawOutput}</pre>
        </details>
      ) : null}

      {continuesTask ? (
        <p className="soha-chat-approval-note">
          审批结果会继续推进原任务；助手等待领域执行与验收回执后再回答。
        </p>
      ) : null}

      {canAct && allowedActions.length > 0 ? (
        <div className="soha-chat-approval-actions">
          {allowedActions.map((action) => (
            <button
              className={`soha-chat-btn ${action === 'approve' ? 'is-primary' : action === 'reject' ? 'is-secondary' : 'is-ghost'}`}
              disabled={actionPending || actionBlocked}
              key={action}
              onClick={() => {
                if (action === 'approve') {
                  setConfirmOpen(true)
                } else {
                  void onDecide?.(action)
                }
              }}
              type="button"
            >
              {{ approve: '批准', reject: '拒绝', cancel: '取消申请' }[action]}
            </button>
          ))}

          <AlertDialog.Root onOpenChange={setConfirmOpen} open={confirmOpen}>
            <AlertDialog.Portal>
              <AlertDialog.Backdrop className="soha-chat-dialog-backdrop" />
              <AlertDialog.Popup className="soha-chat-dialog-popup soha-chat-solid">
                <AlertDialog.Title className="soha-chat-dialog-title">
                  批准并执行已保存的变更？
                </AlertDialog.Title>
                <div className="soha-chat-dialog-body">
                  <pre className="soha-chat-approval-confirm-pre">{rawPayload}</pre>
                </div>
                <div className="soha-chat-dialog-footer">
                  <AlertDialog.Close
                    className="soha-chat-btn is-secondary"
                    disabled={actionPending}
                    type="button"
                  >
                    返回
                  </AlertDialog.Close>
                  <button
                    className="soha-chat-btn is-primary"
                    disabled={actionPending}
                    onClick={() => {
                      void Promise.resolve(onDecide?.('approve')).finally(() => {
                        setConfirmOpen(false)
                      })
                    }}
                    type="button"
                  >
                    批准并执行
                  </button>
                </div>
              </AlertDialog.Popup>
            </AlertDialog.Portal>
          </AlertDialog.Root>
        </div>
      ) : null}
    </div>
  )
}
