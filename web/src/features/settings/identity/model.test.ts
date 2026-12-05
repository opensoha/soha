import { describe, expect, it } from 'vitest'
import {
  applyProviderPreset,
  defaultRedirectPath,
  normalizeLoginProvider,
  samlMetadataDownloadPath,
} from './model'

describe('login provider presets', () => {
  it.each([
    ['feishu', 'mobile', 'avatar_url'],
    ['dingtalk', 'mobile', 'avatarUrl'],
    ['wecom', 'mobile', 'avatar'],
    ['oauth2', 'phone_number', 'picture'],
  ])('provides profile field mappings for %s', (type, phoneField, avatarField) => {
    expect(applyProviderPreset(type)).toMatchObject({ phoneField, avatarField })
  })

  it('configures the enterprise WeChat detail endpoint', () => {
    expect(applyProviderPreset('wecom').profileUrl).toBe(
      'https://qyapi.weixin.qq.com/cgi-bin/user/get',
    )
  })

  it('configures the current Feishu OAuth endpoints and subject field', () => {
    expect(applyProviderPreset('feishu')).toMatchObject({
      authorizeUrl: 'https://accounts.feishu.cn/open-apis/authen/v1/authorize',
      tokenUrl: 'https://accounts.feishu.cn/oauth/v3/token',
      userInfoUrl: 'https://open.feishu.cn/open-apis/authen/v1/user_info',
      userIdField: 'open_id',
    })
  })

  it('uses /acs default redirect path for SAML sources and /callback for OAuth/OIDC', () => {
    const prevWindow = globalThis.window
    Object.defineProperty(globalThis, 'window', {
      configurable: true,
      value: { location: { origin: 'https://soha.example.com' } },
    })
    try {
      expect(defaultRedirectPath('corp-saml', 'saml')).toBe(
        'https://soha.example.com/api/v1/auth/login/corp-saml/acs',
      )
      expect(defaultRedirectPath('corp-oidc', 'oidc')).toBe(
        'https://soha.example.com/api/v1/auth/login/corp-oidc/callback',
      )
      expect(samlMetadataDownloadPath('corp-saml')).toBe(
        'https://soha.example.com/api/v1/auth/saml/corp-saml/metadata',
      )
    } finally {
      Object.defineProperty(globalThis, 'window', { configurable: true, value: prevWindow })
    }
  })

  it('normalizes userMatchingMode, allowedSyncRoles, agentId, and secret flags safely', () => {
    expect(normalizeLoginProvider({ id: 'p1', name: 'Corp', type: 'wecom' })).toMatchObject({
      userMatchingMode: 'identifier_only',
      allowedSyncRoles: [],
      agentId: '',
      hasClientSecret: false,
      hasMetadataXml: false,
    })
    expect(
      normalizeLoginProvider({
        id: 'p2',
        name: 'Corp',
        type: 'wecom',
        agentId: '1000002',
        userMatchingMode: 'email_verified_link',
        allowedSyncRoles: ['viewer'],
        hasClientSecret: true,
        hasMetadataXml: true,
      }),
    ).toMatchObject({
      userMatchingMode: 'email_verified_link',
      allowedSyncRoles: ['viewer'],
      agentId: '1000002',
      hasClientSecret: true,
      hasMetadataXml: true,
    })
  })
})
