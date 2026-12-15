import type { RuntimeConfigItem, RuntimeConfigValue } from './types'

export const AI_WORKBENCH_CONFIG_KEY = 'modules.ai.enabled'
export const GLOBAL_ASSISTANT_CONFIG_KEY = 'modules.ai.features.assistant.global'
export const AI_FEATURE_CONFIG_PREFIX = 'modules.ai.features.'

export function isAIWorkbenchChildConfig(key: string) {
  return key.startsWith(AI_FEATURE_CONFIG_PREFIX)
}

export function isAIWorkbenchConfig(key: string) {
  return key === AI_WORKBENCH_CONFIG_KEY || isAIWorkbenchChildConfig(key)
}

export function aiWorkbenchEnabled(
  items: RuntimeConfigItem[],
  draft: Record<string, RuntimeConfigValue>,
) {
  const workbench = items.find((item) => item.key === AI_WORKBENCH_CONFIG_KEY)
  return Boolean(draft[AI_WORKBENCH_CONFIG_KEY] ?? workbench?.effectiveValue)
}

export function aiWorkbenchDraft(
  items: RuntimeConfigItem[],
  draft: Record<string, RuntimeConfigValue>,
  resetKeys: ReadonlySet<string>,
  enabled: boolean,
): Record<string, RuntimeConfigValue> {
  if (enabled) return { [AI_WORKBENCH_CONFIG_KEY]: true }

  const next: Record<string, RuntimeConfigValue> = {
    [AI_WORKBENCH_CONFIG_KEY]: false,
  }
  for (const item of items) {
    if (!isAIWorkbenchChildConfig(item.key)) continue
    const current = resetKeys.has(item.key)
      ? item.defaultValue
      : (draft[item.key] ?? item.effectiveValue)
    if (current) {
      next[item.key] = false
    }
  }
  return next
}
