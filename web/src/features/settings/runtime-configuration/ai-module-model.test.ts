import { describe, expect, it } from 'vitest'
import {
  AI_WORKBENCH_CONFIG_KEY,
  aiWorkbenchDraft,
  aiWorkbenchEnabled,
  GLOBAL_ASSISTANT_CONFIG_KEY,
  isAIWorkbenchChildConfig,
  isAIWorkbenchConfig,
} from './ai-module-model'
import type { RuntimeConfigItem } from './types'

const MEMORY_CONFIG_KEY = 'modules.ai.features.memory.long_term'
const KNOWLEDGE_CONFIG_KEY = 'modules.ai.features.knowledge.graph'

const items = [
  { key: AI_WORKBENCH_CONFIG_KEY, effectiveValue: true, defaultValue: true },
  { key: GLOBAL_ASSISTANT_CONFIG_KEY, effectiveValue: true, defaultValue: false },
  { key: MEMORY_CONFIG_KEY, effectiveValue: false, defaultValue: false },
  { key: KNOWLEDGE_CONFIG_KEY, effectiveValue: false, defaultValue: true },
] as RuntimeConfigItem[]

describe('AI module model', () => {
  it('derives the parent state from the AI workbench key', () => {
    expect(aiWorkbenchEnabled(items, {})).toBe(true)
    expect(aiWorkbenchEnabled(items, { [AI_WORKBENCH_CONFIG_KEY]: false })).toBe(false)
  })

  it('cascades disable to all currently enabled AI features without altering disabled ones', () => {
    expect(
      aiWorkbenchDraft(
        items,
        { [MEMORY_CONFIG_KEY]: true },
        new Set([KNOWLEDGE_CONFIG_KEY]),
        false,
      ),
    ).toEqual({
      [AI_WORKBENCH_CONFIG_KEY]: false,
      [GLOBAL_ASSISTANT_CONFIG_KEY]: false,
      [MEMORY_CONFIG_KEY]: false,
      [KNOWLEDGE_CONFIG_KEY]: false,
    })

    expect(aiWorkbenchDraft(items, {}, new Set(), false)).toEqual({
      [AI_WORKBENCH_CONFIG_KEY]: false,
      [GLOBAL_ASSISTANT_CONFIG_KEY]: false,
    })

    expect(aiWorkbenchDraft(items, {}, new Set(), true)).toEqual({
      [AI_WORKBENCH_CONFIG_KEY]: true,
    })
  })

  it('classifies the workbench branch and any modules.ai.features child', () => {
    expect(isAIWorkbenchConfig(AI_WORKBENCH_CONFIG_KEY)).toBe(true)
    expect(isAIWorkbenchConfig(GLOBAL_ASSISTANT_CONFIG_KEY)).toBe(true)
    expect(isAIWorkbenchConfig(MEMORY_CONFIG_KEY)).toBe(true)
    expect(isAIWorkbenchChildConfig(GLOBAL_ASSISTANT_CONFIG_KEY)).toBe(true)
    expect(isAIWorkbenchChildConfig(MEMORY_CONFIG_KEY)).toBe(true)
    expect(isAIWorkbenchChildConfig(AI_WORKBENCH_CONFIG_KEY)).toBe(false)
  })
})
