import { useRef, useState } from 'react'
import { App, Button, Select, Tooltip } from 'antd'
import { stringify } from 'yaml'
import { AnimatedIcon } from '@/components/animated-icon'
import { requestErrorMessage } from '@/components/request-feedback'
import { useI18n } from '@/i18n'
import type { PreparedResourceManifest, ResourceFormDefinition } from '../forms'
import { hasResourceCreateForm, loadResourceCreateForm } from '../registry'
import type { ResourceCreateContext } from '../types'

interface Row {
  id: number
  context: ResourceCreateContext
  definition: ResourceFormDefinition
  value: unknown
  dirty?: boolean
  collapsed?: boolean
}
type Validate = () => Promise<unknown>
export interface GeneratedYaml {
  content: string
  context: ResourceCreateContext
  prepared?: PreparedResourceManifest
}
interface Props {
  targets: readonly ResourceCreateContext[]
  initialKind?: string
  allowGlobalYaml: boolean
  namespaceOptions: string[]
  namespaceLoading: boolean
  disabled: boolean
  edited: boolean
  canCreate: (target: ResourceCreateContext, namespace?: string) => Promise<boolean>
  onChange: (hasRows: boolean) => void
  onGenerating: (value: boolean) => void
  onGenerated: (result: GeneratedYaml) => void
}

function field(value: unknown, key: 'name' | 'namespace') {
  if (!value || typeof value !== 'object') return
  const result = Reflect.get(value, key)
  return typeof result === 'string' ? result.trim() || undefined : undefined
}

export function ResourceRows({
  targets,
  initialKind,
  namespaceOptions,
  namespaceLoading,
  allowGlobalYaml,
  disabled,
  edited,
  canCreate,
  onChange,
  onGenerating,
  onGenerated,
}: Props) {
  const { localeCode } = useI18n()
  const { message } = App.useApp()
  const zh = localeCode === 'zh_CN'
  const [kind, setKind] = useState(initialKind)
  const [rows, setRows] = useState<Row[]>([])
  const [loading, setLoading] = useState(false)
  const [confirm, setConfirm] = useState<number | 'replace'>()
  const [error, setError] = useState<string>()
  const nextId = useRef(0)
  const validations = useRef(new Map<number, Validate>())
  const selected = targets.find((target) => target.expectedKind === kind)
  const limit = allowGlobalYaml ? 20 : 1
  const busy = disabled || loading
  const unavailable = rows.some(
    (row) => !targets.some((target) => target.expectedKind === row.context.expectedKind),
  )
  const limitReason =
    rows.length >= limit
      ? allowGlobalYaml
        ? zh
          ? '每次最多创建 20 个资源。'
          : 'Up to 20 resources per request.'
        : zh
          ? '当前权限仅支持单个资源。'
          : 'Only one resource is allowed.'
      : undefined

  async function add() {
    if (busy || !selected?.expectedKind || !selected.scopeMode || limitReason) return
    setLoading(true)
    setConfirm(undefined)
    setError(undefined)
    try {
      const definition = await loadResourceCreateForm(selected.expectedKind, selected.scopeMode)
      const value = definition.defaultValues({
        clusterId: selected.clusterId,
        namespace: selected.defaultNamespace,
      })
      const row = { id: ++nextId.current, definition, context: selected, value }
      setRows((current) => [...current.map((item) => ({ ...item, collapsed: true })), row])
      onChange(true)
    } catch {
      void message.error(zh ? '表单加载失败，请重试。' : 'Failed to load the form. Try again.')
    } finally {
      setLoading(false)
    }
  }

  function update(id: number, patch: Partial<Row>) {
    setRows((current) => current.map((row) => (row.id === id ? { ...row, ...patch } : row)))
  }
  function remove(id: number) {
    setConfirm(undefined)
    setError(undefined)
    setRows(rows.filter((row) => row.id !== id))
    onChange(rows.length > 1)
  }

  async function generate() {
    if (busy || !rows.length || rows.length > limit || unavailable) return
    setConfirm(undefined)
    setError(undefined)
    onGenerating(true)
    const documents: string[] = []
    let prepared: PreparedResourceManifest | undefined
    let current = rows[0]
    try {
      for (const row of rows) {
        current = row
        const { context, definition } = row
        const validate = validations.current.get(row.id)
        if (!validate) throw new Error(zh ? '表单尚未就绪。' : 'Form is not ready.')
        const values = await validate()
        const namespace = context.scopeMode === 'namespace' ? field(values, 'namespace') : undefined
        if (context.scopeMode === 'namespace' && !namespace)
          throw new Error(zh ? '请选择命名空间。' : 'Select a namespace.')
        if (!(await canCreate(context, namespace)))
          throw new Error(zh ? '当前范围无法创建此资源。' : 'Cannot create in this scope.')
        prepared = await definition.prepareManifest?.(values, {
          clusterId: context.clusterId,
          namespace,
        })
        const content = prepared?.content ?? stringify(definition.buildManifest(values))
        documents.push(content.endsWith('\n') ? content : content + '\n')
      }
      onGenerated({
        content: documents.join('---\n'),
        context: rows[0].context,
        prepared: rows.length === 1 ? prepared : undefined,
      })
      setRows(rows.map((row) => ({ ...row, collapsed: true })))
    } catch (reason) {
      update(current.id, { collapsed: false })
      const detail =
        reason instanceof Error
          ? requestErrorMessage(reason, localeCode)
          : zh
            ? '请检查表单中的字段。'
            : 'Check the form fields.'
      setError(current.context.expectedKind + ' · ' + detail)
    } finally {
      onGenerating(false)
    }
  }

  if (!targets.length && !rows.length) return null
  return (
    <>
      <div className="soha-create-add">
        <Select
          className="soha-resource-create-kind"
          aria-label={zh ? '资源类型' : 'Resource type'}
          value={selected?.expectedKind}
          placeholder={zh ? '选择资源类型' : 'Select resource type'}
          disabled={busy}
          showSearch={{ optionFilterProp: 'label' }}
          options={targets.map(({ expectedKind }) => ({
            label: expectedKind,
            value: expectedKind,
          }))}
          optionRender={({ data }) => (
            <span className="soha-resource-template-option">
              {data.label}
              <small>
                {hasResourceCreateForm(data.value)
                  ? zh
                    ? '表单'
                    : 'Form'
                  : zh
                    ? '基础字段'
                    : 'Basic fields'}
              </small>
            </span>
          )}
          onChange={setKind}
        />
        <Tooltip title={limitReason}>
          <Button
            icon={<AnimatedIcon name="plus" />}
            loading={loading}
            disabled={busy || !selected || !!limitReason}
            onClick={() => void add()}
          >
            {zh ? '添加资源' : 'Add resource'}
          </Button>
        </Tooltip>
      </div>
      {rows.map((row) => {
        const name = field(row.value, 'name')
        const kind = row.context.expectedKind
        const toggle =
          (row.collapsed ? (zh ? '展开 ' : 'Expand ') : zh ? '收起 ' : 'Collapse ') + kind
        const removeLabel = (zh ? '移除 ' : 'Remove ') + kind
        return (
          <section key={row.id} className="soha-create-row">
            <div className="soha-create-row__head">
              <Button
                type="text"
                size="small"
                aria-expanded={!row.collapsed}
                aria-label={toggle}
                onClick={() => update(row.id, { collapsed: !row.collapsed })}
                icon={<AnimatedIcon name={row.collapsed ? 'chevron-right' : 'chevron-down'} />}
              >
                {kind}
              </Button>
              <span title={name}>{name}</span>
              <Tooltip title={removeLabel}>
                <Button
                  size="small"
                  type="text"
                  disabled={busy}
                  aria-label={removeLabel}
                  icon={<AnimatedIcon name="trash-2" />}
                  onClick={() => (row.dirty ? setConfirm(row.id) : remove(row.id))}
                />
              </Tooltip>
            </div>
            {confirm === row.id && (
              <div className="soha-resource-create-discard" role="alert">
                <span>
                  {zh
                    ? '移除此表单？已生成的 YAML 会保留。'
                    : 'Remove this form? Generated YAML will stay.'}
                </span>
                <Button size="small" onClick={() => setConfirm(undefined)}>
                  {zh ? '保留表单' : 'Keep form'}
                </Button>
                <Button danger size="small" disabled={busy} onClick={() => remove(row.id)}>
                  {zh ? '移除表单' : 'Remove form'}
                </Button>
              </div>
            )}
            <div hidden={row.collapsed} className="soha-resource-create-form">
              {row.definition.renderForm({
                clusterId: row.context.clusterId,
                localeCode,
                namespaceOptions,
                namespaceLoading,
                disabled: busy,
                value: row.value,
                registerValidate: (validate) => {
                  if (validate) validations.current.set(row.id, validate)
                  else validations.current.delete(row.id)
                },
                onChange: (value) => {
                  if (busy) return
                  update(row.id, { value, dirty: true })
                  setError(undefined)
                  setConfirm(undefined)
                  onChange(true)
                },
              })}
            </div>
          </section>
        )
      })}
      {unavailable || rows.length > limit ? (
        <div role="alert">
          {zh
            ? '创建权限已变更，请移除不再允许的表单。'
            : 'Permissions changed. Remove unavailable forms.'}
        </div>
      ) : null}
      {error && (
        <div role="alert" className="soha-create-error">
          {error}
        </div>
      )}
      {confirm === 'replace' ? (
        <div className="soha-resource-create-discard" role="alert">
          <span>
            {zh ? '重新生成会覆盖手动编辑的 YAML。' : 'Regenerating will replace your YAML edits.'}
          </span>
          <Button
            size="small"
            onClick={() => {
              setConfirm(undefined)
              onChange(false)
            }}
          >
            {zh ? '保留 YAML' : 'Keep YAML'}
          </Button>
          <Button size="small" danger disabled={busy} onClick={() => void generate()}>
            {zh ? '覆盖并生成' : 'Replace YAML'}
          </Button>
        </div>
      ) : (
        rows.length > 0 && (
          <div className="soha-resource-create-submit">
            <Button
              disabled={busy || unavailable || rows.length > limit}
              onClick={() => (edited ? setConfirm('replace') : void generate())}
            >
              {zh ? '生成 YAML' : 'Generate YAML'}
            </Button>
          </div>
        )
      )}
    </>
  )
}
