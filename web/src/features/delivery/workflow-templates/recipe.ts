import {
  DELIVERY_RECIPE_PRESETS,
  DELIVERY_STAGE_KEYS,
  deliveryStageLabels,
  type DeliveryStage,
} from '../batches/model'

export const DEFAULT_RECIPE_STAGES: DeliveryStage[] = ['build', 'plan', 'deploy', 'health']

const knownStages = new Set<string>(DELIVERY_STAGE_KEYS)

const stageRanks: Record<DeliveryStage, number> = {
  build: 1,
  plan: 2,
  preflight: 2,
  test_plan: 3,
  manual_approval: 4,
  deploy: 5,
  publish: 5,
  health: 6,
  notify: 7,
  rollback: 8,
}

function canonicalizeRecipeStages(stages: DeliveryStage[]): DeliveryStage[] {
  const byRank = new Map<number, DeliveryStage>()
  for (const stage of stages) {
    if (!knownStages.has(stage)) continue
    byRank.set(stageRanks[stage], stage)
  }
  return [...byRank.entries()].sort(([a], [b]) => a - b).map(([, stage]) => stage)
}

export function recipeStages(definition: Record<string, unknown>): DeliveryStage[] {
  const configured = Array.isArray(definition.stages)
    ? definition.stages.filter(
        (stage): stage is DeliveryStage => typeof stage === 'string' && knownStages.has(stage),
      )
    : []
  const normalized = canonicalizeRecipeStages(configured)
  return normalized.length ? normalized : [...DEFAULT_RECIPE_STAGES]
}

export function setRecipeSchemaVersion(
  definition: Record<string, unknown>,
  schemaVersion: 1 | 2,
): Record<string, unknown> {
  const stages = recipeStages(definition)
  return {
    ...definition,
    schemaVersion,
    stages: schemaVersion === 1 ? [...DEFAULT_RECIPE_STAGES] : stages,
  }
}

export function applyRecipePreset(
  definition: Record<string, unknown>,
  preset: (typeof DELIVERY_RECIPE_PRESETS)[number],
): Record<string, unknown> {
  return {
    ...definition,
    schemaVersion: preset.schemaVersion,
    stages: canonicalizeRecipeStages([...preset.stages]),
  }
}

export function toggleRecipeStage(
  stages: DeliveryStage[],
  stage: DeliveryStage,
  checked: boolean,
): DeliveryStage[] {
  if (!checked) return stages.length > 1 ? stages.filter((item) => item !== stage) : stages
  const next = stages.filter((item) => stageRanks[item] !== stageRanks[stage])
  return canonicalizeRecipeStages([...next, stage])
}

export function moveRecipeStage(stages: DeliveryStage[]): DeliveryStage[] {
  return canonicalizeRecipeStages(stages)
}

export function recipeStepItems(stages: DeliveryStage[]) {
  return stages.map((stage) => ({
    key: stage,
    title: deliveryStageLabels[stage] ?? stage,
    status: 'wait' as const,
  }))
}
