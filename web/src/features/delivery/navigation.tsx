import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Breadcrumb, Button, Input, Popover, Select, Tooltip } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { useQuery } from '@tanstack/react-query'
import { Link, useLocation, useMatch, useNavigate } from 'react-router-dom'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { deliveryQueries } from './queries'
import {
  APPLICATION_SETTINGS_KEYS,
  APPLICATION_WORKSPACE_LABELS,
  applicationWorkspacePath,
  applicationEnvironmentSearch,
} from './applications/workspace-navigation'
import type { ApplicationRuntimeEnvironment } from './types'
import './applications/workspace.css'

function useApplicationNavigation() {
  const match = useMatch('/applications/:applicationId/*')
  const location = useLocation()
  const applicationId = match?.params.applicationId ?? ''
  const search = new URLSearchParams(location.search)
  const workloadMatch = useMatch(
    '/applications/:applicationId/application-environments/:applicationEnvironmentId/workloads/:workloadName',
  )
  const design = location.pathname.endsWith('/workflows/design')
  const environmentId =
    workloadMatch?.params.applicationEnvironmentId ||
    search.get('applicationEnvironmentId') ||
    (design ? search.get('bindingId') : '') ||
    ''
  const workload = workloadMatch?.params.workloadName
  const tab = workload ? 'services' : design ? 'delivery' : search.get('tab') || 'services'
  return {
    applicationId,
    environmentId,
    workload,
    tab,
    design,
    search,
  }
}

const applicationVisitMemory = new Map<string, Map<string, string>>()

function getUserVisitMemory(userId?: string): Map<string, string> {
  const key = userId || '__anon__'
  let map = applicationVisitMemory.get(key)
  if (!map) {
    map = new Map<string, string>()
    applicationVisitMemory.set(key, map)
  }
  return map
}

export function resetApplicationVisitMemory() {
  applicationVisitMemory.clear()
}

export function ApplicationIdentity() {
  const navigate = useNavigate()
  const { applicationId, environmentId, search, design, workload } = useApplicationNavigation()
  const application = readableQueryData(
    useQuery(deliveryQueries.applications.record(applicationId)),
  )
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  const [switching, setSwitching] = useState(false)
  const [filter, setFilter] = useState('')
  const trigger = useRef<HTMLButtonElement>(null)
  const permissions = usePermissionSnapshot()
  const canBrowse = hasPermission(permissions.data?.data, 'delivery.applications.view')
  const applications = useQuery(deliveryQueries.applications.list(switching && canBrowse))
  const navigationQuery = useQuery(
    deliveryQueries.applications.environmentNavigation(applicationId, Boolean(design || workload)),
  )
  const environments = readableQueryData(navigationQuery) ?? []
  const selectedEnvironmentId = environmentId || environments[0]?.applicationEnvironmentId
  const userId = useAuthStore((state) => state.user?.userId)
  const visitApplication = usePreferencesStore((state) => state.visitApplication)
  useEffect(() => {
    if (userId && application?.id) visitApplication(userId, application.id)
  }, [userId, application?.id, visitApplication])
  const context = search.toString()
  const lastUserId = useRef(userId)
  useEffect(() => {
    if (lastUserId.current !== userId) {
      applicationVisitMemory.delete(lastUserId.current || '__anon__')
      lastUserId.current = userId
    }
  }, [userId])
  useEffect(() => {
    if (application?.id !== applicationId || design) return
    const saved = new URLSearchParams()
    for (const key of ['tab', 'applicationEnvironmentId', 'serviceId', 'serviceTab']) {
      const value = new URLSearchParams(context).get(key)
      if (value) saved.set(key, value)
    }
    getUserVisitMemory(userId).set(applicationId, saved.toString())
  }, [application?.id, applicationId, context, design, userId])
  const candidates = (applications.data ?? []).filter((app) =>
    [app.name, app.key, app.group, app.ownerTeam].some((value) =>
      value?.toLowerCase().includes(filter.trim().toLowerCase()),
    ),
  )
  return (
    <div className="soha-application-identity">
      <div className="soha-application-identity__switcher">
        {canBrowse ? (
          <Popover
            trigger="click"
            placement="bottomLeft"
            open={switching}
            onOpenChange={(open) => {
              setSwitching(open)
              if (!open) setFilter('')
            }}
            content={
              <section
                className="soha-application-switch-panel"
                aria-label={english ? 'Applications' : '应用切换面板'}
                onKeyDown={(event) => {
                  if (event.key === 'Escape') {
                    setSwitching(false)
                    setFilter('')
                    trigger.current?.focus()
                  }
                }}
              >
                <Input
                  autoFocus
                  aria-label={english ? 'Search applications' : '搜索应用'}
                  placeholder={english ? 'Application or team' : '搜索应用或团队'}
                  value={filter}
                  onChange={(event) => setFilter(event.target.value)}
                  allowClear
                />
                {applications.isError ? (
                  <ManagementState
                    compact
                    kind="error"
                    title={english ? 'Applications unavailable' : '应用列表加载失败'}
                    actions={
                      <Button onClick={() => void applications.refetch()}>
                        {english ? 'Retry' : '重试'}
                      </Button>
                    }
                  />
                ) : applications.isPending ? (
                  <ManagementState compact kind="loading" />
                ) : candidates.length ? (
                  <div className="soha-application-switch-list">
                    {candidates.map((app) => (
                      <button
                        key={app.id}
                        type="button"
                        aria-current={app.id === applicationId ? 'page' : undefined}
                        onClick={() => {
                          setSwitching(false)
                          setFilter('')
                          navigate(
                            `/applications/${encodeURIComponent(app.id)}?${getUserVisitMemory(userId).get(app.id) || 'tab=services'}`,
                          )
                        }}
                      >
                        <span>
                          <strong>{app.name}</strong>
                          <small>{app.ownerTeam || app.group || app.key}</small>
                        </span>
                        {app.id === applicationId ? (
                          <AnimatedIcon
                            name="check"
                            aria-label={english ? 'Current application' : '当前应用'}
                          />
                        ) : null}
                      </button>
                    ))}
                  </div>
                ) : (
                  <ManagementState
                    compact
                    kind="empty"
                    title={english ? 'No matching applications' : '没有匹配的应用'}
                  />
                )}
              </section>
            }
          >
            <Button
              ref={trigger}
              className="soha-application-identity__trigger"
              aria-label={english ? 'Switch application' : '切换应用'}
              type="text"
              size="small"
              aria-expanded={switching}
            >
              <strong>{application?.name || applicationId}</strong>
              <AnimatedIcon name="chevron-down" />
            </Button>
          </Popover>
        ) : (
          <strong>{application?.name || applicationId}</strong>
        )}
      </div>
      {design || workload ? (
        <>
          <span className="soha-application-context-separator" aria-hidden="true">
            /
          </span>
          <Select
            className="soha-application-identity__environment"
            aria-label={english ? 'Application environment' : '应用环境'}
            variant="borderless"
            value={selectedEnvironmentId}
            placeholder={english ? 'Select environment' : '选择环境'}
            showSearch={{ optionFilterProp: 'label' }}
            loading={navigationQuery.isFetching}
            options={environments.map((environment) => ({
              value: environment.applicationEnvironmentId,
              label: `${environment.environmentName || environment.environmentKey || environment.environmentId}${environment.isProduction ? ' PROD' : ''}`,
            }))}
            onChange={(id) => {
              const next = applicationEnvironmentSearch(search, id)
              // A designer is bound to one workflow; changing environment returns to its services.
              if (design) {
                next.set('tab', 'services')
                next.delete('bindingId')
                next.delete('templateId')
                next.delete('source')
                next.delete('name')
              }
              navigate(`/applications/${encodeURIComponent(applicationId)}?${next}`)
            }}
            notFoundContent={
              navigationQuery.isError
                ? english
                  ? 'Environments unavailable'
                  : '环境加载失败'
                : undefined
            }
          />
        </>
      ) : null}
    </div>
  )
}

export function ApplicationEnvironmentNavigation({
  environments,
  activeId,
  productionIds,
  clusterName,
  serviceSummary,
  observationTooltip,
  matrixActive = false,
  onSelectMatrix,
  onCreate,
}: {
  environments: ApplicationRuntimeEnvironment[]
  activeId: string
  productionIds: string[]
  clusterName?: string
  serviceSummary?: ReactNode
  observationTooltip?: string
  matrixActive?: boolean
  onSelectMatrix?: () => void
  onCreate?: () => void
}) {
  const { applicationId, search } = useApplicationNavigation()
  const navigate = useNavigate()
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  return (
    <section
      className="soha-application-environments"
      aria-label={english ? 'Application environments' : '应用环境'}
    >
      <nav aria-label={english ? 'Choose environment' : '选择环境'}>
        {environments.length > 0 && onSelectMatrix ? (
          <Tooltip
            title={
              english
                ? 'Compare all services across all environments'
                : '在多服务 × 多环境矩阵中对比全貌'
            }
          >
            <button
              className="soha-application-environment"
              type="button"
              aria-current={matrixActive ? 'page' : undefined}
              onClick={onSelectMatrix}
            >
              <span>{english ? 'All envs' : '全部环境'}</span>
            </button>
          </Tooltip>
        ) : null}
        {environments.map((environment) => {
          const id = environment.applicationEnvironmentId
          const production = productionIds.includes(environment.environmentId)
          const active = !matrixActive && id === activeId
          const tooltipParts = [
            production
              ? environment.requiresApproval
                ? english
                  ? 'Production · approval required'
                  : '生产 · 发布需审批'
                : english
                  ? 'Production'
                  : '生产环境'
              : environment.requiresApproval
                ? english
                  ? 'Approval required'
                  : '发布需审批'
                : undefined,
            active && clusterName ? clusterName : undefined,
            active && observationTooltip ? observationTooltip : undefined,
          ].filter(Boolean)
          const button = (
            <button
              className="soha-application-environment"
              key={id}
              type="button"
              aria-current={active ? 'page' : undefined}
              data-production={production || undefined}
              onClick={() => {
                const next = applicationEnvironmentSearch(search, id)
                next.delete('view')
                navigate(`/applications/${encodeURIComponent(applicationId)}?${next}`)
              }}
            >
              <span>
                {environment.environmentName ||
                  environment.environmentKey ||
                  environment.environmentId}
              </span>
              {production ? <small className="soha-env-prod-badge">PROD</small> : null}
            </button>
          )
          if (!tooltipParts.length && !(active && serviceSummary)) return button
          return (
            <Tooltip
              key={id}
              title={
                <span className="soha-application-env-tooltip">
                  {tooltipParts.map((part) => (
                    <span key={part}>{part}</span>
                  ))}
                  {active && serviceSummary ? <span>{serviceSummary}</span> : null}
                </span>
              }
            >
              {button}
            </Tooltip>
          )
        })}
        {onCreate ? (
          <Tooltip title={english ? 'Add environment' : '添加环境'}>
            <Button
              type="text"
              size="small"
              aria-label={english ? 'Add environment' : '添加环境'}
              icon={<AnimatedIcon name="plus" />}
              onClick={onCreate}
            />
          </Tooltip>
        ) : null}
      </nav>
    </section>
  )
}

export function ApplicationNavigation() {
  const { localeCode } = useI18n()
  const label = localeCode === 'en_US' ? 'Applications' : '应用中心'
  return (
    <nav aria-label={localeCode === 'en_US' ? 'Application navigation' : '应用导航'}>
      <Tooltip title={localeCode === 'en_US' ? 'Back to Applications' : '返回应用中心'}>
        <Link className="soha-application-back" to="/applications" aria-label={label}>
          <AnimatedIcon name="arrow-left" />
        </Link>
      </Tooltip>
    </nav>
  )
}

export function ApplicationBreadcrumb() {
  const { applicationId, environmentId, tab, design } = useApplicationNavigation()
  const application = readableQueryData(
    useQuery(deliveryQueries.applications.record(applicationId)),
  )
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  const appPath = applicationWorkspacePath(applicationId, 'services', environmentId)
  const items = [
    { title: <Link to="/applications">{english ? 'Applications' : '应用中心'}</Link> },
    { title: <Link to={appPath}>{application?.name || applicationId}</Link> },
    ...[
      {
        title: design
          ? english
            ? 'Workflow designer'
            : '工作流设计'
          : APPLICATION_SETTINGS_KEYS.includes(tab)
            ? english
              ? 'Settings'
              : '设置'
            : APPLICATION_WORKSPACE_LABELS[tab as keyof typeof APPLICATION_WORKSPACE_LABELS] ||
              (english ? 'Overview' : '概览'),
      },
    ],
  ]
  return <Breadcrumb items={items} />
}
