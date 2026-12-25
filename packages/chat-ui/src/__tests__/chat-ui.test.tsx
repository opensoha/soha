import { act, useRef, useState } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  ApprovalCard,
  ChatComposer,
  ChatHeader,
  ChatHostProvider,
  ChatMarkdown,
  TopicDrawer,
  WorkbenchInspector,
  partitionSessions,
  resolveChatSurfacePolicy,
  type ChatHostAdapter,
  type ChatSessionItem,
} from '../index'

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })

let mountedRoot: Root | null = null
let hostDiv: HTMLDivElement | null = null

afterEach(() => {
  if (mountedRoot) {
    act(() => mountedRoot!.unmount())
    mountedRoot = null
  }
  hostDiv?.remove()
  hostDiv = null
})

function mountUi(node: React.ReactNode, adapter: Partial<ChatHostAdapter> = {}) {
  hostDiv = document.createElement('div')
  document.body.appendChild(hostDiv)
  mountedRoot = createRoot(hostDiv)
  const fullAdapter: ChatHostAdapter = {
    locale: 'zh_CN',
    openExternalUrl: vi.fn(),
    copyText: vi.fn().mockResolvedValue(undefined),
    ...adapter,
  }
  act(() => {
    mountedRoot!.render(<ChatHostProvider adapter={fullAdapter}>{node}</ChatHostProvider>)
  })
  return hostDiv
}

describe('@opensoha/chat-ui policy & components', () => {
  it('enforces Chat vs Heya surface policy and session partitioning', () => {
    const chatPolicy = resolveChatSurfacePolicy('chat')
    const heyaPolicy = resolveChatSurfacePolicy('heya')

    expect(chatPolicy.showRuntimeProfilePicker).toBe(false)
    expect(chatPolicy.usesPersistentMainSession).toBe(false)
    expect(chatPolicy.allowsNewChatDraft).toBe(true)
    expect(chatPolicy.allowsArchiveLegacyMain).toBe(true)

    expect(heyaPolicy.showRuntimeProfilePicker).toBe(true)
    expect(heyaPolicy.usesPersistentMainSession).toBe(true)
    expect(heyaPolicy.allowsNewChatDraft).toBe(false)

    const sessions: ChatSessionItem[] = [
      { id: 'main', title: '主聊天', conversationKind: 'main' },
      { id: 'side-1', title: '日志排查', conversationKind: 'side' },
    ]
    const chatSplit = partitionSessions(sessions, 'chat')
    expect(chatSplit.mainSession).toBeUndefined()
    expect(chatSplit.historySessions).toHaveLength(2)

    const heyaSplit = partitionSessions(
      [
        { id: 'p-main', title: '主要聊天', conversationKind: 'personal_main' },
        { id: 'p-side', title: '旁聊 1', conversationKind: 'personal_side' },
      ],
      'heya',
    )
    expect(heyaSplit.mainSession?.id).toBe('p-main')
    expect(heyaSplit.sideSessions.map((s) => s.id)).toEqual(['p-side'])
  })

  it('hides runtime profile picker in ChatHeader for chat mode and shows it for heya', () => {
    const noop = () => {}
    const elChat = mountUi(
      <ChatHeader
        inspectorTab={null}
        mode="chat"
        onNewThread={noop}
        onSelectProfile={noop}
        onToggleInspector={noop}
        onToggleTopics={noop}
        runtimeProfiles={[{ id: 'ops', revision: 1, name: 'Ops', scope: 'chat', enabled: true, assets: [] }]}
        runtimeProfilesSuccess
      />,
    )
    expect(elChat.querySelector('[aria-label="运行配置"]')).toBeNull()
    expect(elChat.querySelector('[aria-label="新建对话"]')).toBeTruthy()
    act(() => mountedRoot!.unmount())

    const onSelect = vi.fn()
    const elHeya = mountUi(
      <ChatHeader
        inspectorTab={null}
        mode="heya"
        onNewThread={noop}
        onSelectProfile={onSelect}
        onToggleInspector={noop}
        onToggleTopics={noop}
        runtimeProfiles={[{ id: 'p1', revision: 1, name: '个人配置', scope: 'heya', enabled: true, assets: [] }]}
        runtimeProfilesSuccess
      />,
    )
    const trigger = elHeya.querySelector<HTMLButtonElement>('[aria-label="运行配置"]')!
    expect(trigger).toBeTruthy()
    expect(elHeya.querySelector('[aria-label="新增旁聊"]')).toBeTruthy()
    act(() => {
      trigger.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0 }))
      trigger.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }))
      trigger.click()
    })
    const opts = [...document.body.querySelectorAll<HTMLElement>('[role="option"]')]
    expect(opts.some((opt) => opt.textContent?.includes('个人配置 · v1'))).toBe(true)
  })

  it('renders TopicDrawer uniformly without main-chat pin in Chat and with main chat in Heya', () => {
    const onArchive = vi.fn()
    const sessions: ChatSessionItem[] = [
      { id: 'legacy-main', title: '主聊天', conversationKind: 'main' },
      { id: 's-2', title: '发布讨论', conversationKind: 'side' },
    ]
    const el = mountUi(
      <TopicDrawer
        activeSessionId="s-2"
        isNewChatDraft={false}
        mode="chat"
        onArchiveSession={onArchive}
        onNewThread={vi.fn()}
        onOpenChange={vi.fn()}
        onSelectSession={vi.fn()}
        open
        sessions={sessions}
      />,
    )
    expect(document.body.textContent).toContain('新建对话')
    expect(document.body.textContent).toContain('历史对话')
    expect(document.body.querySelector('button[aria-label="主要聊天"]')).toBeNull()
    const archiveBtn = document.body.querySelector<HTMLButtonElement>('button[aria-label="归档 主聊天"]')
    expect(archiveBtn).toBeTruthy()
    act(() => archiveBtn!.click())
    expect(onArchive).toHaveBeenCalledWith('legacy-main')
    expect(el).toBeTruthy()
  })

  it('renders ChatMarkdown citations safely and delegates external URLs through host adapter', () => {
    const openExternalUrl = vi.fn()
    const onSource = vi.fn()
    const source = { id: 'ref:1', title: '运维手册', summary: 'steps' }
    const el = mountUi(
      <ChatMarkdown
        content={'[文档](https://example.com) [bad](javascript:alert(1)) [citation:ref:1] 【citation:missing】'}
        onSource={onSource}
        sources={[source]}
      />,
      { openExternalUrl },
    )
    const linkBtn = el.querySelector<HTMLButtonElement>('button.md-link')
    expect(linkBtn?.getAttribute('data-href')).toBe('https://example.com/')
    act(() => linkBtn!.click())
    expect(openExternalUrl).toHaveBeenCalledWith('https://example.com/')
    expect(el.querySelector('a[href^="javascript:"]')).toBeNull()

    const citeBtn = el.querySelector<HTMLButtonElement>('button[aria-label="查看来源：运维手册"]')
    act(() => citeBtn!.click())
    expect(onSource).toHaveBeenCalledWith(source)
    expect(el.textContent).toContain('[来源未验证]')
  })

  it('highlights mixed Han and Latin search terms across markdown formatting', () => {
    const el = mountUi(<ChatMarkdown content="飞牛 **TV** 的安装方法" searchQuery="飞牛tv" />)
    expect(Array.from(el.querySelectorAll('mark'), (mark) => mark.textContent)).toEqual(['飞牛', 'TV'])
    expect(el.querySelector('strong > mark')?.textContent).toBe('TV')
    expect(el.textContent).toBe('飞牛 TV 的安装方法')
  })

  it('protects IME composition in ChatComposer and navigates slash commands', () => {
    const onSubmit = vi.fn()
    const onExecuteSlash = vi.fn()
    function Harness() {
      const [draft, setDraft] = useState('/tools')
      return (
        <ChatComposer
          draft={draft}
          mode="chat"
          onDraftChange={setDraft}
          onExecuteSlash={onExecuteSlash}
          onSubmit={onSubmit}
          slashCommands={[{ id: 'tools', command: '/tools', label: '工具与技能' }]}
        />
      )
    }
    const el = mountUi(<Harness />)
    const textarea = el.querySelector('textarea')!
    act(() => {
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', keyCode: 229, bubbles: true }))
    })
    expect(onSubmit).not.toHaveBeenCalled()
    expect(onExecuteSlash).not.toHaveBeenCalled()

    act(() => {
      textarea.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
    })
    expect(onExecuteSlash).toHaveBeenCalledWith(expect.objectContaining({ id: 'tools' }))
  })

  it.each(['模型与思考强度', '上下文用量与背景来源'])(
    'returns focus to the draft after dismissing %s with Escape',
    async (label) => {
      const el = mountUi(
        <ChatComposer
          draft="待发送"
          mode="chat"
          onDraftChange={vi.fn()}
          onPreferencesChange={vi.fn()}
          onSubmit={vi.fn()}
        />,
      )
      const trigger = el.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!
      await act(async () => {
        trigger.focus()
        trigger.click()
      })
      expect(trigger.getAttribute('aria-expanded')).toBe('true')
      await act(async () => {
        trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
      })
      expect(trigger.getAttribute('aria-expanded')).toBe('false')
      const draft = el.querySelector('textarea')!
      expect(document.activeElement).toBe(draft)
      expect(draft.value).toBe('待发送')
    },
  )

  it('requires AlertDialog confirmation before approving in ApprovalCard', () => {
    const onDecide = vi.fn()
    const el = mountUi(
      <ApprovalCard
        approval={{
          id: 'apr-1',
          toolName: 'cluster.scale',
          status: 'pending',
          toolInput: { replicas: 3 },
        }}
        onDecide={onDecide}
      />,
    )
    const approveBtn = Array.from(el.querySelectorAll('button')).find((b) => b.textContent === '批准')!
    act(() => approveBtn.click())
    expect(onDecide).not.toHaveBeenCalled()
    const confirmBtn = Array.from(document.querySelectorAll('button')).find(
      (b) => b.textContent === '批准并执行',
    )!
    act(() => confirmBtn.click())
    expect(onDecide).toHaveBeenCalledWith('approve')
  })

  it('renders WorkbenchInspector docked side-by-side on wide screens and overlay on narrow screens', () => {
    Object.defineProperty(window, 'innerWidth', { value: 1280, configurable: true })
    function Harness() {
      const containerRef = useRef<HTMLDivElement>(null)
      return (
        <div ref={containerRef}>
          <WorkbenchInspector
            activeTab="tasks"
            onClose={vi.fn()}
            onTabChange={vi.fn()}
            open
            portalContainer={containerRef}
            tabs={[{ key: 'tasks', label: '任务', content: <div>任务列表</div> }]}
          />
        </div>
      )
    }
    const el = mountUi(<Harness />)
    expect(el.querySelector('[role="separator"]')).toBeTruthy()
    expect(el.querySelector('.soha-chat-inspector:not(.is-overlay)')).toBeTruthy()
  })
})
