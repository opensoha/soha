import { MetadataTag, StatusTag } from '@/components/status-tag'
import { localeText, useI18n } from '@/i18n'
import { formatDateTime } from '@/utils/time'
import { ArrowRightOutlined } from '@ant-design/icons'
import { Button, Input } from 'antd'
import { useId, useState } from 'react'
import { Link } from 'react-router-dom'
import type { PortalInboxDecisionInput, PortalInboxItem } from '../shared/types'
import { inboxCategories, inboxPriorities, inboxRisks, inboxStatuses } from './inbox-labels'

interface InboxDetailPanelProps {
  blocked: boolean
  item: PortalInboxItem
  ownRequest: boolean
  pendingDecision?: PortalInboxDecisionInput['decision']
  onDecision: (input: PortalInboxDecisionInput) => void
}

export function InboxDetailPanel({
  blocked,
  item,
  ownRequest,
  pendingDecision,
  onDecision,
}: InboxDetailPanelProps) {
  const { localeCode } = useI18n()
  const text = (zh: string, en: string) => localeText(localeCode, zh, en)
  const topicId = useId()
  const formInputId = useId()
  const [editor, setEditor] = useState<PortalInboxDecisionInput['decision'] | null>(null)
  const [draft, setDraft] = useState('')
  const pending = item.status === 'pending'
  const canApprove = pending && !ownRequest && item.canApprove
  const canReject = pending && !ownRequest && item.canReject
  const canReply = pending && !ownRequest && item.canReply
  const isRecovery = item.subKind === 'network_admission'
  const approvalHasComment = isRecovery || item.subKind === 'delivery_plan'
  const currentEditor =
    (editor === 'approve' && canApprove) ||
    (editor === 'reject' && canReject) ||
    (editor === 'reply' && canReply)
      ? editor
      : null
  const requiresText =
    currentEditor === 'reply' ||
    (currentEditor === 'reject' && item.requiresReasonOnReject) ||
    (currentEditor === 'approve' && isRecovery)
  const digest = item.expectedDigest ? { expectedDigest: item.expectedDigest } : {}
  const approveLabel = isRecovery ? text('恢复访问', 'Restore access') : text('批准', 'Approve')
  const content = draft.trim()
  const validTarget =
    item.targetPath.startsWith('/') &&
    !item.targetPath.startsWith('//') &&
    !/[\\\r\n\t]/.test(item.targetPath)
  const details = [
    [text('申请人', 'Requester'), item.requesterName || item.requesterId],
    [text('部门', 'Department'), item.requesterDepartment],
    [text('资源', 'Resource'), item.resourceName],
    [text('环境 / 范围', 'Environment / Scope'), item.environmentOrScope],
    [text('提交时间', 'Submitted'), formatDateTime(item.createdAt)],
    [text('到期时间', 'Expires'), formatDateTime(item.expiresAt)],
  ]

  function openEditor(next: typeof editor) {
    setDraft('')
    setEditor(next)
  }

  return (
    <article className="soha-inbox-detail" aria-labelledby={topicId}>
      <header className="soha-inbox-detail__head">
        <div className="soha-inbox-detail__marks">
          <MetadataTag label={text(...inboxCategories[item.category].label)} />
          <StatusTag label={text(...inboxStatuses[item.status])} value={item.status} />
          <StatusTag
            label={text(...inboxPriorities[item.priority])}
            value={item.priority === 'urgent' ? 'critical' : item.priority}
          />
          {item.riskLevel ? (
            <StatusTag label={text(...inboxRisks[item.riskLevel])} value={item.riskLevel} />
          ) : null}
        </div>
        <h2 id={topicId}>{item.title}</h2>
        {item.summary ? <p>{item.summary}</p> : null}
      </header>

      <div className="soha-inbox-detail__body">
        <dl className="soha-inbox-facts">
          {details.map(([label, value]) => (
            <div key={label}>
              <dt>{label}</dt>
              <dd>{value || '—'}</dd>
            </div>
          ))}
        </dl>
        {item.metadata?.length ? (
          <section className="soha-inbox-metadata">
            <h3>{text('来源详情', 'Source details')}</h3>
            <dl className="soha-inbox-facts">
              {item.metadata.map(({ key, label, value }) => (
                <div key={key}>
                  <dt>{label || key}</dt>
                  <dd>{value || '—'}</dd>
                </div>
              ))}
            </dl>
          </section>
        ) : null}
        {validTarget ? (
          <Link className="soha-portal-inbox-link" to={item.targetPath}>
            {text('跳转源工作台查看', 'Open source workbench')}
            <ArrowRightOutlined aria-hidden="true" />
          </Link>
        ) : null}
      </div>

      <footer className="soha-inbox-detail__actions">
        {canApprove || canReject || canReply ? (
          <>
            {currentEditor ? (
              <form
                className="soha-inbox-decision-editor"
                onSubmit={(event) => {
                  event.preventDefault()
                  if (blocked || (requiresText && !content)) return
                  onDecision(
                    currentEditor === 'reply'
                      ? { decision: 'reply', replyContent: content }
                      : { decision: currentEditor, reason: content || undefined, ...digest },
                  )
                }}
              >
                <label htmlFor={formInputId}>
                  {currentEditor === 'reply'
                    ? text('回复内容（必填）', 'Reply (required)')
                    : currentEditor === 'approve'
                      ? isRecovery
                        ? text('恢复原因（必填）', 'Recovery reason (required)')
                        : text('审批意见', 'Approval comment')
                      : requiresText
                        ? text('驳回原因（必填）', 'Rejection reason (required)')
                        : text('驳回原因（选填）', 'Rejection reason (optional)')}
                </label>
                <Input.TextArea
                  id={formInputId}
                  autoSize={{ minRows: 2, maxRows: 5 }}
                  aria-required={requiresText}
                  autoFocus
                  disabled={blocked}
                  value={draft}
                  onChange={(event) => setDraft(event.target.value)}
                />
                <div className="soha-inbox-decision-buttons">
                  <Button disabled={blocked} onClick={() => openEditor(null)} size="small">
                    {text('取消', 'Cancel')}
                  </Button>
                  <Button
                    danger={currentEditor === 'reject'}
                    disabled={blocked || (requiresText && !content)}
                    htmlType="submit"
                    loading={pendingDecision === currentEditor}
                    size="small"
                    type="primary"
                  >
                    {currentEditor === 'reject'
                      ? text('确认驳回', 'Confirm rejection')
                      : currentEditor === 'approve'
                        ? approveLabel
                        : text('发送回复', 'Send reply')}
                  </Button>
                </div>
              </form>
            ) : (
              <div className="soha-inbox-decision-buttons">
                {canReject ? (
                  <Button
                    danger
                    disabled={blocked}
                    onClick={() => openEditor('reject')}
                    size="small"
                  >
                    {text('驳回', 'Reject')}
                  </Button>
                ) : null}
                {canReply ? (
                  <Button
                    disabled={blocked}
                    onClick={() => openEditor('reply')}
                    size="small"
                    type={canApprove ? 'default' : 'primary'}
                  >
                    {text('回复处理', 'Reply')}
                  </Button>
                ) : null}
                {canApprove ? (
                  <Button
                    disabled={blocked}
                    loading={pendingDecision === 'approve'}
                    onClick={() =>
                      approvalHasComment
                        ? openEditor('approve')
                        : onDecision({ decision: 'approve', ...digest })
                    }
                    size="small"
                    type="primary"
                  >
                    {approveLabel}
                  </Button>
                ) : null}
              </div>
            )}
          </>
        ) : (
          <p className="soha-inbox-detail__readonly">
            {ownRequest
              ? pending && item.category !== 'heya'
                ? text(
                    '申请回执 · 申请人不能审批自己的申请。',
                    'Request receipt · Self-approval is prohibited.',
                  )
                : text(
                    '申请回执 · 可在此查看处理状态。',
                    'Request receipt · Follow the decision here.',
                  )
              : text('此事项仅供查看。', 'This item is read-only.')}
          </p>
        )}
      </footer>
    </article>
  )
}
