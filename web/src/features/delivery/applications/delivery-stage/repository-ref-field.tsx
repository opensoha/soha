import { Form, Input, Select, Typography, type FormInstance } from 'antd'
import { useQuery } from '@tanstack/react-query'
import { sourceControlQueries } from '@/features/settings'
import { deliveryQueries } from '../../queries'
import type { BuildRepositoryBinding, DeliveryRepository } from '../../types'
import { REF_TYPE_OPTIONS, type DeliveryActionFormValues } from './delivery-helpers'

const { Text } = Typography

export function RepositoryRefField({
  form,
  index,
  binding,
  repository,
}: {
  form: FormInstance<DeliveryActionFormValues>
  index: number
  binding: BuildRepositoryBinding
  repository?: DeliveryRepository
}) {
  const repositoryRefs = Form.useWatch('repositoryRefs', form)
  const refType = repositoryRefs?.[index]?.refType ?? 'branch'
  const sourceConnectionId = repository?.sourceConnectionId ?? ''
  const sourceRepositoryId =
    repository?.providerRepositoryId || repository?.gitlabProjectId || ''
  const useSourceConnection = Boolean(sourceConnectionId && sourceRepositoryId)
  const gitProjectId = !useSourceConnection ? (repository?.gitlabProjectId ?? '') : ''

  const sourceBranchesQuery = useQuery(
    sourceControlQueries.branches(
      sourceConnectionId,
      sourceRepositoryId,
      useSourceConnection && refType === 'branch',
    ),
  )
  const sourceTagsQuery = useQuery(
    sourceControlQueries.tags(
      sourceConnectionId,
      sourceRepositoryId,
      useSourceConnection && refType === 'tag',
    ),
  )
  const sourceCommitsQuery = useQuery(
    sourceControlQueries.commits(
      sourceConnectionId,
      sourceRepositoryId,
      { page: 1, limit: 50 },
      useSourceConnection && refType === 'commit',
    ),
  )

  const branchesQuery = useQuery(
    deliveryQueries.repositories.gitBranches(
      { projectId: gitProjectId },
      Boolean(gitProjectId && refType === 'branch'),
    ),
  )
  const tagsQuery = useQuery(
    deliveryQueries.repositories.gitTags(
      { projectId: gitProjectId },
      Boolean(gitProjectId && refType === 'tag'),
    ),
  )
  const commitsQuery = useQuery(
    deliveryQueries.repositories.gitCommits(
      { projectId: gitProjectId, page: 1, limit: 50 },
      Boolean(gitProjectId && refType === 'commit'),
    ),
  )

  const canBrowseRefs = useSourceConnection || Boolean(gitProjectId)
  const referenceOptions = useSourceConnection
    ? refType === 'branch'
      ? (sourceBranchesQuery.data ?? []).map((item) => ({ value: item.name, label: item.name }))
      : refType === 'tag'
        ? (sourceTagsQuery.data ?? []).map((item) => ({ value: item.name, label: item.name }))
        : (sourceCommitsQuery.data?.items ?? []).map((item) => ({
            value: item.id,
            label: `${item.shortId} ${item.title}`,
          }))
    : refType === 'branch'
      ? (branchesQuery.data ?? []).map((item) => ({ value: item.name, label: item.name }))
      : refType === 'tag'
        ? (tagsQuery.data ?? []).map((item) => ({ value: item.name, label: item.name }))
        : (commitsQuery.data?.items ?? []).map((item) => ({
            value: item.id,
            label: `${item.shortId} ${item.title}`,
          }))
  const loading = useSourceConnection
    ? refType === 'branch'
      ? sourceBranchesQuery.isFetching
      : refType === 'tag'
        ? sourceTagsQuery.isFetching
        : sourceCommitsQuery.isFetching
    : refType === 'branch'
      ? branchesQuery.isFetching
      : refType === 'tag'
        ? tagsQuery.isFetching
        : commitsQuery.isFetching

  return (
    <div className="soha-application-delivery-repository-ref">
      <Form.Item name={['repositoryRefs', index, 'repositoryId']} hidden>
        <Input />
      </Form.Item>
      <div className="soha-application-delivery-repository-ref__identity">
        <Text strong>{repository?.name || binding.repositoryId}</Text>
        <Text type="secondary">
          {binding.checkoutPath || (index === 0 ? '.' : `repository-${index + 1}`)}
        </Text>
      </div>
      <Form.Item
        name={['repositoryRefs', index, 'refType']}
        label="版本类型"
        rules={[{ required: true, message: '请选择版本类型' }]}
      >
        <Select
          options={REF_TYPE_OPTIONS.filter(
            (item) => item.value !== 'commit' || binding.allowCommitSelection,
          )}
        />
      </Form.Item>
      <Form.Item
        name={['repositoryRefs', index, 'refName']}
        label="分支 / Tag / Commit"
        rules={[{ required: true, message: '请选择或输入版本' }]}
      >
        {canBrowseRefs ? (
          <Select
            allowClear
            showSearch={{ optionFilterProp: 'label' }}
            loading={loading}
            options={referenceOptions}
          />
        ) : (
          <Input placeholder={binding.defaultBranch || repository?.defaultBranch || 'main'} />
        )}
      </Form.Item>
    </div>
  )
}
