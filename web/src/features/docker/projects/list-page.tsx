import { readableQueryData, writeOutcomeUnknown } from '@/utils/query-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import {
  antdSortOrder,
  ComputeListToolbar,
  ComputeMutationFeedback,
  ComputeSplitLink,
  extractTableSort,
  useComputeSplitSelection,
} from '@/features/compute'
import { useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { Key } from 'react'
import { App, Button, Form, Space, Tag, Typography } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { UNSAFE_LocationContext, useNavigate, useSearchParams } from 'react-router-dom'
import { accessQueries } from '@/features/access'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { OperationalPlanModal } from '@/components/operational-plan-modal'
import { MetadataTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import type { OperationalPlan } from '@opensoha/contracts/gen/ts/sohaapi'
import { createUUID } from '@/utils/uuid'
import { tableColumnPresets } from '@/utils/table-columns'
import { localeText, useI18n } from '@/i18n'
import { sourceControlApi, sourceControlQueries } from '@/features/settings'
import { armComputeSplitDetail } from '@/stores/platform-split-detail-store'
import { dockerApi } from '../docker-api'
import { dockerQueries } from '../queries'
import type {
  DockerContainerStartInput,
  DockerProject,
  DockerProjectInput,
  DockerService,
} from '../docker-types'
import {
  DEFAULT_COMPOSE,
  DEFAULT_CONTAINER_PORTS,
  DockerAdminTable,
  bytesFromMiB,
  compactRecord,
  normalizePage,
  operationActionLabel,
  pageTablePagination,
  refreshDocker,
  renderProjectPortSummary,
  stringValue,
  statusTag,
  type DockerFilterState,
  useDockerOptions,
  useDockerPermissions,
} from '../shared/ui'
import { AnimatedIcon } from '@/components/animated-icon'
import {
  DockerContainerCreateInspector,
  type ComposeProjectFormValues,
  type ContainerStartFormValues,
  type DockerContainerCreateFormValues,
  type DockerDeployMode,
} from './container-create-inspector'

const { Text } = Typography

interface DockerProjectTreeRow {
  key: string
  kind: 'project' | 'service'
  project: DockerProject
  service?: DockerService
  children?: DockerProjectTreeRow[]
}

function isSingleContainerProject(project: DockerProject) {
  return ['single_container', 'git_dockerfile'].includes(project.sourceKind ?? '')
}

function projectTypeLabel(project: DockerProject, localeCode: 'zh_CN' | 'en_US') {
  return isSingleContainerProject(project)
    ? localeText(localeCode, '单容器', 'Single container')
    : 'Compose'
}

export function buildProjectPayload(values: ComposeProjectFormValues): DockerProjectInput {
  const { sourceConnectionId, sourceRepositoryId, sourceRevision, sourcePath, ...project } = values
  const gitSource = project.sourceKind === 'git'
  const config = compactRecord({
    ...project.config,
    sourceConnectionId: gitSource ? sourceConnectionId : undefined,
    sourceRepositoryId: gitSource ? sourceRepositoryId : undefined,
    sourceRevision: gitSource ? sourceRevision : undefined,
    sourcePath: gitSource ? sourcePath : undefined,
  })
  return compactRecord({
    ...project,
    composeContent:
      project.sourceKind === 'url' ? undefined : project.composeContent || DEFAULT_COMPOSE,
    desiredState: project.desiredState || 'running',
    status: project.status || 'draft',
    sourceKind: project.sourceKind || 'inline_compose',
    ttlSeconds: project.ttlSeconds || 600,
    config: Object.keys(config).length ? config : undefined,
  })
}

function decodeSourceFile(content: string, encoding: 'utf8' | 'base64') {
  if (encoding === 'utf8') return content
  return new TextDecoder().decode(Uint8Array.from(atob(content), (char) => char.charCodeAt(0)))
}

function projectFormValues(project: DockerProject): ComposeProjectFormValues {
  return {
    ...project,
    sourceConnectionId: stringValue(project.config?.sourceConnectionId),
    sourceRepositoryId: stringValue(project.config?.sourceRepositoryId),
    sourceRevision: stringValue(project.config?.sourceRevision),
    sourcePath: stringValue(project.config?.sourcePath),
  }
}

export function buildContainerStartPayload(
  values: ContainerStartFormValues,
): DockerContainerStartInput {
  const {
    gitBuild: formGitBuild,
    ports: formPorts,
    volumes: formVolumes,
    environmentVariables: formEnvVars,
    resources: formResources,
    ...rest
  } = values
  const ports = (formPorts ?? [])
    .map((port) =>
      compactRecord({
        ...port,
        protocol: port.protocol || rest.protocol || 'tcp',
        exposureScope: port.exposureScope || rest.exposureScope || 'internal',
        domainScheme: port.domainName
          ? port.domainScheme || (port.domainTlsEnabled ? 'https' : 'http')
          : undefined,
        domainTlsEnabled: port.domainName ? Boolean(port.domainTlsEnabled) : undefined,
      }),
    )
    .filter((port) => port.hostPort || port.containerPort)
  const volumes = (formVolumes ?? [])
    .map((volume) =>
      compactRecord({
        ...volume,
        type: volume.type || undefined,
        readOnly: Boolean(volume.readOnly),
      }),
    )
    .filter((volume) => volume.source || volume.target)
  const environmentVariables = (formEnvVars ?? [])
    .map((item) => compactRecord(item))
    .filter((item) => item.name || item.value)
  const resources = compactRecord({
    cpus: formResources?.cpus && formResources.cpus > 0 ? formResources.cpus : undefined,
    memoryBytes: bytesFromMiB(formResources?.memoryMiB) ?? formResources?.memoryBytes,
    memoryReservationBytes:
      bytesFromMiB(formResources?.memoryReservationMiB) ?? formResources?.memoryReservationBytes,
  })
  const primaryPort = ports[0]
  return compactRecord({
    ...rest,
    sourceKind: rest.sourceKind || 'image',
    gitBuild:
      rest.sourceKind === 'git_dockerfile'
        ? compactRecord({
            repositoryUrl: formGitBuild?.repositoryUrl ?? '',
            ref: formGitBuild?.ref || 'main',
            dockerfilePath: formGitBuild?.dockerfilePath || 'Dockerfile',
            contextDir: formGitBuild?.contextDir || '.',
            pull: Boolean(formGitBuild?.pull),
            noCache: Boolean(formGitBuild?.noCache),
          })
        : undefined,
    architecture: rest.architecture || undefined,
    containerPort: primaryPort?.containerPort ?? rest.containerPort,
    hostIp: primaryPort?.hostIp ?? rest.hostIp,
    hostPort: primaryPort?.hostPort ?? rest.hostPort,
    protocol: primaryPort?.protocol || rest.protocol || 'tcp',
    exposureScope: primaryPort?.exposureScope || rest.exposureScope || 'internal',
    domainName: primaryPort?.domainName ?? rest.domainName,
    domainScheme: primaryPort?.domainName
      ? primaryPort.domainScheme || (primaryPort.domainTlsEnabled ? 'https' : 'http')
      : undefined,
    domainTlsEnabled: primaryPort?.domainName ? Boolean(primaryPort.domainTlsEnabled) : undefined,
    restartPolicy: rest.restartPolicy || 'unless-stopped',
    imagePullPolicy:
      rest.sourceKind === 'git_dockerfile' ? 'never' : rest.imagePullPolicy || undefined,
    ports: ports.length ? ports : undefined,
    volumes: volumes.length ? volumes : undefined,
    environmentVariables: environmentVariables.length ? environmentVariables : undefined,
    resources: Object.keys(resources).length ? resources : undefined,
  })
}

function ProjectsTable({ embedded = false }: { embedded?: boolean }) {
  const [searchParams, setSearchParams] = useSearchParams()
  const initialHostId = searchParams.get('hostId') || undefined
  const [filters, setFilters] = useState<DockerFilterState>({
    page: 1,
    pageSize: embedded ? 5 : 15,
    ...(initialHostId ? { hostId: initialHostId } : {}),
  })
  const [form] = Form.useForm<DockerContainerCreateFormValues>()
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [deployMode, setDeployMode] = useState<DockerDeployMode>('single_container')
  const [currentStep, setCurrentStep] = useState(0)
  const [containerSourceKind, setContainerSourceKind] = useState<'image' | 'git_dockerfile'>(
    'image',
  )
  const [quickStartHostId, setQuickStartHostId] = useState<string | undefined>(undefined)
  const [editing, setEditing] = useState<DockerProject | null>(null)
  const [deployPlan, setDeployPlan] = useState<{
    action: string
    idempotencyKey: string
    plan: OperationalPlan
    project: DockerProject
  } | null>(null)
  const {
    dockerModuleEnabled,
    canViewHosts,
    canCreateProjects,
    canUpdateProjects,
    canDeleteProjects,
    canDeployProjects,
    canCreatePorts,
    canStartServices,
    canStopServices,
    canRestartServices,
    canViewServices,
  } = useDockerPermissions()
  const { hosts, hostOptions } = useDockerOptions({
    includeProjects: false,
    includeServices: false,
  })
  const { isResourceSelected } = useComputeSplitSelection('/compute/runtimes/projects')
  const currentPathname = useContext(UNSAFE_LocationContext)?.location?.pathname ?? null
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { message, modal } = App.useApp()
  const { localeCode } = useI18n()
  const permissionSnapshot = usePermissionSnapshot().data?.data
  const composeSourceKind = Form.useWatch('composeSourceKind', form) || 'inline_compose'
  const sourceConnectionId = Form.useWatch('sourceConnectionId', form) || ''
  const sourceRepositoryId = Form.useWatch('sourceRepositoryId', form) || ''
  const canViewSourceControl = hasPermission(
    permissionSnapshot,
    'settings.system-integrations.view',
  )
  const canViewUsers = hasPermission(permissionSnapshot, 'access.users.view')
  const canViewTeams = hasPermission(permissionSnapshot, 'access.groups.view')
  const canStartContainer = canCreateProjects && canDeployProjects && canCreatePorts

  useEffect(() => {
    const paramHostId = searchParams.get('hostId') || undefined
    const shouldQuickStart = searchParams.get('quickStart') === '1'
    if (paramHostId) {
      setFilters((current) =>
        current.hostId === paramHostId ? current : { ...current, hostId: paramHostId, page: 1 },
      )
    }
    if (shouldQuickStart && canStartContainer) {
      setEditing(null)
      setQuickStartHostId(paramHostId)
      setDeployMode('single_container')
      setContainerSourceKind('image')
      setCurrentStep(0)
      setDrawerOpen(true)
      const next = new URLSearchParams(searchParams)
      next.delete('quickStart')
      setSearchParams(next, { replace: true })
    }
  }, [canStartContainer, searchParams, setSearchParams])

  const projectsQuery = useQuery(dockerQueries.projects(filters, dockerModuleEnabled))
  const isComposeMode = drawerOpen && (Boolean(editing) || deployMode === 'compose')
  const usersQuery = useQuery(accessQueries.users(isComposeMode && canViewUsers))
  const teamsQuery = useQuery(accessQueries.teams(isComposeMode && canViewTeams))
  const sourceConnectionsQuery = useQuery(
    sourceControlQueries.connections(
      isComposeMode && canViewSourceControl && composeSourceKind === 'git',
    ),
  )
  const sourceRepositoriesQuery = useQuery(
    sourceControlQueries.repositories(
      sourceConnectionId,
      isComposeMode && canViewSourceControl && composeSourceKind === 'git',
    ),
  )
  const sourceBranchesQuery = useQuery(
    sourceControlQueries.branches(
      sourceConnectionId,
      sourceRepositoryId,
      isComposeMode && canViewSourceControl && composeSourceKind === 'git',
    ),
  )
  const saveMutation = useMutation({
    mutationFn: async (values: ComposeProjectFormValues) => {
      let resolved = {
        ...values,
        desiredState: editing?.desiredState,
        slug: editing?.slug,
        status: editing?.status,
      }
      if (values.sourceKind === 'git' && !canViewSourceControl && editing?.sourceKind === 'git') {
        resolved = {
          ...resolved,
          composeContent: editing.composeContent,
          config: editing.config,
          sourceRef: editing.sourceRef,
        }
      } else if (values.sourceKind === 'git') {
        const { sourceConnectionId, sourceRepositoryId, sourceRevision, sourcePath } = values
        if (!sourceConnectionId || !sourceRepositoryId || !sourceRevision || !sourcePath) {
          throw new Error('请选择代码源、仓库、分支并填写 Compose 文件路径')
        }
        const file = await sourceControlApi.file(
          sourceConnectionId,
          sourceRepositoryId,
          sourceRevision,
          sourcePath,
        )
        const repository = sourceRepositoriesQuery.data?.find(
          (item) => item.id === sourceRepositoryId,
        )
        resolved = {
          ...resolved,
          composeContent: decodeSourceFile(file.content, file.encoding),
          sourceRef: `${repository?.fullName || sourceRepositoryId}@${sourceRevision}:${sourcePath}`,
        }
      }
      const payload = buildProjectPayload(resolved)
      return editing
        ? dockerApi.updateProject(editing.id, payload)
        : dockerApi.createProject(payload)
    },
    onSuccess: () => {
      message.success(editing ? '项目已更新' : '项目已创建')
      setDrawerOpen(false)
      setEditing(null)
      form.resetFields()
      refreshDocker(queryClient)
    },
  })
  const containerStartMutation = useMutation({
    mutationFn: (values: ContainerStartFormValues) =>
      dockerApi.startContainer(buildContainerStartPayload(values)),
    onSuccess: () => {
      message.success('单容器启动任务已提交')
      setDrawerOpen(false)
      setQuickStartHostId(undefined)
      form.resetFields()
      refreshDocker(queryClient)
    },
  })
  const deleteMutation = useMutation({
    mutationFn: dockerApi.deleteProject,
    onSuccess: () => {
      message.success('项目已删除')
      refreshDocker(queryClient)
    },
  })
  const deployPlanMutation = useMutation({
    mutationFn: ({ id, action }: { id: string; action: string }) =>
      dockerApi.planProjectDeploy(id, action),
  })
  const deployMutation = useMutation({
    mutationFn: ({
      id,
      action,
      idempotencyKey,
    }: {
      id: string
      action: string
      idempotencyKey: string
    }) => dockerApi.deployProject(id, action, idempotencyKey),
    onSuccess: (_response, variables) => {
      message.success(`${operationActionLabel(variables.action)}任务已提交`)
      setDeployPlan(null)
      refreshDocker(queryClient)
    },
    onError: (error) => void message.error(error.message),
  })
  const reviewDeploy = (project: DockerProject, action: string) => {
    deployPlanMutation.mutate(
      { id: project.id, action },
      {
        onSuccess: (plan) => setDeployPlan({ action, idempotencyKey: createUUID(), plan, project }),
      },
    )
  }
  const serviceActionMutation = useMutation({
    mutationFn: ({ id, action }: { id: string; action: string }) =>
      dockerApi.serviceAction(id, action),
    onSuccess: (_response, variables) => {
      message.success(`${operationActionLabel(variables.action)}服务任务已提交`)
      refreshDocker(queryClient)
    },
  })
  const page = normalizePage(
    readableQueryData(projectsQuery),
    filters.page ?? 1,
    filters.pageSize ?? (embedded ? 5 : 15),
  )
  const projectServiceQueries = useQueries({
    queries: page.items.map((project) =>
      dockerQueries.projectServices(
        project.id,
        dockerModuleEnabled && canViewServices && !isSingleContainerProject(project),
      ),
    ),
  })
  const ownerOptions = (usersQuery.data ?? []).map((user) => ({
    value: user.username,
    label: user.displayName ? `${user.displayName} (${user.username})` : user.username,
  }))
  const teamOptions = (teamsQuery.data ?? []).map((team) => ({
    value: team.slug || team.name,
    label: team.path || team.name,
  }))
  const sourceConnectionOptions = (sourceConnectionsQuery.data ?? []).map((connection) => ({
    value: connection.id,
    label: `${connection.name} (${connection.providerType})`,
  }))
  const sourceRepositoryOptions = (sourceRepositoriesQuery.data ?? [])
    .filter((repository) => !repository.archived)
    .map((repository) => ({ value: repository.id, label: repository.fullName }))
  const sourceRevisionOptions = (sourceBranchesQuery.data ?? []).map((branch) => ({
    value: branch.name,
    label: branch.defaultBranch ? `${branch.name}（默认）` : branch.name,
  }))
  useEffect(() => {
    if (composeSourceKind !== 'git' || sourceConnectionId || !sourceConnectionsQuery.data?.length)
      return
    const connection =
      sourceConnectionsQuery.data.find((item) => item.defaultConnection) ??
      sourceConnectionsQuery.data[0]
    form.setFieldValue('sourceConnectionId', connection?.id)
  }, [composeSourceKind, form, sourceConnectionId, sourceConnectionsQuery.data])
  const serviceActions = [
    { action: 'restart', allowed: canRestartServices, icon: <AnimatedIcon name="refresh-cw" /> },
    { action: 'start', allowed: canStartServices, icon: <AnimatedIcon name="play-circle" /> },
    { action: 'stop', allowed: canStopServices, icon: <AnimatedIcon name="power" /> },
  ].filter((item) => item.allowed)
  const [expandedRowKeys, setExpandedRowKeys] = useState<string[]>([])
  const autoExpandedProjectKeys = useRef(new Set<string>())
  const servicesByProject = useMemo(() => {
    const grouped = new Map<string, DockerService[]>()
    page.items.forEach((project, index) => {
      const query = projectServiceQueries[index]
      const services = canViewServices && query ? (readableQueryData(query)?.items ?? []) : []
      if (services.length > 0) grouped.set(project.id, services)
    })
    return grouped
  }, [canViewServices, page.items, projectServiceQueries])
  const treeRows = useMemo<DockerProjectTreeRow[]>(
    () =>
      page.items.map((project) => {
        const children = isSingleContainerProject(project)
          ? []
          : (servicesByProject.get(project.id) ?? []).map<DockerProjectTreeRow>((service) => ({
              key: `${project.id}:service:${service.id}`,
              kind: 'service',
              project,
              service,
            }))
        return {
          key: project.id,
          kind: 'project',
          project,
          children: children.length > 0 ? children : undefined,
        }
      }),
    [page.items, servicesByProject],
  )
  useEffect(() => {
    const newlyExpandableKeys = treeRows
      .filter((row) => (row.children?.length ?? 0) > 0)
      .map((row) => row.key)
      .filter((key) => !autoExpandedProjectKeys.current.has(key))
    if (newlyExpandableKeys.length === 0) return
    newlyExpandableKeys.forEach((key) => autoExpandedProjectKeys.current.add(key))
    setExpandedRowKeys((current) => {
      const next = Array.from(new Set([...current, ...newlyExpandableKeys]))
      return next.length === current.length && next.every((key, index) => key === current[index])
        ? current
        : next
    })
  }, [treeRows])

  const applyContainerHostDefaults = (hostID?: string) => {
    const host = hosts.find((item) => item.id === hostID)
    if (host?.architecture) {
      form.setFieldsValue({ architecture: host.architecture })
    }
  }

  const createInitialValues = useMemo<Partial<DockerContainerCreateFormValues>>(() => {
    if (editing) {
      const values = projectFormValues(editing)
      return {
        ...values,
        composeSourceKind: values.sourceKind || 'inline_compose',
      }
    }
    return {
      ...(quickStartHostId ? { hostId: quickStartHostId } : {}),
      containerSourceKind: 'image',
      composeSourceKind: 'inline_compose',
      composeContent: DEFAULT_COMPOSE,
      desiredState: 'running',
      status: 'draft',
      ttlSeconds: 600,
      gitBuild: {
        repositoryUrl: '',
        ref: 'main',
        dockerfilePath: 'Dockerfile',
        contextDir: '.',
        pull: false,
        noCache: false,
      },
      architecture: 'amd64',
      protocol: 'tcp',
      exposureScope: 'internal',
      restartPolicy: 'unless-stopped',
      domainScheme: 'http',
      domainTlsEnabled: false,
      ports: DEFAULT_CONTAINER_PORTS,
    }
  }, [editing, quickStartHostId])

  const columns: ColumnsType<DockerProjectTreeRow> = [
    {
      key: 'name',
      title: localeText(localeCode, '项目', 'Project'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'name'),
      fixed: 'left',
      width: 184,
      render: (_value, record) =>
        record.kind === 'project' ? (
          <Space orientation="vertical" size={4}>
            <ComputeSplitLink
              to={`/compute/runtimes/projects/${encodeURIComponent(record.project.id)}`}
              label={record.project.name}
            />
            <MetadataTag label={projectTypeLabel(record.project, localeCode)} tone="purple" />
          </Space>
        ) : (
          <Text type="secondary">-</Text>
        ),
    },
    {
      key: 'serviceName',
      title: localeText(localeCode, '服务', 'Service'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'serviceName'),
      width: 148,
      render: (_value, record) =>
        record.kind === 'service' && record.service ? (
          <Space orientation="vertical" size={4}>
            <Space size={4}>
              <Text ellipsis={{ tooltip: true }}>{record.service.name}</Text>
              <MetadataTag label={localeText(localeCode, '服务', 'Service')} tone="cyan" />
            </Space>
            <Text ellipsis={{ tooltip: true }} type="secondary">
              {record.service.containerId || record.service.id}
            </Text>
          </Space>
        ) : (
          stringValue(record.project.config?.serviceName) || <Text type="secondary">-</Text>
        ),
    },
    {
      key: 'status',
      title: localeText(localeCode, '状态', 'Status'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'status'),
      width: 96,
      render: (_value, record) =>
        statusTag(record.kind === 'service' ? record.service?.status : record.project.status),
    },
    {
      key: 'hostId',
      title: localeText(localeCode, '主机', 'Host'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'hostId'),
      width: 128,
      render: (_value, record) => {
        const hostId = record.kind === 'service' ? record.service?.hostId : record.project.hostId
        return hostOptions.find((item) => item.value === hostId)?.label || hostId || '-'
      },
    },
    {
      key: 'image',
      title: localeText(localeCode, '镜像', 'Image'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'image'),
      width: 176,
      render: (_value, record) => {
        const image =
          record.kind === 'service'
            ? record.service?.image
            : stringValue(record.project.config?.image)
        return image ? (
          <MetadataTag
            label={<span className="soha-docker-image-value">{image}</span>}
            tone="blue"
          />
        ) : (
          <Text type="secondary">-</Text>
        )
      },
    },
    {
      key: 'ports',
      title: localeText(localeCode, '端口', 'Ports'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'ports'),
      width: 164,
      render: (_value, record) =>
        record.kind === 'project' && isSingleContainerProject(record.project) ? (
          renderProjectPortSummary(record.project)
        ) : (
          <Text type="secondary">-</Text>
        ),
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: localeText(localeCode, '操作', 'Actions'),
      render: (_value, record) => {
        if (record.kind === 'service' && record.service) {
          return (
            <TableRowActionMenu
              targetLabel={record.service.name}
              items={serviceActions.map(({ action, icon }) => ({
                key: action,
                icon,
                label: localeText(
                  localeCode,
                  `${operationActionLabel(action, localeCode)}服务`,
                  `${operationActionLabel(action, localeCode)} service`,
                ),
                disabled: serviceActionMutation.isPending,
                onClick: () => serviceActionMutation.mutate({ id: record.service!.id, action }),
              }))}
            />
          )
        }
        const project = record.project
        const deployBusy = deployPlanMutation.isPending || deployMutation.isPending
        return (
          <TableRowActionMenu
            targetLabel={project.name}
            items={[
              {
                key: 'details',
                icon: <AnimatedIcon name="results" />,
                label: localeText(localeCode, '查看容器详情', 'View container details'),
                onClick: () => {
                  const target = `/compute/runtimes/projects/${encodeURIComponent(project.id)}`
                  armComputeSplitDetail(target, undefined, currentPathname)
                  navigate(target)
                },
              },
              ...(canDeployProjects
                ? [
                    {
                      key: 'deploy',
                      icon: <AnimatedIcon name="play-circle" />,
                      label: localeText(localeCode, '部署项目', 'Deploy project'),
                      disabled: deployBusy,
                      onClick: () => reviewDeploy(project, 'deploy'),
                    },
                    {
                      key: 'restart',
                      icon: <AnimatedIcon name="refresh-cw" />,
                      label: localeText(localeCode, '重启项目', 'Restart project'),
                      disabled: deployBusy,
                      onClick: () => reviewDeploy(project, 'restart'),
                    },
                    {
                      key: 'stop',
                      icon: <AnimatedIcon name="power" />,
                      label: localeText(localeCode, '停止项目', 'Stop project'),
                      disabled: deployBusy,
                      onClick: () => reviewDeploy(project, 'down'),
                    },
                  ]
                : []),
              ...(canDeployProjects && isSingleContainerProject(project)
                ? [
                    {
                      key: 'redeploy',
                      icon: <AnimatedIcon name="refresh-cw" />,
                      label: localeText(localeCode, '销毁重建应用', 'Recreate application'),
                      danger: true,
                      disabled: deployBusy,
                      onClick: () => reviewDeploy(project, 'redeploy'),
                    },
                  ]
                : []),
              ...(canUpdateProjects
                ? [
                    {
                      key: 'edit',
                      icon: <AnimatedIcon name="pencil" />,
                      label: localeText(localeCode, '编辑项目', 'Edit project'),
                      onClick: () => {
                        if (saveMutation.isPending) return
                        if (!writeOutcomeUnknown(saveMutation.error)) saveMutation.reset()
                        setEditing(project)
                        setDeployMode('compose')
                        setCurrentStep(0)
                        setDrawerOpen(true)
                      },
                    },
                  ]
                : []),
              { type: 'divider' as const },
              ...(canDeleteProjects
                ? [
                    {
                      key: 'delete',
                      icon: <AnimatedIcon name="trash-2" />,
                      label: localeText(localeCode, '删除项目', 'Delete project'),
                      danger: true,
                      onClick: () =>
                        modal.confirm({
                          title: isSingleContainerProject(project)
                            ? localeText(
                                localeCode,
                                '确认删除单容器服务？',
                                'Delete this single-container service?',
                              )
                            : localeText(
                                localeCode,
                                '确认删除 Compose 项目？',
                                'Delete this Compose project?',
                              ),
                          content: project.name,
                          okButtonProps: { danger: true },
                          onOk: () => deleteMutation.mutateAsync(project.id),
                        }),
                    },
                  ]
                : []),
            ]}
          />
        )
      },
    },
  ]

  return (
    <>
      {canViewServices
        ? projectServiceQueries.map((query, index) => (
            <ReadFeedback
              key={page.items[index].id}
              query={query}
              label={localeText(
                localeCode,
                `${page.items[index].name} 的服务`,
                `${page.items[index].name} services`,
              )}
            />
          ))
        : null}
      <ReadFeedback
        query={projectsQuery}
        label={localeText(localeCode, '容器项目', 'Container projects')}
      />
      <ComputeMutationFeedback
        operations={[
          {
            label: localeText(localeCode, '保存项目', 'Save project'),
            mutation: saveMutation,
            target: saveMutation.variables?.name,
            receipt: { message: localeText(localeCode, '项目记录已保存', 'Project record saved') },
          },
          {
            label: localeText(localeCode, '删除项目记录', 'Delete project record'),
            mutation: deleteMutation,
            target: deleteMutation.variables,
            receipt: {
              message: localeText(localeCode, '项目记录已删除', 'Project record deleted'),
            },
          },
          {
            label: localeText(localeCode, '容器启动', 'Container start'),
            mutation: containerStartMutation,
            receipt: {
              message: localeText(
                localeCode,
                '容器启动任务已提交，请核对执行结果',
                'Container start task submitted; check the result',
              ),
              taskId: containerStartMutation.data?.id,
              domain: 'container_runtime',
            },
          },
          {
            readOnly: true,
            label: localeText(localeCode, '项目操作计划', 'Project operation plan'),
            mutation: deployPlanMutation,
            target: deployPlanMutation.variables?.id,
          },
          {
            label: localeText(localeCode, '项目操作', 'Project operation'),
            mutation: deployMutation,
            target: deployMutation.variables?.id,
            receipt: {
              message: localeText(
                localeCode,
                '项目操作任务已提交，请核对执行结果',
                'Project task submitted; check the result',
              ),
              taskId: deployMutation.data?.id,
              domain: 'container_runtime',
            },
          },
          {
            label: localeText(localeCode, '服务操作', 'Service operation'),
            mutation: serviceActionMutation,
            target: serviceActionMutation.variables?.id,
            receipt: {
              message: localeText(
                localeCode,
                '服务操作任务已提交，请核对执行结果',
                'Service task submitted; check the result',
              ),
              taskId: serviceActionMutation.data?.id,
              domain: 'container_runtime',
            },
          },
        ]}
      />
      <DockerAdminTable
        toolbar={
          !embedded ? (
            <ComputeListToolbar
              inline
              leadingExtra={
                filters.hostId ? (
                  <Tag
                    closable
                    onClose={(event) => {
                      event.preventDefault()
                      setFilters((current) => ({ ...current, hostId: undefined, page: 1 }))
                      if (searchParams.has('hostId')) {
                        const next = new URLSearchParams(searchParams)
                        next.delete('hostId')
                        setSearchParams(next, { replace: true })
                      }
                    }}
                  >
                    {localeText(localeCode, '主机', 'Host')}:{' '}
                    {(canViewHosts
                      ? hostOptions.find((item) => item.value === filters.hostId)?.label
                      : undefined) || filters.hostId}
                  </Tag>
                ) : null
              }
              search={{
                value: filters.search ?? '',
                onChange: (value) =>
                  setFilters((current) => ({ ...current, search: value || undefined, page: 1 })),
                placeholder: localeText(
                  localeCode,
                  '搜索项目、主机、镜像或状态',
                  'Search project, host, or image',
                ),
              }}
            />
          ) : undefined
        }
        toolbarExtra={
          !embedded ? (
            <span className="soha-compute-toolbar__summary">
              {localeText(localeCode, `共 ${page.total} 项`, `${page.total} total`)}
            </span>
          ) : undefined
        }
        showRefresh={!embedded}
        refreshing={projectsQuery.isFetching || projectServiceQueries.some((query) => query.isFetching)}
        onRefresh={() => {
          void projectsQuery.refetch()
          projectServiceQueries.forEach((query) => void query.refetch())
        }}
        primaryActions={
          !embedded && (canStartContainer || canCreateProjects) ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="plus" />}
              onClick={() => {
                if (saveMutation.isPending || containerStartMutation.isPending) return
                if (!writeOutcomeUnknown(saveMutation.error)) saveMutation.reset()
                if (!writeOutcomeUnknown(containerStartMutation.error))
                  containerStartMutation.reset()
                setEditing(null)
                setQuickStartHostId(filters.hostId)
                setContainerSourceKind('image')
                setDeployMode(canStartContainer ? 'single_container' : 'compose')
                setCurrentStep(0)
                setDrawerOpen(true)
              }}
            >
              {localeText(localeCode, '新建容器', 'Create container')}
            </Button>
          ) : undefined
        }
        empty={
          projectsQuery.isError
            ? localeText(localeCode, '数据读取失败，请先重试', 'Read failed; retry first')
            : undefined
        }
        rowKey="key"
        rowClassName={(record: DockerProjectTreeRow) =>
          record.kind === 'project' && isResourceSelected(record.project.id)
            ? 'soha-table-row-inspected'
            : ''
        }
        expandable={{
          expandedRowKeys,
          onExpandedRowsChange: (keys: readonly Key[]) => setExpandedRowKeys(keys.map(String)),
          rowExpandable: (record: DockerProjectTreeRow) => (record.children?.length ?? 0) > 0,
        }}
        enableColumnSelection={!embedded}
        loading={projectsQuery.isLoading || projectServiceQueries.some((query) => query.isLoading)}
        dataSource={treeRows}
        columns={columns}
        onChange={(_pagination, _filters, sorter) => {
          const next = extractTableSort(sorter)
          setFilters((current) =>
            current.sortBy === next.sortBy && current.sortOrder === next.sortOrder
              ? current
              : { ...current, sortBy: next.sortBy, sortOrder: next.sortOrder, page: 1 },
          )
        }}
        pagination={pageTablePagination(page, embedded, setFilters)}
        enableDensity={!embedded}
        showColumnSettings={!embedded}
      />
      <OperationalPlanModal
        confirmText={
          deployPlan
            ? operationActionLabel(deployPlan.action, localeCode)
            : localeText(localeCode, '确认执行', 'Confirm')
        }
        loading={deployMutation.isPending}
        onCancel={() => setDeployPlan(null)}
        onConfirm={() => {
          if (!deployPlan) return
          deployMutation.mutate({
            action: deployPlan.action,
            id: deployPlan.project.id,
            idempotencyKey: deployPlan.idempotencyKey,
          })
        }}
        plan={deployPlan?.plan ?? null}
        title={
          deployPlan
            ? `${operationActionLabel(deployPlan.action, localeCode)}: ${deployPlan.project.name}`
            : ''
        }
      />
      <DockerContainerCreateInspector
        open={drawerOpen}
        editing={editing}
        deployMode={deployMode}
        onDeployModeChange={setDeployMode}
        canStartContainer={canStartContainer}
        canCreateProjects={canCreateProjects}
        currentStep={currentStep}
        onCurrentStepChange={setCurrentStep}
        form={form}
        initialValues={createInitialValues}
        containerSourceKind={containerSourceKind}
        onContainerSourceKindChange={setContainerSourceKind}
        composeSourceKind={composeSourceKind}
        hostOptions={hostOptions}
        onHostChange={applyContainerHostDefaults}
        ownerOptions={ownerOptions}
        teamOptions={teamOptions}
        sourceConnectionOptions={sourceConnectionOptions}
        sourceRepositoryOptions={sourceRepositoryOptions}
        sourceRevisionOptions={sourceRevisionOptions}
        sourceConnectionsLoading={sourceConnectionsQuery.isLoading}
        sourceRepositoriesLoading={sourceRepositoriesQuery.isLoading}
        sourceBranchesLoading={sourceBranchesQuery.isLoading}
        canViewUsers={canViewUsers}
        canViewTeams={canViewTeams}
        canViewSourceControl={canViewSourceControl}
        onSelectRepository={(repositoryId) => {
          const repository = sourceRepositoriesQuery.data?.find((item) => item.id === repositoryId)
          form.setFieldValue('sourceRevision', repository?.defaultBranch)
        }}
        pending={
          deployMode === 'single_container' && !editing
            ? containerStartMutation.isPending
            : saveMutation.isPending
        }
        error={
          deployMode === 'single_container' && !editing
            ? containerStartMutation.error
            : saveMutation.error
        }
        errorTarget={
          deployMode === 'single_container' && !editing
            ? containerStartMutation.variables?.name
            : saveMutation.variables?.name
        }
        onStartContainer={(values) => containerStartMutation.mutate(values)}
        onSaveProject={(values) => saveMutation.mutate(values)}
        onClose={() => {
          setDrawerOpen(false)
          setEditing(null)
          setQuickStartHostId(undefined)
        }}
      />
    </>
  )
}

export function DockerProjectsPage() {
  return (
    <div className="soha-page soha-docker-page">
      <ProjectsTable />
    </div>
  )
}
