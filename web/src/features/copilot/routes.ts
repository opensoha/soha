import { createElement } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { defineRoutes } from '@/routes/definitions'
import { copilotObserveRouteManifests } from './observe/routes'

function LegacyGatewayTokensRedirect() {
  const { search } = useLocation()
  const params = new URLSearchParams(search)
  const target = params.get('tab') === 'tokens' ? '/settings/personal-tokens' : '/settings/service-accounts'
  params.delete('tab')
  const nextSearch = params.toString()
  return createElement(Navigate, {
    replace: true,
    to: { pathname: target, search: nextSearch ? `?${nextSearch}` : '' },
  })
}

export const copilotGatewayRoutes = defineRoutes([
  {
    meta: {
      id: 'ai-gateway-relay',
      path: '/ai-gateway/relay',
      title: '模型管理',
      description: '管理模型概览、上游服务、模型路由与默认模型',
      icon: 'IconLink',
      group: 'ai-gateway',
      workbenchId: 'ai',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'ai-workbench',
      menuId: 'ai-gateway-relay',
      permissionKeysAny: ['ai.gateway.relay.view', 'ai.gateway.relay.invoke', 'settings.ai.view'],
      scopeMode: 'passive',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./gateway/pages/relay-page')
      return { default: module.AIGatewayRelayPage }
    },
  },
  {
    meta: {
      id: 'ai-gateway-manifest',
      path: '/ai-gateway/manifest',
      title: '能力清单',
      description: '查看当前身份可见的 MCP tools、resources、prompts 和 skills',
      icon: 'IconShield',
      group: 'ai-gateway',
      workbenchId: 'ai',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'ai-workbench',
      menuId: 'ai-gateway-governance',
      permissionKey: 'ai.gateway.view',
      scopeMode: 'passive',
    },
    shell: 'app',
    redirectTo: '/ai-gateway/governance?tab=manifest',
  },
  {
    meta: {
      id: 'ai-gateway-clients',
      path: '/ai-gateway/clients',
      title: 'AI 客户端',
      description: '重定向至治理策略',
      icon: 'IconShield',
      group: 'ai-gateway',
      workbenchId: 'ai',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'ai-workbench',
      menuId: 'ai-gateway-governance',
      permissionKeysAny: [
        'ai.gateway.view',
        'ai.gateway.approvals.view',
        'ai.gateway.grants.view',
        'ai.gateway.policies.view',
      ],
      scopeMode: 'passive',
    },
    shell: 'app',
    redirectTo: '/ai-gateway/governance',
  },
  {
    meta: {
      id: 'ai-gateway-tokens',
      path: '/ai-gateway/tokens',
      title: '服务账号与密钥',
      description: '已迁移至设置中心服务账号与密钥',
      icon: 'IconShield',
      group: 'ai-gateway',
      workbenchId: 'settings',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'ai-workbench',
      menuId: 'settings-service-accounts',
      permissionKey: 'ai.gateway.tokens.view',
      scopeMode: 'passive',
    },
    shell: 'app',
    load: async () => ({ default: LegacyGatewayTokensRedirect }),
  },
  {
    meta: {
      id: 'ai-gateway-governance',
      path: '/ai-gateway/governance',
      title: '治理策略',
      description: '管理能力清单、工具授权、访问策略、治理状态与审批中心',
      icon: 'IconShield',
      group: 'ai-gateway',
      workbenchId: 'ai',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'ai-workbench',
      menuId: 'ai-gateway-governance',
      permissionKeysAny: [
        'ai.gateway.view',
        'ai.gateway.approvals.view',
        'ai.gateway.grants.view',
        'ai.gateway.policies.view',
      ],
      scopeMode: 'passive',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./gateway/pages/governance-page')
      return { default: module.AIGatewayGovernancePage }
    },
  },
  {
    meta: {
      id: 'ai-gateway-call-logs',
      path: '/ai-gateway/call-logs',
      title: '调用日志',
      description: '查看模型调用日志、工具调用审计与 AI 生产运维',
      icon: 'IconShield',
      group: 'ai-gateway',
      workbenchId: 'ai',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'ai-workbench',
      menuId: 'ai-gateway-call-logs',
      permissionKeysAny: ['ai.gateway.view', 'ai.operations.view', 'ai.gateway.relay.view'],
      scopeMode: 'passive',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./gateway/pages/call-logs-page')
      return { default: module.AIGatewayCallLogsPage }
    },
  },
  {
    meta: {
      id: 'ai-workbench-work-governance',
      path: '/ai-workbench/work-governance',
      title: 'Soha Work 运营',
      description: '查看 Soha Work 全量同步会话、脱敏检索、FDE 标签沉淀与企业共享资产',
      icon: 'IconDesktop',
      group: 'ai-gateway',
      workbenchId: 'ai',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'ai-workbench',
      menuId: 'ai-workbench-work-governance',
      permissionKeysAny: ['ai.operations.view', 'ai.gateway.policies.view', 'ai.gateway.policies.update'],
      scopeMode: 'passive',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./work-governance/page')
      return { default: module.AIWorkGovernancePage }
    },
  },
] as const)

export const copilotRouteManifests = [
  ...copilotObserveRouteManifests,
  copilotGatewayRoutes,
] as const
