package access

import (
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"
)

const (
	PermPlatformConfigurationSecretDataView = "platform.configuration.secret-data.view"
	PermPlatformHelmValuesView              = "platform.helm.values.view"
)

const (
	PermWorkspaceApplicationView                       = "workspace.application.view"
	PermWorkspaceResourceView                          = "workspace.resource.view"
	PermWorkbenchAIView                                = "workbench.ai.view"
	PermWorkbenchComputeView                           = "workbench.compute.view"
	PermWorkbenchDeliveryView                          = "workbench.delivery.view"
	PermWorkbenchHomeView                              = "workbench.home.view"
	PermWorkbenchMonitoringView                        = "workbench.monitoring.view"
	PermWorkbenchPlatformView                          = "workbench.platform.view"
	PermWorkbenchSecurityView                          = "workbench.security.view"
	PermWorkbenchSettingsView                          = "workbench.settings.view"
	PermOverviewView                                   = "overview.view"
	PermPlatformNodesView                              = "platform.nodes.view"
	PermPlatformNamespacesView                         = "platform.namespaces.view"
	PermPlatformWorkloadsView                          = "platform.workloads.view"
	PermPlatformWorkloadsOverviewView                  = "platform.workloads.overview.view"
	PermPlatformConfigurationView                      = "platform.configuration.view"
	PermPlatformNetworkView                            = "platform.network.view"
	PermPlatformNetworkTopologyView                    = "platform.network.topology.view"
	PermPlatformStorageView                            = "platform.storage.view"
	PermPlatformExtensionsView                         = "platform.extensions.view"
	PermPlatformHelmView                               = "platform.helm.view"
	PermPlatformClustersView                           = "platform.clusters.view"
	PermPlatformResourceCreationUse                    = "platform.resource-creation.use"
	PermPlatformDeploymentCreate                       = "platform.deployment.create"
	PermPlatformDeploymentDelete                       = "platform.deployment.delete"
	PermPlatformDeploymentRestart                      = "platform.deployment.restart"
	PermPlatformDeploymentScale                        = "platform.deployment.scale"
	PermPlatformDeploymentRollback                     = "platform.deployment.rollback"
	PermPlatformDeploymentUpdate                       = "platform.deployment.update"
	PermPlatformDeploymentView                         = "platform.deployment.view"
	PermPlatformPodsDelete                             = "platform.pods.delete"
	PermPlatformPodsExec                               = "platform.pods.exec"
	PermPlatformPodsLogs                               = "platform.pods.logs"
	PermPlatformPodsUpdate                             = "platform.pods.update"
	PermPlatformPodsView                               = "platform.pods.view"
	PermPlatformAccessControlView                      = "platform.access-control.view"
	PermPlatformAccessReviewsExecute                   = "platform.access-control.access-reviews.execute"
	PermPlatformRBACManage                             = "platform.rbac.manage"
	PermPlatformRBACEscalate                           = "platform.rbac.escalate"
	PermPlatformRBACBind                               = "platform.rbac.bind"
	PermPlatformNamespacesManage                       = "platform.namespaces.manage"
	PermPlatformCRDsManage                             = "platform.crds.manage"
	PermPlatformAdmissionManage                        = "platform.admission.manage"
	PermPlatformClusterResourcesManage                 = "platform.cluster-resources.manage"
	PermDeliveryApplicationsView                       = "delivery.applications.view"
	PermDeliveryApplicationsCreate                     = "delivery.application.create"
	PermDeliveryApplicationsUpdate                     = "delivery.application.update"
	PermDeliveryApplicationsDelete                     = "delivery.application.delete"
	PermDeliveryApplicationServicesView                = "delivery.application-services.view"
	PermDeliveryApplicationServicesManage              = "delivery.application-services.manage"
	PermDeliveryApplicationEnvApprove                  = "delivery.application-environments.approve"
	PermDeliveryApplicationEnvView                     = "delivery.application-environments.view"
	PermDeliveryApplicationEnvManage                   = "delivery.application-environments.manage"
	PermDeliveryWorkflowTemplatesView                  = "delivery.workflow-templates.view"
	PermDeliveryWorkflowTemplatesManage                = "delivery.workflow-templates.manage"
	PermDeliveryDeploymentTemplatesView                = "delivery.deployment-templates.view"
	PermDeliveryDeploymentTemplatesCreate              = "delivery.deployment-templates.create"
	PermDeliveryDeploymentTemplatesUpdate              = "delivery.deployment-templates.update"
	PermDeliveryDeploymentTemplatesDelete              = "delivery.deployment-templates.delete"
	PermDeliveryBuildTemplatesView                     = "delivery.build-templates.view"
	PermDeliveryBuildTemplatesManage                   = "delivery.build-templates.manage"
	PermDeliveryTriggersView                           = "delivery.triggers.view"
	PermDeliveryTriggersCreate                         = "delivery.triggers.create"
	PermDeliveryTriggersUpdate                         = "delivery.triggers.update"
	PermDeliveryTemplateSourcesView                    = "delivery.template-sources.view"
	PermDeliveryTemplateSourcesCreate                  = "delivery.template-sources.create"
	PermDeliveryTemplateSourcesUpdate                  = "delivery.template-sources.update"
	PermDeliveryTemplateSourcesDelete                  = "delivery.template-sources.delete"
	PermDeliveryTemplateSourcesSync                    = "delivery.template-sources.sync"
	PermDeliveryBuildsTrigger                          = "delivery.builds.trigger"
	PermDeliveryReleaseBundlesView                     = "delivery.release-bundles.view"
	PermDeliveryExecutionTasksView                     = "delivery.execution-tasks.view"
	PermDeliveryExecutionTasksManage                   = "delivery.execution-tasks.manage"
	PermDeliveryReleaseBoardView                       = "delivery.release-board.view"
	PermDeliveryWorkflowsView                          = "delivery.workflows.view"
	PermDeliveryWorkflowsTrigger                       = "delivery.workflows.trigger"
	PermDeliveryReleasesView                           = "delivery.releases.view"
	PermDeliveryReleasesTrigger                        = "delivery.releases.trigger"
	PermDeliveryRegistriesView                         = "delivery.registries.view"
	PermDeliveryRegistriesManage                       = "delivery.registries.manage"
	PermDeliveryManifestSourcesManage                  = "delivery.manifest-sources.manage"
	PermDeliveryManifestDeploymentsManage              = "delivery.manifest-deployments.manage"
	PermDeliveryManifestDriftRepair                    = "delivery.manifest-drift.repair"
	PermDeliveryManifestDriftAdopt                     = "delivery.manifest-drift.adopt"
	PermDeliveryManifestFieldsForce                    = "delivery.manifest-fields.force"
	PermObserveMonitoringView                          = "observe.monitoring.view"
	PermObserveDashboardsManage                        = "observe.dashboards.manage"
	PermObserveLogDataSourcesView                      = "observe.log-data-sources.view"
	PermObserveLogDataSourcesManage                    = "observe.log-data-sources.manage"
	PermObserveLogCollectionManage                     = "observe.log-collection.manage"
	PermObserveAlertsView                              = "observe.alerts.view"
	PermObserveAlertsAcknowledge                       = "observe.alerts.ack"
	PermObserveAlertsAssign                            = "observe.alerts.assign"
	PermObserveAlertsManage                            = "observe.alerts.manage"
	PermObserveAlertRulesView                          = "observe.alert-rules.view"
	PermObserveAlertRulesManage                        = "observe.alert-rules.manage"
	PermObserveAlertIntegrationsView                   = "observe.alert-integrations.view"
	PermObserveAlertIntegrationsManage                 = "observe.alert-integrations.manage"
	PermObserveNotificationsView                       = "observe.notifications.view"
	PermObserveNotificationsManage                     = "observe.notifications.manage"
	PermObserveOncallView                              = "observe.oncall.view"
	PermObserveOncallManage                            = "observe.oncall.manage"
	PermObserveHealingView                             = "observe.healing.view"
	PermObserveHealingManage                           = "observe.healing.manage"
	PermObserveEventsView                              = "observe.events.view"
	PermObserveAIView                                  = "observe.ai.view"
	PermObserveAIChatUse                               = "observe.ai.chat"
	PermObserveAIRootCauseRun                          = "observe.ai.root-cause.run"
	PermObserveAIInspectionManage                      = "observe.ai.inspection.manage"
	PermObserveAIInspectionRun                         = "observe.ai.inspection.run"
	PermAIKnowledgeView                                = "ai.knowledge.view"
	PermAIKnowledgeManage                              = "ai.knowledge.manage"
	PermAIKnowledgeConnectorsView                      = "ai.knowledge.connectors.view"
	PermAIKnowledgeConnectorsManage                    = "ai.knowledge.connectors.manage"
	PermAIKnowledgeIngestionOperate                    = "ai.knowledge.ingestion.operate"
	PermAIKnowledgeRebuild                             = "ai.knowledge.rebuild"
	PermAIKnowledgeGraphManage                         = "ai.knowledge.graph.manage"
	PermAIContextInspect                               = "ai.context.inspect"
	PermAIDataSourcesCreate                            = "ai.data-sources.create"
	PermAIDataSourcesUpdate                            = "ai.data-sources.update"
	PermAIDataSourcesValidate                          = "ai.data-sources.validate"
	PermAIDataSourcesView                              = "ai.data-sources.view"
	PermAIEvaluationsView                              = "ai.evaluations.view"
	PermAIEvaluationsManage                            = "ai.evaluations.manage"
	PermAIEvaluationsExecute                           = "ai.evaluations.execute"
	PermAIEvaluationsGatesManage                       = "ai.evaluations.gates.manage"
	PermAIEvaluationsFeedbackCurate                    = "ai.evaluations.feedback.curate"
	PermAIAgentProvidersView                           = "ai.agent-providers.view"
	PermAIAgentProvidersManage                         = "ai.agent-providers.manage"
	PermAIAgentFleetView                               = "ai.agent-fleet.view"
	PermAIAgentFleetManage                             = "ai.agent-fleet.manage"
	PermAIEnvironmentsView                             = "ai.environments.view"
	PermAIEnvironmentsManage                           = "ai.environments.manage"
	PermAIEnvironmentsUpdate                           = "ai.environments.update"
	PermAIMemoryView                                   = "ai.memory.view"
	PermAIMemoryManage                                 = "ai.memory.manage"
	PermAIMultiAgentRun                                = "ai.multi-agent.run"
	PermAIOperationsView                               = "ai.operations.view"
	PermAIOperationsManage                             = "ai.operations.manage"
	PermAIGatewayView                                  = "ai.gateway.view"
	PermAIGatewayInvoke                                = "ai.gateway.invoke"
	PermAIGatewayManage                                = "ai.gateway.manage"
	PermAIGatewayApprovalsManage                       = "ai.gateway.approvals.manage"
	PermAIGatewayClientsManage                         = "ai.gateway.clients.manage"
	PermAIGatewayGrantsManage                          = "ai.gateway.grants.manage"
	PermAIGatewayPoliciesManage                        = "ai.gateway.policies.manage"
	PermAIGatewaySkillsManage                          = "ai.gateway.skills.manage"
	PermAIGatewayTokensManage                          = "ai.gateway.tokens.manage"
	PermAIGatewayRelayView                             = "ai.gateway.relay.view"
	PermAIGatewayRelayInvoke                           = "ai.gateway.relay.invoke"
	PermAIGatewayRelayManage                           = "ai.gateway.relay.manage"
	PermPluginView                                     = "plugin.view"
	PermPluginInstall                                  = "plugin.install"
	PermPluginManage                                   = "plugin.manage"
	PermPluginConfigure                                = "plugin.configure"
	PermPluginConfigureSecrets                         = "plugin.configure_secrets"
	PermPluginLifecycle                                = "plugin.lifecycle"
	PermPluginRemove                                   = "plugin.remove"
	PermPluginUpgrade                                  = "plugin.upgrade"
	PermSecretView                                     = "secret.view"
	PermSecretManage                                   = "secret.manage"
	PermSecretUse                                      = "secret.use"
	PermSecretCreate                                   = "secret.create"
	PermSecretRevoke                                   = "secret.revoke"
	PermSecretRotate                                   = "secret.rotate"
	PermSecretUpdate                                   = "secret.update"
	PermIdentityPortalView                             = "identity.portal.view"
	PermSpaceMapLayoutsManage                          = "space_map.layouts.manage"
	PermSpaceMapMachineRoomView                        = "space_map.machine_room.view"
	PermSpaceMapAssistantVisitsViewAll                 = "space_map.assistant_visits.view_all"
	PermIdentityApplicationsView                       = "identity.applications.view"
	PermIdentityApplicationsManage                     = "identity.applications.manage"
	PermIdentityProvidersView                          = "identity.providers.view"
	PermIdentityProvidersManage                        = "identity.providers.manage"
	PermIdentityOutpostsView                           = "identity.outposts.view"
	PermIdentityOutpostsManage                         = "identity.outposts.manage"
	PermIdentityPoliciesView                           = "identity.policies.view"
	PermIdentityPoliciesManage                         = "identity.policies.manage"
	PermIdentityAuditView                              = "identity.audit.view"
	PermNetworkAccessAccessGrantsCreate                = "network_access.access_grants.create"
	PermNetworkAccessAccessGrantsRevoke                = "network_access.access_grants.revoke"
	PermNetworkAccessAccessGrantsView                  = "network_access.access_grants.view"
	PermNetworkAccessEndpointDevicesUpdate             = "network_access.endpoint_devices.update"
	PermNetworkAccessEndpointDevicesView               = "network_access.endpoint_devices.view"
	PermNetworkAccessEnrollmentsCreate                 = "network_access.enrollments.create"
	PermNetworkAccessEnrollmentsRevoke                 = "network_access.enrollments.revoke"
	PermNetworkAccessEnrollmentsView                   = "network_access.enrollments.view"
	PermNetworkAccessGatewaysCreate                    = "network_access.gateways.create"
	PermNetworkAccessGatewaysUpdate                    = "network_access.gateways.update"
	PermNetworkAccessGatewaysView                      = "network_access.gateways.view"
	PermNetworkAccessMihomoProfilesCreate              = "network_access.mihomo_profiles.create"
	PermNetworkAccessMihomoProfilesDelete              = "network_access.mihomo_profiles.delete"
	PermNetworkAccessMihomoProfilesUpdate              = "network_access.mihomo_profiles.update"
	PermNetworkAccessMihomoProfilesView                = "network_access.mihomo_profiles.view"
	PermNetworkAccessProxyConnectionsClose             = "network_access.proxy_connections.close"
	PermNetworkAccessProxyConnectionsView              = "network_access.proxy_connections.view"
	PermNetworkAccessProxyInstancesCreate              = "network_access.proxy_instances.create"
	PermNetworkAccessProxyInstancesUpdate              = "network_access.proxy_instances.update"
	PermNetworkAccessProxyInstancesView                = "network_access.proxy_instances.view"
	PermNetworkAccessPolicyCreate                      = "network_access.policy.create"
	PermNetworkAccessPolicyDelete                      = "network_access.policy.delete"
	PermNetworkAccessPolicyUpdate                      = "network_access.policy.update"
	PermNetworkAccessPolicyView                        = "network_access.policy.view"
	PermNetworkAccessResourcesCreate                   = "network_access.resources.create"
	PermNetworkAccessResourcesDelete                   = "network_access.resources.delete"
	PermNetworkAccessResourcesUpdate                   = "network_access.resources.update"
	PermNetworkAccessResourcesView                     = "network_access.resources.view"
	PermNetworkAccessNASBindingsView                   = "network_access.nas_bindings.view"
	PermNetworkAccessNASBindingsCreate                 = "network_access.nas_bindings.create"
	PermNetworkAccessNASBindingsUpdate                 = "network_access.nas_bindings.update"
	PermNetworkAccessSitesCreate                       = "network_access.sites.create"
	PermNetworkAccessSitesDelete                       = "network_access.sites.delete"
	PermNetworkAccessSitesUpdate                       = "network_access.sites.update"
	PermNetworkAccessSitesView                         = "network_access.sites.view"
	PermNetworkAccessSpacesCreate                      = "network_access.spaces.create"
	PermNetworkAccessSpacesDelete                      = "network_access.spaces.delete"
	PermNetworkAccessSpacesUpdate                      = "network_access.spaces.update"
	PermNetworkAccessSpacesView                        = "network_access.spaces.view"
	PermNetworkAccessTelemetryView                     = "network_access.telemetry.view"
	PermVirtualizationOverviewView                     = "virtualization.overview.view"
	PermVirtualizationVMsView                          = "virtualization.vms.view"
	PermVirtualizationVMsManage                        = "virtualization.vms.manage"
	PermVirtualizationVMsCreate                        = "virtualization.vms.create"
	PermVirtualizationVMsPower                         = "virtualization.vms.power"
	PermVirtualizationVMsResize                        = "virtualization.vms.resize"
	PermVirtualizationVMsDelete                        = "virtualization.vms.delete"
	PermVirtualizationClustersView                     = "virtualization.clusters.view"
	PermVirtualizationClustersManage                   = "virtualization.clusters.manage"
	PermVirtualizationImagesView                       = "virtualization.images.view"
	PermVirtualizationImagesManage                     = "virtualization.images.manage"
	PermVirtualizationStorageView                      = "virtualization.storage.view"
	PermVirtualizationFlavorsView                      = "virtualization.flavors.view"
	PermVirtualizationFlavorsManage                    = "virtualization.flavors.manage"
	PermVirtualizationOperationsView                   = "virtualization.operations.view"
	PermVirtualizationOperationsManage                 = "virtualization.operations.manage"
	PermVirtualizationSyncView                         = "virtualization.sync.view"
	PermVirtualizationSyncManage                       = "virtualization.sync.manage"
	PermVirtualizationVMsMetrics                       = "virtualization.vms.metrics"
	PermVirtualizationVMsConsole                       = "virtualization.vms.console"
	PermDockerOverviewView                             = "docker.overview.view"
	PermDockerHostsView                                = "docker.hosts.view"
	PermDockerHostsManage                              = "docker.hosts.manage"
	PermDockerProjectsView                             = "docker.projects.view"
	PermDockerProjectsManage                           = "docker.projects.manage"
	PermDockerProjectsDeploy                           = "docker.projects.deploy"
	PermDockerServicesView                             = "docker.services.view"
	PermDockerServicesFiles                            = "docker.services.files"
	PermDockerServicesManage                           = "docker.services.manage"
	PermDockerPortsView                                = "docker.ports.view"
	PermDockerPortsManage                              = "docker.ports.manage"
	PermDockerTemplatesView                            = "docker.templates.view"
	PermDockerTemplatesManage                          = "docker.templates.manage"
	PermDockerOperationsView                           = "docker.operations.view"
	PermDockerOperationsManage                         = "docker.operations.manage"
	PermAccessUsersView                                = "access.users.view"
	PermAccessUsersInheritHeyaAssets                   = "access.users.inherit-heya-assets"
	PermAccessUsersManage                              = "access.users.manage"
	PermAccessRolesView                                = "access.roles.view"
	PermAccessRolesManage                              = "access.roles.manage"
	PermAccessGroupsView                               = "access.groups.view"
	PermAccessGroupsManage                             = "access.groups.manage"
	PermAccessPoliciesView                             = "access.policies.view"
	PermAccessPoliciesManage                           = "access.policies.manage"
	PermAccessScopeGrantsView                          = "access.scope-grants.view"
	PermAccessScopeGrantsManage                        = "access.scope-grants.manage"
	PermAccessDirectoryView                            = "access.directory.view"
	PermAccessDirectoryManage                          = "access.directory.manage"
	PermAccessDirectorySync                            = "access.directory.sync"
	PermAccessDirectoryPeopleManage                    = "access.directory.people.manage"
	PermAccessIdentityLinkManage                       = "access.identity.link.manage"
	PermSystemOnlineUsersView                          = "system.online-users.view"
	PermSystemOnlineUsersManage                        = "system.online-users.manage"
	PermSystemAnnouncementsView                        = "system.announcements.view"
	PermSystemAnnouncementsManage                      = "system.announcements.manage"
	PermSystemMenusView                                = "system.menus.view"
	PermSystemMenusManage                              = "system.menus.manage"
	PermSystemAuditView                                = "system.audit.view"
	PermSystemOperationsView                           = "system.operations.view"
	PermSettingsIdentityView                           = "settings.identity.view"
	PermSettingsIdentityManage                         = "settings.identity.manage"
	PermSettingsAIView                                 = "settings.ai.view"
	PermSettingsAIManage                               = "settings.ai.manage"
	PermSettingsBrandingView                           = "settings.branding.view"
	PermSettingsBrandingManage                         = "settings.branding.manage"
	PermSettingsRuntimeConfigView                      = "settings.runtime-config.view"
	PermSettingsRuntimeConfigManage                    = "settings.runtime-config.manage"
	PermSettingsBackupView                             = "settings.backup.view"
	PermSettingsBackupManage                           = "settings.backup.manage"
	PermSettingsSystemIntegrationsView                 = "settings.system-integrations.view"
	PermSettingsSystemIntegrationsManage               = "settings.system-integrations.manage"
	PermSoftwarePackageCreate                          = "software.package.create"
	PermSoftwarePackageDelete                          = "software.package.delete"
	PermSoftwarePackageView                            = "software.package.view"
	PermAppHostingAdminManage                          = "apphosting.admin.manage"
	PermAppHostingAdminView                            = "apphosting.admin.view"
	PermAppHostingAppsPublish                          = "apphosting.apps.publish"
	PermAppHostingAppsView                             = "apphosting.apps.view"
	PermDockerDLPPolicyView                            = "docker.dlp-policy.view"
	PermDockerDLPPolicyUpdate                          = "docker.dlp-policy.update"
	PermDockerDLPPolicyPublish                         = "docker.dlp-policy.publish"
	PermDockerDLPEventsView                            = "docker.dlp-events.view"
	PermDockerDLPAppealsReview                         = "docker.dlp-appeals.review"
	PermNetworkDLPLinkageManage                        = "network_access.dlp_linkage.manage"
	PermAIGatewayApprovalsView                         = "ai.gateway.approvals.view"
	PermAIGatewayClientsView                           = "ai.gateway.clients.view"
	PermAIGatewayGrantsView                            = "ai.gateway.grants.view"
	PermAIGatewayPoliciesView                          = "ai.gateway.policies.view"
	PermAIGatewaySkillsView                            = "ai.gateway.skills.view"
	PermAIGatewayTokensView                            = "ai.gateway.tokens.view"
	PermNetworkAccessContentTransfersView              = "network_access.content_transfers.view"
	PermNetworkAccessContentDestinationsView           = "network_access.content_destinations.view"
	PermNetworkAccessContentTransferEventsView         = "network_access.content_transfer_events.view"
	PermNetworkAccessEndpointResponsePoliciesView      = "network_access.endpoint_response_policies.view"
	PermNetworkAccessEndpointResponseEventsView        = "network_access.endpoint_response_events.view"
	PermNetworkAccessEndpointResponseEventsMaintenance = "network_access.endpoint_response_events.maintenance"
	PermNetworkAccessVPNProfilesView                   = "network_access.vpn_profiles.view"
	PermNetworkAccessVPNProfilesCreate                 = "network_access.vpn_profiles.create"
	PermNetworkAccessVPNProfilesUpdate                 = "network_access.vpn_profiles.update"
	PermNetworkAccessVPNProfilesPublish                = "network_access.vpn_profiles.publish"
	PermNetworkAccessVPNProfilesDelete                 = "network_access.vpn_profiles.delete"
	PermNetworkAccessVPNSelectionPoliciesView          = "network_access.vpn_selection_policies.view"
	PermNetworkAccessVPNSelectionPoliciesCreate        = "network_access.vpn_selection_policies.create"
	PermNetworkAccessVPNSelectionPoliciesUpdate        = "network_access.vpn_selection_policies.update"
	PermNetworkAccessVPNSelectionPoliciesPublish       = "network_access.vpn_selection_policies.publish"
	PermNetworkAccessVPNSelectionPoliciesDelete        = "network_access.vpn_selection_policies.delete"
	PermNetworkAccessVPNSelectionPoliciesPreview       = "network_access.vpn_selection_policies.preview"
	PermNetworkAccessVPNDashboardView                  = "network_access.vpn_dashboard.view"
	PermNetworkAccessVPNSessionsView                   = "network_access.vpn_sessions.view"
	PermNetworkAccessVPNSessionsRevoke                 = "network_access.vpn_sessions.revoke"
	PermNetworkAccessVPNSessionsRelease                = "network_access.vpn_sessions.release"
	PermPlatformConfigurationSecretsView               = "platform.configuration.secrets.view"
	PermPlatformNetworkCertificatesRetry               = "platform.network.certificates.retry"
	PermPlatformNetworkServicesView                    = "platform.network.services.view"
	PermPlatformNetworkEndpointSlicesView              = "platform.network.endpoint-slices.view"
	PermPlatformNetworkIngressesView                   = "platform.network.ingresses.view"
	PermPlatformNetworkIngressClassesView              = "platform.network.ingress-classes.view"
	PermPlatformNetworkGatewayClassesView              = "platform.network.gateway-classes.view"
	PermPlatformNetworkGatewaysView                    = "platform.network.gateways.view"
	PermPlatformNetworkHTTPRoutesView                  = "platform.network.http-routes.view"
	PermPlatformNetworkGRPCRoutesView                  = "platform.network.grpc-routes.view"
	PermPlatformNetworkBackendTLSPoliciesView          = "platform.network.backend-tls-policies.view"
	PermPlatformNetworkReferenceGrantsView             = "platform.network.reference-grants.view"
	PermPlatformObservabilityLoggingEnable             = "platform.observability.logging.enable"
	PermPlatformObservabilityLoggingDisable            = "platform.observability.logging.disable"
	PermPlatformResourceMonitoringOverviewView         = "platform.resource-monitoring.overview.view"
	PermPlatformResourceMonitoringCPUView              = "platform.resource-monitoring.cpu.view"
	PermPlatformResourceMonitoringMemoryView           = "platform.resource-monitoring.memory.view"
	PermPlatformResourceMonitoringConntrackView        = "platform.resource-monitoring.conntrack.view"
	PermPlatformResourceMonitoringPodsView             = "platform.resource-monitoring.pods.view"
	PermVirtualizationVMsConnect                       = "virtualization.vms.connect"
	PermVirtualizationVMAccessUpdate                   = "virtualization.vm_access.update"
)

var (
	rolePermissionMatrixMu sync.RWMutex
	rolePermissionMatrix   map[string][]string
)

var resourceMonitoringPermissionKeys = []string{
	PermPlatformResourceMonitoringOverviewView,
	PermPlatformResourceMonitoringCPUView,
	PermPlatformResourceMonitoringMemoryView,
	PermPlatformResourceMonitoringConntrackView,
	PermPlatformResourceMonitoringPodsView,
}

func allPermissionKeys() []string {
	catalog, err := loadPermissionCatalog()
	if err != nil {
		return nil
	}
	keys := make([]string, 0, len(catalog.Permissions))
	for _, permission := range catalog.Permissions {
		keys = append(keys, permission.Key)
	}
	return normalizePermissionKeys(keys)
}

func ManagedActionPermission(managePermissionKey, action string) string {
	managePermissionKey = strings.TrimSpace(managePermissionKey)
	action = strings.TrimSpace(action)
	if !strings.HasSuffix(managePermissionKey, ".manage") || action == "" {
		panic("managed action permission requires a .manage key and non-empty action")
	}
	return strings.TrimSuffix(managePermissionKey, ".manage") + "." + action
}

func PlatformActionPermission(resourceGroup, kind, action string) string {
	resourceGroup = strings.TrimSpace(resourceGroup)
	kind = strings.TrimSpace(kind)
	action = strings.TrimSpace(action)
	if kind == "" || action == "" {
		panic("platform action permission requires non-empty kind and action")
	}

	var resource string
	switch strings.ToLower(kind) {
	case "deployment":
		resource = "deployment"
	case "pod":
		resource = "pods"
	case "cluster":
		resource = "clusters"
	case "namespace":
		resource = "namespaces"
	case "node":
		resource = "nodes"
	case "helmrelease":
		resource = "helm.releases"
	case "logcollection":
		resource = "observability.logging"
	case "crd", "customresourcedefinition":
		resource = "extensions.crds"
	default:
		if resourceGroup == "extensions" {
			resource = "extensions.custom-resources"
		} else {
			resource = resourceGroup + "." + pluralPermissionResource(kind)
		}
	}
	return "platform." + strings.Trim(resource, ".") + "." + action
}

func pluralPermissionResource(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "httproute":
		return "http-routes"
	case "grpcroute":
		return "grpc-routes"
	case "backendtlspolicy":
		return "backend-tls-policies"
	}
	runes := []rune(strings.TrimSpace(kind))
	var name strings.Builder
	for index, current := range runes {
		if index > 0 && unicode.IsUpper(current) && (unicode.IsLower(runes[index-1]) || unicode.IsDigit(runes[index-1])) {
			name.WriteByte('-')
		}
		name.WriteRune(unicode.ToLower(current))
	}
	value := name.String()
	switch {
	case strings.HasSuffix(value, "y") && len(value) > 1 && !strings.ContainsRune("aeiou", rune(value[len(value)-2])):
		return strings.TrimSuffix(value, "y") + "ies"
	case strings.HasSuffix(value, "s"), strings.HasSuffix(value, "x"), strings.HasSuffix(value, "z"), strings.HasSuffix(value, "ch"), strings.HasSuffix(value, "sh"):
		return value + "es"
	default:
		return value + "s"
	}
}

var opsRolePermissionKeys = []string{
	PermDeliveryTriggersView,
	PermDeliveryTemplateSourcesView,
	PermDeliveryTriggersCreate,
	PermDeliveryTriggersUpdate,
	PermDeliveryTemplateSourcesCreate,
	PermDeliveryTemplateSourcesUpdate,
	PermDeliveryTemplateSourcesDelete,
	PermDeliveryTemplateSourcesSync,
	PermWorkbenchAIView,
	PermWorkbenchComputeView,
	PermWorkbenchDeliveryView,
	PermWorkbenchHomeView,
	PermWorkbenchMonitoringView,
	PermWorkbenchPlatformView,
	PermWorkbenchSecurityView,
	PermWorkbenchSettingsView,
	PermSoftwarePackageView,
	PermWorkspaceApplicationView,
	PermWorkspaceResourceView,
	PermOverviewView,
	PermPlatformNodesView,
	PermPlatformNamespacesView,
	PermPlatformDeploymentView,
	PermPlatformPodsView,
	"platform.workloads.cron-jobs.view",
	"platform.workloads.daemon-sets.view",
	"platform.workloads.jobs.view",
	PermPlatformWorkloadsOverviewView,
	"platform.workloads.replica-sets.view",
	"platform.workloads.replication-controllers.view",
	"platform.workloads.stateful-sets.view",
	"platform.configuration.config-maps.view",
	"platform.configuration.horizontal-pod-autoscalers.view",
	"platform.configuration.leases.view",
	"platform.configuration.limit-ranges.view",
	"platform.configuration.mutating-webhook-configurations.view",
	"platform.configuration.pod-disruption-budgets.view",
	"platform.configuration.priority-classes.view",
	"platform.configuration.resource-quotas.view",
	"platform.configuration.runtime-classes.view",
	PermPlatformConfigurationSecretsView,
	"platform.configuration.validating-webhook-configurations.view",
	PermPlatformConfigurationSecretDataView,
	PermPlatformNetworkBackendTLSPoliciesView,
	PermPlatformNetworkEndpointSlicesView,
	PermPlatformNetworkGatewayClassesView,
	PermPlatformNetworkGatewaysView,
	PermPlatformNetworkGRPCRoutesView,
	PermPlatformNetworkHTTPRoutesView,
	PermPlatformNetworkIngressClassesView,
	PermPlatformNetworkIngressesView,
	"platform.network.network-policies.view",
	"platform.network.port-forwards.view",
	PermPlatformNetworkReferenceGrantsView,
	PermPlatformNetworkServicesView,
	PermPlatformNetworkTopologyView,
	"platform.storage.persistent-volume-claims.view",
	"platform.storage.persistent-volumes.view",
	"platform.storage.storage-classes.view",
	PermPlatformExtensionsView,
	PermPlatformHelmView,
	PermPlatformHelmValuesView,
	PermPlatformClustersView,
	PermPlatformResourceCreationUse,
	PermPlatformDeploymentCreate,
	PermPlatformDeploymentRestart,
	PermPlatformDeploymentScale,
	PermPlatformDeploymentRollback,
	PermPlatformDeploymentUpdate,
	PermPlatformPodsLogs,
	PermDeliveryApplicationsView,
	PermDeliveryApplicationsCreate,
	PermDeliveryApplicationsUpdate,
	PermDeliveryApplicationServicesView,
	"delivery.application-services.create",
	"delivery.application-services.delete",
	"delivery.application-services.update",
	PermDeliveryApplicationEnvView,
	"delivery.application-environments.create",
	"delivery.application-environments.delete",
	"delivery.application-environments.update",
	PermDeliveryWorkflowTemplatesView,
	"delivery.workflow-templates.create",
	"delivery.workflow-templates.delete",
	"delivery.workflow-templates.update",
	PermDeliveryDeploymentTemplatesView,
	PermDeliveryBuildTemplatesView,
	PermDeliveryDeploymentTemplatesCreate,
	PermDeliveryDeploymentTemplatesUpdate,
	PermDeliveryDeploymentTemplatesDelete,
	"delivery.build-templates.create",
	"delivery.build-templates.delete",
	"delivery.build-templates.update",
	PermDeliveryBuildsTrigger,
	PermDeliveryReleaseBundlesView,
	PermDeliveryExecutionTasksView,
	"delivery.execution-tasks.cancel",
	"delivery.execution-tasks.claim",
	"delivery.execution-tasks.retry",
	PermDeliveryReleaseBoardView,
	PermDeliveryWorkflowsView,
	PermDeliveryWorkflowsTrigger,
	PermDeliveryReleasesView,
	PermDeliveryReleasesTrigger,
	PermDeliveryRegistriesView,
	"delivery.registries.create",
	"delivery.registries.delete",
	"delivery.registries.update",
	"delivery.manifest-sources.sync",
	"delivery.manifest-sources.update",
	"delivery.manifest-deployments.create",
	"delivery.manifest-deployments.delete",
	"delivery.manifest-deployments.preflight",
	"delivery.manifest-deployments.trigger",
	"delivery.manifest-deployments.update",
	PermDeliveryManifestDriftRepair,
	PermDeliveryManifestDriftAdopt,
	PermObserveMonitoringView,
	PermObserveLogDataSourcesView,
	"observe.log-data-sources.create",
	"observe.log-data-sources.update",
	"observe.log-data-sources.validate",
	PermObserveAlertsView,
	PermObserveAlertsAcknowledge,
	PermObserveAlertsAssign,
	"observe.alerts.create",
	"observe.alerts.update",
	PermObserveAlertRulesView,
	"observe.alert-rules.create",
	"observe.alert-rules.test",
	"observe.alert-rules.update",
	"observe.alert-rules.validate",
	PermObserveAlertIntegrationsView,
	"observe.alert-integrations.create",
	"observe.alert-integrations.test",
	"observe.alert-integrations.update",
	PermObserveNotificationsView,
	"observe.notifications.create",
	"observe.notifications.update",
	PermObserveOncallView,
	"observe.oncall.create",
	"observe.oncall.update",
	PermObserveHealingView,
	"observe.healing.approve",
	"observe.healing.create",
	"observe.healing.heal",
	"observe.healing.reject",
	"observe.healing.retry",
	"observe.healing.update",
	PermObserveEventsView,
	PermObserveAIView,
	PermObserveAIChatUse,
	PermObserveAIRootCauseRun,
	"observe.ai.inspection.cancel",
	"observe.ai.inspection.create",
	"observe.ai.inspection.delete",
	"observe.ai.inspection.update",
	"observe.ai.inspection.validate",
	PermObserveAIInspectionRun,
	PermAIKnowledgeView,
	"ai.knowledge.create",
	"ai.knowledge.update",
	"ai.knowledge.delete",
	PermAIKnowledgeConnectorsView,
	"ai.knowledge.connectors.create",
	"ai.knowledge.connectors.validate",
	PermAIKnowledgeIngestionOperate,
	PermAIContextInspect,
	PermAIEvaluationsView,
	"ai.evaluations.create",
	"ai.evaluations.update",
	"ai.evaluations.delete",
	"ai.evaluations.complete",
	PermAIAgentProvidersView,
	"ai.agent-providers.acknowledge",
	"ai.agent-providers.create",
	"ai.agent-providers.update",
	PermAIGatewayView,
	PermAIGatewayInvoke,
	"ai.gateway.approvals.approve",
	"ai.gateway.approvals.cancel",
	"ai.gateway.approvals.reject",
	"ai.gateway.clients.create",
	"ai.gateway.clients.update",
	"ai.gateway.grants.create",
	"ai.gateway.grants.delete",
	"ai.gateway.policies.create",
	"ai.gateway.policies.delete",
	"ai.gateway.policies.update",
	"ai.gateway.skills.create",
	"ai.gateway.skills.delete",
	"ai.gateway.skills.update",
	"ai.gateway.tokens.create",
	"ai.gateway.tokens.revoke",
	"ai.gateway.tokens.rotate",
	PermAIGatewayRelayView,
	PermAIGatewayRelayInvoke,
	"ai.gateway.relay.create",
	"ai.gateway.relay.delete",
	"ai.gateway.relay.test",
	"ai.gateway.relay.update",
	PermPluginView,
	PermPluginInstall,
	PermPluginConfigure,
	PermPluginLifecycle,
	PermPluginRemove,
	PermPluginUpgrade,
	PermPluginConfigureSecrets,
	PermSecretView,
	PermSecretCreate,
	PermSecretRevoke,
	PermSecretRotate,
	PermSecretUpdate,
	PermSecretUse,
	PermIdentityPortalView,
	PermIdentityAuditView,
	PermVirtualizationOverviewView,
	PermVirtualizationVMsView,
	PermVirtualizationVMsCreate,
	PermVirtualizationVMsPower,
	PermVirtualizationVMsResize,
	PermVirtualizationVMsDelete,
	PermVirtualizationClustersView,
	PermVirtualizationImagesView,
	"virtualization.images.create",
	"virtualization.images.delete",
	"virtualization.images.update",
	PermVirtualizationStorageView,
	PermVirtualizationFlavorsView,
	PermVirtualizationOperationsView,
	PermVirtualizationSyncView,
	"virtualization.sync.sync",
	PermVirtualizationVMsMetrics,
	PermVirtualizationVMsConsole,
	PermDockerOverviewView,
	PermDockerHostsView,
	"docker.hosts.create",
	"docker.hosts.delete",
	"docker.hosts.update",
	PermDockerProjectsView,
	"docker.projects.create",
	"docker.projects.delete",
	"docker.projects.update",
	PermDockerProjectsDeploy,
	PermDockerServicesView,
	PermDockerServicesFiles,
	"docker.services.start",
	"docker.services.stop",
	"docker.services.restart",
	"docker.services.logs",
	"docker.services.terminal",
	PermDockerPortsView,
	"docker.ports.create",
	"docker.ports.delete",
	"docker.ports.update",
	PermDockerTemplatesView,
	"docker.templates.create",
	"docker.templates.delete",
	"docker.templates.update",
	PermDockerOperationsView,
	"docker.operations.cancel",
	"docker.operations.claim",
	"docker.operations.retry",
	PermSystemAuditView,
	PermSystemOperationsView,
	PermAccessUsersView,
	"access.users.create",
	"access.users.delete",
	"access.users.replace-roles",
	"access.users.replace-teams",
	"access.users.revoke-sessions",
	"access.users.update",
	PermAccessRolesView,
	"access.roles.create",
	"access.roles.delete",
	"access.roles.update",
	PermAccessGroupsView,
	"access.groups.create",
	"access.groups.delete",
	"access.groups.update",
	PermAccessPoliciesView,
	"access.policies.create",
	"access.policies.delete",
	"access.policies.update",
	PermAccessScopeGrantsView,
	"access.scope-grants.create",
	"access.scope-grants.delete",
	"access.scope-grants.update",
	PermAccessDirectoryView,
	"access.directory.create",
	"access.directory.update",
	"access.directory.delete",
	"access.directory.validate",
	PermAccessDirectorySync,
	"access.directory.people.resolve",
	"access.identity.link.unlink",
	PermSettingsAIView,
	"settings.ai.update",
	PermSettingsBrandingView,
	"settings.branding.create",
	"settings.branding.update",
	PermSettingsRuntimeConfigView,
	PermSettingsBackupView,
	PermSettingsBackupManage,
	PermAppHostingAdminView,
	PermAppHostingAdminManage,
	PermAppHostingAppsView,
	PermAppHostingAppsPublish,
}
var developerRolePermissionKeys = []string{
	PermAppHostingAppsView,
	PermAppHostingAppsPublish,
	PermDeliveryTriggersView,
	PermDeliveryTemplateSourcesView,
	PermWorkbenchAIView,
	PermWorkbenchComputeView,
	PermWorkbenchDeliveryView,
	PermWorkbenchHomeView,
	PermWorkbenchMonitoringView,
	PermWorkbenchPlatformView,
	PermWorkbenchSecurityView,
	PermWorkbenchSettingsView,
	PermSoftwarePackageView,
	PermWorkspaceApplicationView,
	PermWorkspaceResourceView,
	PermOverviewView,
	PermPlatformNodesView,
	PermPlatformNamespacesView,
	PermPlatformDeploymentView,
	PermPlatformPodsView,
	"platform.workloads.cron-jobs.view",
	"platform.workloads.daemon-sets.view",
	"platform.workloads.jobs.view",
	PermPlatformWorkloadsOverviewView,
	"platform.workloads.replica-sets.view",
	"platform.workloads.replication-controllers.view",
	"platform.workloads.stateful-sets.view",
	"platform.configuration.config-maps.view",
	"platform.configuration.horizontal-pod-autoscalers.view",
	"platform.configuration.leases.view",
	"platform.configuration.limit-ranges.view",
	"platform.configuration.mutating-webhook-configurations.view",
	"platform.configuration.pod-disruption-budgets.view",
	"platform.configuration.priority-classes.view",
	"platform.configuration.resource-quotas.view",
	"platform.configuration.runtime-classes.view",
	PermPlatformConfigurationSecretsView,
	"platform.configuration.validating-webhook-configurations.view",
	PermPlatformNetworkBackendTLSPoliciesView,
	PermPlatformNetworkEndpointSlicesView,
	PermPlatformNetworkGatewayClassesView,
	PermPlatformNetworkGatewaysView,
	PermPlatformNetworkGRPCRoutesView,
	PermPlatformNetworkHTTPRoutesView,
	PermPlatformNetworkIngressClassesView,
	PermPlatformNetworkIngressesView,
	"platform.network.network-policies.view",
	"platform.network.port-forwards.view",
	PermPlatformNetworkReferenceGrantsView,
	PermPlatformNetworkServicesView,
	PermPlatformNetworkTopologyView,
	"platform.storage.persistent-volume-claims.view",
	"platform.storage.persistent-volumes.view",
	"platform.storage.storage-classes.view",
	PermPlatformExtensionsView,
	PermPlatformHelmView,
	PermPlatformDeploymentRestart,
	PermPlatformDeploymentScale,
	PermPlatformPodsLogs,
	PermObserveMonitoringView,
	PermObserveAlertsView,
	PermObserveAlertsAcknowledge,
	PermObserveAlertIntegrationsView,
	PermObserveEventsView,
	PermObserveAIView,
	PermObserveAIChatUse,
	PermObserveAIRootCauseRun,
	PermObserveAIInspectionRun,
	PermAIKnowledgeView,
	PermAIKnowledgeConnectorsView,
	PermAIContextInspect,
	PermAIEvaluationsView,
	"ai.evaluations.create",
	"ai.evaluations.update",
	"ai.evaluations.delete",
	"ai.evaluations.complete",
	PermAIAgentProvidersView,
	PermAIGatewayView,
	PermAIGatewayInvoke,
	PermAIGatewayRelayView,
	PermAIGatewayRelayInvoke,
	PermSecretView,
	PermSecretUse,
	PermPluginView,
	PermIdentityPortalView,
	PermDeliveryApplicationsView,
	PermDeliveryApplicationServicesView,
	PermDeliveryApplicationEnvView,
	PermDeliveryWorkflowTemplatesView,
	PermDeliveryDeploymentTemplatesView,
	PermDeliveryBuildTemplatesView,
	PermDeliveryBuildsTrigger,
	PermDeliveryReleaseBundlesView,
	PermDeliveryExecutionTasksView,
	PermDeliveryReleaseBoardView,
	PermDeliveryWorkflowsView,
	PermDeliveryWorkflowsTrigger,
	PermDeliveryReleasesView,
	PermDeliveryReleasesTrigger,
	"delivery.manifest-sources.sync",
	"delivery.manifest-sources.update",
	"delivery.manifest-deployments.create",
	"delivery.manifest-deployments.delete",
	"delivery.manifest-deployments.preflight",
	"delivery.manifest-deployments.trigger",
	"delivery.manifest-deployments.update",
	PermDockerOverviewView,
	PermDockerHostsView,
	PermDockerProjectsView,
	"docker.projects.create",
	"docker.projects.delete",
	"docker.projects.update",
	PermDockerProjectsDeploy,
	PermDockerServicesView,
	PermDockerServicesFiles,
	"docker.services.start",
	"docker.services.stop",
	"docker.services.restart",
	"docker.services.logs",
	"docker.services.terminal",
	PermDockerPortsView,
	"docker.ports.create",
	"docker.ports.delete",
	"docker.ports.update",
	PermDockerTemplatesView,
	PermDockerOperationsView,
}
var testerRolePermissionKeys = []string{
	PermWorkbenchDeliveryView,
	PermWorkbenchHomeView,
	PermSoftwarePackageView,
	PermWorkspaceApplicationView,
	PermOverviewView,
	PermDeliveryApplicationsView,
	PermDeliveryApplicationServicesView,
	PermDeliveryApplicationEnvView,
	PermDeliveryReleaseBundlesView,
	PermDeliveryExecutionTasksView,
	PermIdentityPortalView,
}
var readonlyRolePermissionKeys = []string{
	PermWorkbenchAIView,
	PermWorkbenchComputeView,
	PermWorkbenchDeliveryView,
	PermWorkbenchHomeView,
	PermWorkbenchMonitoringView,
	PermWorkbenchPlatformView,
	PermWorkbenchSecurityView,
	PermWorkbenchSettingsView,
	PermSoftwarePackageView,
	PermWorkspaceApplicationView,
	PermWorkspaceResourceView,
	PermOverviewView,
	PermPlatformNodesView,
	PermPlatformNamespacesView,
	PermPlatformDeploymentView,
	PermPlatformPodsView,
	"platform.workloads.cron-jobs.view",
	"platform.workloads.daemon-sets.view",
	"platform.workloads.jobs.view",
	PermPlatformWorkloadsOverviewView,
	"platform.workloads.replica-sets.view",
	"platform.workloads.replication-controllers.view",
	"platform.workloads.stateful-sets.view",
	"platform.configuration.config-maps.view",
	"platform.configuration.horizontal-pod-autoscalers.view",
	"platform.configuration.leases.view",
	"platform.configuration.limit-ranges.view",
	"platform.configuration.mutating-webhook-configurations.view",
	"platform.configuration.pod-disruption-budgets.view",
	"platform.configuration.priority-classes.view",
	"platform.configuration.resource-quotas.view",
	"platform.configuration.runtime-classes.view",
	PermPlatformConfigurationSecretsView,
	"platform.configuration.validating-webhook-configurations.view",
	PermPlatformNetworkBackendTLSPoliciesView,
	PermPlatformNetworkEndpointSlicesView,
	PermPlatformNetworkGatewayClassesView,
	PermPlatformNetworkGatewaysView,
	PermPlatformNetworkGRPCRoutesView,
	PermPlatformNetworkHTTPRoutesView,
	PermPlatformNetworkIngressClassesView,
	PermPlatformNetworkIngressesView,
	"platform.network.network-policies.view",
	"platform.network.port-forwards.view",
	PermPlatformNetworkReferenceGrantsView,
	PermPlatformNetworkServicesView,
	PermPlatformNetworkTopologyView,
	"platform.storage.persistent-volume-claims.view",
	"platform.storage.persistent-volumes.view",
	"platform.storage.storage-classes.view",
	PermPlatformExtensionsView,
	PermPlatformHelmView,
	PermPlatformClustersView,
	PermPlatformPodsLogs,
	PermDeliveryApplicationsView,
	PermDeliveryApplicationServicesView,
	PermDeliveryApplicationEnvView,
	PermDeliveryReleaseBundlesView,
	PermDeliveryExecutionTasksView,
	PermDeliveryReleaseBoardView,
	PermDeliveryWorkflowsView,
	PermDeliveryReleasesView,
	PermObserveMonitoringView,
	PermObserveAlertsView,
	PermObserveAlertIntegrationsView,
	PermObserveEventsView,
	PermObserveAIView,
	PermAIKnowledgeView,
	PermAIKnowledgeConnectorsView,
	PermAIContextInspect,
	PermAIEvaluationsView,
	PermAIAgentProvidersView,
	PermAIGatewayView,
	PermAIGatewayRelayView,
	PermSecretView,
	PermPluginView,
	PermIdentityPortalView,
	PermDockerOverviewView,
	PermDockerHostsView,
	PermDockerProjectsView,
	PermDockerServicesView,
	PermDockerPortsView,
	PermDockerTemplatesView,
	PermDockerOperationsView,
}
var auditorRolePermissionKeys = []string{
	PermWorkbenchHomeView,
	PermWorkbenchMonitoringView,
	PermWorkbenchPlatformView,
	PermWorkbenchSecurityView,
	PermWorkbenchSettingsView,
	PermSoftwarePackageView,
	PermWorkspaceResourceView,
	PermOverviewView,
	PermObserveMonitoringView,
	PermObserveAlertsView,
	PermObserveAlertIntegrationsView,
	PermObserveNotificationsView,
	PermObserveEventsView,
	PermSystemAuditView,
	PermSystemOperationsView,
	PermPluginView,
	PermIdentityPortalView,
	PermIdentityAuditView,
	PermAppHostingAdminView,
}

func defaultRolePermissions() map[string][]string {
	adminPermissions := slices.DeleteFunc(allPermissionKeys(), func(key string) bool {
		return key == PermSpaceMapAssistantVisitsViewAll
	})
	return map[string][]string{
		"admin":     adminPermissions,
		"ops":       append(append([]string(nil), opsRolePermissionKeys...), resourceMonitoringPermissionKeys...),
		"developer": append([]string(nil), developerRolePermissionKeys...),
		"tester":    append([]string(nil), testerRolePermissionKeys...),
		"readonly":  append(append([]string(nil), readonlyRolePermissionKeys...), resourceMonitoringPermissionKeys...),
		"auditor":   append([]string(nil), auditorRolePermissionKeys...),
	}
}

func normalizePermissionKeys(permissionKeys []string) []string {
	keys := make([]string, 0, len(permissionKeys))
	for _, permissionKey := range permissionKeys {
		value := strings.TrimSpace(permissionKey)
		if value == "" || slices.Contains(keys, value) {
			continue
		}
		keys = append(keys, value)
	}
	sort.Strings(keys)
	return keys
}

func SetRolePermissionMatrix(matrix map[string][]string) {
	rolePermissionMatrixMu.Lock()
	defer rolePermissionMatrixMu.Unlock()
	if len(matrix) == 0 {
		rolePermissionMatrix = nil
		return
	}
	rolePermissionMatrix = make(map[string][]string, len(matrix))
	for roleID, keys := range matrix {
		rolePermissionMatrix[strings.TrimSpace(roleID)] = normalizePermissionKeys(keys)
	}
}

func SetRolePermissionKeys(roleID string, permissionKeys []string) {
	rolePermissionMatrixMu.Lock()
	defer rolePermissionMatrixMu.Unlock()
	if rolePermissionMatrix == nil {
		rolePermissionMatrix = map[string][]string{}
	}
	rolePermissionMatrix[strings.TrimSpace(roleID)] = normalizePermissionKeys(permissionKeys)
}

func DeleteRolePermissionKeys(roleID string) {
	rolePermissionMatrixMu.Lock()
	defer rolePermissionMatrixMu.Unlock()
	delete(rolePermissionMatrix, strings.TrimSpace(roleID))
	if len(rolePermissionMatrix) == 0 {
		rolePermissionMatrix = nil
	}
}

func effectiveRolePermissionMatrix() map[string][]string {
	matrix := defaultRolePermissions()
	rolePermissionMatrixMu.RLock()
	defer rolePermissionMatrixMu.RUnlock()
	for roleID, keys := range rolePermissionMatrix {
		matrix[roleID] = append([]string(nil), keys...)
	}
	return matrix
}

func DefaultPermissionKeysForRole(roleID string) []string {
	matrix := defaultRolePermissions()
	return normalizePermissionKeys(matrix[strings.TrimSpace(roleID)])
}

func PermissionKeysForRoles(roles []string) []string {
	matrix := effectiveRolePermissionMatrix()
	keys := make([]string, 0)
	for _, role := range roles {
		for _, permission := range matrix[strings.TrimSpace(role)] {
			if !slices.Contains(keys, permission) {
				keys = append(keys, permission)
			}
		}
	}
	return normalizePermissionKeys(keys)
}

func HasPermission(roles []string, permissionKey string) bool {
	if strings.TrimSpace(permissionKey) == "" {
		return true
	}
	return slices.Contains(PermissionKeysForRoles(roles), strings.TrimSpace(permissionKey))
}
