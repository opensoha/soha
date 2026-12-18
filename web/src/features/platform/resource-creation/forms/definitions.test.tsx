import { isValidElement } from 'react'
import { createTargets } from '../catalog'
import { hasResourceCreateForm, loadResourceCreateForm } from '../registry'
import { describe, expect, it, vi } from 'vitest'
import { getResourceFormDefinition, resourceFormDefinitions } from './definitions'

describe('resource form registry', () => {
  it('registers the first supported resource families', () => {
    expect(Object.keys(resourceFormDefinitions)).toEqual([
      'Pod',
      'Deployment',
      'StatefulSet',
      'DaemonSet',
      'Job',
      'CronJob',
      'Service',
      'Ingress',
      'ConfigMap',
      'Secret',
      'PersistentVolumeClaim',
      'Namespace',
      'ServiceAccount',
    ])
  })

  it('uses the selected namespace for namespaced defaults and no namespace for Namespace', () => {
    const deployment = getResourceFormDefinition('Deployment')
    const namespace = getResourceFormDefinition('Namespace')
    expect(deployment?.defaultValues({ namespace: 'minio' })).toMatchObject({ namespace: 'minio' })
    expect(namespace?.defaultValues({ namespace: 'minio' })).not.toHaveProperty('namespace')
    expect(namespace?.scopeMode).toBe('cluster')
  })

  it('uses safe workload snapshot defaults for Jobs and CronJobs', () => {
    for (const kind of ['Job', 'CronJob'] as const) {
      expect(getResourceFormDefinition(kind)?.defaultValues({ namespace: 'ops' })).toMatchObject({
        inherit: ['environment', 'storage', 'resources', 'securityContext', 'scheduling'],
      })
    }
  })

  it('returns undefined for kinds without a guided form', () => {
    expect(getResourceFormDefinition('ReplicaSet')).toBeUndefined()
  })

  it('matches every available type to a dedicated form or a basic template', async () => {
    for (const { kind, apiVersion, scopeMode } of createTargets) {
      const form = await loadResourceCreateForm(kind, scopeMode)
      expect(form).toMatchObject({ kind, apiVersion, scopeMode })
      expect(hasResourceCreateForm(kind)).toBe(Object.hasOwn(resourceFormDefinitions, kind))
    }
  })

  it('uses form metadata and preserves the template body for basic forms', async () => {
    const lease = await loadResourceCreateForm('Lease', 'namespace')
    expect(
      lease.buildManifest({
        ...(lease.defaultValues({ namespace: 'minio' }) as object),
        name: 'leader',
        labels: [{ key: 'app', value: 'scheduler' }],
      }),
    ).toEqual({
      apiVersion: 'coordination.k8s.io/v1',
      kind: 'Lease',
      metadata: { name: 'leader', namespace: 'minio', labels: { app: 'scheduler' } },
      spec: { leaseDurationSeconds: 60 },
    })

    const storageClass = await loadResourceCreateForm('StorageClass', 'cluster')
    expect(storageClass.buildManifest({ name: 'shared', namespace: 'minio' })).toMatchObject({
      kind: 'StorageClass',
      metadata: { name: 'shared' },
    })
    expect(
      storageClass.buildManifest({ name: 'shared', namespace: 'minio' }).metadata,
    ).not.toHaveProperty('namespace')
  })

  it('builds the Pod with a container and the selected namespace', async () => {
    const form = await loadResourceCreateForm('Pod', 'namespace')
    expect(
      form.buildManifest({
        name: 'one',
        namespace: 'minio',
        containerName: 'app',
        image: 'nginx:1.27',
      }),
    ).toEqual({
      apiVersion: 'v1',
      kind: 'Pod',
      metadata: { name: 'one', namespace: 'minio' },
      spec: { containers: [{ name: 'app', image: 'nginx:1.27' }] },
    })
  })

  it('renders fields separately from creation requests', () => {
    const definition = getResourceFormDefinition('ConfigMap')
    const value = definition?.defaultValues({ namespace: 'minio' })
    const rendered = definition?.renderForm({
      value,
      onChange: vi.fn(),
    })
    expect(isValidElement(rendered)).toBe(true)
  })
})
