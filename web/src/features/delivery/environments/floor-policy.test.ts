import { describe, expect, it } from 'vitest'
import type { ApplicationEnvironment } from '../types'
import {
  effectiveEnvironmentFloor,
  environmentFloorPayload,
  floorPolicyFormValues,
  floorPolicyFromForm,
  floorPolicySummary,
  mergeFloorPolicies,
} from './floor-policy'

describe('environment floor policy', () => {
  it('normalizes editable values and removes an empty floor policy', () => {
    expect(
      floorPolicyFromForm({
        requirePreflight: true,
        requireApproval: false,
        requireSignedBundle: true,
        requiredTestPlanIds: [' plan-a ', 'plan-a', '', 'plan-b'],
      }),
    ).toEqual({
      requirePreflight: true,
      requireApproval: false,
      requireSignedBundle: true,
      requiredTestPlanIds: ['plan-a', 'plan-b'],
    })
    expect(
      floorPolicyFromForm({
        requirePreflight: false,
        requireApproval: false,
        requireSignedBundle: false,
        requiredTestPlanIds: [],
      }),
    ).toBeUndefined()
    expect(floorPolicyFormValues(undefined)).toEqual({
      requirePreflight: false,
      requireApproval: false,
      requireSignedBundle: false,
      requiredTestPlanIds: [],
    })
  })

  it('merges environment and binding floors and treats production as approval', () => {
    const merged = mergeFloorPolicies(
      {
        requirePreflight: true,
        requiredTestPlanIds: ['plan-a'],
      },
      {
        requireSignedBundle: true,
        requiredTestPlanIds: ['plan-a', 'plan-b'],
      },
    )
    expect(merged).toEqual({
      requirePreflight: true,
      requireApproval: false,
      requireSignedBundle: true,
      requiredTestPlanIds: ['plan-a', 'plan-b'],
    })
    expect(
      effectiveEnvironmentFloor({
        floorPolicy: merged,
        isProduction: true,
        bindingPolicy: { requiresApproval: true },
      }),
    ).toMatchObject({
      active: true,
      gates: ['人工审批', '预检', '签名制品', '测试计划 plan-a', '测试计划 plan-b'],
    })
    expect(effectiveEnvironmentFloor({})).toEqual({
      active: false,
      policy: {
        requirePreflight: false,
        requireApproval: false,
        requireSignedBundle: false,
        requiredTestPlanIds: [],
      },
      gates: [],
    })
    expect(floorPolicySummary({ requireApproval: true })).toEqual(['人工审批'])
  })

  it('writes the floor policy into releasePolicy without dropping existing policy fields', () => {
    const binding = {
      id: 'binding',
      applicationId: 'app',
      environmentId: 'prod',
      environmentKey: 'prod',
      clusterId: 'cluster',
      namespace: 'api-prod',
      updatedAt: '2026-12-08T00:00:00Z',
      releasePolicy: { actionKind: 'deploy', requiresApproval: true },
    } as ApplicationEnvironment
    const floorPolicy = { requirePreflight: true, requireSignedBundle: true }
    expect(environmentFloorPayload(binding, floorPolicy)).toMatchObject({
      expectedUpdatedAt: binding.updatedAt,
      applicationId: 'app',
      environmentId: 'prod',
      releasePolicy: {
        actionKind: 'deploy',
        requiresApproval: true,
        floorPolicy,
      },
    })
  })
})
