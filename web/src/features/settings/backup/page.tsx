import { ContextFeedback } from '@/components/context-feedback'
import { ManagementDataPage } from '@/components/management-data-page'
import {
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementQueryField,
  ManagementState,
  ManagementTableToolbar,
} from '@/components/management-list'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { localeText, useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { tableColumnPresets } from '@/utils/table-columns'
import { AnimatedIcon } from '@/components/animated-icon'
import type {
  ControlPlaneBackupConfig,
  ControlPlaneBackupConfigInput,
  ControlPlaneBackupConfigTestInput,
  ControlPlaneBackupRecord,
  ControlPlaneBackupStatus,
  ControlPlaneBackupTriggerType,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import {
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd'
import { useEffect, useMemo, useState } from 'react'
import { SettingsAdminTable } from '../shared/components'
import { controlPlaneBackupMutations } from './mutations'
import { CONTROL_PLANE_BACKUP_RECORD_LIMIT, controlPlaneBackupQueries } from './queries'
import './page.css'

const { Text } = Typography

interface ConfigFormValues {
  enabled: boolean
  scheduleEnabled: boolean
  intervalHours: number
  retentionCount: number
  endpoint: string
  bucket: string
  prefix: string
  region: string
  forcePathStyle: boolean
  accessKeyId?: string
  secretAccessKey?: string
  encryptionPassphrase?: string
}

type RestoreMode = 'dryRun' | 'execute'

function trimmed(value?: string) {
  const result = value?.trim()
  return result ? result : undefined
}

function defaultConfigValues(config?: ControlPlaneBackupConfig): Partial<ConfigFormValues> {
  if (!config) return { forcePathStyle: true }
  return {
    enabled: config.enabled,
    scheduleEnabled: config.scheduleEnabled,
    intervalHours: config.intervalHours,
    retentionCount: config.retentionCount,
    endpoint: config.endpoint,
    bucket: config.bucket,
    prefix: config.prefix,
    region: config.region,
    forcePathStyle: config.forcePathStyle,
    accessKeyId: undefined,
    secretAccessKey: undefined,
    encryptionPassphrase: undefined,
  }
}

function configInput(values: ConfigFormValues): ControlPlaneBackupConfigInput {
  return {
    enabled: Boolean(values.enabled),
    scheduleEnabled: Boolean(values.scheduleEnabled),
    intervalHours: Number(values.intervalHours),
    retentionCount: Number(values.retentionCount),
    endpoint: values.endpoint.trim(),
    bucket: values.bucket.trim(),
    prefix: values.prefix?.trim() ?? '',
    region: values.region?.trim() ?? '',
    forcePathStyle: Boolean(values.forcePathStyle),
    accessKeyId: trimmed(values.accessKeyId),
    secretAccessKey: trimmed(values.secretAccessKey),
    encryptionPassphrase: trimmed(values.encryptionPassphrase),
  }
}

function testInput(values: ConfigFormValues): ControlPlaneBackupConfigTestInput {
  return {
    endpoint: trimmed(values.endpoint),
    bucket: trimmed(values.bucket),
    prefix: trimmed(values.prefix),
    region: trimmed(values.region),
    forcePathStyle: Boolean(values.forcePathStyle),
    accessKeyId: trimmed(values.accessKeyId),
    secretAccessKey: trimmed(values.secretAccessKey),
    encryptionPassphrase: trimmed(values.encryptionPassphrase),
  }
}

function formatBytes(value: number) {
  if (!Number.isFinite(value) || value < 0) return '-'
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  if (value < 1024 * 1024 * 1024) return `${(value / (1024 * 1024)).toFixed(1)} MB`
  return `${(value / (1024 * 1024 * 1024)).toFixed(2)} GB`
}

const TRIGGER_TEXT: Record<ControlPlaneBackupTriggerType, [string, string]> = {
  manual: ['手动', 'Manual'],
  scheduled: ['定时', 'Scheduled'],
  pre_restore: ['恢复前快照', 'Pre-restore'],
}

const STATUS_TEXT: Record<ControlPlaneBackupStatus, [string, string]> = {
  running: ['进行中', 'Running'],
  succeeded: ['成功', 'Succeeded'],
  failed: ['失败', 'Failed'],
  restored: ['已恢复', 'Restored'],
}

function connectionTestSummary(
  result: {
    reachable: boolean
    bucketAccessible: boolean
    writeVerified: boolean
    encryptionReady: boolean
  },
  zh: boolean,
) {
  const parts = [
    [result.reachable, '端点可达', 'endpoint reachable'],
    [result.bucketAccessible, '存储桶可访问', 'bucket accessible'],
    [result.writeVerified, '写入验证通过', 'write verified'],
    [result.encryptionReady, '加密材料就绪', 'encryption ready'],
  ] as const
  return parts
    .map(([passed, chinese, english]) => `${passed ? '✓' : '✕'} ${zh ? chinese : english}`)
    .join(' · ')
}

export function ControlPlaneBackupSettingsPage() {
  const { localeCode } = useI18n()
  const queryClient = useQueryClient()
  const [form] = Form.useForm<ConfigFormValues>()
  const permissionQuery = usePermissionSnapshot()
  const snapshot = readableQueryData(permissionQuery)?.data
  const canView = hasPermission(snapshot, 'settings.backup.view')
  const canManage = hasPermission(snapshot, 'settings.backup.manage')
  const configQuery = useQuery(controlPlaneBackupQueries.config(canView))
  const recordsQuery = useQuery(controlPlaneBackupQueries.records(canView))
  const config = readableQueryData(configQuery)
  const records = readableQueryData(recordsQuery) ?? []
  const recordLimitReached = records.length >= CONTROL_PLANE_BACKUP_RECORD_LIMIT

  const [keyword, setKeyword] = useState('')
  const [triggerFilter, setTriggerFilter] = useState<ControlPlaneBackupTriggerType | ''>('')
  const [statusFilter, setStatusFilter] = useState<ControlPlaneBackupStatus | ''>('')
  const [configOpen, setConfigOpen] = useState(false)
  const [createOpen, setCreateOpen] = useState(false)
  const [createNote, setCreateNote] = useState('')
  const [restoreTarget, setRestoreTarget] = useState<ControlPlaneBackupRecord | null>(null)
  const [restoreMode, setRestoreMode] = useState<RestoreMode>('dryRun')
  const [confirmation, setConfirmation] = useState('')

  const saveMutation = useOperationMutation(controlPlaneBackupMutations.saveConfig(queryClient), {
    label: ['保存控制面备份配置', 'Save control-plane backup configuration'],
    target: () => localeText(localeCode, '备份目标与加密配置', 'backup destination and encryption'),
  })
  const testMutation = useOperationMutation(controlPlaneBackupMutations.testConfig(), {
    label: ['测试控制面备份连接', 'Test control-plane backup connection'],
    target: () => localeText(localeCode, 'S3 / MinIO 与加密配置', 'S3 / MinIO and encryption'),
    readOnly: true,
  })
  const createMutation = useOperationMutation(controlPlaneBackupMutations.create(queryClient), {
    label: ['创建控制面加密备份', 'Create encrypted control-plane backup'],
    target: (input) =>
      input.note?.trim() || localeText(localeCode, '手动加密备份', 'manual encrypted backup'),
  })
  const restoreMutation = useOperationMutation(controlPlaneBackupMutations.restore(queryClient), {
    label: ['控制面备份恢复', 'Control-plane backup restore'],
    target: ({ backupId, input }) =>
      `${backupId} · ${input.dryRun ? localeText(localeCode, '恢复演练', 'dry run') : localeText(localeCode, '执行恢复', 'execute restore')}`,
  })

  useEffect(() => {
    if (configOpen) {
      form.setFieldsValue(defaultConfigValues(config))
    }
  }, [config, configOpen, form])

  const filteredRecords = useMemo(() => {
    const normalized = keyword.trim().toLowerCase()
    return records.filter((record) => {
      if (triggerFilter && record.triggerType !== triggerFilter) return false
      if (statusFilter && record.status !== statusFilter) return false
      if (!normalized) return true
      return [record.id, record.note, record.objectKey, record.keyFingerprint].some((field) =>
        String(field || '')
          .toLowerCase()
          .includes(normalized),
      )
    })
  }, [keyword, records, statusFilter, triggerFilter])

  const hasFilters = Boolean(keyword.trim() || triggerFilter || statusFilter)
  const configError = readableQueryData(configQuery) === undefined && configQuery.error
  const recordScopeNotice = recordLimitReached
    ? localeText(
        localeCode,
        `当前仅在最近 ${CONTROL_PLANE_BACKUP_RECORD_LIMIT} 条记录内筛选`,
        `Filtering only the latest ${CONTROL_PLANE_BACKUP_RECORD_LIMIT} records`,
      )
    : null

  const columns = useMemo<TableColumnsType<ControlPlaneBackupRecord>>(
    () => [
      {
        title: localeText(localeCode, 'ID/备注', 'ID / Note'),
        key: 'id',
        dataIndex: 'id',
        width: 220,
        render: (_value, record) => (
          <div className="soha-backup-cell-stack">
            <Text code>{record.id}</Text>
            <Text type="secondary">{record.note || '-'}</Text>
          </div>
        ),
      },
      {
        title: localeText(localeCode, '触发方式', 'Trigger'),
        key: 'triggerType',
        dataIndex: 'triggerType',
        width: 110,
        render: (_value, record) => (
          <StatusTag
            label={localeText(localeCode, ...TRIGGER_TEXT[record.triggerType])}
            value={record.triggerType}
          />
        ),
      },
      {
        title: localeText(localeCode, '状态', 'Status'),
        key: 'status',
        dataIndex: 'status',
        width: 100,
        render: (_value, record) => (
          <StatusTag
            label={localeText(localeCode, ...STATUS_TEXT[record.status])}
            value={record.status}
          />
        ),
      },
      {
        title: localeText(localeCode, '加密与指纹', 'Encryption & fingerprint'),
        key: 'encryption',
        width: 190,
        render: (_value, record) => (
          <div className="soha-backup-cell-stack">
            <Tag icon={<AnimatedIcon name="shield-check" />}>{record.encryptionAlgorithm}</Tag>
            <Text type="secondary" ellipsis={{ tooltip: record.keyFingerprint }}>
              {record.keyFingerprint || '-'}
            </Text>
            <Text type="secondary" ellipsis={{ tooltip: record.sha256Digest }}>
              SHA-256 {record.sha256Digest}
            </Text>
          </div>
        ),
      },
      {
        title: localeText(localeCode, '对象键/大小', 'Object key / size'),
        key: 'object',
        width: 260,
        render: (_value, record) => (
          <div className="soha-backup-cell-stack">
            <Text code ellipsis={{ tooltip: record.objectKey }}>
              {record.objectKey}
            </Text>
            <Text type="secondary">{formatBytes(record.sizeBytes)}</Text>
          </div>
        ),
      },
      {
        title: localeText(localeCode, '迁移版本/表行数', 'Migration / table rows'),
        key: 'schema',
        width: 210,
        render: (_value, record) => {
          const counts = record.tableCounts.map((item) => `${item.table}: ${item.rows}`).join(' · ')
          return (
            <div className="soha-backup-cell-stack">
              <Text>v{record.schemaMigrationVersion}</Text>
              <Text type="secondary" ellipsis={{ tooltip: counts }}>
                {counts || '-'}
              </Text>
            </div>
          )
        },
      },
      {
        title: localeText(localeCode, '时间', 'Time'),
        key: 'time',
        width: 190,
        render: (_value, record) => (
          <div className="soha-backup-cell-stack">
            <Text>{formatDateTime(record.startedAt)}</Text>
            <Text type="secondary">
              {record.completedAt
                ? localeText(
                    localeCode,
                    `完成 ${formatDateTime(record.completedAt)}`,
                    `done ${formatDateTime(record.completedAt)}`,
                  )
                : record.status === 'running'
                  ? localeText(localeCode, '正在创建', 'in progress')
                  : '-'}
            </Text>
          </div>
        ),
      },
      {
        ...tableColumnPresets.action,
        title: localeText(localeCode, '操作', 'Actions'),
        render: (_value, record) => (
          <TableRowActionMenu
            ariaLabel={localeText(
              localeCode,
              `更多备份操作：${record.id}`,
              `More backup actions: ${record.id}`,
            )}
            disabled={!canManage || record.status === 'running'}
            items={[
              {
                key: 'dryRun',
                label: localeText(localeCode, '恢复演练', 'Dry Run'),
                icon: <AnimatedIcon name="flask-conical" />,
                onClick: () => openRestore(record, 'dryRun'),
              },
              {
                key: 'restore',
                label: localeText(localeCode, '执行恢复', 'Restore'),
                icon: <AnimatedIcon name="cloud-upload" />,
                danger: true,
                onClick: () => openRestore(record, 'execute'),
              },
            ]}
          />
        ),
      },
    ],
    [canManage, localeCode],
  )

  function openRestore(record: ControlPlaneBackupRecord, mode: RestoreMode) {
    setRestoreTarget(record)
    setRestoreMode(mode)
    setConfirmation('')
  }

  function closeRestore() {
    setRestoreTarget(null)
    setConfirmation('')
  }

  function submitConfig() {
    void form.validateFields().then((values) => saveMutation.mutate(configInput(values)))
  }

  function submitConnectionTest() {
    testMutation.mutate(testInput(form.getFieldsValue(true) as ConfigFormValues))
  }

  function submitCreate() {
    const note = createNote.trim()
    createMutation.mutate(
      { note: note || undefined },
      {
        onSuccess: () => {
          setCreateOpen(false)
          setCreateNote('')
        },
      },
    )
  }

  function submitRestore() {
    if (!restoreTarget || confirmation !== restoreTarget.id) return
    restoreMutation.mutate(
      {
        backupId: restoreTarget.id,
        input: { dryRun: restoreMode === 'dryRun', confirmBackupId: confirmation },
      },
      { onSuccess: closeRestore },
    )
  }

  if (permissionQuery.isLoading) {
    return (
      <div className="soha-page" aria-busy="true">
        <ManagementState
          kind="loading"
          title={localeText(localeCode, '正在校验访问权限…', 'Checking access…')}
        />
      </div>
    )
  }

  if (!canView) {
    return (
      <div className="soha-page">
        <ContextFeedback
          type="warning"
          showIcon
          message={localeText(localeCode, '无备份管理访问权限', 'No access to backup settings')}
          description={localeText(
            localeCode,
            '需要 settings.backup.view 权限才能查看控制面加密备份。',
            'The settings.backup.view permission is required to view control-plane backups.',
          )}
        />
      </div>
    )
  }

  const testResult = testMutation.data
  const testPassed =
    testResult &&
    testResult.reachable &&
    testResult.bucketAccessible &&
    testResult.writeVerified &&
    testResult.encryptionReady

  const scheduleSummary = config
    ? config.enabled
      ? config.scheduleEnabled
        ? localeText(localeCode, `每 ${config.intervalHours}h 定时`, `Every ${config.intervalHours}h`)
        : localeText(localeCode, '手动备份', 'Manual only')
      : localeText(localeCode, '备份未启用', 'Backup disabled')
    : null

  const keySummary = config
    ? config.hasEncryptionKey
      ? localeText(localeCode, 'AES-256-GCM 已就绪', 'AES-256-GCM ready')
      : localeText(localeCode, '缺少加密密钥', 'Encryption key missing')
    : null

  const summaryText = [
    localeText(localeCode, `共 ${filteredRecords.length} 条`, `${filteredRecords.length} backups`),
    recordScopeNotice,
    scheduleSummary,
    keySummary,
  ]
    .filter(Boolean)
    .join(' · ')

  return (
    <ManagementDataPage
      beforeQuery={
        <>
          {configError ? (
            <ReadFeedback
              query={configQuery}
              label={localeText(localeCode, '备份配置', 'Backup configuration')}
            />
          ) : null}
          {config?.lastError ? (
            <ContextFeedback
              type="warning"
              showIcon
              message={localeText(localeCode, '最近一次备份异常', 'Last backup error')}
              description={config.lastError}
            />
          ) : null}
          {!configOpen && saveMutation.feedback}
          {!configOpen && testMutation.feedback}
          {createMutation.feedback}
          {restoreMutation.feedback}
        </>
      }
      query={{
        collapsible: false,
        onFinish: () => void recordsQuery.refetch(),
        actions: (
          <ManagementQueryActions
            disabledReset={!hasFilters}
            loading={recordsQuery.isFetching}
            onReset={() => {
              setKeyword('')
              setTriggerFilter('')
              setStatusFilter('')
            }}
          />
        ),
        children: (
          <>
            <ManagementKeywordField
              placeholder={localeText(
                localeCode,
                '搜索备份 ID / 备注 / 对象键 / 指纹',
                'Search backup ID / note / object key / fingerprint',
              )}
              value={keyword}
              onChange={setKeyword}
            />
            <ManagementQueryField label={localeText(localeCode, '触发方式', 'Trigger')} width={180}>
              <Select
                allowClear
                placeholder={localeText(localeCode, '全部方式', 'All triggers')}
                value={triggerFilter || undefined}
                onChange={(value) => setTriggerFilter((value as ControlPlaneBackupTriggerType) ?? '')}
                options={(Object.keys(TRIGGER_TEXT) as ControlPlaneBackupTriggerType[]).map(
                  (key) => ({
                    value: key,
                    label: localeText(localeCode, ...TRIGGER_TEXT[key]),
                  }),
                )}
              />
            </ManagementQueryField>
            <ManagementQueryField label={localeText(localeCode, '状态', 'Status')} width={160}>
              <Select
                allowClear
                placeholder={localeText(localeCode, '全部状态', 'All statuses')}
                value={statusFilter || undefined}
                onChange={(value) => setStatusFilter((value as ControlPlaneBackupStatus) ?? '')}
                options={(Object.keys(STATUS_TEXT) as ControlPlaneBackupStatus[]).map((key) => ({
                  value: key,
                  label: localeText(localeCode, ...STATUS_TEXT[key]),
                }))}
              />
            </ManagementQueryField>
          </>
        ),
      }}
      tableNode={
        <SettingsAdminTable
          title={<span className="soha-table-header-summary">{summaryText}</span>}
          headerExtra={
            <ManagementTableToolbar>
              <Button
                icon={<AnimatedIcon name="settings" />}
                data-testid="backup-config-open"
                onClick={() => setConfigOpen(true)}
              >
                {localeText(localeCode, '备份目标与计划', 'Backup target & schedule')}
              </Button>
              <Button
                type="primary"
                icon={<AnimatedIcon name="plus" />}
                disabled={!canManage}
                data-testid="backup-create-open"
                onClick={() => setCreateOpen(true)}
              >
                {localeText(localeCode, '立即创建加密备份', 'Create encrypted backup')}
              </Button>
            </ManagementTableToolbar>
          }
          rowKey="id"
          dataSource={filteredRecords}
          columns={columns}
          loading={recordsQuery.isFetching}
          error={recordsQuery.error}
          hasReadData={recordsQuery.data !== undefined}
          onRetry={() => void recordsQuery.refetch()}
          onRefresh={() => recordsQuery.refetch()}
          refreshing={recordsQuery.isFetching}
          enableDensity
          empty={
            hasFilters
              ? [
                  localeText(localeCode, '没有匹配的备份记录', 'No matching backup records'),
                  recordScopeNotice,
                ]
                  .filter(Boolean)
                  .join(' · ')
              : localeText(localeCode, '暂无控制面备份记录', 'No control-plane backups yet')
          }
        />
      }
      afterTable={
        <>
          <SplitInspector
            destroyOnHidden
            width={400}
            defaultWide
            dataTestId="settings-backup-config-inspector"
            ariaLabel={localeText(localeCode, '备份目标与计划', 'Backup destination & schedule')}
            title={localeText(localeCode, '备份目标与计划', 'Backup destination & schedule')}
            open={configOpen}
            onClose={() => setConfigOpen(false)}
            extra={
              <Space>
                <Tag color="processing" icon={<AnimatedIcon name="shield-check" />}>
                  AES-256-GCM
                </Tag>
                {config?.hasEncryptionKey ? (
                  <Tag color="success">
                    {localeText(localeCode, '加密密钥已配置', 'Encryption key configured')}
                  </Tag>
                ) : (
                  <Tag color="warning">
                    {localeText(localeCode, '缺少加密密钥', 'Encryption key missing')}
                  </Tag>
                )}
              </Space>
            }
            footer={
              <div className="soha-backup-config-actions">
                <Button
                  icon={<AnimatedIcon name="zap" />}
                  onClick={submitConnectionTest}
                  loading={testMutation.isPending}
                  disabled={!canManage || Boolean(configError)}
                >
                  {localeText(localeCode, '测试连接', 'Test connection')}
                </Button>
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="save" />}
                  onClick={submitConfig}
                  loading={saveMutation.isPending}
                  disabled={!canManage || Boolean(configError)}
                >
                  {localeText(localeCode, '保存配置', 'Save configuration')}
                </Button>
              </div>
            }
          >
            <Space orientation="vertical" size={12} style={{ width: '100%' }}>
              {saveMutation.feedback}
              {testMutation.feedback}
              {configError ? (
                <ReadFeedback
                  query={configQuery}
                  label={localeText(localeCode, '备份配置', 'Backup configuration')}
                />
              ) : (
                <Form<ConfigFormValues>
                  form={form}
                  layout="vertical"
                  disabled={!canManage}
                  initialValues={defaultConfigValues(config)}
                >
                  <div className="soha-backup-form-grid">
                    <Form.Item
                      name="enabled"
                      label={localeText(localeCode, '启用备份', 'Backup enabled')}
                      valuePropName="checked"
                    >
                      <Switch
                        checkedChildren={localeText(localeCode, '开启', 'On')}
                        unCheckedChildren={localeText(localeCode, '关闭', 'Off')}
                      />
                    </Form.Item>
                    <Form.Item
                      name="scheduleEnabled"
                      label={localeText(localeCode, '定时计划', 'Scheduled backups')}
                      valuePropName="checked"
                    >
                      <Switch
                        checkedChildren={localeText(localeCode, '开启', 'On')}
                        unCheckedChildren={localeText(localeCode, '关闭', 'Off')}
                      />
                    </Form.Item>
                    <Form.Item
                      name="intervalHours"
                      label={localeText(localeCode, '间隔（小时）', 'Interval (hours)')}
                      rules={[
                        {
                          required: true,
                          message: localeText(localeCode, '请输入间隔小时数', 'Enter an interval'),
                        },
                      ]}
                    >
                      <InputNumber min={1} max={720} precision={0} style={{ width: '100%' }} />
                    </Form.Item>
                    <Form.Item
                      name="retentionCount"
                      label={localeText(localeCode, '保留份数', 'Retention count')}
                      rules={[
                        {
                          required: true,
                          message: localeText(
                            localeCode,
                            '请输入保留份数',
                            'Enter a retention count',
                          ),
                        },
                      ]}
                    >
                      <InputNumber min={1} max={365} precision={0} style={{ width: '100%' }} />
                    </Form.Item>
                    <Form.Item
                      name="endpoint"
                      label={localeText(localeCode, 'S3 / MinIO 端点', 'S3 / MinIO endpoint')}
                      rules={[
                        {
                          required: true,
                          whitespace: true,
                          message: localeText(localeCode, '请输入端点地址', 'Enter the endpoint'),
                        },
                      ]}
                      className="soha-backup-form-grid__wide"
                    >
                      <Input placeholder="https://minio.example.com" autoComplete="off" />
                    </Form.Item>
                    <Form.Item
                      name="bucket"
                      label={localeText(localeCode, '存储桶', 'Bucket')}
                      rules={[
                        {
                          required: true,
                          whitespace: true,
                          message: localeText(localeCode, '请输入存储桶名称', 'Enter the bucket'),
                        },
                      ]}
                    >
                      <Input autoComplete="off" />
                    </Form.Item>
                    <Form.Item
                      name="prefix"
                      label={localeText(localeCode, '对象前缀', 'Object prefix')}
                    >
                      <Input placeholder="soha/control-plane" autoComplete="off" />
                    </Form.Item>
                    <Form.Item name="region" label={localeText(localeCode, '区域', 'Region')}>
                      <Input placeholder="us-east-1" autoComplete="off" />
                    </Form.Item>
                    <Form.Item
                      name="forcePathStyle"
                      label={localeText(localeCode, 'Path-style 访问', 'Force path-style')}
                      valuePropName="checked"
                    >
                      <Switch />
                    </Form.Item>
                    <Form.Item
                      name="accessKeyId"
                      label={localeText(localeCode, 'Access Key ID', 'Access Key ID')}
                      extra={
                        config?.hasCredentials
                          ? localeText(
                              localeCode,
                              '已保存凭据，留空表示保持不变。',
                              'Credentials saved; leave blank to keep them.',
                            )
                          : localeText(localeCode, '尚未保存凭据。', 'No credentials saved yet.')
                      }
                    >
                      <Input
                        autoComplete="off"
                        placeholder={
                          config?.accessKeyPreview ? `${config.accessKeyPreview}…` : 'MINIOACCESSKEY'
                        }
                      />
                    </Form.Item>
                    <Form.Item
                      name="secretAccessKey"
                      label={localeText(localeCode, 'Secret Access Key', 'Secret Access Key')}
                    >
                      <Input.Password
                        autoComplete="new-password"
                        placeholder={localeText(localeCode, '留空保持不变', 'Leave blank to keep')}
                      />
                    </Form.Item>
                    <Form.Item
                      name="encryptionPassphrase"
                      label={localeText(localeCode, '加密口令', 'Encryption passphrase')}
                      className="soha-backup-form-grid__wide"
                      extra={
                        config?.keyFingerprint
                          ? localeText(
                              localeCode,
                              `当前密钥指纹：${config.keyFingerprint}`,
                              `Current key fingerprint: ${config.keyFingerprint}`,
                            )
                          : localeText(
                              localeCode,
                              '用于派生 AES-256-GCM 加密密钥，留空保持不变。',
                              'Used to derive the AES-256-GCM encryption key; leave blank to keep.',
                            )
                      }
                    >
                      <Input.Password
                        autoComplete="new-password"
                        placeholder={localeText(localeCode, '留空保持不变', 'Leave blank to keep')}
                      />
                    </Form.Item>
                  </div>
                </Form>
              )}
              {testResult ? (
                <ContextFeedback
                  className="soha-backup-test-result"
                  type={testPassed ? 'success' : 'warning'}
                  showIcon
                  message={localeText(
                    localeCode,
                    testPassed ? '连接与加密材料检查通过' : '连接检查未全部通过',
                    testPassed
                      ? 'Connection and encryption checks passed'
                      : 'Connection checks did not all pass',
                  )}
                  description={`${connectionTestSummary(testResult, localeCode === 'zh_CN')}${testResult.message ? ` · ${testResult.message}` : ''}`}
                />
              ) : null}
            </Space>
          </SplitInspector>

          <Modal
            open={createOpen}
            destroyOnHidden
            style={viewportModalStyle}
            styles={operationModalStyles}
            title={localeText(localeCode, '立即创建加密备份', 'Create encrypted backup now')}
            okText={localeText(localeCode, '创建备份', 'Create backup')}
            cancelText={localeText(localeCode, '取消', 'Cancel')}
            confirmLoading={createMutation.isPending}
            onOk={submitCreate}
            onCancel={() => setCreateOpen(false)}
          >
            <Text type="secondary">
              {localeText(
                localeCode,
                '将立即导出一份 AES-256-GCM 加密的控制面数据库快照并上传至配置的 S3/MinIO。',
                'This exports an AES-256-GCM encrypted control-plane database snapshot and uploads it to the configured S3/MinIO.',
              )}
            </Text>
            <Input.TextArea
              className="soha-backup-note-input"
              rows={3}
              value={createNote}
              maxLength={200}
              placeholder={localeText(localeCode, '备注（可选）', 'Note (optional)')}
              onChange={(event) => setCreateNote(event.target.value)}
            />
          </Modal>

          <Modal
            open={Boolean(restoreTarget)}
            destroyOnHidden
            style={viewportModalStyle}
            styles={operationModalStyles}
            title={
              restoreMode === 'dryRun'
                ? localeText(localeCode, '恢复演练 (Dry Run)', 'Restore dry run')
                : localeText(localeCode, '执行控制面恢复', 'Execute control-plane restore')
            }
            okText={
              restoreMode === 'dryRun'
                ? localeText(localeCode, '开始演练', 'Run dry run')
                : localeText(localeCode, '确认执行恢复', 'Confirm restore')
            }
            cancelText={localeText(localeCode, '取消', 'Cancel')}
            okButtonProps={{
              danger: restoreMode === 'execute',
              disabled: !restoreTarget || confirmation !== restoreTarget.id,
            }}
            confirmLoading={restoreMutation.isPending}
            onOk={submitRestore}
            onCancel={closeRestore}
          >
            <Space orientation="vertical" size={10} style={{ width: '100%' }}>
              <ContextFeedback
                type={restoreMode === 'dryRun' ? 'info' : 'warning'}
                showIcon
                message={
                  restoreMode === 'dryRun'
                    ? localeText(
                        localeCode,
                        '仅校验备份完整性与迁移版本，不写入数据库。',
                        'Verifies integrity and migration version without writing to the database.',
                      )
                    : localeText(
                        localeCode,
                        '恢复会覆盖当前控制面数据，并可能先创建恢复前快照。',
                        'Restore overwrites current control-plane data and may create a pre-restore backup first.',
                      )
                }
              />
              <Text>
                {localeText(
                  localeCode,
                  '请输入完整备份 ID 以继续：',
                  'Enter the full backup ID to continue:',
                )}
              </Text>
              <Text code copyable={{ text: restoreTarget?.id }}>
                {restoreTarget?.id}
              </Text>
              <Input
                value={confirmation}
                autoComplete="off"
                aria-label={localeText(localeCode, '备份 ID 确认', 'Backup ID confirmation')}
                placeholder={restoreTarget?.id}
                onChange={(event) => setConfirmation(event.target.value)}
              />
              {restoreTarget?.errorMessage ? (
                <ContextFeedback type="error" showIcon message={restoreTarget.errorMessage} />
              ) : null}
            </Space>
          </Modal>
        </>
      }
    />
  )
}
