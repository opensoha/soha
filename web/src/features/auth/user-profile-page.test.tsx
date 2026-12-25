/** @vitest-environment jsdom */

import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { I18nProvider } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { UserProfilePage } from './user-profile-page'

const apiMocks = vi.hoisted(() => ({
  get: vi.fn(),
  getEnvelope: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  delete: vi.fn(),
}))

vi.mock('@/services/api-client', () => ({ api: apiMocks }))
vi.mock('@/features/auth/permission-snapshot', () => ({
  hasPermission: () => true,
  usePermissionSnapshot: () => ({
    isLoading: false,
    data: {
      data: {
        permissionKeys: ['ai.gateway.view', 'ai.gateway.invoke', 'identity.portal.view'],
        visibleMenuIds: [],
        visibleMenus: [],
      },
    },
  }),
}))

const profileFixture = {
  userId: 'u-1',
  username: 'alice',
  displayName: 'Alice',
  email: 'alice@example.test',
  phone: '13800000000',
  status: 'active',
  roles: ['admin'],
  teams: ['platform'],
  projects: ['soha'],
  tags: ['core'],
  identities: [],
  sessions: [],
  createdAt: '2026-01-15T08:30:00Z',
  lastLoginAt: '2026-12-19T08:00:00Z',
}

const mountedRoots: Root[] = []

beforeAll(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class ResizeObserver {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    value: vi.fn(() => ({
      matches: false,
      media: '',
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  })
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
})

beforeEach(() => {
  vi.clearAllMocks()
  apiMocks.getEnvelope.mockImplementation((path: string, config?: unknown) =>
    apiMocks.get(path, config),
  )
  usePreferencesStore.setState({ localeCode: 'zh_CN', drawerPresentation: 'split-card' })
  useAuthStore.setState({
    user: {
      userId: 'u-1',
      userName: 'Alice',
      email: 'alice@example.test',
      roles: ['admin'],
      teams: ['platform'],
      projects: ['soha'],
      tags: ['core'],
    },
  })
  apiMocks.get.mockImplementation(async (path: string) => {
    if (path === '/auth/profile') return { data: profileFixture }
    if (path === '/auth/providers') return { data: [] }
    if (path === '/ai-gateway/personal-access-tokens') return { data: [] }
    if (path === '/identity/capabilities') {
      return {
        data: {
          totp: { available: true },
          webauthn: { available: false },
          recoveryCodes: { available: true },
          stepUp: { available: true },
        },
      }
    }
    if (path === '/identity/mfa/credentials') {
      return {
        items: [
          {
            id: 'cred-1',
            type: 'totp',
            displayName: 'My Authenticator',
            createdAt: '2026-12-01T00:00:00Z',
          },
        ],
      }
    }
    if (path === '/network-access/endpoint-onboarding/own') return { data: [] }
    return { data: [] }
  })
})

afterEach(async () => {
  await act(async () => {
    for (const root of mountedRoots.splice(0)) root.unmount()
  })
  useSplitCardDrawerStore.getState().resetSplitCard()
  useAuthStore.getState().clearAuth()
  document.body.innerHTML = ''
})

async function flushAsync() {
  await act(async () => {
    await Promise.resolve()
    await new Promise((resolve) => setTimeout(resolve, 25))
  })
}

async function renderProfile(initialEntry = '/portal/profile') {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  mountedRoots.push(root)
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  await act(async () => {
    root.render(
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={[initialEntry]}>
            <I18nProvider>
              <div className="soha-workspace-body">
                <Routes>
                  <Route path="/portal/profile" element={<UserProfilePage />} />
                  <Route path="/portal/my-apps" element={<div data-testid="return-target" />} />
                </Routes>
                <SplitCardDrawerHost />
              </div>
            </I18nProvider>
          </MemoryRouter>
        </QueryClientProvider>
      </AntdApp>,
    )
  })
  await flushAsync()
  return container
}

describe('UserProfilePage unified account center', () => {
  it('renders five tabs and opens edit profile inside SplitInspector', async () => {
    const container = await renderProfile('/portal/profile')
    const tabLabels = Array.from(
      container.querySelectorAll('.soha-profile-top-tabs .ant-tabs-tab'),
    ).map((el) => el.textContent?.trim())
    expect(tabLabels).toEqual(['账号资料', '安全认证', '个人密钥 (PAT)', '登录会话', '我的设备'])
    const basicGrid = container.querySelector('.soha-profile-kv-grid')
    expect(basicGrid?.textContent).toContain('创建时间')
    expect(basicGrid?.textContent).not.toContain('u-1')
    expect(basicGrid?.textContent).not.toContain('ID')

    const editBtn = container.querySelector<HTMLButtonElement>('button[aria-label="编辑资料"]')
    expect(editBtn).not.toBeNull()
    await act(async () => editBtn?.click())
    await flushAsync()
    expect(container.querySelector('[data-testid="profile-edit-inspector"]')).not.toBeNull()
    expect(document.querySelector('.ant-modal')).toBeNull()
  })

  it('opens MFA enrollment and step-up inside SplitInspector with return_to banner', async () => {
    apiMocks.post.mockResolvedValueOnce({
      data: {
        challengeId: 'ch-1',
        provisioningUri: 'otpauth://totp/Soha:alice@example.test?secret=ABC',
      },
    })
    const container = await renderProfile(
      '/portal/profile?tab=security&return_to=%2Fportal%2Fmy-apps',
    )
    await vi.waitFor(() => {
      expect(container.textContent).toContain('多因素认证 (MFA)')
      expect(container.textContent).toContain('My Authenticator')
      expect(container.textContent).toContain('返回原页面')
    })

    const bindBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('绑定认证器'),
    )
    await act(async () => bindBtn?.click())
    await flushAsync()
    expect(container.querySelector('[data-testid="mfa-totp-enroll-inspector"]')).not.toBeNull()
    expect(document.querySelector('.ant-modal')).toBeNull()
  })

  it('renders OwnEndpointDevicesSection on ?tab=devices and unified PAT inspector on ?tab=tokens', async () => {
    const devicesContainer = await renderProfile('/portal/profile?tab=devices')
    expect(devicesContainer.querySelector('section[aria-label="我的设备"]')).not.toBeNull()

    const tokensContainer = await renderProfile('/portal/profile?tab=tokens')
    expect(tokensContainer.querySelector('input[aria-label="搜索个人密钥"]')).toBeNull()
    const createBtn = Array.from(tokensContainer.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('生成个人密钥'),
    )
    await act(async () => createBtn?.click())
    await flushAsync()
    expect(tokensContainer.querySelector('[data-testid="profile-token-inspector"]')).not.toBeNull()
    expect(document.querySelector('.ant-modal')).toBeNull()
  })
})
