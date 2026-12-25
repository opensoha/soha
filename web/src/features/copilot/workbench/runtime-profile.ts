import {
  runtimeAssemblyFromMetadata as sharedRuntimeAssemblyFromMetadata,
  runtimeAssemblyLabels as sharedRuntimeAssemblyLabels,
  runtimeHookOutcomeLabels as sharedRuntimeHookOutcomeLabels,
  runtimeHookOutcomes as sharedRuntimeHookOutcomes,
  type ChatRuntimeAssembly,
  type ChatRuntimeAssetReference,
  type ChatRuntimeHookOutcome,
  type ChatRuntimeProfile,
  type ChatSurfaceMode,
} from '@opensoha/chat-ui'
import type { WorkbenchModelPreferences } from '@opensoha/contracts/gen/ts/sohaapi'

// Additive fields from the Workbench runtime profile API until the pinned SDK includes them.
export type WorkbenchRuntimeScope = ChatSurfaceMode
export type WorkbenchRuntimeAssetReference = ChatRuntimeAssetReference
export type WorkbenchRuntimeAssembly = ChatRuntimeAssembly

export interface WorkbenchRuntimeProfile extends ChatRuntimeProfile {
  scope: WorkbenchRuntimeScope
  modelPreferences?: WorkbenchModelPreferences
}

export type WorkbenchRuntimeProfileUpdate = Omit<WorkbenchRuntimeProfile, 'id' | 'revision'> & {
  expectedRevision: number
}

export const runtimeAssemblyLabels = sharedRuntimeAssemblyLabels
export const runtimeHookOutcomeLabels = sharedRuntimeHookOutcomeLabels

export function runtimeHookOutcomes(value: unknown): ChatRuntimeHookOutcome[] {
  return sharedRuntimeHookOutcomes(value)
}

export function runtimeAssemblyFromMetadata(value: unknown): WorkbenchRuntimeAssembly | undefined {
  return sharedRuntimeAssemblyFromMetadata(value)
}
