import { ContextFeedback } from '@/components/context-feedback'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { ReadFeedback, requestErrorMessage } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { useI18n } from '@/i18n'
import { ApiError } from '@/services/api-error'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { useDocumentHidden } from '@/utils/use-document-hidden'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Modal, Space, Typography } from 'antd'
import { useEffect, useState } from 'react'
import { observationDuration, retryStage, type RetryAttempt, type RetryTarget } from './model'
import {
  invalidateTLSCertificates,
  retryTLSCertificateMutation,
  tlsRetryObservationQuery,
} from './queries'

export function RetryConfirmation({
  target,
  allowed,
  onClose,
  onAttempt,
}: {
  target: RetryTarget
  allowed: boolean
  onClose: () => void
  onAttempt: (attempt: RetryAttempt) => void
}) {
  const zh = useI18n().localeCode === 'zh_CN'
  const localeCode = zh ? 'zh_CN' : 'en_US'
  const client = useQueryClient()
  const { clusterId, item } = target
  const identity = `${item.manager.namespace}/${item.manager.name}`
  const label = zh ? '重试签发' : 'Retry issuance'
  const operation = useOperationMutation(retryTLSCertificateMutation(client), {
    label: ['重试签发', 'Retry issuance'],
    target: ({ clusterId, item }) =>
      `${clusterId} / ${item.manager.namespace}/${item.manager.name}`,
    notifyOnSuccess: false,
  })
  const { mutateAsync } = operation
  const conflict = operation.error instanceof ApiError && operation.error.status === 409
  const noPermission = operation.error instanceof ApiError && operation.error.status === 403

  useEffect(() => {
    if (!conflict && !noPermission) return
    void invalidateTLSCertificates(client, clusterId)
  }, [client, clusterId, conflict, noPermission])

  useEffect(() => {
    if (!operation.outcomeUnknown) return
    onAttempt({
      target,
      outcome: 'unknown',
      acceptedAt: new Date(operation.submittedAt).toISOString(),
      submittedAt: operation.submittedAt,
    })
  }, [onAttempt, operation.outcomeUnknown, operation.submittedAt, target])

  const submit = async () => {
    const submittedAt = Date.now()
    try {
      const result = await mutateAsync(target)
      onAttempt({
        target,
        outcome: result.outcome,
        acceptedAt: result.acceptedAt,
        submittedAt,
      })
    } catch {
      // The mutation owns feedback and the uncertain submission fence.
    }
  }

  return (
    <Modal
      open
      style={viewportModalStyle}
      styles={operationModalStyles}
      title={label}
      okText={label}
      cancelText={zh ? '取消' : 'Cancel'}
      closeIcon={operation.isPending ? false : undefined}
      mask={{ closable: false }}
      keyboard={!operation.isPending}
      okButtonProps={{ disabled: !allowed || conflict || noPermission || operation.blocked }}
      cancelButtonProps={{ disabled: operation.isPending }}
      confirmLoading={operation.isPending}
      onCancel={onClose}
      onOk={() => void submit()}
    >
      {operation.feedback}
      <Space orientation="vertical">
        <Typography.Text strong>{identity}</Typography.Text>
        <Typography.Text>
          {zh
            ? `将请求 cert-manager 为 ${item.namespace}/${item.secretName} 重新签发证书。操作仅更新 Certificate 状态，域名和 Secret 配置保持原样。`
            : `This requests reissuance for ${item.namespace}/${item.secretName} from cert-manager. The request updates Certificate status and preserves domains and Secret configuration.`}
        </Typography.Text>
        {operation.error && (
          <ContextFeedback
            type={conflict ? 'warning' : 'error'}
            title={
              conflict
                ? zh
                  ? '证书已被其他操作更新。请关闭弹窗，核对最新记录后重试。'
                  : 'The Certificate changed. Close this dialog and review the refreshed record before retrying.'
                : requestErrorMessage(operation.error, localeCode)
            }
          />
        )}
      </Space>
    </Modal>
  )
}

export function RetryObservation({
  attempt,
  visibility,
  onSettled,
}: {
  attempt: RetryAttempt
  visibility: string
  onSettled: (attempt: RetryAttempt) => void
}) {
  const client = useQueryClient()
  const zh = useI18n().localeCode === 'zh_CN'
  const hidden = useDocumentHidden()
  const [timedOut, setTimedOut] = useState(false)
  const query = useQuery(tlsRetryObservationQuery(attempt, hidden, visibility))
  const data = readableQueryData(query)
  const stage = retryStage(attempt, data, timedOut ? Number.POSITIVE_INFINITY : Date.now())
  const terminal = stage === 'failed' || stage === 'new_secret'
  const { clusterId, item } = attempt.target
  useEffect(() => {
    if (terminal) return
    const timeout = window.setTimeout(
      () => setTimedOut(true),
      Math.max(0, attempt.submittedAt + observationDuration - Date.now()),
    )
    return () => window.clearTimeout(timeout)
  }, [attempt.submittedAt, terminal])
  useEffect(() => {
    if (!terminal) return
    void invalidateTLSCertificates(client, clusterId)
    onSettled(attempt)
  }, [attempt, client, clusterId, onSettled, terminal])

  if (queryAccessDenied(query))
    return (
      <ReadFeedback query={query} label={zh ? '证书重试观察' : 'Certificate retry observation'} />
    )

  const labels = zh
    ? {
        accepted: '已受理',
        issuing: '签发中',
        issued: '已签发',
        new_secret: 'Secret 已更新',
        failed: '签发失败',
        unknown: '结果未知',
      }
    : {
        accepted: 'Accepted',
        issuing: 'Issuing',
        issued: 'Issued',
        new_secret: 'Secret updated',
        failed: 'Issuance failed',
        unknown: 'Outcome unknown',
      }
  const tones = {
    accepted: 'acknowledged',
    issuing: 'progressing',
    issued: 'success',
    new_secret: 'success',
    failed: 'failed',
    unknown: 'unknown',
  }
  return (
    <div className="soha-tls-observation">
      <ReadFeedback query={query} label={zh ? '证书重试观察' : 'Certificate retry observation'} />
      <div className="soha-tls-observation__line" aria-live="polite">
        <Typography.Text strong>
          {item.manager.namespace}/{item.manager.name}
        </Typography.Text>
        <StatusTag value={tones[stage]} label={labels[stage]} />
        <Typography.Text type="secondary">
          {attempt.outcome === 'accepted'
            ? zh
              ? '受理时间'
              : 'Accepted at'
            : zh
              ? '提交时间'
              : 'Submitted'}{' '}
          · {formatDateTime(attempt.acceptedAt)}
        </Typography.Text>
        {data?.observedAt && (
          <Typography.Text type="secondary">
            {zh ? '观测时间' : 'Observed'} · {formatDateTime(data.observedAt)}
          </Typography.Text>
        )}
      </div>
      {stage === 'issued' && (
        <Typography.Text type="secondary">
          {zh
            ? '等待观察到 TLS Secret 中的证书更新。'
            : 'Waiting to observe the updated certificate in the TLS Secret.'}
        </Typography.Text>
      )}
      {stage === 'new_secret' && (
        <Typography.Text type="secondary">
          {zh
            ? '已观察到 Secret 中的公开证书变化。入口的实际证书请在连接时核对。'
            : 'A certificate change was observed in the Secret. Verify the certificate served by the endpoint separately.'}
        </Typography.Text>
      )}
      {stage === 'failed' && data?.item?.manager?.reason && (
        <Typography.Text type="danger">{data.item.manager.reason}</Typography.Text>
      )}
      {!terminal && (timedOut || stage === 'unknown' || data?.incomplete || query.isError) && (
        <div className="soha-tls-observation__line">
          <Typography.Text type="secondary">
            {zh
              ? '暂未确认签发结果。请核对原请求并等待新的观测。'
              : 'The issuance outcome could not be confirmed. Check the original request and look for a new observation.'}
          </Typography.Text>
          <Button size="small" loading={query.isFetching} onClick={() => void query.refetch()}>
            {zh ? '重新核对' : 'Check again'}
          </Button>
        </div>
      )}
    </div>
  )
}
