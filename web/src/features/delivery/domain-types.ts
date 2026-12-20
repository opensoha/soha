import type {
  components as SohaAPIComponents,
  operations as SohaAPIOperations,
} from '@opensoha/contracts/gen/ts/sohaapi'
import type {
  Ingress,
  Pod,
  Service,
  WorkloadCondition,
  WorkloadContainer,
  WorkloadRelation,
} from '@/types/platform'

type SohaAPISchemas = SohaAPIComponents['schemas']
export type ResourceRelationsView = SohaAPISchemas['ResourceRelationsView']
export type ResourceRelationConfig = SohaAPISchemas['ResourceRelationConfig']
export type ResourceRelationNode = SohaAPISchemas['ResourceRelationNode']

export type DeliveryDocument = SohaAPISchemas['DeliveryDocument']
export type DeliveryDocumentKind = SohaAPISchemas['DeliveryDocumentKind']
export type DeliveryDocumentFile = SohaAPISchemas['DeliveryDocumentFile']
export type DeliveryDocumentPreviewInput = SohaAPISchemas['DeliveryDocumentPreviewInput']
export type DeliveryDocumentPreview = SohaAPISchemas['DeliveryDocumentPreview']
export type DeliveryDocumentDiagnostic = SohaAPISchemas['DeliveryDocumentDiagnostic']
export type DeliveryDocumentApplyInput = SohaAPISchemas['DeliveryDocumentApplyInput']
export type DeliveryDocumentImport = SohaAPISchemas['DeliveryDocumentImport']
export type DeliveryDocumentExport = SohaAPISchemas['DeliveryDocumentExport']
export type DeliveryDocumentSourceInfo = SohaAPISchemas['DeliveryDocumentSourceInfo']
export type ArtifactOutputSpec = SohaAPISchemas['ArtifactOutputSpec']
export type DeliveryBundlePackageFile = SohaAPISchemas['DeliveryBundlePackageFile']
export type DeliveryArtifactTraceResponse = SohaAPISchemas['DeliveryArtifactTraceResponse']
export type DeliveryArtifactTraceMatch = SohaAPISchemas['DeliveryArtifactTraceMatch']
export type DeliveryReleaseBundlePromoteRequest =
  SohaAPISchemas['DeliveryReleaseBundlePromoteRequest']
export type DeliveryReleaseBundleSignatureRequest =
  SohaAPISchemas['DeliveryReleaseBundleSignatureRequest']
export type DeliverySigningKey = SohaAPISchemas['DeliverySigningKey']
export type DeliverySigningKeyInput = SohaAPISchemas['DeliverySigningKeyInput']
export type DeliveryRunnerIdentity = SohaAPISchemas['DeliveryRunnerIdentity']
export type DeliveryRunnerIdentityInput = SohaAPISchemas['DeliveryRunnerIdentityInput']
export type DockerConfigFileMount = SohaAPISchemas['DockerConfigFileMount']
export type ArtifactChannelFileSelector = SohaAPISchemas['ArtifactChannelFileSelector']
export type ArtifactPublishConfiguration = SohaAPISchemas['ArtifactPublishConfiguration']
export type DeliveryComposeEndpoint = SohaAPISchemas['DeliveryComposeEndpoint']
export type DeliveryComposeContainer = SohaAPISchemas['DeliveryComposeContainer']
export type DeliveryComposeRuntime = SohaAPISchemas['DeliveryComposeRuntime']
export type DeliveryChannelSelectedFile = SohaAPISchemas['DeliveryChannelSelectedFile']
export type DeliveryChannelPublication = SohaAPISchemas['DeliveryChannelPublication']
export type DeliveryChannelPublishRequest = SohaAPISchemas['DeliveryChannelPublishRequest']
export type DeliveryChannelWithdrawRequest = SohaAPISchemas['DeliveryChannelWithdrawRequest']
export type DeliveryChannelPublicationListParams = NonNullable<
  SohaAPIOperations['listDeliveryChannelPublications']['parameters']['query']
>
export type VMHealthCheckSpec = SohaAPISchemas['VMHealthCheckSpec']
export type VMHostTransportOverride = SohaAPISchemas['VMHostTransportOverride']
export type VMDeliveryConfiguration = SohaAPISchemas['VMDeliveryConfiguration']
export type DeliveryVMCommandDiffItem = SohaAPISchemas['DeliveryVMCommandDiffItem']
export type DeliveryVMHostExecution = SohaAPISchemas['DeliveryVMHostExecution']
export type DeliveryVMDeploymentSummary = SohaAPISchemas['DeliveryVMDeploymentSummary']
export type DeliveryVMDeployment = SohaAPISchemas['DeliveryVMDeployment']
export type DeliveryVMRuntimeHost = SohaAPISchemas['DeliveryVMRuntimeHost']
export type DeliveryVMRuntime = SohaAPISchemas['DeliveryVMRuntime']
export type DeliveryVMDeployRequest = SohaAPISchemas['DeliveryVMDeployRequest']
export type DeliveryVMReprobeRequest = SohaAPISchemas['DeliveryVMReprobeRequest']
export type DeliveryVMRetryFailedRequest = SohaAPISchemas['DeliveryVMRetryFailedRequest']
export type DeliveryVMRollbackRequest = SohaAPISchemas['DeliveryVMRollbackRequest']
export type DeliveryVMCancelRequest = SohaAPISchemas['DeliveryVMCancelRequest']
export type DeliveryVMDeploymentListParams = NonNullable<
  SohaAPIOperations['listDeliveryVMDeployments']['parameters']['query']
>
export type DeliveryTrigger = SohaAPISchemas['DeliveryTrigger']
export type DeliveryTriggerInput = SohaAPISchemas['DeliveryTriggerInput']
export type DeliveryTriggerEvent = SohaAPISchemas['DeliveryTriggerEvent']
export type DeliveryTriggerWebhook = SohaAPISchemas['DeliveryTriggerWebhook']
export type DeliveryTemplateSource = SohaAPISchemas['DeliveryTemplateSource']
export type DeliveryTemplateSourceInput = SohaAPISchemas['DeliveryTemplateSourceInput']
export type DeliveryTemplateSourceAssociation = SohaAPISchemas['DeliveryTemplateSourceAssociation']
export type DeliveryTemplateSourceRemoveInput = SohaAPISchemas['DeliveryTemplateSourceRemoveInput']
export type DeliveryTemplateSyncInput = SohaAPISchemas['DeliveryTemplateSyncInput']
export type DeliveryTemplateSyncRun = SohaAPISchemas['DeliveryTemplateSyncRun']
export type DeliveryTemplateSyncApplyInput = SohaAPISchemas['DeliveryTemplateSyncApplyInput']
export type WorkflowCatalogEntry = SohaAPISchemas['WorkflowCatalogEntry']
export type WorkflowCatalogPage = SohaAPISchemas['WorkflowCatalogPage']
export type DeliveryExecutionHistoryPage = SohaAPISchemas['DeliveryExecutionHistoryPage']
export type DeliveryExecutionHistoryEntry = SohaAPISchemas['DeliveryExecutionHistoryEntry']
export type DeliveryFloorPolicy = SohaAPISchemas['DeliveryFloorPolicy']
export type DeliveryWorkflowDefinition = SohaAPISchemas['DeliveryWorkflowDefinition']
export type DeliveryBatchTemplateDefinition = SohaAPISchemas['DeliveryBatchTemplateDefinition']
export type ApplicationService = SohaAPISchemas['ApplicationService']
export type DeliveryExecutionHistoryParams = NonNullable<
  SohaAPIOperations['listDeliveryExecutionHistory']['parameters']['query']
>
export type WorkflowCatalogParams = NonNullable<
  SohaAPIOperations['listWorkflowCatalog']['parameters']['query']
>
type ContractWorkflowNodeRun = SohaAPISchemas['WorkflowNodeRun']
type ContractStructuredJSONMap = SohaAPISchemas['StructuredJSONMap']
type ContractReleaseTarget = SohaAPISchemas['ReleaseTarget']
type ContractBuildSource = SohaAPISchemas['BuildSource']
type ContractRepository = SohaAPISchemas['Repository']
type ContractGitProject = SohaAPISchemas['GitProject']
type ContractGitReference = SohaAPISchemas['GitReference']
type ContractGitCommit = SohaAPISchemas['GitCommit']
type ContractApplicationServiceContainer = SohaAPISchemas['ApplicationServiceContainer']
type ContractApplicationService = SohaAPISchemas['ApplicationService']
type ContractBuildPolicy = SohaAPISchemas['BuildPolicy']
type ContractReleasePolicy = SohaAPISchemas['ReleasePolicy']
type ContractBuildTemplate = SohaAPISchemas['BuildTemplate']
type ContractWorkflowTemplate = SohaAPISchemas['WorkflowTemplate']
type ContractApplication = SohaAPISchemas['Application']
type ContractBuildRecord = SohaAPISchemas['BuildRecord']
type ContractReleaseRecord = SohaAPISchemas['ReleaseRecord']
type ContractWorkflowRun = SohaAPISchemas['WorkflowRun']
type ContractReleaseBundle = SohaAPISchemas['ReleaseBundle']
type ContractExecutionArtifact = SohaAPISchemas['ExecutionArtifact']
type ContractExecutionTask = SohaAPISchemas['ExecutionTask']
type ContractApplicationDeliveryActionRequest = SohaAPISchemas['ApplicationDeliveryActionRequest']
type ContractDeliveryPlan = SohaAPISchemas['DeliveryPlan']

export interface WorkflowNodeRun extends ContractWorkflowNodeRun {
  nodeId: string
  name: string
  type: string
  status: string
  summary?: string
  startedAt?: string
  finishedAt?: string
}

export interface DeliveryEnvironment {
  id: string
  key: string
  name: string
  tier?: string
  stageLevel: number
  sortOrder: number
  isProduction: boolean
  requiresApproval: boolean
  floorPolicy?: DeliveryFloorPolicy
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface ReleaseTarget extends Partial<ContractReleaseTarget> {
  id: string
  applicationEnvironmentId?: string
  clusterId: string
  namespace: string
  targetKind?: string
  executorKind?: string
  groupKey?: string
  waveKey?: string
  regionKey?: string
  configRef?: string
  workloadKind: string
  workloadName: string
  containerName?: string
  metadata?: ContractStructuredJSONMap
  enabled: boolean
}

export interface BlueprintFileTemplate {
  path: string
  kind: string
  content: string
  required: boolean
  purpose?: string
}

export interface BlueprintApplicationDraft {
  expectedVersion?: number
  id?: string
  name: string
  key: string
  group: string
  businessLineId?: string
  language: string
  description?: string
  ownerTeam?: string
  repositoryProvider?: string
  repositoryProjectId?: string
  repositoryPath?: string
  defaultBranch?: string
  defaultTag?: string
  buildImage?: string
  buildContextDir?: string
  dockerfilePath?: string
  enabled: boolean
  metadata?: Record<string, unknown>
}

export interface BlueprintEnvironmentBindingTemplate {
  environmentId?: string
  environmentKey?: string
  businessLineId?: string
  strategyProfileId?: string
  promotionPolicyId?: string
  artifactPolicyId?: string
  workflowTemplateId?: string
  buildPolicy?: BuildPolicy
  releasePolicy?: ReleasePolicy
  resourceSelector?: {
    matchLabels?: Record<string, string>
  }
  targets?: ReleaseTarget[]
}

export interface DeliveryBlueprint extends Omit<
  SohaAPISchemas['DeliveryBlueprint'],
  'buildSources'
> {
  buildSources?: BuildSource[]
}

export interface ApplicationServiceContainerInput {
  id?: string
  name: string
  imageRepository?: string
  defaultTagTemplate?: string
  dockerfilePath?: string
  buildContextDir?: string
  runtimePorts?: number[]
  envSchema?: Record<string, unknown>
  resourceProfile?: Record<string, unknown>
  healthCheck?: Record<string, unknown>
  metadata?: Record<string, unknown>
}

export interface RenderedDeliverySpec {
  applicationDraft: BlueprintApplicationDraft
  services?: SohaAPISchemas['DeliveryDraftService'][]
  buildSources?: BuildSource[]
  environmentBindings?: BlueprintEnvironmentBindingTemplate[]
  files?: BlueprintFileTemplate[]
  executionHints?: Record<string, unknown>
  postCreateActions?: string[]
}

export interface BuildRepositoryBinding {
  repositoryId: string
  checkoutPath?: string
  defaultBranch?: string
  allowCommitSelection?: boolean
  submodules?: boolean
}

export interface BuildRepositoryRefInput {
  repositoryId: string
  refType: 'branch' | 'tag' | 'commit'
  refName: string
}

export interface DeliveryArtifactListParams {
  applicationId?: string
  applicationEnvironmentId?: string
  releaseBundleId?: string
  kind?: string
  digest?: string
  limit?: number
}

export interface BuildSourceConfig extends Record<string, unknown> {
  repositoryId?: string
  repositoryBindings?: BuildRepositoryBinding[]
  buildpacks?: SohaAPISchemas['BuildpacksConfiguration']
  externalPipeline?: SohaAPISchemas['ExternalPipelineConfiguration']
  secretRefs?: SohaAPISchemas['SecretReferenceMap']
  artifactOutputSpec?: ArtifactOutputSpec
  buildCommands?: string[]
}

export interface BuildSource extends ContractBuildSource {
  id: string
  name: string
  type: ContractBuildSource['type']
  outputKind?: 'oci_image' | 'file_artifact' | 'app_package'
  enabled: boolean
  isDefault: boolean
  buildImage?: string
  defaultTag?: string
  config?: BuildSourceConfig
}

export interface DeliveryRepository extends ContractRepository {
  id: string
  name: string
  provider: 'gitlab' | 'github' | 'gitea' | 'git'
  url: string
  protocol: 'https' | 'ssh'
  path: string
  defaultBranch: string
  applicationIds?: string[]
}

export interface GitProject extends ContractGitProject {
  id: string
  name: string
  path: string
  pathWithNamespace: string
  defaultBranch?: string
}

export interface GitReference extends ContractGitReference {
  name: string
  commitSha?: string
  protected: boolean
}

export interface GitCommit extends ContractGitCommit {
  id: string
  shortId: string
  title: string
  message?: string
  committedAt: string
}

export type ApplicationServiceKind =
  | 'kubernetes_workload'
  | 'helm_release'
  | 'external_service'
  | 'job'

export interface ApplicationServiceContainer extends ContractApplicationServiceContainer {
  id: string
  serviceId?: string
  name: string
  imageRepository?: string
  defaultTagTemplate?: string
  dockerfilePath?: string
  buildContextDir?: string
  runtimePorts?: number[]
  envSchema?: ContractStructuredJSONMap
  resourceProfile?: ContractStructuredJSONMap
  healthCheck?: ContractStructuredJSONMap
  metadata?: ContractStructuredJSONMap
  createdAt?: string
  updatedAt?: string
}

export interface ApplicationServiceComponent extends ContractApplicationService {
  id: string
  applicationId: string
  key: string
  name: string
  description?: string
  serviceKind: ApplicationServiceKind
  ownerTeam?: string
  repositoryProvider?: string
  repositoryId?: string
  repositoryProjectId?: string
  repositoryPath?: string
  defaultBranch?: string
  buildSourceId?: string
  enabled: boolean
  metadata?: ContractStructuredJSONMap
  containers?: ApplicationServiceContainer[]
  createdAt: string
  updatedAt: string
}

export interface BuildPolicy extends ContractBuildPolicy {
  sourceId?: string
  refType?: string
  refValue?: string
  imageTagMode?: string
  imageTagTemplate?: string
  variables?: ContractStructuredJSONMap
  buildArgs?: ContractStructuredJSONMap
}

export interface ReleasePolicy extends ContractReleasePolicy {
  actionKind?: 'deploy' | 'release'
  requiresApproval?: boolean
  approverRoles?: string[]
  autoRollback?: boolean
  rolloutTimeoutSeconds?: number
  verificationMode?: 'none' | 'workflow'
}

export interface ApplicationEnvironment {
  id: string
  applicationId: string
  businessLineId?: string
  applicationGroup?: string
  environmentId: string
  environmentKey?: string
  alias?: string
  clusterId?: string
  namespace?: string
  registryId?: string
  strategyProfileId?: string
  promotionPolicyId?: string
  artifactPolicyId?: string
  workflowTemplateId?: string
  workflowTemplateVersion?: number
  workflowTemplate?: WorkflowTemplate
  buildPolicy?: BuildPolicy
  releasePolicy?: ReleasePolicy
  resourceSelector?: {
    matchLabels?: Record<string, string>
  }
  targets?: ReleaseTarget[]
  createdAt: string
  updatedAt: string
}

export interface BuildTemplate extends ContractBuildTemplate {
  id: string
  key: string
  name: string
  description?: string
  builderKind?: string
  dockerfileTemplate?: string
  buildCommands?: string[]
  variableSchema?: Record<string, unknown>
  defaultVariables?: ContractStructuredJSONMap
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export interface WorkflowTemplate extends ContractWorkflowTemplate {
  id: string
  key: string
  name: string
  description?: string
  category?: string
  definition?: Record<string, unknown>
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export type TemplateUsageKind = 'workflow' | 'build' | 'blueprint'
export type TemplateUsageRiskLevel = 'low' | 'medium' | 'high'

export interface TemplateUsageApplication {
  id: string
  name?: string
  key?: string
  businessLineId?: string
  group?: string
}

export interface TemplateUsageEnvironment {
  id?: string
  key?: string
  name?: string
  isProduction: boolean
  requiresApproval: boolean
}

export interface TemplateUsageBinding {
  id?: string
  applicationId?: string
  environmentId?: string
  environmentKey?: string
  requiresApproval: boolean
  targetCount: number
  riskLevel: TemplateUsageRiskLevel
  application?: TemplateUsageApplication
  environment?: TemplateUsageEnvironment
}

export interface TemplateUsageBuildSource {
  applicationId: string
  buildSourceId: string
  buildSourceName?: string
  application?: TemplateUsageApplication
  bindingCount: number
  riskLevel: TemplateUsageRiskLevel
}

export interface TemplateUsageRuntimeItem {
  kind: string
  id: string
  status?: string
  observedAt?: string
  applicationId?: string
  applicationEnvironmentId?: string
  buildSourceId?: string
  releaseBundleId?: string
  executionTaskId?: string
  workflowTemplateId?: string
  workflowName?: string
  version?: string
  sourceType?: string
  artifactRef?: string
  sourceSystem?: string
  clusterId?: string
  namespace?: string
  deploymentName?: string
  taskKind?: string
  providerKind?: string
  operationState?: Record<string, unknown>
}

export interface TemplateUsageRuntimeSummary {
  source?: string
  note?: string
  items?: TemplateUsageRuntimeItem[]
  latest?: TemplateUsageRuntimeItem
  latestAt?: string
  statusCounts?: Record<string, number>
  stateCounts?: Record<string, number>
  kindCounts?: Record<string, number>
}

export interface TemplateUsageSummary {
  templateKind: TemplateUsageKind
  templateId: string
  usageCount: number
  applicationCount: number
  environmentCount: number
  productionEnvironmentCount: number
  approvalBindingCount: number
  targetCount: number
  riskLevel: TemplateUsageRiskLevel
  riskReasons?: string[]
  recommendedAction?: string
  applications?: TemplateUsageApplication[]
  bindings?: TemplateUsageBinding[]
  buildSources?: TemplateUsageBuildSource[]
  fileKindCounts?: Record<string, number>
  lastExecutionSummary?: TemplateUsageRuntimeSummary
}

export interface DeliveryApplication extends ContractApplication {
  id: string
  name: string
  key: string
  group: string
  businessLineId?: string
  language: string
  repositoryProvider?: string
  repositoryProjectId?: string
  repositoryPath?: string
  defaultBranch?: string
  defaultTag?: string
  buildImage?: string
  buildContextDir?: string
  dockerfilePath?: string
  enabled: boolean
  metadata?: ContractStructuredJSONMap
  buildSources?: BuildSource[]
  environmentCount?: number
  createdAt: string
  updatedAt: string
}

export interface BuildRecord extends ContractBuildRecord {
  id: string
  applicationId: string
  sourceSystem: string
  status: string
  metadata?: ContractStructuredJSONMap
  startedAt?: string
  finishedAt?: string
  createdAt: string
}

export interface ReleaseRecord extends ContractReleaseRecord {
  id: string
  applicationId: string
  clusterId: string
  namespace: string
  deploymentName: string
  status: string
  metadata?: ContractStructuredJSONMap
  deployedAt?: string
  createdAt: string
}

export interface WorkflowRun extends ContractWorkflowRun {
  id: string
  applicationId: string
  workflowName: string
  clusterId?: string
  namespace?: string
  deploymentName?: string
  status: string
  steps: Array<{ name: string; status: string; summary?: string }>
  nodeRuns?: WorkflowNodeRun[]
  metadata?: ContractStructuredJSONMap
  createdAt: string
  updatedAt: string
}

export interface ReleaseBundle extends ContractReleaseBundle {
  id: string
  applicationId: string
  applicationEnvironmentId?: string
  version: string
  sourceType: string
  status: string
  artifactKind?: 'oci_image' | 'file_artifact' | 'app_package'
  artifactRef?: string
  artifactDigest?: string
  manifestDigest?: string
  packageFiles?: DeliveryBundlePackageFile[]
  signatureStatus?: 'unsigned' | 'verified' | 'invalid'
  signatureKeyId?: string
  signaturePayload?: string
  artifacts?: ExecutionArtifact[]
  metadata?: ContractStructuredJSONMap
  createdAt: string
  updatedAt: string
}

export interface ExecutionArtifact extends ContractExecutionArtifact {
  id?: string
  applicationId?: string
  applicationEnvironmentId?: string
  workflowRunId?: string
  workflowNodeId?: string
  releaseBundleId?: string
  executionTaskId?: string
  kind: string
  name?: string
  ref?: string
  digest?: string
  path?: string
  status?: string
  sizeBytes?: number
  metadata?: ContractStructuredJSONMap
  retentionUntil?: string
  createdAt?: string
  updatedAt?: string
  modifiedAt?: string
}

export interface RuntimeObjectLinks {
  application?: string
  audit?: string
  operations?: string
  artifacts?: string
}

export interface RuntimeObjectPermissions {
  canViewArtifacts: boolean
  canViewAudit: boolean
  canViewOperations: boolean
  canRetry?: boolean
  canCancel?: boolean
}

export interface RuntimeObjectDetail<TObject = unknown> {
  kind: string
  id: string
  object: TObject
  application?: DeliveryApplication
  binding?: ApplicationEnvironment
  environment?: DeliveryEnvironment
  buildSource?: BuildSource
  workflowTemplate?: WorkflowTemplate
  evidence?: Record<string, unknown>
  artifacts?: ExecutionArtifact[]
  links: RuntimeObjectLinks
  permissions: RuntimeObjectPermissions
}

export interface ExecutionTask extends Partial<ContractExecutionTask> {
  id: string
  releaseBundleId?: string
  applicationId: string
  applicationEnvironmentId?: string
  taskKind: string
  providerKind: string
  targetKind: string
  status: string
  queueKey?: string
  lockKey?: string
  maxRetries: number
  attemptCount: number
  timeoutSeconds: number
  callbackToken?: string
  payload?: Record<string, unknown>
  result?: Record<string, unknown>
  artifacts?: ExecutionArtifact[]
  startedAt?: string
  lastHeartbeatAt?: string
  finishedAt?: string
  createdAt: string
  updatedAt: string
}

export interface DeliveryApplicationBindingSummary {
  applicationEnvironmentId: string
  environmentId: string
  environmentName?: string
  environmentKey?: string
  actionKind?: string
  requiresApproval: boolean
  workflowTemplateId?: string
  workflowTemplateName?: string
  workflowTemplate?: WorkflowTemplate
  targetCount: number
  targets?: ReleaseTarget[]
  buildSourceId?: string
  buildSource?: BuildSource
  buildPolicy?: BuildPolicy
  latestBundle?: ReleaseBundle
  latestExecutionTask?: ExecutionTask
  latestBuild?: BuildRecord
  latestWorkflow?: WorkflowRun
  latestRelease?: ReleaseRecord
}

export interface DeliveryApplicationDetail {
  application: DeliveryApplication
  bindings?: DeliveryApplicationBindingSummary[]
  latestBundle?: ReleaseBundle
  latestExecutionTask?: ExecutionTask
  latestBuild?: BuildRecord
  latestWorkflow?: WorkflowRun
  latestRelease?: ReleaseRecord
}

export type ApplicationDeliveryActionKind =
  | 'build'
  | 'deploy'
  | 'build_deploy'
  | 'workflow'
  | 'verify'
  | 'rollback'

export interface ApplicationDeliveryActionRequest extends ContractApplicationDeliveryActionRequest {
  action: ApplicationDeliveryActionKind
  applicationEnvironmentId: string
  targetId?: string
  buildSourceId?: string
  refType?: string
  refName?: string
  repositoryRefs?: BuildRepositoryRefInput[]
  imageTag?: string
  releaseName?: string
  containerName?: string
  valuesContent?: string
  variables?: ContractStructuredJSONMap
  buildArgs?: ContractStructuredJSONMap
}

export interface ApplicationDeliveryActionResponse {
  manifestDeployments?: SohaAPISchemas['ManifestDeployment'][]
  action: ApplicationDeliveryActionKind
  applicationId: string
  applicationEnvironmentId: string
  target?: ReleaseTarget
  build?: BuildRecord
  workflow?: WorkflowRun
  release?: ReleaseRecord
  relatedIds?: {
    releaseBundleId?: string
    executionTaskId?: string
    workflowRunId?: string
  }
}

export type DeliveryPlanSource = 'manual' | 'ai'
export type DeliveryPlanStatus = 'draft' | 'waiting_approval' | 'confirming' | 'confirmed'

export interface DeliveryPlanRequest extends ApplicationDeliveryActionRequest {
  manifestRevision?: number
  id?: string
  source?: DeliveryPlanSource
  applicationId: string
  reason?: string
}

export interface DeliveryPlan extends ContractDeliveryPlan {
  id: string
  source: ContractDeliveryPlan['source']
  status: DeliveryPlanStatus
  applicationId: string
  applicationName?: string
  applicationEnvironmentId: string
  environmentKey?: string
  action: ApplicationDeliveryActionKind
  targetId?: string
  targetSummary?: string
  buildSourceId?: string
  releaseBundleId?: string
  refType?: string
  refName?: string
  imageTag?: string
  releaseName?: string
  containerName?: string
  reason?: string
  riskLevel?: string
  requiresApproval: boolean
  impact?: ContractStructuredJSONMap
  rollbackStrategy?: string
  variables?: ContractStructuredJSONMap
  buildArgs?: ContractStructuredJSONMap
  createdBy?: string
  confirmedAt?: string
  createdAt: string
  updatedAt: string
}

export interface DeliveryPlanConfirmResult {
  plan: DeliveryPlan
  result: ApplicationDeliveryActionResponse
}

export interface ApplicationRuntimeWorkload {
  targetId?: string
  source?: KubernetesImportSource
  sourceStatus?: 'linked' | 'changed' | 'replaced' | 'missing' | 'unavailable' | 'forbidden'
  applicationEnvironmentId: string
  clusterId: string
  namespace: string
  workloadKind: string
  workloadName: string
  serviceId?: string
  serviceKey?: string
  healthStatus?: string
  labels?: Record<string, string>
  selector?: Record<string, string>
  desiredReplicas: number
  readyReplicas: number
  updatedReplicas: number
  availableReplicas: number
  buildSource?: BuildSource
  latestBundle?: ReleaseBundle
  latestExecutionTask?: ExecutionTask
  latestBuild?: BuildRecord
  latestWorkflow?: WorkflowRun
  latestRelease?: ReleaseRecord
  observedDigest?: string
  observedVersionStatus?: 'verified' | 'mixed' | 'unavailable'
  observedAt?: string
}

export interface ApplicationRuntimeEnvironment {
  applicationEnvironmentId: string
  environmentId: string
  environmentName?: string
  environmentKey?: string
  status?: 'available' | 'unavailable'
  actionKind?: string
  requiresApproval: boolean
  resourceSelector?: {
    matchLabels?: Record<string, string>
  }
  targets?: ReleaseTarget[]
  workloads?: ApplicationRuntimeWorkload[]
  manifestDeployments?: SohaAPISchemas['ManifestDeployment'][]
}

export interface ApplicationRuntimeDetail {
  application: DeliveryApplication
  services?: ApplicationServiceComponent[]
  summary?: {
    serviceCount: number
    environmentCount: number
    workloadCount: number
    healthyWorkloadCount: number
    healthStatus: string
    latestVersion?: string
    latestExecutionStatus?: string
  }
  environments?: ApplicationRuntimeEnvironment[]
}

export interface ApplicationWorkloadRuntimeDetail {
  application: DeliveryApplication
  binding: ApplicationEnvironment
  environment?: DeliveryEnvironment
  workload: ApplicationRuntimeWorkload
  deployment: {
    name: string
    namespace: string
    desiredReplicas: number
    readyReplicas: number
    updatedReplicas: number
    availableReplicas: number
    observedGeneration: number
    strategy: string
    labels?: Record<string, string>
    annotations?: Record<string, string>
    selector?: Record<string, string>
    containers?: WorkloadContainer[]
    conditions?: WorkloadCondition[]
    relatedResources?: WorkloadRelation[]
    allowedActions?: string[]
  }
  pods?: Pod[]
  services?: Service[]
  ingresses?: Ingress[]
}

export interface DeliveryApplicationEnvironmentDetail {
  binding: ApplicationEnvironment
  application: DeliveryApplication
  environment?: DeliveryEnvironment
  actionKind?: string
  requiresApproval: boolean
  buildSource?: BuildSource
  latestBundle?: ReleaseBundle
  latestExecutionTask?: ExecutionTask
  latestBuild?: BuildRecord
  latestWorkflow?: WorkflowRun
  latestRelease?: ReleaseRecord
}

export interface ReleaseBoardEntry {
  applicationEnvironmentId: string
  applicationId: string
  applicationName: string
  businessLineId?: string
  environmentId: string
  environmentName?: string
  environmentKey?: string
  actionKind?: string
  requiresApproval: boolean
  workflowTemplateId?: string
  workflowTemplateName?: string
  buildSourceId?: string
  buildSource?: BuildSource
  buildPolicy?: BuildPolicy
  latestBundle?: ReleaseBundle
  latestExecutionTask?: ExecutionTask
  targets?: ReleaseTarget[]
  latestBuild?: BuildRecord
  latestWorkflow?: WorkflowRun
  latestRelease?: ReleaseRecord
}

export type KubernetesImportSource = SohaAPISchemas['KubernetesImportSource']
export type KubernetesImportKind =
  | 'Deployment'
  | 'StatefulSet'
  | 'DaemonSet'
  | 'Job'
  | 'CronJob'
  | 'CustomResource'

export interface DeliveryTargetCandidate {
  source?: KubernetesImportSource
  clusterId: string
  namespace: string
  workloadKind: string
  workloadName: string
  desiredReplicas: number
  readyReplicas: number
  containers?: string[]
  labels?: Record<string, string>
  relatedResources: Array<{ kind: string; name: string }>
}

export interface DeliveryTargetCandidatePage {
  items: DeliveryTargetCandidate[]
  truncated: boolean
}

export interface KubernetesServiceImportInput {
  clusterId: string
  namespace: string
  applicationKey: string
  applicationName: string
  environmentKey: string
  environmentName: string
  ownershipMode: 'observe_only' | 'managed'
  workloads: Array<{
    serviceId?: string
    workloadKind: KubernetesImportKind
    expectedUid?: string
    expectedSpecDigest?: string
    crdName?: string
    workloadName: string
  }>
}

export interface KubernetesImportEntityRef {
  id: string
  key: string
  name: string
  created: boolean
}

export interface KubernetesServiceImportResult {
  application: KubernetesImportEntityRef
  environment: KubernetesImportEntityRef
  applicationEnvironmentId: string
  applicationEnvironmentCreated: boolean
  ownershipMode: 'observe_only' | 'managed'
  services: Array<{
    id: string
    key: string
    name: string
    workloadKind: string
    workloadName: string
    created: boolean
  }>
  targets: Array<{
    id: string
    workloadKind: string
    workloadName: string
    created: boolean
  }>
}

export interface HelmReleaseCandidate {
  name: string
  namespace: string
  revision?: string
  status?: string
  chart?: string
  appVersion?: string
  storageDriver?: string
}

export interface HelmReleaseImportInput {
  clusterId: string
  namespace: string
  applicationKey: string
  applicationName: string
  environmentKey: string
  environmentName: string
  ownershipMode: 'observe_only' | 'managed'
  releases: Array<{ releaseName: string; serviceId?: string }>
}

export interface HelmReleaseImportResult {
  application: KubernetesImportEntityRef
  environment: KubernetesImportEntityRef
  applicationEnvironmentId: string
  applicationEnvironmentCreated: boolean
  ownershipMode: 'observe_only' | 'managed'
  services: Array<{
    id: string
    key: string
    name: string
    releaseName: string
    created: boolean
  }>
  targets: Array<{
    id: string
    releaseName: string
    created: boolean
  }>
}
