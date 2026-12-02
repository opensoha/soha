import { ContextFeedback } from '@/components/context-feedback'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { api } from '@/services/api-client'
import { writeOutcomeUnknown } from '@/utils/query-feedback'
import type {
  AssistantMeshInquiry,
  AssistantMeshInquiryEnvelope,
  AssistantMeshReuseFeedbackInput,
  AssistantMeshReuseFeedbackOutcome,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { Button, Flex, Segmented, Space, Typography } from 'antd'
import { useEffect, useRef, useState } from 'react'

import { readReceptionInquiry, receptionInquiryPath } from './assistant-reception-inquiry'

const { Text } = Typography

const OUTCOME_OPTIONS: { label: string; value: AssistantMeshReuseFeedbackOutcome }[] = [
  { label: '已解决', value: 'resolved' },
  { label: '不适用', value: 'not_applicable' },
  { label: '缺少诊断信息', value: 'missing_diagnostic' },
]

function outcomeLabel(outcome: AssistantMeshReuseFeedbackOutcome) {
  return OUTCOME_OPTIONS.find((option) => option.value === outcome)?.label ?? outcome
}

function feedbackSummary(inquiry: AssistantMeshInquiry) {
  const feedback = inquiry.reuseFeedback
  if (!feedback) return ''
  const independent =
    feedback.outcome === 'resolved' && feedback.independent !== undefined
      ? ` · ${feedback.independent ? '独立解决' : '非独立解决'}`
      : ''
  const reportedAt = Number.isNaN(Date.parse(feedback.reportedAt))
    ? ''
    : ` · ${new Date(feedback.reportedAt).toLocaleString('zh-CN')}`
  return `${outcomeLabel(feedback.outcome)}${independent}${reportedAt}`
}

function errorText(error: unknown) {
  return error instanceof Error ? error.message : '请求失败，请稍后重试'
}

export function InquiryReuseFeedback({
  inquiry,
  onSaved,
}: {
  inquiry: AssistantMeshInquiry
  onSaved: (inquiry: AssistantMeshInquiry) => Promise<void>
}) {
  if (!inquiry.reuseFeedbackAvailable) return null
  return <ReuseFeedbackForm key={inquiry.id} inquiry={inquiry} onSaved={onSaved} />
}

function ReuseFeedbackForm({
  inquiry,
  onSaved,
}: {
  inquiry: AssistantMeshInquiry
  onSaved: (inquiry: AssistantMeshInquiry) => Promise<void>
}) {
  const [outcome, setOutcome] = useState(inquiry.reuseFeedback?.outcome)
  const [independent, setIndependent] = useState(inquiry.reuseFeedback?.independent)
  const originalReportedAt = useRef<string>(undefined)
  const [checked, setChecked] = useState<{
    input: AssistantMeshReuseFeedbackInput
    retry: boolean
  }>()
  const [verifiedRetry, setVerifiedRetry] = useState<AssistantMeshReuseFeedbackInput>()
  const [checking, setChecking] = useState(false)

  useEffect(() => {
    setOutcome(inquiry.reuseFeedback?.outcome)
    setIndependent(inquiry.reuseFeedback?.independent)
  }, [inquiry.reuseFeedback?.outcome, inquiry.reuseFeedback?.independent])

  const checkReceipt = async (input: AssistantMeshReuseFeedbackInput) => {
    setChecking(true)
    try {
      const authoritative = await readReceptionInquiry(inquiry.id)
      if (authoritative?.id !== inquiry.id || authoritative.callerId !== inquiry.callerId) return
      const receipt = authoritative.reuseFeedback
      const accepted =
        receipt?.outcome === input.outcome && receipt.independent === input.independent
      const safeRetry =
        Boolean(authoritative.reuseFeedbackAvailable) &&
        !accepted &&
        receipt?.reportedAt === originalReportedAt.current
      await onSaved(authoritative)
      setChecked({ input, retry: safeRetry })
    } catch {
      // Keep the write fenced until the current inquiry can be read.
    } finally {
      setChecking(false)
    }
  }

  const reuse = useOperationMutation(
    {
      mutationFn: async (input: AssistantMeshReuseFeedbackInput) =>
        (
          await api.put<AssistantMeshInquiryEnvelope>(
            `${receptionInquiryPath(inquiry.id)}/reuse-feedback`,
            input,
          )
        ).data,
      onSuccess: onSaved,
      onError: (error, input) => (writeOutcomeUnknown(error) ? checkReceipt(input) : undefined),
    },
    {
      label: ['保存复用反馈', 'Save reuse feedback'],
      target: () => inquiry.question.slice(0, 40) || '问询答复',
    },
  )
  const { outcomeUnknown, resolveUnknown } = reuse
  useEffect(() => {
    if (!checked || !outcomeUnknown) return
    resolveUnknown(checked.input)
    setVerifiedRetry(checked.retry ? checked.input : undefined)
    setChecked(undefined)
  }, [checked, outcomeUnknown, resolveUnknown])

  const valid = Boolean(outcome) && (outcome !== 'resolved' || independent !== undefined)
  const current = feedbackSummary(inquiry)
  const safeRetry =
    inquiry.reuseFeedback?.reportedAt === originalReportedAt.current ? verifiedRetry : undefined
  const blocked = reuse.blocked || Boolean(safeRetry)

  const submit = () => {
    if (!outcome || !valid || blocked) return
    originalReportedAt.current = inquiry.reuseFeedback?.reportedAt
    setVerifiedRetry(undefined)
    reuse.mutate({ outcome, ...(outcome === 'resolved' ? { independent } : {}) })
  }

  const retry = () => {
    if (!safeRetry || reuse.blocked) return
    setVerifiedRetry(undefined)
    reuse.mutate(safeRetry)
  }

  return (
    <Space orientation="vertical" size={8} style={{ width: '100%' }}>
      <Text strong>经验卡复用反馈</Text>
      {current ? <Text type="secondary">已记录：{current}</Text> : null}
      <Segmented
        aria-label="经验卡复用结果"
        options={OUTCOME_OPTIONS}
        value={outcome ?? ''}
        disabled={blocked}
        onChange={(value) => {
          setOutcome(value as AssistantMeshReuseFeedbackOutcome)
          setIndependent(undefined)
        }}
      />
      {outcome === 'resolved' ? (
        <Flex gap={8} align="center" wrap="wrap">
          <Text>是否独立解决</Text>
          <Segmented
            aria-label="是否独立解决"
            options={[
              { label: '是', value: 'yes' },
              { label: '否', value: 'no' },
            ]}
            value={independent === undefined ? '' : independent ? 'yes' : 'no'}
            disabled={blocked}
            onChange={(value) => setIndependent(value === 'yes')}
          />
        </Flex>
      ) : null}
      {reuse.outcomeUnknown && reuse.variables ? (
        <ContextFeedback
          type="warning"
          title="复用反馈结果待确认"
          action={
            <Button
              loading={checking}
              onClick={() => reuse.variables && void checkReceipt(reuse.variables)}
            >
              核对反馈回执
            </Button>
          }
        />
      ) : safeRetry ? (
        <ContextFeedback
          type="warning"
          title="服务端尚未记录此次反馈"
          action={<Button onClick={retry}>重试反馈</Button>}
        />
      ) : reuse.isError ? (
        <ContextFeedback
          type="error"
          title="复用反馈保存失败"
          description={errorText(reuse.error)}
        />
      ) : null}
      <Flex gap={8} wrap="wrap">
        <Button
          type="primary"
          loading={reuse.isPending}
          disabled={blocked || !valid}
          onClick={submit}
        >
          提交复用反馈
        </Button>
      </Flex>
      {reuse.feedback}
    </Space>
  )
}
