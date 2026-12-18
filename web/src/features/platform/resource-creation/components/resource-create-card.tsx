import { useEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { DockActions, useRealtimeSessionDock } from '@/features/platform/session-dock'
import { useI18n } from '@/i18n'
import {
  buildResourceNamespaceStorageKey,
  resolveResourceNamespaces,
  usePlatformScopeStore,
} from '@/stores/platform-scope-store'
import { resolveCreateTarget, type ResourceCreateTarget } from '../catalog'
import type { ResourceCreateContext } from '../types'
import { CreateShell } from './create-shell'
import '../styles.css'

interface ResourceCreateCardProps {
  clusterId: string
  targets: readonly ResourceCreateTarget[]
  allowGlobalYaml: boolean
  collapsed: boolean
  onCollapse: () => void
  onClose: () => void
}

function createContext(clusterId: string, target?: ResourceCreateTarget): ResourceCreateContext {
  if (!target) return { clusterId, source: 'global_yaml' }
  const key = buildResourceNamespaceStorageKey(clusterId, target.resourceKey)
  const selected = resolveResourceNamespaces(
    usePlatformScopeStore.getState().resourceNamespaces[key],
  )
  return {
    clusterId,
    source: 'list',
    expectedKind: target.kind,
    expectedApiVersion: target.apiVersion,
    resourceGroup: target.resourceGroup,
    scopeMode: target.scopeMode,
    defaultNamespace:
      target.scopeMode === 'namespace' && selected !== 'all' && selected.length === 1
        ? selected[0]
        : undefined,
  }
}

export function ResourceCreateCard({
  clusterId,
  targets,
  allowGlobalYaml,
  collapsed,
  onCollapse,
  onClose,
}: ResourceCreateCardProps) {
  const { localeCode } = useI18n()
  const { creationMaximized, toggleCreationMaximized } = useRealtimeSessionDock()
  const zh = localeCode === 'zh_CN'
  const title = zh ? '创建资源' : 'Create resources'
  const { pathname } = useLocation()
  const card = useRef<HTMLElement>(null)
  const [context] = useState(() => {
    const current = resolveCreateTarget(pathname)
    const target = targets.find((item) => item.kind === current?.kind)
    return createContext(clusterId, target ?? (allowGlobalYaml ? undefined : targets[0]))
  })
  const contexts = targets.map((target) => createContext(clusterId, target))

  useEffect(() => {
    if (!collapsed) card.current?.focus({ preventScroll: true })
  }, [collapsed])

  return (
    <section
      id="soha-resource-create"
      className="soha-resource-create-card"
      aria-label={title}
      tabIndex={-1}
      ref={card}
      hidden={collapsed}
      onKeyDown={(event) => {
        if (event.key !== 'Escape' || event.defaultPrevented) return
        event.stopPropagation()
        if (creationMaximized) toggleCreationMaximized()
        else onCollapse()
      }}
    >
      <header className="soha-resource-create-card__header">
        <strong>{title}</strong>
        <DockActions creation onCollapse={onCollapse} />
      </header>
      <div className="soha-resource-create-card__body">
        <CreateShell
          context={context}
          targets={contexts}
          allowGlobalYaml={allowGlobalYaml}
          onClose={onClose}
        />
      </div>
    </section>
  )
}
