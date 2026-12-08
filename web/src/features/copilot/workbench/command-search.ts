import { queryOptions } from '@tanstack/react-query'
import type { WorkbenchMessageSearchPage } from '@opensoha/contracts/gen/ts/sohaapi'
import { api } from '@/services/api-client'
import type { ApiResponse } from '@/types'
import { workbenchKeys } from './keys'

export function chatMessageSearchQuery(owner: string | undefined, query: string, enabled: boolean) {
  const normalized = query.trim()
  return queryOptions({
    queryKey: workbenchKeys.messageSearch(owner, normalized, false),
    queryFn: () =>
      api.get<ApiResponse<WorkbenchMessageSearchPage>>(
        `/copilot/messages/search?${new URLSearchParams({ q: normalized, workspace: 'chat' })}`,
      ),
    enabled: Boolean(owner && normalized && enabled),
    retry: false,
    staleTime: 15_000,
  })
}
