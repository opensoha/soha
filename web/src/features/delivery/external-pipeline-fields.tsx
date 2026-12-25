import { Form, Input, Select } from 'antd'
import { useQuery } from '@tanstack/react-query'
import { systemIntegrationQueries } from '@/features/settings'
import { deliveryQueries } from './queries'

export function ExternalPipelineFields({ prefix }: { prefix: (string | number)[] }) {
  const form = Form.useFormInstance()
  const fieldName = (name: string) => [...prefix, name]
  const provider = (Form.useWatch(fieldName('provider'), form) as string | undefined) ?? 'gitlab'
  const registriesQuery = useQuery(deliveryQueries.registries.list())
  const webhookIntegrationsQuery = useQuery(
    systemIntegrationQueries.list(
      { category: 'ci_cd', providerType: 'webhook', enabled: true },
      provider === 'webhook',
    ),
  )
  return (
    <>
      <Form.Item
        name={fieldName('provider')}
        label="CI 平台"
        initialValue="gitlab"
        rules={[{ required: true }]}
      >
        <Select
          options={[
            { value: 'gitlab', label: 'GitLab CI' },
            { value: 'github_actions', label: 'GitHub Actions' },
            { value: 'webhook', label: '通用签名 Webhook' },
          ]}
        />
      </Form.Item>
      {provider === 'github_actions' ? (
        <Form.Item
          name={fieldName('workflowFile')}
          label="Workflow 文件名"
          extra="位于 .github/workflows/ 下的文件名，例如 build.yml。"
          rules={[
            {
              required: true,
              whitespace: true,
              max: 255,
              pattern: /^[^/\\]+$/,
              message: '请输入不含路径分隔符的 Workflow 文件名',
            },
          ]}
        >
          <Input placeholder="build.yml" />
        </Form.Item>
      ) : null}
      {provider === 'webhook' ? (
        <Form.Item
          name={fieldName('webhookIntegrationId')}
          label="CI Webhook 集成"
          extra="在系统集成中配置 category=ci_cd、providerType=webhook 的签名连接。"
          rules={[{ required: true, message: '请选择已启用的 Webhook 流水线集成' }]}
          validateStatus={webhookIntegrationsQuery.isError ? 'error' : undefined}
          help={
            webhookIntegrationsQuery.isError ? webhookIntegrationsQuery.error.message : undefined
          }
        >
          <Select
            allowClear
            loading={webhookIntegrationsQuery.isFetching}
            placeholder="选择 Webhook CI 集成"
            notFoundContent="暂无启用的 ci_cd / webhook 集成，请前往系统集成配置"
            options={(webhookIntegrationsQuery.data ?? []).map((item) => ({
              value: item.id,
              label: item.name,
            }))}
          />
        </Form.Item>
      ) : null}
      <Form.Item
        name={fieldName('pipelineTag')}
        label="CI 定义标签"
        extra={
          provider === 'webhook'
            ? '传递给外部流水线的流程标识标签。'
            : '标签必须受保护，运行时会固定其实际提交。'
        }
        rules={[{ required: true, whitespace: true, max: 255 }]}
      >
        <Input placeholder="soha-build-v1" />
      </Form.Item>
      <Form.Item
        name={fieldName('artifactJob')}
        label="产物任务"
        extra="流水线中生成 soha-artifact.json 的 Job 名称。"
        rules={[{ required: true, whitespace: true, max: 255 }]}
      >
        <Input placeholder="publish" />
      </Form.Item>
      <Form.Item
        name={fieldName('registryId')}
        label="产物镜像仓库"
        rules={[{ required: true, message: '请选择用于核验产物的镜像仓库' }]}
        validateStatus={registriesQuery.isError ? 'error' : undefined}
        help={registriesQuery.isError ? registriesQuery.error.message : undefined}
      >
        <Select
          loading={registriesQuery.isFetching}
          options={registriesQuery.data?.map((item) => ({
            value: item.id,
            label: `${item.name} · ${item.endpoint}`,
          }))}
        />
      </Form.Item>
    </>
  )
}
