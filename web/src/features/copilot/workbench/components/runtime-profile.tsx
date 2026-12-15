import { RuntimeAssemblyBadge, RuntimeProfileSelect } from '@opensoha/chat-ui'
import { Button, Popover, Space, Typography } from 'antd'
import type { WorkbenchRuntimeProfile, WorkbenchRuntimeScope } from '../runtime-profile'
import type { WorkbenchToolCall } from '../types'

const assetKinds = { mcp: 'MCP', skill: 'Skill', hook: 'Hook' }

export function RuntimeProfileControl({
  profiles,
  scope,
  profileId,
  selected,
  disabled,
  loading,
  onChange,
}: {
  profiles?: WorkbenchRuntimeProfile[]
  scope: WorkbenchRuntimeScope
  profileId: string
  selected?: WorkbenchRuntimeProfile
  disabled: boolean
  loading: boolean
  onChange: (id: string) => void
}) {
  const unavailable = Boolean(profiles && profileId && !selected)
  return (
    <Space size={6} wrap>
      <RuntimeProfileSelect
        disabled={disabled}
        loading={loading}
        onChange={onChange}
        profileId={profileId}
        profiles={profiles}
        scope={scope}
        selected={selected}
      />
      {selected && (
        <Popover
          title={`${selected.name} · v${selected.revision}`}
          content={
            <Space orientation="vertical" size={4}>
              <Typography.Text type="secondary">已发布配置，下一轮提交时解析</Typography.Text>
              {selected.modelPreferences?.publicModel && (
                <span>配置默认模型 · {selected.modelPreferences.publicModel}</span>
              )}
              {selected.maxOutputTokens && (
                <span>输出上限 · {selected.maxOutputTokens} tokens</span>
              )}
              {selected.assets?.map((asset) => (
                <span key={`${asset.kind}:${asset.id}`}>
                  {assetKinds[asset.kind]} · {asset.id} @ {asset.version} ·{' '}
                  {asset.required ? '必需' : '可选'}
                </span>
              ))}
              {!selected.assets?.length && <span>暂无附加能力</span>}
            </Space>
          }
          trigger="click"
        >
          <Button size="small" type="text">
            配置详情
          </Button>
        </Popover>
      )}
      {unavailable && (
        <Typography.Text type="warning">请选择其他配置或恢复默认配置</Typography.Text>
      )}
    </Space>
  )
}

export function RuntimeAssemblySummary({
  assembly,
  hookOutcomes,
  toolExecutions,
}: {
  assembly?: unknown
  hookOutcomes?: unknown
  toolExecutions?: WorkbenchToolCall[]
}) {
  return (
    <RuntimeAssemblyBadge
      hookOutcomes={hookOutcomes}
      toolExecutions={toolExecutions?.map((tool) => ({
        id: tool.id,
        toolName: tool.toolName,
        adapterId: tool.adapterId,
        status: tool.status,
      }))}
      value={assembly}
    />
  )
}
