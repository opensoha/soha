import { describe, expect, it, vi } from 'vitest'
import { normalizeManifest } from './normalize'

const deployment = { kind: 'Deployment', apiVersion: 'apps/v1', name: 'api', namespace: 'apps' }
const configMap = { kind: 'ConfigMap', apiVersion: 'v1', name: 'settings', namespace: 'apps' }

const deploymentManifest = `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
  namespace: apps
  uid: resource-one
  resourceVersion: "2"
  generation: 1
  creationTimestamp: 2026-12-01T00:00:00Z
  managedFields: [old-controller]
  annotations:
    deployment.kubernetes.io/revision: "2"
    kubectl.kubernetes.io/last-applied-configuration: old-snapshot
    app.example.com/config: stable
  labels: { app: api, tier: backend }
spec:
  replicas: 3
  template:
    metadata:
      annotations:
        kubectl.kubernetes.io/restartedAt: 2026-12-01T00:00:00Z
    spec:
      containers:
        - name: api
          image: example/api:1
          command: [first, second]
          args: [first, second]
          env: [{ name: FIRST, value: "1" }, { name: SECOND, value: "$(FIRST)" }]
          volumeMounts: [{ name: a, mountPath: /a }, { name: b, mountPath: /b }]
      initContainers: [{ name: first, image: bootstrap }, { name: second, image: prepare }]
      volumes: [{ name: a, emptyDir: {} }, { name: b, emptyDir: {} }]
status: { availableReplicas: 3 }
`

describe('Kubernetes semantic comparison', () => {
  it('removes runtime noise across namespaces while retaining identity outside the comparison', () => {
    const staged = deploymentManifest
      .replace('namespace: apps', 'namespace: staging')
      .replace('resource-one', 'resource-two')
      .replace('resourceVersion: "2"', 'resourceVersion: "9"')
      .replace('2026-12-01', '2026-12-02')
      .replace('availableReplicas: 3', 'availableReplicas: 1')
      .replace('deployment.kubernetes.io/revision: "2"', 'deployment.kubernetes.io/revision: "10"')
      .replace('old-snapshot', 'new-snapshot')
      .replace('app: api, tier: backend', 'tier: backend, app: api')
      .replace(
        '{ name: a, mountPath: /a }, { name: b, mountPath: /b }',
        '{ name: b, mountPath: /b }, { name: a, mountPath: /a }',
      )
      .replace(
        '{ name: a, emptyDir: {} }, { name: b, emptyDir: {} }',
        '{ name: b, emptyDir: {} }, { name: a, emptyDir: {} }',
      )
    const original = normalizeManifest(deploymentManifest, deployment)
    const modified = normalizeManifest(staged, { ...deployment, namespace: 'staging' })

    expect(original.content).toBe(modified.content)
    expect(modified).toMatchObject({ uid: 'resource-two', resourceVersion: '9' })
    expect(original.content).toContain('app.example.com/config: stable')
    expect(original.content).not.toContain('status:')
    expect(original.content).not.toContain('last-applied-configuration')
  })

  it.each([
    ['command: [first, second]', 'command: [second, first]'],
    ['args: [first, second]', 'args: [second, first]'],
    [
      '{ name: FIRST, value: "1" }, { name: SECOND, value: "$(FIRST)" }',
      '{ name: SECOND, value: "$(FIRST)" }, { name: FIRST, value: "1" }',
    ],
    [
      '{ name: first, image: bootstrap }, { name: second, image: prepare }',
      '{ name: second, image: prepare }, { name: first, image: bootstrap }',
    ],
    ['replicas: 3', 'replicas: 2'],
  ])('preserves semantic differences in %s', (before, after) => {
    const original = normalizeManifest(deploymentManifest, deployment)
    const modified = normalizeManifest(deploymentManifest.replace(before, after), deployment)
    expect(original.content).not.toBe(modified.content)
  })

  it('matches typed Deployment responses that omit type metadata', () => {
    const legacy = deploymentManifest.replace('apiVersion: apps/v1\nkind: Deployment\n', '')
    expect(normalizeManifest(legacy, deployment).content).toBe(
      normalizeManifest(deploymentManifest, deployment).content,
    )
  })

  it('rejects different kinds and mismatched names or namespaces', () => {
    for (const target of [
      configMap,
      { ...deployment, name: 'other' },
      { ...deployment, namespace: 'other' },
    ]) {
      expect(() => normalizeManifest(deploymentManifest, target)).toThrow(
        expect.objectContaining({
          code: 'wrongIdentity',
        }),
      )
    }
  })

  it('compares ConfigMap strings by key and decoded binary by digest and byte count', () => {
    const metadata = 'kind: ConfigMap\nmetadata: { name: settings, namespace: apps }\n'
    const original = metadata + 'data: { file: "first", count: "1" }\nbinaryData: { blob: "YWJj" }'
    const reordered =
      metadata + 'data: { count: "1", file: "first" }\nbinaryData: { blob: "Y WJj" }'
    const changed = original.replace('YWJj', 'YWJk')
    const left = normalizeManifest(original, configMap)

    expect(normalizeManifest(reordered, configMap).content).toBe(left.content)
    expect(normalizeManifest(changed, configMap).content).not.toBe(left.content)
    expect(normalizeManifest(original.replace('first', 'second'), configMap).content).not.toBe(
      left.content,
    )
    expect(left.content).toContain('bytes: 3')
    expect(left.content).toContain(
      'sha256: ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
    )
    expect(left.content).not.toContain('YWJj')
    expect(() => normalizeManifest(original.replace('blob:', 'file:'), configMap)).toThrow(
      expect.objectContaining({ code: 'conflictingKey' }),
    )
    expect(() => normalizeManifest(original.replace('YWJj', '!'), configMap)).toThrow(
      expect.objectContaining({ code: 'invalidBinary' }),
    )
  })
  it('hashes decoded bytes when Web Crypto is unavailable on HTTP', () => {
    const manifest =
      'kind: ConfigMap\nmetadata: { name: settings, namespace: apps }\nbinaryData: { fixture: YWJj }'
    vi.stubGlobal('crypto', undefined)
    try {
      expect(normalizeManifest(manifest, configMap).content).toContain(
        'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
      )
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
