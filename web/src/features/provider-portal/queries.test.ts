import { afterEach, describe, expect, it, vi } from 'vitest'
import { providerPortalApi } from './api'
import { providerPortalKeys } from './keys'
import { providerPortalQueries } from './queries'

async function executeQuery(options: { queryFn?: unknown }) {
  if (typeof options.queryFn !== 'function') throw new Error('Expected a query function')
  return options.queryFn({} as never)
}

describe('providerPortalQueries', () => {
  afterEach(() => vi.restoreAllMocks())

  it('requests the normalized inbox filters and takes one item for the shared count', async () => {
    const listInbox = vi.spyOn(providerPortalApi, 'listPortalInbox').mockResolvedValue({} as never)
    const options = providerPortalQueries.inbox({ view: 'submitted', query: ' prod ' }, false)

    expect(options.enabled).toBe(false)
    await executeQuery(options)
    expect(listInbox).toHaveBeenLastCalledWith({ view: 'submitted', query: 'prod' })

    const summary = providerPortalQueries.inboxSummary()
    expect(summary.queryKey).toEqual(providerPortalKeys.inbox({ limit: 1 }))
    await executeQuery(summary)
    expect(listInbox).toHaveBeenLastCalledWith({ view: 'actionable', limit: 1 })
  })

  it('returns unwrapped domain values from all query factories', async () => {
    const bootstrap = { applications: [] }
    const applications = [{ id: 'app-1' }]
    vi.spyOn(providerPortalApi, 'bootstrap').mockResolvedValue(bootstrap as never)
    vi.spyOn(providerPortalApi, 'applications').mockResolvedValue(applications as never)

    await expect(executeQuery(providerPortalQueries.bootstrap())).resolves.toBe(bootstrap)
    await expect(executeQuery(providerPortalQueries.applications())).resolves.toBe(applications)
  })

  it('uses normalized detail IDs in keys and API calls', async () => {
    const application = vi
      .spyOn(providerPortalApi, 'application')
      .mockResolvedValue({ id: 'app-1' } as never)
    const detailOptions = providerPortalQueries.application(' app-1 ')

    expect(detailOptions.queryKey).toEqual(providerPortalKeys.application('app-1'))
    await executeQuery(detailOptions)

    expect(application).toHaveBeenCalledWith('app-1')
    expect(providerPortalQueries.application(' ').enabled).toBe(false)
    expect(providerPortalQueries.bootstrap(false).enabled).toBe(false)
  })
})
