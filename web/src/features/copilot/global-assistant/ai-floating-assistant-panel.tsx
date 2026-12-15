import '@opensoha/chat-ui/styles.css'
import {
  CloseOutlined,
  ExpandAltOutlined,
  FileSearchOutlined,
  RobotOutlined,
} from '@ant-design/icons'
import {
  ChatComposer,
  ChatHostProvider,
  ChatMarkdown,
  ExecutionTimeline,
  parseSafeHttpUrl,
  useSmartScroll,
  type ChatHostAdapter,
  type ChatSlashCommand,
} from '@opensoha/chat-ui'
import type { WorkbenchSource } from '@opensoha/contracts/gen/ts/sohaapi'
import { Button, Empty, Space, Tag, Typography } from 'antd'
import { useMemo, type ReactNode } from 'react'
import type { WorkbenchStreamToolCall } from '../workbench/stream'
import type { AIGlobalAssistantMessage, AIPageContext } from './ai-context'
import { contextDisplayName } from './ai-context'
import { defaultPromptSuggestions } from './ai-prompts'

const { Text } = Typography

interface AIFloatingAssistantPanelProps {
  context: AIPageContext
  disabled?: boolean
  feedback?: ReactNode
  inputValue: string
  messages: AIGlobalAssistantMessage[]
  onCancel: () => void
  onClose: () => void
  onInputChange: (value: string) => void
  onOpenWorkbench: () => void
  onQuickPrompt: (prompt: string) => void
  onSubmit: (message: string) => void
  open: boolean
  running?: boolean
  sources: WorkbenchSource[]
  thinkingSummary?: string
  toolCalls: WorkbenchStreamToolCall[]
}

const floatingHostAdapter: ChatHostAdapter = {
  locale: 'zh_CN',
  openExternalUrl(url: string) {
    const safeUrl = parseSafeHttpUrl(url)
    if (safeUrl) {
      window.open(safeUrl, '_blank', 'noopener,noreferrer')
    }
  },
}

function outputPreview(item: WorkbenchStreamToolCall) {
  const preview = (item as { outputPreview?: unknown }).outputPreview
  const output = (item as { output?: unknown }).output
  if (output) return JSON.stringify(output, null, 2)
  if (typeof preview === 'string') return preview
  if (preview !== undefined) return JSON.stringify(preview, null, 2)
  if (item.outputLog) return item.outputLog
  return ''
}

function contextTags(context: AIPageContext) {
  return [
    context.sourceWorkbench,
    context.clusterId,
    context.namespace,
    context.service || context.workload || context.pod || context.node,
    context.alertId,
  ].filter(Boolean)
}

export function AIFloatingAssistantPanel({
  context,
  disabled = false,
  feedback,
  inputValue,
  messages,
  onCancel,
  onClose,
  onInputChange,
  onOpenWorkbench,
  onQuickPrompt,
  onSubmit,
  open,
  running = false,
  sources,
  thinkingSummary,
  toolCalls,
}: AIFloatingAssistantPanelProps) {
  const promptSuggestions = useMemo(() => defaultPromptSuggestions(context), [context])
  const slashCommands = useMemo<ChatSlashCommand[]>(
    () =>
      promptSuggestions.map((prompt, idx) => ({
        id: `quick-${idx}`,
        command: `/${idx + 1}`,
        label: prompt,
        prompt,
      })),
    [promptSuggestions],
  )
  const toolExecutions = useMemo(
    () =>
      toolCalls.map((item) => ({
        id: item.id,
        toolName: item.toolName,
        adapterId: item.adapterId,
        summary: item.summary,
        status: item.status,
        output: outputPreview(item),
      })),
    [toolCalls],
  )
  const smartScroll = useSmartScroll({
    sessionId: 'global-assistant',
    messageCount: messages.length,
    liveText: messages.at(-1)?.content ?? '',
    disabled: !open,
  })

  if (!open) return null

  return (
    <ChatHostProvider adapter={floatingHostAdapter}>
      <section
        className="soha-chat-root soha-ai-panel"
        data-testid="soha-ai-panel"
        aria-label="Soha AI 助手"
      >
        <header className="soha-ai-panel__header">
          <div className="soha-ai-panel__title">
            <RobotOutlined />
            <div>
              <Text strong>全局 AI 助手</Text>
              <div className="soha-ai-panel__subtitle">{contextDisplayName(context)}</div>
            </div>
          </div>
          <Space size={4}>
            <Button
              aria-label="打开完整 AI Workbench"
              icon={<ExpandAltOutlined />}
              size="small"
              type="text"
              onClick={onOpenWorkbench}
            />
            <Button
              aria-label="关闭 AI 助手"
              icon={<CloseOutlined />}
              size="small"
              type="text"
              onClick={onClose}
            />
          </Space>
        </header>

        <div className="soha-ai-panel__context">
          <div className="soha-ai-panel__tags">
            {contextTags(context).map((item) => (
              <Tag key={String(item)}>{String(item)}</Tag>
            ))}
          </div>
          {context.promptHint ? <Text type="secondary">{context.promptHint}</Text> : null}
        </div>

        <div className="soha-ai-panel__body">
          {messages.length === 0 ? (
            <div className="soha-ai-panel__empty">
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="选择一个问题开始排查" />
              <div className="soha-ai-panel__quick-prompts">
                {promptSuggestions.map((prompt) => (
                  <Button
                    key={prompt}
                    block
                    disabled={disabled}
                    icon={<FileSearchOutlined />}
                    size="small"
                    onClick={() => onQuickPrompt(prompt)}
                  >
                    {prompt}
                  </Button>
                ))}
              </div>
            </div>
          ) : (
            <div className="soha-chat-stream-wrap soha-ai-panel__stream">
              <div
                aria-live="polite"
                className="soha-chat-messages"
                onScroll={smartScroll.handleScroll}
                ref={smartScroll.scrollContainerRef}
              >
                {messages.map((item) => {
                  const normalizedRole = item.role === 'assistant' ? 'assistant' : item.role
                  const loading = item.status === 'loading' && !item.content
                  return (
                    <article
                      className={`soha-chat-message is-${normalizedRole}`}
                      data-message-id={item.id}
                      key={item.id}
                    >
                      {normalizedRole === 'assistant' ? (
                        <div className="soha-chat-message-author">
                          <span className="soha-chat-message-author-label">
                            <RobotOutlined aria-hidden="true" />
                            <span>AI 助手</span>
                          </span>
                        </div>
                      ) : null}
                      <div className="soha-chat-message-content">
                        {normalizedRole === 'user' ? (
                          <div className="soha-chat-user-text">{item.content}</div>
                        ) : loading ? (
                          <div className="soha-chat-streaming-row">正在分析...</div>
                        ) : (
                          <ChatMarkdown content={item.content || ''} headingBaseLevel={2} />
                        )}
                      </div>
                    </article>
                  )
                })}
                <div ref={smartScroll.bottomSentinelRef} />
              </div>
            </div>
          )}
        </div>

        {toolExecutions.length > 0 || thinkingSummary ? (
          <div className="soha-ai-panel__chain">
            <ExecutionTimeline
              defaultExpanded
              showStepOutputs
              thinkingSummary={thinkingSummary}
              toolExecutions={toolExecutions}
            />
          </div>
        ) : null}

        {sources.length > 0 ? (
          <div className="soha-ai-panel__sources">
            <div className="soha-chat-sources">
              <div className="soha-chat-sources-title">证据来源</div>
              <div className="soha-chat-sources-list">
                {sources.map((item) => {
                  const safeUrl = item.url ? parseSafeHttpUrl(item.url) : undefined
                  return (
                    <button
                      className="soha-chat-source-item"
                      disabled={!safeUrl}
                      key={item.id}
                      onClick={() => {
                        if (safeUrl) {
                          window.open(safeUrl, '_blank', 'noopener,noreferrer')
                        }
                      }}
                      title={item.summary || item.kind}
                      type="button"
                    >
                      <span>{item.title}</span>
                      {item.summary || item.kind ? (
                        <small>{item.summary || item.kind}</small>
                      ) : null}
                    </button>
                  )
                })}
              </div>
            </div>
          </div>
        ) : null}

        {feedback}
        <div className="soha-ai-panel__sender">
          <ChatComposer
            disabled={disabled}
            draft={inputValue}
            mode="chat"
            onDraftChange={onInputChange}
            onExecuteSlash={(cmd) => {
              if (cmd.prompt) onInputChange(cmd.prompt)
            }}
            onStop={onCancel}
            onSubmit={onSubmit}
            pending={running}
            placeholder={disabled ? '当前暂不能发送，请查看状态提示' : '输入问题或使用 / 选择建议'}
            showModelPicker={false}
            showStop={running}
            slashCommands={slashCommands}
            slashMatcher={(draftText) => (draftText.trim() === '/' ? '' : null)}
            stopAriaLabel="停止回复"
          />
        </div>
      </section>
    </ChatHostProvider>
  )
}
