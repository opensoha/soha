import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { createTargets } from '../catalog'
import { ResourceCreateCard } from './resource-create-card'

vi.mock('@/i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/i18n')>()),
  useI18n: () => ({ localeCode: 'zh_CN' as const }),
}))
vi.mock('@/stores/platform-scope-store', async (original) => ({
  ...(await original<typeof import('@/stores/platform-scope-store')>()),
  usePlatformScopeStore: {
    getState: () => ({
      resourceNamespaces: {
        'cluster-a::workloads:deployments': ['demo'],
        'cluster-a::configuration:configmaps': ['demo', 'prod'],
      },
    }),
  },
}))
vi.mock('@/features/platform/session-dock', () => ({
  useRealtimeSessionDock: () => ({ creationMaximized: false }),
  DockActions: () => <button>切换为底部停靠</button>,
}))
vi.mock('./create-shell', () => ({
  CreateShell: ({ context }: { context: Record<string, unknown> }) => (
    <div
      data-kind={context.expectedKind}
      data-default-namespace={String(context.defaultNamespace ?? '')}
      data-source={String(context.source)}
    />
  ),
}))

function renderCard(path: string, allowGlobalYaml = true) {
  return renderToStaticMarkup(
    <MemoryRouter initialEntries={[path]}>
      <ResourceCreateCard
        onClose={vi.fn()}
        onCollapse={vi.fn()}
        collapsed={false}
        targets={createTargets}
        allowGlobalYaml={allowGlobalYaml}
        clusterId="cluster-a"
      />
    </MemoryRouter>,
  )
}

describe('ResourceCreateCard', () => {
  it('uses one namespace from the actual resource list, even without global YAML permission', () => {
    const html = renderCard('/workloads/deployments', false)
    expect(html).toContain('data-kind="Deployment"')
    expect(html).toContain('data-default-namespace="demo"')
    expect(html).toContain('data-source="list"')
    expect(html).not.toContain('role="dialog"')
  })
  it('requires explicit selection for multi-scope creation', () => {
    expect(renderCard('/configuration/configmaps')).toContain('data-default-namespace=""')
  })
  it('leaves namespace selection to a custom YAML document', () => {
    const html = renderCard('/')
    expect(html).toContain('data-source="global_yaml"')
    expect(html).toContain('data-default-namespace=""')
  })
})
