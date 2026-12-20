import { beforeEach, describe, expect, it } from 'vitest'
import {
  armDeliverySplitDetail,
  usePlatformSplitDetailStore,
} from '@/stores/platform-split-detail-store'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { matchSplitDetailRoute } from './platform-split'

describe('delivery Pane-4 split detail routing', () => {
  beforeEach(() => {
    usePlatformSplitDetailStore.getState().clear()
    usePlatformScopeStore.setState({ clusterId: 'cluster-prod' })
  })

  it('matches batch, release bundle, and execution task details in delivery domain', () => {
    expect(matchSplitDetailRoute('/delivery/batches/b-1')?.domain).toBe('delivery')
    expect(matchSplitDetailRoute('/delivery/batches/b-1')?.definition.meta.id).toBe(
      'delivery-batch-detail',
    )
    expect(matchSplitDetailRoute('/delivery/release-bundles/rb-1')?.domain).toBe('delivery')
    expect(matchSplitDetailRoute('/delivery/release-bundles/rb-1')?.definition.meta.id).toBe(
      'release-bundles-detail',
    )
    expect(matchSplitDetailRoute('/delivery/execution-tasks/t-1')?.domain).toBe('delivery')
    expect(matchSplitDetailRoute('/delivery/execution-tasks/t-1')?.definition.meta.id).toBe(
      'execution-tasks-detail',
    )
    // Application workspace renders in Pane-3, never inside Pane-4 split inspector.
    expect(matchSplitDetailRoute('/applications/app-1')).toBeNull()
  })

  it('arms delivery split detail without attaching K8s cluster scope', () => {
    armDeliverySplitDetail('/delivery/batches/b-1?tab=logs', undefined, '/delivery/batches')
    const state = usePlatformSplitDetailStore.getState()
    expect(state.armedTarget).toBe('/delivery/batches/b-1')
    expect(state.armedFromPathname).toBe('/delivery/batches')
    expect(state.armedDomain).toBe('delivery')
    expect(state.armedClusterId).toBeNull()
  })
})
