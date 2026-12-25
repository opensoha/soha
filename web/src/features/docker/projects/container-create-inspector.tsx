import { useEffect, useState } from 'react'
import {
  Button,
  Form,
  Input,
  InputNumber,
  Segmented,
  Select,
  Steps,
  Switch,
  Tabs,
  Typography,
} from 'antd'
import type { FormInstance } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import {
  ComputeFormInspector,
  ComputeFormSection,
  ComputeOperationFeedback,
} from '@/features/compute'
import { localeText, useI18n } from '@/i18n'
import type { DockerContainerStartInput, DockerProject, DockerProjectInput } from '../docker-types'
import { ARCHITECTURE_OPTIONS } from '../shared/ui'

const { Text } = Typography
const { TextArea } = Input

export type DockerDeployMode = 'single_container' | 'compose'

export type ContainerStartResourceFormValues = NonNullable<
  DockerContainerStartInput['resources']
> & {
  memoryMiB?: number
  memoryReservationMiB?: number
}

export interface ContainerStartFormValues extends Omit<DockerContainerStartInput, 'resources'> {
  resources?: ContainerStartResourceFormValues
}

export interface ComposeProjectFormValues extends DockerProjectInput {
  sourceConnectionId?: string
  sourceRepositoryId?: string
  sourceRevision?: string
  sourcePath?: string
}

export interface DockerContainerCreateFormValues
  extends
    Omit<ComposeProjectFormValues, 'sourceKind'>,
    Omit<
      ContainerStartFormValues,
      | 'sourceKind'
      | 'name'
      | 'hostId'
      | 'environment'
      | 'owner'
      | 'team'
      | 'ttlSeconds'
      | 'envContent'
    > {
  containerSourceKind?: 'image' | 'git_dockerfile'
  composeSourceKind?: string
}

interface DockerContainerCreateInspectorProps {
  open: boolean
  editing: DockerProject | null
  deployMode: DockerDeployMode
  onDeployModeChange: (mode: DockerDeployMode) => void
  canStartContainer: boolean
  canCreateProjects: boolean
  currentStep: number
  onCurrentStepChange: (step: number) => void
  form: FormInstance<DockerContainerCreateFormValues>
  initialValues: Partial<DockerContainerCreateFormValues>
  containerSourceKind: 'image' | 'git_dockerfile'
  onContainerSourceKindChange: (kind: 'image' | 'git_dockerfile') => void
  composeSourceKind: string
  hostOptions: Array<{ value: string; label: string }>
  onHostChange: (hostId?: string) => void
  ownerOptions: Array<{ value: string; label: string }>
  teamOptions: Array<{ value: string; label: string }>
  sourceConnectionOptions: Array<{ value: string; label: string }>
  sourceRepositoryOptions: Array<{ value: string; label: string }>
  sourceRevisionOptions: Array<{ value: string; label: string }>
  sourceConnectionsLoading: boolean
  sourceRepositoriesLoading: boolean
  sourceBranchesLoading: boolean
  canViewUsers: boolean
  canViewTeams: boolean
  canViewSourceControl: boolean
  onSelectRepository: (repositoryId: string) => void
  pending: boolean
  error?: Error | null
  errorTarget?: string
  onStartContainer: (values: ContainerStartFormValues) => void
  onSaveProject: (values: ComposeProjectFormValues) => void
  onClose: () => void
}

export function DockerContainerCreateInspector({
  open,
  editing,
  deployMode,
  onDeployModeChange,
  canStartContainer,
  canCreateProjects,
  currentStep,
  onCurrentStepChange,
  form,
  initialValues,
  containerSourceKind,
  onContainerSourceKindChange,
  composeSourceKind,
  hostOptions,
  onHostChange,
  ownerOptions,
  teamOptions,
  sourceConnectionOptions,
  sourceRepositoryOptions,
  sourceRevisionOptions,
  sourceConnectionsLoading,
  sourceRepositoriesLoading,
  sourceBranchesLoading,
  canViewUsers,
  canViewTeams,
  canViewSourceControl,
  onSelectRepository,
  pending,
  error,
  errorTarget,
  onStartContainer,
  onSaveProject,
  onClose,
}: DockerContainerCreateInspectorProps) {
  const { localeCode } = useI18n()
  const [dirty, setDirty] = useState(false)

  useEffect(() => {
    if (!open) {
      setDirty(false)
      return
    }
    setDirty(false)
    form.resetFields()
    form.setFieldsValue(initialValues)
  }, [editing, form, initialValues, open])

  const effectiveMode: DockerDeployMode = editing ? 'compose' : deployMode

  const singleContainerStep0Fields: Array<string | string[]> = [
    'containerSourceKind',
    'name',
    'hostId',
    'architecture',
    'image',
    ...(containerSourceKind === 'git_dockerfile'
      ? [
          ['gitBuild', 'repositoryUrl'],
          ['gitBuild', 'ref'],
          ['gitBuild', 'dockerfilePath'],
          ['gitBuild', 'contextDir'],
        ]
      : []),
  ]

  const composeStep0Fields: Array<string | string[]> = [
    'name',
    'hostId',
    'description',
    'environment',
    'owner',
    'team',
    'ttlSeconds',
  ]

  const handleNext = async () => {
    try {
      await form.validateFields(
        effectiveMode === 'single_container' ? singleContainerStep0Fields : composeStep0Fields,
      )
      onCurrentStepChange(1)
    } catch {
      /* Antd highlights invalid fields inline. */
    }
  }

  const handleSubmit = async () => {
    try {
      if (effectiveMode === 'single_container') {
        await form.validateFields([
          ...singleContainerStep0Fields,
          'ports',
          'volumes',
          'network',
          'restartPolicy',
          'environment',
          'owner',
          'team',
          'ttlSeconds',
          'command',
          'entrypoint',
          'environmentVariables',
          'resources',
          'envContent',
        ])
        const values = form.getFieldsValue(true) as DockerContainerCreateFormValues
        onStartContainer({
          ...values,
          sourceKind: values.containerSourceKind || 'image',
        } as ContainerStartFormValues)
        return
      }
      const composeStep1Fields: Array<string | string[]> =
        composeSourceKind === 'url'
          ? ['sourceRef']
          : composeSourceKind === 'git' && canViewSourceControl
            ? ['sourceConnectionId', 'sourceRepositoryId', 'sourceRevision', 'sourcePath']
            : ['composeContent']
      await form.validateFields([...composeStep0Fields, 'composeSourceKind', ...composeStep1Fields])
      const values = form.getFieldsValue(true) as DockerContainerCreateFormValues
      onSaveProject({
        ...values,
        sourceKind: values.composeSourceKind || 'inline_compose',
      } as ComposeProjectFormValues)
    } catch {
      /* Antd highlights invalid fields inline. */
    }
  }

  const primaryLabel =
    effectiveMode === 'single_container'
      ? localeText(localeCode, '创建并启动', 'Create & start')
      : editing
        ? localeText(localeCode, '保存', 'Save')
        : localeText(localeCode, '创建项目', 'Create project')

  const footer = (
    <div className="soha-compute-form-footer">
      {currentStep === 0 ? (
        <>
          <Button disabled={pending} onClick={onClose}>
            {localeText(localeCode, '取消', 'Cancel')}
          </Button>
          <Button type="primary" onClick={() => void handleNext()}>
            {localeText(localeCode, '下一步', 'Next')}
          </Button>
        </>
      ) : (
        <>
          <Button disabled={pending} onClick={() => onCurrentStepChange(0)}>
            {localeText(localeCode, '上一步', 'Back')}
          </Button>
          <Button type="primary" loading={pending} onClick={() => void handleSubmit()}>
            {primaryLabel}
          </Button>
        </>
      )}
    </div>
  )

  return (
    <ComputeFormInspector
      open={open}
      width={560}
      dataTestId="docker-container-create-inspector"
      dirty={dirty}
      submitting={pending}
      title={
        editing
          ? localeText(localeCode, '编辑 Compose 项目', 'Edit Compose project')
          : localeText(localeCode, '新建容器', 'Create container')
      }
      footer={footer}
      onClose={() => {
        if (!pending) {
          setDirty(false)
          onClose()
        }
      }}
    >
      <Steps
        size="small"
        current={currentStep}
        style={{ marginBottom: 16 }}
        items={
          effectiveMode === 'single_container'
            ? [
                { title: localeText(localeCode, '基础与镜像', 'Basics & image') },
                { title: localeText(localeCode, '端口、卷与运行配置', 'Ports, volumes & runtime') },
              ]
            : [
                { title: localeText(localeCode, '基础与项目设置', 'Basics & settings') },
                { title: localeText(localeCode, '编排内容', 'Compose source') },
              ]
        }
      />
      <ComputeOperationFeedback
        label={
          effectiveMode === 'single_container'
            ? localeText(localeCode, '启动容器', 'Start container')
            : localeText(localeCode, '保存项目', 'Save project')
        }
        pending={pending}
        error={error}
        target={errorTarget}
      />
      <Form<DockerContainerCreateFormValues>
        form={form}
        layout="vertical"
        preserve
        initialValues={initialValues}
        onValuesChange={() => setDirty(true)}
      >
        <div hidden={currentStep !== 0}>
          {!editing ? (
            <ComputeFormSection title={localeText(localeCode, '部署方式', 'Deployment mode')}>
              <Segmented
                block
                value={effectiveMode}
                onChange={(value) => {
                  const nextMode = value as DockerDeployMode
                  onDeployModeChange(nextMode)
                  onCurrentStepChange(0)
                }}
                options={[
                  {
                    value: 'single_container',
                    label: localeText(localeCode, '单容器', 'Single container'),
                    icon: <AnimatedIcon name="box" />,
                    disabled: !canStartContainer,
                  },
                  {
                    value: 'compose',
                    label: localeText(localeCode, 'Compose 编排', 'Compose stack'),
                    icon: <AnimatedIcon name="layers" />,
                    disabled: !canCreateProjects,
                  },
                ]}
              />
            </ComputeFormSection>
          ) : null}

          <ComputeFormSection
            title={localeText(localeCode, '应用与目标', 'Application and target')}
          >
            <div className="soha-form-grid-2">
              <Form.Item
                name="name"
                label={localeText(localeCode, '应用名称', 'Application name')}
                rules={[{ required: true }]}
              >
                <Input placeholder="preview-api" />
              </Form.Item>
              <Form.Item
                name="hostId"
                label={localeText(localeCode, 'Docker 主机', 'Docker host')}
                rules={[{ required: true }]}
              >
                <Select
                  showSearch={{ optionFilterProp: 'label' }}
                  options={hostOptions}
                  onChange={onHostChange}
                />
              </Form.Item>
              {effectiveMode === 'single_container' ? (
                <Form.Item
                  name="architecture"
                  label={localeText(localeCode, '架构', 'Architecture')}
                >
                  <Select options={ARCHITECTURE_OPTIONS} />
                </Form.Item>
              ) : null}
            </div>
            {effectiveMode === 'compose' ? (
              <Form.Item name="description" label={localeText(localeCode, '描述', 'Description')}>
                <TextArea rows={3} maxLength={1000} showCount />
              </Form.Item>
            ) : null}
          </ComputeFormSection>

          {effectiveMode === 'single_container' ? (
            <>
              <ComputeFormSection title={localeText(localeCode, '来源方式', 'Source type')}>
                <Form.Item
                  name="containerSourceKind"
                  label={localeText(localeCode, '应用来源', 'Application source')}
                  rules={[{ required: true }]}
                >
                  <Segmented
                    block
                    onChange={(value) =>
                      onContainerSourceKindChange(value as 'image' | 'git_dockerfile')
                    }
                    options={[
                      {
                        value: 'image',
                        label: localeText(localeCode, '已有镜像', 'Existing image'),
                        icon: <AnimatedIcon name="cloud" />,
                      },
                      {
                        value: 'git_dockerfile',
                        label: localeText(localeCode, 'Git 构建', 'Git build'),
                        icon: <AnimatedIcon name="git-branch" />,
                      },
                    ]}
                  />
                </Form.Item>
              </ComputeFormSection>

              <ComputeFormSection title={localeText(localeCode, '镜像与构建', 'Image and build')}>
                <Form.Item
                  name="image"
                  label={
                    containerSourceKind === 'git_dockerfile'
                      ? localeText(localeCode, '构建镜像', 'Build image')
                      : localeText(localeCode, '镜像', 'Image')
                  }
                  rules={[{ required: true }]}
                >
                  <Input
                    placeholder={
                      containerSourceKind === 'git_dockerfile'
                        ? 'preview-api:git-main'
                        : 'nginx:alpine'
                    }
                  />
                </Form.Item>
                {containerSourceKind === 'git_dockerfile' ? (
                  <>
                    <Form.Item
                      name={['gitBuild', 'repositoryUrl']}
                      label={localeText(localeCode, 'Git 仓库', 'Git repository')}
                      rules={[
                        { required: true },
                        {
                          pattern: /^(https?|ssh):\/\/[^\s]+$/i,
                          message: localeText(
                            localeCode,
                            '请输入有效的仓库 URL',
                            'Enter a valid repository URL',
                          ),
                        },
                      ]}
                    >
                      <Input placeholder="https://github.com/org/repository.git" />
                    </Form.Item>
                    <div className="soha-form-grid-3">
                      <Form.Item
                        name={['gitBuild', 'ref']}
                        label={localeText(
                          localeCode,
                          '分支 / Tag / Commit',
                          'Branch / Tag / Commit',
                        )}
                        rules={[{ required: true }]}
                      >
                        <Input placeholder="main" />
                      </Form.Item>
                      <Form.Item
                        name={['gitBuild', 'dockerfilePath']}
                        label="Dockerfile"
                        rules={[{ required: true }]}
                      >
                        <Input placeholder="Dockerfile" />
                      </Form.Item>
                      <Form.Item
                        name={['gitBuild', 'contextDir']}
                        label={localeText(localeCode, '构建目录', 'Build context')}
                        rules={[{ required: true }]}
                      >
                        <Input placeholder="." />
                      </Form.Item>
                    </div>
                    <div className="soha-form-grid-2">
                      <Form.Item
                        name={['gitBuild', 'pull']}
                        label={localeText(localeCode, '拉取最新基础镜像', 'Pull latest base image')}
                        valuePropName="checked"
                      >
                        <Switch />
                      </Form.Item>
                      <Form.Item
                        name={['gitBuild', 'noCache']}
                        label={localeText(localeCode, '禁用构建缓存', 'Disable build cache')}
                        valuePropName="checked"
                      >
                        <Switch />
                      </Form.Item>
                    </div>
                  </>
                ) : (
                  <Form.Item
                    name="imagePullPolicy"
                    label={localeText(localeCode, '拉取策略', 'Pull policy')}
                  >
                    <Select
                      allowClear
                      options={['always', 'missing', 'never'].map((item) => ({
                        value: item,
                        label: item,
                      }))}
                    />
                  </Form.Item>
                )}
              </ComputeFormSection>
            </>
          ) : (
            <ComputeFormSection title={localeText(localeCode, '项目设置', 'Project settings')}>
              <div className="soha-form-grid-2">
                <Form.Item name="environment" label={localeText(localeCode, '环境', 'Environment')}>
                  <Input />
                </Form.Item>
                <Form.Item name="owner" label={localeText(localeCode, '负责人', 'Owner')}>
                  <Select
                    allowClear
                    disabled={!canViewUsers}
                    showSearch={{ optionFilterProp: 'label' }}
                    options={ownerOptions}
                  />
                </Form.Item>
                <Form.Item name="team" label={localeText(localeCode, '团队', 'Team')}>
                  <Select
                    allowClear
                    disabled={!canViewTeams}
                    showSearch={{ optionFilterProp: 'label' }}
                    options={teamOptions}
                  />
                </Form.Item>
                <Form.Item
                  name="ttlSeconds"
                  label={localeText(localeCode, 'TTL 秒数', 'TTL seconds')}
                  rules={[
                    {
                      required: true,
                      message: localeText(localeCode, '请输入 TTL', 'Enter a TTL'),
                    },
                  ]}
                >
                  <InputNumber id="ttlSeconds" min={60} precision={0} className="soha-full-width" />
                </Form.Item>
              </div>
            </ComputeFormSection>
          )}
        </div>

        <div hidden={currentStep !== 1}>
          {effectiveMode === 'single_container' ? (
            <>
              <ComputeFormSection title={localeText(localeCode, '端口与暴露', 'Ports & exposure')}>
                <Form.List name="ports">
                  {(fields, { add, remove }) => (
                    <div className="soha-stack-md">
                      {fields.map((field, index) => (
                        <div key={field.key} className="soha-bordered-box">
                          <div className="soha-mb-sm soha-row-between">
                            <Text strong>
                              {localeText(localeCode, `端口 ${index + 1}`, `Port ${index + 1}`)}
                            </Text>
                            {fields.length > 1 ? (
                              <Button
                                type="text"
                                danger
                                icon={<AnimatedIcon name="minus-circle" />}
                                onClick={() => remove(field.name)}
                              />
                            ) : null}
                          </div>
                          <div className="soha-form-grid-2">
                            <Form.Item
                              name={[field.name, 'name']}
                              label={localeText(localeCode, '名称', 'Name')}
                            >
                              <Input placeholder="http" />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'hostIp']}
                              label={localeText(localeCode, '监听 IP', 'Listen IP')}
                            >
                              <Input placeholder="0.0.0.0" />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'containerPort']}
                              label={localeText(localeCode, '容器端口', 'Container port')}
                              rules={[{ required: true }]}
                            >
                              <InputNumber min={1} max={65535} className="soha-full-width" />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'hostPort']}
                              label={localeText(localeCode, '主机端口', 'Host port')}
                              rules={[{ required: true }]}
                            >
                              <InputNumber min={1} max={65535} className="soha-full-width" />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'protocol']}
                              label={localeText(localeCode, '协议', 'Protocol')}
                            >
                              <Select
                                options={[
                                  { value: 'tcp', label: 'tcp' },
                                  { value: 'udp', label: 'udp' },
                                ]}
                              />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'exposureScope']}
                              label={localeText(localeCode, '暴露范围', 'Exposure')}
                            >
                              <Select
                                options={['internal', 'vpn', 'public'].map((item) => ({
                                  value: item,
                                  label: item,
                                }))}
                              />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'domainName']}
                              label={localeText(localeCode, '访问域名', 'Domain name')}
                            >
                              <Input placeholder="preview.internal.example.com" />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'domainScheme']}
                              label={localeText(localeCode, '域名协议', 'Scheme')}
                            >
                              <Select
                                options={[
                                  { value: 'http', label: 'http' },
                                  { value: 'https', label: 'https' },
                                ]}
                              />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'domainTlsEnabled']}
                              label="TLS"
                              valuePropName="checked"
                            >
                              <Switch />
                            </Form.Item>
                          </div>
                        </div>
                      ))}
                      <Button
                        type="dashed"
                        icon={<AnimatedIcon name="plus" />}
                        onClick={() =>
                          add({
                            hostIp: '0.0.0.0',
                            protocol: 'tcp',
                            exposureScope: 'internal',
                            domainScheme: 'http',
                            domainTlsEnabled: false,
                          })
                        }
                      >
                        {localeText(localeCode, '添加端口', 'Add port')}
                      </Button>
                    </div>
                  )}
                </Form.List>
              </ComputeFormSection>

              <ComputeFormSection title={localeText(localeCode, '卷与网络', 'Volumes & network')}>
                <Form.List name="volumes">
                  {(fields, { add, remove }) => (
                    <div className="soha-stack-md">
                      {fields.map((field, index) => (
                        <div key={field.key} className="soha-bordered-box">
                          <div className="soha-mb-sm soha-row-between">
                            <Text strong>
                              {localeText(localeCode, `卷 ${index + 1}`, `Volume ${index + 1}`)}
                            </Text>
                            <Button
                              type="text"
                              danger
                              icon={<AnimatedIcon name="minus-circle" />}
                              onClick={() => remove(field.name)}
                            />
                          </div>
                          <div className="soha-form-grid-2">
                            <Form.Item
                              name={[field.name, 'name']}
                              label={localeText(localeCode, '名称', 'Name')}
                            >
                              <Input placeholder="data" />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'type']}
                              label={localeText(localeCode, '类型', 'Type')}
                            >
                              <Select
                                options={[
                                  { value: 'bind', label: 'bind' },
                                  { value: 'volume', label: 'volume' },
                                ]}
                              />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'source']}
                              label={localeText(localeCode, '来源', 'Source')}
                            >
                              <Input
                                placeholder={localeText(
                                  localeCode,
                                  '/data/app 或 app-data',
                                  '/data/app or app-data',
                                )}
                              />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'target']}
                              label={localeText(localeCode, '挂载路径', 'Mount path')}
                            >
                              <Input placeholder="/var/lib/app" />
                            </Form.Item>
                            <Form.Item
                              name={[field.name, 'readOnly']}
                              label={localeText(localeCode, '只读', 'Read-only')}
                              valuePropName="checked"
                            >
                              <Switch />
                            </Form.Item>
                          </div>
                        </div>
                      ))}
                      <Button
                        type="dashed"
                        icon={<AnimatedIcon name="plus" />}
                        onClick={() => add({ type: 'bind', readOnly: false })}
                      >
                        {localeText(localeCode, '添加卷', 'Add volume')}
                      </Button>
                    </div>
                  )}
                </Form.List>
                <Form.Item
                  name="network"
                  label={localeText(localeCode, '外部网络', 'External network')}
                >
                  <Input
                    placeholder={localeText(
                      localeCode,
                      'traefik 或已有 Docker network',
                      'traefik or an existing Docker network',
                    )}
                  />
                </Form.Item>
              </ComputeFormSection>

              <ComputeFormSection
                collapsible
                defaultCollapsed
                title={localeText(localeCode, '高级运行时配置', 'Advanced runtime settings')}
              >
                <div className="soha-form-grid-2">
                  <Form.Item
                    name="restartPolicy"
                    label={localeText(localeCode, '重启策略', 'Restart policy')}
                  >
                    <Select
                      options={['unless-stopped', 'always', 'on-failure', 'no'].map((item) => ({
                        value: item,
                        label: item,
                      }))}
                    />
                  </Form.Item>
                  <Form.Item
                    name="environment"
                    label={localeText(localeCode, '环境', 'Environment')}
                  >
                    <Input />
                  </Form.Item>
                  <Form.Item name="owner" label={localeText(localeCode, '负责人', 'Owner')}>
                    <Input />
                  </Form.Item>
                  <Form.Item name="team" label={localeText(localeCode, '团队', 'Team')}>
                    <Input />
                  </Form.Item>
                  <Form.Item
                    name="ttlSeconds"
                    label={localeText(localeCode, 'TTL 秒数', 'TTL seconds')}
                  >
                    <InputNumber min={0} className="soha-full-width" />
                  </Form.Item>
                  <Form.Item name="command" label={localeText(localeCode, '启动命令', 'Command')}>
                    <Input />
                  </Form.Item>
                  <Form.Item name="entrypoint" label="Entrypoint">
                    <Input />
                  </Form.Item>
                </div>
                <Form.List name="environmentVariables">
                  {(fields, { add, remove }) => (
                    <div className="soha-mb-md soha-stack-md">
                      {fields.map((field, index) => (
                        <div key={field.key} className="soha-docker-env-grid">
                          <Form.Item
                            name={[field.name, 'name']}
                            label={
                              index === 0 ? localeText(localeCode, '变量名', 'Variable') : undefined
                            }
                          >
                            <Input placeholder="APP_ENV" />
                          </Form.Item>
                          <Form.Item
                            name={[field.name, 'value']}
                            label={
                              index === 0 ? localeText(localeCode, '变量值', 'Value') : undefined
                            }
                          >
                            <Input />
                          </Form.Item>
                          <Button
                            className={index === 0 ? 'mt-8' : undefined}
                            type="text"
                            danger
                            icon={<AnimatedIcon name="minus-circle" />}
                            onClick={() => remove(field.name)}
                          />
                        </div>
                      ))}
                      <Button
                        type="dashed"
                        icon={<AnimatedIcon name="plus" />}
                        onClick={() => add({})}
                      >
                        {localeText(localeCode, '添加环境变量', 'Add environment variable')}
                      </Button>
                    </div>
                  )}
                </Form.List>
                <div className="soha-form-grid-3">
                  <Form.Item
                    name={['resources', 'cpus']}
                    label={localeText(localeCode, 'CPU 限制', 'CPU limit')}
                  >
                    <InputNumber min={0} step={0.1} className="soha-full-width" />
                  </Form.Item>
                  <Form.Item
                    name={['resources', 'memoryMiB']}
                    label={localeText(localeCode, '内存限制 MiB', 'Memory limit MiB')}
                  >
                    <InputNumber min={0} className="soha-full-width" />
                  </Form.Item>
                  <Form.Item
                    name={['resources', 'memoryReservationMiB']}
                    label={localeText(localeCode, '内存预留 MiB', 'Memory reservation MiB')}
                  >
                    <InputNumber min={0} className="soha-full-width" />
                  </Form.Item>
                </div>
                <Form.Item name="envContent" label=".env">
                  <TextArea rows={5} spellCheck={false} placeholder="KEY=value" />
                </Form.Item>
              </ComputeFormSection>
            </>
          ) : (
            <>
              <ContextFeedback
                showIcon
                type="info"
                style={{ marginBottom: 12 }}
                title={localeText(
                  localeCode,
                  '可点击右上角加宽按钮扩至 56% 以获得更宽的 YAML 编辑空间。',
                  'Use the widen button in the header to expand to 56% for YAML editing.',
                )}
              />
              <Form.Item
                name="composeSourceKind"
                label={localeText(localeCode, '来源类型', 'Source type')}
                rules={[{ required: true }]}
              >
                <Segmented
                  block
                  options={[
                    {
                      value: 'inline_compose',
                      label: localeText(localeCode, '在线编辑', 'Inline editor'),
                    },
                    { value: 'url', label: localeText(localeCode, '在线获取', 'Remote URL') },
                    {
                      value: 'git',
                      label: localeText(localeCode, 'Git 仓库', 'Git repository'),
                      disabled: !canViewSourceControl && editing?.sourceKind !== 'git',
                    },
                  ]}
                  onChange={(value) => {
                    if (value === 'inline_compose' || value === 'url') {
                      form.setFieldsValue({
                        sourceRef: undefined,
                        sourceConnectionId: undefined,
                        sourceRepositoryId: undefined,
                        sourceRevision: undefined,
                        sourcePath: undefined,
                      })
                    } else if (value === 'git') {
                      form.setFieldsValue({ sourcePath: 'compose.yaml' })
                    }
                  }}
                />
              </Form.Item>
              {composeSourceKind === 'inline_compose' ? (
                <Tabs
                  items={[
                    {
                      key: 'compose',
                      label: 'Compose',
                      children: (
                        <Form.Item name="composeContent" preserve rules={[{ required: true }]}>
                          <TextArea rows={14} spellCheck={false} />
                        </Form.Item>
                      ),
                    },
                    {
                      key: 'env',
                      label: '.env',
                      children: (
                        <Form.Item name="envContent" preserve>
                          <TextArea rows={10} spellCheck={false} />
                        </Form.Item>
                      ),
                    },
                  ]}
                />
              ) : null}
              {composeSourceKind === 'url' ? (
                <Form.Item
                  name="sourceRef"
                  label="Compose URL"
                  rules={[
                    { required: true, message: '请输入 Compose URL' },
                    { pattern: /^https:\/\//i, message: '仅支持 HTTPS URL' },
                  ]}
                >
                  <Input placeholder="https://example.com/compose.yaml" />
                </Form.Item>
              ) : null}
              {composeSourceKind === 'git' && canViewSourceControl ? (
                <div className="soha-form-grid-2">
                  <Form.Item
                    name="sourceConnectionId"
                    label={localeText(localeCode, '代码源', 'Source connection')}
                    rules={[{ required: true }]}
                  >
                    <Select
                      showSearch={{ optionFilterProp: 'label' }}
                      loading={sourceConnectionsLoading}
                      options={sourceConnectionOptions}
                      onChange={() =>
                        form.setFieldsValue({
                          sourceRepositoryId: undefined,
                          sourceRevision: undefined,
                        })
                      }
                    />
                  </Form.Item>
                  <Form.Item
                    name="sourceRepositoryId"
                    label={localeText(localeCode, 'Git 仓库', 'Git repository')}
                    rules={[{ required: true }]}
                  >
                    <Select
                      showSearch={{ optionFilterProp: 'label' }}
                      loading={sourceRepositoriesLoading}
                      options={sourceRepositoryOptions}
                      onChange={onSelectRepository}
                    />
                  </Form.Item>
                  <Form.Item
                    name="sourceRevision"
                    label={localeText(localeCode, '分支', 'Branch')}
                    rules={[{ required: true }]}
                  >
                    <Select
                      showSearch={{ optionFilterProp: 'label' }}
                      loading={sourceBranchesLoading}
                      options={sourceRevisionOptions}
                    />
                  </Form.Item>
                  <Form.Item
                    name="sourcePath"
                    label={localeText(localeCode, 'Compose 文件', 'Compose file')}
                    rules={[{ required: true }]}
                  >
                    <Input placeholder="compose.yaml" />
                  </Form.Item>
                </div>
              ) : null}
              {composeSourceKind === 'git' && !canViewSourceControl ? (
                <Form.Item label={localeText(localeCode, 'Git 来源', 'Git source')}>
                  <Input value={editing?.sourceRef} disabled />
                </Form.Item>
              ) : null}
            </>
          )}
        </div>
      </Form>
    </ComputeFormInspector>
  )
}
