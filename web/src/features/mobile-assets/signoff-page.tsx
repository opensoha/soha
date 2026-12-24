import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { App, Button, Card, Checkbox, Descriptions, Flex, Input, Result, Tag, Typography } from 'antd'
import { useParams, useSearchParams } from 'react-router-dom'
import { assetApi, assetQueries, useAssetMutations } from '@/features/asset'

const { Title, Text } = Typography

export function MobileAssetSignoffPage() {
  const { message } = App.useApp()
  const { requestId = '' } = useParams()
  const [searchParams] = useSearchParams()
  const urlToken = searchParams.get('token') ?? searchParams.get('t') ?? ''
  const [token, setToken] = useState(urlToken)
  const [checked, setChecked] = useState<string[]>([])
  const [note, setNote] = useState('')
  const [hasInk, setHasInk] = useState(false)
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const drawingRef = useRef(false)

  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.fillStyle = '#ffffff'
    ctx.fillRect(0, 0, canvas.width, canvas.height)
  }, [])

  const reqQuery = useQuery(assetQueries.request(requestId))
  const mutations = useAssetMutations()
  const req = reqQuery.data

  const getCoords = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const canvas = canvasRef.current
    if (!canvas) return { x: 0, y: 0 }
    const rect = canvas.getBoundingClientRect()
    const scaleX = rect.width > 0 ? canvas.width / rect.width : 1
    const scaleY = rect.height > 0 ? canvas.height / rect.height : 1
    return { x: (e.clientX - rect.left) * scaleX, y: (e.clientY - rect.top) * scaleY }
  }

  const handlePointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const canvas = canvasRef.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    drawingRef.current = true
    const { x, y } = getCoords(e)
    ctx.strokeStyle = '#111827'
    ctx.lineWidth = 2.5
    ctx.lineCap = 'round'
    ctx.beginPath()
    ctx.moveTo(x, y)
  }

  const handlePointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!drawingRef.current || !canvasRef.current) return
    const ctx = canvasRef.current.getContext('2d')
    if (!ctx) return
    const { x, y } = getCoords(e)
    ctx.lineTo(x, y)
    ctx.stroke()
    setHasInk(true)
  }

  const handlePointerUp = () => {
    drawingRef.current = false
  }

  const clearCanvas = () => {
    const canvas = canvasRef.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.fillStyle = '#ffffff'
    ctx.fillRect(0, 0, canvas.width, canvas.height)
    setHasInk(false)
  }

  const handleSubmit = async () => {
    if (!token.trim()) {
      void message.warning('缺少签收凭证 Token')
      return
    }
    if (!hasInk) {
      void message.warning('请先完成手写签名')
      return
    }
    try {
      const sigDataUrl = canvasRef.current?.toDataURL('image/png') ?? ''
      const base64 = sigDataUrl.replace(/^data:image\/png;base64,/, '')
      await mutations.signoffRequest.mutateAsync({
        id: requestId,
        body: {
          token: token.trim(),
          signaturePngBase64: base64,
          accessoriesChecked: checked,
          conditionNote: note.trim(),
        },
      })
      void message.success('签收已完成，正在归档电子回执 PDF')
    } catch (err) {
      void message.error(err instanceof Error ? err.message : '签收失败，请重试')
    }
  }

  if (req?.status === 'completed') {
    return (
      <Result
        status="success"
        title="已完成手写签收"
        subTitle={`工单 ${req.requestNo} 交接回执已生成并固化 SHA-256 摘要。`}
        extra={
          <Button
            type="primary"
            onClick={() => {
              void assetApi.downloadReceiptPdf(req.id).catch((err: unknown) => {
                void message.error(err instanceof Error ? err.message : '下载 PDF 失败')
              })
            }}
          >
            下载电子签收单 PDF
          </Button>
        }
      />
    )
  }

  const accessories = req?.accessoriesSpec ?? []

  return (
    <Flex vertical gap={12} style={{ maxWidth: 520, margin: '0 auto', padding: 16 }} data-testid="mobile-signoff-page">
      <Title level={4} style={{ margin: 0 }}>资产交接电子签收</Title>
      <Text type="secondary">请核对设备与配件后在下方白底签名区手写签名。此签收链接绑定本人账号，转发他人无效。</Text>

      <Card size="small">
        <Descriptions size="small" column={1}>
          <Descriptions.Item label="工单号"><Text code>{req?.requestNo ?? requestId}</Text></Descriptions.Item>
          <Descriptions.Item label="流转类型"><Tag color="blue">{req?.requestKind ?? '—'}</Tag></Descriptions.Item>
          <Descriptions.Item label="目标员工">{req?.targetUserId ?? '—'}</Descriptions.Item>
          <Descriptions.Item label="状态">{req?.status ?? '加载中'}</Descriptions.Item>
        </Descriptions>
      </Card>

      {accessories.length > 0 && (
        <Card size="small" title="配件核对">
          <Checkbox.Group
            value={checked}
            onChange={(vals) => setChecked(vals as string[])}
            options={accessories.map((a) => ({ value: a, label: a }))}
          />
        </Card>
      )}

      {!urlToken && (
        <Input
          placeholder="输入签收凭证 Token"
          value={token}
          onChange={(e) => setToken(e.target.value)}
        />
      )}

      <Input.TextArea
        rows={2}
        placeholder="外观或配件备注（可选）"
        value={note}
        onChange={(e) => setNote(e.target.value)}
      />

      <Card size="small" title="手写签名区" extra={<Button size="small" onClick={clearCanvas}>重签</Button>}>
        <canvas
          ref={canvasRef}
          width={460}
          height={180}
          data-testid="signature-canvas"
          onPointerDown={handlePointerDown}
          onPointerMove={handlePointerMove}
          onPointerUp={handlePointerUp}
          onPointerLeave={handlePointerUp}
          style={{
            width: '100%',
            height: 180,
            backgroundColor: '#ffffff',
            border: '1px dashed #9ca3af',
            borderRadius: 6,
            touchAction: 'none',
            cursor: 'crosshair',
          }}
        />
      </Card>

      <Flex vertical style={{ width: '100%' }}>
        <Button
          type="primary"
          size="large"
          block
          loading={mutations.signoffRequest.isPending}
          disabled={!token.trim() || !hasInk || mutations.signoffRequest.isPending}
          onClick={() => void handleSubmit()}
        >
          确认本人签收
        </Button>
      </Flex>
    </Flex>
  )
}
