package aigateway

import (
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
)

var defaultToolCatalog = []domainaigateway.ToolCapability{
	{
		Name: "delivery.deployment_templates.list", Title: "List Deployment Templates",
		Description: "List deployment template drafts and their current published versions. Existing services keep their pinned versions.",
		Domain:      "delivery", Action: "list", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryDeploymentTemplatesView},
		MCPAdapterID:   "delivery.v1", MCPToolName: "delivery.deployment_templates.list",
		InputSchema: gatewayObjectSchema(nil, map[string]any{}),
	},
	{
		Name: "delivery.deployment_templates.version", Title: "Read Deployment Template Version",
		Description: "Read one immutable published deployment template version, including its parameter schema and defaults.",
		Domain:      "delivery", Action: "get", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryDeploymentTemplatesView},
		MCPAdapterID:   "delivery.v1", MCPToolName: "delivery.deployment_templates.version",
		InputSchema: gatewayObjectSchema([]string{"templateId", "version"}, map[string]any{
			"templateId": gatewayStringSchema("Deployment template id."),
			"version":    map[string]any{"type": "integer", "minimum": 1},
		}),
	},
	{
		Name: "delivery.deployment_templates.preview", Title: "Preview Service Deployment Configuration",
		Description: "Validate service parameters and environment overrides against a fixed template version, and preview configuration with placeholder artifacts. Does not build, save or deploy.",
		Domain:      "delivery", Action: "preview", RiskLevel: domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryDeploymentTemplatesView, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"application"}, MCPAdapterID: "delivery.v1", MCPToolName: "delivery.deployment_templates.preview",
		InputSchema: gatewayObjectSchema([]string{"applicationId", "templateId", "version", "serviceKey", "parameters"}, map[string]any{
			"applicationId":            gatewayStringSchema("Application receiving the service."),
			"templateId":               gatewayStringSchema("Deployment template id."),
			"version":                  map[string]any{"type": "integer", "minimum": 1},
			"serviceKey":               gatewayStringSchema("Kubernetes-compatible service key."),
			"applicationEnvironmentId": gatewayStringSchema("Optional application environment binding; its namespace is resolved by the server."),
			"parameters":               gatewayFreeformObjectSchema("Typed values validated against the selected template parameter schema; secrets must be references."),
			"overrides":                gatewayFreeformObjectSchema("Only parameters declared as environment-overridable by the template are accepted."),
		}),
	},
	{
		Name:           "network_access.mihomo_profiles.list",
		Title:          "List Mihomo Profiles",
		Description:    "List endpoint mihomo profile metadata without subscription credentials.",
		Domain:         "network_access",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessMihomoProfilesView},
		RequiredScopes: []string{"device"},
		MCPAdapterID:   "network-access.v1",
		MCPToolName:    "network_access.mihomo_profiles.list",
		InputSchema: gatewayObjectSchema(nil, map[string]any{
			"search": gatewayStringSchema("Optional profile search text."), "deviceId": gatewayStringSchema("Optional endpoint device id."),
			"mode":   map[string]any{"type": "string", "enum": []any{"managed_follow", "app_subscription"}},
			"status": map[string]any{"type": "string", "enum": []any{"active", "disabled"}},
			"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "default": 100},
		}),
	},
	{
		Name:           "network_access.telemetry.summary",
		Title:          "Summarize Network Telemetry",
		Description:    "Read bounded heartbeat, RADIUS accounting, network flow, and mihomo aggregate telemetry without raw destinations or event payloads.",
		Domain:         "network_access",
		Action:         "summary",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessTelemetryView},
		RequiredScopes: []string{"producer"},
		MCPAdapterID:   "network-access.v1",
		MCPToolName:    "network_access.telemetry.summary",
		InputSchema: gatewayObjectSchema(nil, map[string]any{
			"from": map[string]any{"type": "string", "format": "date-time"}, "to": map[string]any{"type": "string", "format": "date-time"},
			"producerId": gatewayStringSchema("Optional telemetry producer id."),
			"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "default": 100},
		}),
	},
	{
		Name:           "network_access.conflicts.analyze",
		Title:          "Analyze Network Address Conflicts",
		Description:    "Compare persisted network spaces with LAN, WireGuard, container, Kubernetes, reserved, and mihomo fake-IP ranges.",
		Domain:         "network_access",
		Action:         "analyze",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessPolicyView},
		RequiredScopes: []string{"policy"},
		MCPAdapterID:   "network-access.v1",
		MCPToolName:    "network_access.conflicts.analyze",
		InputSchema:    networkConflictInputSchema(),
		OutputSchema:   networkConflictOutputSchema(),
	},
	{
		Name:             "network_access.access_grants.create",
		Title:            "Create Network Resource Access Grant",
		Description:      "Create an MFA-bound, short-lived, one-time grant for WireGuard ZTNA resource access.",
		Domain:           "network_access",
		Action:           "create",
		RiskLevel:        domainaigateway.RiskLevelHigh,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessAccessGrantsCreate},
		RequiredScopes:   []string{"subject", "device", "site", "resource"},
		MCPAdapterID:     "network-access.v1",
		MCPToolName:      "network_access.access_grants.create",
		RequiresApproval: true,
		InputSchema:      networkAccessGrantCreateInputSchema(),
		OutputSchema:     networkAccessGrantSecretSchema(),
	},
	{
		Name:           "network_access.access_grants.list",
		Title:          "List Network Resource Access Grants",
		Description:    "List short-lived resource access grants without token material or token digests.",
		Domain:         "network_access",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessAccessGrantsView},
		RequiredScopes: []string{"grant"},
		MCPAdapterID:   "network-access.v1",
		MCPToolName:    "network_access.access_grants.list",
		InputSchema:    networkAccessGrantFilterSchema(),
		OutputSchema:   networkAccessGrantListSchema(),
	},
	{
		Name:             "network_access.access_grants.revoke",
		Title:            "Revoke Network Resource Access Grant",
		Description:      "Revoke an unconsumed network resource access grant.",
		Domain:           "network_access",
		Action:           "revoke",
		RiskLevel:        domainaigateway.RiskLevelHigh,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessAccessGrantsRevoke},
		RequiredScopes:   []string{"grant"},
		MCPAdapterID:     "network-access.v1",
		MCPToolName:      "network_access.access_grants.revoke",
		RequiresApproval: true,
		InputSchema: gatewayObjectSchema([]string{"grantId"}, map[string]any{
			"grantId": gatewayStringSchema("Access grant id to revoke."),
		}),
		OutputSchema: networkAccessGrantSchema(),
	},
	{
		Name:             "network_access.gateways.create",
		Title:            "Create Network Gateway",
		Description:      "Create an independently operated WireGuard gateway definition without placing user traffic on the Soha control plane.",
		Domain:           "network_access",
		Action:           "create",
		RiskLevel:        domainaigateway.RiskLevelHigh,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessGatewaysCreate},
		RequiredScopes:   []string{"site", "runtime"},
		MCPAdapterID:     "network-access.v1",
		MCPToolName:      "network_access.gateways.create",
		RequiresApproval: true,
		InputSchema:      networkGatewayInputSchema(false),
		OutputSchema:     networkGatewaySchema(),
	},
	{
		Name:             "network_access.gateways.update",
		Title:            "Update Network Gateway",
		Description:      "Update an existing WireGuard gateway definition, including its split-tunnel overlay and routing mode.",
		Domain:           "network_access",
		Action:           "update",
		RiskLevel:        domainaigateway.RiskLevelHigh,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessGatewaysUpdate},
		RequiredScopes:   []string{"gateway", "site", "runtime"},
		MCPAdapterID:     "network-access.v1",
		MCPToolName:      "network_access.gateways.update",
		RequiresApproval: true,
		InputSchema:      networkGatewayInputSchema(true),
		OutputSchema:     networkGatewaySchema(),
	},
	{
		Name:             "network_access.enrollments.create",
		Title:            "Create Network Runtime Enrollment",
		Description:      "Create a short-lived one-time enrollment token for an endpoint, gateway, or NAS runtime.",
		Domain:           "network_access",
		Action:           "create",
		RiskLevel:        domainaigateway.RiskLevelHigh,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessEnrollmentsCreate},
		RequiredScopes:   []string{"subject", "device", "runtime"},
		MCPAdapterID:     "network-access.v1",
		MCPToolName:      "network_access.enrollments.create",
		RequiresApproval: true,
		InputSchema:      networkEnrollmentCreateInputSchema(),
		OutputSchema:     networkEnrollmentSecretSchema(),
	},
	{
		Name:           "network_access.enrollments.list",
		Title:          "List Network Runtime Enrollments",
		Description:    "List runtime enrollment challenges without token material or token digests.",
		Domain:         "network_access",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessEnrollmentsView},
		RequiredScopes: []string{"enrollment"},
		MCPAdapterID:   "network-access.v1",
		MCPToolName:    "network_access.enrollments.list",
		InputSchema:    networkEnrollmentListInputSchema(),
		OutputSchema:   networkEnrollmentListSchema(),
	},
	{
		Name:             "network_access.enrollments.revoke",
		Title:            "Revoke Network Runtime Enrollment",
		Description:      "Revoke a pending network runtime enrollment challenge.",
		Domain:           "network_access",
		Action:           "revoke",
		RiskLevel:        domainaigateway.RiskLevelHigh,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessEnrollmentsRevoke},
		RequiredScopes:   []string{"enrollment"},
		MCPAdapterID:     "network-access.v1",
		MCPToolName:      "network_access.enrollments.revoke",
		RequiresApproval: true,
		InputSchema: gatewayObjectSchema([]string{"enrollmentId"}, map[string]any{
			"enrollmentId": gatewayStringSchema("Enrollment id to revoke."),
		}),
		OutputSchema: networkEnrollmentSchema(),
	},
	{
		Name:           "network_access.policy.preview",
		Title:          "Preview Network Access Policy",
		Description:    "Evaluate a user, device, resource, site, and access mode without creating a network or resource lease.",
		Domain:         "network_access",
		Action:         "preview",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessPolicyView},
		RequiredScopes: []string{"subject", "policy"},
		MCPAdapterID:   "network-access.v1",
		MCPToolName:    "network_access.policy.preview",
		InputSchema: gatewayObjectSchema([]string{"subjectUserId", "deviceId", "resourceId", "mode"}, map[string]any{
			"subjectUserId": gatewayStringSchema("User id to evaluate."),
			"deviceId":      gatewayStringSchema("Endpoint device id to evaluate."),
			"resourceId":    gatewayStringSchema("Network resource id to evaluate."),
			"siteId":        gatewayStringSchema("Optional asserted site id."),
			"mode": map[string]any{
				"type": "string",
				"enum": []any{"internal_direct", "internal_ztna", "external_vpn", "external_vpn_ztna", "external_direct_ztna"},
			},
		}),
		OutputSchema: networkPolicyPreviewOutputSchema(),
	},
	{
		Name:           "network_access.sessions.list",
		Title:          "List Network Sessions",
		Description:    "List active and historical network sessions by site, NAS runtime, subject, device, or status.",
		Domain:         "network_access",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessSitesView},
		RequiredScopes: []string{"session"},
		MCPAdapterID:   "network-access.v1",
		MCPToolName:    "network_access.sessions.list",
		InputSchema:    networkSessionFilterSchema(),
		OutputSchema:   networkSessionListSchema(),
	},
	{
		Name:           "network_access.session.coa.plan",
		Title:          "Plan Network Session Enforcement",
		Description:    "Preview a CoA or disconnect action, including capability-based fallback, without changing the session.",
		Domain:         "network_access",
		Action:         "plan",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessSitesUpdate},
		RequiredScopes: []string{"session"},
		MCPAdapterID:   "network-access.v1",
		MCPToolName:    "network_access.session.coa.plan",
		InputSchema:    networkSessionActionInputSchema(false),
		OutputSchema:   networkSessionActionPlanSchema(),
	},
	{
		Name:             "network_access.session.coa.execute",
		Title:            "Execute Network Session Enforcement",
		Description:      "Queue the exact approved CoA or disconnect plan for its owning NAS runtime.",
		Domain:           "network_access",
		Action:           "execute",
		RiskLevel:        domainaigateway.RiskLevelHigh,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermNetworkAccessSitesUpdate},
		RequiredScopes:   []string{"session"},
		MCPAdapterID:     "network-access.v1",
		MCPToolName:      "network_access.session.coa.execute",
		RequiresApproval: true,
		InputSchema:      networkSessionActionInputSchema(true),
		OutputSchema:     networkSessionCommandSchema(),
	},
	{
		Name:           "delivery.applications.list",
		Title:          "List Applications",
		Description:    "List soha delivery applications available to the caller.",
		Domain:         "delivery",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"businessLine", "application"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.applications.list",
		InputSchema: gatewayObjectSchema(nil, map[string]any{
			"search": gatewayStringSchema("Optional application name, key, or repository search text."),
			"limit":  gatewayIntegerSchema("Maximum applications to return."),
		}),
	},
	{
		Name:           "delivery.applications.detail",
		Title:          "Get Application Detail",
		Description:    "Read one delivery application detail with bindings, targets, latest release bundle, and execution summary.",
		Domain:         "delivery",
		Action:         "read",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"businessLine", "application"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.applications.detail",
		InputSchema:    gatewayObjectSchema([]string{"applicationId"}, gatewayApplicationIDProperties()),
	},
	{
		Name:        "delivery.repositories.analyze",
		Title:       "Analyze Application Repository",
		Description: "Read bounded repository metadata at a resolved commit using the application's authorized source connection. Returns the same static suggestions and evidence as the Web UI; does not execute repository scripts or change build settings.",
		Domain:      "delivery", Action: "read", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"application"}, MCPAdapterID: "delivery.v1", MCPToolName: "delivery.repositories.analyze",
		InputSchema: gatewayObjectSchema([]string{"applicationId", "repositoryId", "refType", "refName"}, map[string]any{
			"applicationId": gatewayStringSchema("Authorized application ID."),
			"repositoryId":  gatewayStringSchema("Stored repository associated with the application."),
			"refType":       map[string]any{"type": "string", "enum": []string{"branch", "tag", "commit"}},
			"refName":       gatewayStringSchema("Branch, tag, or full commit ID."),
			"projectPath":   gatewayStringSchema("Repository-relative project directory, defaults to '.'; traversal is rejected."),
		}),
	},

	{
		Name:             "delivery.applications.create",
		Title:            "Create Application",
		Description:      "Create a delivery application through the application service.",
		Domain:           "delivery",
		Action:           "create",
		RiskLevel:        domainaigateway.RiskLevelMutate,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsCreate},
		RequiredScopes:   []string{"businessLine"},
		MCPAdapterID:     "delivery.v1",
		MCPToolName:      "delivery.applications.create",
		RequiresApproval: false,
		InputSchema: gatewayObjectSchema([]string{"name", "key", "group", "language", "enabled"}, map[string]any{
			"id":                  gatewayStringSchema("Optional caller-provided application id."),
			"name":                gatewayStringSchema("Application display name."),
			"key":                 gatewayStringSchema("Stable application key."),
			"group":               gatewayStringSchema("Application group."),
			"businessLineId":      gatewayStringSchema("Business line id."),
			"language":            gatewayStringSchema("Primary language or runtime."),
			"description":         gatewayStringSchema("Application description."),
			"ownerTeam":           gatewayStringSchema("Owning team."),
			"repositoryIds":       gatewayStringArraySchema("Repository ids linked to the application."),
			"repositoryProvider":  gatewayStringSchema("Repository provider key."),
			"repositoryProjectId": gatewayStringSchema("Repository project id."),
			"repositoryPath":      gatewayStringSchema("Repository path."),
			"defaultBranch":       gatewayStringSchema("Default source branch."),
			"defaultTag":          gatewayStringSchema("Default image or release tag."),
			"buildImage":          gatewayStringSchema("Default build image."),
			"buildContextDir":     gatewayStringSchema("Build context directory."),
			"dockerfilePath":      gatewayStringSchema("Dockerfile path."),
			"enabled":             gatewayBooleanSchema("Whether the application is enabled."),
			"metadata":            gatewayFreeformObjectSchema("Application metadata."),
			"buildSources":        gatewayArraySchema("Optional build source definitions."),
		}),
	},
	{
		Name:           "delivery.application_environments.list",
		Title:          "List Application Environment Bindings",
		Description:    "List delivery environment bindings and release targets for an application.",
		Domain:         "delivery",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationEnvView},
		RequiredScopes: []string{"application", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.application_environments.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayApplicationBindingProperties()),
	},
	{
		Name:           "delivery.application_services.list",
		Title:          "List Application Services",
		Description:    "List service components and container configuration summaries for an application.",
		Domain:         "delivery",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationServicesView},
		RequiredScopes: []string{"application"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.application_services.list",
		InputSchema:    gatewayObjectSchema([]string{"applicationId"}, gatewayApplicationIDProperties()),
	},
	{
		Name:           "delivery.build_sources.list",
		Title:          "List Build Sources",
		Description:    "List build sources for a delivery application and optionally show binding usage.",
		Domain:         "delivery",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"application"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.build_sources.list",
		InputSchema: gatewayObjectSchema([]string{"applicationId"}, map[string]any{
			"applicationId": gatewayStringSchema("Delivery application id."),
			"withBindings":  gatewayBooleanSchema("Include application environment binding usage for each build source."),
		}),
	},
	{
		Name:           "delivery.release_targets.list",
		Title:          "List Release Targets",
		Description:    "List release targets from application environment bindings.",
		Domain:         "delivery",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationEnvView},
		RequiredScopes: []string{"application", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.release_targets.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayApplicationBindingProperties()),
	},
	{
		Name:             "delivery.actions.trigger",
		Title:            "Trigger Delivery Action",
		Description:      "Trigger build, deploy, build_deploy, workflow, verify, or rollback actions through the delivery service.",
		Domain:           "delivery",
		Action:           "execute",
		RiskLevel:        domainaigateway.RiskLevelExecute,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryBuildsTrigger, appaccess.PermDeliveryReleasesTrigger},
		RequiredScopes:   []string{"application", "environment"},
		MCPAdapterID:     "delivery.v1",
		MCPToolName:      "delivery.actions.trigger",
		RequiresApproval: true,
		InputSchema: gatewayObjectSchema([]string{"applicationId", "applicationEnvironmentId", "action"}, map[string]any{
			"applicationId":            gatewayStringSchema("Delivery application id."),
			"applicationEnvironmentId": gatewayStringSchema("Target application environment binding id."),
			"action": map[string]any{
				"type":        "string",
				"description": "Delivery action to trigger.",
				"enum":        []any{"build", "deploy", "build_deploy", "workflow", "verify", "rollback"},
			},
			"targetId":        gatewayStringSchema("Optional release target id."),
			"targetIds":       gatewayStringArraySchema("Optional release target ids."),
			"buildSourceId":   gatewayStringSchema("Optional build source id for build-oriented actions."),
			"releaseBundleId": gatewayStringSchema("Release bundle id, required for rollback and often used for deploy."),
			"refType":         gatewayStringSchema("Source ref type, such as branch, tag, or commit."),
			"refName":         gatewayStringSchema("Source branch, tag, or commit."),
			"imageTag":        gatewayStringSchema("Optional image tag."),
			"releaseName":     gatewayStringSchema("Optional release name."),
			"containerName":   gatewayStringSchema("Optional target container."),
			"variables":       gatewayFreeformObjectSchema("Workflow or action variables."),
			"buildArgs":       gatewayFreeformObjectSchema("Credential-free build arguments."),
		}),
	},
	{
		Name:           "delivery.release_bundles.list",
		Title:          "List Release Bundles",
		Description:    "List immutable release bundles and artifacts for delivery analysis.",
		Domain:         "delivery",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryReleaseBundlesView},
		RequiredScopes: []string{"application", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.release_bundles.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayReleaseBundleListProperties()),
	},
	{
		Name:           "delivery.execution_tasks.list",
		Title:          "List Execution Tasks",
		Description:    "List durable execution tasks, status, callbacks, and artifacts.",
		Domain:         "delivery",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryExecutionTasksView},
		RequiredScopes: []string{"application", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.execution_tasks.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayExecutionTaskListProperties()),
	},
	{
		Name:           "delivery.execution_logs.list",
		Title:          "List Execution Logs",
		Description:    "Read redacted logs for a durable execution task.",
		Domain:         "delivery",
		Action:         "logs",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryExecutionTasksView},
		RequiredScopes: []string{"application", "environment", "executionTask"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.execution_logs.list",
		InputSchema: gatewayObjectSchema([]string{"taskId"}, map[string]any{
			"taskId": gatewayStringSchema("Execution task id."),
			"limit":  gatewayIntegerSchema("Maximum log records to return."),
		}),
	},
	{
		Name:           "delivery.workflow_templates.list",
		Title:          "List Workflow Templates",
		Description:    "List delivery workflow templates for build, release, verification, and approval planning.",
		Domain:         "delivery",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryWorkflowTemplatesView},
		RequiredScopes: []string{"application", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.workflow_templates.list",
		InputSchema:    gatewayObjectSchema(nil, map[string]any{}),
	},
	{
		Name:           "delivery.onboarding.analyze_repo",
		Title:          "Analyze Repository For Onboarding",
		Description:    "Analyze credential-free repository metadata and return a DeliveryDraft-shaped onboarding suggestion without creating platform objects.",
		Domain:         "delivery",
		Action:         "analyze",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"businessLine", "repository"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.onboarding.analyze_repo",
		InputSchema:    gatewayObjectSchema([]string{"repositoryPath"}, gatewayOnboardingAnalyzeRepoProperties()),
	},
	{
		Name:           "delivery.standards.dockerfile.generate",
		Title:          "Generate Dockerfile Draft",
		Description:    "Generate a platform-standard Dockerfile draft from credential-free runtime and build metadata.",
		Domain:         "delivery",
		Action:         "generate",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"businessLine", "repository"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.standards.dockerfile.generate",
		InputSchema:    gatewayObjectSchema([]string{"language"}, gatewayDockerfileGenerateProperties()),
	},
	{
		Name:           "delivery.standards.dockerfile.validate",
		Title:          "Validate Dockerfile Draft",
		Description:    "Validate Dockerfile content against platform baseline checks and return findings only.",
		Domain:         "delivery",
		Action:         "validate",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"businessLine", "repository"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.standards.dockerfile.validate",
		InputSchema:    gatewayObjectSchema([]string{"content"}, gatewayDockerfileValidateProperties()),
	},
	{
		Name:           "delivery.standards.helm.generate",
		Title:          "Generate Helm Draft",
		Description:    "Generate Helm chart and values drafts for preview, without writing repository files.",
		Domain:         "delivery",
		Action:         "generate",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"businessLine", "repository", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.standards.helm.generate",
		InputSchema:    gatewayObjectSchema([]string{"serviceName", "imageRepository"}, gatewayHelmGenerateProperties()),
	},
	{
		Name:           "delivery.standards.k8s.validate",
		Title:          "Validate Kubernetes Manifests",
		Description:    "Validate Kubernetes manifest drafts for probes, resource limits, selectors, and security context.",
		Domain:         "delivery",
		Action:         "validate",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"application", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.standards.k8s.validate",
		InputSchema:    gatewayObjectSchema([]string{"manifests"}, gatewayKubernetesValidateProperties()),
	},
	{
		Name:           "delivery.spec.render",
		Title:          "Render Delivery Spec",
		Description:    "Render user input and AI suggestions into a DeliveryDraft-compatible delivery spec for preview.",
		Domain:         "delivery",
		Action:         "render",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"businessLine", "application", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.spec.render",
		InputSchema:    gatewayObjectSchema([]string{"applicationDraft"}, gatewayDeliverySpecRenderProperties()),
	},
	{
		Name:           "delivery.application.bootstrap",
		Title:          "Prepare Application Bootstrap",
		Description:    "Prepare a DeliveryDraft bootstrap payload and confirm API handoff; this tool never creates or updates platform objects directly.",
		Domain:         "delivery",
		Action:         "plan",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
		RequiredScopes: []string{"businessLine", "application", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.application.bootstrap",
		InputSchema:    gatewayObjectSchema(nil, gatewayDeliveryApplicationBootstrapProperties()),
	},
	{
		Name:           "delivery.release.plan",
		Title:          "Plan Delivery Release",
		Description:    "Build a DeliveryPlan-compatible release plan from user intent and delivery context without triggering execution.",
		Domain:         "delivery",
		Action:         "plan",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryApplicationEnvView},
		RequiredScopes: []string{"application", "environment"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.release.plan",
		InputSchema:    gatewayObjectSchema([]string{"applicationId", "applicationEnvironmentId", "action"}, gatewayDeliveryReleasePlanProperties()),
	},
	{
		Name:             "delivery.plans.create",
		Title:            "Create Delivery Plan",
		Description:      "Persist a validated DeliveryPlan for an application environment without triggering execution.",
		Domain:           "delivery",
		Action:           "create",
		RiskLevel:        domainaigateway.RiskLevelMutate,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryApplicationEnvView},
		RequiredScopes:   []string{"application", "environment"},
		MCPAdapterID:     "delivery.v1",
		MCPToolName:      "delivery.plans.create",
		RequiresApproval: false,
		InputSchema:      gatewayObjectSchema([]string{"applicationId", "applicationEnvironmentId", "action"}, gatewayDeliveryPlanCreateProperties()),
	},
	{
		Name:             "delivery.plans.confirm",
		Title:            "Confirm Delivery Plan",
		Description:      "Confirm a DeliveryPlan and enter the delivery service approval and execution state machine.",
		Domain:           "delivery",
		Action:           "execute",
		RiskLevel:        domainaigateway.RiskLevelExecute,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryBuildsTrigger, appaccess.PermDeliveryReleasesTrigger, appaccess.PermDeliveryWorkflowsTrigger},
		RequiredScopes:   []string{"application", "environment"},
		MCPAdapterID:     "delivery.v1",
		MCPToolName:      "delivery.plans.confirm",
		RequiresApproval: false,
		InputSchema: gatewayObjectSchema([]string{"planId"}, map[string]any{
			"planId": gatewayStringSchema("Delivery plan id to confirm."),
		}),
	},
	{
		Name:           "delivery.release_context.diff",
		Title:          "Build Release Diff Context",
		Description:    "Collect read-only candidate promotion context and compare release bundles, bindings, targets, and recent execution state.",
		Domain:         "delivery",
		Action:         "analyze",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryReleaseBundlesView, appaccess.PermDeliveryExecutionTasksView},
		RequiredScopes: []string{"application", "environment", "releaseBundle"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.release_context.diff",
		InputSchema: gatewayObjectSchema([]string{"applicationId"}, map[string]any{
			"applicationId":            gatewayStringSchema("Delivery application id."),
			"applicationEnvironmentId": gatewayStringSchema("Optional application environment binding id."),
			"sourceBundleId":           gatewayStringSchema("Optional source release bundle id."),
			"targetBundleId":           gatewayStringSchema("Optional target release bundle id."),
			"releaseBundleId":          gatewayStringSchema("Alias for targetBundleId."),
			"limit":                    gatewayIntegerSchema("Maximum release bundle and task records to inspect."),
		}),
	},
	{
		Name:           "delivery.rollback.context",
		Title:          "Build Rollback Context",
		Description:    "Collect read-only rollback suggestion context from release bundles, execution tasks, logs, and environment targets.",
		Domain:         "delivery",
		Action:         "analyze",
		RiskLevel:      domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryReleaseBundlesView, appaccess.PermDeliveryExecutionTasksView},
		RequiredScopes: []string{"application", "environment", "releaseBundle", "executionTask"},
		MCPAdapterID:   "delivery.v1",
		MCPToolName:    "delivery.rollback.context",
		InputSchema: gatewayObjectSchema([]string{"applicationId"}, map[string]any{
			"applicationId":            gatewayStringSchema("Delivery application id."),
			"applicationEnvironmentId": gatewayStringSchema("Optional application environment binding id."),
			"releaseBundleId":          gatewayStringSchema("Optional release bundle id to inspect."),
			"executionTaskId":          gatewayStringSchema("Optional execution task id to anchor rollback evidence."),
			"limit":                    gatewayIntegerSchema("Maximum release bundle and task records to inspect."),
			"logLimit":                 gatewayIntegerSchema("Maximum execution log records to include."),
		}),
	},
	{
		Name: "k8s.namespaces.list", Version: "1",
		Title:          "List Namespaces",
		Description:    "List namespace metadata from the scoped Kubernetes workbench API.",
		Domain:         "k8s",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformNamespacesView},
		RequiredScopes: []string{"cluster", "namespace"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.namespaces.list",
		InputSchema:    gatewayObjectSchema([]string{"clusterId"}, gatewayClusterNamespaceProperties("Optional namespace scope used by the gateway authorization policy.")),
	},
	{
		Name: "k8s.workloads.overview", Version: "1",
		Title:          "Read Workload Overview",
		Description:    "Read pod health totals, namespace breakdown, and bounded problematic pod summaries.",
		Domain:         "k8s",
		Action:         "read",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformWorkloadsOverviewView},
		RequiredScopes: []string{"cluster", "namespace"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.workloads.overview",
		InputSchema:    gatewayObjectSchema([]string{"clusterId"}, gatewayClusterNamespaceProperties("Workload namespace. Empty means all namespaces when allowed.")),
	},
	{
		Name: "k8s.configmaps.list", Version: "1",
		Title:          "List ConfigMaps",
		Description:    "List ConfigMap metadata and data entry counts without returning ConfigMap content.",
		Domain:         "k8s",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PlatformActionPermission("configuration", "ConfigMap", "view")},
		RequiredScopes: []string{"cluster", "namespace"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.configmaps.list",
		InputSchema:    gatewayObjectSchema([]string{"clusterId"}, gatewayClusterNamespaceProperties("ConfigMap namespace. Empty means all namespaces when allowed.")),
	},
	{
		Name: "k8s.secrets.metadata", Version: "1",
		Title:          "List Secret Metadata",
		Description:    "List Secret names, types, and data entry counts without returning Secret data.",
		Domain:         "k8s",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PlatformActionPermission("configuration", "Secret", "view")},
		RequiredScopes: []string{"cluster", "namespace"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.secrets.metadata",
		InputSchema:    gatewayObjectSchema([]string{"clusterId"}, gatewayClusterNamespaceProperties("Secret namespace. Empty means all namespaces when allowed.")),
	},
	{
		Name: "k8s.helm.releases.list", Version: "1",
		Title:          "List Helm Releases",
		Description:    "List Helm release metadata without returning release values or rendered manifests.",
		Domain:         "k8s",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformHelmView},
		RequiredScopes: []string{"cluster", "namespace"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.helm.releases.list",
		InputSchema:    gatewayObjectSchema([]string{"clusterId"}, gatewayClusterNamespaceProperties("Helm release namespace. Empty means all namespaces when allowed.")),
	},
	{
		Name: "k8s.crds.list", Version: "1", Title: "List Custom Resource Definitions", Description: "List CRD metadata without schemas or custom-resource content.", Domain: "k8s", Action: "read", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformExtensionsView},
		RequiredScopes: []string{"cluster"}, MCPAdapterID: "platform-native.v1", MCPToolName: "k8s.crds.list",
		InputSchema: gatewayObjectSchema([]string{"clusterId"}, map[string]any{
			"clusterId": gatewayStringSchema("Cluster id."),
		}),
	},
	{
		Name: "k8s.custom_resources.list", Version: "1", Title: "List Custom Resources", Description: "List custom-resource metadata using the existing scoped authorization and Agent CRD grants.", Domain: "k8s", Action: "read", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformExtensionsView},
		RequiredScopes: []string{"cluster", "namespace"}, MCPAdapterID: "platform-native.v1", MCPToolName: "k8s.custom_resources.list",
		InputSchema: gatewayObjectSchema([]string{"clusterId", "crdName"}, map[string]any{
			"clusterId": gatewayStringSchema("Cluster id."),
			"namespace": gatewayStringSchema("Namespace. Empty means all namespaces only when allowed."),
			"crdName":   gatewayStringSchema("CRD name."),
		}),
	},
	{
		Name: "k8s.pods.metrics", Version: "1", Title: "Read Pod Metrics", Description: "Read bounded Pod metric series through the configured direct or Agent Prometheus route.", Domain: "k8s", Action: "read", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformPodsView},
		RequiredScopes: []string{"cluster", "namespace", "pod", "timeRange"}, MCPAdapterID: "platform-native.v1", MCPToolName: "k8s.pods.metrics",
		InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "podName"}, map[string]any{
			"clusterId":    gatewayStringSchema("Cluster id."),
			"namespace":    gatewayStringSchema("Namespace. Empty means all namespaces only when allowed."),
			"podName":      gatewayStringSchema("Pod name."),
			"rangeMinutes": map[string]any{"type": "integer", "minimum": 1, "maximum": 1440, "description": "Range in minutes, defaults to 15."},
			"stepSeconds":  map[string]any{"type": "integer", "minimum": 1, "maximum": 3600, "description": "Sample step in seconds, defaults to 60."},
		}),
	},
	{
		Name: "k8s.deployments.metrics", Version: "1", Title: "Read Deployment Metrics", Description: "Read bounded Deployment metric series through the configured direct or Agent Prometheus route.", Domain: "k8s", Action: "read", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformDeploymentView},
		RequiredScopes: []string{"cluster", "namespace", "deployment", "timeRange"}, MCPAdapterID: "platform-native.v1", MCPToolName: "k8s.deployments.metrics",
		InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "deploymentName"}, map[string]any{
			"clusterId":      gatewayStringSchema("Cluster id."),
			"namespace":      gatewayStringSchema("Namespace. Empty means all namespaces only when allowed."),
			"deploymentName": gatewayStringSchema("Deployment name."),
			"rangeMinutes":   map[string]any{"type": "integer", "minimum": 1, "maximum": 1440, "description": "Range in minutes, defaults to 15."},
			"stepSeconds":    map[string]any{"type": "integer", "minimum": 1, "maximum": 3600, "description": "Sample step in seconds, defaults to 60."},
		}),
	},
	{
		Name: "k8s.pods.list", Version: "1",
		Title:          "List Pods",
		Description:    "List pods from the scoped Kubernetes workbench API.",
		Domain:         "k8s",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformPodsView},
		RequiredScopes: []string{"cluster", "namespace"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.pods.list",
		InputSchema:    gatewayObjectSchema([]string{"clusterId"}, gatewayClusterNamespaceProperties("Pod namespace. Empty means all namespaces when allowed.")),
	},
	{
		Name: "k8s.pods.logs", Version: "1",
		Title:          "Read Pod Logs",
		Description:    "Read recent pod logs through the platform resource service with audit boundaries.",
		Domain:         "k8s",
		Action:         "logs",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformPodsLogs},
		RequiredScopes: []string{"cluster", "namespace", "pod"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.pods.logs",
		InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "podName"}, map[string]any{
			"clusterId":    gatewayStringSchema("Cluster id."),
			"namespace":    gatewayStringSchema("Pod namespace."),
			"podName":      gatewayStringSchema("Pod name."),
			"container":    gatewayStringSchema("Optional container name."),
			"tailLines":    gatewayIntegerSchema("Number of recent log lines to read."),
			"sinceSeconds": gatewayIntegerSchema("Only return logs newer than this many seconds."),
			"previous":     gatewayBooleanSchema("Read previous terminated container logs."),
		}),
	},
	{
		Name: "k8s.pods.describe", Version: "1",
		Title:          "Describe Pod",
		Description:    "Read a describe-style pod summary with containers, conditions, volumes, and related resources.",
		Domain:         "k8s",
		Action:         "read",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformPodsView},
		RequiredScopes: []string{"cluster", "namespace", "pod"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.pods.describe",
		InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "podName"}, map[string]any{
			"clusterId": gatewayStringSchema("Cluster id."),
			"namespace": gatewayStringSchema("Pod namespace."),
			"podName":   gatewayStringSchema("Pod name."),
		}),
	},
	{
		Name: "k8s.deployments.list", Version: "1",
		Title:          "List Deployments",
		Description:    "List deployments from the scoped Kubernetes workbench API.",
		Domain:         "k8s",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformDeploymentView},
		RequiredScopes: []string{"cluster", "namespace"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.deployments.list",
		InputSchema:    gatewayObjectSchema([]string{"clusterId"}, gatewayClusterNamespaceProperties("Deployment namespace. Empty means all namespaces when allowed.")),
	},
	{
		Name: "k8s.deployments.rollout_status", Version: "1",
		Title:          "Read Deployment Rollout Status",
		Description:    "Read rollout status, replica progress, revision, and conditions for one deployment.",
		Domain:         "k8s",
		Action:         "read",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformDeploymentView},
		RequiredScopes: []string{"cluster", "namespace", "deployment"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.deployments.rollout_status",
		InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "deploymentName"}, map[string]any{
			"clusterId":      gatewayStringSchema("Cluster id."),
			"namespace":      gatewayStringSchema("Deployment namespace."),
			"deploymentName": gatewayStringSchema("Deployment name."),
		}),
	},
	{
		Name: "k8s.deployments.events", Version: "1",
		Title:          "List Deployment Events",
		Description:    "List cluster events related to one deployment in the selected namespace.",
		Domain:         "k8s",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermObserveEventsView, appaccess.PermPlatformWorkloadsOverviewView},
		RequiredScopes: []string{"cluster", "namespace", "deployment", "timeRange"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.deployments.events",
		InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "deploymentName"}, map[string]any{
			"clusterId":      gatewayStringSchema("Cluster id."),
			"namespace":      gatewayStringSchema("Deployment namespace."),
			"deploymentName": gatewayStringSchema("Deployment name."),
			"limit":          gatewayIntegerSchema("Maximum events to inspect."),
		}),
	},
	{
		Name: "k8s.services.list", Version: "1",
		Title:          "List Services",
		Description:    "List services and backend linkage from the network workbench API.",
		Domain:         "k8s",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PlatformActionPermission("network", "Service", "view")},
		RequiredScopes: []string{"cluster", "namespace"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.services.list",
		InputSchema:    gatewayObjectSchema([]string{"clusterId"}, gatewayClusterNamespaceProperties("Service namespace. Empty means all namespaces when allowed.")),
	},
	{
		Name: "k8s.services.backends", Version: "1",
		Title:          "Read Service Backends",
		Description:    "Read service selector, matching pods, and related ingress route hints for one service.",
		Domain:         "k8s",
		Action:         "read",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PlatformActionPermission("network", "Service", "view"), appaccess.PermPlatformPodsView, appaccess.PlatformActionPermission("network", "Ingress", "view")},
		RequiredScopes: []string{"cluster", "namespace", "service"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.services.backends",
		InputSchema: gatewayObjectSchema([]string{"clusterId", "namespace", "serviceName"}, map[string]any{
			"clusterId":   gatewayStringSchema("Cluster id."),
			"namespace":   gatewayStringSchema("Service namespace."),
			"serviceName": gatewayStringSchema("Service name."),
		}),
	},
	{
		Name: "k8s.routes.context", Version: "1",
		Title:       "Read Route Context",
		Description: "Read ingress and Gateway API route context for a namespace or service without returning raw Kubernetes objects.",
		Domain:      "k8s",
		Action:      "read",
		RiskLevel:   domainaigateway.RiskLevelRead,
		PermissionKeys: []string{
			appaccess.PermAIGatewayInvoke,
			appaccess.PermWorkspaceResourceView,
			appaccess.PlatformActionPermission("network", "Ingress", "view"),
			appaccess.PlatformActionPermission("network", "GatewayClass", "view"),
			appaccess.PlatformActionPermission("network", "Gateway", "view"),
			appaccess.PlatformActionPermission("network", "HTTPRoute", "view"),
			appaccess.PlatformActionPermission("network", "BackendTLSPolicy", "view"),
			appaccess.PlatformActionPermission("network", "GRPCRoute", "view"),
			appaccess.PlatformActionPermission("network", "ReferenceGrant", "view"),
		},
		RequiredScopes: []string{"cluster", "namespace", "service"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.routes.context",
		InputSchema: gatewayObjectSchema([]string{"clusterId"}, map[string]any{
			"clusterId":   gatewayStringSchema("Cluster id."),
			"namespace":   gatewayStringSchema("Namespace for route context. Empty means all namespaces when allowed."),
			"serviceName": gatewayStringSchema("Optional service name to focus route context."),
		}),
	},
	{
		Name: "k8s.storage.context", Version: "1",
		Title:       "Read Storage Context",
		Description: "Read PVC, PV, and storage class summaries for storage diagnosis.",
		Domain:      "k8s",
		Action:      "read",
		RiskLevel:   domainaigateway.RiskLevelRead,
		PermissionKeys: []string{
			appaccess.PermAIGatewayInvoke,
			appaccess.PermWorkspaceResourceView,
			appaccess.PlatformActionPermission("storage", "PersistentVolumeClaim", "view"),
			appaccess.PlatformActionPermission("storage", "PersistentVolume", "view"),
			appaccess.PlatformActionPermission("storage", "StorageClass", "view"),
		},
		RequiredScopes: []string{"cluster", "namespace", "storage"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.storage.context",
		InputSchema:    gatewayObjectSchema([]string{"clusterId"}, gatewayClusterNamespaceProperties("Namespace for PVC context. Empty includes cluster storage summary when allowed.")),
	},
	{
		Name: "k8s.nodes.detail", Version: "1",
		Title:          "Read Node Detail",
		Description:    "Read node conditions, resource summary, taints, and scheduled pod context.",
		Domain:         "k8s",
		Action:         "read",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermPlatformNodesView},
		RequiredScopes: []string{"cluster", "node"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.nodes.detail",
		InputSchema: gatewayObjectSchema([]string{"clusterId", "nodeName"}, map[string]any{
			"clusterId": gatewayStringSchema("Cluster id."),
			"nodeName":  gatewayStringSchema("Node name."),
		}),
	},
	{
		Name: "k8s.events.list", Version: "1",
		Title:          "List Events",
		Description:    "List Kubernetes and platform events for scoped diagnosis.",
		Domain:         "k8s",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView, appaccess.PermObserveEventsView, appaccess.PermPlatformWorkloadsOverviewView},
		RequiredScopes: []string{"cluster", "namespace", "timeRange"},
		MCPAdapterID:   "platform-native.v1",
		MCPToolName:    "k8s.events.list",
		InputSchema: gatewayObjectSchema([]string{"clusterId"}, map[string]any{
			"clusterId": gatewayStringSchema("Cluster id."),
			"namespace": gatewayStringSchema("Event namespace. Empty means all namespaces when allowed."),
			"limit":     gatewayIntegerSchema("Maximum events to return."),
		}),
	},
	{
		Name:             "diagnosis.release_failure.analyze",
		Title:            "Analyze Release Failure",
		Description:      "Create a soha-owned delivery failure diagnosis using release, task, log, event, and runtime context.",
		Domain:           "ai",
		Action:           "analyze",
		RiskLevel:        domainaigateway.RiskLevelAnalyze,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.PermObserveAIChatUse, appaccess.PermDeliveryExecutionTasksView},
		RequiredScopes:   []string{"application", "environment", "executionTask"},
		MCPAdapterID:     "platform-native.v1",
		MCPToolName:      "diagnosis.release_failure.analyze",
		RequiresApproval: false,
		InputSchema: gatewayObjectSchema([]string{"applicationId"}, map[string]any{
			"applicationId":            gatewayStringSchema("Delivery application id."),
			"applicationEnvironmentId": gatewayStringSchema("Optional application environment binding id."),
			"releaseBundleId":          gatewayStringSchema("Optional release bundle id."),
			"executionTaskId":          gatewayStringSchema("Optional execution task id."),
			"clusterId":                gatewayStringSchema("Optional cluster id for runtime context."),
			"namespace":                gatewayStringSchema("Optional namespace for runtime context."),
			"workloadKind":             gatewayStringSchema("Optional workload kind, such as Deployment or Pod."),
			"workloadName":             gatewayStringSchema("Optional workload name."),
			"podName":                  gatewayStringSchema("Optional pod name for log evidence."),
			"container":                gatewayStringSchema("Optional container name."),
			"logLimit":                 gatewayIntegerSchema("Maximum log records to include."),
			"eventLimit":               gatewayIntegerSchema("Maximum event records to include."),
			"agentProviderId":          gatewayStringSchema("Optional external Agent Runtime provider id for deep analysis, such as hermes."),
			"providerId":               gatewayStringSchema("Alias for agentProviderId."),
			"deepAnalysis":             gatewayBooleanSchema("Queue external Agent Runtime deep analysis instead of only recording an internal artifact."),
			"externalAnalysis":         gatewayBooleanSchema("Alias for deepAnalysis."),
			"timeoutSeconds":           gatewayIntegerSchema("Agent Runtime timeout for external deep analysis."),
		}),
	},
	{
		Name:           "gateway.manifest.read",
		Title:          "Read Gateway Manifest",
		Description:    "Read the caller-filtered AI Gateway manifest for governance and client compatibility review.",
		Domain:         "gateway",
		Action:         "read",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIGatewayView},
		RequiredScopes: []string{"aiClient", "skill"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.manifest.read",
		InputSchema:    gatewayObjectSchema(nil, gatewayManifestReadProperties()),
	},
	{
		Name:           "gateway.clients.list",
		Title:          "List AI Gateway Clients",
		Description:    "List AI Gateway clients and registration posture for governance review.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermAIGatewayClientsManage, "view")},
		RequiredScopes: []string{"aiClient"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.clients.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayAIClientListProperties()),
	},
	{
		Name:           "gateway.tokens.list",
		Title:          "List AI Gateway Tokens",
		Description:    "List redacted personal and service account token metadata for Gateway governance review.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermAIGatewayTokensManage, "view")},
		RequiredScopes: []string{"token"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.tokens.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayTokenListProperties()),
	},
	{
		Name:           "gateway.service_accounts.list",
		Title:          "List AI Gateway Service Accounts",
		Description:    "List AI Gateway service accounts without token values for governance review.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermAIGatewayTokensManage, "view")},
		RequiredScopes: []string{"serviceAccount"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.service_accounts.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayServiceAccountListProperties()),
	},
	{
		Name:           "gateway.tool_grants.list",
		Title:          "List Tool Grants",
		Description:    "List AI Gateway tool grants by subject, client, and tool.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermAIGatewayGrantsManage, "view")},
		RequiredScopes: []string{"subject", "aiClient", "tool"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.tool_grants.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayToolGrantListProperties()),
	},
	{
		Name:           "gateway.access_policies.list",
		Title:          "List Gateway Access Policies",
		Description:    "List AI Gateway access policies by subject, client, and effect.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "view")},
		RequiredScopes: []string{"subject", "aiClient", "policy"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.access_policies.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayAccessPolicyListProperties()),
	},
	{
		Name:           "gateway.skill_bindings.list",
		Title:          "List Skill Bindings",
		Description:    "List AI Gateway skill bindings by subject, client, and skill.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "view")},
		RequiredScopes: []string{"aiClient", "skill"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.skill_bindings.list",
		InputSchema:    gatewayObjectSchema(nil, gatewaySkillBindingListProperties()),
	},
	{
		Name:           "gateway.approvals.list",
		Title:          "List Gateway Approvals",
		Description:    "List redacted AI Gateway approval requests and decision metadata.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermAIGatewayApprovalsManage, "view")},
		RequiredScopes: []string{"approval"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.approvals.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayApprovalListProperties()),
	},
	{
		Name:           "gateway.approvals.decide",
		Title:          "Decide Gateway Approval",
		Description:    "Approve, reject, or cancel a pending AI Gateway approval request.",
		Domain:         "gateway",
		Action:         "execute",
		RiskLevel:      domainaigateway.RiskLevelExecute,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
		RequiredScopes: []string{"approval"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.approvals.decide",
		InputSchema:    gatewayObjectSchema([]string{"approvalRequestId", "decision"}, gatewayApprovalDecideProperties()),
	},
	{
		Name:           "gateway.audit_logs.list",
		Title:          "List Gateway Audit Logs",
		Description:    "List redacted AI Gateway audit logs by actor, client, skill, tool, approval, and result.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIGatewayView},
		RequiredScopes: []string{"audit"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.audit_logs.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayAuditLogListProperties()),
	},
	{
		Name:           "gateway.governance.status",
		Title:          "Read Gateway Governance Status",
		Description:    "Read redacted AI Gateway governance health, policy coverage, approval, audit, token, client, and relay summaries.",
		Domain:         "gateway",
		Action:         "read",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIGatewayView},
		RequiredScopes: []string{"aiClient", "policy", "tool"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.governance.status",
		InputSchema: gatewayObjectSchema(nil, map[string]any{
			"windowHours": gatewayIntegerSchema("Governance lookback window in hours. Defaults to 24 and is capped at 168."),
		}),
	},
	{
		Name:           "gateway.relay.upstreams.list",
		Title:          "List Relay Upstreams",
		Description:    "List redacted AI Gateway relay upstream metadata for routing and health governance.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIGatewayRelayView},
		RequiredScopes: []string{"relayUpstream"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.relay.upstreams.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayRelayUpstreamListProperties()),
	},
	{
		Name:           "gateway.relay.model_routes.list",
		Title:          "List Relay Model Routes",
		Description:    "List AI Gateway relay model routes by public model, provider, upstream, and route group.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIGatewayRelayView},
		RequiredScopes: []string{"relayRoute"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.relay.model_routes.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayRelayModelRouteListProperties()),
	},
	{
		Name:           "gateway.relay.model_calls.list",
		Title:          "List Relay Model Calls",
		Description:    "List redacted AI Gateway relay model call logs by actor, client, model, upstream, status, cache status, and time window.",
		Domain:         "gateway",
		Action:         "list",
		RiskLevel:      domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIGatewayRelayView},
		RequiredScopes: []string{"relayCall"},
		MCPAdapterID:   "gateway-governance.v1",
		MCPToolName:    "gateway.relay.model_calls.list",
		InputSchema:    gatewayObjectSchema(nil, gatewayRelayModelCallListProperties()),
	},
	{
		Name:             "gateway.relay.cache.purge",
		Title:            "Purge Relay Cache",
		Description:      "Purge or dry-run purge AI Gateway relay response cache entries by model, upstream, route group, and age.",
		Domain:           "gateway",
		Action:           "execute",
		RiskLevel:        domainaigateway.RiskLevelExecute,
		PermissionKeys:   []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermAIGatewayRelayManage, "delete")},
		RequiredScopes:   []string{"relayCache"},
		RequiresApproval: true,
		MCPAdapterID:     "gateway-governance.v1",
		MCPToolName:      "gateway.relay.cache.purge",
		InputSchema:      gatewayObjectSchema(nil, gatewayRelayCachePurgeProperties()),
	},
}

var operationsToolCatalog = []domainaigateway.ToolCapability{
	{
		Name: "compute.overview.read", Title: "Read Compute Overview", Description: "Read the permission-filtered virtualization, runtime, task, and provider health overview.",
		Domain: "compute", Action: "read", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke}, RequiredScopes: []string{"computeDomain"}, MCPAdapterID: "compute.v1", MCPToolName: "compute.overview.read",
		InputSchema: gatewayObjectSchema(nil, map[string]any{}),
	},
	{
		Name: "compute.resources.read", Title: "Read Compute Resource", Description: "Read one normalized compute resource through the unified provider surface.",
		Domain: "compute", Action: "read", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke}, RequiredScopes: []string{"computeDomain", "computeResource"}, MCPAdapterID: "compute.v1", MCPToolName: "compute.resources.read",
		InputSchema: gatewayObjectSchema([]string{"domain", "kind", "id"}, map[string]any{
			"domain": gatewayStringSchema("Compute domain: virtualization, container_runtime, or agent."),
			"kind":   gatewayStringSchema("Normalized compute resource kind."), "id": gatewayStringSchema("Resource id."),
		}),
	},
	{
		Name: "compute.resource_relations.list", Title: "List Compute Resource Relations", Description: "List normalized relationships around one compute resource.",
		Domain: "compute", Action: "list", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke}, RequiredScopes: []string{"computeDomain", "computeResource"}, MCPAdapterID: "compute.v1", MCPToolName: "compute.resource_relations.list",
		InputSchema: gatewayObjectSchema([]string{"domain", "kind", "id"}, map[string]any{
			"domain": gatewayStringSchema("Compute domain."), "kind": gatewayStringSchema("Normalized compute resource kind."),
			"id": gatewayStringSchema("Resource id."), "cursor": gatewayStringSchema("Optional relation cursor."), "limit": gatewayIntegerSchema("Maximum relations to return."),
		}),
	},
	{
		Name: "compute.tasks.list", Title: "List Compute Tasks", Description: "List permission-filtered virtualization and container runtime tasks.",
		Domain: "compute", Action: "list", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke}, RequiredScopes: []string{"computeDomain", "computeTask"}, MCPAdapterID: "compute.v1", MCPToolName: "compute.tasks.list",
		InputSchema: gatewayObjectSchema(nil, map[string]any{
			"domain": gatewayStringSchema("Optional task domain."), "providerKey": gatewayStringSchema("Optional provider key."),
			"status": gatewayStringSchema("Optional normalized task status."), "category": gatewayStringSchema("Optional task category."),
			"resourceKind": gatewayStringSchema("Optional exact resource kind."), "resourceId": gatewayStringSchema("Optional exact resource id."),
			"sortBy": gatewayStringSchema("Optional sort field."), "sortOrder": gatewayStringSchema("Optional asc or desc order."),
			"cursor": gatewayStringSchema("Optional task cursor."), "limit": gatewayIntegerSchema("Maximum tasks to return."),
		}),
	},
	{
		Name: "compute.tasks.get", Title: "Read Compute Task", Description: "Read one normalized compute task and its verification state.",
		Domain: "compute", Action: "read", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke}, RequiredScopes: []string{"computeDomain", "computeTask"}, MCPAdapterID: "compute.v1", MCPToolName: "compute.tasks.get",
		InputSchema: gatewayObjectSchema([]string{"domain", "taskId"}, map[string]any{
			"domain": gatewayStringSchema("Task domain."), "taskId": gatewayStringSchema("Task id."),
		}),
	},
	{
		Name: "compute.task_logs.list", Title: "List Compute Task Logs", Description: "Read redacted logs for one compute task.",
		Domain: "compute", Action: "logs", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke}, RequiredScopes: []string{"computeDomain", "computeTask"}, MCPAdapterID: "compute.v1", MCPToolName: "compute.task_logs.list",
		InputSchema: gatewayObjectSchema([]string{"domain", "taskId"}, map[string]any{
			"domain": gatewayStringSchema("Task domain."), "taskId": gatewayStringSchema("Task id."),
		}),
	},
	{
		Name: "k8s.workloads.snapshot.generate", Title: "Generate Kubernetes Workload Snapshot", Description: "Generate a Job, CronJob, or image-following WorkloadCronJob manifest from a scoped workload pod template without creating resources.",
		Domain: "k8s", Action: "generate", RiskLevel: domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke}, RequiredScopes: []string{"cluster", "namespace"},
		MCPAdapterID: "k8s.v1", MCPToolName: "k8s.workloads.snapshot.generate", InputSchema: gatewayObjectSchema(
			[]string{"clusterId", "namespace", "sourceKind", "sourceName", "targetKind", "targetName", "restartPolicy"}, gatewayKubernetesWorkloadSnapshotProperties(),
		),
	},
	{
		Name: "virtualization.vms.action.trigger", Title: "Trigger Virtual Machine Action", Description: "Run a typed action on a virtual machine through the durable task queue.",
		Domain: "virtualization", Action: "execute", RiskLevel: domainaigateway.RiskLevelExecute, RequiresApproval: true,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke}, RequiredScopes: []string{"virtualizationConnection", "vm"},
		MCPAdapterID: "virtualization.v1", MCPToolName: "virtualization.vms.action.trigger",
		InputSchema: gatewayObjectSchema([]string{"vmId", "action", "idempotencyKey"}, map[string]any{
			"vmId": gatewayStringSchema("Virtual machine id."), "action": gatewayStringSchema("Typed virtual machine action."), "idempotencyKey": gatewayStringSchema("Stable caller request key."),
			"cpu": gatewayIntegerSchema("Optional resize CPU count."), "memoryMiB": gatewayIntegerSchema("Optional resize memory in MiB."), "diskGiB": gatewayIntegerSchema("Optional resize disk size in GiB."),
		}),
	},
	{
		Name: "docker.hosts.quick_create.plan", Title: "Plan Docker Host Quick Create", Description: "Validate and summarize Docker host provisioning without side effects.",
		Version: "1", Execution: &domainaigateway.ToolExecutionContract{Mode: "sync", Idempotent: true},
		Domain: "docker", Action: "plan", RiskLevel: domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDockerHostsView, appaccess.PermVirtualizationVMsView}, RequiredScopes: []string{"virtualizationConnection", "dockerHost"},
		MCPAdapterID: "docker.v1", MCPToolName: "docker.hosts.quick_create.plan", InputSchema: gatewayObjectSchema([]string{"name"}, gatewayDockerQuickCreateProperties()),
	},
	{
		Name: "docker.hosts.quick_create.trigger", Title: "Trigger Docker Host Quick Create", Description: "Provision a Docker host through the durable Docker operation queue.",
		Version: "1", Execution: &domainaigateway.ToolExecutionContract{Mode: "async", Idempotent: true, IdempotencyKeyField: "idempotencyKey", TaskKind: "docker.operation", StatusTool: "docker.operations.get", CancelTool: "docker.operations.cancel", RecoveryMode: "original_call", Checks: []domainaigateway.CapabilityCheckReference{{Purpose: "precondition", ToolName: "docker.hosts.quick_create.plan", CapabilityVersion: "1"}, {Purpose: "availability", ToolName: "virtualization.capacity.check", CapabilityVersion: "1"}}},
		Domain: "docker", Action: "execute", RiskLevel: domainaigateway.RiskLevelExecute, RequiresApproval: true,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "create"), appaccess.PermVirtualizationVMsCreate}, RequiredScopes: []string{"virtualizationConnection", "dockerHost"},
		MCPAdapterID: "docker.v1", MCPToolName: "docker.hosts.quick_create.trigger", InputSchema: gatewayObjectSchema([]string{"name", "idempotencyKey"}, gatewayDockerQuickCreateProperties()),
	},
	{
		Name: "docker.projects.deploy.plan", Title: "Plan Docker Project Deploy", Description: "Validate and summarize a Docker Compose project action without side effects.",
		Version: "1", Execution: &domainaigateway.ToolExecutionContract{Mode: "sync", Idempotent: true},
		Domain: "docker", Action: "plan", RiskLevel: domainaigateway.RiskLevelAnalyze,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDockerProjectsView, appaccess.PermDockerTemplatesView}, RequiredScopes: []string{"dockerHost", "dockerProject"},
		MCPAdapterID: "docker.v1", MCPToolName: "docker.projects.deploy.plan", InputSchema: gatewayObjectSchema([]string{"projectId"}, gatewayDockerProjectDeployProperties()),
		InputSemantics: []domainaigateway.CapabilityValueSemantic{{Path: "/projectId", Kind: "docker.project"}},
	},
	{
		Name: "docker.projects.deploy.trigger", Title: "Trigger Docker Project Deploy", Description: "Run a Docker Compose project action through the durable operation queue.",
		Version: "1", Execution: &domainaigateway.ToolExecutionContract{Mode: "async", Idempotent: true, IdempotencyKeyField: "idempotencyKey", TaskKind: "docker.operation", StatusTool: "docker.operations.get", CancelTool: "docker.operations.cancel", RecoveryMode: "original_call", Checks: []domainaigateway.CapabilityCheckReference{{Purpose: "precondition", ToolName: "docker.projects.deploy.plan", CapabilityVersion: "1"}, {Purpose: "verification", ToolName: "docker.projects.runtime.assess", CapabilityVersion: "1"}}},
		Domain: "docker", Action: "execute", RiskLevel: domainaigateway.RiskLevelExecute, RequiresApproval: true,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDockerProjectsDeploy}, RequiredScopes: []string{"dockerHost", "dockerProject"},
		MCPAdapterID: "docker.v1", MCPToolName: "docker.projects.deploy.trigger", InputSchema: gatewayObjectSchema([]string{"projectId", "idempotencyKey"}, gatewayDockerProjectDeployProperties()),
		InputSemantics: []domainaigateway.CapabilityValueSemantic{{Path: "/projectId", Kind: "docker.project"}},
	},
	{
		Name: "docker.services.action.trigger", Title: "Trigger Docker Service Action", Description: "Run a typed Docker service action through the durable operation queue.",
		Version: "1", Execution: &domainaigateway.ToolExecutionContract{Mode: "async", Idempotent: true, IdempotencyKeyField: "idempotencyKey", TaskKind: "docker.operation", StatusTool: "docker.operations.get", CancelTool: "docker.operations.cancel", RecoveryMode: "original_call"},
		Domain: "docker", Action: "execute", RiskLevel: domainaigateway.RiskLevelExecute, RequiresApproval: true,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke}, RequiredScopes: []string{"dockerHost", "dockerService"},
		MCPAdapterID: "docker.v1", MCPToolName: "docker.services.action.trigger", InputSchema: gatewayObjectSchema([]string{"serviceId", "action", "idempotencyKey"}, map[string]any{
			"serviceId": gatewayStringSchema("Docker service id."), "action": gatewayStringSchema("Typed Docker service action."), "idempotencyKey": gatewayStringSchema("Stable caller request key."),
		}),
		InputSemantics: []domainaigateway.CapabilityValueSemantic{{Path: "/serviceId", Kind: "docker.service"}},
	},
	{
		Name: "docker.operations.get", Title: "Get Docker Operation", Description: "Read a durable Docker operation after submission or reconnect. Completion describes the operation, not application reachability.",
		Version: "1", Execution: &domainaigateway.ToolExecutionContract{Mode: "sync", Idempotent: true, TaskKind: "docker.operation", StatusTool: "docker.operations.get", CancelTool: "docker.operations.cancel"},
		Domain: "docker", Action: "get", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDockerOperationsView}, RequiredScopes: []string{"dockerOperation"},
		MCPAdapterID: "docker.v1", MCPToolName: "docker.operations.get",
		InputSchema:    gatewayObjectSchema([]string{"operationId"}, map[string]any{"operationId": gatewayStringSchema("Durable Docker operation id.")}),
		InputSemantics: []domainaigateway.CapabilityValueSemantic{{Path: "/operationId", Kind: "docker.operation"}},
	},
	{
		Name: "docker.projects.runtime.assess", Title: "Assess Docker Runtime", Description: "Check expected running services using fresh runner inventory observed after a specific deployment. Missing or stale evidence is inconclusive; this does not test application reachability.",
		Version: "1", Execution: &domainaigateway.ToolExecutionContract{Mode: "sync", Idempotent: true}, ProducesAssessment: true,
		Domain: "docker", Action: "assess", RiskLevel: domainaigateway.RiskLevelRead,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDockerProjectsView, appaccess.PermDockerServicesView, appaccess.PermDockerOperationsView}, RequiredScopes: []string{"dockerProject", "dockerOperation"},
		MCPAdapterID: "docker.v1", MCPToolName: "docker.projects.runtime.assess",
		InputSchema: gatewayObjectSchema([]string{"projectId", "afterOperationId", "expectedServices"}, map[string]any{
			"projectId": gatewayStringSchema("Docker project id."), "afterOperationId": gatewayStringSchema("Completed deployment operation id."),
			"expectedServices": map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "uniqueItems": true, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 200}},
			"maxAgeSeconds":    map[string]any{"type": "integer", "minimum": 1, "maximum": 600, "default": 120},
		}),
		InputSemantics: []domainaigateway.CapabilityValueSemantic{{Path: "/projectId", Kind: "docker.project"}, {Path: "/afterOperationId", Kind: "docker.operation"}},
		Effects:        []string{"assess deployment runtime"},
	},
	{
		Name: "docker.operations.cancel", Title: "Cancel Docker Operation", Description: "Request cancellation of a durable Docker operation. Inspect the owning domain status for effects that already occurred.",
		Version: "1", Execution: &domainaigateway.ToolExecutionContract{Mode: "async", Idempotent: true, IdempotencyKeyField: "idempotencyKey", TaskKind: "docker.operation", StatusTool: "docker.operations.get", CancelTool: "docker.operations.cancel"},
		Domain: "docker", Action: "cancel", RiskLevel: domainaigateway.RiskLevelExecute, RequiresApproval: true,
		PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.ManagedActionPermission(appaccess.PermDockerOperationsManage, "cancel")}, RequiredScopes: []string{"dockerOperation"},
		MCPAdapterID: "docker.v1", MCPToolName: "docker.operations.cancel",
		InputSchema:    gatewayObjectSchema([]string{"operationId", "idempotencyKey"}, map[string]any{"operationId": gatewayStringSchema("Docker operation id."), "idempotencyKey": gatewayStringSchema("Stable cancellation request key."), "reason": gatewayStringSchema("Cancellation reason.")}),
		InputSemantics: []domainaigateway.CapabilityValueSemantic{{Path: "/operationId", Kind: "docker.operation"}},
	},
}

func defaultTools() []domainaigateway.ToolCapability {
	tools := append([]domainaigateway.ToolCapability(nil), defaultToolCatalog...)
	tools = append(tools, operationsToolCatalog...)
	for i := range tools {
		if tools[i].Execution != nil && tools[i].Execution.TaskKind == "docker.operation" {
			tools[i].OutputSemantics = []domainaigateway.CapabilityValueSemantic{{Path: "/id", Kind: "docker.operation"}, {Path: "/hostId", Kind: "docker.host"}, {Path: "/projectId", Kind: "docker.project"}, {Path: "/serviceId", Kind: "docker.service"}}
		}
	}
	return tools
}

func defaultResources() []domainaigateway.ResourceCapability {
	return []domainaigateway.ResourceCapability{
		{
			Name:           "soha://delivery/applications",
			Description:    "Delivery applications, build sources, service components, and environment bindings.",
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
			RequiredScopes: []string{"businessLine", "application"},
			ContextSchema:  gatewayObjectSchema(nil, gatewayDeliveryContextProperties()),
		},
		{
			Name:           "soha://delivery/execution-tasks",
			Description:    "Durable delivery execution tasks, callbacks, artifacts, and logs.",
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryExecutionTasksView},
			RequiredScopes: []string{"application", "environment"},
			ContextSchema:  gatewayObjectSchema(nil, gatewayDeliveryExecutionContextProperties()),
		},
		{
			Name:           "soha://k8s/runtime",
			Description:    "Scoped Kubernetes runtime inventory, events, logs, route, storage, and workload status.",
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView},
			RequiredScopes: []string{"cluster", "namespace"},
			ContextSchema:  gatewayObjectSchema([]string{"clusterId"}, gatewayKubernetesRuntimeContextProperties()),
		},
	}
}

func defaultPrompts() []domainaigateway.PromptCapability {
	return []domainaigateway.PromptCapability{
		{
			Name:           "soha.delivery.plan_release",
			Description:    "Guide an AI client through application environment checks before triggering a release.",
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
			RequiredScopes: []string{"application", "environment"},
			ArgumentSchema: gatewayObjectSchema([]string{"applicationId"}, gatewayDeliveryPromptArgumentProperties()),
			ContextSchema:  gatewayObjectSchema(nil, gatewayDeliveryContextProperties()),
		},
		{
			Name:           "soha.k8s.diagnose_workload",
			Description:    "Collect scoped workload, network route, storage, node, and event evidence without mutating cluster state.",
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView},
			RequiredScopes: []string{"cluster", "namespace", "workload"},
			ArgumentSchema: gatewayObjectSchema([]string{"clusterId"}, gatewayKubernetesPromptArgumentProperties()),
			ContextSchema:  gatewayObjectSchema([]string{"clusterId"}, gatewayKubernetesRuntimeContextProperties()),
		},
	}
}

func gatewayDeliveryContextProperties() map[string]any {
	return map[string]any{
		"businessLineId":            gatewayStringSchema("Optional business line id for delivery scope."),
		"applicationId":             gatewayStringSchema("Optional delivery application id."),
		"applicationEnvironmentId":  gatewayStringSchema("Optional application environment binding id."),
		"environmentId":             gatewayStringSchema("Optional delivery environment id."),
		"releaseBundleId":           gatewayStringSchema("Optional release bundle id."),
		"executionTaskId":           gatewayStringSchema("Optional execution task id."),
		"workflowRunId":             gatewayStringSchema("Optional workflow run id."),
		"gatewayApprovalRequestId":  gatewayStringSchema("Optional AI Gateway approval request id."),
		"workflowApprovalRequestId": gatewayStringSchema("Optional workflow approval request id."),
	}
}

func gatewayDeliveryExecutionContextProperties() map[string]any {
	out := gatewayDeliveryContextProperties()
	out["taskId"] = gatewayStringSchema("Alias for executionTaskId.")
	out["status"] = gatewayStringSchema("Optional execution task status.")
	return out
}

func gatewayDeliveryPromptArgumentProperties() map[string]any {
	return map[string]any{
		"applicationId":            gatewayStringSchema("Delivery application id."),
		"applicationEnvironmentId": gatewayStringSchema("Optional application environment binding id."),
		"environmentId":            gatewayStringSchema("Optional delivery environment id."),
		"releaseBundleId":          gatewayStringSchema("Optional candidate release bundle id."),
		"executionTaskId":          gatewayStringSchema("Optional execution task id for recent evidence."),
		"targetEnvironmentId":      gatewayStringSchema("Optional target environment id for promotion planning."),
	}
}

func gatewayKubernetesRuntimeContextProperties() map[string]any {
	return map[string]any{
		"clusterId":      gatewayStringSchema("Cluster id."),
		"namespace":      gatewayStringSchema("Namespace. Empty means all namespaces when allowed."),
		"workloadKind":   gatewayStringSchema("Optional workload kind, such as Deployment, StatefulSet, DaemonSet, Job, or Pod."),
		"workloadName":   gatewayStringSchema("Optional workload name."),
		"podName":        gatewayStringSchema("Optional pod name."),
		"container":      gatewayStringSchema("Optional container name."),
		"deploymentName": gatewayStringSchema("Optional deployment name."),
		"serviceName":    gatewayStringSchema("Optional service name."),
		"nodeName":       gatewayStringSchema("Optional node name."),
		"tailLines":      gatewayIntegerSchema("Optional log tail line count."),
		"eventLimit":     gatewayIntegerSchema("Optional event limit."),
	}
}

func gatewayKubernetesPromptArgumentProperties() map[string]any {
	out := gatewayKubernetesRuntimeContextProperties()
	out["symptom"] = gatewayStringSchema("Optional short problem statement or observed symptom.")
	out["sinceSeconds"] = gatewayIntegerSchema("Optional event or log lookback in seconds.")
	return out
}

func gatewayKubernetesWorkloadSnapshotProperties() map[string]any {
	return map[string]any{
		"clusterId": gatewayStringSchema("Cluster id."), "namespace": gatewayStringSchema("Source and target namespace."),
		"sourceKind": map[string]any{"type": "string", "enum": []string{"Deployment", "StatefulSet", "DaemonSet"}}, "sourceName": gatewayStringSchema("Source workload name."),
		"sourceContainer": gatewayStringSchema("Regular source container to retain; defaults to the first container."),
		"targetKind":      map[string]any{"type": "string", "enum": []string{"Job", "CronJob", "WorkloadCronJob"}}, "targetName": gatewayStringSchema("Generated resource name."),
		"description": gatewayStringSchema("Optional snapshot remark."), "labels": gatewayFreeformObjectSchema("Additional labels."), "annotations": gatewayFreeformObjectSchema("Additional annotations."),
		"command": gatewayStringArraySchema("Optional container command override."), "args": gatewayStringArraySchema("Optional container argument override."),
		"restartPolicy": map[string]any{"type": "string", "enum": []string{"Never", "OnFailure"}},
		"parallelism":   gatewayIntegerSchema("Optional Job parallelism."), "completions": gatewayIntegerSchema("Optional Job completions."), "backoffLimit": gatewayIntegerSchema("Optional Job retry limit."),
		"activeDeadlineSeconds": gatewayIntegerSchema("Optional execution deadline in seconds."), "schedule": gatewayStringSchema("Cron schedule required for CronJob and WorkloadCronJob targets."), "suspend": gatewayBooleanSchema("Whether a generated CronJob starts suspended."),
	}
}

func gatewayObjectSchema(required []string, properties map[string]any) map[string]any {
	out := map[string]any{
		"type":                 "object",
		"additionalProperties": true,
		"properties":           properties,
	}
	if len(required) > 0 {
		items := make([]any, 0, len(required))
		for _, item := range required {
			items = append(items, item)
		}
		out["required"] = items
	}
	return out
}

func gatewayDockerQuickCreateProperties() map[string]any {
	return map[string]any{
		"requireCapacity": map[string]any{"type": "boolean", "description": "Require provider capacity reservation for the backing VM."},
		"name":            gatewayStringSchema("Docker host name."), "virtualizationConnectionId": gatewayStringSchema("Optional virtualization connection id."),
		"vmTemplateId": gatewayStringSchema("Optional VM template id."), "flavorId": gatewayStringSchema("Optional flavor id."), "imageId": gatewayStringSchema("Optional image id."),
		"architecture": gatewayStringSchema("CPU architecture."), "cloudInit": gatewayStringSchema("Sensitive cloud-init content."), "idempotencyKey": gatewayStringSchema("Stable caller request key."),
	}
}

func gatewayDockerProjectDeployProperties() map[string]any {
	return map[string]any{
		"projectId": gatewayStringSchema("Docker project id."), "action": gatewayStringSchema("Compose action; defaults to deploy."), "idempotencyKey": gatewayStringSchema("Stable caller request key."),
	}
}

func gatewayStringSchema(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func gatewayIntegerSchema(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func gatewayBooleanSchema(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func gatewayArraySchema(description string) map[string]any {
	return map[string]any{"type": "array", "description": description}
}

func gatewayStringArraySchema(description string) map[string]any {
	return map[string]any{"type": "array", "description": description, "items": map[string]any{"type": "string"}}
}

func gatewayFreeformObjectSchema(description string) map[string]any {
	return map[string]any{"type": "object", "description": description, "additionalProperties": true}
}

func gatewayApplicationIDProperties() map[string]any {
	return map[string]any{
		"applicationId": gatewayStringSchema("Delivery application id."),
	}
}

func gatewayApplicationBindingProperties() map[string]any {
	return map[string]any{
		"applicationId":            gatewayStringSchema("Delivery application id."),
		"applicationEnvironmentId": gatewayStringSchema("Optional application environment binding id."),
		"bindingId":                gatewayStringSchema("Alias for applicationEnvironmentId."),
	}
}

func gatewayReleaseBundleListProperties() map[string]any {
	return map[string]any{
		"applicationId":            gatewayStringSchema("Optional delivery application id filter."),
		"applicationEnvironmentId": gatewayStringSchema("Optional application environment binding id filter."),
		"bundleId":                 gatewayStringSchema("Release bundle id to inspect artifacts when artifacts=true."),
		"artifacts":                gatewayBooleanSchema("Return artifacts for bundleId instead of listing bundles."),
		"limit":                    gatewayIntegerSchema("Maximum release bundle records to return."),
	}
}

func gatewayExecutionTaskListProperties() map[string]any {
	return map[string]any{
		"applicationId":            gatewayStringSchema("Optional delivery application id filter."),
		"applicationEnvironmentId": gatewayStringSchema("Optional application environment binding id filter."),
		"releaseBundleId":          gatewayStringSchema("Optional release bundle id filter."),
		"status":                   gatewayStringSchema("Optional execution task status filter."),
		"providerKind":             gatewayStringSchema("Optional execution provider kind filter."),
		"taskId":                   gatewayStringSchema("Execution task id to inspect logs when logs=true."),
		"logs":                     gatewayBooleanSchema("Return logs for taskId instead of listing tasks."),
		"limit":                    gatewayIntegerSchema("Maximum execution task records to return."),
		"logLimit":                 gatewayIntegerSchema("Maximum log records to return when logs=true."),
	}
}

func gatewayAIClientListProperties() map[string]any {
	return map[string]any{
		"status": gatewayStringSchema("Optional AI client status filter."),
		"kind":   gatewayStringSchema("Optional AI client kind filter."),
	}
}

func gatewayManifestReadProperties() map[string]any {
	return map[string]any{
		"aiClientId":   gatewayStringSchema("Optional AI client id used for grant and policy filtering."),
		"aiClientName": gatewayStringSchema("Optional AI client display name for caller context."),
		"skillId":      gatewayStringSchema("Optional skill id used for skill binding filtering."),
		"tokenId":      gatewayStringSchema("Optional token id for caller context."),
		"tokenKind":    gatewayStringSchema("Optional token kind for caller context."),
		"sessionId":    gatewayStringSchema("Optional session id for caller context."),
		"subjectType":  gatewayStringSchema("Optional subject type for caller context."),
		"subjectId":    gatewayStringSchema("Optional subject id for caller context."),
		"source":       gatewayStringSchema("Optional source label for caller context."),
	}
}

func gatewayTokenListProperties() map[string]any {
	return map[string]any{
		"userId":                 gatewayStringSchema("Optional personal access token owner user id filter."),
		"includeServiceAccounts": gatewayBooleanSchema("Include service account token metadata. Defaults to true."),
	}
}

func gatewayServiceAccountListProperties() map[string]any {
	return map[string]any{
		"status": gatewayStringSchema("Optional service account status filter."),
	}
}

func gatewayToolGrantListProperties() map[string]any {
	return map[string]any{
		"subjectType":    gatewayStringSchema("Optional subject type filter."),
		"subjectId":      gatewayStringSchema("Optional subject id filter."),
		"aiClientId":     gatewayStringSchema("Optional AI client id filter."),
		"toolName":       gatewayStringSchema("Optional Gateway tool name filter."),
		"includeExpired": gatewayBooleanSchema("Include expired grants."),
	}
}

func gatewayAccessPolicyListProperties() map[string]any {
	return map[string]any{
		"subjectType":     gatewayStringSchema("Optional subject type filter."),
		"subjectId":       gatewayStringSchema("Optional subject id filter."),
		"aiClientId":      gatewayStringSchema("Optional AI client id filter."),
		"effect":          gatewayStringSchema("Optional policy effect filter, allow or deny."),
		"includeDisabled": gatewayBooleanSchema("Include disabled policies."),
	}
}

func gatewaySkillBindingListProperties() map[string]any {
	return map[string]any{
		"subjectType":     gatewayStringSchema("Optional subject type filter."),
		"subjectId":       gatewayStringSchema("Optional subject id filter."),
		"aiClientId":      gatewayStringSchema("Optional AI client id filter."),
		"skillId":         gatewayStringSchema("Optional skill id filter."),
		"includeDisabled": gatewayBooleanSchema("Include disabled bindings."),
	}
}

func gatewayApprovalListProperties() map[string]any {
	return map[string]any{
		"id":         gatewayStringSchema("Optional approval request id filter."),
		"status":     gatewayStringSchema("Optional approval request status filter."),
		"actorType":  gatewayStringSchema("Optional actor type filter."),
		"actorId":    gatewayStringSchema("Optional actor id filter."),
		"aiClientId": gatewayStringSchema("Optional AI client id filter."),
		"skillId":    gatewayStringSchema("Optional skill id filter."),
		"toolName":   gatewayStringSchema("Optional Gateway tool name filter."),
		"riskLevel":  gatewayStringSchema("Optional risk level filter."),
		"strategy":   gatewayStringSchema("Optional approval strategy filter."),
		"limit":      gatewayIntegerSchema("Maximum approval requests to return."),
	}
}

func gatewayApprovalDecideProperties() map[string]any {
	return map[string]any{
		"approvalRequestId": gatewayStringSchema("Approval request id."),
		"id":                gatewayStringSchema("Alias for approvalRequestId."),
		"decision":          gatewayStringSchema("Decision action: approve, reject, or cancel."),
		"action":            gatewayStringSchema("Alias for decision."),
		"comment":           gatewayStringSchema("Human decision comment. Sensitive text is redacted in returned traces."),
	}
}

func gatewayAuditLogListProperties() map[string]any {
	return map[string]any{
		"actorType":         gatewayStringSchema("Optional actor type filter."),
		"actorId":           gatewayStringSchema("Optional actor id filter."),
		"aiClientId":        gatewayStringSchema("Optional AI client id filter."),
		"skillId":           gatewayStringSchema("Optional skill id filter."),
		"toolName":          gatewayStringSchema("Optional Gateway tool name filter."),
		"approvalRequestId": gatewayStringSchema("Optional approval request id filter."),
		"riskLevel":         gatewayStringSchema("Optional risk level filter."),
		"result":            gatewayStringSchema("Optional audit result filter."),
		"action":            gatewayStringSchema("Optional audit action filter."),
		"limit":             gatewayIntegerSchema("Maximum audit logs to return."),
	}
}

func gatewayRelayUpstreamListProperties() map[string]any {
	return map[string]any{
		"providerKind": gatewayStringSchema("Optional relay provider kind filter."),
		"status":       gatewayStringSchema("Optional relay upstream status filter."),
		"includeAll":   gatewayBooleanSchema("Include inactive upstreams."),
	}
}

func gatewayRelayModelRouteListProperties() map[string]any {
	return map[string]any{
		"publicModel":     gatewayStringSchema("Optional public model filter."),
		"providerKind":    gatewayStringSchema("Optional provider kind filter."),
		"upstreamId":      gatewayStringSchema("Optional upstream id filter."),
		"routeGroup":      gatewayStringSchema("Optional route group filter."),
		"includeDisabled": gatewayBooleanSchema("Include disabled routes."),
	}
}

func gatewayRelayModelCallListProperties() map[string]any {
	return map[string]any{
		"actorType":    gatewayStringSchema("Optional actor type filter."),
		"actorId":      gatewayStringSchema("Optional actor id filter."),
		"tokenId":      gatewayStringSchema("Optional token id filter."),
		"tokenPrefix":  gatewayStringSchema("Optional token prefix filter."),
		"tokenKind":    gatewayStringSchema("Optional token kind filter."),
		"aiClientId":   gatewayStringSchema("Optional AI client id filter."),
		"publicModel":  gatewayStringSchema("Optional public model filter."),
		"upstreamId":   gatewayStringSchema("Optional upstream id filter."),
		"providerKind": gatewayStringSchema("Optional provider kind filter."),
		"status":       gatewayStringSchema("Optional relay call status filter."),
		"endpoint":     gatewayStringSchema("Optional relay endpoint filter."),
		"cacheStatus":  gatewayStringSchema("Optional relay cache status filter."),
		"from":         gatewayStringSchema("Optional RFC3339 lower time bound."),
		"to":           gatewayStringSchema("Optional RFC3339 upper time bound."),
		"limit":        gatewayIntegerSchema("Maximum relay call logs to return."),
	}
}

func gatewayRelayCachePurgeProperties() map[string]any {
	return map[string]any{
		"publicModel": gatewayStringSchema("Optional public model filter."),
		"upstreamId":  gatewayStringSchema("Optional upstream id filter."),
		"routeGroup":  gatewayStringSchema("Optional route group filter. Expands to matching route model/upstream pairs."),
		"olderThan":   gatewayStringSchema("Optional RFC3339 timestamp. Only cache entries updated before this time are purged."),
		"dryRun":      gatewayBooleanSchema("Count matching cache entries without deleting them."),
	}
}

func gatewayOnboardingAnalyzeRepoProperties() map[string]any {
	return map[string]any{
		"repositoryPath":  gatewayStringSchema("Repository path, such as org/service."),
		"repositoryUrl":   gatewayStringSchema("Optional repository URL without credentials."),
		"businessLineId":  gatewayStringSchema("Optional business line id for the draft."),
		"applicationName": gatewayStringSchema("Optional application display name override."),
		"applicationKey":  gatewayStringSchema("Optional stable application key override."),
		"ownerTeam":       gatewayStringSchema("Optional owning team."),
		"language":        gatewayStringSchema("Optional detected or requested language."),
		"framework":       gatewayStringSchema("Optional framework, such as React, Gin, Spring Boot, or FastAPI."),
		"entrypoint":      gatewayStringSchema("Optional process entrypoint or main module."),
		"packageManager":  gatewayStringSchema("Optional package manager or build tool."),
		"buildCommand":    gatewayStringSchema("Optional credential-free build command."),
		"startCommand":    gatewayStringSchema("Optional credential-free start command."),
		"defaultBranch":   gatewayStringSchema("Default branch for onboarding."),
		"dockerfilePath":  gatewayStringSchema("Dockerfile path."),
		"buildContextDir": gatewayStringSchema("Build context directory."),
		"serviceKey":      gatewayStringSchema("Optional service key override."),
		"serviceName":     gatewayStringSchema("Optional service display name override."),
		"environmentKey":  gatewayStringSchema("Optional environment key for a suggested binding."),
		"environmentId":   gatewayStringSchema("Optional environment id for a suggested binding."),
		"clusterId":       gatewayStringSchema("Optional cluster id for a suggested release target."),
		"namespace":       gatewayStringSchema("Optional namespace for a suggested release target."),
		"workloadName":    gatewayStringSchema("Optional workload name for a suggested release target."),
		"containerName":   gatewayStringSchema("Optional container name."),
		"port":            gatewayIntegerSchema("Primary service port."),
		"files":           gatewayArraySchema("Optional repository file list used as sanitized evidence."),
		"hints":           gatewayFreeformObjectSchema("Optional credential-free analysis hints."),
	}
}

func gatewayDockerfileGenerateProperties() map[string]any {
	return map[string]any{
		"language":        gatewayStringSchema("Application language or runtime."),
		"framework":       gatewayStringSchema("Optional framework hint."),
		"packageManager":  gatewayStringSchema("Optional package manager or build tool."),
		"buildCommand":    gatewayStringSchema("Optional build command."),
		"startCommand":    gatewayStringSchema("Optional start command."),
		"entrypoint":      gatewayStringSchema("Optional entrypoint or binary path."),
		"port":            gatewayIntegerSchema("Optional exposed port."),
		"contextDir":      gatewayStringSchema("Build context directory."),
		"dockerfilePath":  gatewayStringSchema("Output Dockerfile path."),
		"runtimeImage":    gatewayStringSchema("Optional runtime base image."),
		"builderImage":    gatewayStringSchema("Optional builder base image."),
		"nonRootUser":     gatewayStringSchema("Optional non-root user name."),
		"includeHealth":   gatewayBooleanSchema("Include a HEALTHCHECK instruction when true."),
		"healthcheckPath": gatewayStringSchema("HTTP path for generated healthcheck."),
	}
}

func gatewayDockerfileValidateProperties() map[string]any {
	return map[string]any{
		"content":         gatewayStringSchema("Dockerfile content to validate."),
		"path":            gatewayStringSchema("Optional file path for reporting."),
		"language":        gatewayStringSchema("Optional language hint."),
		"expectedPort":    gatewayIntegerSchema("Optional expected exposed port."),
		"buildContextDir": gatewayStringSchema("Optional build context directory."),
	}
}

func gatewayHelmGenerateProperties() map[string]any {
	return map[string]any{
		"applicationName": gatewayStringSchema("Optional application display name."),
		"serviceName":     gatewayStringSchema("Service name."),
		"chartName":       gatewayStringSchema("Optional Helm chart name override."),
		"imageRepository": gatewayStringSchema("Container image repository without credentials."),
		"imageTag":        gatewayStringSchema("Container image tag template."),
		"namespace":       gatewayStringSchema("Optional target namespace."),
		"port":            gatewayIntegerSchema("Container and service port."),
		"replicas":        gatewayIntegerSchema("Desired replica count."),
		"serviceAccount":  gatewayStringSchema("Optional service account name."),
		"healthcheckPath": gatewayStringSchema("HTTP probe path."),
		"resourceProfile": gatewayFreeformObjectSchema("Optional credential-free resource requests and limits."),
		"labels":          gatewayFreeformObjectSchema("Optional workload labels."),
	}
}

func gatewayKubernetesValidateProperties() map[string]any {
	return map[string]any{
		"manifests":    gatewayArraySchema("Kubernetes manifest contents to validate."),
		"content":      gatewayStringSchema("Single Kubernetes manifest content to validate."),
		"expectedKind": gatewayStringSchema("Optional expected workload kind."),
		"namespace":    gatewayStringSchema("Optional expected namespace."),
	}
}

func gatewayDeliverySpecRenderProperties() map[string]any {
	return map[string]any{
		"source":              gatewayStringSchema("Draft source, normally manual, ai, or blueprint."),
		"applicationDraft":    gatewayFreeformObjectSchema("Delivery draft application profile."),
		"services":            gatewayArraySchema("Service component drafts."),
		"buildSources":        gatewayArraySchema("Build source drafts."),
		"environmentBindings": gatewayArraySchema("Environment binding drafts."),
		"files":               gatewayArraySchema("Specification file drafts."),
		"executionHints":      gatewayFreeformObjectSchema("Credential-free workflow and approval hints."),
		"postCreateActions":   gatewayArraySchema("Suggested post-create actions."),
	}
}

func gatewayDeliveryApplicationBootstrapProperties() map[string]any {
	props := gatewayDeliverySpecRenderProperties()
	props["draftId"] = gatewayStringSchema("Existing DeliveryDraft id to hand off for confirmation.")
	props["spec"] = gatewayFreeformObjectSchema("Rendered delivery spec to convert into a DeliveryDraft payload.")
	return props
}

func gatewayDeliveryReleasePlanProperties() map[string]any {
	return map[string]any{
		"source":                   gatewayStringSchema("Plan source, normally manual or ai."),
		"applicationId":            gatewayStringSchema("Delivery application id."),
		"applicationEnvironmentId": gatewayStringSchema("Application environment binding id."),
		"environmentKey":           gatewayStringSchema("Optional environment key."),
		"action":                   gatewayStringSchema("Delivery action: build, deploy, build_deploy, workflow, verify, or rollback."),
		"targetId":                 gatewayStringSchema("Optional release target id."),
		"buildSourceId":            gatewayStringSchema("Optional build source id."),
		"releaseBundleId":          gatewayStringSchema("Release bundle id for deploy or rollback."),
		"refType":                  gatewayStringSchema("Source ref type, such as branch, tag, or commit."),
		"refName":                  gatewayStringSchema("Source branch, tag, or commit."),
		"imageTag":                 gatewayStringSchema("Optional image tag."),
		"releaseName":              gatewayStringSchema("Optional release name."),
		"containerName":            gatewayStringSchema("Optional target container."),
		"reason":                   gatewayStringSchema("Human-readable release reason."),
		"variables":                gatewayFreeformObjectSchema("Credential-free workflow variables."),
		"buildArgs":                gatewayFreeformObjectSchema("Credential-free build arguments."),
		"intent":                   gatewayStringSchema("Natural-language user intent used as planning context."),
	}
}

func gatewayDeliveryPlanCreateProperties() map[string]any {
	return map[string]any{
		"id":                       gatewayStringSchema("Optional caller-provided delivery plan id."),
		"source":                   gatewayStringSchema("Plan source, normally manual or ai."),
		"applicationId":            gatewayStringSchema("Delivery application id."),
		"applicationEnvironmentId": gatewayStringSchema("Application environment binding id."),
		"action": map[string]any{
			"type":        "string",
			"description": "Delivery action.",
			"enum":        []any{"build", "deploy", "build_deploy", "workflow", "verify", "rollback"},
		},
		"targetId":        gatewayStringSchema("Optional release target id."),
		"targetIds":       gatewayStringArraySchema("Optional release target ids."),
		"buildSourceId":   gatewayStringSchema("Optional build source id."),
		"releaseBundleId": gatewayStringSchema("Release bundle id for deploy or rollback."),
		"refType":         gatewayStringSchema("Source ref type, such as branch, tag, or commit."),
		"refName":         gatewayStringSchema("Source branch, tag, or commit."),
		"imageTag":        gatewayStringSchema("Optional image tag."),
		"releaseName":     gatewayStringSchema("Optional release name."),
		"containerName":   gatewayStringSchema("Optional target container."),
		"reason":          gatewayStringSchema("Human-readable release reason."),
		"variables":       gatewayFreeformObjectSchema("Credential-free workflow variables."),
		"buildArgs":       gatewayFreeformObjectSchema("Credential-free build arguments."),
	}
}

func gatewayClusterNamespaceProperties(namespaceDescription string) map[string]any {
	return map[string]any{
		"clusterId": gatewayStringSchema("Cluster id."),
		"namespace": gatewayStringSchema(namespaceDescription),
	}
}

func defaultSkills() []domainaigateway.SkillCapability {
	return []domainaigateway.SkillCapability{
		{
			ID:             "delivery-developer",
			Name:           "Delivery Developer",
			Category:       "delivery",
			Description:    "Application onboarding, delivery context review, and self-service build/deploy/rollback workflow for AI coding tools.",
			CapabilityRefs: []string{"delivery.applications.list", "delivery.applications.detail", "delivery.repositories.analyze", "delivery.applications.create", "delivery.onboarding.analyze_repo", "delivery.standards.dockerfile.generate", "delivery.standards.dockerfile.validate", "delivery.standards.helm.generate", "delivery.standards.k8s.validate", "delivery.spec.render", "delivery.application.bootstrap", "delivery.drafts.create", "delivery.drafts.confirm", "delivery.application_environments.list", "delivery.application_environments.runtime_summary", "delivery.application_environments.pods.list", "delivery.application_services.list", "delivery.build_sources.list", "delivery.release_targets.list", "delivery.release_bundles.list", "delivery.execution_tasks.list", "delivery.execution_logs.list", "delivery.release.plan", "delivery.plans.create", "delivery.plans.confirm", "delivery.release_context.diff", "delivery.rollback.context", "delivery.actions.trigger", "delivery.workflows.create", "delivery.workflows.get", "delivery.batches.create", "delivery.batches.get", "delivery.batches.cancel", "delivery.batches.assess", "delivery.template_updates.targets.list", "observability.metrics.assess", "delivery.deployment_templates.list", "delivery.deployment_templates.version", "delivery.deployment_templates.preview"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
			RequiredScopes: []string{"businessLine", "application", "environment"},
		},
		{
			ID:             "delivery-tester",
			Name:           "Delivery Tester",
			Category:       "delivery",
			Description:    "Test environment release verification, execution task review, and promotion evidence collection.",
			CapabilityRefs: []string{"delivery.application_environments.list", "delivery.release_targets.list", "delivery.release_bundles.list", "delivery.execution_tasks.list", "delivery.execution_logs.list", "delivery.release.plan", "delivery.release_context.diff", "diagnosis.release_failure.analyze"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryExecutionTasksView},
			RequiredScopes: []string{"application", "environment"},
		},
		{
			ID:             "k8s-sre",
			Name:           "K8s SRE",
			Category:       "platform",
			Description:    "Read-only Kubernetes runtime diagnosis for pods, services, events, and deployment status.",
			CapabilityRefs: []string{"k8s.namespaces.list", "k8s.workloads.overview", "k8s.configmaps.list", "k8s.secrets.metadata", "k8s.helm.releases.list", "k8s.pods.list", "k8s.pods.logs", "k8s.pods.describe", "k8s.deployments.list", "k8s.deployments.rollout_status", "k8s.deployments.events", "k8s.services.list", "k8s.services.backends", "k8s.routes.context", "k8s.storage.context", "k8s.nodes.detail", "k8s.events.list", "k8s.tls_certificates.list", "k8s.secrets.certificate.read", "k8s.workloads.finops.read", "k8s.crds.list", "k8s.custom_resources.list", "k8s.deployments.metrics", "k8s.pods.metrics"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermWorkspaceResourceView},
			RequiredScopes: []string{"cluster", "namespace"},
		},
		{
			ID:             "k8s-operator",
			Name:           "K8s Operator",
			Category:       "platform",
			Description:    "Approval-bound Kubernetes changes against a reviewed UID and resourceVersion; separate from read-only diagnosis.",
			CapabilityRefs: []string{"k8s.resources.identity.read", "k8s.resources.conditional.preflight", "k8s.resources.conditional.update", "k8s.resources.conditional.delete", "k8s.resources.conditional.assess", "k8s.workloads.conditional.preflight", "k8s.workloads.conditional.action", "k8s.workloads.scale", "k8s.workloads.scale.assess", "k8s.deployments.rollout_status", "k8s.tls_certificates.retry"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"cluster", "namespace"},
		},
		{
			ID:             "compute-sre",
			Name:           "Compute SRE",
			Category:       "platform",
			Description:    "Read-only compute overview, resource relation, task, and task-log diagnosis.",
			CapabilityRefs: []string{"compute.overview.read", "compute.resources.read", "compute.resource_relations.list", "compute.tasks.list", "compute.tasks.get", "compute.task_logs.list"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"computeDomain", "computeResource", "computeTask"},
		},
		{
			ID:             "k8s-resource-provisioner",
			Name:           "K8s Resource Provisioner",
			Category:       "platform",
			Description:    "Kubernetes workload snapshot generation plus approval-bound manifest preflight and creation for scoped environments.",
			CapabilityRefs: []string{"k8s.workloads.snapshot.generate", "k8s.resources.create.preflight", "k8s.resources.create.trigger", "k8s.resources.create.get", "k8s.resources.create.assess"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPlatformResourceCreationUse},
			RequiredScopes: []string{"cluster", "namespace"},
		},
		{
			ID:             "docker-runtime-operator",
			Name:           "Docker Runtime Operator",
			Category:       "platform",
			Description:    "Approval-bound Docker host, Compose project, and service operations.",
			CapabilityRefs: []string{"docker.hosts.quick_create.plan", "docker.hosts.quick_create.trigger", "docker.projects.create", "docker.projects.get", "docker.projects.deploy.plan", "docker.projects.deploy.trigger", "docker.services.action.trigger", "docker.operations.get", "docker.projects.runtime.assess", "docker.operations.cancel"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"virtualizationConnection", "dockerHost", "dockerProject", "dockerService", "dockerOperation"},
		},
		{
			ID:             "virtualization-operator",
			Name:           "Virtualization Operator",
			Category:       "platform",
			Description:    "Approval-bound virtual machine planning, creation, and typed lifecycle operations.",
			CapabilityRefs: []string{"virtualization.worker_pools.list", "virtualization.worker_pools.get", "virtualization.workers.create", "virtualization.workers.assess", "virtualization.capacity.check", "virtualization.vms.create.plan", "virtualization.vms.create.trigger", "virtualization.vms.action.trigger", "virtualization.operations.get", "virtualization.operations.cancel", "virtualization.operations.retry", "virtualization.vm_ssh.preflight", "virtualization.vm_ssh.execute", "virtualization.vm_ssh.get", "virtualization.vm_ssh.cancel", "virtualization.vm_ssh.assess"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"virtualizationConnection", "vm", "cluster", "workerPool"},
		},
		{
			ID:             "security-change",
			Name:           "Security Change",
			Category:       "security",
			Description:    "Security-sensitive change planning, approval handoff, rollback criteria, and evidence collection.",
			CapabilityRefs: []string{"delivery.actions.trigger", "delivery.workflow_templates.list", "delivery.rollback.context", "delivery.execution_tasks.list", "k8s.events.list", "gateway.approvals.decide", "gateway.relay.cache.purge"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"application", "environment", "cluster", "namespace"},
		},
		{
			ID:             "gateway-governance",
			Name:           "Gateway Governance",
			Category:       "security",
			Description:    "AI Gateway governance status, manifest inspection, and audit log verification.",
			CapabilityRefs: []string{"gateway.manifest.read", "gateway.governance.status", "gateway.audit_logs.list", "gateway.clients.list", "gateway.service_accounts.list", "gateway.tokens.list", "gateway.tool_grants.list", "gateway.access_policies.list", "gateway.skill_bindings.list", "gateway.approvals.list", "gateway.relay.upstreams.list", "gateway.relay.model_routes.list", "gateway.relay.model_calls.list"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIGatewayView},
			RequiredScopes: []string{"aiClient", "skill", "policy", "tool", "audit"},
		},
		{
			ID:             "observability",
			Name:           "Observability",
			Category:       "platform",
			Description:    "Cross-layer telemetry assessment, pod/execution log inspection, and release failure diagnosis.",
			CapabilityRefs: []string{"observability.metrics.assess", "k8s.pods.logs", "k8s.events.list", "k8s.nodes.detail", "delivery.execution_logs.list", "diagnosis.release_failure.analyze", "copilot.root_cause.analyze", "copilot.trace.analyze", "copilot.performance.analyze", "copilot.inspection_review.analyze"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"cluster", "namespace", "application", "environment"},
		},
		{
			ID:             "onboarding",
			Name:           "Application Onboarding",
			Category:       "delivery",
			Description:    "Inspect applications, environments, services, build sources, release targets, and runtime pods during onboarding.",
			CapabilityRefs: []string{"delivery.applications.list", "delivery.applications.detail", "delivery.application_environments.list", "delivery.application_services.list", "delivery.build_sources.list", "delivery.release_targets.list", "k8s.pods.list", "k8s.services.list"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryApplicationsView},
			RequiredScopes: []string{"businessLine", "application", "environment", "cluster", "namespace"},
		},
		{
			ID:             "incident-handoff",
			Name:           "Incident Handoff",
			Category:       "delivery",
			Description:    "Collect execution logs, release diffs, rollback contexts, and cluster events for structured incident handoff.",
			CapabilityRefs: []string{"delivery.execution_tasks.list", "delivery.execution_logs.list", "delivery.release_context.diff", "delivery.rollback.context", "diagnosis.release_failure.analyze", "k8s.events.list"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"application", "environment", "executionTask", "releaseBundle", "cluster", "namespace"},
		},
		{
			ID:             "agent-runtime",
			Name:           "Agent Runtime",
			Category:       "platform",
			Description:    "Diagnose agent-executed delivery tasks, release failures, cluster events, and pod logs.",
			CapabilityRefs: []string{"delivery.execution_tasks.list", "delivery.execution_logs.list", "diagnosis.release_failure.analyze", "k8s.events.list", "k8s.pods.logs"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"application", "environment", "executionTask", "cluster", "namespace"},
		},
		{
			ID:             "cloud-local-presets",
			Name:           "Cloud Local Presets",
			Category:       "platform",
			Description:    "Read-only cross-cluster and delivery inventory overview for cloud and local preset workflows.",
			CapabilityRefs: []string{"delivery.applications.list", "delivery.workflow_templates.list", "delivery.execution_tasks.list", "k8s.pods.list", "k8s.events.list"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"businessLine", "application", "environment", "cluster", "namespace"},
		},
		{
			ID:             "knowledge-researcher",
			Name:           "Knowledge Researcher",
			Category:       "platform",
			Description:    "Search authorized knowledge bases with grounded citations.",
			CapabilityRefs: []string{"gateway.manifest.read", "knowledge.search"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIKnowledgeView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
		{
			ID:             "knowledge-curator",
			Name:           "Knowledge Curator",
			Category:       "platform",
			Description:    "Curate knowledge bases, sources, and index revisions through governed workflows.",
			CapabilityRefs: []string{"gateway.manifest.read", "knowledge.search"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIKnowledgeView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
		{
			ID:             "knowledge-connector-operator",
			Name:           "Knowledge Connector Operator",
			Category:       "platform",
			Description:    "Operate and validate external knowledge connectors under secret-reference policies.",
			CapabilityRefs: []string{"gateway.manifest.read", "knowledge.search"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIKnowledgeConnectorsView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
		{
			ID:             "rag-quality-engineer",
			Name:           "RAG Quality Engineer",
			Category:       "platform",
			Description:    "Evaluate retrieval quality and citation grounding across authorized knowledge bases.",
			CapabilityRefs: []string{"gateway.manifest.read", "knowledge.search"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIKnowledgeView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
		{
			ID:             "memory-privacy-curator",
			Name:           "Memory Privacy Curator",
			Category:       "security",
			Description:    "Audit and enforce privacy governance over personal and scoped AI memory records.",
			CapabilityRefs: []string{"gateway.manifest.read"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIMemoryView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
		{
			ID:             "ai-evaluation-engineer",
			Name:           "AI Evaluation Engineer",
			Category:       "platform",
			Description:    "Run and inspect AI evaluation datasets, runs, and execution task evidence.",
			CapabilityRefs: []string{"gateway.manifest.read", "delivery.execution_tasks.list", "delivery.execution_logs.list"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, "ai.evaluation.view"},
			RequiredScopes: []string{"aiClient", "skill", "application", "environment", "executionTask"},
		},
		{
			ID:             "evaluation-release-gate-reviewer",
			Name:           "Evaluation Release Gate Reviewer",
			Category:       "platform",
			Description:    "Review AI evaluation replay evidence and release gate verdicts before rollout.",
			CapabilityRefs: []string{"gateway.manifest.read", "delivery.execution_tasks.list", "delivery.execution_logs.list"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, "ai.evaluation.view"},
			RequiredScopes: []string{"aiClient", "skill", "application", "environment", "executionTask"},
		},
		{
			ID:             "provider-rollout-operator",
			Name:           "Provider Rollout Operator",
			Category:       "platform",
			Description:    "Operate staged AI provider rollouts and verify execution health.",
			CapabilityRefs: []string{"gateway.manifest.read", "delivery.execution_tasks.list", "delivery.execution_logs.list"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, "ai.providers.view"},
			RequiredScopes: []string{"aiClient", "skill", "application", "environment", "executionTask"},
		},
		{
			ID:             "app-hosting-publisher",
			Name:           "App Hosting Publisher",
			Category:       "delivery",
			Description:    "Publish static web apps or dynamic Node/Python services to workspace App Hosting with audience approval awareness, collaborators, preflight checks, and rollback.",
			CapabilityRefs: []string{"gateway.manifest.read", "apphosting.audience.search", "apphosting.apps.list", "apphosting.apps.create", "apphosting.apps.get", "apphosting.apps.visibility.set", "apphosting.apps.maintainers", "apphosting.apps.offline", "apphosting.apps.online", "apphosting.apps.preflight", "apphosting.apps.revisions.list", "apphosting.apps.rollback", "apphosting.workspace.publish", "apphosting.approvals.list", "apphosting.approvals.decide", "apphosting.apps.suspend", "apphosting.apps.unsuspend", "apphosting.revisions.logs.read", "apphosting.runtime_usage.read"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermAppHostingAppsView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
		{
			ID:             "k8s-pod-executor",
			Name:           "K8s Pod Executor",
			Category:       "platform",
			Description:    "Independently approved bounded Pod argv execution against a reviewed UID with original receipt recovery through Soha AI Gateway.",
			CapabilityRefs: []string{"k8s.resources.identity.read", "k8s.pods.exec", "k8s.pods.exec.receipt", "k8s.pods.exec.assess"},
			RequiredScopes: []string{"cluster", "namespace", "pod"},
		},
		{
			ID:             "network-access-admin",
			Name:           "Network Access Admin",
			Category:       "security",
			Description:    "Approval-bound network access mutations for grants, device enrollments, gateways, and RADIUS CoA execution through Soha AI Gateway and `soha network-access`.",
			CapabilityRefs: []string{"network_access.access_grants.create", "network_access.access_grants.revoke", "network_access.enrollments.create", "network_access.enrollments.revoke", "network_access.gateways.create", "network_access.gateways.update", "network_access.session.coa.execute"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"subject", "device", "site", "resource", "grant", "enrollment", "gateway", "session", "runtime"},
		},
		{
			ID:             "network-access-operator",
			Name:           "Network Access Operator",
			Category:       "security",
			Description:    "Read-only inspection and planning for VPN, proxy instances, access grants, enrollments, sessions, telemetry, policy previews, and CoA plans via Soha Gateway and `soha network-access`.",
			CapabilityRefs: []string{"network_access.vpn.dashboard.read", "network_access.vpn.profiles.list", "network_access.vpn.selection_policies.list", "network_access.endpoint_onboarding.requests.list", "network_access.endpoint_response.events.list", "network_access.proxy_instances.list", "network_access.proxy_connections.list", "network_access.access_grants.list", "network_access.enrollments.list", "network_access.mihomo_profiles.list", "network_access.sessions.list", "network_access.telemetry.summary", "network_access.conflicts.analyze", "network_access.policy.preview", "network_access.session.coa.plan"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"aiClient", "skill", "grant", "enrollment", "device", "session", "producer", "policy", "subject"},
		},
		{
			ID:             "personal-environment-operator",
			Name:           "Personal Environment Operator",
			Category:       "platform",
			Description:    "Inspect personal workspace files and run approval-bound personal environment commands with durable receipt tracking through Soha AI Gateway.",
			CapabilityRefs: []string{"personal.environment.inspect", "personal.environment.files.read", "personal.commands.preflight", "personal.commands.execute", "personal.commands.get", "personal.commands.assess", "personal.commands.cancel"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"aiClient", "skill"},
		},
		{
			ID:             "platform-backup-operator",
			Name:           "Platform Backup Operator",
			Category:       "platform",
			Description:    "Inspect encrypted control-plane backup configuration and snapshot history, and trigger approval-bound backups through Soha Gateway and `soha backup`.",
			CapabilityRefs: []string{"backup.config.read", "backup.records.list", "backup.create"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermSettingsBackupView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
		{
			ID:             "plugin-administration",
			Name:           "Plugin Administration",
			Category:       "security",
			Description:    "Signed plugin marketplace discovery, installation, capability slot governance, enable/disable lifecycle, upgrade, and rollback through Soha Gateway tools and `soha plugin`.",
			CapabilityRefs: []string{"plugins.installed.list", "plugins.installed.get", "plugins.marketplace.search", "plugins.updates.list", "plugins.install", "plugins.lifecycle", "plugins.upgrade", "plugins.rollback"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke, appaccess.PermPluginView},
			RequiredScopes: []string{"aiClient", "skill"},
		},
		{
			ID:             "workspace-collaboration",
			Name:           "Workspace Collaboration",
			Category:       "platform",
			Description:    "Read-only inspection of Heya Assistant Mesh assets, inquiries, delegations, and personal Portal Inbox items through Soha AI Gateway and CLI.",
			CapabilityRefs: []string{"assistant_mesh.assets.list", "assistant_mesh.delegations.list", "assistant_mesh.inquiries.list", "assistant_mesh.inquiries.get", "portal.inbox.list"},
			PermissionKeys: []string{appaccess.PermAIGatewayInvoke},
			RequiredScopes: []string{"aiClient", "skill"},
		},
	}
}
