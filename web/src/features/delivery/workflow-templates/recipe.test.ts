import { describe, expect, it } from 'vitest'
import { DELIVERY_RECIPE_PRESETS, deliveryStageLabels } from '../batches/model'
import {
  applyRecipePreset,
  DEFAULT_RECIPE_STAGES,
  moveRecipeStage,
  recipeStages,
  recipeStepItems,
  setRecipeSchemaVersion,
  toggleRecipeStage,
} from './recipe'

describe('dynamic delivery recipes', () => {
  it('labels all 10 contract stages', () => {
    expect(deliveryStageLabels).toMatchObject({
      build: '构建',
      plan: '计划',
      preflight: '预检',
      test_plan: '测试计划',
      manual_approval: '人工审批',
      deploy: '部署',
      publish: '分发',
      health: '就绪',
      notify: '通知',
      rollback: '回滚',
    })
    expect(Object.keys(deliveryStageLabels)).toHaveLength(10)
  })

  it('switches schema versions and applies the three presets', () => {
    const definition = {
      mode: 'delivery_batch',
      schemaVersion: 1,
      stages: DEFAULT_RECIPE_STAGES,
    }
    expect(setRecipeSchemaVersion(definition, 2).schemaVersion).toBe(2)
    expect(setRecipeSchemaVersion({ ...definition, schemaVersion: 2 }, 1).stages).toEqual(
      DEFAULT_RECIPE_STAGES,
    )
    expect(DELIVERY_RECIPE_PRESETS).toEqual([
      { name: '开发极速流', schemaVersion: 2, stages: ['build', 'deploy'] },
      {
        name: '标准交付流',
        schemaVersion: 1,
        stages: ['build', 'plan', 'deploy', 'health'],
      },
      {
        name: '生产发布流',
        schemaVersion: 2,
        stages: ['build', 'preflight', 'test_plan', 'manual_approval', 'deploy', 'health'],
      },
      {
        name: '全链路发布流',
        schemaVersion: 2,
        stages: [
          'build',
          'preflight',
          'test_plan',
          'manual_approval',
          'deploy',
          'publish',
          'health',
          'notify',
          'rollback',
        ],
      },
    ])
    expect(applyRecipePreset(definition, DELIVERY_RECIPE_PRESETS[2])).toMatchObject({
      schemaVersion: 2,
      stages: ['build', 'preflight', 'test_plan', 'manual_approval', 'deploy', 'health'],
    })
  })

  it('keeps only known unique stages and sorts them by canonical backend stage rank', () => {
    expect(
      recipeStages({ stages: ['deploy', 'build', 'not-a-stage', 'deploy', 'notify'] }),
    ).toEqual(['build', 'deploy', 'notify'])
    expect(recipeStepItems(['build', 'preflight', 'test_plan']).map((item) => item.title)).toEqual([
      '构建',
      '预检',
      '测试计划',
    ])
  })

  it('canonicalizes stages and resolves same-rank mutual exclusion without allowing an empty recipe', () => {
    expect(toggleRecipeStage(['build', 'plan', 'deploy', 'health'], 'test_plan', true)).toEqual([
      'build',
      'plan',
      'test_plan',
      'deploy',
      'health',
    ])
    expect(toggleRecipeStage(['build', 'plan', 'deploy'], 'preflight', true)).toEqual([
      'build',
      'preflight',
      'deploy',
    ])
    expect(toggleRecipeStage(['build', 'deploy'], 'publish', true)).toEqual(['build', 'publish'])
    expect(toggleRecipeStage(['build'], 'build', false)).toEqual(['build'])
    expect(moveRecipeStage(['health', 'build', 'deploy'])).toEqual(['build', 'deploy', 'health'])
  })
})
