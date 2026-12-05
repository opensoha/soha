import { describe, expect, it, vi } from 'vitest'
import { internalWorkbenchOverviewRoutes } from './routes'

const routePage = vi.hoisted(() => () => null)

vi.mock('./page', () => ({ IdentityOverviewPage: routePage }))

describe('internal workbench overview route manifest', () => {
  it('owns the canonical workbench path', async () => {
    expect(internalWorkbenchOverviewRoutes).toHaveLength(2)
    const [parentRoute, route] = internalWorkbenchOverviewRoutes

    expect(parentRoute).toEqual(
      expect.objectContaining({
        redirectTo: '/internal-workbench/overview',
        meta: expect.objectContaining({
          id: 'internal-workbench',
          path: '/internal-workbench',
          menuId: 'identity',
          permissionStrategy: 'any-child',
        }),
      }),
    )

    expect(route.meta).toEqual({
      id: 'internal-workbench-overview',
      path: '/internal-workbench/overview',
      title: 'Overview',
      description: '内网工作台总览',
      icon: 'IconDesktop',
      group: 'identity',
      workbenchId: 'security',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'internal-workbench',
      menuId: 'identity-overview',
      permissionKeysAny: [
        'software.package.view',
        'apphosting.admin.view',
        'apphosting.admin.manage',
        'identity.applications.view',
        'identity.providers.view',
        'identity.outposts.view',
        'identity.policies.view',
        'identity.audit.view',
        'system.audit.view',
        'network_access.endpoint_devices.view',
        'network_access.sites.view',
        'network_access.spaces.view',
        'network_access.resources.view',
        'network_access.gateways.view',
        'network_access.mihomo_profiles.view',
        'network_access.proxy_instances.view',
        'network_access.telemetry.view',
        'network_access.enrollments.view',
        'network_access.nas_bindings.view',
        'network_access.access_grants.view',
        'network_access.policy.view',
        'network_access.content_transfers.view',
        'network_access.content_destinations.view',
        'network_access.content_transfer_events.view',
        'network_access.endpoint_response_policies.view',
        'network_access.endpoint_response_events.view',
        'network_access.endpoint_response_events.maintenance',
        'network_access.vpn_profiles.view',
        'network_access.vpn_selection_policies.view',
        'network_access.vpn_dashboard.view',
      ],
      scopeMode: 'passive',
      workspace: 'system',
    })
    expect(route.shell).toBe('app')
    await expect(route.load()).resolves.toEqual({ default: routePage })
  })
})
