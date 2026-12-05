import { describe, expect, it } from 'vitest'
import { applyProviderPreset, defaultRedirectPath } from './model'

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
    } finally {
      Object.defineProperty(globalThis, 'window', { configurable: true, value: prevWindow })
    }
  })
})
