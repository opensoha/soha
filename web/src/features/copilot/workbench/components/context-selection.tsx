import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { ContextFeedback } from '@/components/context-feedback'
import { useEffect, useRef, useState } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import { Button, Input, Modal, Select, Space, Tag, Typography } from 'antd'
import { useQuery } from '@tanstack/react-query'
import type {
  WorkbenchContextReference,
  WorkbenchContextSelection,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { ReadFeedback } from '@/components/request-feedback'
import { readableQueryData } from '@/utils/query-feedback'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { clusterQueries, platformOverviewQueries } from '@/features/platform'
import { knowledgeQueries } from '../../knowledge/queries'
import { readTextAttachments, textAttachmentAccept } from '../context-selection'

const resourceKinds = [
  { value: 'pods', kind: 'pod', label: 'Pod', permission: 'platform.pods.view' },
  {
    value: 'deployments',
    kind: 'deployment',
    label: 'Deployment',
    permission: 'platform.deployment.view',
  },
  {
    value: 'services',
    kind: 'service',
    label: 'Service',
    permission: 'platform.network.services.view',
  },
  { value: 'nodes', kind: 'node', label: 'Node', permission: 'platform.nodes.view' },
] as const

export function ChatContextSelection({
  selection,
  onChange,
  knowledgeBaseIds,
  onKnowledgeChange,
  onSession,
  onParsingChange,
  disabled,
  initialClusterId,
  showSelection = true,
  open: controlledOpen,
  onOpenChange,
  hideTrigger = false,
}: {
  selection: WorkbenchContextSelection
  onChange: (value: WorkbenchContextSelection) => void
  knowledgeBaseIds: string[]
  onKnowledgeChange: (ids: string[]) => void
  onSession: () => void
  onParsingChange: (parsing: boolean) => void
  disabled: boolean
  initialClusterId?: string
  showSelection?: boolean
  open?: boolean
  onOpenChange?: (open: boolean) => void
  hideTrigger?: boolean
}) {
  const permissions = usePermissionSnapshot()
  const can = (permission: string) => hasPermission(permissions.data?.data, permission)
  const [internalOpen, setInternalOpen] = useState(false)
  const open = controlledOpen ?? internalOpen
  const setOpen = (next: boolean) => {
    if (controlledOpen === undefined) setInternalOpen(next)
    onOpenChange?.(next)
  }
  const [clusterId, setClusterId] = useState(initialClusterId || '')
  const [kind, setKind] = useState<(typeof resourceKinds)[number]['value']>('pods')
  const [query, setQuery] = useState('')
  const [parsing, setParsing] = useState(false)
  const [error, setError] = useState('')
  const generation = useRef(0)
  useEffect(
    () => () => {
      generation.current++
    },
    [],
  )
  const bases = useQuery(knowledgeQueries.bases(open && can('ai.knowledge.view')))
  const clusters = useQuery(clusterQueries.list(open && can('platform.clusters.view')))
  const chosenKind = resourceKinds.find((item) => item.value === kind)!
  const resources = useQuery(
    platformOverviewQueries.resourceSearch(
      clusterId,
      kind,
      query,
      open && can(chosenKind.permission),
    ),
  )
  const references = selection.references ?? []
  const attachments = selection.attachments ?? []
  const addReference = (ref: WorkbenchContextReference) => {
    if (references.length >= 20) {
      setError('最多添加 20 个引用。')
      return
    }
    onChange({ ...selection, references: [...references, ref] })
  }

  return (
    <>
      {!hideTrigger ? (
        <Button
          size="small"
          type="text"
          icon={<AnimatedIcon name="folder" />}
          aria-label="知识库与参考资料"
          disabled={disabled}
          onClick={() => setOpen(true)}
        >
          知识库与参考资料
        </Button>
      ) : null}
      <Modal
        open={open}
        title="知识库与参考资料"
        destroyOnHidden
        style={viewportModalStyle}
        styles={operationModalStyles}
        onCancel={() => setOpen(false)}
        footer={
          <Button type="primary" onClick={() => setOpen(false)}>
            完成
          </Button>
        }
        width={480}
      >
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
            选择本次对话参考的知识库、集群资源、历史会话或本地文本文件，仅影响当前发送。
          </Typography.Paragraph>
          <Select
            aria-label="引用知识库"
            mode="multiple"
            maxCount={20}
            style={{ width: '100%' }}
            placeholder={can('ai.knowledge.view') ? '选择知识库' : '无知识库读取权限'}
            disabled={disabled || !can('ai.knowledge.view')}
            value={knowledgeBaseIds}
            onChange={onKnowledgeChange}
            loading={bases.isFetching}
            options={(readableQueryData(bases)?.data ?? []).map((base) => ({
              label: base.name,
              value: base.id,
            }))}
          />
          <ReadFeedback query={bases} label="知识库" canRead={open && can('ai.knowledge.view')} />
          <Select
            aria-label="引用资源集群"
            style={{ width: '100%' }}
            placeholder="选择资源所在集群"
            value={clusterId || undefined}
            onChange={setClusterId}
            options={(readableQueryData(clusters) ?? []).map((cluster) => ({
              label: cluster.name,
              value: cluster.id,
            }))}
          />
          <Select
            aria-label="引用资源类型"
            style={{ width: '100%' }}
            value={kind}
            onChange={(value) => {
              setKind(value)
              setQuery('')
            }}
            options={resourceKinds.map((item) => ({
              label: item.label,
              value: item.value,
              disabled: !can(item.permission),
            }))}
          />
          <Input.Search
            aria-label="搜索引用资源"
            placeholder="输入资源名称并搜索"
            onSearch={setQuery}
            disabled={!clusterId || !can(chosenKind.permission)}
            loading={resources.isFetching}
          />
          {readableQueryData(resources)?.items.map((item) => (
            <Button
              key={item.key}
              type="text"
              disabled={disabled}
              onClick={() =>
                addReference({
                  kind: chosenKind.kind,
                  clusterId,
                  namespace: item.namespace,
                  name: item.name,
                })
              }
            >
              {item.namespace ? `${item.namespace}/` : ''}
              {item.name}
            </Button>
          ))}
          {query &&
          !resources.isFetching &&
          !resources.isError &&
          !readableQueryData(resources)?.items.length ? (
            <Typography.Text type="secondary">没有可访问的匹配资源。</Typography.Text>
          ) : null}
          <ReadFeedback
            query={clusters}
            label="集群"
            canRead={open && can('platform.clusters.view')}
          />
          <ReadFeedback
            query={resources}
            label="资源"
            canRead={open && can(chosenKind.permission)}
          />
          <Button
            onClick={() => {
              setOpen(false)
              onSession()
            }}
            disabled={disabled}
          >
            引用其他会话
          </Button>
          <label style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
            <Typography.Text type="secondary">
              文本与代码附件（每个最多 64 KiB，最多 8 个）
            </Typography.Text>
            <input
              aria-label="添加文本附件"
              type="file"
              multiple
              accept={textAttachmentAccept}
              disabled={disabled || parsing}
              onChange={async (event) => {
                const files = Array.from(event.target.files ?? [])
                event.target.value = ''
                if (!files.length) return
                if (files.length + attachments.length > 8) {
                  setError('最多添加 8 个附件。')
                  return
                }
                const revision = generation.current
                setParsing(true)
                onParsingChange(true)
                setError('')
                try {
                  const batch = await readTextAttachments(files, attachments.length)
                  if (revision !== generation.current) return
                  if (batch.attachments.length > 0) {
                    onChange({ ...selection, attachments: [...attachments, ...batch.attachments] })
                  }
                  if (batch.attachments.length === 0) {
                    setError(batch.firstError || '文件解析失败，请使用 UTF-8 文本。')
                  } else if (batch.skippedCount > 0 || batch.truncatedCount > 0) {
                    setError(batch.firstError || '部分文件超出限制或不受支持，已自动跳过。')
                  }
                } catch (cause) {
                  if (revision === generation.current) {
                    setError(
                      cause instanceof Error ? cause.message : '文件解析失败，请使用 UTF-8 文本。',
                    )
                  }
                } finally {
                  if (revision === generation.current) {
                    setParsing(false)
                    onParsingChange(false)
                  }
                }
              }}
            />
          </label>
          {parsing ? <Typography.Text role="status">正在解析文件…</Typography.Text> : null}
          {error ? (
            <ContextFeedback
              className="soha-ai-workbench__context-alert"
              type="error"
              title={error}
              closable
              onClose={() => setError('')}
            />
          ) : null}
        </Space>
      </Modal>
      {showSelection && (
        <ChatContextTags
          selection={selection}
          onChange={onChange}
          knowledgeBaseIds={knowledgeBaseIds}
          onKnowledgeChange={onKnowledgeChange}
          disabled={disabled}
          bases={readableQueryData(bases)?.data}
        />
      )}
    </>
  )
}

export function ChatContextTags({
  selection,
  onChange,
  knowledgeBaseIds,
  onKnowledgeChange,
  disabled,
  bases,
}: {
  selection: WorkbenchContextSelection
  onChange: (value: WorkbenchContextSelection) => void
  knowledgeBaseIds: string[]
  onKnowledgeChange: (ids: string[]) => void
  disabled: boolean
  bases?: { id: string; name: string }[]
}) {
  const cachedBases = useQuery(knowledgeQueries.bases(false))
  const knownBases = bases ?? readableQueryData(cachedBases)?.data
  const references = selection.references ?? []
  const attachments = selection.attachments ?? []
  return (
    <>
      {knowledgeBaseIds.map((id) => (
        <Tag
          key={id}
          closable={!disabled}
          onClose={() => onKnowledgeChange(knowledgeBaseIds.filter((item) => item !== id))}
        >
          知识库 · {knownBases?.find((item) => item.id === id)?.name || id}
        </Tag>
      ))}
      {references.map((ref, index) => (
        <Tag
          key={`${ref.kind}:${index}`}
          closable={!disabled}
          onClose={() =>
            onChange({ ...selection, references: references.filter((_, i) => i !== index) })
          }
        >
          {ref.kind} · {ref.name}
        </Tag>
      ))}
      {attachments.map((file) => (
        <Tag
          key={file.id}
          closable={!disabled}
          onClose={() =>
            onChange({
              ...selection,
              attachments: attachments.filter((item) => item.id !== file.id),
            })
          }
        >
          {file.name} · 已解析
        </Tag>
      ))}
      {attachments.reduce((size, file) => size + Array.from(file.content).length, 0) > 24_000 ? (
        <ContextFeedback
          className="soha-ai-workbench__context-alert"
          type="warning"
          title="附件超过背景预算，发送时将裁剪；实际使用范围会记录在快照中。"
        />
      ) : null}
    </>
  )
}
