import { lazy, Suspense, useState } from 'react'
import { Button, Card, Dropdown, Pagination, Space, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import {
  ManagementIconButton,
  ManagementState,
} from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { applicationWorkspacePath } from '../applications/workspace-navigation'
import { deliveryQueries } from '../queries'
import { TemplateSourcesButton } from '../template-sources/entry'
import type {
  DeliveryWorkflowDefinition,
  DeliveryBatchTemplateDefinition,
  WorkflowCatalogEntry,
} from '../types'
import { deliveryModeLabels } from '../batches/model'
import { definitionHistoryPath, ExecutionTrend } from './execution-trend'
import './styles.css'

const DeliveryBatchEditor = lazy(() =>
  import('../batches/editor').then((module) => ({ default: module.DeliveryBatchEditor })),
)
const ImportDialog = lazy(() =>
  import('../documents/import-dialog').then((module) => ({
    default: module.DeliveryDocumentImportDialog,
  })),
)

function definitionPath(card: WorkflowCatalogEntry, run = false) {
  const scope = card.scopes[0]
  const path = applicationWorkspacePath(
    scope.applicationId,
    card.sourceKind === 'build_source' && !run ? 'application' : 'delivery',
    scope.applicationEnvironmentId,
  )
  return card.sourceKind === 'build_source'
    ? path + '&buildSourceId=' + encodeURIComponent(card.sourceId)
    : path
}

export function WorkflowCatalog() {
  const [urlSearch, setURLSearch] = useSearchParams()
  const navigate = useNavigate()
  const english = useI18n().localeCode === 'en_US'
  const permissionQuery = usePermissionSnapshot()
  const permissions = permissionQuery.data?.data
  const canViewWorkflows = hasPermission(permissions, 'delivery.workflows.view')
  const canViewBuilds = hasPermission(permissions, 'delivery.applications.view')
  const canBuild = canViewBuilds && hasPermission(permissions, 'delivery.builds.trigger')
  const canManage = canViewWorkflows && hasPermission(permissions, 'delivery.workflows.trigger')
  const canView = canViewBuilds || canViewWorkflows
  const [importing, setImporting] = useState(false)
  const [selectingTargets, setSelectingTargets] = useState(false)
  const applicationId = urlSearch.get('applicationId') || undefined
  const environmentId = urlSearch.get('environmentId') || undefined
  const search = urlSearch.get('search') || ''
  const requestedPage = Number(urlSearch.get('page'))
  const page = Number.isSafeInteger(requestedPage) && requestedPage > 0 ? requestedPage : 1

  const updateSearch = (values: Record<string, string | undefined>, resetPage = true) =>
    setURLSearch(
      (current) => {
        const next = new URLSearchParams(current)
        if (resetPage) {
          next.delete('page')
          next.delete('cursor')
          next.delete('item')
        }
        for (const [key, value] of Object.entries(values)) {
          if (value) next.set(key, value)
          else next.delete(key)
        }
        return next
      },
      { replace: true },
    )

  const editId = urlSearch.get('workflowId') || ''
  const requestedWorkflow = useQuery(
    deliveryQueries.deliveryWorkflows.detail(editId, canViewWorkflows && Boolean(editId)),
  )
  const catalog = useQuery(
    deliveryQueries.workflowCatalog(
      { applicationId, environmentId, search, offset: (page - 1) * 12, limit: 12 },
      canView,
    ),
  )
  const catalogData = readableQueryData(catalog)

  const newWorkflow = () =>
    updateSearch(
      {
        create: 'workflow',
        workflowId: undefined,
        templateId: undefined,
        templateVersion: undefined,
      },
      false,
    )

  const requestedTemplateId = urlSearch.get('templateId') ?? ''
  const requestedVersion = Number(urlSearch.get('templateVersion'))
  const creating = urlSearch.get('create') === 'workflow'
  const creatingFromTemplate = creating && Boolean(requestedTemplateId)
  const validVersion = Number.isSafeInteger(requestedVersion) && requestedVersion > 0
  const templateHead = useQuery(
    deliveryQueries.workflowTemplates.detail(
      requestedTemplateId,
      canManage && creatingFromTemplate,
    ),
  )
  const requestedTemplate = useQuery(
    deliveryQueries.workflowTemplates.version(
      requestedTemplateId,
      validVersion ? requestedVersion : 0,
      canManage && creatingFromTemplate && validVersion,
    ),
  )
  const invalidTemplate =
    creatingFromTemplate &&
    (!validVersion ||
      templateHead.data?.publicationState === 'deprecated' ||
      templateHead.data?.enabled === false ||
      (requestedTemplate.data && requestedTemplate.data.definition?.mode !== 'delivery_batch'))
  const recipe = requestedTemplate.data?.definition as DeliveryBatchTemplateDefinition | undefined
  const initialDefinition: DeliveryWorkflowDefinition | undefined =
    recipe && !invalidTemplate
      ? {
          name: requestedTemplate.data!.name,
          workflowTemplateId: requestedTemplateId,
          workflowTemplateVersion: requestedVersion,
          mode: recipe.executionMode,
          stopOnFailure: recipe.stopOnFailure,
          maxConcurrency: recipe.maxConcurrency,
          targets: [],
        }
      : undefined
  const editor =
    requestedWorkflow.data && editId
      ? { workflow: requestedWorkflow.data, initialDefinition: undefined }
      : creating &&
          (!creatingFromTemplate || (initialDefinition && templateHead.data)) &&
          !invalidTemplate
        ? { workflow: undefined, initialDefinition }
        : undefined
  const closeEditor = () => {
    updateSearch(
      {
        workflowId: undefined,
        create: undefined,
        templateId: undefined,
        templateVersion: undefined,
      },
      false,
    )
    void catalog.refetch()
  }
  const openDefinition = (card: WorkflowCatalogEntry, run: boolean) => {
    if (card.sourceKind !== 'delivery_workflow') {
      navigate(
        definitionPath(card, run) +
          (run ? '&launch=' + (card.sourceKind === 'build_source' ? 'build' : 'workflow') : ''),
      )
      return
    }
    updateSearch({ workflowId: card.sourceId, create: undefined }, false)
  }

  if (permissionQuery.isLoading) return <ManagementState kind="loading" />
  if (permissionQuery.isError)
    return (
      <ManagementState
        kind="error"
        title={english ? 'Permissions unavailable' : '权限加载失败'}
        actions={
          <Button onClick={() => void permissionQuery.refetch()}>
            {english ? 'Retry' : '重试'}
          </Button>
        }
      />
    )
  if (!canView) return <ManagementState compact kind="no-permission" />

  const searchLabel = english ? 'Search workflow or service' : '搜索工作流或服务'

  return (
    <section
      aria-label={english ? 'Workflows' : '工作流'}
      className="soha-page soha-workflow-catalog"
    >
      {invalidTemplate ? (
        <ManagementState compact kind="error" title="模板版本不可用于创建工作流" />
      ) : null}
      {requestedTemplate.isError || templateHead.isError ? (
        <ManagementState
          compact
          kind="error"
          title="流程模板版本读取失败"
          actions={
            <Button
              onClick={() => {
                void requestedTemplate.refetch()
                void templateHead.refetch()
              }}
            >
              重试
            </Button>
          }
        />
      ) : null}
      {editId && requestedWorkflow.isError ? (
        <ManagementState
          compact
          kind="error"
          title={english ? 'Failed to load workflow' : '工作流读取失败'}
          actions={
            <Space>
              <Button onClick={() => void requestedWorkflow.refetch()}>
                {english ? 'Retry' : '重试'}
              </Button>
              <Button onClick={closeEditor}>{english ? 'Close' : '关闭'}</Button>
            </Space>
          }
        />
      ) : editId && requestedWorkflow.isPending ? (
        <ManagementState compact kind="loading" />
      ) : null}

      <WorkbenchListToolbar
        search={{
          value: search,
          onChange: (value) => updateSearch({ search: value || undefined }),
          placeholder: searchLabel,
          ariaLabel: searchLabel,
        }}
        summary={
          catalogData
            ? english
              ? `${catalogData.total} workflows`
              : `共 ${catalogData.total} 条`
            : undefined
        }
        onRefresh={() => void catalog.refetch()}
        refreshing={catalog.isFetching}
        refreshLabel={english ? 'Refresh workflows' : '刷新工作流'}
        actions={
          canManage ? (
            <>
              <TemplateSourcesButton iconOnly />
              <Dropdown
                menu={{
                  items: [
                    {
                      key: 'import',
                      icon: <AnimatedIcon name="import" />,
                      label: english ? 'Import file' : '导入文件',
                    },
                    {
                      key: 'new',
                      icon: <AnimatedIcon name="plus" />,
                      label: english ? 'New workflow' : '新建工作流',
                    },
                  ],
                  onClick: ({ key }) => {
                    if (key === 'import') setImporting(true)
                    else newWorkflow()
                  },
                }}
                trigger={['click']}
              >
                <Button icon={<AnimatedIcon name="more-horizontal" />}>
                  {english ? 'Manage workflows' : '工作流管理'}
                </Button>
              </Dropdown>
              <Button
                type="primary"
                icon={<AnimatedIcon name="play-circle" />}
                onClick={() => setSelectingTargets(true)}
              >
                {english ? 'Select services to run' : '选择服务执行'}
              </Button>
            </>
          ) : null
        }
      />

      <ReadFeedback query={catalog} label={english ? 'Workflow definitions' : '工作流定义'} />
      {catalog.isPending ? (
        <ManagementState
          compact
          kind="loading"
          title={english ? 'Loading workflows' : '正在读取工作流'}
        />
      ) : null}
      {applicationId || environmentId ? (
        <Button
          className="soha-workflow-catalog__clear-scope"
          onClick={() =>
            updateSearch({
              applicationId: undefined,
              environmentId: undefined,
            })
          }
        >
          {english ? 'Clear linked scope' : '清除链接范围'}
        </Button>
      ) : null}
      <div className="soha-workflow-catalog__list" role="list">
        {catalogData?.items.map((card) => {
          const build = card.sourceKind === 'build_source'
          const appNames = [...new Set(card.scopes.map((scope) => scope.applicationName))].join(
            '、',
          )
          const envNames = [
            ...new Set(card.scopes.map((scope) => scope.environmentName).filter(Boolean)),
          ].join(' / ')
          const context =
            card.sourceKind === 'delivery_workflow'
              ? [
                  envNames,
                  deliveryModeLabels[card.context as keyof typeof deliveryModeLabels] ||
                    card.context,
                ]
                  .filter(Boolean)
                  .join(' · ')
              : build
                ? card.context
                : envNames || card.context
          const subtitle = [appNames, context].filter(Boolean).join(' · ')
          const canRun = build
            ? canBuild
            : canManage && (card.sourceKind === 'delivery_workflow' || canBuild)
          return (
            <Card
              size="small"
              key={card.id}
              role="listitem"
              className="soha-workflow-definition"
            >
              <div className="soha-workflow-definition__identity">
                <div className="soha-workflow-catalog__card-heading">
                  <strong title={card.name}>{card.name}</strong>
                  {build || !card.enabled ? (
                    <div className="soha-workflow-catalog__card-tags">
                      {build ? <MetadataTag label={english ? 'Build only' : '仅构建'} /> : null}
                      {!card.enabled ? <StatusTag value="disabled" /> : null}
                    </div>
                  ) : null}
                </div>
                <Typography.Text
                  type="secondary"
                  className="soha-workflow-definition__meta"
                  title={subtitle}
                >
                  {subtitle}
                </Typography.Text>
              </div>
              <div className="soha-workflow-definition__footer">
                <ExecutionTrend card={card} />
                <div className="soha-workflow-catalog__card-actions">
                  <Space size={6}>
                    <ManagementIconButton
                      size="small"
                      aria-label={english ? 'View history' : '查看记录'}
                      tooltip={english ? 'View history' : '查看记录'}
                      icon={<AnimatedIcon name="history" />}
                      onClick={() => navigate(definitionHistoryPath(card))}
                    />
                    <ManagementIconButton
                      size="small"
                      aria-label={english ? 'Configure' : '配置'}
                      tooltip={english ? 'Configure' : '配置'}
                      icon={<AnimatedIcon name="settings" />}
                      loading={editId === card.sourceId && requestedWorkflow.isFetching}
                      onClick={() => openDefinition(card, false)}
                    />
                    {canRun && card.enabled ? (
                      <Button
                        size="small"
                        type="primary"
                        icon={<AnimatedIcon name="play-circle" />}
                        loading={editId === card.sourceId && requestedWorkflow.isFetching}
                        onClick={() => void openDefinition(card, true)}
                      >
                        {english ? 'Run' : '运行'}
                      </Button>
                    ) : null}
                  </Space>
                </div>
              </div>
            </Card>
          )
        })}
      </div>
      {catalogData && !catalogData.items.length && !catalog.isError ? (
        <ManagementState
          compact
          kind="not-configured"
          title={english ? 'No matching workflows' : '暂无匹配的工作流'}
          actions={
            search ? (
              <Button onClick={() => updateSearch({ search: undefined })}>
                {english ? 'Clear search' : '清除搜索'}
              </Button>
            ) : canManage ? (
              <Button onClick={newWorkflow}>{english ? 'New workflow' : '新建工作流'}</Button>
            ) : undefined
          }
        />
      ) : null}
      {catalogData && catalogData.total > 12 ? (
        <Pagination
          current={page}
          total={catalogData.total}
          pageSize={12}
          showSizeChanger={false}
          onChange={(value) =>
            updateSearch({ page: value > 1 ? String(value) : undefined }, false)
          }
        />
      ) : null}

      {importing ? (
        <Suspense fallback={<ManagementState compact kind="loading" />}>
          <ImportDialog
            onClose={() => setImporting(false)}
            onImported={() => {
              void catalog.refetch()
            }}
          />
        </Suspense>
      ) : null}
      {selectingTargets && canManage ? (
        <Suspense fallback={<ManagementState compact kind="loading" />}>
          <DeliveryBatchEditor selectTargets onClose={() => setSelectingTargets(false)} />
        </Suspense>
      ) : null}
      {editor ? (
        <Suspense fallback={<ManagementState compact kind="loading" />}>
          <DeliveryBatchEditor
            key={editor.workflow?.id || `${requestedTemplateId}/${requestedVersion}`}
            workflow={editor.workflow}
            initialDefinition={editor.initialDefinition}
            onSaved={(workflow) =>
              updateSearch(
                {
                  workflowId: workflow.id,
                  create: undefined,
                  templateId: undefined,
                  templateVersion: undefined,
                },
                false,
              )
            }
            onClose={closeEditor}
          />
        </Suspense>
      ) : null}
    </section>
  )
}
