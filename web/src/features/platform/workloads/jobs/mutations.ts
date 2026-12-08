import { mutationOptions, type QueryClient } from '@tanstack/react-query'
import { workloadKeys } from '@/features/platform/workloads/shared/keys'
import { deleteJob, rerunJob } from './api'
import type { JobTarget, RerunJobVariables } from './types'

async function invalidateJobCaches(queryClient: QueryClient, target: JobTarget) {
  await Promise.all([
    queryClient.invalidateQueries({ queryKey: workloadKeys.lists('jobs') }),
    queryClient.invalidateQueries({
      queryKey: workloadKeys.detail('jobs', target.scope, target.name),
    }),
    queryClient.invalidateQueries({ queryKey: workloadKeys.lists('pods') }),
    queryClient.invalidateQueries({ queryKey: workloadKeys.details('cronjobs') }),
  ])
}

export const jobMutations = {
  rerun: (queryClient: QueryClient) =>
    mutationOptions<Awaited<ReturnType<typeof rerunJob>>, Error, RerunJobVariables>({
      mutationKey: [...workloadKeys.resource('jobs'), 'rerun'] as const,
      mutationFn: rerunJob,
      onSuccess: (_data, variables) => invalidateJobCaches(queryClient, variables),
    }),
  remove: (queryClient: QueryClient) =>
    mutationOptions({
      mutationKey: [...workloadKeys.resource('jobs'), 'delete'] as const,
      mutationFn: deleteJob,
      onSuccess: (_data, variables) => invalidateJobCaches(queryClient, variables),
    }),
}
