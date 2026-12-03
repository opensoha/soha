import { api } from '@/services/api-client'
import type {
  AssistantMeshAsset,
  AssistantMeshAssetPage,
  AssistantMeshSkillReference,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useQuery } from '@tanstack/react-query'
import { Select, Space, Typography } from 'antd'
import { useMemo } from 'react'

const { Text } = Typography

const MESH_ASSETS = '/copilot/assistant-mesh/assets'

export type PublishedSkillOption = {
  assetId: string
  version: number
  digest: string
  title: string
}

function listPath(view: 'mine' | 'shared') {
  return `${MESH_ASSETS}?view=${view}&kind=skill&offset=0`
}

function publishedOption(asset: AssistantMeshAsset): PublishedSkillOption | undefined {
  const published = asset.published
  if (!published) return undefined
  if (published.expiresAt && Date.parse(published.expiresAt) <= Date.now()) return undefined
  return {
    assetId: asset.id,
    version: published.version,
    digest: published.digest,
    title: published.input.title || '未命名 Skill',
  }
}

function uniqueOptions(items: PublishedSkillOption[]) {
  const seen = new Set<string>()
  return items.filter((item) => {
    const key = `${item.assetId}:${item.version}:${item.digest}`
    if (seen.has(key)) return false
    seen.add(key)
    return true
  })
}

export function usePublishedSkillOptions(owner?: string) {
  const mine = useQuery({
    queryKey: ['assistant-mesh', owner, 'skill-ref', 'mine'] as const,
    queryFn: () => api.getEnvelope<AssistantMeshAssetPage>(listPath('mine')),
    enabled: Boolean(owner),
    retry: false,
    staleTime: 30_000,
  })
  const shared = useQuery({
    queryKey: ['assistant-mesh', owner, 'skill-ref', 'shared'] as const,
    queryFn: () => api.getEnvelope<AssistantMeshAssetPage>(listPath('shared')),
    enabled: Boolean(owner),
    retry: false,
    staleTime: 30_000,
  })
  const options = useMemo(
    () =>
      uniqueOptions(
        [...(mine.data?.items ?? []), ...(shared.data?.items ?? [])]
          .map(publishedOption)
          .filter((item): item is PublishedSkillOption => Boolean(item)),
      ),
    [mine.data?.items, shared.data?.items],
  )
  return {
    options,
    defaults: mine.data?.publishingDefaults,
    isFetching: mine.isFetching || shared.isFetching,
    isError: mine.isError || shared.isError,
  }
}

export function SkillRefSelect({
  owner,
  value,
  onChange,
  disabled,
  ariaLabel = '关联诊断 Skill（可选）',
}: {
  owner?: string
  value?: AssistantMeshSkillReference | null
  onChange: (value: AssistantMeshSkillReference | null) => void
  disabled?: boolean
  ariaLabel?: string
}) {
  const { options, isFetching, isError } = usePublishedSkillOptions(owner)
  const fallback = value
    ? !options.some(
        (option) =>
          option.assetId === value.assetId &&
          option.version === value.version &&
          option.digest === value.digest,
      )
    : false
  const selectOptions = [
    ...(fallback && value
      ? [{ value: value.assetId, label: `已关联 Skill · v${value.version}`, reference: value }]
      : []),
    ...options.map((option) => ({
      value: option.assetId,
      label: `${option.title} · v${option.version}`,
      reference: {
        assetId: option.assetId,
        version: option.version,
        digest: option.digest,
      },
    })),
  ]

  return (
    <Space orientation="vertical" size={4} style={{ width: '100%' }}>
      <Select
        allowClear
        showSearch={{ optionFilterProp: 'label' }}
        aria-label={ariaLabel}
        disabled={disabled}
        loading={isFetching}
        placeholder="不关联 Skill"
        value={value?.assetId}
        options={selectOptions.map((option) => ({ value: option.value, label: option.label }))}
        onChange={(assetId?: string) => {
          if (!assetId) {
            onChange(null)
            return
          }
          const selected = selectOptions.find((option) => option.value === assetId)
          onChange(selected?.reference ?? null)
        }}
        style={{ width: '100%' }}
      />
      {isError ? (
        <Text type="secondary">Skill 列表读取失败；仍可保存不关联 Skill 的经验卡。</Text>
      ) : null}
    </Space>
  )
}
