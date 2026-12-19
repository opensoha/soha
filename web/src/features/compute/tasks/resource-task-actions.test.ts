import { describe, expect, it } from 'vitest'
import {
  fromDockerOperation,
  fromVirtualizationOperation,
  latestTaskForResource,
} from './resource-task-actions'

describe('latestTaskForResource', () => {
  it('matches kind and id on the same normalized resource reference', () => {
    const tasks = [
      fromDockerOperation({
        id: 'newest-other',
        projectId: 'project-2',
        status: 'running',
      }),
      fromDockerOperation({
        id: 'match',
        projectId: 'project-1',
        status: 'failed',
      }),
      fromVirtualizationOperation({
        id: 'virt-op',
        connectionId: 'conn-1',
        vmId: 'vm-1',
        status: 'queued',
      }),
    ]

    expect(latestTaskForResource(tasks, 'project', 'project-1')?.id).toBe('match')
    expect(latestTaskForResource(tasks, 'project', 'project-1')?.availableActions).toContain('retry')
    expect(latestTaskForResource(tasks, 'runtime_host', 'project-1')).toBeUndefined()
    expect(latestTaskForResource(tasks, 'connection', 'conn-1')?.id).toBe('virt-op')
    expect(latestTaskForResource(tasks, 'vm', 'vm-1')?.availableActions).toContain('cancel')
  })
})
