import type { operations } from '@opensoha/contracts/gen/ts/sohaapi'

export type {
  PortalInboxCategory,
  PortalInboxDecisionInput,
  PortalInboxItem,
  PortalInboxView,
  PortalSecuritySummary,
} from '@opensoha/contracts/gen/ts/sohaapi'

export type PortalInboxParams = NonNullable<
  operations['listPortalInboxItems']['parameters']['query']
>
