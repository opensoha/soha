import { sha256 } from 'js-sha256'
import { parseDocument, stringify } from 'yaml'

export const omittedMetadataFields = [
  'uid',
  'resourceVersion',
  'generation',
  'creationTimestamp',
  'deletionTimestamp',
  'deletionGracePeriodSeconds',
  'managedFields',
  'selfLink',
] as const

export const omittedAnnotations = [
  'kubectl.kubernetes.io/last-applied-configuration',
  'deployment.kubernetes.io/revision',
  'deployment.kubernetes.io/revision-history',
  'deployment.kubernetes.io/desired-replicas',
  'deployment.kubernetes.io/max-replicas',
  'deprecated.daemonset.template.generation',
  'kubectl.kubernetes.io/restartedAt',
] as const

type Mapping = Record<string, unknown>

export class ComparisonManifestError extends Error {
  constructor(readonly code: 'invalid' | 'wrongIdentity' | 'invalidBinary' | 'conflictingKey') {
    super('Unable to prepare the resource for comparison')
  }
}

function mapping(value: unknown): Mapping | undefined {
  if (value && typeof value === 'object' && !Array.isArray(value)) return value as Mapping
}

function strings(value: unknown): Record<string, string> {
  if (value === undefined) return {}
  const fields = mapping(value)
  if (!fields || Object.values(fields).some((entry) => typeof entry !== 'string')) {
    throw new ComparisonManifestError('invalid')
  }
  return fields as Record<string, string>
}

function cleanMetadata(metadata: Mapping) {
  for (const field of omittedMetadataFields) delete metadata[field]
  const annotations = mapping(metadata.annotations)
  if (annotations) {
    for (const field of omittedAnnotations) delete annotations[field]
    if (Object.keys(annotations).length === 0) delete metadata.annotations
  }
}

function compareText(left: string, right: string) {
  if (left === right) return 0
  return left < right ? -1 : 1
}

function sortNamedList(owner: Mapping, field: string, key: string) {
  const values = owner[field]
  if (!Array.isArray(values)) return

  const names = values.map((value) => mapping(value)?.[key])
  if (!names.every((name) => typeof name === 'string') || new Set(names).size !== names.length) {
    return
  }
  owner[field] = values
    .map((value, index) => ({ value, name: names[index] }))
    .sort((left, right) => compareText(left.name, right.name))
    .map(({ value }) => value)
}

function normalizePodSpec(spec: Mapping) {
  sortNamedList(spec, 'volumes', 'name')
  for (const field of ['containers', 'initContainers', 'ephemeralContainers']) {
    const containers = spec[field]
    if (!Array.isArray(containers)) continue
    for (const value of containers) {
      const container = mapping(value)
      if (container) sortNamedList(container, 'volumeMounts', 'mountPath')
    }
  }
}

function normalizeTemplate(template: Mapping | undefined) {
  const metadata = mapping(template?.metadata)
  if (metadata) {
    cleanMetadata(metadata)
    if (Object.keys(metadata).length === 0 && template) delete template.metadata
  }
  const spec = mapping(template?.spec)
  if (spec) normalizePodSpec(spec)
}

function binarySummary(value: string) {
  let decoded: string
  try {
    decoded = atob(value)
  } catch {
    throw new ComparisonManifestError('invalidBinary')
  }
  const bytes = Uint8Array.from(decoded, (byte) => byte.charCodeAt(0))
  return { bytes: bytes.byteLength, sha256: sha256.create().update(bytes).hex() }
}

function normalizeConfigMap(resource: Mapping) {
  const text = strings(resource.data)
  const binary = Object.entries(strings(resource.binaryData))
  if (binary.some(([key]) => Object.hasOwn(text, key))) {
    throw new ComparisonManifestError('conflictingKey')
  }
  if (Object.keys(text).length === 0) delete resource.data
  if (binary.length > 0) {
    resource.binaryData = Object.fromEntries(
      binary.map(([key, value]) => [key, binarySummary(value)]),
    )
  } else {
    delete resource.binaryData
  }
}

export function normalizeManifest(
  yaml: string,
  expected: { kind: string; apiVersion: string; namespace: string; name: string },
) {
  let resource: Mapping | undefined
  try {
    const document = parseDocument(yaml, { intAsBigInt: true })
    if (document.errors.length > 0) throw new ComparisonManifestError('invalid')
    resource = mapping(document.toJS())
  } catch {
    throw new ComparisonManifestError('invalid')
  }
  const metadata = mapping(resource?.metadata)
  if (!resource || !metadata) throw new ComparisonManifestError('invalid')
  if (
    (resource.kind !== undefined && resource.kind !== expected.kind) ||
    metadata.name !== expected.name ||
    metadata.namespace !== expected.namespace
  ) {
    throw new ComparisonManifestError('wrongIdentity')
  }

  const uid = typeof metadata.uid === 'string' ? metadata.uid : undefined
  const resourceVersion =
    typeof metadata.resourceVersion === 'string' ? metadata.resourceVersion : undefined
  resource.kind ??= expected.kind
  resource.apiVersion ??= expected.apiVersion
  delete resource.status
  cleanMetadata(metadata)
  // Namespace remains in the comparison identity so equivalent objects can match across namespaces.
  delete metadata.namespace
  const spec = mapping(resource.spec)
  if (expected.kind === 'ConfigMap') normalizeConfigMap(resource)
  else if (spec && expected.kind === 'Pod') normalizePodSpec(spec)
  else if (spec && expected.kind === 'CronJob') {
    const job = mapping(spec.jobTemplate)
    const jobMetadata = mapping(job?.metadata)
    if (jobMetadata) cleanMetadata(jobMetadata)
    normalizeTemplate(mapping(mapping(job?.spec)?.template))
  } else {
    normalizeTemplate(mapping(spec?.template))
  }

  return {
    content: stringify(resource, { lineWidth: 0, sortMapEntries: true }),
    uid,
    resourceVersion,
  }
}
