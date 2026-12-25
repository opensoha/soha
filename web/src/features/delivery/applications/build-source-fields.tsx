import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { useConfirmDialog } from '@/components/use-confirm-dialog'
import { readableQueryData } from '@/utils/query-feedback'
import { useEffect, useRef } from 'react'
import {
  Button,
  Card,
  Form,
  Input,
  Segmented,
  Select,
  Space,
  Switch,
  Typography,
  type FormInstance,
} from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery } from '@tanstack/react-query'
import { ManagementIconButton } from '@/components/management-list'
import { deliveryQueries } from '../queries'
import { RepositoryAnalysis } from './repository-analysis'
import { ExternalPipelineFields } from '../external-pipeline-fields'
import { BuildpacksFields } from './buildpacks-fields'
import { ParameterField } from './deployment-template-fields'
import type {
  BuildRepositoryBinding,
  BuildSource,
  DeliveryRepository,
  TemplateParameterSchema,
} from '../types'

const { Text } = Typography
type BuildOutputKind = NonNullable<BuildSource['outputKind']>

const OUTPUT_KIND_OPTIONS: Array<{ label: string; value: BuildOutputKind }> = [
  { label: '容器镜像', value: 'oci_image' },
  { label: '通用文件包', value: 'file_artifact' },
  { label: 'App 安装包', value: 'app_package' },
]

function mapEntries(value?: Record<string, string>) {
  return Object.entries(value ?? {}).map(([key, item]) => `${key}=${item}`)
}

function KeyValueTagSelect({
  value,
  onChange,
  placeholder,
  normalizeKey,
}: {
  value?: Record<string, string>
  onChange?: (value?: Record<string, string>) => void
  placeholder: string
  normalizeKey?: (value: string) => string
}) {
  return (
    <Select
      mode="tags"
      value={mapEntries(value)}
      placeholder={placeholder}
      tokenSeparators={[',', '，']}
      onChange={(items: string[]) => {
        const next = Object.fromEntries(
          items.flatMap((item) => {
            const separator = item.indexOf('=')
            if (separator <= 0) return []
            const rawKey = item.slice(0, separator).trim()
            const itemValue = item.slice(separator + 1).trim()
            const key = normalizeKey ? normalizeKey(rawKey) : rawKey
            return key && itemValue ? [[key, itemValue]] : []
          }),
        )
        onChange?.(Object.keys(next).length ? next : undefined)
      }}
      options={[]}
    />
  )
}

export function BuildSourceFields({
  applicationId,
  form,
  prefix = [],
  repositories,
  repositoriesLoading = false,
  onConnectRepository,
  section = 'all',
}: {
  applicationId?: string
  form: FormInstance
  prefix?: (string | number)[]
  repositories: DeliveryRepository[]
  repositoriesLoading?: boolean
  onConnectRepository?: (index: number) => void
  section?: 'all' | 'repositories' | 'build'
}) {
  const fieldName = (...path: (string | number)[]) => [...prefix, ...path]
  const buildSourceType =
    Form.useWatch(fieldName('type'), { form, preserve: true }) ??
    form.getFieldValue(fieldName('type')) ??
    'repo_dockerfile'
  const outputKind = (Form.useWatch(fieldName('outputKind'), { form, preserve: true }) ??
    form.getFieldValue(fieldName('outputKind')) ??
    'oci_image') as BuildOutputKind
  const containerOutput = outputKind === 'oci_image'
  const buildSourceRepositoryBindings = Form.useWatch(fieldName('config', 'repositoryBindings'), {
    form,
    preserve: true,
  }) as BuildRepositoryBinding[] | undefined
  const templateId = Form.useWatch(fieldName('config', 'buildTemplateId'), {
    form,
    preserve: true,
  }) as string | undefined
  const buildTemplatesQuery = useQuery(
    deliveryQueries.buildTemplates.list(buildSourceType === 'platform_build_template'),
  )
  const templateVersion = Form.useWatch(fieldName('config', 'buildTemplateVersion'), {
    form,
    preserve: true,
  }) as number | undefined
  const versionsQuery = useQuery(
    deliveryQueries.buildTemplates.versions(
      templateId ?? '',
      buildSourceType === 'platform_build_template',
    ),
  )
  const selectedBuildTemplate = readableQueryData(versionsQuery)?.find(
    (item) => item.publishedVersion === templateVersion,
  )
  const variablesPath = JSON.stringify([...prefix, 'config', 'variables'])
  const initializedTemplate = useRef('')
  const confirmDialog = useConfirmDialog()
  useEffect(() => {
    if (containerOutput || ['platform_build_template', 'repo_dockerfile'].includes(buildSourceType))
      return
    form.setFieldValue(fieldName('type'), 'repo_dockerfile')
  }, [buildSourceType, containerOutput, form, prefix])
  useEffect(() => {
    if (!selectedBuildTemplate) return
    const selection = `${variablesPath}:${selectedBuildTemplate.id}:${selectedBuildTemplate.publishedVersion}`
    if (initializedTemplate.current === selection) return
    const path = JSON.parse(variablesPath) as (string | number)[]
    const current = form.getFieldValue(path) ?? {}
    form.setFieldValue(path, {
      ...selectedBuildTemplate.defaultVariables,
      ...Object.fromEntries(
        Object.entries(current).filter(
          ([key]) => key in (selectedBuildTemplate.variableSchema ?? {}),
        ),
      ),
    })
    initializedTemplate.current = selection
  }, [form, selectedBuildTemplate, variablesPath])
  return (
    <div className="soha-application-service-editor">
      {applicationId && section !== 'repositories' && buildSourceType !== 'external_pipeline' ? (
        <RepositoryAnalysis
          key={applicationId}
          applicationId={applicationId}
          repositories={repositories.filter((repository) =>
            repository.applicationIds?.includes(applicationId),
          )}
        />
      ) : null}
      {section !== 'repositories' && buildSourceType === 'external_pipeline' ? (
        <ContextFeedback
          type="info"
          showIcon
          title="使用已接入的 GitLab 仓库。运行时固定源码提交和受保护标签；产物核验、运行跟踪与取消确认由 Soha 完成。"
        />
      ) : null}
      {section !== 'repositories' ? (
        <section className="soha-application-service-editor-section">
          <div className="soha-application-service-editor-section__head">
            <span className="soha-application-service-editor-section__identity">
              <Text strong>基础信息</Text>
              <Text type="secondary">定义构建方式与默认产物</Text>
            </span>
          </div>
          <div className="soha-application-service-form-grid">
            <Form.Item name={fieldName('name')} label="名称" rules={[{ required: true }]}>
              <Input />
            </Form.Item>
            <Form.Item name={fieldName('type')} label="构建方式" rules={[{ required: true }]}>
              <Select
                onChange={(type) => {
                  const config = form.getFieldValue(fieldName('config')) ?? {}
                  if (type === 'external_pipeline') {
                    form.setFieldValue(fieldName('config'), {
                      repositoryBindings: (config.repositoryBindings ?? []).map(
                        (binding: BuildRepositoryBinding) => ({ ...binding, submodules: false }),
                      ),
                      variables: config.variables,
                      buildArgs: config.buildArgs,
                      externalPipeline: config.externalPipeline ?? { provider: 'gitlab' },
                    })
                  } else if (config.externalPipeline) {
                    form.setFieldValue(fieldName('config', 'externalPipeline'), undefined)
                  }
                }}
                options={
                  containerOutput
                    ? [
                        { value: 'repo_dockerfile', label: '仓库 Dockerfile' },
                        { value: 'platform_build_template', label: '平台构建模板' },
                        { value: 'repo_buildpacks', label: 'Buildpacks 自动构建' },
                        {
                          value: 'external_pipeline',
                          label: 'GitLab CI',
                        },
                      ]
                    : [
                        { value: 'repo_dockerfile', label: '命令构建' },
                        { value: 'platform_build_template', label: '平台构建模板' },
                      ]
                }
              />
            </Form.Item>
            <Form.Item name={fieldName('outputKind')} label="输出产物类型" initialValue="oci_image">
              <Segmented
                block
                name={fieldName('outputKind').map(String).join('.')}
                options={OUTPUT_KIND_OPTIONS}
              />
            </Form.Item>
            {containerOutput ? (
              <Form.Item
                name={fieldName('buildImage')}
                label="产物镜像"
                extra="构建完成后自动推送产物镜像"
              >
                <Input />
              </Form.Item>
            ) : null}
            <Form.Item name={fieldName('defaultTag')} label="默认 Tag">
              <Input />
            </Form.Item>
            <Form.Item name={fieldName('isDefault')} label="默认构建源" valuePropName="checked">
              <Switch />
            </Form.Item>
            <Form.Item name={fieldName('enabled')} label="启用" valuePropName="checked">
              <Switch />
            </Form.Item>
          </div>
        </section>
      ) : null}

      {section !== 'build' ? (
        <section className="soha-application-service-editor-section">
          <Form.List name={fieldName('config', 'repositoryBindings')}>
            {(fields, { add, remove }) => (
              <div className="soha-application-build-repository-editor">
                <div className="soha-application-service-editor-section__head">
                  <span className="soha-application-service-editor-section__identity">
                    <Text strong>源码仓库</Text>
                    <Text type="secondary">
                      {buildSourceType === 'external_pipeline'
                        ? '绑定一个 GitLab 源码仓库；其他检出由受保护的 CI 定义管理'
                        : '多仓库独立检出；运行工作流时逐仓选择版本'}
                    </Text>
                  </span>
                  <Space>
                    <Button
                      size="small"
                      icon={<AnimatedIcon name="link" />}
                      onClick={() => onConnectRepository?.(fields[0]?.name ?? 0)}
                    >
                      从代码源接入
                    </Button>
                    <Button
                      size="small"
                      icon={<AnimatedIcon name="plus" />}
                      disabled={buildSourceType === 'external_pipeline' && fields.length >= 1}
                      onClick={() =>
                        add({
                          checkoutPath:
                            fields.length === 0 ? '.' : `repository-${fields.length + 1}`,
                          allowCommitSelection: false,
                          submodules: false,
                        })
                      }
                    >
                      添加检出项
                    </Button>
                  </Space>
                </div>
                {fields.map((field, index) => {
                  const binding = buildSourceRepositoryBindings?.[field.name]
                  const repository = repositories.find((item) => item.id === binding?.repositoryId)
                  return (
                    <Card
                      key={field.key}
                      size="small"
                      className="soha-application-build-repository-editor__item"
                      title={`检出项 ${index + 1}`}
                      extra={
                        fields.length > 1 ? (
                          <ManagementIconButton
                            aria-label={`移除检出项 ${index + 1}`}
                            danger
                            icon={<AnimatedIcon name="minus-circle" />}
                            size="small"
                            tooltip="移除检出项"
                            onClick={() => remove(field.name)}
                          />
                        ) : null
                      }
                    >
                      <div className="soha-application-service-form-grid">
                        <Form.Item
                          name={[field.name, 'repositoryId']}
                          label="已接入仓库"
                          rules={[{ required: true, message: '请选择已接入仓库' }]}
                        >
                          <Select
                            showSearch={{ optionFilterProp: 'label' }}
                            loading={repositoriesLoading}
                            placeholder="选择已接入当前应用的仓库"
                            notFoundContent={
                              repositoriesLoading ? (
                                '正在加载仓库…'
                              ) : (
                                <Button
                                  type="link"
                                  size="small"
                                  onMouseDown={(event) => event.preventDefault()}
                                  onClick={() => onConnectRepository?.(field.name)}
                                >
                                  未找到仓库，从代码源接入
                                </Button>
                              )
                            }
                            options={repositories.map((item) => ({
                              value: item.id,
                              label: `${item.name} · ${item.path}`,
                              disabled: buildSourceRepositoryBindings?.some(
                                (current, currentIndex) =>
                                  currentIndex !== index && current?.repositoryId === item.id,
                              ),
                            }))}
                            onChange={(repositoryId) => {
                              const nextRepository = repositories.find(
                                (item) => item.id === repositoryId,
                              )
                              form.setFieldValue(
                                fieldName(
                                  'config',
                                  'repositoryBindings',
                                  field.name,
                                  'defaultBranch',
                                ),
                                nextRepository?.defaultBranch,
                              )
                            }}
                          />
                        </Form.Item>
                        <Form.Item name={[field.name, 'checkoutPath']} label="检出目录">
                          <Input placeholder={index === 0 ? '.' : `repository-${index + 1}`} />
                        </Form.Item>
                        <Form.Item name={[field.name, 'defaultBranch']} label="默认分支">
                          <Input placeholder={repository?.defaultBranch || 'main'} />
                        </Form.Item>
                        <Form.Item
                          name={[field.name, 'allowCommitSelection']}
                          label="运行时允许选择 Commit"
                          valuePropName="checked"
                        >
                          <Switch />
                        </Form.Item>
                        <Form.Item
                          name={[field.name, 'submodules']}
                          label="拉取 Git Submodule"
                          valuePropName="checked"
                        >
                          <Switch disabled={buildSourceType === 'external_pipeline'} />
                        </Form.Item>
                      </div>
                      {repository ? (
                        <Text type="secondary">{`${repository.url} · ${repository.protocol.toUpperCase()}`}</Text>
                      ) : null}
                    </Card>
                  )
                })}
              </div>
            )}
          </Form.List>
        </section>
      ) : null}

      {section !== 'repositories' ? (
        <section className="soha-application-service-editor-section">
          <div className="soha-application-service-editor-section__head">
            <span className="soha-application-service-editor-section__identity">
              <Text strong>构建执行</Text>
              <Text type="secondary">配置所选方式的构建参数</Text>
            </span>
          </div>
          <div className="soha-application-service-form-grid">
            {containerOutput && buildSourceType === 'repo_buildpacks' ? (
              <BuildpacksFields applicationId={applicationId} form={form} prefix={prefix} />
            ) : null}
            {containerOutput && buildSourceType === 'repo_dockerfile' ? (
              <>
                <Form.Item name={fieldName('config', 'dockerfilePath')} label="Dockerfile">
                  <Input placeholder="Dockerfile" />
                </Form.Item>
                <Form.Item name={fieldName('config', 'contextDir')} label="构建上下文">
                  <Input placeholder="." />
                </Form.Item>
                <Form.Item name={fieldName('config', 'builderKind')} label="构建执行器">
                  <Select
                    options={[
                      { value: 'docker', label: 'Docker' },
                      { value: 'buildx', label: 'Docker Buildx' },
                      { value: 'kaniko', label: 'Kaniko' },
                    ]}
                  />
                </Form.Item>
              </>
            ) : null}
            {buildSourceType === 'platform_build_template' ? (
              <>
                <Form.Item
                  name={fieldName('config', 'buildTemplateId')}
                  label="构建模板"
                  rules={[{ required: true, message: '请选择构建模板' }]}
                >
                  <Select
                    loading={buildTemplatesQuery.isFetching}
                    options={(readableQueryData(buildTemplatesQuery) ?? [])
                      .filter(
                        (template) =>
                          template.id === templateId ||
                          (template.enabled &&
                            (template.publishedVersion ?? 0) > 0 &&
                            template.publicationState !== 'deprecated'),
                      )
                      .map((template) => ({
                        value: template.id,
                        label: template.name,
                        disabled: template.publicationState === 'deprecated' || !template.enabled,
                      }))}
                    onChange={(id) =>
                      form.setFieldValue(
                        fieldName('config', 'buildTemplateVersion'),
                        readableQueryData(buildTemplatesQuery)?.find((item) => item.id === id)
                          ?.publishedVersion,
                      )
                    }
                  />
                </Form.Item>
                {Object.entries(selectedBuildTemplate?.variableSchema ?? {}).map(([key, value]) => {
                  if (!value || typeof value !== 'object' || Array.isArray(value)) return null
                  const { required, title, label, ...field } = value as Record<string, unknown>
                  return (
                    <ParameterField
                      key={`${templateId}:${templateVersion}:${key}`}
                      name={fieldName('config', 'variables', key)}
                      field={field as TemplateParameterSchema}
                      label={String(title || label || key)}
                      required={Boolean(required)}
                    />
                  )
                })}
                <Form.Item
                  name={fieldName('config', 'buildTemplateVersion')}
                  hidden
                  rules={[{ required: true, message: '请选择已发布版本' }]}
                >
                  <Input />
                </Form.Item>
                <Form.Item label="固定版本">
                  <Select
                    aria-label="构建模板固定版本"
                    loading={versionsQuery.isFetching}
                    value={templateVersion}
                    options={readableQueryData(versionsQuery)?.map((item) => ({
                      value: item.publishedVersion,
                      label: `v${item.publishedVersion}`,
                    }))}
                    onChange={(version) => {
                      const next = readableQueryData(versionsQuery)?.find(
                        (item) => item.publishedVersion === version,
                      )
                      if (selectedBuildTemplate && next) {
                        void confirmDialog({
                          title: `确认将构建模板从 v${templateVersion} 改为 v${version}？`,
                          content: `当前版本：\n${JSON.stringify({ commands: selectedBuildTemplate.buildCommands, dockerfile: selectedBuildTemplate.dockerfileTemplate, variables: selectedBuildTemplate.variableSchema, defaults: selectedBuildTemplate.defaultVariables }, null, 2)}\n新版本：\n${JSON.stringify({ commands: next.buildCommands, dockerfile: next.dockerfileTemplate, variables: next.variableSchema, defaults: next.defaultVariables }, null, 2)}`,
                        }).then((ok) => {
                          if (ok) {
                            form.setFieldValue(fieldName('config', 'buildTemplateVersion'), version)
                          }
                        })
                        return
                      }
                      form.setFieldValue(fieldName('config', 'buildTemplateVersion'), version)
                    }}
                  />
                  <ReadFeedback query={versionsQuery} label="构建模板版本" />
                </Form.Item>
              </>
            ) : null}
            {containerOutput && buildSourceType === 'external_pipeline' ? (
              <ExternalPipelineFields prefix={fieldName('config', 'externalPipeline')} />
            ) : null}
          </div>
          {buildSourceType === 'platform_build_template' ? (
            <div className="soha-application-service-build-steps">
              <Text strong>构建步骤</Text>
              {selectedBuildTemplate?.buildCommands?.length ? (
                <ol>
                  {selectedBuildTemplate.buildCommands.map((command) => (
                    <li key={command}>
                      <code>{command}</code>
                    </li>
                  ))}
                </ol>
              ) : (
                <Text type="secondary">
                  {selectedBuildTemplate?.dockerfileTemplate
                    ? '使用模板 Dockerfile 构建并推送镜像。'
                    : '选择模板后显示执行命令。'}
                </Text>
              )}
            </div>
          ) : null}
        </section>
      ) : null}
      {section !== 'repositories' && !containerOutput ? (
        <section className="soha-application-service-editor-section">
          <div className="soha-application-service-editor-section__head">
            <span className="soha-application-service-editor-section__identity">
              <Text strong>非容器制品输出配置</Text>
              <Text type="secondary">声明文件路径、运行器能力与验签密钥范围</Text>
            </span>
          </div>
          <div className="soha-application-service-form-grid">
            <Form.Item
              name={fieldName('config', 'artifactOutputSpec', 'outputPaths')}
              label="输出文件路径"
              rules={[{ required: true, message: '请至少声明一个输出路径' }]}
            >
              <Select
                mode="tags"
                tokenSeparators={[',', '，']}
                placeholder="如 dist/*.apk, dist/app-linux-amd64.tar.gz"
              />
            </Form.Item>
            <Form.Item
              name={fieldName('config', 'artifactOutputSpec', 'storageIntegrationId')}
              label="对象存储目标"
              extra="留空使用平台默认对象存储"
            >
              <Input placeholder="系统软件存储集成 ID" />
            </Form.Item>
            <Form.Item
              name={fieldName('config', 'artifactOutputSpec', 'runnerLabels')}
              label="运行器能力标签"
              extra="使用 key=value，例如 os=darwin、tool.xcode=true"
            >
              <KeyValueTagSelect placeholder="输入 key=value 后回车" />
            </Form.Item>
            <Form.Item
              name={fieldName('config', 'artifactOutputSpec', 'requiredMetadataKeys')}
              label="必需文件元数据"
              extra={
                outputKind === 'app_package'
                  ? 'platform / arch / appVersion 默认必填；可补充签名、渠道等键。'
                  : '声明清单文件必须携带的元数据键。'
              }
            >
              <Select
                mode="tags"
                tokenSeparators={[',', '，']}
                placeholder="如 channel, buildNumber"
              />
            </Form.Item>
            <Form.Item
              name={fieldName('config', 'artifactOutputSpec', 'signingSecretRefs')}
              label="签名密钥引用"
              extra="使用 ALIAS=soha://secrets/...；签名密钥只会签发给管理员登记且允许 SecretLease 的可信 Runner。"
            >
              <KeyValueTagSelect
                placeholder="输入 ALIAS=soha://secrets/... 后回车"
                normalizeKey={(key) => key.toUpperCase()}
              />
            </Form.Item>
          </div>
          {buildSourceType !== 'platform_build_template' ? (
            <Form.List name={fieldName('config', 'buildCommands')}>
              {(fields, { add, remove }) => (
                <div className="soha-application-build-repository-editor">
                  <div className="soha-application-service-editor-section__head">
                    <span className="soha-application-service-editor-section__identity">
                      <Text strong>非容器构建命令</Text>
                      <Text type="secondary">按顺序执行 Gradle、Xcode、Go、pnpm 等命令</Text>
                    </span>
                    <Button size="small" icon={<AnimatedIcon name="plus" />} onClick={() => add('')}>
                      添加命令
                    </Button>
                  </div>
                  {fields.length ? (
                    fields.map((field, index) => (
                      <Space key={field.key} align="start" style={{ width: '100%' }}>
                        <Form.Item
                          name={field.name}
                          rules={[{ required: true, message: '请输入构建命令' }]}
                          style={{ flex: 1, marginBottom: 8 }}
                        >
                          <Input placeholder={index === 0 ? 'pnpm build' : 'go build ./...'} />
                        </Form.Item>
                        <ManagementIconButton
                          aria-label={`移除构建命令 ${index + 1}`}
                          danger
                          icon={<AnimatedIcon name="minus-circle" />}
                          tooltip="移除构建命令"
                          onClick={() => remove(field.name)}
                        />
                      </Space>
                    ))
                  ) : (
                    <Text type="secondary">尚未配置构建命令。</Text>
                  )}
                </div>
              )}
            </Form.List>
          ) : null}
        </section>
      ) : null}
    </div>
  )
}
