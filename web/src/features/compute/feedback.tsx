import { Space, Typography } from 'antd'
import type { ComputeDomain } from '@opensoha/contracts/gen/ts/sohaapi'
import { OperationFeedback as RequestOperationFeedback } from '@/components/request-feedback'
import type { OperationFeedbackProps } from '@/components/request-feedback'
import { latestSubmittedOperation } from '@/utils/query-feedback'
import { localeText, useI18n } from '@/i18n'

interface OperationReceipt {
  message: string
  taskId?: string
  taskIds?: string[]
  domain?: ComputeDomain
}

interface ComputeOperation {
  label: string
  readOnly?: boolean
  target?: string
  mutation: { isPending: boolean; isSuccess: boolean; error: Error | null; submittedAt: number }
  receipt?: OperationReceipt
}

export function ComputeMutationFeedback({ operations }: { operations: ComputeOperation[] }) {
  const latest = latestSubmittedOperation(operations)
  return latest ? (
    <ComputeOperationFeedback
      notificationKey={`soha-operation-${latest.mutation.submittedAt}-${latest.label}-${latest.target ?? ''}`}
      submittedAt={latest.mutation.submittedAt}
      label={latest.label}
      target={latest.target}
      pending={latest.mutation.isPending}
      error={latest.mutation.error}
      readOnly={latest.readOnly}
      receipt={latest.mutation.isSuccess ? latest.receipt : undefined}
    />
  ) : null
}

export function ComputeOperationFeedback({
  receipt,
  ...props
}: Omit<OperationFeedbackProps, 'receipt'> & { receipt?: OperationReceipt }) {
  const { localeCode } = useI18n()
  return (
    <RequestOperationFeedback
      {...props}
      receipt={
        receipt
          ? {
              message: receipt.message,
              evidence: (receipt.taskId ? [receipt.taskId] : (receipt.taskIds ?? [])).map(
                (taskId) => (
                  <Space wrap key={taskId}>
                    <Typography.Text copyable>{taskId}</Typography.Text>
                    <Typography.Text type="secondary">
                      {localeText(
                        localeCode,
                        '已在设置中心操作日志记录',
                        'Recorded in Settings operation logs',
                      )}
                    </Typography.Text>
                  </Space>
                ),
              ),
            }
          : undefined
      }
    />
  )
}
