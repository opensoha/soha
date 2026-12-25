import type { MutableRefObject } from 'react'
import { Button, Form, Modal, Space, type FormInstance } from 'antd'
import type { UseMutationResult } from '@tanstack/react-query'
import { ContextFeedback } from '@/components/context-feedback'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { MutationFeedback } from '@/components/request-feedback'
import { isApiError } from '@/services/api-error'
import { writeOutcomeUnknown } from '@/utils/query-feedback'
import {
  ApplicationCenterModals,
  type useApplicationCenterState,
} from '../../application-center-model'
import { buildSourceRepositoryBindings as buildRepositoryBindings } from '../../service-setup'
import type { BuildSource, DeliveryApplication, DeliveryRepository } from '../../types'
import { BuildSourceFields } from '../build-source-fields'
import { RepositoryFields } from '../repository-fields'
import type { BuildSourceFormValues, RepositoryFormValues } from './settings-helpers'

export function SettingsModals({
  applicationId,
  application,
  repositories,
  repositoriesLoading,
  managementState,
  repositoryModalVisible,
  editingRepositoryId,
  repositoryBindingTarget,
  repositoryForm,
  createRepositoryMutation,
  updateRepositoryMutation,
  onCloseRepositoryModal,
  onOpenRepositoryModal,
  buildSourceModalVisible,
  editingBuildSourceId,
  buildSourceDraft,
  buildSourceApplication,
  buildSourceForm,
  appConfigSubmitting,
  reloadBuildSource,
  onCloseBuildSourceModal,
}: {
  applicationId: string
  application: DeliveryApplication
  repositories: DeliveryRepository[]
  repositoriesLoading: boolean
  managementState: ReturnType<typeof useApplicationCenterState>
  repositoryModalVisible: boolean
  editingRepositoryId: string
  repositoryBindingTarget: number | null
  repositoryForm: FormInstance<RepositoryFormValues>
  createRepositoryMutation: UseMutationResult<
    DeliveryRepository,
    Error,
    Partial<DeliveryRepository> & { applicationIds?: string[] }
  >
  updateRepositoryMutation: UseMutationResult<
    DeliveryRepository,
    Error,
    { id: string; payload: Partial<DeliveryRepository> & { applicationIds?: string[] } }
  >
  onCloseRepositoryModal: () => void
  onOpenRepositoryModal: (repositoryId?: string, bindingTarget?: number | null) => void
  buildSourceModalVisible: boolean
  editingBuildSourceId: string
  buildSourceDraft: BuildSourceFormValues | null
  buildSourceApplication: DeliveryApplication | null
  buildSourceForm: FormInstance<BuildSourceFormValues>
  appConfigSubmitting: MutableRefObject<boolean>
  reloadBuildSource: UseMutationResult<DeliveryApplication, Error, void>
  onCloseBuildSourceModal: () => void
}) {
  return (
    <>
      <Modal
        title={
          editingRepositoryId
            ? '编辑代码仓库'
            : repositoryBindingTarget !== null
              ? '从代码源接入仓库'
              : '添加代码仓库'
        }
        open={repositoryModalVisible}
        footer={null}
        destroyOnHidden
        width={720}
        onCancel={onCloseRepositoryModal}
        style={viewportModalStyle}
        styles={operationModalStyles}
      >
        <Form
          form={repositoryForm}
          layout="vertical"
          onFinish={(values) => {
            const payload = {
              ...values,
              applicationIds: [applicationId],
              gitlabProjectId: values.provider === 'gitlab' ? values.gitlabProjectId : undefined,
              sourceConnectionId:
                values.provider === 'git' ? undefined : values.sourceConnectionId || undefined,
              providerRepositoryId:
                values.provider === 'git' ? undefined : values.providerRepositoryId || undefined,
            }
            if (editingRepositoryId)
              updateRepositoryMutation.mutate({ id: editingRepositoryId, payload })
            else createRepositoryMutation.mutate(payload)
          }}
        >
          <RepositoryFields form={repositoryForm} active={repositoryModalVisible} />
          <div className="soha-form-actions">
            <Button onClick={onCloseRepositoryModal}>取消</Button>
            <Button
              htmlType="submit"
              type="primary"
              loading={createRepositoryMutation.isPending || updateRepositoryMutation.isPending}
            >
              保存
            </Button>
          </div>
        </Form>
      </Modal>
      <Modal
        title={editingBuildSourceId ? '编辑构建' : '添加构建'}
        open={buildSourceModalVisible}
        footer={
          <Space size={8}>
            <Button onClick={onCloseBuildSourceModal}>取消</Button>
            <Button
              onClick={() => buildSourceForm.submit()}
              type="primary"
              disabled={writeOutcomeUnknown(managementState.updateAppMutation.error)}
              loading={managementState.updateAppMutation.isPending}
            >
              保存
            </Button>
          </Space>
        }
        centered
        className="soha-build-config-modal"
        classNames={{
          container: 'soha-build-config-modal__container',
          body: 'soha-build-config-modal__body',
          header: 'soha-build-config-modal__header',
          footer: 'soha-build-config-modal__footer',
        }}
        destroyOnHidden
        width={920}
        onCancel={onCloseBuildSourceModal}
        style={viewportModalStyle}
        styles={operationModalStyles}
      >
        <MutationFeedback
          operations={[
            {
              mutation: managementState.updateAppMutation,
              label: '保存构建配置',
              target: managementState.updateAppMutation.variables?.id,
            },
          ]}
        />
        <Form
          form={buildSourceForm}
          layout="vertical"
          initialValues={buildSourceDraft ?? undefined}
          onFinish={() => {
            if (
              appConfigSubmitting.current ||
              managementState.updateAppMutation.isPending ||
              writeOutcomeUnknown(managementState.updateAppMutation.error)
            )
              return
            appConfigSubmitting.current = true
            const values = buildSourceForm.getFieldsValue(true) as BuildSourceFormValues
            const snapshot = buildSourceApplication ?? application
            const sources = [...(snapshot.buildSources ?? [])]
            const repositoryBindings = buildRepositoryBindings(values)
            const source = {
              ...values,
              id: editingBuildSourceId || `source-${Date.now()}`,
              config: {
                ...values.config,
                repositoryId: repositoryBindings[0]?.repositoryId,
                repositoryBindings,
              },
            }
            const normalized = (
              source.isDefault ? sources.map((item) => ({ ...item, isDefault: false })) : sources
            )
              .filter((item) => item.id !== source.id)
              .concat(source as BuildSource)
            managementState.updateAppMutation.mutate(
              {
                id: application.id,
                payload: {
                  ...snapshot,
                  expectedVersion: snapshot.version,
                  buildSources: normalized,
                },
              },
              {
                onSettled: () => {
                  appConfigSubmitting.current = false
                },
                onSuccess: () => {
                  onCloseBuildSourceModal()
                },
              },
            )
          }}
        >
          {isApiError(managementState.updateAppMutation.error) &&
          (managementState.updateAppMutation.error.status === 409 ||
            writeOutcomeUnknown(managementState.updateAppMutation.error)) ? (
            <ContextFeedback
              type="warning"
              title={
                writeOutcomeUnknown(managementState.updateAppMutation.error)
                  ? '保存结果待核对'
                  : '应用配置已被其他人更新'
              }
              description="当前草稿已保留。重新加载会放弃本次修改并载入最新配置。"
              action={
                <Button
                  loading={reloadBuildSource.isPending}
                  onClick={() => reloadBuildSource.mutate()}
                >
                  重新加载构建
                </Button>
              }
            />
          ) : null}
          <BuildSourceFields
            applicationId={applicationId}
            form={buildSourceForm}
            repositories={repositories}
            repositoriesLoading={repositoriesLoading}
            onConnectRepository={(index) => onOpenRepositoryModal('', index)}
          />
        </Form>
      </Modal>
      <ApplicationCenterModals state={managementState} useModal />
    </>
  )
}
