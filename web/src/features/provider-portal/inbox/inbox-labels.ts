import type { PortalInboxCounts, PortalInboxItem } from '@opensoha/contracts/gen/ts/sohaapi'
import type { PortalInboxCategory } from '../shared/types'

type BilingualLabel = readonly [string, string]

export const inboxCategories: Record<
  PortalInboxCategory,
  { label: BilingualLabel; shortLabel: BilingualLabel; count: keyof PortalInboxCounts }
> = {
  delivery: {
    label: ['发布审批', 'Release approvals'],
    shortLabel: ['发布', 'Releases'],
    count: 'delivery',
  },
  app_hosting: {
    label: ['公开审批', 'Sharing approvals'],
    shortLabel: ['公开', 'Sharing'],
    count: 'appHosting',
  },
  network_access: {
    label: ['入网准入', 'Network admission'],
    shortLabel: ['入网', 'Admission'],
    count: 'networkAccess',
  },
  heya: {
    label: ['Heya 协同', 'Heya collaboration'],
    shortLabel: ['Heya', 'Heya'],
    count: 'heya',
  },
  ai_gateway: {
    label: ['AI 治理', 'AI governance'],
    shortLabel: ['AI', 'AI'],
    count: 'aiGateway',
  },
  asset: {
    label: ['资产审批', 'Asset approvals'],
    shortLabel: ['资产', 'Assets'],
    count: 'totalActionable',
  },
}

export const inboxCategoryKeys = Object.keys(inboxCategories) as PortalInboxCategory[]

export const inboxStatuses: Record<PortalInboxItem['status'], BilingualLabel> = {
  pending: ['待处理', 'Pending'],
  approved: ['已批准', 'Approved'],
  rejected: ['已驳回', 'Rejected'],
  replied: ['已回复', 'Replied'],
  invalidated: ['已失效', 'Invalidated'],
  expired: ['已过期', 'Expired'],
}

export const inboxPriorities: Record<PortalInboxItem['priority'], BilingualLabel> = {
  normal: ['普通优先级', 'Normal priority'],
  high: ['高优先级', 'High priority'],
  urgent: ['紧急', 'Urgent'],
}

export const inboxRisks: Record<NonNullable<PortalInboxItem['riskLevel']>, BilingualLabel> = {
  low: ['低风险', 'Low risk'],
  medium: ['中风险', 'Medium risk'],
  high: ['高风险', 'High risk'],
  critical: ['严重风险', 'Critical risk'],
}
