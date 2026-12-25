import { YamlEditorActions, YamlIconButton } from './yaml-editor-actions'
import { yamlLineChanges } from './yaml-line-changes'
import { ContextFeedback } from '@/components/context-feedback'
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import Editor, { DiffEditor, loader, useMonaco } from '@monaco-editor/react'
import type * as Monaco from 'monaco-editor'
import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  FullscreenExitOutlined,
  FullscreenOutlined,
  FileSearchOutlined,
} from '@ant-design/icons'
import {
  App,
  Button,
  Card,
  Checkbox,
  Popover,
  Segmented,
  Space,
  Spin,
  Typography,
  theme,
} from 'antd'
import { usePreferencesStore } from '@/stores/preferences-store'
import { resolveThemeMode } from '@/theme/app-theme'
import { configureMonacoYaml, type MonacoYaml } from 'monaco-yaml'
import EditorWorker from 'monaco-editor/esm/vs/editor/editor.worker?worker'
import YamlWorker from 'monaco-yaml/yaml.worker?worker'
import './resource-operation-panels.css'
import './k8s-yaml-editor.css'
import { useI18n } from '@/i18n'
import { k8sYamlSchema } from '@/schemas/k8s-yaml-schema'
import { analyzeK8sYaml, type K8sYamlAnalysis, type K8sYamlIssue } from './k8s-yaml-analysis'
import { formatK8sResourceYaml } from './k8s-yaml-format'
import { ensureYamlLanguage } from './monaco-yaml-language'
import { releaseOwnedDiffModels } from './yaml-diff-model-lifecycle'
import { yamlChangeReview, yamlValuePreview, type YamlChange } from './yaml-change-review'

const { Text } = Typography

declare global {
  interface Window {
    MonacoEnvironment?: {
      getWorker?: (_moduleId: string, label: string) => Worker
    }
  }
}

function ensureMonacoWorkers() {
  if (window.MonacoEnvironment?.getWorker) {
    return
  }
  window.MonacoEnvironment = {
    getWorker(_moduleId: string, label: string) {
      switch (label) {
        case 'yaml':
          return new YamlWorker()
        default:
          return new EditorWorker()
      }
    },
  }
}

if (typeof window !== 'undefined') {
  ensureMonacoWorkers()
  loader.config({ monaco: await import('monaco-editor') })
}

const noIssues: K8sYamlIssue[] = []
const analysisMarkerOwner = 'soha-k8s-yaml'
const yamlServices = new WeakMap<typeof Monaco, { handle: MonacoYaml; users: number }>()
const resourceYamlBaselines = new WeakMap<
  Monaco.editor.ITextModel,
  Monaco.editor.ITextModel | null
>()

function acquireYamlService(monaco: typeof Monaco) {
  let service = yamlServices.get(monaco)
  if (!service) {
    ensureYamlLanguage(monaco)
    const handle = configureMonacoYaml(
      {
        ...monaco,
        languages: {
          ...monaco.languages,
          register: (language) => {
            if (!monaco.languages.getLanguages().some(({ id }) => id === language.id)) {
              monaco.languages.register(language)
            }
          },
          registerDocumentFormattingEditProvider: (selector, provider) =>
            monaco.languages.registerDocumentFormattingEditProvider(selector, {
              ...provider,
              provideDocumentFormattingEdits: (model, options, cancellation) => {
                const baseline = resourceYamlBaselines.get(model)
                if (baseline === undefined)
                  return provider.provideDocumentFormattingEdits(model, options, cancellation)

                const draft = model.getValue()
                const formatted = formatK8sResourceYaml(draft, baseline?.getValue() ?? '')
                return formatted === draft
                  ? []
                  : [{ range: model.getFullModelRange(), text: formatted }]
              },
            }),
        },
        editor: {
          ...monaco.editor,
          createWebWorker: <T extends object>(
            workerOptions:
              | Parameters<typeof monaco.createWebWorker>[0]
              | Monaco.editor.IInternalWebWorkerOptions,
          ) =>
            'worker' in workerOptions
              ? monaco.editor.createWebWorker<T>(workerOptions)
              : monaco.createWebWorker<T>(workerOptions),
        },
      },
      {
        enableSchemaRequest: false,
        isKubernetes: true,
        schemas: [
          {
            fileMatch: ['file:///k8s/*/*.yaml'],
            uri: 'inmemory://schema/k8s-resource.json',
            schema: k8sYamlSchema,
          },
        ],
      },
    )
    service = { handle, users: 0 }
    yamlServices.set(monaco, service)
  }
  const active = service
  active.users += 1
  return () => {
    active.users -= 1
    if (active.users === 0) {
      active.handle.dispose()
      yamlServices.delete(monaco)
    }
  }
}

function issueMarker(
  monaco: typeof Monaco,
  model: Monaco.editor.ITextModel,
  issue: K8sYamlIssue,
  blocking: boolean,
) {
  const { lineNumber, column } = model.validatePosition({
    lineNumber: issue.line,
    column: issue.column,
  })
  return {
    severity: blocking ? monaco.MarkerSeverity.Error : monaco.MarkerSeverity.Warning,
    message: issue.message,
    startLineNumber: lineNumber,
    startColumn: column,
    endLineNumber: lineNumber,
    endColumn: Math.min(column + 1, model.getLineMaxColumn(lineNumber)),
  }
}

function syncMonacoEditorValue(
  editor: Monaco.editor.IStandaloneCodeEditor,
  nextValue: string,
  readOnly: boolean,
) {
  const model = editor.getModel?.()
  if (readOnly || !model || !editor.executeEdits) {
    editor.setValue?.(nextValue)
    return
  }
  editor.executeEdits('', [
    {
      range: model.getFullModelRange(),
      text: nextValue,
      forceMoveMarkers: true,
    },
  ])
  editor.pushUndoStop?.()
}

function YamlDiagnostics({
  issues,
  zh,
  canReveal,
  onReveal,
  inToolbar,
}: {
  issues: (K8sYamlIssue & { blocking: boolean })[]
  zh: boolean
  canReveal: boolean
  onReveal: (issue: K8sYamlIssue) => void
  inToolbar: boolean
}) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const title = zh ? 'YAML 诊断' : 'YAML diagnostics'
  const panel = (
    <section className="soha-k8s-yaml-diagnostics" id={id} aria-label={title}>
      {!inToolbar && (
        <div className="soha-k8s-yaml-diagnostics__heading">
          <Text strong>{title}</Text>
          <Text type="secondary">{issues.length}</Text>
        </div>
      )}
      <ul className="soha-k8s-yaml-diagnostics__list">
        {issues.map((issue, index) => (
          <li key={`${issue.line}:${issue.column}:${index}`}>
            <button
              type="button"
              onClick={() => {
                setOpen(false)
                onReveal(issue)
              }}
              disabled={!canReveal}
            >
              <span className={issue.blocking ? 'is-error' : 'is-warning'}>
                {issue.blocking ? (zh ? '错误' : 'Error') : zh ? '提示' : 'Hint'}
              </span>
              <span className="soha-k8s-yaml-diagnostics__location">
                {zh
                  ? `第 ${issue.line} 行，第 ${issue.column} 列`
                  : `Line ${issue.line}, column ${issue.column}`}
              </span>
              <span className="soha-k8s-yaml-diagnostics__message">{issue.message}</span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
  if (!inToolbar) return panel
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      trigger="click"
      placement="bottomRight"
      content={panel}
      getPopupContainer={(trigger) =>
        trigger.closest<HTMLElement>('.soha-k8s-yaml-workspace') ?? trigger.ownerDocument.body
      }
      classNames={{ root: 'soha-yaml-diagnostics-popover' }}
      destroyOnHidden
    >
      <Button
        className="soha-yaml-diagnostics-trigger"
        type="text"
        size="small"
        danger={issues.some((issue) => issue.blocking)}
        aria-expanded={open}
        aria-controls={open ? id : undefined}
      >
        {zh ? `${issues.length} 项诊断` : `${issues.length} diagnostics`}
      </Button>
    </Popover>
  )
}

export function K8sYamlEditor({
  value,
  original,
  serverChanged,
  onCompareLatest,
  loading,
  error,
  onChange,
  onReset,
  onSave,
  onApply,
  saveDisabled,
  applyDisabled,
  applyDisabledReason,
  applying,
  editorHeight = 'clamp(360px, 64vh, 620px)',
  applyLabel,
  readOnly = false,
  mode = 'resource',
  header,
  analysis,
}: {
  value: string
  original?: string
  serverChanged?: boolean
  onCompareLatest?: () => void
  loading?: boolean
  error?: Error | null
  onChange?: (value: string) => void
  onReset?: () => void
  onSave?: () => void
  onApply?: () => void
  saveDisabled?: boolean
  applyDisabled?: boolean
  applyDisabledReason?: string
  applying?: boolean
  editorHeight?: number | string
  applyLabel?: string
  readOnly?: boolean
  mode?: 'resource' | 'create' | 'comparison'
  header?: ReactNode
  analysis?: K8sYamlAnalysis
}) {
  const { t, localeCode } = useI18n()
  const { message } = App.useApp()
  const zh = localeCode === 'zh_CN'
  const monaco = useMonaco()
  const id = useId()
  const editorPath = `file:///k8s/${encodeURIComponent(id)}/draft.yaml`
  const standalonePath = `file:///k8s/${encodeURIComponent(id)}/standalone.yaml`
  const originalPath = `file:///k8s/${encodeURIComponent(id)}/original.yaml`
  const [comparisonView, setView] = useState<'split' | 'review'>('split')
  const creating = mode === 'create'
  const editingResource = mode === 'resource' && !readOnly
  const inline = editingResource && original !== undefined
  const compact = inline || creating
  const comparing = inline || (mode === 'comparison' && original !== undefined)
  const awaitingBaseline = editingResource && !inline
  const view = inline ? 'inline' : comparisonView
  const [onlyChanges, setOnlyChanges] = useState(true)
  const [diff, setDiff] = useState<{
    original: string
    modified: string
    hunks: Monaco.editor.ILineChange[]
  } | null>(null)
  const [selectedKey, setSelectedKey] = useState<string>()
  const [fullscreen, setFullscreen] = useState(false)
  const [fullscreenError, setFullscreenError] = useState('')
  const hostRef = useRef<HTMLDivElement>(null)
  const [diffEditor, setDiffEditor] = useState<Monaco.editor.IStandaloneDiffEditor | null>(null)
  const [draftEditor, setDraftEditor] = useState<Monaco.editor.IStandaloneCodeEditor | null>(null)
  const diffEditorRef = useRef<Monaco.editor.IStandaloneDiffEditor | null>(null)
  const ownedModelsRef = useRef<Monaco.editor.IDiffEditorModel | null>(null)
  useLayoutEffect(() => {
    const models = inline ? diffEditor?.getModel() : null
    const model = creating ? draftEditor?.getModel() : models?.modified
    if (!model) return

    resourceYamlBaselines.set(model, models?.original ?? null)
    return () => {
      resourceYamlBaselines.delete(model)
    }
  }, [creating, diffEditor, draftEditor, inline])
  useLayoutEffect(
    () => () => {
      releaseOwnedDiffModels({
        getModel: () => ownedModelsRef.current,
        setModel: () => {
          if (diffEditorRef.current?.getModel()) diffEditorRef.current.setModel(null)
        },
      })
      ownedModelsRef.current = null
    },
    [],
  )
  useLayoutEffect(() => {
    const host = hostRef.current
    if (!editingResource || fullscreen || !host || typeof ResizeObserver === 'undefined') return
    let observedPanel: HTMLElement | null = null
    const update = () => {
      // The inspector moves its portal between docked and floating containers.
      const panel = host.closest<HTMLElement>(
        '.soha-split-card-drawer__body, .ant-drawer-body, .soha-content',
      )
      if (observedPanel !== panel) {
        if (observedPanel) observer.unobserve(observedPanel)
        if (panel) observer.observe(panel)
        observedPanel = panel
      }
      if (
        !panel ||
        !panel.clientHeight ||
        !host.getClientRects().length ||
        host.closest('.ant-modal')
      )
        return
      const offset =
        host.getBoundingClientRect().top -
        panel.getBoundingClientRect().top -
        panel.clientTop +
        panel.scrollTop
      const padding = Number.parseFloat(getComputedStyle(panel).paddingBottom)
      const height = `${Math.max(260, Math.floor(panel.clientHeight - offset - padding))}px`
      if (host.style.getPropertyValue('--yaml-available-height') !== height)
        host.style.setProperty('--yaml-available-height', height)
    }
    const observer = new ResizeObserver(update)
    observer.observe(host)
    update()
    return () => {
      observer.disconnect()
      host.style.removeProperty('--yaml-available-height')
    }
  }, [editingResource, fullscreen])
  const changeRef = useRef(onChange)
  const lastNotifiedValueRef = useRef(value)
  const previousValueRef = useRef(value)
  const initialModifiedRef = useRef(value)
  const pendingLocalEditsRef = useRef<string[]>([])
  const syncingModifiedRef = useRef(false)
  changeRef.current = onChange
  if (comparing && !diffEditor) initialModifiedRef.current = value
  if (!comparing || !diffEditor) lastNotifiedValueRef.current = value
  const { token } = theme.useToken()
  const preference = usePreferencesStore((state) => state.themeMode)
  // useToken also rerenders this surface when a system theme changes.
  const dark = resolveThemeMode(preference) === 'dark'
  const editorTheme = dark ? 'soha-yaml-dark' : 'soha-yaml-light'
  const changed = comparing && value !== original
  const busy = Boolean(loading || applying)
  const activeEditor = comparing ? diffEditor?.getModifiedEditor() : draftEditor
  const diagnosticModel = activeEditor?.getModel()
  const hunks = diff?.original === original && diff?.modified === value ? diff.hunks : null
  const waitingForDiff = inline && changed && !hunks
  const validation = useMemo(
    () =>
      loading || awaitingBaseline || waitingForDiff || !value.trim()
        ? undefined
        : (analysis ?? analyzeK8sYaml(value, zh)),
    [analysis, awaitingBaseline, loading, waitingForDiff, value, zh],
  )
  const localIssues = validation?.issues ?? noIssues
  const target = validation?.resources[0]
  const checkFields = Boolean(analysis || inline)
  const invalidYaml = localIssues.some((issue) => issue.source === 'syntax')
  const invalidDraft = invalidYaml || (checkFields && localIssues.length > 0)
  const [schemaMarkers, setSchemaMarkers] = useState<Monaco.editor.IMarker[]>([])
  const issues = useMemo(() => {
    const localLines = new Set(localIssues.map((issue) => issue.line))
    const blockedIssues = localIssues.map((issue) => ({
      ...issue,
      blocking: checkFields || issue.source === 'syntax',
    }))
    return [
      ...blockedIssues,
      ...schemaMarkers
        .filter((marker) => !localLines.has(marker.startLineNumber))
        .map((marker) => ({
          line: marker.startLineNumber,
          column: marker.startColumn,
          message: marker.message,
          blocking: false,
        })),
    ]
  }, [checkFields, localIssues, schemaMarkers])

  useEffect(() => {
    if (!monaco) return
    monaco.editor.defineTheme(editorTheme, {
      base: dark ? 'vs-dark' : 'vs',
      inherit: true,
      rules: [],
      colors: {
        'editor.background': token.colorBgContainer,
        'editorGutter.background': token.colorBgContainer,
        // Monaco accepts hex colors; Ant Design's dark background tokens are rgba().
        'diffEditor.insertedLineBackground': `${token.colorSuccess}20`,
        'diffEditor.removedLineBackground': `${token.colorError}20`,
        'diffEditor.insertedTextBackground': `${token.colorSuccess}40`,
        'diffEditor.removedTextBackground': `${token.colorError}40`,
      },
    })
    monaco.editor.setTheme(editorTheme)
  }, [monaco, dark, editorTheme, token.colorBgContainer, token.colorSuccess, token.colorError])
  const changes = useMemo(
    () =>
      readOnly && original !== undefined && hunks ? yamlChangeReview(original, value, hunks) : [],
    [readOnly, original, value, hunks],
  )
  const lineChanges = useMemo(
    () => (inline && changed && hunks ? yamlLineChanges(original, value, hunks) : []),
    [inline, changed, original, value, hunks],
  )
  const selected = changes.find((item) => item.key === selectedKey) ?? changes[0]
  const added =
    hunks?.reduce(
      (sum, item) =>
        sum +
        (item.modifiedEndLineNumber
          ? item.modifiedEndLineNumber - item.modifiedStartLineNumber + 1
          : 0),
      0,
    ) ?? 0
  const removed =
    hunks?.reduce(
      (sum, item) =>
        sum +
        (item.originalEndLineNumber
          ? item.originalEndLineNumber - item.originalStartLineNumber + 1
          : 0),
      0,
    ) ?? 0

  useEffect(() => (monaco ? acquireYamlService(monaco) : undefined), [monaco])

  useEffect(() => {
    if (!monaco || !diagnosticModel || diagnosticModel.isDisposed()) return
    const update = () => {
      setSchemaMarkers(
        monaco.editor.getModelMarkers({ owner: 'yaml', resource: diagnosticModel.uri }),
      )
    }
    const markers = monaco.editor.onDidChangeMarkers((uris) => {
      if (uris.some((uri) => uri.toString() === diagnosticModel.uri.toString())) update()
    })
    const content = diagnosticModel.onDidChangeContent(() => {
      monaco.editor.setModelMarkers(diagnosticModel, 'yaml', [])
      setSchemaMarkers([])
    })
    update()
    return () => {
      content.dispose()
      markers.dispose()
      setSchemaMarkers([])
    }
  }, [diagnosticModel, monaco])

  useEffect(() => {
    if (!monaco || !diagnosticModel || diagnosticModel.isDisposed()) return
    monaco.editor.setModelMarkers(
      diagnosticModel,
      analysisMarkerOwner,
      localIssues.map((issue) =>
        issueMarker(monaco, diagnosticModel, issue, checkFields || issue.source === 'syntax'),
      ),
    )
    return () => {
      if (!diagnosticModel.isDisposed())
        monaco.editor.setModelMarkers(diagnosticModel, analysisMarkerOwner, [])
    }
  }, [checkFields, diagnosticModel, monaco, localIssues])

  useEffect(() => {
    const updateFullscreen = () => setFullscreen(document.fullscreenElement === hostRef.current)
    document.addEventListener('fullscreenchange', updateFullscreen)
    return () => {
      document.removeEventListener('fullscreenchange', updateFullscreen)
    }
  }, [])

  useEffect(() => {
    if (!comparing) setDiffEditor(null)
  }, [comparing])

  useLayoutEffect(() => {
    const valueChanged = previousValueRef.current !== value
    previousValueRef.current = value
    if (!valueChanged) return
    if (!diffEditor || !comparing) return
    const modifiedEditor = diffEditor.getModifiedEditor()
    const pending = pendingLocalEditsRef.current
    if (modifiedEditor.getValue() === value) {
      pending.length = 0
      lastNotifiedValueRef.current = value
      return
    }
    const echoedIndex = pending.indexOf(value)
    if (echoedIndex !== -1) {
      pending.splice(0, echoedIndex + 1)
      return
    }
    pending.length = 0
    lastNotifiedValueRef.current = value
    syncingModifiedRef.current = true
    try {
      syncMonacoEditorValue(modifiedEditor, value, busy || readOnly)
    } finally {
      syncingModifiedRef.current = false
    }
  }, [busy, comparing, diffEditor, readOnly, value])

  useEffect(() => {
    if (!diffEditor || !comparing) return
    const modified = diffEditor.getModifiedEditor()
    const pending = modified.createDecorationsCollection()
    const countChanges = () => {
      pending.clear()
      const hunks = diffEditor.getLineChanges()
      setDiff(
        hunks
          ? {
              original: diffEditor.getOriginalEditor().getValue(),
              modified: diffEditor.getModifiedEditor().getValue(),
              hunks,
            }
          : null,
      )
    }
    const subscriptions = [
      diffEditor.onDidUpdateDiff(countChanges),
      modified.onDidChangeModelContent((event) => {
        if (!readOnly)
          pending.set(
            event.changes.map(({ range, text }) => ({
              range,
              options: {
                isWholeLine: true,
                linesDecorationsClassName: text
                  ? 'soha-yaml-pending-add'
                  : 'soha-yaml-pending-remove',
              },
            })),
          )
        if (syncingModifiedRef.current) return
        const next = diffEditor.getModifiedEditor().getValue()
        if (next !== lastNotifiedValueRef.current) {
          lastNotifiedValueRef.current = next
          pendingLocalEditsRef.current.push(next)
          changeRef.current?.(next)
        }
      }),
    ]
    countChanges()
    return () => {
      pending.clear()
      subscriptions.forEach((subscription) => subscription.dispose())
    }
  }, [comparing, diffEditor, readOnly])

  const revealChange = (change: YamlChange) => {
    setSelectedKey(change.key)
    const editor = diffEditor?.getModifiedEditor()
    editor?.setPosition({ lineNumber: change.line, column: 1 })
    editor?.revealLineInCenter(change.line)
  }

  const revealIssue = (issue: K8sYamlIssue) => {
    const model = activeEditor?.getModel()
    if (!activeEditor || !model) return
    const position = model.validatePosition({ lineNumber: issue.line, column: issue.column })
    activeEditor.setPosition(position)
    activeEditor.revealPositionInCenter(position)
    activeEditor.focus()
  }

  const formatYaml = async () => {
    try {
      const action = activeEditor?.getAction('editor.action.formatDocument')
      if (!action?.isSupported()) throw new Error('YAML formatter unavailable')
      await action.run()
    } catch {
      void message.error(zh ? '无法格式化 YAML。' : 'Unable to format YAML.')
    }
  }

  const navigateChange = (direction: 'previous' | 'next') => {
    if (view !== 'review') return diffEditor?.goToDiff(direction)
    const index = changes.indexOf(selected)
    const next =
      changes[(index + (direction === 'next' ? 1 : -1) + changes.length) % changes.length]
    if (next) revealChange(next)
  }

  const changeTitle = (change: YamlChange) => {
    if (!change.path) return zh ? '文本变更' : 'Text change'
    if (zh && change.path.endsWith('.limits.memory')) return '内存限制'
    if (zh && change.path.endsWith('.requests.memory')) return '内存请求'
    const field = change.path.split('.').pop() ?? change.path
    const labels: Record<string, string> = {
      replicas: '副本数量',
      image: '容器镜像',
      memory: '内存',
      cpu: 'CPU',
      command: '启动命令',
      args: '启动参数',
    }
    return zh ? (labels[field] ?? field) : field
  }

  const toggleFullscreen = async () => {
    try {
      setFullscreenError('')
      if (document.fullscreenElement === hostRef.current) await document.exitFullscreen()
      else await hostRef.current?.requestFullscreen()
    } catch {
      setFullscreenError(
        zh
          ? '无法进入全屏，请检查浏览器全屏权限。'
          : 'Fullscreen is unavailable. Check browser permissions.',
      )
    }
  }

  const options: Monaco.editor.IStandaloneEditorConstructionOptions = {
    automaticLayout: true,
    minimap: { enabled: false },
    autoIndent: 'none',
    autoIndentOnPaste: false,
    formatOnPaste: false,
    formatOnType: false,
    occurrencesHighlight: 'off',
    wordWrap: inline ? 'off' : 'on',
    lineNumbersMinChars: 3,
    scrollBeyondLastLine: false,
    tabSize: 2,
    insertSpaces: true,
    readOnly: busy || readOnly,
    ariaLabel: readOnly
      ? zh
        ? '资源 YAML，只读'
        : 'Resource YAML, read-only'
      : zh
        ? 'YAML 草稿编辑器'
        : 'YAML draft editor',
    padding: { top: 12, bottom: 12 },
  }

  const blocked = Boolean(
    applyDisabled || invalidDraft || busy || error || serverChanged || !value.trim(),
  )
  const fullLabel = zh
    ? fullscreen
      ? '退出全屏'
      : '全屏'
    : fullscreen
      ? 'Exit fullscreen'
      : 'Fullscreen'
  if (awaitingBaseline) {
    return (
      <div ref={hostRef} className="soha-k8s-yaml-workspace is-compact is-inline">
        <Card className="soha-k8s-yaml-card" classNames={{ body: 'soha-k8s-yaml-body' }}>
          {header}
          {error ? (
            <ContextFeedback showIcon type="error" title={error.message} />
          ) : (
            <div className="soha-k8s-yaml-loading" role="status">
              <Spin aria-label={zh ? '正在加载 YAML' : 'Loading YAML'} />
            </div>
          )}
        </Card>
      </div>
    )
  }

  const diagnostics = issues.length ? (
    <YamlDiagnostics
      issues={issues}
      zh={zh}
      canReveal={Boolean(activeEditor)}
      onReveal={revealIssue}
      inToolbar={compact}
    />
  ) : null
  return (
    <div
      ref={hostRef}
      className={`soha-k8s-yaml-workspace${compact ? ' is-compact' : ''}${inline ? ' is-inline' : ''}`}
      style={{ background: fullscreen ? token.colorBgContainer : undefined }}
    >
      <Card
        className={
          compact ? 'soha-k8s-yaml-card' : 'soha-detail-card soha-yaml-card soha-k8s-yaml-card'
        }
        classNames={{ body: 'soha-k8s-yaml-body' }}
      >
        {header}
        {compact ? (
          <YamlEditorActions
            comparison={
              inline
                ? {
                    instance: diffEditor,
                    changes: lineChanges,
                    draft: value,
                    original,
                    target: target
                      ? [target.kind, target.namespace, target.name].filter(Boolean).join(' / ')
                      : undefined,
                  }
                : undefined
            }
            draftEditor={creating ? draftEditor : undefined}
            diagnostics={diagnostics}
            status={
              issues.length
                ? undefined
                : waitingForDiff
                  ? zh
                    ? '校验中…'
                    : 'Validating…'
                  : loading
                    ? zh
                      ? '加载中…'
                      : 'Loading…'
                    : value.trim()
                      ? zh
                        ? '语法正确'
                        : 'Valid syntax'
                      : creating
                        ? zh
                          ? '等待输入'
                          : 'Awaiting input'
                        : 'YAML'
            }
            disabled={blocked || readOnly}
            busy={busy}
            applying={applying}
            onApply={onApply}
            fullscreenHost={fullscreen ? hostRef.current : null}
            applyLabel={applyLabel ?? t('common.apply', 'Apply')}
          >
            <YamlIconButton
              className="soha-yaml-fullscreen"
              label={fullLabel}
              icon={fullscreen ? 'minimize-2' : 'maximize-2'}
              onClick={() => void toggleFullscreen()}
            />
            {onChange && (
              <YamlIconButton
                label={zh ? '格式化' : 'Format YAML'}
                icon="code"
                disabled={
                  readOnly ||
                  busy ||
                  waitingForDiff ||
                  invalidYaml ||
                  !value.trim() ||
                  !activeEditor
                }
                onClick={() => void formatYaml()}
              />
            )}
            {onReset && (
              <YamlIconButton
                label={t('common.reset', 'Reset')}
                icon="rotate-ccw"
                disabled={readOnly || busy}
                onClick={onReset}
              />
            )}
            {onSave && !saveDisabled && (
              <YamlIconButton
                label={t('yamlEditor.saveDraft', 'Save Draft')}
                icon="save"
                disabled={readOnly || busy}
                onClick={onSave}
              />
            )}
          </YamlEditorActions>
        ) : (
          <div className="soha-k8s-yaml-toolbar">
            <Space wrap size={8}>
              {comparing ? (
                <Segmented
                  aria-label={zh ? 'YAML 对比方式' : 'YAML comparison view'}
                  value={comparisonView}
                  onChange={setView}
                  options={[
                    { value: 'split', label: zh ? '双栏对比' : 'Side by side' },
                    { value: 'review', label: zh ? '变更审阅' : 'Change review' },
                  ]}
                />
              ) : (
                <Text strong>{zh ? 'YAML · 只读' : 'YAML · Read-only'}</Text>
              )}
              {comparing ? (
                <Text type={changed ? undefined : 'secondary'} role="status">
                  {changed
                    ? hunks == null
                      ? zh
                        ? '计算差异…'
                        : 'Comparing…'
                      : zh
                        ? `${changes.length} 处变更`
                        : `${changes.length} ${changes.length === 1 ? 'change' : 'changes'}`
                    : zh
                      ? '无变更'
                      : 'No changes'}
                </Text>
              ) : null}
              {changed && hunks ? (
                <span
                  className="soha-k8s-yaml-counts"
                  aria-label={
                    zh
                      ? `新增 ${added} 行，删除 ${removed} 行`
                      : `${added} lines added, ${removed} lines removed`
                  }
                >
                  <span className="is-added">+{added}</span>
                  <span className="is-removed">−{removed}</span>
                </span>
              ) : null}
            </Space>
            <Space wrap size={8}>
              <Button
                aria-label={fullLabel}
                icon={fullscreen ? <FullscreenExitOutlined /> : <FullscreenOutlined />}
                onClick={() => void toggleFullscreen()}
              />
            </Space>
          </div>
        )}
        {serverChanged ? (
          <ContextFeedback
            showIcon
            type="warning"
            title={
              zh
                ? '集群内容已变化，当前草稿已保留。请先与最新版本重新对比。'
                : 'The cluster resource changed. Your draft is preserved; compare with the latest version before applying.'
            }
            action={
              <Button size="small" disabled={busy} onClick={onCompareLatest}>
                {zh ? '与最新版本对比' : 'Compare latest'}
              </Button>
            }
          />
        ) : null}
        {applyDisabledReason || error || fullscreenError ? (
          <ContextFeedback
            showIcon
            type="error"
            title={applyDisabledReason || error?.message || fullscreenError}
          />
        ) : null}
        <div
          className={`soha-k8s-yaml-content ${comparing && view === 'split' ? 'is-split' : ''} ${comparing && view === 'review' ? 'is-review' : ''}`}
          style={{ height: fullscreen || inline ? undefined : editorHeight }}
        >
          {comparing && view === 'review' ? (
            <aside
              className="soha-k8s-yaml-directory"
              aria-label={zh ? '变更目录' : 'Change directory'}
            >
              <div className="soha-k8s-yaml-directory-heading">
                <Text strong>{zh ? '变更目录' : 'Changes'}</Text>
                <Text type="secondary">{changes.length}</Text>
              </div>
              <nav className="soha-k8s-yaml-change-list">
                {changes.map((change, index) => (
                  <button
                    type="button"
                    key={change.key}
                    className="soha-k8s-yaml-change"
                    aria-current={selected?.key === change.key ? 'location' : undefined}
                    onClick={() => revealChange(change)}
                  >
                    <span className="soha-k8s-yaml-change-title">
                      <span>{String(index + 1).padStart(2, '0')}</span>
                      {changeTitle(change)}
                    </span>
                    <code className="soha-k8s-yaml-change-path" title={change.path}>
                      {change.path ??
                        (zh ? `第 ${change.line} 行附近` : `Near line ${change.line}`)}
                    </code>
                    {change.before !== undefined ? (
                      <span className="soha-k8s-yaml-change-value is-removed">
                        <span aria-hidden>−</span>
                        <code>
                          {yamlValuePreview(change.before, change.after) ||
                            (zh ? '空值' : 'Empty value')}
                        </code>
                      </span>
                    ) : null}
                    {change.after !== undefined ? (
                      <span className="soha-k8s-yaml-change-value is-added">
                        <span aria-hidden>+</span>
                        <code>
                          {yamlValuePreview(change.after, change.before) ||
                            (zh ? '空值' : 'Empty value')}
                        </code>
                      </span>
                    ) : null}
                  </button>
                ))}
              </nav>
              {!changes.length ? (
                <div className="soha-k8s-yaml-directory-empty">
                  <FileSearchOutlined />
                  <Text>
                    {changed
                      ? zh
                        ? '正在计算差异'
                        : 'Comparing changes'
                      : zh
                        ? '暂无变更'
                        : 'No changes yet'}
                  </Text>
                  <Text type="secondary">
                    {zh
                      ? '在此查看两侧资源不同的字段和值。'
                      : 'Changed fields and values appear here.'}
                  </Text>
                </div>
              ) : null}
            </aside>
          ) : null}
          <div className="soha-k8s-yaml-document">
            {comparing && !inline ? (
              <div className="soha-k8s-yaml-diff-tools">
                <Checkbox
                  checked={onlyChanges}
                  onChange={(event) => setOnlyChanges(event.target.checked)}
                >
                  {zh ? '折叠未修改内容' : 'Fold unchanged regions'}
                </Checkbox>
                <Space size={4}>
                  {view === 'review' && selected ? (
                    <Text type="secondary">
                      {changes.indexOf(selected) + 1} / {changes.length}
                    </Text>
                  ) : null}
                  {(['previous', 'next'] as const).map((direction) => (
                    <Button
                      key={direction}
                      type="text"
                      aria-label={
                        direction === 'previous'
                          ? zh
                            ? '上一处'
                            : 'Previous'
                          : zh
                            ? '下一处'
                            : 'Next'
                      }
                      icon={direction === 'previous' ? <ArrowUpOutlined /> : <ArrowDownOutlined />}
                      disabled={!changed || !hunks?.length}
                      onClick={() => navigateChange(direction)}
                    />
                  ))}
                </Space>
              </div>
            ) : null}
            {!compact && (
              <div className="soha-k8s-yaml-labels">
                {comparing ? (
                  <span className="soha-k8s-yaml-original-label">
                    {zh ? '左侧资源 · 只读' : 'Left resource · Read-only'}
                  </span>
                ) : null}
                <span>
                  {readOnly
                    ? zh
                      ? comparing
                        ? '右侧资源 · 只读'
                        : '资源内容 · 只读'
                      : comparing
                        ? 'Right resource · Read-only'
                        : 'Resource content · Read-only'
                    : zh
                      ? '待应用草稿 · 可编辑'
                      : 'Draft · Editable'}
                </span>
              </div>
            )}
            <div className="soha-k8s-yaml-editor" aria-busy={loading}>
              {comparing ? (
                <DiffEditor
                  height="100%"
                  language="yaml"
                  theme={editorTheme}
                  original={original}
                  modified={initialModifiedRef.current}
                  originalModelPath={originalPath}
                  modifiedModelPath={editorPath}
                  keepCurrentOriginalModel
                  keepCurrentModifiedModel
                  onMount={(instance) => {
                    diffEditorRef.current = instance
                    ownedModelsRef.current = instance.getModel()
                    setDiffEditor(instance)
                  }}
                  options={{
                    ...options,
                    originalEditable: false,
                    originalAriaLabel: readOnly
                      ? zh
                        ? '左侧资源，只读'
                        : 'Left resource, read-only'
                      : zh
                        ? '集群基准，只读'
                        : 'Cluster baseline, read-only',
                    modifiedAriaLabel: readOnly
                      ? zh
                        ? '右侧资源，只读'
                        : 'Right resource, read-only'
                      : options.ariaLabel,
                    renderSideBySide: view === 'split',
                    compactMode: inline,
                    renderIndicators: true,
                    renderMarginRevertIcon: false,
                    renderGutterMenu: false,
                    renderOverviewRuler: !inline,
                    diffWordWrap: inline ? 'off' : 'inherit',
                    renderSideBySideInlineBreakpoint: 760,
                    useInlineViewWhenSpaceIsLimited: true,
                    ignoreTrimWhitespace: false,
                    hideUnchangedRegions: {
                      enabled: readOnly && changed && onlyChanges,
                      contextLineCount: 3,
                      minimumLineCount: 4,
                      revealLineCount: 10,
                    },
                  }}
                />
              ) : (
                <Editor
                  height="100%"
                  language="yaml"
                  path={standalonePath}
                  theme={editorTheme}
                  value={value}
                  onMount={setDraftEditor}
                  onChange={(nextValue) => onChange?.(nextValue ?? '')}
                  options={options}
                />
              )}
            </div>
          </div>
        </div>
        {compact ? null : diagnostics}
      </Card>
    </div>
  )
}
