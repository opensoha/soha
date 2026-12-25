import {
  ManagementIconButton,
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementQueryField,
  ManagementQueryPanel,
  ManagementRefreshButton,
  ManagementState,
} from '@/components/management-list'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { AnimatedIcon } from '@/components/animated-icon'
import {
  App,
  Button,
  Card,
  Collapse,
  Descriptions,
  Flex,
  Form,
  Input,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Typography,
} from 'antd'
import { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import type { AISkillSetting } from '../ai-settings-model'
import { DEFAULT_FORM_LAYOUT, TagSelect } from '../shared/components'

const { Paragraph, Text } = Typography

const SKILL_CATEGORY_LABELS: Record<string, string> = {
  platform: '平台与集群',
  delivery: '应用交付',
  security: '安全与治理',
  observability: '可观测性',
  plugin: '插件技能包',
}

const SKILL_CATEGORY_OPTIONS = [
  { label: '平台与集群', value: 'platform' },
  { label: '应用交付', value: 'delivery' },
  { label: '安全与治理', value: 'security' },
  { label: '可观测性', value: 'observability' },
  { label: '插件技能包', value: 'plugin' },
  { label: '自定义', value: 'custom' },
]

const SKILL_STATUS_OPTIONS = [
  { label: '已启用', value: 'enabled' },
  { label: '已停用', value: 'disabled' },
]

export function formatSkillCategoryLabel(category?: string) {
  const key = (category || '').trim().toLowerCase()
  if (!key) return '通用'
  return SKILL_CATEGORY_LABELS[key] || category || '通用'
}

export function skillSourceBadge(source?: string): {
  label: string
  tone: 'blue' | 'purple' | 'gold' | 'default'
} {
  switch ((source || '').trim().toLowerCase()) {
    case 'builtin':
      return { label: '官方内置', tone: 'blue' }
    case 'plugin':
      return { label: '插件包', tone: 'purple' }
    case 'custom':
      return { label: '自定义', tone: 'gold' }
    default:
      return { label: '自定义', tone: 'default' }
  }
}

export interface SkillsCatalogSectionProps {
  skills: AISkillSetting[]
  loading: boolean
  fetching: boolean
  saving: boolean
  blocked: boolean
  canManage: boolean
  denied: boolean
  onRefresh: () => void
  onSaveSkills: (nextSkills: AISkillSetting[]) => Promise<unknown>
}

export function SkillsCatalogSection({
  skills,
  loading,
  fetching,
  saving,
  blocked,
  canManage,
  denied,
  onRefresh,
  onSaveSkills,
}: SkillsCatalogSectionProps) {
  const { message } = App.useApp()
  const navigate = useNavigate()
  const [keyword, setKeyword] = useState('')
  const [categoryFilter, setCategoryFilter] = useState<string>('')
  const [statusFilter, setStatusFilter] = useState<string>('')
  const [detailSkill, setDetailSkill] = useState<AISkillSetting | null>(null)
  const [modalOpen, setModalOpen] = useState(false)
  const [editingSkill, setEditingSkill] = useState<AISkillSetting | null>(null)
  const [pendingToggleId, setPendingToggleId] = useState<string | null>(null)

  const summary = useMemo(() => {
    const enabledCount = skills.filter((item) => item.enabled).length
    const builtinCount = skills.filter((item) => item.source === 'builtin').length
    const pluginCount = skills.filter((item) => item.source === 'plugin').length
    const customCount = skills.filter(
      (item) => item.source !== 'builtin' && item.source !== 'plugin',
    ).length
    return {
      total: skills.length,
      enabledCount,
      builtinCount,
      pluginCount,
      customCount,
    }
  }, [skills])

  const visibleSkills = useMemo(() => {
    const needle = keyword.trim().toLowerCase()
    return skills.filter((item) => {
      if (categoryFilter === 'custom') {
        if (item.source === 'builtin' || item.source === 'plugin') return false
      } else if (categoryFilter === 'plugin') {
        if (item.source !== 'plugin' && item.category !== 'plugin') return false
      } else if (categoryFilter) {
        if ((item.category || '').toLowerCase() !== categoryFilter) return false
      }
      if (statusFilter === 'enabled' && !item.enabled) return false
      if (statusFilter === 'disabled' && item.enabled) return false
      if (!needle) return true
      return [
        item.id,
        item.name,
        item.category,
        formatSkillCategoryLabel(item.category),
        item.ownerModule,
        item.description,
        ...(item.scopes ?? []),
      ]
        .filter(Boolean)
        .some((value) => String(value).toLowerCase().includes(needle))
    })
  }, [skills, keyword, categoryFilter, statusFilter])

  const hasFilters = Boolean(keyword || categoryFilter || statusFilter)

  const persistNext = (nextSkills: AISkillSetting[], toggledId?: string) => {
    if (blocked || !canManage) return Promise.reject(new Error('Skill 保存当前不可用'))
    setPendingToggleId(toggledId ?? null)
    return onSaveSkills(nextSkills).finally(() => setPendingToggleId(null))
  }

  const toggleSkill = (record: AISkillSetting, enabled: boolean) => {
    if (record.source === 'plugin') return
    const next = skills.map((item) => (item.id === record.id ? { ...item, enabled } : item))
    void persistNext(next, record.id)
      .then(() => {
        if (detailSkill?.id === record.id) {
          setDetailSkill({ ...record, enabled })
        }
      })
      .catch(() => undefined)
  }

  const deleteCustomSkill = (record: AISkillSetting) => {
    const next = skills.filter((item) => item.id !== record.id)
    void persistNext(next)
      .then(() => {
        if (detailSkill?.id === record.id) {
          setDetailSkill(null)
        }
      })
      .catch(() => undefined)
  }

  return (
    <section className="soha-skill-registry">
      <ManagementQueryPanel
        collapsible={false}
        onFinish={onRefresh}
        actions={
          <ManagementQueryActions
            disabledReset={!hasFilters}
            loading={fetching}
            onReset={() => {
              setKeyword('')
              setCategoryFilter('')
              setStatusFilter('')
            }}
          />
        }
      >
        <ManagementKeywordField
          placeholder="搜索技能名称 / ID / 适用场景"
          value={keyword}
          onChange={setKeyword}
        />
        <ManagementQueryField label="分类" width={160}>
          <Select
            allowClear
            aria-label="按分类筛选 Skills"
            placeholder="全部分类"
            options={SKILL_CATEGORY_OPTIONS}
            value={categoryFilter || undefined}
            onChange={(value) => setCategoryFilter(value ?? '')}
          />
        </ManagementQueryField>
        <ManagementQueryField label="状态" width={130}>
          <Select
            allowClear
            aria-label="按状态筛选 Skills"
            placeholder="全部状态"
            options={SKILL_STATUS_OPTIONS}
            value={statusFilter || undefined}
            onChange={(value) => setStatusFilter(value ?? '')}
          />
        </ManagementQueryField>
      </ManagementQueryPanel>

      <Flex
        className="soha-skill-registry__summary"
        align="center"
        justify="space-between"
        gap={12}
        wrap="wrap"
      >
        <Space size={8} wrap>
          <Text strong>技能目录</Text>
          <Text type="secondary">
            共 {summary.total} 项 · 已启用 {summary.enabledCount}
            {summary.builtinCount > 0 ? ` · 官方内置 ${summary.builtinCount}` : ''}
            {summary.pluginCount > 0 ? ` · 插件包 ${summary.pluginCount}` : ''}
            {summary.customCount > 0 ? ` · 自定义 ${summary.customCount}` : ''}
          </Text>
          <Text type="secondary">· Chat 内按意图自动匹配，无需逐个会话手动装配</Text>
        </Space>
        <Space size={8} wrap>
          <Button
            type="primary"
            icon={<AnimatedIcon name="grid-2x2-plus" />}
            size="small"
            onClick={() => navigate('/plugins/marketplace')}
          >
            安装技能包
          </Button>
          {canManage ? (
            <Button
              disabled={blocked}
              icon={<AnimatedIcon name="plus" />}
              size="small"
              onClick={() => {
                setEditingSkill(null)
                setModalOpen(true)
              }}
            >
              自定义 Skill
            </Button>
          ) : null}
          <ManagementRefreshButton
            aria-label="刷新 Skills"
            size="small"
            tooltip="刷新"
            loading={fetching}
            onClick={onRefresh}
          />
        </Space>
      </Flex>

      {loading && skills.length === 0 ? (
        <ManagementState compact kind="loading" title="正在加载技能目录" />
      ) : visibleSkills.length === 0 ? (
        <ManagementState
          compact
          title={skills.length === 0 ? '暂无可用 Skills' : '没有匹配的 Skills'}
          description={
            skills.length === 0
              ? '可从插件市场安装声明式技能包，或通过「自定义 Skill」添加团队技能。'
              : '请调整关键词、分类或状态筛选条件后重试。'
          }
        />
      ) : (
        <div className="soha-skill-card-list" role="list">
          {visibleSkills.map((record) => {
            const source = skillSourceBadge(record.source)
            const isPlugin = record.source === 'plugin'
            const isCustom = record.source !== 'builtin' && record.source !== 'plugin'
            const capabilityCount = record.capabilityRefs?.length ?? 0
            const scopes = record.scopes ?? []

            return (
              <Card
                className={`soha-skill-card${record.enabled ? '' : ' is-disabled'}`}
                key={record.id}
                role="listitem"
                size="small"
              >
                <Flex
                  className="soha-skill-card__head"
                  align="flex-start"
                  justify="space-between"
                  gap={12}
                >
                  <div className="soha-skill-card__identity">
                    <Flex align="center" gap={6} wrap>
                      <Text strong ellipsis={{ tooltip: true }}>
                        {record.name}
                      </Text>
                      <MetadataTag label={source.label} tone={source.tone} />
                    </Flex>
                    <Text
                      className="soha-skill-card__id"
                      type="secondary"
                      ellipsis={{ tooltip: true }}
                    >
                      {record.id}
                    </Text>
                  </div>
                  <Space size={6} align="center">
                    {isPlugin ? (
                      <StatusTag value="enabled" label="插件托管" />
                    ) : canManage ? (
                      <Switch
                        size="small"
                        aria-label={`启用状态 ${record.name}`}
                        checked={record.enabled}
                        disabled={blocked}
                        loading={saving && pendingToggleId === record.id}
                        onChange={(checked) => toggleSkill(record, checked)}
                      />
                    ) : (
                      <StatusTag value={record.enabled ? 'enabled' : 'disabled'} />
                    )}
                  </Space>
                </Flex>

                <Paragraph
                  className="soha-skill-card__desc"
                  type="secondary"
                  ellipsis={{ rows: 2, tooltip: record.description || undefined }}
                >
                  {record.description || '暂无说明'}
                </Paragraph>

                <Flex
                  className="soha-skill-card__footer"
                  align="center"
                  justify="space-between"
                  gap={8}
                  wrap="wrap"
                >
                  <Flex gap={4} wrap align="center">
                    <MetadataTag label={formatSkillCategoryLabel(record.category)} />
                    {capabilityCount > 0 ? (
                      <MetadataTag tone="blue" label={`${capabilityCount} 项能力`} />
                    ) : null}
                    {scopes.slice(0, 2).map((scope) => (
                      <MetadataTag key={`${record.id}:scope:${scope}`} label={scope} />
                    ))}
                    {scopes.length > 2 ? <MetadataTag label={`+${scopes.length - 2}`} /> : null}
                  </Flex>

                  <Space className="soha-skill-card__actions" size={2}>
                    <ManagementIconButton
                      aria-label={`查看详情 ${record.name}`}
                      tooltip="查看详情"
                      icon={<AnimatedIcon name="eye" />}
                      size="small"
                      onClick={() => setDetailSkill(record)}
                    />
                    {canManage && isCustom ? (
                      <>
                        <ManagementIconButton
                          disabled={blocked}
                          aria-label={`编辑 Skill ${record.name}`}
                          tooltip="编辑"
                          icon={<AnimatedIcon name="pencil" />}
                          size="small"
                          onClick={() => {
                            setEditingSkill(record)
                            setModalOpen(true)
                          }}
                        />
                        <Popconfirm
                          disabled={blocked}
                          title="确认删除自定义 Skill？"
                          description="删除后会立即同步到全局技能目录。"
                          okButtonProps={{ danger: true }}
                          onConfirm={() => deleteCustomSkill(record)}
                        >
                          <ManagementIconButton
                            disabled={blocked}
                            aria-label={`删除 Skill ${record.name}`}
                            tooltip="删除"
                            danger
                            icon={<AnimatedIcon name="trash-2" />}
                            size="small"
                          />
                        </Popconfirm>
                      </>
                    ) : null}
                  </Space>
                </Flex>
              </Card>
            )
          })}
        </div>
      )}

      <SplitInspector
        destroyOnHidden
        width={400}
        defaultWide
        dataTestId="settings-ai-skill-inspector"
        ariaLabel={detailSkill ? detailSkill.name : 'Skill 详情'}
        open={Boolean(detailSkill)}
        title={detailSkill ? detailSkill.name : 'Skill 详情'}
        onClose={() => setDetailSkill(null)}
        extra={
          detailSkill ? (
            detailSkill.source === 'plugin' ? (
              <Button size="small" onClick={() => navigate('/plugins/marketplace')}>
                前往插件市场
              </Button>
            ) : canManage ? (
              <Switch
                size="small"
                checked={detailSkill.enabled}
                disabled={blocked}
                loading={saving && pendingToggleId === detailSkill.id}
                onChange={(checked) => toggleSkill(detailSkill, checked)}
              />
            ) : null
          ) : null
        }
      >
        {detailSkill ? (
          <Space orientation="vertical" size={16} style={{ width: '100%' }}>
            <Descriptions size="small" column={1} bordered>
              <Descriptions.Item label="ID">
                <Text copyable>{detailSkill.id}</Text>
              </Descriptions.Item>
              <Descriptions.Item label="来源">
                <MetadataTag
                  label={skillSourceBadge(detailSkill.source).label}
                  tone={skillSourceBadge(detailSkill.source).tone}
                />
              </Descriptions.Item>
              <Descriptions.Item label="分类">
                {formatSkillCategoryLabel(detailSkill.category)}
              </Descriptions.Item>
              <Descriptions.Item label="状态">
                <StatusTag value={detailSkill.enabled ? 'enabled' : 'disabled'} />
              </Descriptions.Item>
              {detailSkill.ownerModule ? (
                <Descriptions.Item label="归属模块">{detailSkill.ownerModule}</Descriptions.Item>
              ) : null}
              <Descriptions.Item label="说明">
                {detailSkill.description || '暂无说明'}
              </Descriptions.Item>
            </Descriptions>

            {(detailSkill.scopes ?? []).length > 0 ? (
              <div>
                <Text strong style={{ display: 'block', marginBottom: 8 }}>
                  适用范围（Scopes）
                </Text>
                <Flex gap={6} wrap>
                  {(detailSkill.scopes ?? []).map((scope) => (
                    <MetadataTag key={scope} label={scope} />
                  ))}
                </Flex>
              </div>
            ) : null}

            {(detailSkill.capabilityRefs ?? []).length > 0 ? (
              <div>
                <Text strong style={{ display: 'block', marginBottom: 8 }}>
                  绑定网关能力（{(detailSkill.capabilityRefs ?? []).length}）
                </Text>
                <Flex gap={6} wrap>
                  {(detailSkill.capabilityRefs ?? []).map((ref) => (
                    <MetadataTag key={ref} tone="blue" label={ref} />
                  ))}
                </Flex>
              </div>
            ) : null}
          </Space>
        ) : null}
      </SplitInspector>

      <Modal
        title={editingSkill ? '编辑自定义 Skill' : '新增自定义 Skill'}
        open={modalOpen && !denied}
        closable={!blocked}
        keyboard={!blocked}
        mask={{ closable: !blocked }}
        footer={null}
        style={viewportModalStyle}
        styles={operationModalStyles}
        onCancel={() => {
          if (blocked) return
          setModalOpen(false)
          setEditingSkill(null)
        }}
        destroyOnHidden
      >
        <Form
          disabled={blocked}
          {...DEFAULT_FORM_LAYOUT}
          initialValues={{
            id: editingSkill?.id ?? '',
            name: editingSkill?.name ?? '',
            category: editingSkill?.category ?? 'platform',
            ownerModule: editingSkill?.ownerModule ?? '',
            description: editingSkill?.description ?? '',
            enabled: editingSkill?.enabled ?? true,
            scopes: editingSkill?.scopes ?? [],
            capabilityRefs: editingSkill?.capabilityRefs ?? [],
            blueprintRefs: editingSkill?.blueprintRefs ?? [],
            scopeRules: editingSkill?.scopeRules ?? [],
            inputSchemaText:
              editingSkill?.inputSchema && Object.keys(editingSkill.inputSchema).length > 0
                ? JSON.stringify(editingSkill.inputSchema, null, 2)
                : '',
            outputSchemaText:
              editingSkill?.outputSchema && Object.keys(editingSkill.outputSchema).length > 0
                ? JSON.stringify(editingSkill.outputSchema, null, 2)
                : '',
          }}
          onFinish={async (values) => {
            let inputSchema: Record<string, unknown>
            let outputSchema: Record<string, unknown>
            try {
              inputSchema = values.inputSchemaText
                ? JSON.parse(String(values.inputSchemaText))
                : {}
              outputSchema = values.outputSchemaText
                ? JSON.parse(String(values.outputSchemaText))
                : {}
            } catch {
              void message.error('Input/Output Schema 需要是合法 JSON')
              return
            }
            const nextSkill: AISkillSetting = {
              id: String(values.id ?? '').trim(),
              name: String(values.name ?? '').trim(),
              category: String(values.category ?? '').trim(),
              ownerModule: String(values.ownerModule ?? '').trim(),
              description: String(values.description ?? '').trim(),
              enabled: Boolean(values.enabled),
              source: 'custom',
              scopes: Array.isArray(values.scopes) ? (values.scopes as string[]) : [],
              capabilityRefs: Array.isArray(values.capabilityRefs)
                ? (values.capabilityRefs as string[])
                : [],
              blueprintRefs: Array.isArray(values.blueprintRefs)
                ? (values.blueprintRefs as string[])
                : [],
              scopeRules: Array.isArray(values.scopeRules) ? (values.scopeRules as string[]) : [],
              inputSchema,
              outputSchema,
            }
            if (!nextSkill.id || !nextSkill.name) {
              void message.error('Skill ID 和名称不能为空')
              return
            }
            const duplicate = skills.find(
              (item) => item.id === nextSkill.id && item.id !== editingSkill?.id,
            )
            if (duplicate) {
              void message.error(`Skill ID 已存在: ${nextSkill.id}`)
              return
            }
            const nextList = editingSkill
              ? skills.map((item) => (item.id === editingSkill.id ? nextSkill : item))
              : [...skills, nextSkill]
            try {
              await persistNext(nextList)
              setModalOpen(false)
              setEditingSkill(null)
            } catch {
              // Keep the editor and its form data available for correction and retry.
            }
          }}
        >
          <Form.Item name="id" label="ID" rules={[{ required: true, message: '请输入唯一 ID' }]}>
            <Input disabled={Boolean(editingSkill)} placeholder="例如 team-incident-runbook" />
          </Form.Item>
          <Form.Item name="name" label="名称" rules={[{ required: true, message: '请输入名称' }]}>
            <Input placeholder="例如 值班故障排查手册" />
          </Form.Item>
          <Form.Item name="category" label="分类">
            <Select
              options={[
                { label: '平台与集群 (platform)', value: 'platform' },
                { label: '应用交付 (delivery)', value: 'delivery' },
                { label: '安全与治理 (security)', value: 'security' },
                { label: '可观测性 (observability)', value: 'observability' },
              ]}
            />
          </Form.Item>
          <Form.Item name="description" label="适用场景说明">
            <Input.TextArea
              rows={3}
              placeholder="描述何时应自动触发该技能，AI 会依据此说明自动匹配。"
            />
          </Form.Item>
          <Form.Item name="scopes" label="适用范围">
            <TagSelect mode="tags" placeholder="如 cluster / namespace / application" />
          </Form.Item>
          <Form.Item name="capabilityRefs" label="能力引用">
            <TagSelect mode="tags" placeholder="可选：绑定网关能力标识" />
          </Form.Item>
          <Form.Item name="enabled" label="立即启用" valuePropName="checked">
            <Switch disabled={blocked} />
          </Form.Item>

          <Collapse
            ghost
            size="small"
            style={{ marginBottom: 16 }}
            items={[
              {
                key: 'advanced-schema',
                label: '高级 Schema 与规则定义（可选）',
                children: (
                  <>
                    <Form.Item name="ownerModule" label="归属模块">
                      <Input placeholder="delivery / platform / observability" />
                    </Form.Item>
                    <Form.Item name="blueprintRefs" label="蓝图引用">
                      <TagSelect mode="tags" />
                    </Form.Item>
                    <Form.Item name="scopeRules" label="范围规则">
                      <TagSelect mode="tags" />
                    </Form.Item>
                    <Form.Item name="inputSchemaText" label="Input Schema (JSON)">
                      <Input.TextArea rows={3} spellCheck={false} placeholder="{}" />
                    </Form.Item>
                    <Form.Item name="outputSchemaText" label="Output Schema (JSON)">
                      <Input.TextArea rows={3} spellCheck={false} placeholder="{}" />
                    </Form.Item>
                  </>
                ),
              },
            ]}
          />

          <div className="soha-form-actions">
            <Button
              disabled={blocked}
              onClick={() => {
                setModalOpen(false)
                setEditingSkill(null)
              }}
            >
              取消
            </Button>
            <Button disabled={blocked} loading={saving} htmlType="submit" type="primary">
              保存
            </Button>
          </div>
        </Form>
      </Modal>
    </section>
  )
}
