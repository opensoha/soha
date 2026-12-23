import { defineRoutes } from '@/routes/definitions'

export const authRoutes = defineRoutes([
  {
    meta: {
      id: 'cli-device',
      path: '/auth/device',
      title: 'CLI 登录确认',
      description: '核对并批准终端登录请求',
      icon: 'IconLock',
      group: 'auth',
      requiresAuth: false,
      tabbar: false,
      navVisible: false,
      scopeMode: 'hidden',
    },
    shell: 'public',
    load: async () => {
      const module = await import('./cli-device-page')
      return { default: module.CLIDevicePage }
    },
  },
  {
    meta: {
      id: 'oidc-consent',
      path: '/oauth2/consent',
      title: '应用授权确认',
      description: '确认允许第三方应用访问你的 Soha 账号信息',
      icon: 'IconLock',
      group: 'auth',
      requiresAuth: false,
      tabbar: false,
      navVisible: false,
      scopeMode: 'hidden',
    },
    shell: 'public',
    load: async () => {
      const module = await import('./oidc-consent-page')
      return { default: module.OIDCConsentPage }
    },
  },
  {
    meta: {
      id: 'login',
      path: '/login',
      title: '登录',
      description: '用户登录',
      icon: 'IconLock',
      group: 'auth',
      requiresAuth: false,
      tabbar: false,
      navVisible: false,
      scopeMode: 'hidden',
    },
    shell: 'public',
    load: async () => {
      const module = await import('./login-page')
      return { default: module.LoginPage }
    },
  },
  {
    meta: {
      id: 'auth-step-up',
      path: '/auth/step-up',
      title: '二次安全验证',
      description: '完成多因素认证以继续访问受保护应用',
      icon: 'IconLock',
      group: 'auth',
      requiresAuth: false,
      tabbar: false,
      navVisible: false,
      scopeMode: 'hidden',
    },
    shell: 'public',
    load: async () => {
      const module = await import('./step-up-page')
      return { default: module.StepUpPage }
    },
  },
  {
    meta: {
      id: 'browser-handoff',
      path: '/auth/browser-handoff/:handoffId',
      title: '浏览器登录确认',
      description: '确认来自 Soha App 的一次性浏览器登录交接',
      icon: 'IconLock',
      group: 'auth',
      requiresAuth: false,
      tabbar: false,
      navVisible: false,
      scopeMode: 'hidden',
    },
    shell: 'public',
    load: async () => {
      const module = await import('./browser-handoff-page')
      return { default: module.BrowserHandoffPage }
    },
  },
] as const)

export const authUtilityRoutes = defineRoutes([
  {
    meta: {
      id: 'provider-portal-profile',
      path: '/portal/profile',
      title: '个人设置',
      description: '当前账号资料、登录安全、MFA、个人密钥与我的设备',
      icon: 'IconUser',
      group: 'account',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      scopeMode: 'passive',
    },
    shell: 'app',
    permissionExemptReason: 'Every authenticated user can manage their own account profile.',
    load: async () => {
      const module = await import('./user-profile-page')
      return { default: module.UserProfilePage }
    },
  },
  {
    meta: {
      id: 'about',
      path: '/about',
      title: '关于',
      description: 'OpenSoha 版本与项目信息',
      icon: 'IconInfoCircle',
      group: 'account',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      scopeMode: 'passive',
    },
    shell: 'app',
    permissionExemptReason: 'Product information is available to every authenticated user.',
    load: async () => {
      const module = await import('./about-page')
      return { default: module.AboutPage }
    },
  },
  {
    meta: {
      id: 'oidc-callback',
      path: '/auth/oidc/callback',
      title: 'OIDC Callback',
      description: 'OIDC 回调',
      icon: 'IconLock',
      group: 'auth',
      requiresAuth: false,
      tabbar: false,
      navVisible: false,
      scopeMode: 'hidden',
    },
    shell: 'public',
    load: async () => {
      const module = await import('./oidc-callback-page')
      return { default: module.OIDCCallbackPage }
    },
  },
  {
    meta: {
      id: 'login-callback',
      path: '/login/callback',
      title: 'Login Callback',
      description: '登录回调',
      icon: 'IconLock',
      group: 'auth',
      requiresAuth: false,
      tabbar: false,
      navVisible: false,
      scopeMode: 'hidden',
    },
    shell: 'public',
    load: async () => {
      const module = await import('./oidc-callback-page')
      return { default: module.OIDCCallbackPage }
    },
  },
] as const)
