import {
  isAlias,
  isMap,
  isNode,
  isScalar,
  isSeq,
  LineCounter,
  parseAllDocuments,
  visit,
  type Alias,
  type Document,
  type ErrorCode,
  type Node,
} from 'yaml'

export interface K8sYamlIssue {
  line: number
  column: number
  message: string
  source?: 'syntax' | 'field'
}

export interface K8sYamlAnalysis {
  resources: { kind: string; apiVersion: string; name: string; namespace: string; line: number }[]
  issues: K8sYamlIssue[]
}

type ReportField = (node: unknown, message: string) => void
type FieldType = 'string' | 'integer' | 'boolean' | 'object' | 'array'

const typeLabel: Record<FieldType, [string, string]> = {
  string: ['字符串', 'a string'],
  integer: ['整数', 'an integer'],
  boolean: ['布尔值', 'a boolean'],
  object: ['对象', 'a mapping'],
  array: ['数组', 'a sequence'],
}

const syntaxLabels: Partial<Record<ErrorCode, [string, string]>> = {
  BAD_DQ_ESCAPE: ['双引号内有无效的转义字符。', 'Invalid escape inside a double-quoted value.'],
  BAD_DIRECTIVE: ['此处的 YAML 指令无效。', 'Invalid YAML directive.'],
  BAD_INDENT: ['检查此处的 YAML 缩进。', 'Check the YAML indentation here.'],
  BAD_ALIAS: ['检查此处的 YAML 别名及对应的锚点。', 'Check this YAML alias and its anchor.'],
  DUPLICATE_KEY: ['此处有重复的 YAML 键。', 'Duplicate YAML key.'],
  MISSING_CHAR: [
    '检查缺少的分隔符或结束符。',
    'Check for a missing separator or closing character.',
  ],
  TAB_AS_INDENT: ['YAML 缩进必须使用空格。', 'Use spaces for YAML indentation.'],
}

function documentAliases(document: Document, reportMissing: (offset: number) => void) {
  const anchors = new Map<string, Node>()
  const aliases = new Map<Alias, Node>()
  visit(document, {
    Node: (_key, node) => {
      if (isAlias(node)) {
        const target = anchors.get(node.source)
        if (target) aliases.set(node, target)
        else reportMissing(node.range?.[0] ?? 0)
      } else if (node.anchor) anchors.set(node.anchor, node)
    },
  })
  return aliases
}

function getField(
  node: unknown,
  key: string,
  aliases: ReadonlyMap<Alias, Node> | undefined,
): unknown {
  const resolve = (value: unknown) => (isAlias(value) ? aliases?.get(value) : value)
  const pending = [node]
  const visited = new Set<unknown>()
  while (pending.length) {
    const current = resolve(pending.pop())
    if (!isMap(current) || visited.has(current)) continue
    const value = current.get(key, true)
    if (value !== undefined) return resolve(value)
    const merge = resolve(
      current.items.find(
        ({ key }) =>
          isScalar(key) && typeof key.value === 'symbol' && key.value.description === '<<',
      )?.value,
    )
    if (!merge) continue
    visited.add(current)
    if (isSeq(merge)) {
      for (let index = merge.items.length - 1; index >= 0; index--) pending.push(merge.items[index])
    } else pending.push(merge)
  }
  return undefined
}

function fieldMatches(node: unknown, type: FieldType) {
  switch (type) {
    case 'object':
      return isMap(node)
    case 'array':
      return isSeq(node)
    case 'integer':
      return isScalar(node) && Number.isInteger(node.value)
    default:
      return isScalar(node) && typeof node.value === type
  }
}

function inspectResource(
  document: Document,
  line: number,
  zh: boolean,
  report: ReportField,
  aliases: ReadonlyMap<Alias, Node> | undefined,
) {
  const root = document.contents
  if (root == null || (isScalar(root) && root.value === null)) return
  if (!isMap(root)) {
    report(
      root,
      zh
        ? '每份 Kubernetes 文档必须是 YAML 对象。'
        : 'Each Kubernetes document must be a YAML mapping.',
    )
    return
  }
  if (root.items.length === 0) return

  const field = (node: unknown, key: string) => getField(node, key, aliases)
  const check = (node: unknown, path: string, type: FieldType) => {
    if (node == null || (isScalar(node) && node.value === null) || isAlias(node)) return
    if (fieldMatches(node, type)) return
    report(
      node,
      zh ? `${path} 必须是${typeLabel[type][0]}。` : `${path} must be ${typeLabel[type][1]}.`,
    )
  }
  const string = (node: unknown, path: string) => {
    check(node, path, 'string')
    return isScalar(node) && typeof node.value === 'string' ? node.value.trim() : ''
  }
  const required = (value: string, node: unknown, fallback: unknown, path: string) => {
    if (
      !value &&
      (node == null || (isScalar(node) && (node.value === null || typeof node.value === 'string')))
    ) {
      report(node ?? fallback, zh ? `缺少必填字段 ${path}。` : `Required field ${path} is missing.`)
    }
  }
  const stringMap = (node: unknown, path: string) => {
    check(node, path, 'object')
    if (isMap(node)) for (const item of node.items) check(item.value, path, 'string')
  }

  const kindNode = field(root, 'kind')
  const versionNode = field(root, 'apiVersion')
  const kind = string(kindNode, 'kind')
  const apiVersion = string(versionNode, 'apiVersion')
  required(kind, kindNode, root, 'kind')
  required(apiVersion, versionNode, root, 'apiVersion')

  const metadata = field(root, 'metadata')
  const nameNode = field(metadata, 'name')
  const generateNameNode = field(metadata, 'generateName')
  const generateName = string(generateNameNode, 'metadata.generateName')
  const name = string(nameNode, 'metadata.name') || generateName
  const namespace = string(field(metadata, 'namespace'), 'metadata.namespace')
  check(metadata, 'metadata', 'object')
  if (
    kind !== 'List' &&
    (metadata == null || isMap(metadata) || (isScalar(metadata) && metadata.value === null))
  ) {
    required(
      name,
      nameNode ?? generateNameNode,
      metadata ?? root,
      zh ? 'metadata.name 或 metadata.generateName' : 'metadata.name or metadata.generateName',
    )
  }
  if (isMap(metadata)) {
    for (const { key } of metadata.items) {
      if (!isScalar(key) || typeof key.value !== 'string') continue
      const name = key.value
      if (
        [
          'spec',
          'apiVersion',
          'kind',
          'data',
          'stringData',
          'binaryData',
          'immutable',
          'status',
        ].includes(name)
      ) {
        report(
          key,
          zh
            ? `${name} 不属于 metadata，请检查缩进。`
            : `${name} does not belong in metadata. Check indentation.`,
        )
      }
    }
  }
  stringMap(field(metadata, 'labels'), 'metadata.labels')
  stringMap(field(metadata, 'annotations'), 'metadata.annotations')

  const spec = field(root, 'spec')
  const gvk = `${apiVersion}/${kind}`
  if (gvk === 'v1/ConfigMap' || gvk === 'v1/Secret') {
    stringMap(field(root, 'data'), 'data')
    const extra = gvk === 'v1/Secret' ? 'stringData' : 'binaryData'
    stringMap(field(root, extra), extra)
    check(field(root, 'immutable'), 'immutable', 'boolean')
  }
  if (gvk === 'apps/v1/Deployment' || gvk === 'apps/v1/StatefulSet') {
    check(spec, 'spec', 'object')
    check(field(spec, 'replicas'), 'spec.replicas', 'integer')
  }
  if (gvk === 'v1/Pod') {
    check(spec, 'spec', 'object')
    check(field(spec, 'containers'), 'spec.containers', 'array')
  }

  return kind && apiVersion ? { kind, apiVersion, name, namespace, line } : undefined
}

export function analyzeK8sYaml(value: string, zh: boolean): K8sYamlAnalysis {
  const result: K8sYamlAnalysis = { resources: [], issues: [] }
  if (!value.trim()) return result
  const counter = new LineCounter()
  const addIssue = (offset: number, message: string, source: K8sYamlIssue['source']) => {
    const { line, col } = counter.linePos(offset)
    result.issues.push({ line: Math.max(1, line), column: Math.max(1, col), message, source })
  }
  const report: ReportField = (node, message) =>
    addIssue(isNode(node) ? (node.range?.[0] ?? 0) : 0, message, 'field')
  const documents = parseAllDocuments(value, {
    lineCounter: counter,
    prettyErrors: false,
    merge: true,
  })
  const language = zh ? 0 : 1
  const fallback = zh ? '此处的 YAML 语法无效。' : 'Invalid YAML syntax here.'
  const syntax = (offset: number, code: ErrorCode) =>
    addIssue(offset, syntaxLabels[code]?.[language] ?? fallback, 'syntax')
  if ('empty' in documents) {
    for (const error of documents.errors) syntax(error.pos[0], error.code)
  }
  const mayContainAlias = value.includes('*')
  for (const document of documents) {
    for (const error of document.errors) syntax(error.pos[0], error.code)
    if (document.errors.length) continue
    const line = counter.linePos(document.contents?.range?.[0] ?? 0).line
    const issueCount = result.issues.length
    const aliases = mayContainAlias
      ? documentAliases(document, (offset) => syntax(offset, 'BAD_ALIAS'))
      : undefined
    if (issueCount !== result.issues.length) continue
    const resource = inspectResource(document, Math.max(1, line), zh, report, aliases)
    if (resource) result.resources.push(resource)
  }
  return result
}
