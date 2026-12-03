/** @vitest-environment jsdom */
import { ApiError } from '@/services/api-error'
import { useAuthStore } from '@/stores/auth-store'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { act, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { beforeEach, expect, it, vi } from 'vitest'
import type {
  AssistantMeshDiscoveredAssistant,
  AssistantMeshInquiry,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { AssistantReception } from './assistant-reception'

const requests = vi.hoisted(() => ({
  getEnvelope: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
}))
vi.mock('@/services/api-client', async () => ({
  ApiError: (await import('@/services/api-error')).ApiError,
  api: requests,
}))

const profile = { open: false, away: false, intro: '可以问平台问题', retentionDays: 30 }
const assistant: AssistantMeshDiscoveredAssistant = {
  ownerId: 'colleague',
  name: '同事甲',
  intro: '平台值班',
  away: true,
  topics: ['发布排障', '容量'],
}

function inquiry(overrides: Partial<AssistantMeshInquiry> = {}): AssistantMeshInquiry {
  return {
    id: 'inquiry-1',
    callerId: 'owner',
    ownerId: 'colleague',
    callerName: '我',
    ownerName: '同事甲',
    question: '发布失败怎么查？',
    status: 'pending',
    createdAt: '2026-11-21T08:00:00Z',
    dueAt: '2026-11-22T08:00:00Z',
    ...overrides,
  }
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal(
    'matchMedia',
    vi.fn(() => ({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    })),
  )
})

async function mount(
  props: Partial<Parameters<typeof AssistantReception>[0]> = {},
  control?: (openInquiry: (id: string) => Promise<void>) => void,
) {
  const container = document.body.appendChild(document.createElement('div'))
  const root = createRoot(container)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: 30_000 } },
  })
  function RoutedReception() {
    const [id, setId] = useState(props.inquiryId)
    useEffect(() => {
      control?.((nextId) => act(async () => setId(nextId)))
    }, [])
    return (
      <AssistantReception
        owner="owner"
        {...props}
        inquiryId={id}
        onInquiryDismiss={() => {
          setId(undefined)
          props.onInquiryDismiss?.()
        }}
      />
    )
  }
  await act(async () =>
    root.render(
      <App>
        <QueryClientProvider client={client}>
          <RoutedReception />
        </QueryClientProvider>
      </App>,
    ),
  )
  return async () => {
    await act(async () => root.unmount())
    client.clear()
    container.remove()
    vi.resetAllMocks()
  }
}

function click(text: string) {
  return act(async () => {
    const target = Array.from(
      document.querySelectorAll<HTMLElement>('button,[role="tab"],label'),
    ).find((node) =>
      `${node.textContent ?? ''}${node.getAttribute('aria-label') ?? ''}`
        .replace(/\s/g, '')
        .includes(text.replace(/\s/g, '')),
    )
    expect(target, `click ${text}`).toBeDefined()
    target?.click()
  })
}

function typeInto(selector: string, value: string) {
  return act(async () => {
    const input = document.querySelector<HTMLInputElement | HTMLTextAreaElement>(selector)
    expect(input, selector).toBeTruthy()
    const prototype =
      input instanceof HTMLTextAreaElement
        ? HTMLTextAreaElement.prototype
        : HTMLInputElement.prototype
    Object.getOwnPropertyDescriptor(prototype, 'value')?.set?.call(input, value)
    input!.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

it('previews plainly, then sends once confirmed with a stable retry request id', async () => {
  let sendCalls = 0
  requests.getEnvelope.mockImplementation(async (path: string) => {
    if (path.endsWith('/profile')) return { data: profile }
    if (path.includes('direction=sent')) return { items: sendCalls >= 2 ? [inquiry()] : [] }
    throw new Error(`unexpected GET ${path}`)
  })
  requests.post.mockImplementation(async (path: string, body: { question?: string }) => {
    if (path.endsWith('/assistants/search')) return { data: [assistant] }
    if (path.endsWith('/inquiries/preview')) {
      return { data: { question: body.question, blocked: false } }
    }
    if (path === '/copilot/assistant-mesh/inquiries') {
      sendCalls += 1
      if (sendCalls === 1) throw new ApiError(502, 'response lost', { method: 'POST', path })
      return {
        data: inquiry({ question: body.question, status: 'pending' }),
      }
    }
    throw new Error(`unexpected POST ${path}`)
  })

  const unmount = await mount()
  try {
    await vi.waitFor(() => expect(document.querySelector('[aria-label="助手问询"]')).toBeTruthy())
    await click('助手问询')
    await vi.waitFor(() => expect(document.body.textContent).toContain('同事甲'))
    await click('同事甲')

    const editor = 'textarea[aria-label="问题内容"]'
    await vi.waitFor(() => expect(document.querySelector(editor)).toBeTruthy())
    await typeInto(editor, '发布失败怎么查？')
    await click('预览发送内容')
    await vi.waitFor(() =>
      expect(requests.post).toHaveBeenCalledWith('/copilot/assistant-mesh/inquiries/preview', {
        question: '发布失败怎么查？',
      }),
    )
    expect(sendCalls).toBe(0)

    await click('确认发送')
    await vi.waitFor(() => expect(sendCalls).toBe(1))
    await vi.waitFor(() => expect(document.body.textContent).toContain('重试原问询'))
    expect(document.body.textContent).not.toContain('关闭提示')
    await act(async () => {
      document.querySelector<HTMLButtonElement>('.ant-drawer-close')?.click()
    })
    await click('助手问询')
    await click('重试原问询')
    await vi.waitFor(() => expect(sendCalls).toBe(2))

    const sends = requests.post.mock.calls.filter(
      ([path]) => path === '/copilot/assistant-mesh/inquiries',
    )
    const first = sends[0][1] as { requestId: string; ownerId: string; question: string }
    const second = sends[1][1] as { requestId: string; ownerId: string; question: string }
    expect(first).toMatchObject({
      ownerId: 'colleague',
      question: '发布失败怎么查？',
    })
    expect(first.requestId).toBeTruthy()
    expect(second.requestId).toBe(first.requestId)
    await vi.waitFor(() => expect(document.body.textContent).toContain('已转交本人'))
  } finally {
    await unmount()
  }
})

it('shows only the current owner inbox and replies privately to pending inquiries', async () => {
  let replied = false
  requests.getEnvelope.mockImplementation(async (path: string) => {
    if (path.endsWith('/profile')) return { data: profile }
    if (path.includes('direction=inbox')) {
      return {
        items: [
          inquiry({
            ownerId: 'owner',
            callerId: 'asker',
            callerName: '提问同事',
            status: replied ? 'replied' : 'pending',
            answer: replied ? '先看发布记录。' : undefined,
          }),
          inquiry({
            id: 'other',
            ownerId: 'someone-else',
            question: '别人的问题',
            callerName: '他人',
          }),
          inquiry({
            id: 'answered',
            question: '已答复的问题',
            status: 'answered',
            answer: '历史答复',
          }),
        ],
      }
    }
    if (path.includes('direction=sent')) return { items: [] }
    throw new Error(`unexpected GET ${path}`)
  })
  requests.post.mockImplementation(async (path: string) => {
    if (path.endsWith('/assistants/search')) return { data: [] }
    if (path === '/copilot/assistant-mesh/inquiries/inquiry-1/reply') {
      replied = true
      return {
        data: inquiry({
          status: 'replied',
          answer: '先看发布记录。',
          closedAt: '2026-11-21T09:00:00Z',
        }),
      }
    }
    throw new Error(`unexpected POST ${path}`)
  })

  const unmount = await mount()
  try {
    await vi.waitFor(() => expect(document.querySelector('[aria-label="助手问询"]')).toBeTruthy())
    await click('助手问询')
    await click('收件箱')
    await vi.waitFor(() => expect(document.body.textContent).toContain('发布失败怎么查？'))

    expect(document.body.textContent).not.toContain('别人的问题')
    expect(document.body.textContent).not.toContain('发布共享')
    const replyButtons = Array.from(document.querySelectorAll('button')).filter(
      (button) => button.textContent?.trim() === '回复该同事',
    )
    expect(replyButtons).toHaveLength(1)

    await click('回复该同事')
    const reply = 'textarea[aria-label="仅回复该同事的内容"]'
    await vi.waitFor(() => expect(document.querySelector(reply)).toBeTruthy())
    await typeInto(reply, '先看发布记录。')
    await click('仅回复该同事')
    await vi.waitFor(() =>
      expect(requests.post).toHaveBeenCalledWith(
        '/copilot/assistant-mesh/inquiries/inquiry-1/reply',
        { answer: '先看发布记录。' },
      ),
    )
    await vi.waitFor(() => expect(document.body.textContent).toContain('同事已回复'))
  } finally {
    await unmount()
  }
})

it('reads the same Core delegation inbox and hides unpublished preview in Web', async () => {
  const path = '/copilot/assistant-mesh/delegations'
  let declined = false
  requests.getEnvelope.mockImplementation(async (url: string) => {
    if (url.endsWith('/profile')) return { data: profile }
    if (url === path + '?direction=inbox')
      return {
        items: [
          {
            id: 'delegate-1',
            callerId: 'colleague',
            callerName: '同事甲',
            ownerId: 'owner',
            ownerName: '我',
            capability: 'desktop.os-version.v1',
            field: 'buildVersion',
            status: declined ? 'declined' : 'awaiting_confirmation',
            result: 'PRIVATE_PREVIEW_MARKER',
            createdAt: '2026-11-21T08:00:00Z',
            expiresAt: '2026-11-21T12:00:00Z',
          },
        ],
      }
    throw new Error(`unexpected GET ${url}`)
  })
  requests.post.mockImplementation(async (url: string) => {
    if (url === path + '/delegate-1/decline') {
      declined = true
      return { data: {} }
    }
    throw new Error(`unexpected POST ${url}`)
  })
  const unmount = await mount()
  try {
    await vi.waitFor(() => expect(document.querySelector('[aria-label="助手问询"]')).toBeTruthy())
    await click('助手问询')
    await click('本机委托')
    await vi.waitFor(() => expect(document.body.textContent).toContain('等待回传确认'))
    expect(document.body.textContent).not.toContain('PRIVATE_PREVIEW_MARKER')
    await click('拒绝委托')
    await vi.waitFor(() => expect(document.body.textContent).toContain('已拒绝'))
    expect(requests.post).toHaveBeenCalledWith(path + '/delegate-1/decline', {})
  } finally {
    await unmount()
  }
})

it.each([
  { outcome: 'pending after conflict', firstResult: 'conflict' },
  { outcome: 'pending after a lost response', firstResult: 'lost' },
  { outcome: 'shared after a lost response', firstResult: 'shared' },
  { outcome: 'privately closed after a lost response', firstResult: 'private' },
  { outcome: 'pending after a failed refresh', firstResult: 'failed_read' },
  { outcome: 'inline DLP rejection before editing', firstResult: 'dlp' },
])('shares a private answer and separate team card: $outcome', async ({ firstResult }) => {
  let exactReads = 0
  let shareCalls = 0
  let storedAnswer: string | undefined
  let shared = false
  useAuthStore.getState().setUser({
    userId: 'owner',
    userName: '同事',
    email: '',
    roles: [],
    teams: ['release-team'],
    projects: ['other-project'],
    tags: [],
  })
  const incoming = () =>
    inquiry({
      ownerId: 'owner',
      callerId: 'asker',
      callerName: '提问同事',
      status: storedAnswer ? 'replied' : 'pending',
      answer: storedAnswer,
      sharedExperienceCard: shared ? true : undefined,
    })
  requests.getEnvelope.mockImplementation(async (path: string) => {
    if (path.endsWith('/profile')) return { data: profile }
    if (path.includes('direction=inbox')) return { items: [incoming()] }
    if (path.endsWith('/inquiries/inquiry-1')) {
      exactReads += 1
      if (firstResult === 'failed_read' && exactReads === 1) {
        throw new ApiError(0, 'read failed', { method: 'GET', path })
      }
      return { data: incoming() }
    }
    if (path.includes('/assets?view=mine&kind=skill')) {
      return { items: [], publishingDefaults: { visibility: 'private', lifetimeDays: 30 } }
    }
    if (path.includes('/assets?view=shared&kind=skill')) return { items: [] }
    throw new Error(`unexpected GET ${path}`)
  })
  requests.post.mockImplementation(async (path: string, body: Record<string, unknown>) => {
    if (path.endsWith('/assistants/search')) return { data: [] }
    if (path.endsWith('/inquiry-1/reply-and-publish')) {
      shareCalls += 1
      if (shareCalls === 1) {
        if (firstResult === 'conflict') {
          throw new ApiError(409, 'source changed', { method: 'POST', path })
        }
        if (firstResult === 'dlp') {
          throw new ApiError(400, '请移除敏感内容后再发送', {
            method: 'POST',
            path,
            code: 'assistant_mesh_sensitive_content',
          })
        }
        if (firstResult === 'private' || firstResult === 'shared') {
          storedAnswer = '服务器记录的已有答复'
          shared = firstResult === 'shared'
        }
        throw new ApiError(0, 'response lost', { method: 'POST', path })
      }
      storedAnswer = body.answer as string
      shared = true
      return { data: incoming() }
    }
    throw new Error(`unexpected POST ${path}`)
  })

  const unmount = await mount()
  try {
    await vi.waitFor(() => expect(document.querySelector('[aria-label="助手问询"]')).toBeTruthy())
    await click('助手问询')
    await click('收件箱')
    await vi.waitFor(() => expect(document.body.textContent).toContain('发布失败怎么查？'))
    await click('结案并沉淀')

    await typeInto('textarea[aria-label="私密答复内容"]', 'PRIVATE_ANSWER_MARKER 只给同事')
    await typeInto('input[aria-label="团队经验卡标题"]', '发布流水线排障')
    await typeInto('textarea[aria-label="团队经验卡问题"]', '构建产物校验失败')
    await typeInto('textarea[aria-label="团队经验卡证据"]', '日志显示 digest 不一致')
    await typeInto('textarea[aria-label="团队经验卡适用范围"]', 'Pack05 发布环境')
    const teamSelect = document.querySelector<HTMLElement>('[aria-label="经验卡可见团队"]')
    expect(teamSelect).toBeTruthy()
    await act(async () => {
      teamSelect?.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
      teamSelect?.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }))
    })
    await vi.waitFor(() => expect(document.querySelector('.ant-select-item-option')).toBeTruthy())
    expect(document.body.textContent).not.toContain('全组织')
    expect(document.body.textContent).not.toContain('other-project')
    await act(async () => {
      document.querySelector<HTMLElement>('.ant-select-item-option[title="release-team"]')?.click()
    })
    await click('预览结案与共享')

    await vi.waitFor(() => expect(document.body.textContent).toContain('确认结案与共享内容'))
    expect(document.body.textContent).toContain('仅提问同事可见')
    expect(document.body.textContent).toContain('团队经验卡')
    expect(document.body.textContent).toContain('PRIVATE_ANSWER_MARKER 只给同事')
    expect(document.body.textContent).toContain('发布流水线排障')

    await click('确认并发送')
    await vi.waitFor(() => expect(shareCalls).toBe(1))
    if (firstResult !== 'dlp') await vi.waitFor(() => expect(exactReads).toBe(1))

    const calls = requests.post.mock.calls.filter(([path]) =>
      String(path).endsWith('/inquiry-1/reply-and-publish'),
    )
    const payload = calls[0][1] as Record<string, unknown>
    expect(payload).toMatchObject({
      answer: 'PRIVATE_ANSWER_MARKER 只给同事',
      title: '发布流水线排障',
      kind: 'experience_card',
      mode: 'team_experience_card',
      audience: { visibility: 'teams', teams: ['release-team'] },
      lifetimeDays: 30,
    })
    expect(payload.summary).toBe(
      '问题：构建产物校验失败\n\n证据：日志显示 digest 不一致\n\n适用范围：Pack05 发布环境',
    )
    expect(JSON.stringify(payload)).not.toContain('发布失败怎么查？')
    expect(JSON.stringify(payload)).not.toContain('PRIVATE_QUESTION')
    const submitButton = () =>
      Array.from(document.querySelectorAll('button')).find(
        (button) => button.textContent?.trim() === '确认并发送',
      )
    if (firstResult === 'private' || firstResult === 'shared') {
      const receipt =
        firstResult === 'shared' ? '团队经验卡已发布' : '该问询已私下结案，未发布团队经验卡'
      await vi.waitFor(() => expect(document.body.textContent).toContain(receipt))
      expect(document.body.textContent).toContain('服务器记录的已有答复')
      expect(submitButton()).toBeUndefined()
      expect(shareCalls).toBe(1)
    } else {
      if (firstResult === 'dlp') {
        await vi.waitFor(() => expect(document.body.textContent).toContain('检测到敏感内容'))
        expect(submitButton()?.disabled).toBe(true)
        await click('返回修改')
        expect(document.body.textContent).toContain('请移除敏感内容后再发送')
        const review = () =>
          Array.from(document.querySelectorAll('button')).find(
            (button) => button.textContent?.trim() === '预览结案与共享',
          )
        expect(review()?.disabled).toBe(true)
        await typeInto('textarea[aria-label="团队经验卡证据"]', '已脱敏后的日志摘要')
        expect(review()?.disabled).toBe(false)
        await click('预览结案与共享')
        expect(document.body.textContent).not.toContain('检测到敏感内容')
      } else {
        expect(document.body.textContent).toContain('PRIVATE_ANSWER_MARKER 只给同事')
        expect(document.body.textContent).toContain('发布流水线排障')
      }
      if (firstResult === 'failed_read') {
        await vi.waitFor(() => {
          expect(submitButton()?.classList.contains('ant-btn-loading')).toBe(false)
          expect(submitButton()?.disabled).toBe(true)
        })
        expect(shareCalls).toBe(1)
        await click('核对结案回执')
      }
      await vi.waitFor(() => expect(submitButton()?.disabled).toBe(false))
      await click('确认并发送')
      await vi.waitFor(() => expect(shareCalls).toBe(2))
      expect(requests.post).toHaveBeenLastCalledWith(
        '/copilot/assistant-mesh/inquiries/inquiry-1/reply-and-publish',
        firstResult === 'dlp'
          ? {
              ...payload,
              summary:
                '问题：构建产物校验失败\n\n证据：已脱敏后的日志摘要\n\n适用范围：Pack05 发布环境',
            }
          : payload,
      )
      await vi.waitFor(() => expect(document.body.textContent).toContain('团队经验卡已发布'))
    }
  } finally {
    await unmount()
    useAuthStore.setState({ user: null })
  }
})

it('opens the matched pending inquiry from the portal target and dismisses the query on close', async () => {
  const dismiss = vi.fn()
  requests.getEnvelope.mockImplementation(async (path: string) => {
    if (path.endsWith('/profile')) return { data: profile }
    if (path.includes('direction=sent')) return { items: [] }
    if (path.endsWith('/inquiries/inquiry-target')) {
      return { data: inquiry({ id: 'inquiry-target', ownerId: 'owner', callerId: 'asker' }) }
    }
    if (path.includes('direction=inbox')) {
      return {
        items: [
          inquiry({
            id: 'inquiry-other',
            ownerId: 'owner',
            callerId: 'asker',
            question: '另一个问题',
          }),
        ],
      }
    }
    throw new Error(`unexpected GET ${path}`)
  })
  requests.post.mockImplementation(async (path: string) => {
    if (path.endsWith('/assistants/search')) return { data: [] }
    throw new Error(`unexpected POST ${path}`)
  })

  const unmount = await mount({ inquiryId: 'inquiry-target', onInquiryDismiss: dismiss })
  try {
    await vi.waitFor(() =>
      expect(document.querySelector('textarea[aria-label="仅回复该同事的内容"]')).toBeTruthy(),
    )
    expect(document.body.textContent).toContain('发布失败怎么查？')
    expect(requests.getEnvelope).toHaveBeenCalledWith(
      '/copilot/assistant-mesh/inquiries/inquiry-target',
    )
    expect(requests.post).not.toHaveBeenCalled()
    await act(async () => {
      document.querySelector<HTMLElement>('.ant-drawer-close')?.click()
    })
    expect(dismiss).toHaveBeenCalledTimes(1)
  } finally {
    await unmount()
  }
})

it('opens a portal link to the current caller’s outgoing inquiry without reply controls', async () => {
  requests.getEnvelope.mockImplementation(async (path: string) => {
    if (path.endsWith('/profile')) return { data: profile }
    if (path.endsWith('/inquiries/sent-target')) {
      return { data: inquiry({ id: 'sent-target', question: 'OUTGOING_TARGET' }) }
    }
    if (path.includes('direction=sent')) return { items: [] }
    if (path.includes('direction=inbox')) {
      return {
        items: [
          inquiry({
            id: 'sent-target',
            ownerId: 'other-owner',
            callerId: 'other-caller',
            question: 'UNAUTHORIZED_INCOMING_TARGET',
          }),
        ],
      }
    }
    throw new Error(`unexpected GET ${path}`)
  })
  const unmount = await mount({ inquiryId: 'sent-target' })
  try {
    await vi.waitFor(() =>
      expect(document.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe(
        '已发出',
      ),
    )
    expect(document.body.textContent).toContain('OUTGOING_TARGET')
    expect(document.body.textContent).not.toContain('UNAUTHORIZED_INCOMING_TARGET')
    expect(document.querySelector('[aria-label="仅回复该同事的内容"]')).toBeNull()
    expect(document.body.textContent).not.toContain('结案并沉淀')
  } finally {
    await unmount()
  }
})

it('hides a stale portal target even when it exists in history, then restores ordinary history on dismissal', async () => {
  const stale = inquiry({
    id: 'stale-inquiry',
    ownerId: 'owner',
    callerId: 'asker',
    status: 'expired',
    question: 'PRIVATE_STALE_HISTORY',
  })
  requests.getEnvelope.mockImplementation(async (path: string) => {
    if (path.endsWith('/profile')) return { data: profile }
    if (path.includes('direction=inbox')) return { items: [stale] }
    if (path.endsWith('/inquiries/stale-inquiry')) {
      throw new ApiError(404, 'not found', { method: 'GET', path })
    }
    throw new Error(`unexpected GET ${path}`)
  })
  requests.post.mockImplementation(async (path: string) => {
    if (path.endsWith('/assistants/search')) return { data: [] }
    throw new Error(`unexpected POST ${path}`)
  })

  const unmount = await mount({ inquiryId: stale.id })
  try {
    await vi.waitFor(() => expect(document.body.textContent).toContain('该问询当前不可查看'))
    expect(document.body.textContent).toContain('问询可能已过期、已失效，或当前账号无权查看')
    expect(document.body.textContent).not.toContain('PRIVATE_STALE_HISTORY')
    await act(async () => document.querySelector<HTMLElement>('.ant-drawer-close')?.click())
    await click('助手问询')
    await click('收件箱')
    await vi.waitFor(() => expect(document.body.textContent).toContain('PRIVATE_STALE_HISTORY'))
    expect(document.body.textContent).not.toContain('该问询当前不可查看')
  } finally {
    await unmount()
  }
})

it('revalidates the same portal target on reopen without showing cached question text', async () => {
  const target = inquiry({
    id: 'reopened-inquiry',
    ownerId: 'owner',
    callerId: 'asker',
    question: 'CACHED_PRIVATE_QUESTION',
  })
  let finishRead: () => void = () => undefined
  let exactReads = 0
  let openInquiry: (id: string) => Promise<void> = async () => undefined
  requests.getEnvelope.mockImplementation(async (path: string) => {
    if (path.endsWith('/profile')) return { data: profile }
    if (path.includes('direction=inbox')) return { items: [target] }
    if (path.endsWith('/inquiries/reopened-inquiry')) {
      exactReads += 1
      if (exactReads === 1) return { data: target }
      await new Promise<void>((resolve) => {
        finishRead = resolve
      })
      throw new ApiError(404, 'not found', { method: 'GET', path })
    }
    throw new Error(`unexpected GET ${path}`)
  })
  requests.post.mockResolvedValue({ data: [] })

  const unmount = await mount({ inquiryId: target.id }, (open) => {
    openInquiry = open
  })
  try {
    await vi.waitFor(() => expect(document.body.textContent).toContain('CACHED_PRIVATE_QUESTION'))
    await act(async () => document.querySelector<HTMLElement>('.ant-drawer-close')?.click())
    await openInquiry(target.id)
    await vi.waitFor(() => expect(exactReads).toBe(2))
    expect(document.body.textContent).not.toContain('CACHED_PRIVATE_QUESTION')
    await act(async () => finishRead())
    await vi.waitFor(() => expect(document.body.textContent).toContain('该问询当前不可查看'))
    expect(document.body.textContent).not.toContain('CACHED_PRIVATE_QUESTION')
  } finally {
    finishRead()
    await unmount()
  }
})

it('offers the suggested diagnostic Skill only on the eligible sent answer', async () => {
  const openSkill = vi.fn()
  requests.getEnvelope.mockImplementation(async (path: string) => {
    if (path.endsWith('/profile')) return { data: profile }
    if (path.includes('direction=sent')) {
      return {
        items: [
          inquiry({
            id: 'answered-skill',
            status: 'answered',
            answer: '按诊断 Skill 检查发布摘要。',
            suggestedSkill: { assetId: 'skill-1', version: 3, digest: 'digest-3' },
          }),
          inquiry({ id: 'answered-plain', status: 'answered', answer: '普通答复。' }),
        ],
      }
    }
    if (path.includes('direction=inbox')) return { items: [] }
    throw new Error(`unexpected GET ${path}`)
  })
  requests.post.mockImplementation(async (path: string) => {
    if (path.endsWith('/assistants/search')) return { data: [] }
    throw new Error(`unexpected POST ${path}`)
  })

  const unmount = await mount({ onOpenSuggestedSkill: openSkill })
  try {
    await vi.waitFor(() => expect(document.querySelector('[aria-label="助手问询"]')).toBeTruthy())
    await click('助手问询')
    await click('已发出')
    await vi.waitFor(() =>
      expect(document.body.textContent).toContain('按诊断 Skill 检查发布摘要。'),
    )
    const buttons = Array.from(document.querySelectorAll('button')).filter(
      (button) => button.textContent?.trim() === '打开诊断 Skill',
    )
    expect(buttons).toHaveLength(1)
    await click('打开诊断 Skill')
    expect(openSkill).toHaveBeenCalledWith({
      assetId: 'skill-1',
      version: 3,
      digest: 'digest-3',
    })
  } finally {
    await unmount()
  }
})

it('records reuse feedback independently and only for the eligible current-caller answer', async () => {
  const payloads: Record<string, unknown>[] = []
  let feedback: AssistantMeshInquiry['reuseFeedback']
  let revoked = false
  requests.getEnvelope.mockImplementation(async (path: string) => {
    if (path.endsWith('/profile')) return { data: profile }
    if (path.includes('direction=sent')) {
      return {
        items: [
          inquiry({
            id: 'feedback-1',
            status: 'answered',
            answer: revoked ? undefined : 'FEEDBACK_ANSWER_MARKER',
            reuseFeedbackAvailable: revoked ? undefined : true,
            reuseFeedback: revoked ? undefined : feedback,
          }),
          inquiry({ id: 'feedback-hidden', status: 'answered', answer: '不可反馈的答复。' }),
        ],
      }
    }
    if (path.includes('direction=inbox')) return { items: [] }
    throw new Error(`unexpected GET ${path}`)
  })
  requests.put.mockImplementation(async (_path: string, body: Record<string, unknown>) => {
    payloads.push(body)
    feedback = {
      outcome: body.outcome as NonNullable<AssistantMeshInquiry['reuseFeedback']>['outcome'],
      independent: body.independent as boolean | undefined,
      reportedAt: '2026-11-21T10:00:00Z',
    }
    return {
      data: inquiry({
        id: 'feedback-1',
        status: 'answered',
        answer: 'FEEDBACK_ANSWER_MARKER',
        reuseFeedbackAvailable: true,
        reuseFeedback: feedback,
      }),
    }
  })

  const unmount = await mount()
  try {
    await vi.waitFor(() => expect(document.querySelector('[aria-label="助手问询"]')).toBeTruthy())
    await click('助手问询')
    await click('已发出')
    await vi.waitFor(() => expect(document.body.textContent).toContain('经验卡复用反馈'))
    expect(document.body.textContent).toContain('已解决')
    expect(document.body.textContent).toContain('不适用')
    expect(document.body.textContent).toContain('缺少诊断信息')
    expect(document.body.textContent).not.toContain('是否独立解决')

    await click('不适用')
    await click('提交复用反馈')
    await vi.waitFor(() => expect(payloads).toHaveLength(1))
    expect(payloads[0]).toEqual({ outcome: 'not_applicable' })
    expect(JSON.stringify(payloads[0])).not.toContain('FEEDBACK_ANSWER_MARKER')

    await vi.waitFor(() => expect(document.body.textContent).toContain('已记录：不适用'))
    await click('已解决')
    await vi.waitFor(() => expect(document.body.textContent).toContain('是否独立解决'))
    await click('否')
    await click('提交复用反馈')
    await vi.waitFor(() => expect(payloads).toHaveLength(2))
    expect(payloads[1]).toEqual({ outcome: 'resolved', independent: false })
    expect(JSON.stringify(payloads[1])).not.toContain('FEEDBACK_ANSWER_MARKER')

    revoked = true
    await click('刷新')
    await vi.waitFor(() =>
      expect(document.body.textContent).not.toContain('FEEDBACK_ANSWER_MARKER'),
    )
    expect(document.body.textContent).not.toContain('经验卡复用反馈')
  } finally {
    await unmount()
  }
})

it.each(['saved', 'retry', 'failed check', 'changed elsewhere'])(
  'recovers a lost feedback PUT in place: %s',
  async (outcome) => {
    const path = '/copilot/assistant-mesh/inquiries/feedback-recovery'
    const independent = outcome === 'saved'
    const payload = { outcome: 'resolved', independent }
    let feedback: AssistantMeshInquiry['reuseFeedback']
    let reads = 0
    let writes = 0
    const authoritative = () =>
      inquiry({
        id: 'feedback-recovery',
        status: 'answered',
        answer: '已找到一张诊断经验卡。',
        reuseFeedbackAvailable: true,
        reuseFeedback: feedback,
      })

    requests.getEnvelope.mockImplementation(async (url: string) => {
      if (url.endsWith('/profile')) return { data: profile }
      if (url.includes('direction=sent')) return { items: [authoritative()] }
      if (url === path) {
        reads += 1
        if (outcome === 'failed check' && reads === 1) {
          throw new ApiError(0, 'read failed', { method: 'GET', path })
        }
        return { data: authoritative() }
      }
      throw new Error(`unexpected GET ${url}`)
    })
    requests.post.mockResolvedValue({ data: [] })
    requests.put.mockImplementation(async () => {
      writes += 1
      if (outcome === 'saved' || writes > 1) {
        feedback = { outcome: 'resolved', independent, reportedAt: '2026-11-21T10:00:00Z' }
      } else if (outcome === 'changed elsewhere') {
        feedback = { outcome: 'missing_diagnostic', reportedAt: '2026-11-21T10:00:00Z' }
      }
      if (writes === 1) throw new ApiError(0, 'response lost', { method: 'PUT', path })
      return { data: authoritative() }
    })

    const unmount = await mount()
    try {
      await vi.waitFor(() => expect(document.querySelector('[aria-label="助手问询"]')).toBeTruthy())
      await click('助手问询')
      await click('已发出')
      await vi.waitFor(() => expect(document.body.textContent).toContain('经验卡复用反馈'))
      await click('已解决')
      await vi.waitFor(() => expect(document.body.textContent).toContain('是否独立解决'))
      await click(independent ? '是' : '否')
      await click('提交复用反馈')
      await vi.waitFor(() => expect(reads).toBe(1))
      expect(requests.put).toHaveBeenCalledTimes(1)
      expect(requests.put).toHaveBeenLastCalledWith(`${path}/reuse-feedback`, payload)
      if (outcome === 'failed check') {
        await vi.waitFor(() => expect(document.body.textContent).toContain('复用反馈结果待确认'))
        expect(document.body.textContent).not.toContain('重试反馈')
        await click('核对反馈回执')
        await vi.waitFor(() => expect(reads).toBe(2))
      }
      if (outcome === 'retry' || outcome === 'failed check') {
        await vi.waitFor(() =>
          expect(document.body.textContent).toContain('服务端尚未记录此次反馈'),
        )
        await click('重试反馈')
        await vi.waitFor(() => expect(requests.put).toHaveBeenCalledTimes(2))
        expect(requests.put).toHaveBeenLastCalledWith(`${path}/reuse-feedback`, payload)
      }
      await vi.waitFor(() =>
        expect(document.body.textContent).toContain(
          outcome === 'changed elsewhere'
            ? '已记录：缺少诊断信息'
            : `已记录：已解决 · ${independent ? '独立解决' : '非独立解决'}`,
        ),
      )
      expect(document.body.textContent).not.toContain('复用反馈结果待确认')
      expect(document.body.textContent).not.toContain('重试反馈')
      expect(writes).toBe(outcome === 'retry' || outcome === 'failed check' ? 2 : 1)
    } finally {
      await unmount()
    }
  },
)
