import { viewportModalStyle } from '@/components/modal-styles'
import { MutationFeedback, ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { readableQueryData, writeOutcomeUnknown } from '@/utils/query-feedback'
import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { App, Button, Descriptions, Form, Input, Modal, Select, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import type { TableColumnsType } from 'antd'
import { ManagementState, useManagementTextFilter } from '@/components/management-list'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { tableColumnPresets } from '@/utils/table-columns'
import { useI18n } from '@/i18n'
import { AccessManagementTablePage } from '../shared/management-page'
import { renderCompactMappedTags } from '../shared/compact-mapped-tags'
import { accessMutations, invalidateAccessRoles } from '../shared/mutations'
import { accessQueries } from '../shared/queries'
import type { AccessRole } from '../shared/types'
import { useAccessResourceCrud } from '../shared/use-resource-crud'
import { AccessMutationFooter, accessMutationModalStyles } from '../shared/mutation-footer'
import {
  localizePermissionDefinitions,
  normalizePermissionKeys,
  normalizeRolePermissionKeys,
} from './permission-model'
import { RolePermissionBrowser } from './permission-browser'
import '../shared/styles.css'

const { Text } = Typography
type ColumnProps<T> = TableColumnsType<T>[number]

export function AccessRolesPage() {
  const { modal } = App.useApp()
  const { localeCode, t } = useI18n()
  const permissionSnapshotQuery = usePermissionSnapshot()
  const snapshot = permissionSnapshotQuery.data?.data
  const canViewRoles = hasPermission(snapshot, 'access.roles.view')
  const canCreateRoles = hasPermission(snapshot, 'access.roles.create')
  const canUpdateRoles = hasPermission(snapshot, 'access.roles.update')
  const canDeleteRoles = hasPermission(snapshot, 'access.roles.delete')
  const permissionCatalogQuery = useQuery(accessQueries.permissionCatalog(canViewRoles))
  const permissionDefinitions = useMemo(
    () =>
      localizePermissionDefinitions(
        readableQueryData(permissionCatalogQuery)?.permissions ?? [],
        localeCode,
        t,
      ),
    [localeCode, permissionCatalogQuery.data?.permissions, t, permissionCatalogQuery.error],
  )
  const permissionLabelMap = Object.fromEntries(
    permissionDefinitions.map((permission) => [permission.key, permission.displayName]),
  )
  const [form] = Form.useForm<Record<string, unknown>>()
  const crud = useAccessResourceCrud({
    query: accessQueries.roles(canViewRoles),
    create: accessMutations.roles.create(),
    update: accessMutations.roles.update(),
    delete: accessMutations.roles.delete(),
    invalidate: invalidateAccessRoles,
  })
  const [searchKeyword, setSearchKeyword] = useState('')
  const [inspectedRole, setInspectedRole] = useState<AccessRole | null>(null)
  const columns: ColumnProps<AccessRole>[] = [
    {
      title: t('access.roles.column.name', '角色名称'),
      dataIndex: 'name',
      width: 128,
      render: (value: string, record: AccessRole) => (
        <Button
          type="link"
          style={{ padding: 0, height: 'auto', fontWeight: 600 }}
          onClick={() => setInspectedRole(record)}
        >
          {value}
        </Button>
      ),
    },
    {
      title: t('access.roles.column.scope', '范围'),
      dataIndex: 'scope',
      width: 88,
      render: (value: string) => value || 'custom',
    },
    {
      title: t('access.roles.column.permissions', '精确权限'),
      dataIndex: 'permissionKeys',
      width: 320,
      render: (values?: string[]) =>
        renderCompactMappedTags(
          normalizePermissionKeys(values),
          permissionLabelMap,
          t('access.roles.unconfigured', '未配置'),
          1,
          t('access.roles.permissionKey', '权限键'),
        ),
    },
    { title: t('access.roles.column.users', '绑定用户'), dataIndex: 'userCount', width: 88 },
    {
      ...tableColumnPresets.action,
      title: t('common.actions', '操作'),
      key: 'actions',
      render: (_: unknown, record: AccessRole) => (
        <TableRowActionMenu
          targetLabel={record.name}
          items={[
            ...(canUpdateRoles
              ? [
                  {
                    key: 'edit',
                    label: t('common.edit', '编辑'),
                    icon: <AnimatedIcon name="pencil" />,
                    disabled: crud.saveBlocked && crud.editing?.id !== record.id,
                    onClick: () => crud.openEdit(record),
                  },
                ]
              : []),
            ...(canDeleteRoles
              ? [
                  { type: 'divider' as const },
                  {
                    key: 'delete',
                    label: t('common.delete', '删除'),
                    icon: <AnimatedIcon name="trash-2" />,
                    danger: true,
                    disabled: crud.deleteBlocked,
                    onClick: () => {
                      modal.confirm({
                        title: `${t('access.roles.confirmDelete', '确认删除？')} ${record.name}`,
                        okText: t('common.delete', '删除'),
                        cancelText: t('common.cancel', '取消'),
                        okButtonProps: { danger: true, disabled: crud.deleteBlocked },
                        onOk: () => {
                          crud.deleteRecord(record.id)
                        },
                      })
                    },
                  },
                ]
              : []),
          ]}
        />
      ),
    },
  ]
  const filteredRoles = useManagementTextFilter(crud.data, searchKeyword, (item) => [
    item.name,
    item.scope,
    ...(item.permissionKeys ?? []),
  ])

  if (!canViewRoles) {
    return (
      <div className="soha-page">
        <ManagementState
          kind="no-permission"
          description={t('access.roles.noPermission', '当前账号没有角色管理权限。')}
        />
      </div>
    )
  }

  return (
    <AccessManagementTablePage<AccessRole>
      resourceName={t('access.roles.resourceName', '角色')}
      columns={columns}
      createAction={
        canCreateRoles ? (
          <Button
            aria-label={crud.saveBlocked ? '查看待核对草稿' : '添加角色'}
            disabled={readableQueryData(crud.query) === undefined}
            size="small"
            icon={<AnimatedIcon name="plus" />}
            type="primary"
            onClick={crud.openCreate}
          >
            {crud.saveBlocked
              ? t('access.reviewDraft', '查看待核对草稿')
              : t('access.roles.add', '添加角色')}
          </Button>
        ) : null
      }
      error={crud.query.error}
      hasReadData={crud.query.data !== undefined}
      dataSource={filteredRoles}
      rowKey="id"
      loading={crud.isLoading}
      refreshing={crud.isFetching}
      onRefresh={() => crud.refetch()}
      placeholder={t('access.roles.search', '搜索角色、范围或权限键')}
      searchKeyword={searchKeyword}
      setSearchKeyword={setSearchKeyword}
    >
      <ReadFeedback query={permissionCatalogQuery} label="权限目录" />
      <MutationFeedback
        operations={[
          {
            mutation: crud.createMutation,
            label: '创建角色',
            target: String(crud.createMutation.variables?.name ?? ''),
            receipt: { message: '角色已创建' },
          },
          {
            mutation: crud.updateMutation,
            label: '更新角色',
            target: String(
              crud.updateMutation.variables?.values.name ?? crud.updateMutation.variables?.id ?? '',
            ),
            receipt: { message: '角色已更新' },
          },
          {
            mutation: crud.deleteMutation,
            label: '删除角色',
            target: crud.deleteMutation.variables,
            receipt: { message: '角色已删除' },
          },
        ]}
      />
      {writeOutcomeUnknown(crud.deleteMutation.error) ? (
        <Button size="small" onClick={() => void crud.refetch()}>
          重读角色记录（不会重发删除）
        </Button>
      ) : null}
      <Modal
        title={
          crud.editing
            ? `${t('access.roles.edit', '编辑角色')}: ${crud.editing.name}`
            : t('access.roles.add', '添加角色')
        }
        open={crud.modalVisible && readableQueryData(crud.query) !== undefined}
        onCancel={crud.closeModal}
        onOk={async () => {
          try {
            await form.validateFields()
            const values = form.getFieldsValue(true)
            crud.handleSubmit({
              name: String(values.name ?? '').trim(),
              scope: String(values.scope ?? 'custom'),
              permissionKeys: normalizeRolePermissionKeys(values.permissionKeys),
            })
          } catch {
            return
          }
        }}
        okText={crud.editing ? t('common.update', '更新') : t('common.create', '创建')}
        cancelText={t('common.cancel', '取消')}
        confirmLoading={crud.isSaving}
        okButtonProps={{
          'aria-label': crud.editing ? t('common.update', '更新') : t('common.create', '创建'),
          disabled:
            crud.saveBlocked ||
            crud.query.isError ||
            permissionCatalogQuery.isPending ||
            permissionCatalogQuery.isError,
        }}
        cancelButtonProps={{ disabled: crud.isSaving, 'aria-label': '取消' }}
        closable={{ disabled: crud.isSaving }}
        keyboard={!crud.isSaving}
        styles={accessMutationModalStyles}
        footer={(buttons) => (
          <AccessMutationFooter
            error={crud.saveError}
            saving={crud.isSaving}
            target={crud.editing?.name ?? String(crud.createMutation.variables?.name ?? '')}
            onCheck={() => void crud.refetch()}
          >
            {buttons}
          </AccessMutationFooter>
        )}
        style={viewportModalStyle}
        width={1000}
        destroyOnHidden={!crud.saveBlocked}
        mask={{ closable: false }}
      >
        <ReadFeedback query={crud.query} label="角色列表" />
        <Form
          form={form}
          disabled={crud.isSaving || crud.saveBlocked || crud.query.isError}
          key={crud.editing?.id ?? 'create-role'}
          layout="vertical"
          initialValues={
            crud.editing
              ? {
                  name: crud.editing.name,
                  scope: crud.editing.scope || 'custom',
                  permissionKeys: normalizeRolePermissionKeys(crud.editing.permissionKeys),
                }
              : { scope: 'custom', permissionKeys: [] }
          }
        >
          <Form.Item
            name="name"
            label={t('access.roles.form.name', '角色名称')}
            rules={[
              { required: true, message: t('access.roles.form.nameRequired', '请输入角色名称') },
            ]}
          >
            <Input />
          </Form.Item>
          <Form.Item name="scope" label={t('access.roles.form.scope', '角色范围')}>
            <Select
              options={[
                { value: 'system', label: t('access.roles.scope.system', '系统角色') },
                { value: 'custom', label: t('access.roles.scope.custom', '自定义角色') },
              ]}
            />
          </Form.Item>
          <Form.Item label={t('access.roles.form.permissions', '角色权限')}>
            <Form.Item
              noStyle
              shouldUpdate={(prev, next) => prev.permissionKeys !== next.permissionKeys}
            >
              {({ getFieldValue, setFieldsValue }) => {
                const permissionKeys = normalizeRolePermissionKeys(getFieldValue('permissionKeys'))
                return (
                  <RolePermissionBrowser
                    definitions={permissionDefinitions}
                    error={permissionCatalogQuery.error}
                    loading={permissionCatalogQuery.isLoading}
                    permissionKeys={permissionKeys}
                    onRetry={() => permissionCatalogQuery.refetch()}
                    onChange={(nextPermissionKeys) =>
                      setFieldsValue({
                        permissionKeys: normalizeRolePermissionKeys(nextPermissionKeys),
                      })
                    }
                  />
                )
              }}
            </Form.Item>
          </Form.Item>
        </Form>
      </Modal>
      <SplitInspector
        open={Boolean(inspectedRole)}
        width={400}
        destroyOnHidden
        dataTestId="access-role-inspector"
        ariaLabel={inspectedRole ? `角色详情 · ${inspectedRole.name}` : '角色详情'}
        title={inspectedRole ? `角色详情 · ${inspectedRole.name}` : '角色详情'}
        onClose={() => setInspectedRole(null)}
        extra={
          inspectedRole && canUpdateRoles ? (
            <Button
              size="small"
              disabled={crud.saveBlocked && crud.editing?.id !== inspectedRole.id}
              onClick={() => {
                setInspectedRole(null)
                crud.openEdit(inspectedRole)
              }}
            >
              {t('common.edit', '编辑')}
            </Button>
          ) : undefined
        }
      >
        {inspectedRole ? (
          <Descriptions
            bordered
            size="small"
            column={1}
            items={[
              {
                key: 'id',
                label: '角色 ID',
                children: <Text copyable>{inspectedRole.id}</Text>,
              },
              {
                key: 'name',
                label: t('access.roles.column.name', '角色名称'),
                children: inspectedRole.name || '-',
              },
              {
                key: 'scope',
                label: t('access.roles.column.scope', '范围'),
                children: inspectedRole.scope || 'custom',
              },
              {
                key: 'userCount',
                label: t('access.roles.column.users', '绑定用户'),
                children: String(inspectedRole.userCount ?? 0),
              },
              {
                key: 'permissionKeys',
                label: t('access.roles.column.permissions', '精确权限'),
                children: renderCompactMappedTags(
                  normalizePermissionKeys(inspectedRole.permissionKeys),
                  permissionLabelMap,
                  t('access.roles.unconfigured', '未配置'),
                  6,
                  t('access.roles.column.permissions', '精确权限'),
                  'blue',
                ),
              },
            ]}
          />
        ) : null}
      </SplitInspector>
    </AccessManagementTablePage>
  )
}
