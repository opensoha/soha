import { useState } from 'react'
import { FloatButton } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import type { AIGlobalAssistantAction } from './ai-context'
import { DraggableFloatShell } from './draggable-float-shell'

interface AIFloatButtonProps {
  disabled?: boolean
  hasSelection?: boolean
  onAction: (action: AIGlobalAssistantAction) => void
  onOpenAssistant: () => void
  onOpenWorkbench: () => void
  running?: boolean
}

export function AIFloatButton({
  disabled = false,
  hasSelection = false,
  onAction,
  onOpenAssistant,
  onOpenWorkbench,
  running = false,
}: AIFloatButtonProps) {
  const [open, setOpen] = useState(false)
  const tooltip = disabled ? '没有 AI 助手权限' : 'AI 助手'

  return (
    <DraggableFloatShell pane6Slot="global-assistant" storageKey="soha.ai.global.float.position">
      <FloatButton.Group
        badge={running ? { dot: true, color: 'processing' } : undefined}
        className="soha-ai-float-button"
        closeIcon={<AnimatedIcon name="bot" />}
        disabled={disabled}
        icon={<AnimatedIcon name="bot" />}
        open={open}
        placement="top"
        shape="circle"
        tooltip={tooltip}
        trigger="click"
        type="primary"
        onOpenChange={setOpen}
      >
        <FloatButton
          icon={<AnimatedIcon name="chat" />}
          tooltip="打开助手"
          onClick={() => {
            onOpenAssistant()
            setOpen(false)
          }}
        />
        <FloatButton
          icon={<AnimatedIcon name="search" />}
          tooltip="分析当前页面"
          onClick={() => {
            onAction('analyze-page')
            setOpen(false)
          }}
        />
        <FloatButton
          disabled={!hasSelection}
          icon={<AnimatedIcon name="highlighter" />}
          tooltip={hasSelection ? '分析选中内容' : '先选中页面文本'}
          onClick={() => {
            onAction('troubleshoot-selection')
            setOpen(false)
          }}
        />
        <FloatButton
          icon={<AnimatedIcon name="maximize-2" />}
          tooltip="打开完整 AI Workbench"
          onClick={() => {
            onOpenWorkbench()
            setOpen(false)
          }}
        />
      </FloatButton.Group>
    </DraggableFloatShell>
  )
}
