import { describe, expect, it } from 'vitest'
import { formatK8sResourceYaml } from './k8s-yaml-format'

describe('Kubernetes resource YAML formatting', () => {
  const baseline = [
    'spec:',
    '  volumes:',
    '  - configMap:',
    '      items:',
    '      - key: example.conf',
    '        path: example.conf',
    '  replicas: 1',
    '',
  ].join('\n')

  it('keeps the original manifest byte for byte before editing', () => {
    expect(formatK8sResourceYaml(baseline, baseline)).toBe(baseline)
  })

  it('restores the Kubernetes sequence indentation while formatting a changed field', () => {
    const draft = [
      'spec:',
      '  volumes:',
      '    - configMap:',
      '        items:',
      '          - key: example.conf',
      '            path: example.conf',
      '  replicas:    2',
      '',
    ].join('\n')

    expect(formatK8sResourceYaml(draft, baseline)).toBe(
      baseline.replace('replicas: 1', 'replicas: 2'),
    )
  })

  it('preserves scalar spelling, comments, anchors and document boundaries', () => {
    const items = [
      '- &config',
      '  mode: 0123',
      '  precise: 1.0000000000000001',
      '  enabled: on',
      '  explicitlyTagged: !!int 0123',
      '  empty:',
      '  text: |',
      '    - text with indentation',
      '- *config',
    ]
    const prefix = ['# manifest notes', 'items:']
    const suffix = ['---', 'kind: ConfigMap', '']
    const draft = [...prefix, ...items.map((item) => '  ' + item), ...suffix].join('\r\n')

    expect(formatK8sResourceYaml(draft, baseline)).toBe(
      [...prefix, ...items, ...suffix].join('\r\n'),
    )
  })
})
