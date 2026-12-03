/** @vitest-environment jsdom */
import { ApiError } from '@/services/api-error'
import type {
  AssistantMeshAsset,
  AssistantMeshSkillReference,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { AssistantMesh } from './assistant-mesh'

const requests = vi.hoisted(() => ({ getEnvelope: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/services/api-client', async () => ({
  ApiError: (await import('@/services/api-error')).ApiError,
  api: requests,
}))

async function mount(
  props: { openRequest?: AssistantMeshSkillReference & { nonce: number } } = {},
) {
  const container = document.body.appendChild(document.createElement('div'))
  const root = createRoot(container)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () =>
    root.render(
      <App>
        <QueryClientProvider client={client}>
          <AssistantMesh
            owner="author"
            sessions={[{ id: 's1', title: 'Heya' }]}
            sessionId="s1"
            openRequest={props.openRequest}
          />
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

function click(selector: string, label?: string) {
  return act(async () => {
    const target = Array.from(document.querySelectorAll<HTMLElement>(selector)).find(
      (node) => !label || node.textContent?.trim() === label,
    )
    expect(target).toBeDefined()
    target?.click()
  })
}

it('hides the sharing entry when Core disables the feature', async () => {
  requests.getEnvelope.mockRejectedValue(new ApiError(403, 'disabled', { method: 'GET' }))
  const unmount = await mount()
  try {
    await vi.waitFor(() => expect(requests.getEnvelope).toHaveBeenCalled())
    expect(document.querySelector('[aria-label="能力共享"]')).toBeNull()
  } finally {
    await unmount()
  }
})

it('runs the published digest even when the owner has a newer draft', async () => {
  const input = { kind: 'skill', title: 'Run pinned asset', body: 'Known good' } as const
  const asset: AssistantMeshAsset = {
    id: 'asset-1',
    kind: 'skill',
    ownerUserId: 'author',
    originalAuthorUserId: 'original-author',
    draft: { ...input, body: 'New draft' },
    draftDigest: 'draft-digest',
    published: {
      input,
      digest: 'published-digest',
      version: 1,
      audience: { visibility: 'private' },
    },
  }
  requests.getEnvelope.mockImplementation(async (path: string) =>
    path.endsWith('/asset-1') ? { data: asset } : { items: [asset] },
  )
  requests.post.mockResolvedValue({ data: { asset, runId: 'agent:skill' } })
  const unmount = await mount()
  try {
    await vi.waitFor(() => expect(document.querySelector('[aria-label="能力共享"]')).toBeTruthy())
    await click('[aria-label="能力共享"]')
    await vi.waitFor(() => expect(document.querySelector('.ant-card-head-title')).toBeTruthy())
    await click('.ant-card-hoverable')
    await vi.waitFor(() => expect(document.body.textContent).toContain('原作者 ID original-author'))
    const placeholder = 'textarea[placeholder="试跑提示词"]'
    await vi.waitFor(() => expect(document.querySelector(placeholder)).toBeTruthy())
    await act(async () => {
      const textarea = document.querySelector<HTMLTextAreaElement>(placeholder)!
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')?.set?.call(
        textarea,
        'Check status',
      )
      textarea.dispatchEvent(new Event('input', { bubbles: true }))
    })
    await click('button', '运行已发布版本')
    await vi.waitFor(() =>
      expect(requests.post).toHaveBeenCalledWith(
        '/copilot/assistant-mesh/assets/asset-1/actions/run',
        expect.objectContaining({ expectedDigest: 'published-digest', sessionId: 's1' }),
      ),
    )
    expect(requests.post.mock.lastCall?.[1]).not.toHaveProperty('expectedVersion')
  } finally {
    await unmount()
  }
})

it('opens an exact suggested Skill version without running and keeps the explicit run interaction', async () => {
  const asset: AssistantMeshAsset = {
    id: 'asset-skill',
    kind: 'skill',
    ownerUserId: 'author',
    draft: { kind: 'skill', title: '更新中的私有标题', body: '未发布草稿正文' },
    draftDigest: 'newer-draft-digest',
    published: {
      input: { kind: 'skill', title: '诊断发布失败', body: '检查流水线摘要' },
      digest: 'digest-3',
      version: 3,
      audience: { visibility: 'organization' },
    },
  }
  const pinnedPath =
    '/copilot/assistant-mesh/assets/asset-skill?expectedVersion=3&expectedDigest=digest-3'
  requests.getEnvelope.mockImplementation(async (path: string) =>
    path === pinnedPath ? { data: asset } : { items: [asset] },
  )
  requests.post.mockResolvedValue({ data: { asset, runId: 'agent:skill' } })
  const unmount = await mount({
    openRequest: { assetId: 'asset-skill', version: 3, digest: 'digest-3', nonce: 1 },
  })
  try {
    await vi.waitFor(() => expect(document.body.textContent).toContain('已按诊断链接校验 Skill v3'))
    expect(document.body.textContent).toContain('运行需要在此显式操作，不会自动执行')
    expect(document.body.textContent).toContain('检查流水线摘要')
    expect(document.body.textContent).not.toContain('更新中的私有标题')
    expect(document.body.textContent).not.toContain('未发布草稿正文')
    expect(document.body.textContent).not.toContain('保存草稿')
    expect(document.body.textContent).not.toContain('试跑草稿')
    expect(document.body.textContent).not.toContain('撤回已发布版本')
    expect(requests.getEnvelope).toHaveBeenCalledWith(pinnedPath)
    expect(requests.getEnvelope).not.toHaveBeenCalledWith(
      '/copilot/assistant-mesh/assets/asset-skill',
    )
    expect(requests.post).not.toHaveBeenCalled()

    const prompt = 'textarea[placeholder="试跑提示词"]'
    await vi.waitFor(() => expect(document.querySelector(prompt)).toBeTruthy())
    await act(async () => {
      const textarea = document.querySelector<HTMLTextAreaElement>(prompt)!
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')?.set?.call(
        textarea,
        'Check the publish failure',
      )
      textarea.dispatchEvent(new Event('input', { bubbles: true }))
    })
    await click('button', '运行已发布版本')
    await vi.waitFor(() =>
      expect(requests.post).toHaveBeenCalledWith(
        '/copilot/assistant-mesh/assets/asset-skill/actions/run',
        expect.objectContaining({
          expectedDigest: 'digest-3',
          expectedVersion: 3,
          sessionId: 's1',
        }),
      ),
    )
  } finally {
    await unmount()
  }
})

it('disables running a suggested Skill when its version changes without a digest change', async () => {
  const asset: AssistantMeshAsset = {
    id: 'asset-skill',
    kind: 'skill',
    ownerUserId: 'colleague',
    published: {
      input: { kind: 'skill', title: '诊断发布失败', body: '检查流水线摘要' },
      digest: 'digest-3',
      version: 4,
      audience: { visibility: 'organization' },
    },
  }
  const pinnedPath =
    '/copilot/assistant-mesh/assets/asset-skill?expectedVersion=3&expectedDigest=digest-3'
  requests.getEnvelope.mockImplementation(async (path: string) =>
    path === pinnedPath ? { data: asset } : { items: [asset] },
  )
  const unmount = await mount({
    openRequest: { assetId: 'asset-skill', version: 3, digest: 'digest-3', nonce: 1 },
  })
  try {
    await vi.waitFor(() => expect(document.body.textContent).toContain('诊断 Skill 已更新或不可用'))
    const run = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent?.trim() === '运行已发布版本',
    )
    expect(run).toBeUndefined()
    expect(document.body.textContent).not.toContain('诊断发布失败')
    expect(document.body.textContent).not.toContain('检查流水线摘要')
    expect(requests.post).not.toHaveBeenCalled()
  } finally {
    await unmount()
  }
})

it('preserves an existing experience-card Skill reference when saving the draft', async () => {
  const asset: AssistantMeshAsset = {
    id: 'asset-card',
    kind: 'experience_card',
    ownerUserId: 'author',
    draft: {
      kind: 'experience_card',
      title: '发布排障经验',
      body: '先核对摘要\n\n再重试',
      skillRef: { assetId: 'skill-9', version: 2, digest: 'digest-9' },
    },
    draftDigest: 'draft-card',
    published: {
      input: {
        kind: 'experience_card',
        title: '发布排障经验',
        body: '先核对摘要',
        skillRef: { assetId: 'skill-9', version: 2, digest: 'digest-9' },
      },
      digest: 'published-card',
      version: 1,
      audience: { visibility: 'private' },
    },
  }
  requests.getEnvelope.mockImplementation(async (path: string) =>
    path.endsWith('/asset-card') ? { data: asset } : { items: [asset] },
  )
  requests.put.mockResolvedValue({ data: asset })
  const unmount = await mount()
  try {
    await vi.waitFor(() => expect(document.querySelector('[aria-label="能力共享"]')).toBeTruthy())
    await click('[aria-label="能力共享"]')
    await vi.waitFor(() => expect(document.querySelector('.ant-card-hoverable')).toBeTruthy())
    await click('.ant-card-hoverable')
    await vi.waitFor(() =>
      expect(document.querySelector('[aria-label="经验卡关联诊断 Skill（可选）"]')).toBeTruthy(),
    )
    await click('button', '保存草稿')
    await vi.waitFor(() => expect(requests.put).toHaveBeenCalled())
    expect(requests.put).toHaveBeenCalledWith(
      '/copilot/assistant-mesh/assets/asset-card',
      expect.objectContaining({
        expectedDigest: 'draft-card',
        input: expect.objectContaining({
          skillRef: { assetId: 'skill-9', version: 2, digest: 'digest-9' },
        }),
      }),
    )
  } finally {
    await unmount()
  }
})
