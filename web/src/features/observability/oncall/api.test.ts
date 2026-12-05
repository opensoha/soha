import { beforeEach, describe, expect, it, vi } from 'vitest'
import { observabilityOncallApi } from './api'

const apiMocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/services/api-client', () => ({ api: apiMocks }))

describe('on-call api', () => {
  beforeEach(() => vi.clearAllMocks())

  it('preserves board and settings endpoints', async () => {
    apiMocks.get.mockResolvedValue({ data: [] })
    await Promise.all([
      observabilityOncallApi.listUsers(),
      observabilityOncallApi.listSchedules(),
      observabilityOncallApi.listRotations(),
      observabilityOncallApi.listEscalationPolicies(),
      observabilityOncallApi.listRoutes(),
      observabilityOncallApi.listTasks(),
    ])
    expect(apiMocks.get.mock.calls.map(([path]) => path)).toEqual([
      '/access/users',
      '/oncall/schedules',
      '/oncall/rotations',
      '/oncall/escalation-policies',
      '/oncall/assignment-rules',
      '/oncall/tasks?status=pending&status=acknowledged',
    ])
  })

  it('writes assignment rules through canonical /oncall/assignment-rules', async () => {
    apiMocks.post.mockResolvedValue({})
    apiMocks.put.mockResolvedValue({})
    const payload = {
      name: 'Critical',
      integrationId: '',
      integrationType: '',
      businessLineId: '',
      alertCategory: '',
      alertName: '',
      severity: 'critical',
      service: '',
      role: '',
      matchers: { severity: 'critical' },
      groupBy: ['service'],
      targetType: 'schedule' as const,
      targetRef: 'schedule-1',
      routeOrder: 10,
      priority: 20,
      enabled: true,
    }
    await observabilityOncallApi.createRoute(payload)
    await observabilityOncallApi.updateRoute({ id: 'rule-1', payload })
    expect(apiMocks.post).toHaveBeenCalledWith('/oncall/assignment-rules', payload)
    expect(apiMocks.put).toHaveBeenCalledWith('/oncall/assignment-rules/rule-1', payload)
  })
})
