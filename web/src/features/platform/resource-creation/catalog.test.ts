import permissionCatalog from '@opensoha/contracts/auth/permission-catalog.json'
import { routeMeta } from '@/routes/meta'
import { describe, expect, it } from 'vitest'
import { parse } from 'yaml'
import { createTargets, resolveCreateTarget } from './catalog'
import { getResourceCreateTemplate } from './templates'

describe('Kubernetes create targets', () => {
  it('has one entry per supported kind with its own list route and assignable create permission', () => {
    const activePermissions = new Set(
      permissionCatalog.permissions
        .filter((permission) => permission.status === 'active' && permission.assignable)
        .map((permission) => permission.key),
    )
    expect(new Set(createTargets.map((target) => target.kind)).size).toBe(createTargets.length)
    expect(new Set(createTargets.map((target) => target.path)).size).toBe(createTargets.length)
    for (const target of createTargets) {
      const route = routeMeta.find((route) => route.path === target.path)
      expect(route?.navVisible, target.kind).toBe(true)
      expect(route?.scopeMode, target.kind).toBe(target.scopeMode)
      expect(activePermissions.has(target.permissionKey), target.kind).toBe(true)
    }
  })

  it.each(createTargets)('uses a scoped YAML template for $kind', ({ kind, apiVersion }) => {
    const template = parse(getResourceCreateTemplate(kind))
    expect(template).toMatchObject({
      apiVersion,
      kind,
      metadata: { name: expect.any(String) },
    })
    expect(template.metadata).not.toHaveProperty('namespace')
  })

  it('uses the active list context and leaves details, dedicated flows and workbench roots untyped', () => {
    expect(resolveCreateTarget('/workloads/pods')).toMatchObject({
      kind: 'Pod',
      resourceKey: 'workloads:pods',
      permissionKey: 'platform.pods.create',
    })
    expect(resolveCreateTarget('/NETWORK/gateway-api/httproutes/')).toMatchObject({
      kind: 'HTTPRoute',
      resourceKey: 'network:httproutes',
      permissionKey: 'platform.network.http-routes.create',
    })
    expect(resolveCreateTarget('/cluster-resources/namespaces')).toMatchObject({
      kind: 'Namespace',
      scopeMode: 'cluster',
      resourceGroup: 'inventory',
      permissionKey: 'platform.namespaces.create',
    })
    for (const path of ['/', '/workloads/pods/api', '/helm/releases', '/network/port-forward']) {
      expect(resolveCreateTarget(path)).toBeUndefined()
    }
    expect(getResourceCreateTemplate('NotInCatalog')).toBe('')
  })
})
