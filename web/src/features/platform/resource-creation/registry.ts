import type { ResourceFormDefinition } from './forms'
import type { ResourceScopeMode } from './forms/types'

const formKinds = new Set([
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

export function hasResourceCreateForm(kind?: string) {
  return Boolean(kind && formKinds.has(kind))
}

export async function loadResourceCreateForm(
  kind: string,
  scopeMode: ResourceScopeMode,
): Promise<ResourceFormDefinition> {
  const forms = await import('./forms')
  return forms.getResourceFormDefinition(kind) ?? forms.getTemplateForm(kind, scopeMode)
}
