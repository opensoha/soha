import { Suspense, lazy, useMemo } from 'react'
import { Button, Empty, Space, Spin, Tabs, Typography } from 'antd'
import { Link, useSearchParams } from 'react-router-dom'
import { useI18n } from '@/i18n'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'

const EnvironmentCatalogPage = lazy(() =>
  import('../environments/catalog-page').then((module) => ({
    default: module.EnvironmentCatalogPage,
  })),
)
const RegistriesPage = lazy(() =>
  import('../registries/page').then((module) => ({ default: module.RegistriesPage })),
)

const { Text } = Typography

const loadingFallback = (
  <div style={{ padding: 48, textAlign: 'center' }}>
    <Spin />
  </div>
)

function StorageGuidance({ english, canOpenSettings }: { english: boolean; canOpenSettings: boolean }) {
  return (
    <Empty
      image={Empty.PRESENTED_IMAGE_SIMPLE}
      description={
        <Space orientation="vertical" size={8}>
          <Text>
            {english ? 'No artifact storage integration is configured yet.' : '当前尚未接入制品对象存储。'}
          </Text>
          <Text type="secondary">
            {english
              ? 'Configure S3-compatible object storage in the system software settings before publishing artifacts.'
              : '发布制品前，请先在系统软件存储设置中配置兼容 S3 的对象存储。'}
          </Text>
        </Space>
      }
    >
      {canOpenSettings ? (
        <Link to="/internal-workbench/software">
          <Button type="primary">{english ? 'Open storage settings' : '前往系统存储设置'}</Button>
        </Link>
      ) : null}
    </Empty>
  )
}

function RunnerGuidance({ english }: { english: boolean }) {
  return (
    <Empty
      image={Empty.PRESENTED_IMAGE_SIMPLE}
      description={
        <Space orientation="vertical" size={8}>
          <Text>{english ? 'Runner pool management is not connected yet.' : '运行器池管理暂未接入。'}</Text>
          <Text type="secondary">
            {english
              ? 'Workflows currently use the platform built-in runner. Dedicated runner pools require administrator provisioning.'
              : '当前工作流使用平台内置运行器；独立运行器池需由管理员完成接入后展示。'}
          </Text>
        </Space>
      }
    />
  )
}

export function InfrastructureHub() {
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data
  const canViewEnvironments = hasPermission(snapshot, 'delivery.application-environments.view')
  const canViewRegistries = hasPermission(snapshot, 'delivery.registries.view')
  const canOpenStorageSettings = hasPermission(snapshot, 'software.package.view')
  const [searchParams, setSearchParams] = useSearchParams()

  const tabs = useMemo(
    () => [
      {
        key: 'environments' as const,
        label: english ? 'Environments' : '环境目录',
        visible: canViewEnvironments,
        render: () => <EnvironmentCatalogPage />,
      },
      {
        key: 'registries' as const,
        label: english ? 'Registries' : '镜像仓库',
        visible: canViewRegistries,
        render: () => <RegistriesPage />,
      },
      {
        key: 'storage' as const,
        label: english ? 'Artifact Storage' : '制品存储',
        visible: canViewEnvironments || canViewRegistries,
        render: () => <StorageGuidance english={english} canOpenSettings={canOpenStorageSettings} />,
      },
      {
        key: 'runners' as const,
        label: english ? 'Runner Pools' : '运行器池',
        visible: canViewEnvironments || canViewRegistries,
        render: () => <RunnerGuidance english={english} />,
      },
    ],
    [canOpenStorageSettings, canViewEnvironments, canViewRegistries, english],
  )

  const visibleTabs = tabs.filter((tab) => tab.visible)
  const requestedView = searchParams.get('view')?.trim()
  const activeTab =
    visibleTabs.find((tab) => tab.key === requestedView) ?? visibleTabs[0] ?? undefined

  const changeView = (key: string) => {
    const next = new URLSearchParams(searchParams)
    if (visibleTabs[0]?.key === key) {
      next.delete('view')
    } else {
      next.set('view', key)
    }
    setSearchParams(next, { replace: true })
  }

  if (permissionQuery.isLoading) {
    return loadingFallback
  }

  if (!activeTab) {
    return (
      <Empty
        image={Empty.PRESENTED_IMAGE_SIMPLE}
        description={english ? 'No infrastructure permissions yet' : '当前没有可访问的基础设施能力'}
      />
    )
  }

  return (
    <Tabs
      activeKey={activeTab.key}
      className="soha-resource-tabs"
      destroyOnHidden
      onChange={changeView}
      items={visibleTabs.map((tab) => ({
        key: tab.key,
        label: tab.label,
        children: <Suspense fallback={loadingFallback}>{tab.render()}</Suspense>,
      }))}
    />
  )
}
