import { UploadOutlined } from '@ant-design/icons'
import { Button, Form, Input, InputNumber, Modal } from 'antd'
import { useId, useRef, useState } from 'react'
import type { ChangeEvent } from 'react'
import { ContextFeedback } from '@/components/context-feedback'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import {
  CONFLICT_EXAMPLE,
  IMPORT_EXAMPLE,
  IMPORT_LIMIT,
  NAME_LIMIT,
  X_RANGE,
  Y_RANGE,
  validCoordinate,
  validateNetworkImport,
} from './model'
import type { NetworkGraph, NetworkNode, Translate } from './model'

type NodeEdit = Pick<NetworkNode, 'name' | 'x' | 'y'>

export function EditDeviceDialog({
  node, text, open, onApply, onCancel, afterClose,
}: {
  node: NetworkNode
  text: Translate
  open: boolean
  onApply: (node: NetworkNode) => void
  onCancel: () => void
  afterClose: () => void
}) {
  const [form] = Form.useForm<NodeEdit>()

  return (
    <Modal
      open={open}
      afterClose={afterClose}
      title={text('编辑设备', 'Edit device')}
      okText={text('应用到草稿', 'Apply to draft')}
      cancelText={text('取消', 'Cancel')}
      onOk={() => form.submit()}
      onCancel={onCancel}
      width={440}
      style={viewportModalStyle}
      styles={operationModalStyles}
    >
      <Form<NodeEdit>
        form={form}
        layout="vertical"
        initialValues={node}
        onFinish={(values) => onApply({ ...node, ...values, name: values.name.trim() })}
      >
        <Form.Item
          name="name"
          label={text('设备名称', 'Device name')}
          rules={[
            { required: true, whitespace: true, message: text('请输入设备名称。', 'Enter a device name.') },
            {
              pattern: /^[^\r\n\t]+$/,
              max: NAME_LIMIT,
              message: text('请输入 1–64 个字符，名称须为单行。', 'Enter 1–64 characters on a single line.'),
            },
          ]}
        >
          <Input autoFocus maxLength={NAME_LIMIT} />
        </Form.Item>
        <div className="soha-network-coordinate-fields">
          <Form.Item
            name="x"
            label={text('横向位置 X (%)', 'Horizontal position X (%)')}
            rules={[{
              validator: (_rule, value: unknown) => validCoordinate(value, X_RANGE)
                ? Promise.resolve()
                : Promise.reject(new Error(text('请输入 16–84 的整数。', 'Enter an integer from 16 to 84.'))),
            }]}
          >
            <InputNumber min={X_RANGE.min} max={X_RANGE.max} className="soha-network-coordinate-input" />
          </Form.Item>
          <Form.Item
            name="y"
            label={text('纵向位置 Y (%)', 'Vertical position Y (%)')}
            rules={[{
              validator: (_rule, value: unknown) => validCoordinate(value, Y_RANGE)
                ? Promise.resolve()
                : Promise.reject(new Error(text('请输入 12–88 的整数。', 'Enter an integer from 12 to 88.'))),
            }]}
          >
            <InputNumber min={Y_RANGE.min} max={Y_RANGE.max} className="soha-network-coordinate-input" />
          </Form.Item>
        </div>
      </Form>
    </Modal>
  )
}

export function ImportNetworkDialog({
  base, text, open, onApply, onCancel, afterClose,
}: {
  base: NetworkGraph
  text: Translate
  open: boolean
  onApply: (graph: NetworkGraph) => void
  onCancel: () => void
  afterClose: () => void
}) {
  const inputId = useId()
  const fileInput = useRef<HTMLInputElement>(null)
  const [raw, setRaw] = useState('')
  const [result, setResult] = useState<ReturnType<typeof validateNetworkImport>>()
  const [fileIssue, setFileIssue] = useState('')
  const [readingFile, setReadingFile] = useState(false)
  const issues = fileIssue ? [fileIssue] : result?.issues ?? []
  const added = result?.graph ? {
    nodes: result.nodeChanges.added,
    links: result.linkChanges.added,
  } : undefined
  const updated = result?.graph ? {
    nodes: result.nodeChanges.updated,
    links: result.linkChanges.updated,
  } : undefined
  const hasChanges = !!(added && updated &&
    added.nodes.length + added.links.length + updated.nodes.length + updated.links.length)

  function loadInput(value: string) {
    setRaw(value)
    setFileIssue('')
    setResult(validateNetworkImport(value, base, text))
  }

  async function handleFile(event: ChangeEvent<HTMLInputElement>) {
    const file = event.currentTarget.files?.[0]
    event.currentTarget.value = ''
    if (!file) return
    setReadingFile(true)
    setRaw('')
    setResult(undefined)
    setFileIssue('')
    try {
      if (file.size > IMPORT_LIMIT) {
        setFileIssue(text('JSON 文件超过 64 KB。', 'The JSON file exceeds 64 KB.'))
      } else {
        loadInput((await file.text()).replace(/^\uFEFF/, ''))
      }
    } catch {
      setFileIssue(text('读取文件失败。请重新选择 JSON 文件。', 'Could not read the file. Select the JSON file again.'))
    } finally {
      setReadingFile(false)
    }
  }

  return (
    <Modal
      open={open}
      afterClose={afterClose}
      width={640}
      style={viewportModalStyle}
      styles={operationModalStyles}
      title={text('离线导入拓扑', 'Import topology offline')}
      okText={text('应用到草稿', 'Apply to draft')}
      cancelText={text('取消', 'Cancel')}
      okButtonProps={{ disabled: readingFile || !hasChanges }}
      onOk={() => {
        if (!readingFile && hasChanges && result?.graph) onApply(result.graph)
      }}
      onCancel={onCancel}
    >
      <div className="soha-network-import">
        <div className="soha-network-actions">
          <input ref={fileInput} type="file" accept="application/json,.json" onChange={handleFile} hidden />
          <Button icon={<UploadOutlined />} loading={readingFile} onClick={() => fileInput.current?.click()}>
            {text('选择 JSON 文件', 'Choose JSON file')}
          </Button>
          <Button disabled={readingFile} onClick={() => loadInput(IMPORT_EXAMPLE)}>
            {text('载入示例', 'Load example')}
          </Button>
          <Button disabled={readingFile} onClick={() => loadInput(CONFLICT_EXAMPLE)}>
            {text('载入冲突示例', 'Load conflict example')}
          </Button>
        </div>
        <div className="soha-network-import-field">
          <label htmlFor={inputId}>{text('JSON 内容', 'JSON content')}</label>
          <span>{text('版本 1 · 不超过 64 KB', 'Version 1 · up to 64 KB')}</span>
          <Input.TextArea
            id={inputId}
            className="soha-network-json"
            value={raw}
            disabled={readingFile}
            placeholder={text('在此粘贴 JSON', 'Paste JSON here')}
            autoSize={{ minRows: 5, maxRows: 8 }}
            onChange={(event) => {
              setRaw(event.target.value)
              setFileIssue('')
              setResult(undefined)
            }}
          />
        </div>
        <div>
          <Button disabled={readingFile || !raw.trim()} onClick={() => loadInput(raw)}>
            {text('校验 JSON', 'Validate JSON')}
          </Button>
        </div>
        {issues.length > 0 && (
          <ContextFeedback
            type="error"
            title={text('无法应用导入', 'Import cannot be applied')}
            description={(
              <ul className="soha-network-import-issues">
                {issues.slice(0, 8).map((issue, index) => <li key={index}>{issue}</li>)}
                {issues.length > 8 && (
                  <li>{text(`另有 ${issues.length - 8} 项问题。`, `${issues.length - 8} more issues.`)}</li>
                )}
              </ul>
            )}
          />
        )}
        {added && updated && (
          <div className="soha-network-import-preview" role="status">
            <strong>{text('变更预览', 'Change preview')}</strong>
            {hasChanges ? (
              <dl>
                {([[text('新增', 'Added'), added], [text('更新', 'Updated'), updated]] as const).map(([label, group]) => {
                  const names = [
                    ...group.nodes.map((node) => node.name),
                    ...group.links.map((link) => link.id),
                  ]
                  return (
                    <div key={label}>
                      <dt>{label}</dt>
                      <dd>
                        {text(
                          `${group.nodes.length} 台设备 · ${group.links.length} 条链路`,
                          `${group.nodes.length} devices · ${group.links.length} links`,
                        )}
                        {names.length > 0 && <small>{names.join('、')}</small>}
                      </dd>
                    </div>
                  )
                })}
              </dl>
            ) : <p>{text('这份 JSON 与当前拓扑没有差异。', 'This JSON matches the current topology.')}</p>}
          </div>
        )}
      </div>
    </Modal>
  )
}
