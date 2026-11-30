import { queryOptions } from '@tanstack/react-query'
import { controlPlaneBackupApi } from './api'
import { controlPlaneBackupKeys } from './keys'

export const controlPlaneBackupQueries = {
  config: (enabled = true) =>
    queryOptions({
      queryKey: controlPlaneBackupKeys.config(),
      queryFn: controlPlaneBackupApi.config,
      enabled,
    }),
  records: (enabled = true, limit = 50) =>
    queryOptions({
      queryKey: controlPlaneBackupKeys.records(limit),
      queryFn: () => controlPlaneBackupApi.list(limit),
      enabled,
      refetchInterval: (query) => {
        const items = query.state.data
        return items?.some((item) => item.status === 'running') ? 5_000 : false
      },
      refetchIntervalInBackground: false,
    }),
}
