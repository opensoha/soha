import { AnimatedIcon } from '@/components/animated-icon'
import type { SpaceMapSeatMapImportEnvelope } from '@opensoha/contracts/gen/ts/sohaapi'
import { useMutation } from '@tanstack/react-query'
import { Button, Input, InputNumber, Space, Tag, Typography, Upload } from 'antd'
import type { UploadProps } from 'antd'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { ContextFeedback } from '@/components/context-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { localeText, useI18n } from '@/i18n'
import { ApiError } from '@/services/api-client'
import { spaceMapApi } from './api'

const { Text } = Typography
const MAX_DIMENSION_PX = 2048

function normalizeImageFileToDataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(new Error('Failed to read image file'))
    reader.onload = () => {
      const rawUrl = String(reader.result ?? '')
      if (!rawUrl) {
        reject(new Error('Empty image content'))
        return
      }
      const img = new Image()
      img.onload = () => {
        const scale = Math.min(1, MAX_DIMENSION_PX / Math.max(img.width || 1, img.height || 1))
        const targetW = Math.max(1, Math.round((img.width || 1200) * scale))
        const targetH = Math.max(1, Math.round((img.height || 800) * scale))
        const canvas = document.createElement('canvas')
        canvas.width = targetW
        canvas.height = targetH
        const ctx = canvas.getContext('2d')
        if (!ctx) {
          resolve(rawUrl)
          return
        }
        // White backdrop so transparent SVG seating charts stay legible to vision models
        ctx.fillStyle = '#ffffff'
        ctx.fillRect(0, 0, targetW, targetH)
        ctx.drawImage(img, 0, 0, targetW, targetH)
        const isSvgOrPng = file.type === 'image/svg+xml' || file.type === 'image/png'
        resolve(canvas.toDataURL(isSvgOrPng ? 'image/png' : 'image/jpeg', 0.9))
      }
      img.onerror = () => reject(new Error('Unsupported or corrupted image file'))
      img.src = rawUrl
    }
    reader.readAsDataURL(file)
  })
}

export function SeatMapImportModal({
  open,
  defaultFloorName,
  defaultWidth,
  defaultDepth,
  onClose,
  onApplyDraft,
}: {
  open: boolean
  defaultFloorName?: string
  defaultWidth?: number
  defaultDepth?: number
  onClose: () => void
  onApplyDraft: (result: SpaceMapSeatMapImportEnvelope) => void
}) {
  const { localeCode } = useI18n()
  const text = (zh: string, en: string) => localeText(localeCode, zh, en)

  const [fileName, setFileName] = useState<string>()
  const [imageDataUrl, setImageDataUrl] = useState<string>()
  const [floorName, setFloorName] = useState(defaultFloorName ?? '')
  const [widthHint, setWidthHint] = useState<number>(defaultWidth ?? 20)
  const [depthHint, setDepthHint] = useState<number>(defaultDepth ?? 14)
  const [notes, setNotes] = useState('')
  const [fileError, setFileError] = useState<string>()
  const [previewResult, setPreviewResult] = useState<SpaceMapSeatMapImportEnvelope>()

  const convertMutation = useMutation({
    mutationFn: () =>
      spaceMapApi.importSeatMap({
        imageDataUrl: imageDataUrl ?? '',
        ...(floorName.trim() ? { floorName: floorName.trim() } : {}),
        ...(widthHint > 0 ? { widthHint } : {}),
        ...(depthHint > 0 ? { depthHint } : {}),
        ...(notes.trim() ? { notes: notes.trim() } : {}),
      }),
    onSuccess: (result) => {
      setPreviewResult(result)
    },
  })

  const beforeUpload: UploadProps['beforeUpload'] = (file) => {
    setFileError(undefined)
    setPreviewResult(undefined)
    if (!/^image\/(png|jpeg|jpg|webp|svg\+xml)$/.test(file.type)) {
      setFileError(
        text(
          '请上传 PNG、JPG、WebP 或 SVG 格式的企业座位图。',
          'Upload a PNG, JPG, WebP, or SVG seating chart.',
        ),
      )
      return Upload.LIST_IGNORE
    }
    void normalizeImageFileToDataUrl(file)
      .then((dataUrl) => {
        setImageDataUrl(dataUrl)
        setFileName(file.name)
      })
      .catch(() => {
        setFileError(
          text('无法解析所选图片，请检查文件是否损坏。', 'Could not decode the selected image.'),
        )
      })
    return false
  }

  const isServiceUnavailable =
    convertMutation.isError &&
    convertMutation.error instanceof ApiError &&
    convertMutation.error.status === 503

  const title = text('AI 导入座位图', 'AI Import Seat Map')

  return (
    <SplitInspector
      ariaLabel={title}
      dataTestId="seat-map-import-inspector"
      defaultWide
      destroyOnHidden
      open={open}
      title={title}
      width={440}
      onClose={onClose}
      footer={
        <Space>
          <Button onClick={onClose}>{text('取消', 'Cancel')}</Button>
          {previewResult ? (
            <Button
              type="primary"
              onClick={() => {
                onApplyDraft(previewResult)
                onClose()
              }}
            >
              {text(
                `载入 3D 图层并微调（${previewResult.placements.length} 个工位）`,
                `Load into 3D Editor (${previewResult.placements.length} seats)`,
              )}
            </Button>
          ) : (
            <Button
              type="primary"
              icon={<AnimatedIcon name="bot" />}
              disabled={!imageDataUrl}
              loading={convertMutation.isPending}
              onClick={() => convertMutation.mutate()}
            >
              {text('使用 AI 工作台模型识别转换', 'Convert with AI Workbench Model')}
            </Button>
          )}
        </Space>
      }
    >
      <div className="soha-space-map-import-stack">
        <ContextFeedback
          type="info"
          showIcon
          title={text(
            '基于 AI 工作台已配置的模型进行视觉解析',
            'Powered by your configured AI Workbench model',
          )}
          description={text(
            '上传企业办公区平面图或座位表（PNG/JPG/WebP/SVG）后，后端将通过 AI 网关调用 AI 工作台默认模型提取工位坐标与编号，并在 3D 画布中进入可拖拽微调的草稿状态，确认无误后再保存。',
            'Upload an office floor plan or seating chart (PNG/JPG/WebP/SVG). The server invokes the model configured in AI Workbench through the AI Gateway to extract seat coordinates into a reviewable 3D draft before saving.',
          )}
        />

        <Upload.Dragger
          accept="image/png,image/jpeg,image/webp,image/svg+xml"
          multiple={false}
          showUploadList={false}
          beforeUpload={beforeUpload}
        >
          {imageDataUrl ? (
            <div className="soha-space-map-import-preview">
              <img src={imageDataUrl} alt={fileName ?? 'Seat map'} />
              <Text type="secondary">
                {fileName} · {text('点击或拖拽可替换图片', 'Click or drag to replace')}
              </Text>
            </div>
          ) : (
            <div className="soha-space-map-import-drop">
              <AnimatedIcon
                name="cloud-upload"
                style={{ fontSize: 28, color: 'var(--soha-primary)' }}
              />
              <p>
                {text('点击或拖拽上传企业座位图', 'Click or drag an enterprise seating map here')}
              </p>
              <Text type="secondary">
                {text(
                  '支持 PNG / JPG / WebP / SVG，自动适配清晰度',
                  'Supports PNG / JPG / WebP / SVG',
                )}
              </Text>
            </div>
          )}
        </Upload.Dragger>

        {fileError && <ContextFeedback type="error" showIcon title={fileError} />}

        <div className="soha-space-map-import-fields">
          <label>
            <span>{text('楼层名称（可选）', 'Floor name (optional)')}</span>
            <Input
              value={floorName}
              placeholder={text('例如：总部 3F 研发办公区', 'e.g. HQ 3F R&D Office')}
              onChange={(e) => setFloorName(e.target.value)}
            />
          </label>
          <label>
            <span>{text('参考宽度（米）', 'Width hint (m)')}</span>
            <InputNumber
              min={2}
              max={500}
              step={1}
              value={widthHint}
              onChange={(v) => setWidthHint(Number(v ?? 20))}
            />
          </label>
          <label>
            <span>{text('参考深度（米）', 'Depth hint (m)')}</span>
            <InputNumber
              min={2}
              max={500}
              step={1}
              value={depthHint}
              onChange={(v) => setDepthHint(Number(v ?? 14))}
            />
          </label>
        </div>

        <label className="soha-space-map-import-notes">
          <span>{text('补充识别提示（可选）', 'Layout hints (optional)')}</span>
          <Input.TextArea
            rows={2}
            maxLength={500}
            value={notes}
            placeholder={text(
              '例如：A 区 4 排工位每排 6 个，中间为主过道，保留图中标注的员工姓名',
              'e.g. Zone A has 4 rows of 6 desks with a central aisle; preserve visible employee names',
            )}
            onChange={(e) => setNotes(e.target.value)}
          />
        </label>

        {convertMutation.isError && (
          <ContextFeedback
            type={isServiceUnavailable ? 'warning' : 'error'}
            showIcon
            title={
              isServiceUnavailable
                ? text('AI 工作台尚未配置可用视觉模型', 'AI Workbench model is not configured')
                : text('座位图识别失败', 'Seating map conversion failed')
            }
            description={
              isServiceUnavailable ? (
                <Space orientation="vertical" size={4}>
                  <span>
                    {text(
                      '请先在 AI 工作台配置支持图像理解（Vision）的默认模型路由后再重试。',
                      'Configure a vision-capable default model route in AI Workbench first, then retry.',
                    )}
                  </span>
                  <Link to="/ai-gateway/settings" onClick={onClose}>
                    {text('前往 AI 模型设置', 'Open AI model settings')}
                  </Link>
                </Space>
              ) : (
                convertMutation.error.message
              )
            }
          />
        )}

        {previewResult && (
          <ContextFeedback
            type="success"
            showIcon
            title={
              <Space wrap size={6}>
                <span>
                  {text(
                    `识别完成：共提取 ${previewResult.placements.length} 个工位（${previewResult.width} × ${previewResult.depth} m）`,
                    `Extracted ${previewResult.placements.length} seats (${previewResult.width} × ${previewResult.depth} m)`,
                  )}
                </span>
                {previewResult.model && <Tag color="blue">{previewResult.model}</Tag>}
              </Space>
            }
            description={
              previewResult.warnings.length > 0 ? (
                <ul className="soha-space-map-issue-list">
                  {previewResult.warnings.map((w, idx) => (
                    <li key={idx}>{w}</li>
                  ))}
                </ul>
              ) : (
                text(
                  '点击下方按钮后将立即在 3D 画布渲染预览，可拖拽调整位置后点击保存。',
                  'Load into the 3D canvas to inspect and fine-tune seat positions before saving.',
                )
              )
            }
          />
        )}
      </div>
    </SplitInspector>
  )
}
