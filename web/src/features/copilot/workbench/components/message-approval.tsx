import { ReadFeedback } from '@/components/request-feedback'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { readableQueryData } from '@/utils/query-feedback'
import { ApprovalCard } from '@opensoha/chat-ui'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { gatewayApi } from '../../gateway/api'
import { gatewayKeys } from '../../gateway/keys'
import { gatewayQueries } from '../../gateway/queries'

export function MessageApproval({
  id,
  continuesTask = false,
}: {
  id: string
  continuesTask?: boolean
}) {
  const client = useQueryClient()
  const snapshot = usePermissionSnapshot().data?.data
  const canView = hasPermission(snapshot, 'ai.gateway.approvals.view')
  const query = useQuery({
    ...gatewayQueries.approvals(
      {
        id,
        status: '',
        actor: '',
        aiClientId: '',
        toolName: '',
        riskLevel: '',
        strategy: '',
        from: '',
        to: '',
      },
      canView,
    ),
    refetchInterval: (state) =>
      !state.state.error &&
      state.state.data?.data?.some((item) => ['pending', 'approved'].includes(item.status))
        ? 4000
        : false,
  })
  const request = readableQueryData(query)?.data?.find((item) => item.id === id)
  const decide = useOperationMutation(
    {
      mutationFn: (input: { id: string; action: 'approve' | 'reject' | 'cancel' }) =>
        gatewayApi.approvals.decide(input.id, input.action),
      onSettled: () => client.invalidateQueries({ queryKey: gatewayKeys.all }),
    },
    { label: ['提交审批决定', 'Submit approval decision'], target: (input) => input.id },
  )

  return (
    <div className="soha-ai-approval">
      <ApprovalCard
        actionBlocked={Boolean(decide.blocked || query.isError)}
        actionPending={decide.isPending}
        approval={
          request
            ? {
                id: request.id,
                toolName: request.toolName,
                status: request.status,
                summary: request.summary,
                toolInput: request.toolInput,
                output: request.output,
                expiresAt: request.expiresAt,
              }
            : undefined
        }
        canApprove={hasPermission(snapshot, 'ai.gateway.approvals.approve')}
        canCancel={hasPermission(snapshot, 'ai.gateway.approvals.cancel')}
        canReject={hasPermission(snapshot, 'ai.gateway.approvals.reject')}
        canView={canView}
        continuesTask={continuesTask}
        error={query.isError}
        feedbackSlot={
          <>
            <ReadFeedback query={query} label="审批" />
            {decide.feedback}
          </>
        }
        loading={query.isPending}
        onDecide={async (action) => {
          try {
            await decide.mutateAsync({ id, action })
          } catch {
            /* The persistent receipt remains visible after confirmation closes. */
          }
        }}
        onRetry={() => void query.refetch()}
      />
    </div>
  )
}
