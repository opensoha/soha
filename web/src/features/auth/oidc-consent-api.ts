import { api } from '@/services/api-client'

const storageKey = `soha-oidc-consent-request:${import.meta.env.BASE_URL}`
const tokenTTLMs = 10 * 60 * 1000

export interface OIDCConsentUserView {
  userId: string
  userName: string
  displayName?: string
  email?: string
}

export interface OIDCConsentView {
  clientId: string
  applicationName: string
  applicationDescription?: string
  applicationIconUrl?: string
  redirectHost: string
  requestedScopes: string[]
  previouslyGrantedScopes: string[]
  consentPolicy: 'skip' | 'first_time' | 'always'
  expiresAt: string
  user: OIDCConsentUserView
}

export interface OIDCConsentDecisionResult {
  status: 'approved' | 'denied'
  responseMode: 'query' | 'form_post'
  redirectUrl?: string
  actionUri?: string
  formFields?: Record<string, string>
}

export interface OIDCAuthorizedApp {
  id: string
  clientId: string
  providerId: string
  applicationId: string
  applicationName: string
  applicationIconUrl?: string
  applicationDescription?: string
  grantedScopes: string[]
  activeSessionCount: number
  grantedAt: string
  updatedAt: string
}

export interface CapturedConsentToken {
  value: string
  expiresAt: number
}

// Capture the ephemeral consent locator from the URL fragment so it never leaks in Referer headers.
export function captureOIDCConsentToken(now = Date.now()): CapturedConsentToken | null {
  const params = new URLSearchParams(window.location.hash.slice(1))
  const incoming = params.get('token')
  const hasFragment = Boolean(window.location.hash)
  if (hasFragment) {
    window.history.replaceState(
      window.history.state,
      '',
      window.location.pathname + window.location.search,
    )
  }
  try {
    if (hasFragment) {
      window.sessionStorage.removeItem(storageKey)
      if (!incoming || !/^[A-Za-z0-9_-]{32,128}$/.test(incoming)) {
        return null
      }
      const captured: CapturedConsentToken = { value: incoming, expiresAt: now + tokenTTLMs }
      window.sessionStorage.setItem(storageKey, JSON.stringify(captured))
      return captured
    }
    const stored: unknown = JSON.parse(window.sessionStorage.getItem(storageKey) || 'null')
    if (
      stored &&
      typeof stored === 'object' &&
      'value' in stored &&
      'expiresAt' in stored &&
      typeof stored.value === 'string' &&
      /^[A-Za-z0-9_-]{32,128}$/.test(stored.value) &&
      typeof stored.expiresAt === 'number' &&
      stored.expiresAt > now &&
      stored.expiresAt <= now + tokenTTLMs
    ) {
      return { value: stored.value, expiresAt: stored.expiresAt }
    }
    window.sessionStorage.removeItem(storageKey)
  } catch {
    if (incoming && /^[A-Za-z0-9_-]{32,128}$/.test(incoming)) {
      return { value: incoming, expiresAt: now + tokenTTLMs }
    }
  }
  return null
}

export function clearOIDCConsentToken() {
  try {
    window.sessionStorage.removeItem(storageKey)
  } catch {
    // Ignore storage access errors in restricted environments.
  }
}

export const OIDC_SCOPE_META: Readonly<Record<string, { label: string; description: string }>> = {
  openid: { label: '基础身份标识', description: '验证你的 Soha 账号唯一标识 (sub)' },
  profile: { label: '个人资料', description: '读取用户名与显示名称' },
  email: { label: '电子邮箱', description: '读取你的邮箱地址及验证状态' },
  groups: { label: '用户组', description: '读取你所属的组织与用户组' },
  roles: { label: '角色信息', description: '读取你在 Soha 中的角色列表' },
  teams: { label: '团队信息', description: '读取你所属的团队列表' },
  projects: { label: '项目信息', description: '读取你参与的项目列表' },
  tags: { label: '账号标签', description: '读取分配给你的组织标签' },
  offline_access: { label: '保持登录状态', description: '在你离线时允许应用持续刷新访问令牌' },
}

export function describeOIDCScope(scope: string) {
  return OIDC_SCOPE_META[scope] ?? { label: scope, description: `访问 ${scope} 权限范围` }
}

export async function inspectOIDCConsent(consentToken: string, signal?: AbortSignal) {
  const response = signal
    ? await api.postWithSignal<{ data: OIDCConsentView }>(
        '/auth/oidc/consent/inspect',
        { consentToken },
        signal,
      )
    : await api.post<{ data: OIDCConsentView }>('/auth/oidc/consent/inspect', { consentToken })
  return response.data
}

export async function decideOIDCConsent(
  input: { consentToken: string; decision: 'approve' | 'deny' },
  signal?: AbortSignal,
) {
  const response = signal
    ? await api.postWithSignal<{ data: OIDCConsentDecisionResult }>(
        '/auth/oidc/consent/decision',
        input,
        signal,
      )
    : await api.post<{ data: OIDCConsentDecisionResult }>('/auth/oidc/consent/decision', input)
  return response.data
}

export async function listAuthorizedApps(signal?: AbortSignal) {
  const response = await api.get<{ items: OIDCAuthorizedApp[] }>(
    '/auth/profile/authorized-apps',
    signal ? { signal } : undefined,
  )
  return response.items ?? []
}

export async function revokeAuthorizedApp(clientId: string) {
  const response = await api.post<{ data: { revoked: boolean } }>(
    `/auth/profile/authorized-apps/${encodeURIComponent(clientId)}/revoke`,
    {},
  )
  return response.data
}
