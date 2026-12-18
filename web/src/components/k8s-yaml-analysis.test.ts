import { describe, expect, it } from 'vitest'
import { analyzeK8sYaml } from './k8s-yaml-analysis'

describe('analyzeK8sYaml', () => {
  it('finds each Kubernetes document and skips empty documents', () => {
    const source = [
      '---',
      '# otherwise empty document',
      '---',
      'apiVersion: v1',
      'kind: ConfigMap',
      'metadata: { name: settings, namespace: default }',
      'data:',
      '  fixture: |',
      '    ---',
      '---',
      'apiVersion: example.org/v1beta1',
      'kind: Workflow',
      'metadata: { generateName: review- }',
      'spec: { replicas: dynamic, custom: true }',
    ].join('\n')

    expect(analyzeK8sYaml(source, false)).toEqual({
      resources: [
        { apiVersion: 'v1', kind: 'ConfigMap', name: 'settings', namespace: 'default', line: 4 },
        {
          apiVersion: 'example.org/v1beta1',
          kind: 'Workflow',
          name: 'review-',
          namespace: '',
          line: 11,
        },
      ],
      issues: [],
    })
  })

  it('locates syntax and duplicate-key errors without including Secret payloads', () => {
    const source = [
      'apiVersion: v1',
      'kind: Secret',
      'metadata: { name: private }',
      'stringData:',
      '  private-key: sensitive-sample',
      '  private-key: other-sample',
      '---',
      'apiVersion: v1',
      'kind: ConfigMap',
      'metadata:',
      '\tname: settings',
    ].join('\n')
    const { issues } = analyzeK8sYaml(source, true)

    expect(issues).toEqual(
      expect.arrayContaining([
        { line: 6, column: 3, message: '此处有重复的 YAML 键。', source: 'syntax' },
        { line: 11, column: 1, message: 'YAML 缩进必须使用空格。', source: 'syntax' },
      ]),
    )
    expect(JSON.stringify(issues)).not.toMatch(/private-key|sensitive-sample|other-sample/)
  })

  it('locates missing fields and mismatched known field types', () => {
    const source = [
      'apiVersion: apps/v1',
      'kind: Deployment',
      'metadata:',
      '  namespace: 123',
      '  labels: { environment: true }',
      'spec:',
      '  replicas: "3"',
    ].join('\n')

    expect(analyzeK8sYaml(source, false).issues).toEqual(
      expect.arrayContaining([
        { line: 4, column: 14, message: 'metadata.namespace must be a string.', source: 'field' },
        expect.objectContaining({
          line: 4,
          message: expect.stringContaining('metadata.name or metadata.generateName'),
        }),
        expect.objectContaining({ line: 5, message: 'metadata.labels must be a string.' }),
        { line: 7, column: 13, message: 'spec.replicas must be an integer.', source: 'field' },
      ]),
    )
  })

  it('identifies valid YAML with a resource field indented into metadata', () => {
    const yaml = 'apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo\n  immutable: true'
    expect(analyzeK8sYaml(yaml, true).issues).toEqual([
      expect.objectContaining({
        line: 5,
        column: 3,
        message: 'immutable 不属于 metadata，请检查缩进。',
      }),
    ])
  })

  it('reads Kubernetes identity from YAML aliases and merged metadata', () => {
    const source = [
      'apiVersion: example.org/v1',
      'kind: Workflow',
      'spec:',
      '  template: &identity { name: job, namespace: test }',
      'metadata:',
      '  <<: *identity',
      '  namespace: qa',
    ].join('\n')
    expect(analyzeK8sYaml(source, false)).toEqual({
      resources: [
        { apiVersion: 'example.org/v1', kind: 'Workflow', name: 'job', namespace: 'qa', line: 1 },
      ],
      issues: [],
    })
  })

  it('reports aliases outside the known Kubernetes fields and invalid standalone directives', () => {
    const unresolved = [
      'apiVersion: example.org/v1',
      'kind: Workflow',
      'metadata: { name: settings }',
      'spec: { payload: *unset }',
    ].join('\n')
    expect(analyzeK8sYaml(unresolved, false).issues).toEqual([
      { line: 4, column: 18, message: 'Check this YAML alias and its anchor.', source: 'syntax' },
    ])
    expect(analyzeK8sYaml('%YAML invalid\n', false).issues).toEqual([
      { line: 1, column: 7, message: 'Invalid YAML directive.', source: 'syntax' },
    ])
  })
})
