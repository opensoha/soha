package bootstrap

import (
	"context"
	"fmt"
	"strings"
	"time"

	appmenu "github.com/opensoha/soha/internal/application/menu"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"gorm.io/gorm"
)

type menuSeed struct {
	ID        string
	ParentID  string
	Path      string
	LabelZH   string
	LabelEN   string
	IconKey   string
	Section   string
	SortOrder int
	Enabled   bool
}

var builtinMenuSeeds = []menuSeed{
	{ID: "resource-monitoring", Path: "/resource-monitoring", LabelZH: "资源监控", LabelEN: "Resource Monitoring", IconKey: "gauge", SortOrder: 22, Enabled: true},
	{ID: "resource-monitoring-overview", ParentID: "resource-monitoring", Path: "/resource-monitoring/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 1, Enabled: false},
	{ID: "resource-monitoring-cpu", ParentID: "resource-monitoring", Path: "/resource-monitoring/cpu", LabelZH: "CPU", LabelEN: "Cpu", IconKey: "gauge", SortOrder: 2, Enabled: false},
	{ID: "resource-monitoring-memory", ParentID: "resource-monitoring", Path: "/resource-monitoring/memory", LabelZH: "内存", LabelEN: "Memory", IconKey: "gauge", SortOrder: 3, Enabled: false},
	{ID: "resource-monitoring-conntrack", ParentID: "resource-monitoring", Path: "/resource-monitoring/conntrack", LabelZH: "连接跟踪", LabelEN: "Conntrack", IconKey: "gauge", SortOrder: 4, Enabled: false},
	{ID: "resource-monitoring-pods", ParentID: "resource-monitoring", Path: "/resource-monitoring/pods", LabelZH: "Pod 容量", LabelEN: "Pods", IconKey: "gauge", SortOrder: 5, Enabled: false},

	{ID: "home-workbench", Path: "/portal", LabelZH: "首页", LabelEN: "Home", IconKey: "home", SortOrder: 1, Enabled: true},
	{ID: "dashboard", Path: "/", LabelZH: "总览", LabelEN: "Dashboard", IconKey: "gauge", SortOrder: 10, Enabled: true},
	{ID: "cluster-resources-nodes", Path: "/cluster-resources/nodes", LabelZH: "节点", LabelEN: "Nodes", IconKey: "server", SortOrder: 20, Enabled: true},
	{ID: "cluster-resources-namespaces", Path: "/cluster-resources/namespaces", LabelZH: "命名空间", LabelEN: "Namespaces", IconKey: "blocks", SortOrder: 21, Enabled: true},
	{ID: "extensions", Path: "/extensions", LabelZH: "CRD", LabelEN: "CRD", IconKey: "puzzle", SortOrder: 90, Enabled: true},
	{ID: "helm", Path: "/helm", LabelZH: "Helm", LabelEN: "Helm", IconKey: "boxes", SortOrder: 80, Enabled: true},
	{ID: "helm-releases", ParentID: "helm", Path: "/helm/releases", LabelZH: "Releases", LabelEN: "Releases", IconKey: "boxes", SortOrder: 20, Enabled: true},
	{ID: "helm-charts", ParentID: "helm", Path: "/helm/charts", LabelZH: "Charts", LabelEN: "Charts", IconKey: "boxes", SortOrder: 21, Enabled: true},
	{ID: "platform-access-control", Path: "/platform-access-control", LabelZH: "RBAC", LabelEN: "RBAC", IconKey: "shield", SortOrder: 70, Enabled: true},
	{ID: "platform-access-control-serviceaccounts", ParentID: "platform-access-control", Path: "/platform-access-control/serviceaccounts", LabelZH: "ServiceAccounts", LabelEN: "ServiceAccounts", IconKey: "shield", SortOrder: 23, Enabled: true},
	{ID: "platform-access-control-clusterroles", ParentID: "platform-access-control", Path: "/platform-access-control/clusterroles", LabelZH: "ClusterRoles", LabelEN: "ClusterRoles", IconKey: "shield", SortOrder: 24, Enabled: true},
	{ID: "platform-access-control-roles", ParentID: "platform-access-control", Path: "/platform-access-control/roles", LabelZH: "Roles", LabelEN: "Roles", IconKey: "shield", SortOrder: 25, Enabled: true},
	{ID: "platform-access-control-clusterrolebindings", ParentID: "platform-access-control", Path: "/platform-access-control/clusterrolebindings", LabelZH: "ClusterRoleBindings", LabelEN: "ClusterRoleBindings", IconKey: "shield", SortOrder: 26, Enabled: true},
	{ID: "platform-access-control-rolebindings", ParentID: "platform-access-control", Path: "/platform-access-control/rolebindings", LabelZH: "RoleBindings", LabelEN: "RoleBindings", IconKey: "shield", SortOrder: 27, Enabled: true},
	{ID: "workloads", Path: "/workloads", LabelZH: "工作负载", LabelEN: "Workloads", IconKey: "boxes", SortOrder: 30, Enabled: true},
	{ID: "workloads-overview", ParentID: "workloads", Path: "/workloads/overview", LabelZH: "概览", LabelEN: "Overview", IconKey: "boxes", SortOrder: 31, Enabled: true},
	{ID: "workloads-deployments", ParentID: "workloads", Path: "/workloads/deployments", LabelZH: "Deployments", LabelEN: "Deployments", IconKey: "boxes", SortOrder: 32, Enabled: true},
	{ID: "workloads-pods", ParentID: "workloads", Path: "/workloads/pods", LabelZH: "Pods", LabelEN: "Pods", IconKey: "boxes", SortOrder: 33, Enabled: true},
	{ID: "workloads-statefulsets", ParentID: "workloads", Path: "/workloads/statefulsets", LabelZH: "StatefulSets", LabelEN: "StatefulSets", IconKey: "boxes", SortOrder: 34, Enabled: true},
	{ID: "workloads-daemonsets", ParentID: "workloads", Path: "/workloads/daemonsets", LabelZH: "DaemonSets", LabelEN: "DaemonSets", IconKey: "boxes", SortOrder: 35, Enabled: true},
	{ID: "workloads-jobs", ParentID: "workloads", Path: "/workloads/jobs", LabelZH: "Jobs", LabelEN: "Jobs", IconKey: "boxes", SortOrder: 36, Enabled: true},
	{ID: "workloads-cronjobs", ParentID: "workloads", Path: "/workloads/cronjobs", LabelZH: "CronJobs", LabelEN: "CronJobs", IconKey: "boxes", SortOrder: 37, Enabled: true},
	{ID: "workloads-replicasets", ParentID: "workloads", Path: "/workloads/replicasets", LabelZH: "ReplicaSets", LabelEN: "ReplicaSets", IconKey: "boxes", SortOrder: 38, Enabled: true},
	{ID: "workloads-replicationcontrollers", ParentID: "workloads", Path: "/workloads/replicationcontrollers", LabelZH: "ReplicationControllers", LabelEN: "ReplicationControllers", IconKey: "boxes", SortOrder: 39, Enabled: true},
	{ID: "configuration", Path: "/configuration", LabelZH: "配置", LabelEN: "Configuration", IconKey: "cog", SortOrder: 40, Enabled: true},
	{ID: "configuration-configmaps", ParentID: "configuration", Path: "/configuration/configmaps", LabelZH: "ConfigMaps", LabelEN: "ConfigMaps", IconKey: "cog", SortOrder: 41, Enabled: true},
	{ID: "configuration-secrets", ParentID: "configuration", Path: "/configuration/secrets", LabelZH: "Secrets", LabelEN: "Secrets", IconKey: "cog", SortOrder: 42, Enabled: true},
	{ID: "configuration-resourcequotas", ParentID: "configuration", Path: "/configuration/resourcequotas", LabelZH: "ResourceQuotas", LabelEN: "ResourceQuotas", IconKey: "cog", SortOrder: 43, Enabled: true},
	{ID: "configuration-limitranges", ParentID: "configuration", Path: "/configuration/limitranges", LabelZH: "LimitRanges", LabelEN: "LimitRanges", IconKey: "cog", SortOrder: 44, Enabled: true},
	{ID: "configuration-hpas", ParentID: "configuration", Path: "/configuration/hpas", LabelZH: "HorizontalPodAutoscalers", LabelEN: "HorizontalPodAutoscalers", IconKey: "cog", SortOrder: 45, Enabled: true},
	{ID: "configuration-poddisruptionbudgets", ParentID: "configuration", Path: "/configuration/poddisruptionbudgets", LabelZH: "PodDisruptionBudgets", LabelEN: "PodDisruptionBudgets", IconKey: "cog", SortOrder: 46, Enabled: true},
	{ID: "configuration-priorityclasses", ParentID: "configuration", Path: "/configuration/priorityclasses", LabelZH: "PriorityClasses", LabelEN: "PriorityClasses", IconKey: "cog", SortOrder: 47, Enabled: true},
	{ID: "configuration-runtimeclasses", ParentID: "configuration", Path: "/configuration/runtimeclasses", LabelZH: "RuntimeClasses", LabelEN: "RuntimeClasses", IconKey: "cog", SortOrder: 48, Enabled: true},
	{ID: "configuration-leases", ParentID: "configuration", Path: "/configuration/leases", LabelZH: "Leases", LabelEN: "Leases", IconKey: "cog", SortOrder: 49, Enabled: true},
	{ID: "configuration-mutatingwebhookconfigurations", ParentID: "configuration", Path: "/configuration/mutatingwebhookconfigurations", LabelZH: "MutatingWebhookConfigurations", LabelEN: "MutatingWebhookConfigurations", IconKey: "cog", SortOrder: 50, Enabled: true},
	{ID: "configuration-validatingwebhookconfigurations", ParentID: "configuration", Path: "/configuration/validatingwebhookconfigurations", LabelZH: "ValidatingWebhookConfigurations", LabelEN: "ValidatingWebhookConfigurations", IconKey: "cog", SortOrder: 51, Enabled: true},
	{ID: "network", Path: "/network", LabelZH: "网络", LabelEN: "Network", IconKey: "network", SortOrder: 50, Enabled: true},
	{ID: "network-routing", ParentID: "network", Path: "/network/routing", LabelZH: "入口与路由", LabelEN: "Ingress & Routes", IconKey: "network", SortOrder: 20, Enabled: false},
	{ID: "network-backends", ParentID: "network", Path: "/network/backends", LabelZH: "服务与后端", LabelEN: "Services & Backends", IconKey: "network", SortOrder: 30, Enabled: false},
	{ID: "network-topology", ParentID: "network", Path: "/network/topology", LabelZH: "网络拓扑", LabelEN: "Network Topology", IconKey: "network", SortOrder: 10, Enabled: true},
	{ID: "network-tls-certificates", ParentID: "network", Path: "/network/tls-certificates", LabelZH: "TLS 证书", LabelEN: "TLS Certificates", IconKey: "network", SortOrder: 15, Enabled: true},
	{ID: "network-services", ParentID: "network", Path: "/network/services", LabelZH: "Services", LabelEN: "Services", IconKey: "network", SortOrder: 41, Enabled: true},
	{ID: "network-ingresses", ParentID: "network", Path: "/network/ingresses", LabelZH: "Ingresses", LabelEN: "Ingresses", IconKey: "network", SortOrder: 42, Enabled: true},
	{ID: "network-ingressclasses", ParentID: "network", Path: "/network/ingressclasses", LabelZH: "IngressClasses", LabelEN: "IngressClasses", IconKey: "network", SortOrder: 43, Enabled: true},
	{ID: "network-gateway-api-gatewayclasses", ParentID: "network", Path: "/network/gateway-api/gatewayclasses", LabelZH: "GatewayClasses", LabelEN: "GatewayClasses", IconKey: "network", SortOrder: 44, Enabled: true},
	{ID: "network-gateway-api-gateways", ParentID: "network", Path: "/network/gateway-api/gateways", LabelZH: "Gateways", LabelEN: "Gateways", IconKey: "network", SortOrder: 45, Enabled: true},
	{ID: "network-gateway-api-httproutes", ParentID: "network", Path: "/network/gateway-api/httproutes", LabelZH: "HTTPRoutes", LabelEN: "HTTPRoutes", IconKey: "network", SortOrder: 46, Enabled: true},
	{ID: "network-gateway-api-backendtlspolicies", ParentID: "network", Path: "/network/gateway-api/backendtlspolicies", LabelZH: "BackendTLSPolicies", LabelEN: "BackendTLSPolicies", IconKey: "network", SortOrder: 47, Enabled: true},
	{ID: "network-gateway-api-grpcroutes", ParentID: "network", Path: "/network/gateway-api/grpcroutes", LabelZH: "GRPCRoutes", LabelEN: "GRPCRoutes", IconKey: "network", SortOrder: 48, Enabled: true},
	{ID: "network-gateway-api-referencegrants", ParentID: "network", Path: "/network/gateway-api/referencegrants", LabelZH: "ReferenceGrants", LabelEN: "ReferenceGrants", IconKey: "network", SortOrder: 49, Enabled: true},
	{ID: "network-endpointslices", ParentID: "network", Path: "/network/endpointslices", LabelZH: "EndpointSlices", LabelEN: "EndpointSlices", IconKey: "network", SortOrder: 53, Enabled: true},
	{ID: "network-networkpolicies", ParentID: "network", Path: "/network/networkpolicies", LabelZH: "NetworkPolicies", LabelEN: "NetworkPolicies", IconKey: "network", SortOrder: 55, Enabled: true},
	{ID: "network-port-forward", ParentID: "network", Path: "/network/port-forward", LabelZH: "端口转发", LabelEN: "Port Forward", IconKey: "network", SortOrder: 56, Enabled: true},
	{ID: "storage", Path: "/storage", LabelZH: "存储", LabelEN: "Storage", IconKey: "storage", SortOrder: 60, Enabled: true},
	{ID: "storage-pvc", ParentID: "storage", Path: "/storage/persistentvolumeclaims", LabelZH: "PVC", LabelEN: "PVC", IconKey: "storage", SortOrder: 51, Enabled: true},
	{ID: "storage-pv", ParentID: "storage", Path: "/storage/persistentvolumes", LabelZH: "PV", LabelEN: "PV", IconKey: "storage", SortOrder: 52, Enabled: true},
	{ID: "storage-classes", ParentID: "storage", Path: "/storage/storageclasses", LabelZH: "StorageClasses", LabelEN: "StorageClasses", IconKey: "storage", SortOrder: 53, Enabled: true},
	{ID: "clusters", Path: "/clusters", LabelZH: "集群", LabelEN: "Clusters", IconKey: "globe", SortOrder: 99, Enabled: true},
	{ID: "platform-manifests", Path: "/manifests", LabelZH: "应用清单", LabelEN: "Application Manifests", IconKey: "code", SortOrder: 100, Enabled: true},
	{ID: "monitoring-workbench", Path: "/monitoring-workbench", LabelZH: "可观测性工作台", LabelEN: "Observability Workbench", IconKey: "gauge", Section: "ops", SortOrder: 60, Enabled: true},
	{ID: "monitoring-workbench-overview", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 61, Enabled: true},
	{ID: "monitoring-workbench-services", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/services", LabelZH: "服务", LabelEN: "Services", IconKey: "server", Section: "observe-signals", SortOrder: 62, Enabled: true},
	{ID: "monitoring-workbench-metrics", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/metrics", LabelZH: "指标", LabelEN: "Metrics", IconKey: "activity", Section: "observe-signals", SortOrder: 63, Enabled: true},
	{ID: "monitoring-workbench-traces", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/traces", LabelZH: "链路", LabelEN: "Traces", IconKey: "link", Section: "observe-signals", SortOrder: 64, Enabled: true},
	{ID: "monitoring-workbench-logs", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/logs", LabelZH: "日志", LabelEN: "Logs", IconKey: "file-clock", Section: "observe-signals", SortOrder: 65, Enabled: true},
	{ID: "monitoring-workbench-dashboards", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/dashboards", LabelZH: "表盘列表", LabelEN: "Dashboard List", IconKey: "activity", Section: "dashboards", SortOrder: 70, Enabled: true},
	{ID: "monitoring-workbench-providers", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/providers", LabelZH: "Provider", LabelEN: "Providers", IconKey: "puzzle", Section: "observe-data", SortOrder: 67, Enabled: true},
	{ID: "monitoring-workbench-log-data-sources", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/log-data-sources", LabelZH: "日志数据源", LabelEN: "Log Data Sources", IconKey: "server", Section: "observe-data", SortOrder: 68, Enabled: true},
	{ID: "monitoring-workbench-integrations", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/integrations", LabelZH: "告警集成", LabelEN: "Alert Integrations", IconKey: "link", Section: "observe-data", SortOrder: 69, Enabled: true},
	{ID: "monitoring-workbench-rules", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/rules", LabelZH: "告警规则", LabelEN: "Alert Rules", IconKey: "siren", Section: "alerting", SortOrder: 71, Enabled: true},
	{ID: "monitoring-workbench-alerts", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/alerts", LabelZH: "活跃告警", LabelEN: "Active Alerts", IconKey: "siren", Section: "alerting", SortOrder: 72, Enabled: true},
	{ID: "monitoring-workbench-notifications", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/notifications", LabelZH: "通知策略", LabelEN: "Notification Policies", IconKey: "bell", Section: "alerting", SortOrder: 73, Enabled: true},
	{ID: "monitoring-workbench-healing", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/healing", LabelZH: "自愈中心", LabelEN: "Healing Center", IconKey: "activity", Section: "alerting", SortOrder: 74, Enabled: true},
	{ID: "monitoring-workbench-oncall", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/oncall", LabelZH: "值班协同", LabelEN: "On-Call Coordination", IconKey: "users", Section: "alerting", SortOrder: 75, Enabled: true},
	{ID: "monitoring-workbench-oncall-settings", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/oncall/settings", LabelZH: "值班设置", LabelEN: "On-Call Settings", IconKey: "settings", Section: "alerting", SortOrder: 75, Enabled: true},
	{ID: "monitoring-workbench-events", ParentID: "monitoring-workbench", Path: "/monitoring-workbench/events", LabelZH: "事件流", LabelEN: "Events", IconKey: "bell", Section: "alerting", SortOrder: 76, Enabled: true},
	{ID: "ai-workbench", Path: "/ai-workbench", LabelZH: "AI工作台", LabelEN: "AI Workbench", IconKey: "bot", Section: "ops", SortOrder: 15, Enabled: true},
	{ID: "ai-workbench-overview", ParentID: "ai-workbench", Path: "/ai-workbench/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 1, Enabled: true},
	{ID: "ai-workbench-chat", ParentID: "ai-workbench", Path: "/ai-workbench/chat", LabelZH: "对话与分析", LabelEN: "Chat & Analysis", IconKey: "bot", Section: "ai-interaction", SortOrder: 10, Enabled: true},
	{ID: "ai-workbench-companion", ParentID: "ai-workbench", Path: "/ai-workbench/companion", LabelZH: "Companion", LabelEN: "Companion", IconKey: "bot", Section: "ai-interaction", SortOrder: 15, Enabled: true},
	{ID: "ai-workbench-knowledge", ParentID: "ai-workbench", Path: "/ai-workbench/knowledge", LabelZH: "Knowledge Center", LabelEN: "Knowledge Center", IconKey: "book", Section: "ai-interaction", SortOrder: 20, Enabled: true},
	{ID: "ai-workbench-knowledge-pipelines", ParentID: "ai-workbench", Path: "/ai-workbench/knowledge-pipelines", LabelZH: "Knowledge Pipelines", LabelEN: "Knowledge Pipelines", IconKey: "book", Section: "ai-interaction", SortOrder: 25, Enabled: true},
	{ID: "ai-workbench-inspection", ParentID: "ai-workbench", Path: "/ai-workbench/inspection", LabelZH: "巡检与自动化", LabelEN: "Inspection & Automation", IconKey: "inspect", Section: "ai-interaction", SortOrder: 30, Enabled: true},
	{ID: "ai-workbench-tasks", ParentID: "ai-workbench", Path: "/ai-workbench/tasks", LabelZH: "目标任务", LabelEN: "Goal Tasks", IconKey: "history", Section: "ai-interaction", SortOrder: 35, Enabled: true},
	{ID: "ai-workbench-agent-runs", ParentID: "ai-workbench", Path: "/ai-workbench/agent-runs", LabelZH: "Agent Runs", LabelEN: "Agent Runs", IconKey: "history", Section: "ai-interaction", SortOrder: 40, Enabled: true},
	{ID: "ai-workbench-evaluations", ParentID: "ai-workbench", Path: "/ai-workbench/evaluations", LabelZH: "Evaluation", LabelEN: "Evaluation", IconKey: "inspect", Section: "ai-interaction", SortOrder: 50, Enabled: true},
	{ID: "ai-workbench-evaluation-lifecycle", ParentID: "ai-workbench", Path: "/ai-workbench/evaluation-lifecycle", LabelZH: "Evaluation Lifecycle", LabelEN: "Evaluation Lifecycle", IconKey: "inspect", Section: "ai-interaction", SortOrder: 55, Enabled: true},
	{ID: "ai-workbench-context", ParentID: "ai-workbench", Path: "/ai-workbench/context", LabelZH: "Context 与 Prompt", LabelEN: "Context & Prompt", IconKey: "inspect", Section: "ai-engineering", SortOrder: 10, Enabled: true},
	{ID: "ai-workbench-memory", ParentID: "ai-workbench", Path: "/ai-workbench/memory", LabelZH: "Memory Policies", LabelEN: "Memory Policies", IconKey: "inspect", Section: "ai-engineering", SortOrder: 15, Enabled: true},
	{ID: "ai-workbench-mcp", ParentID: "ai-workbench", Path: "/ai-workbench/mcp", LabelZH: "MCP", LabelEN: "MCP", IconKey: "link", Section: "ai-engineering", SortOrder: 20, Enabled: true},
	{ID: "ai-workbench-data-sources", ParentID: "ai-workbench", Path: "/ai-workbench/data-sources", LabelZH: "数据源", LabelEN: "Data Sources", IconKey: "server", Section: "ai-engineering", SortOrder: 22, Enabled: true},
	{ID: "ai-workbench-skills", ParentID: "ai-workbench", Path: "/ai-workbench/skills", LabelZH: "Skills", LabelEN: "Skills", IconKey: "wrench", Section: "ai-engineering", SortOrder: 25, Enabled: true},
	{ID: "ai-workbench-tool-settings", ParentID: "ai-workbench", Path: "/ai-workbench/tool-settings", LabelZH: "会话装配", LabelEN: "Session Assembly", IconKey: "settings", Section: "ai-engineering", SortOrder: 28, Enabled: true},
	{ID: "ai-workbench-agent-providers", ParentID: "ai-workbench", Path: "/ai-workbench/agent-providers", LabelZH: "Agent Providers", LabelEN: "Agent Providers", IconKey: "puzzle", Section: "ai-engineering", SortOrder: 30, Enabled: true},
	{ID: "ai-workbench-provider-fleet", ParentID: "ai-workbench", Path: "/ai-workbench/provider-fleet", LabelZH: "Provider Fleet", LabelEN: "Provider Fleet", IconKey: "puzzle", Section: "ai-engineering", SortOrder: 35, Enabled: true},
	{ID: "ai-workbench-environments", ParentID: "ai-workbench", Path: "/ai-workbench/environments", LabelZH: "Agent Environments", LabelEN: "Agent Environments", IconKey: "puzzle", Section: "ai-engineering", SortOrder: 40, Enabled: true},
	{ID: "ai-workbench-model-settings", ParentID: "ai-workbench", Path: "/ai-workbench/model-settings", LabelZH: "默认模型", LabelEN: "Default Model", IconKey: "settings", Section: "ai-model-access", SortOrder: 5, Enabled: true},
	{ID: "ai-gateway-relay", ParentID: "ai-workbench", Path: "/ai-gateway/relay", LabelZH: "模型与路由", LabelEN: "Models & Routes", IconKey: "link", Section: "ai-model-access", SortOrder: 10, Enabled: true},
	{ID: "ai-gateway-clients", ParentID: "ai-workbench", Path: "/ai-gateway/clients", LabelZH: "AI Clients", LabelEN: "AI Clients", IconKey: "link", Section: "ai-model-access", SortOrder: 20, Enabled: true},
	{ID: "ai-gateway-tokens", ParentID: "ai-workbench", Path: "/ai-gateway/tokens", LabelZH: "Tokens", LabelEN: "Tokens", IconKey: "key", Section: "ai-model-access", SortOrder: 30, Enabled: true},
	{ID: "ai-gateway-manifest", ParentID: "ai-workbench", Path: "/ai-gateway/manifest", LabelZH: "Capability Manifest", LabelEN: "Capability Manifest", IconKey: "shield", Section: "ai-governance", SortOrder: 10, Enabled: true},
	{ID: "ai-gateway-governance", ParentID: "ai-workbench", Path: "/ai-gateway/governance", LabelZH: "Policy 与 Approval", LabelEN: "Policy & Approval", IconKey: "shield", Section: "ai-governance", SortOrder: 20, Enabled: true},
	{ID: "ai-gateway-call-logs", ParentID: "ai-workbench", Path: "/ai-gateway/call-logs", LabelZH: "Call Logs", LabelEN: "Call Logs", IconKey: "history", Section: "ai-governance", SortOrder: 30, Enabled: true},
	{ID: "ai-workbench-production-operations", ParentID: "ai-workbench", Path: "/ai-workbench/production-operations", LabelZH: "AI Operations", LabelEN: "AI Operations", IconKey: "gauge", Section: "ai-governance", SortOrder: 40, Enabled: true},
	{ID: "settings-extensions", Path: "/settings/extensions", LabelZH: "扩展", LabelEN: "Extensions", IconKey: "puzzle", Section: "admin", SortOrder: 250, Enabled: true},
	{ID: "settings-extensions-marketplace", ParentID: "settings-extensions", Path: "/plugins/marketplace", LabelZH: "插件市场", LabelEN: "Marketplace", IconKey: "puzzle", Section: "extensions", SortOrder: 10, Enabled: true},
	{ID: "compute-workbench", Path: "/compute", LabelZH: "计算资源工作台", LabelEN: "Compute Workbench", IconKey: "server", SortOrder: 80, Enabled: true},
	{ID: "compute-workbench-overview", ParentID: "compute-workbench", Path: "/compute/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 81, Enabled: true},
	{ID: "virtualization-workbench", ParentID: "compute-workbench", Path: "/compute/virtualization", LabelZH: "虚拟化", LabelEN: "Virtualization", IconKey: "server", Section: "virtualization", SortOrder: 10, Enabled: true},
	{ID: "virtualization-workbench-vms", ParentID: "virtualization-workbench", Path: "/compute/virtualization/vms", LabelZH: "虚拟机", LabelEN: "Virtual Machines", IconKey: "desktop", Section: "virtualization", SortOrder: 12, Enabled: true},
	{ID: "virtualization-workbench-clusters", ParentID: "virtualization-workbench", Path: "/compute/virtualization/clusters", LabelZH: "集群", LabelEN: "Clusters", IconKey: "cluster", Section: "virtualization", SortOrder: 13, Enabled: true},
	{ID: "virtualization-workbench-images", ParentID: "virtualization-workbench", Path: "/compute/virtualization/images", LabelZH: "镜像与模板", LabelEN: "Images & Templates", IconKey: "image", Section: "virtualization", SortOrder: 14, Enabled: true},
	{ID: "virtualization-workbench-storage", ParentID: "virtualization-workbench", Path: "/compute/virtualization/storage", LabelZH: "存储与卷", LabelEN: "Storage & Volumes", IconKey: "storage", Section: "virtualization", SortOrder: 15, Enabled: true},
	{ID: "virtualization-workbench-flavors", ParentID: "virtualization-workbench", Path: "/compute/virtualization/flavors", LabelZH: "规格", LabelEN: "Flavors", IconKey: "flavor", Section: "virtualization", SortOrder: 16, Enabled: true},
	{ID: "docker-workbench", ParentID: "compute-workbench", Path: "/compute/runtimes", LabelZH: "容器运行时", LabelEN: "Container Runtimes", IconKey: "docker", Section: "runtime", SortOrder: 20, Enabled: true},
	{ID: "docker-workbench-hosts", ParentID: "docker-workbench", Path: "/compute/runtimes/hosts", LabelZH: "运行时主机", LabelEN: "Runtime Hosts", IconKey: "server", Section: "runtime", SortOrder: 22, Enabled: true},
	{ID: "docker-workbench-projects", ParentID: "docker-workbench", Path: "/compute/runtimes/projects", LabelZH: "容器管理", LabelEN: "Container Management", IconKey: "docker", Section: "runtime", SortOrder: 23, Enabled: true},
	{ID: "docker-workbench-templates", ParentID: "docker-workbench", Path: "/compute/runtimes/templates", LabelZH: "部署模板", LabelEN: "Deployment Templates", IconKey: "code", Section: "runtime", SortOrder: 24, Enabled: true},
	{ID: "compute-workbench-tasks-operations", ParentID: "compute-workbench", Path: "/compute/tasks/operations", LabelZH: "任务中心", LabelEN: "Task Center", IconKey: "history", SortOrder: 82, Enabled: true},
	{ID: "builds", Path: "/applications", LabelZH: "应用中心", LabelEN: "Application Center", IconKey: "blocks", Section: "delivery", SortOrder: 10, Enabled: true},
	{ID: "delivery-overview", Path: "/delivery/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", Section: "delivery", SortOrder: 15, Enabled: true},
	{ID: "delivery-onboarding", Path: "/delivery/onboarding", LabelZH: "应用接入", LabelEN: "Application Onboarding", IconKey: "code", Section: "delivery", SortOrder: 20, Enabled: false},
	{ID: "delivery-manifest-library", Path: "/delivery/manifests", LabelZH: "应用清单库", LabelEN: "Manifest Library", IconKey: "code", Section: "delivery", SortOrder: 25, Enabled: false},
	{ID: "release-board", Path: "/release-board", LabelZH: "工作流中心", LabelEN: "Workflow Center", IconKey: "activity", Section: "delivery", SortOrder: 30, Enabled: true},
	{ID: "delivery-testing", Path: "/delivery/testing", LabelZH: "测试验证", LabelEN: "Testing & Verification", IconKey: "shield", Section: "delivery", SortOrder: 40, Enabled: true},
	{ID: "delivery-analysis", Path: "/delivery/analysis", LabelZH: "问题分析", LabelEN: "Issue Analysis", IconKey: "inspect", Section: "delivery", SortOrder: 50, Enabled: true},
	{ID: "execution-history", Path: "/execution-history", LabelZH: "执行记录", LabelEN: "Execution History", IconKey: "history", Section: "delivery-records", SortOrder: 5, Enabled: true},
	{ID: "release-bundles", Path: "/delivery/release-bundles", LabelZH: "版本包", LabelEN: "Release Bundles", IconKey: "clipboard-list", Section: "delivery-records", SortOrder: 10, Enabled: true},
	{ID: "releases", Path: "/releases", LabelZH: "发布记录", LabelEN: "Release Records", IconKey: "file-clock", Section: "delivery-records", SortOrder: 40, Enabled: true},
	{ID: "delivery-blueprints", Path: "/delivery/blueprints", LabelZH: "应用接入模板", LabelEN: "Onboarding Templates", IconKey: "puzzle", Section: "delivery-platform", SortOrder: 10, Enabled: true},
	{ID: "build-templates", Path: "/build-templates", LabelZH: "构建模板", LabelEN: "Build Templates", IconKey: "code", Section: "delivery-platform", SortOrder: 20, Enabled: true},
	{ID: "deployment-templates", Path: "/deployment-templates", LabelZH: "部署模板", LabelEN: "Deployment Templates", IconKey: "code", Section: "delivery-platform", SortOrder: 25, Enabled: true},
	{ID: "workflow-templates", Path: "/workflow-templates", LabelZH: "发布流程模板", LabelEN: "Workflow Templates", IconKey: "sync", Section: "delivery-platform", SortOrder: 30, Enabled: true},
	{ID: "delivery-environment-directory", Path: "/delivery/environments", LabelZH: "环境目录", LabelEN: "Environment Directory", IconKey: "cluster", Section: "delivery-platform", SortOrder: 40, Enabled: true},
	{ID: "identity", Path: "/internal-workbench", LabelZH: "内网工作台", LabelEN: "Internal Workbench", IconKey: "shield", Section: "admin", SortOrder: 220, Enabled: true},
	{ID: "identity-overview", ParentID: "identity", Path: "/internal-workbench/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 1, Enabled: true},
	{ID: "identity-software", ParentID: "identity", Path: "/internal-workbench/software", LabelZH: "软件库", LabelEN: "Software Library", IconKey: "blocks", Section: "software", SortOrder: 5, Enabled: true},
	{ID: "network-access-content-transfers", ParentID: "identity", Path: "/network-access/content-transfers", LabelZH: "受管内容传输", LabelEN: "Managed Content Transfers", IconKey: "shield", Section: "endpoint", SortOrder: 20, Enabled: true},
	{ID: "network-access-devices", ParentID: "identity", Path: "/network-access/devices", LabelZH: "终端资产", LabelEN: "Endpoint Assets", IconKey: "desktop", Section: "endpoint", SortOrder: 10, Enabled: true},
	{ID: "network-access-user-admission", ParentID: "identity", Path: "/network-access/user-admission", LabelZH: "用户入网", LabelEN: "User Admission", IconKey: "user", Section: "network", SortOrder: 10, Enabled: true},
	{ID: "network-access-settings", ParentID: "identity", Path: "/network-access/settings", LabelZH: "入网配置", LabelEN: "Admission Configuration", IconKey: "settings", Section: "network", SortOrder: 20, Enabled: true},
	{ID: "network-access-endpoint-onboarding", ParentID: "identity", Path: "/network-access/endpoint-onboarding", LabelZH: "终端入网", LabelEN: "Endpoint Onboarding", IconKey: "desktop", Section: "network", SortOrder: 25, Enabled: true},
	{ID: "network-access-endpoint-response", ParentID: "identity", Path: "/network-access/endpoint-response", LabelZH: "终端联动", LabelEN: "Endpoint Response", IconKey: "activity", Section: "network", SortOrder: 30, Enabled: true},
	{ID: "network-access-infrastructure", ParentID: "identity", Path: "/network-access/infrastructure", LabelZH: "站点与网络", LabelEN: "Sites & Networks", IconKey: "network", Section: "vpn", SortOrder: 10, Enabled: true},
	{ID: "network-access-controls", ParentID: "identity", Path: "/network-access/controls", LabelZH: "访问控制", LabelEN: "Access Control", IconKey: "shield", Section: "vpn", SortOrder: 30, Enabled: true},
	{ID: "network-access-vpn", ParentID: "identity", Path: "/network-access/vpn", LabelZH: "VPN 配置", LabelEN: "VPN Configuration", IconKey: "network", Section: "vpn", SortOrder: 40, Enabled: true},
	{ID: "network-access-monitoring", ParentID: "identity", Path: "/network-access/monitoring", LabelZH: "连接监控", LabelEN: "Connection Monitoring", IconKey: "activity", Section: "vpn", SortOrder: 50, Enabled: true},
	{ID: "network-access-sites", ParentID: "network-access-infrastructure", Path: "/network-access/sites", LabelZH: "站点", LabelEN: "Sites", IconKey: "globe", Section: "vpn", SortOrder: 10, Enabled: true},
	{ID: "network-access-spaces", ParentID: "network-access-infrastructure", Path: "/network-access/spaces", LabelZH: "网络空间", LabelEN: "Network Spaces", IconKey: "network", Section: "vpn", SortOrder: 20, Enabled: true},
	{ID: "network-access-resources", ParentID: "identity", Path: "/network-access/resources", LabelZH: "网络资源", LabelEN: "Network Resources", IconKey: "blocks", Section: "vpn", SortOrder: 20, Enabled: true},
	{ID: "network-access-gateways", ParentID: "network-access-infrastructure", Path: "/network-access/gateways", LabelZH: "网关", LabelEN: "Gateways", IconKey: "network", Section: "vpn", SortOrder: 30, Enabled: true},
	{ID: "network-access-site-profile-bindings", ParentID: "network-access-controls", Path: "/network-access/site-profile-bindings", LabelZH: "接入等级", LabelEN: "Access Levels", IconKey: "shield", Section: "vpn", SortOrder: 30, Enabled: true},
	{ID: "network-access-access-grants", ParentID: "network-access-controls", Path: "/network-access/access-grants", LabelZH: "访问授权", LabelEN: "Access Grants", IconKey: "shield", Section: "vpn", SortOrder: 20, Enabled: true},
	{ID: "network-access-policy", ParentID: "network-access-controls", Path: "/network-access/policy", LabelZH: "策略", LabelEN: "Policies", IconKey: "shield", Section: "vpn", SortOrder: 10, Enabled: true},
	{ID: "network-access-sessions", ParentID: "network-access-monitoring", Path: "/network-access/sessions", LabelZH: "会话", LabelEN: "Sessions", IconKey: "activity", Section: "vpn", SortOrder: 10, Enabled: true},
	{ID: "network-access-enrollments", ParentID: "identity", Path: "/network-access/enrollments", LabelZH: "运行时接入", LabelEN: "Runtime Access", IconKey: "key", Section: "vpn", SortOrder: 60, Enabled: true},
	{ID: "network-access-telemetry", ParentID: "network-access-monitoring", Path: "/network-access/telemetry", LabelZH: "遥测", LabelEN: "Telemetry", IconKey: "gauge", Section: "vpn", SortOrder: 20, Enabled: true},
	{ID: "network-access-vpn-profiles", ParentID: "network-access-vpn", Path: "/network-access/vpn/profiles", LabelZH: "VPN 连接方案", LabelEN: "VPN Profiles", IconKey: "network", Section: "vpn", SortOrder: 10, Enabled: true},
	{ID: "network-access-vpn-selection-policies", ParentID: "network-access-vpn", Path: "/network-access/vpn/selection-policies", LabelZH: "VPN Auto 策略", LabelEN: "VPN Auto Policies", IconKey: "network", Section: "vpn", SortOrder: 20, Enabled: true},
	{ID: "network-access-vpn-dashboard", ParentID: "network-access-monitoring", Path: "/network-access/vpn/dashboard", LabelZH: "VPN 看板", LabelEN: "VPN Dashboard", IconKey: "network", Section: "vpn", SortOrder: 30, Enabled: true},
	{ID: "network-access-mihomo-profiles", ParentID: "identity", Path: "/network-access/mihomo-profiles", LabelZH: "代理隧道", LabelEN: "Proxy Tunnels", IconKey: "link", Section: "proxy", SortOrder: 10, Enabled: true},
	{ID: "network-access-proxy-instances", ParentID: "identity", Path: "/network-access/proxy-instances", LabelZH: "代理实例", LabelEN: "Proxy Instances", IconKey: "server", Section: "proxy", SortOrder: 15, Enabled: true},
	{ID: "network-access-proxy-overview", ParentID: "identity", Path: "/network-access/proxy-overview", LabelZH: "流量概览", LabelEN: "Traffic Overview", IconKey: "gauge", Section: "proxy", SortOrder: 20, Enabled: true},
	{ID: "network-access-proxy-connections", ParentID: "identity", Path: "/network-access/proxy-connections", LabelZH: "活动连接", LabelEN: "Active Connections", IconKey: "link", Section: "proxy", SortOrder: 30, Enabled: true},
	{ID: "identity-applications", ParentID: "identity", Path: "/identity/applications", LabelZH: "应用目录", LabelEN: "Applications", IconKey: "blocks", Section: "provider", SortOrder: 10, Enabled: true},
	{ID: "identity-app-hosting", ParentID: "identity", Path: "/internal-workbench/app-hosting", LabelZH: "应用托管", LabelEN: "App Hosting", IconKey: "globe", Section: "provider", SortOrder: 15, Enabled: true},
	{ID: "identity-providers", ParentID: "identity", Path: "/identity/providers", LabelZH: "认证接入", LabelEN: "Authentication", IconKey: "shield", Section: "provider", SortOrder: 20, Enabled: true},
	{ID: "identity-outposts", ParentID: "identity", Path: "/identity/outposts", LabelZH: "接入节点", LabelEN: "Access Nodes", IconKey: "radio-tower", Section: "provider", SortOrder: 30, Enabled: true},
	{ID: "identity-login-records", ParentID: "identity", Path: "/identity/login-records", LabelZH: "登录记录", LabelEN: "Login Records", IconKey: "file-clock", Section: "provider", SortOrder: 40, Enabled: true},
	{ID: "system", Path: "/system", LabelZH: "系统", LabelEN: "System", IconKey: "panels-top-left", Section: "admin", SortOrder: 227, Enabled: true},
	{ID: "announcements", ParentID: "system", Path: "/system/announcements", LabelZH: "通知公告", LabelEN: "Announcements", IconKey: "megaphone", Section: "operations", SortOrder: 30, Enabled: true},
	{ID: "access-users", Path: "/access/users", LabelZH: "用户", LabelEN: "Users", IconKey: "user", Section: "users", SortOrder: 10, Enabled: true},
	{ID: "access-roles", Path: "/access/roles", LabelZH: "角色", LabelEN: "Roles", IconKey: "shield", Section: "users", SortOrder: 20, Enabled: true},
	{ID: "access-teams", Path: "/access/teams", LabelZH: "组织", LabelEN: "Organizations", IconKey: "users", Section: "users", SortOrder: 30, Enabled: true},
	{ID: "access-policies", Path: "/access/policies", LabelZH: "策略", LabelEN: "Policies", IconKey: "shield", Section: "users", SortOrder: 40, Enabled: true},
	{ID: "access-directory-sync", Path: "/access/directory-sync", LabelZH: "目录同步", LabelEN: "Directory Sync", IconKey: "sync", Section: "users", SortOrder: 50, Enabled: true},
	{ID: "menus", ParentID: "system", Path: "/system/menus", LabelZH: "菜单管理", LabelEN: "Menu Management", IconKey: "menu-square", Section: "users", SortOrder: 50, Enabled: true},
	{ID: "system-online-users", ParentID: "system", Path: "/system/online-users", LabelZH: "在线用户", LabelEN: "Online Users", IconKey: "users", Section: "operations", SortOrder: 40, Enabled: true},
	{ID: "operations", ParentID: "system", Path: "/system/operations", LabelZH: "操作日志", LabelEN: "Operation Logs", IconKey: "clipboard-list", Section: "operations", SortOrder: 50, Enabled: true},
	{ID: "audit", ParentID: "system", Path: "/system/audit", LabelZH: "审计日志", LabelEN: "Audit Logs", IconKey: "file-clock", Section: "operations", SortOrder: 60, Enabled: true},
	{ID: "registries", Path: "/registries", LabelZH: "镜像仓库", LabelEN: "Registry Connections", IconKey: "storage", Section: "delivery-platform", SortOrder: 70, Enabled: true},
	{ID: "settings", Path: "/settings", LabelZH: "设置中心", LabelEN: "Settings Center", IconKey: "cog", Section: "admin", SortOrder: 260, Enabled: true},
	{ID: "settings-overview", ParentID: "settings", Path: "/settings/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 1, Enabled: true},
	{ID: "settings-login", ParentID: "settings", Path: "/settings/login", LabelZH: "登录设置", LabelEN: "Login Settings", IconKey: "shield", Section: "users", SortOrder: 60, Enabled: true},
	{ID: "settings-source-control", ParentID: "settings", Path: "/settings/source-control", LabelZH: "代码源", LabelEN: "Source Control", IconKey: "code", Section: "integrations", SortOrder: 10, Enabled: true},
	{ID: "settings-secrets", ParentID: "settings", Path: "/settings/secrets", LabelZH: "Secret Store", LabelEN: "Secret Store", IconKey: "key", Section: "integrations", SortOrder: 20, Enabled: true},
	{ID: "settings-branding", ParentID: "settings", Path: "/settings/branding", LabelZH: "品牌设置", LabelEN: "Branding Settings", IconKey: "palette", Section: "extensions", SortOrder: 10, Enabled: true},
	{ID: "settings-backup", ParentID: "settings", Path: "/settings/backup", LabelZH: "备份与恢复", LabelEN: "Backup and Restore", IconKey: "settings", Section: "operations", SortOrder: 90, Enabled: true},
	{ID: "settings-runtime-configuration", ParentID: "settings", Path: "/settings/runtime-configuration", LabelZH: "运行时配置", LabelEN: "Runtime Configuration", IconKey: "settings", Section: "operations", SortOrder: 80, Enabled: true},
}

func defaultMenuSeeds() []menuSeed {
	return append([]menuSeed(nil), builtinMenuSeeds...)
}

func obsoleteMenuIDsForCleanup() []string {
	return []string{
		"network-access",
		"identity-software-storage",
		"assistant-root-cause",
		"assistant-performance",
		"assistant-chat",
		"assistant-inspection",
		"network-gateways",
		"network-http-routes",
		"observability",
		"monitoring",
		"rules",
		"alerts",
		"notifications",
		"healing",
		"oncall",
		"assistant",
		"assistant-workbench",
		"assistant-operations",
		"assistant-tools",
		"ai-workbench-gateway",
		"ai-gateway",
		"ai-gateway-overview",
		"plugins",
		"plugins-marketplace",
		"plugins-installed",
		"extension-center",
		"extensions-marketplace",
		"extensions-installed",
		"extensions-capabilities",
		"settings-extensions-capabilities",
		"settings-system-integrations",
		"settings-runtime-config",
		"docker-workbench-services",
		"docker-workbench-ports",
		"virtualization-workbench-overview",
		"docker-workbench-overview",
		"events",
		"business-lines",
		"delivery-environments",
		"application-environments",
		"application-management",
		"execution-tasks",
		"workflows",
		"delivery-workflows",
		"delivery-batches",
		"compute-workbench-tasks",
		"compute-workbench-tasks-all",
		"compute-workbench-access",
		"virtualization-workbench-operations",
		"virtualization-workbench-sync",
		"docker-workbench-operations",
		"compute-workbench-tasks-sync",
		"compute-workbench-tasks-build",
		"monitoring-workbench-alerting",
		"monitoring-workbench-explore",
		"identity-audit",
		"identity-sessions",
		"access",
		"account-profile",
		"settings-about",
	}
}

func validateMenuSeeds(items []menuSeed) error {
	ids := make(map[string]struct{}, len(items))
	for _, item := range items {
		if _, exists := ids[item.ID]; exists {
			return fmt.Errorf("duplicate menu seed id %q", item.ID)
		}
		ids[item.ID] = struct{}{}
	}
	for _, item := range items {
		if !appmenu.HasPermissionRule(item.ID) {
			return fmt.Errorf("menu seed %q has no permission visibility rule", item.ID)
		}
		if item.ParentID == "" {
			continue
		}
		if _, exists := ids[item.ParentID]; !exists {
			return fmt.Errorf("menu seed %q references missing parent %q", item.ID, item.ParentID)
		}
	}
	return nil
}

func seedMenus(ctx context.Context, db *gorm.DB, modules cfgpkg.ModulesConfig) error {
	_ = modules
	now := time.Now().UTC()
	items := defaultMenuSeeds()
	if err := validateMenuSeeds(items); err != nil {
		return err
	}
	if err := upsertMenusAfterDeprecatedCleanup(ctx, db, items, obsoleteMenuIDsForCleanup(), now); err != nil {
		return err
	}
	menuIDs := make([]string, 0, len(items))
	for _, item := range items {
		menuIDs = append(menuIDs, item.ID)
	}
	return db.WithContext(ctx).Exec(`DELETE FROM menu_role_bindings WHERE menu_id IN ?`, menuIDs).Error
}

func upsertMenusAfterDeprecatedCleanup(ctx context.Context, db *gorm.DB, items []menuSeed, deprecatedIDs []string, now time.Time) error {
	// Deprecated IDs may still own paths reused by their replacements, so they
	// must be removed before the unique menus.path constraint is evaluated.
	if err := cleanupDeprecatedMenus(ctx, db, deprecatedIDs); err != nil {
		return err
	}
	return upsertMenus(ctx, db, items, now)
}

func cleanupDeprecatedMenus(ctx context.Context, db *gorm.DB, deprecatedIDs []string) error {
	if len(deprecatedIDs) == 0 {
		return nil
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menu_role_bindings WHERE menu_id IN ?`, deprecatedIDs).Error; err != nil {
		return err
	}
	return db.WithContext(ctx).Exec(`DELETE FROM menus WHERE id IN ?`, deprecatedIDs).Error
}

func syncBuiltinMenuSeedUpgrades(ctx context.Context, db *gorm.DB) error {
	now := time.Now().UTC()
	if err := syncPlatformMenuSeedUpgrades(ctx, db, now); err != nil {
		return err
	}
	if err := syncAccessMenuSeedUpgrades(ctx, db, now); err != nil {
		return err
	}
	if err := syncComputeMenuSeedUpgrades(ctx, db, now); err != nil {
		return err
	}
	if err := syncMonitoringMenuSeedUpgrades(ctx, db, now); err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`
		UPDATE menus
		SET path = ?, updated_at = ?
		WHERE id = ? AND path = ?
	`, "/internal-workbench/overview", now, "identity-overview", "/identity/overview").Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`
		UPDATE menus
		SET path = ?, updated_at = ?
		WHERE id = ? AND path = ?
	`, "/internal-workbench", now, "identity", "/identity").Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`
		UPDATE menus
		SET label_zh = ?, label_en = ?, section = ?, updated_at = ?
		WHERE id = ? AND label_zh = ? AND label_en = ? AND section = ?
	`, "终端资产", "Endpoint Assets", "endpoint", now, "network-access-devices", "设备", "Devices", "network").Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`
		UPDATE menus
		SET label_zh = ?, label_en = ?, updated_at = ?
		WHERE id = ? AND label_zh = ? AND label_en = ?
	`, "网络设备", "Network Devices", now, "network-access-nas-bindings", "NAS 接入点", "NAS Access Points").Error; err != nil {
		return err
	}
	if err := syncNetworkAccessMenuSeedUpgrades(ctx, db, now); err != nil {
		return err
	}
	if err := syncNetworkAccessNavigationGroups(ctx, db, now); err != nil {
		return err
	}

	labelUpdates := []struct {
		id      string
		oldZH   string
		oldEN   string
		labelZH string
		labelEN string
	}{
		{id: "identity", oldZH: "身份", oldEN: "Identity", labelZH: "内网工作台", labelEN: "Internal Workbench"},
		{id: "operations", oldZH: "操作", oldEN: "Operations", labelZH: "操作日志", labelEN: "Operation Logs"},
		{id: "audit", oldZH: "审计", oldEN: "Audit", labelZH: "审计日志", labelEN: "Audit Logs"},
		{id: "settings-login", oldZH: "登陆设置", oldEN: "Login Settings", labelZH: "登录设置", labelEN: "Login Settings"},
		{id: "access-teams", oldZH: "用户组", oldEN: "User Groups", labelZH: "组织", labelEN: "Organizations"},
		{id: "docker-workbench-projects", oldZH: "Compose 项目", oldEN: "Compose Projects", labelZH: "容器管理", labelEN: "Container Management"},
		{id: "monitoring-workbench-dashboards", oldZH: "仪表盘", oldEN: "Dashboards", labelZH: "表盘列表", labelEN: "Dashboard List"},
	}
	for _, item := range labelUpdates {
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET label_zh = ?,
				label_en = ?,
				updated_at = ?
			WHERE id = ? AND label_zh = ? AND label_en = ?
		`, item.labelZH, item.labelEN, now, item.id, item.oldZH, item.oldEN).Error; err != nil {
			return err
		}
	}

	deliveryItems := []struct {
		id         string
		section    string
		sortOrder  int
		labelZH    string
		labelEN    string
		oldZH      string
		oldEN      string
		oldIconKey string
		iconKey    string
	}{
		{id: "builds", section: "delivery", sortOrder: 10, labelZH: "应用中心", labelEN: "Application Center", oldZH: "应用中心", oldEN: "Applications", oldIconKey: "blocks", iconKey: "blocks"},
		{id: "delivery-overview", section: "delivery", sortOrder: 15, labelZH: "总览", labelEN: "Overview", oldZH: "总览", oldEN: "Overview", oldIconKey: "gauge", iconKey: "gauge"},
		{id: "delivery-onboarding", section: "delivery", sortOrder: 20, labelZH: "应用接入", labelEN: "Application Onboarding", oldZH: "应用接入", oldEN: "Application Onboarding", oldIconKey: "code", iconKey: "code"},
		{id: "release-board", section: "delivery", sortOrder: 30, labelZH: "工作流中心", labelEN: "Workflow Center", oldZH: "发布看板", oldEN: "Release Board", oldIconKey: "activity", iconKey: "activity"},
		{id: "release-board", section: "delivery", sortOrder: 30, labelZH: "工作流中心", labelEN: "Workflow Center", oldZH: "构建发布", oldEN: "Build & Release", oldIconKey: "activity", iconKey: "activity"},
		{id: "delivery-testing", section: "delivery", sortOrder: 40, labelZH: "测试验证", labelEN: "Testing & Verification", oldZH: "测试验证", oldEN: "Testing & Verification", oldIconKey: "shield", iconKey: "shield"},
		{id: "delivery-analysis", section: "delivery", sortOrder: 50, labelZH: "问题分析", labelEN: "Issue Analysis", oldZH: "问题分析", oldEN: "Issue Analysis", oldIconKey: "activity", iconKey: "inspect"},
		{id: "release-bundles", section: "delivery-records", sortOrder: 10, labelZH: "版本包", labelEN: "Release Bundles", oldZH: "版本包", oldEN: "Release Bundles", oldIconKey: "blocks", iconKey: "clipboard-list"},
		{id: "releases", section: "delivery-records", sortOrder: 40, labelZH: "发布记录", labelEN: "Release Records", oldZH: "发布", oldEN: "Releases", oldIconKey: "activity", iconKey: "file-clock"},
		{id: "delivery-blueprints", section: "delivery-platform", sortOrder: 10, labelZH: "应用接入模板", labelEN: "Onboarding Templates", oldZH: "交付蓝图", oldEN: "Delivery Blueprints", oldIconKey: "code", iconKey: "puzzle"},
		{id: "build-templates", section: "delivery-platform", sortOrder: 20, labelZH: "构建模板", labelEN: "Build Templates", oldZH: "构建模板", oldEN: "Build Templates", oldIconKey: "code", iconKey: "code"},
		{id: "workflow-templates", section: "delivery-platform", sortOrder: 30, labelZH: "发布流程模板", labelEN: "Workflow Templates", oldZH: "发布流程模板", oldEN: "Workflow Templates", oldIconKey: "activity", iconKey: "sync"},
		{id: "delivery-environment-directory", section: "delivery-platform", sortOrder: 40, labelZH: "环境目录", labelEN: "Environment Directory", oldZH: "环境目录", oldEN: "Environment Directory", oldIconKey: "blocks", iconKey: "cluster"},
		{id: "registries", section: "delivery-platform", sortOrder: 70, labelZH: "镜像仓库", labelEN: "Registry Connections", oldZH: "镜像仓库", oldEN: "Registry Connections", oldIconKey: "menu-square", iconKey: "storage"},
	}
	for _, item := range deliveryItems {
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET section = ?,
				sort_order = ?,
				label_zh = CASE WHEN label_zh = ? THEN ? ELSE label_zh END,
				label_en = CASE WHEN label_en = ? THEN ? ELSE label_en END,
				icon_key = CASE WHEN icon_key = ? THEN ? ELSE icon_key END,
				updated_at = ?
			WHERE id = ? AND section IN ('deliver', 'delivery', 'delivery-records', 'delivery-platform')
		`, item.section, item.sortOrder, item.oldZH, item.labelZH, item.oldEN, item.labelEN, item.oldIconKey, item.iconKey, now, item.id).Error; err != nil {
			return err
		}
	}
	if err := syncAIWorkbenchMenuSeedUpgrades(ctx, db, now); err != nil {
		return err
	}
	if err := syncGatewayMenuSeedUpgrades(ctx, db, now); err != nil {
		return err
	}
	return nil
}

//nolint:dupl // Tests retain independent expected migration data to catch accidental changes to historical seed values.
func syncNetworkAccessMenuSeedUpgrades(ctx context.Context, db *gorm.DB, now time.Time) error {
	items := []struct {
		id         string
		parent     string
		path       string
		labelZH    string
		labelEN    string
		icon       string
		section    string
		sort       int
		newParent  string
		newSection string
		newSort    int
		enabled    bool
	}{
		{id: "network-access-wifi", parent: "identity", path: "/network-access/wifi", labelZH: "Wi-Fi 入网", labelEN: "Wi-Fi Access", icon: "wifi", section: "network", sort: 22, newParent: "identity", newSection: "network", newSort: 22, enabled: false},
		{id: "network-access-wired", parent: "identity", path: "/network-access/wired", labelZH: "有线入网", labelEN: "Wired Access", icon: "network", section: "network", sort: 24, newParent: "identity", newSection: "network", newSort: 24, enabled: false},
		{id: "network-access-radius-services", parent: "identity", path: "/network-access/radius-services", labelZH: "RADIUS 服务", labelEN: "RADIUS Services", icon: "key", section: "network", sort: 32, newParent: "identity", newSection: "network", newSort: 32, enabled: false},
		{id: "network-access-radius-services", parent: "network-access-settings", path: "/network-access/radius-services", labelZH: "RADIUS 服务", labelEN: "RADIUS Services", icon: "key", section: "network", sort: 10, newParent: "network-access-settings", newSection: "network", newSort: 10, enabled: false},
		{id: "network-access-ssids", parent: "network-access-settings", path: "/network-access/ssids", labelZH: "SSID", labelEN: "SSIDs", icon: "wifi", section: "network", sort: 20, newParent: "network-access-settings", newSection: "network", newSort: 20, enabled: false},
		{id: "network-access-nas-bindings", parent: "identity", path: "/network-access/nas-bindings", labelZH: "网络设备", labelEN: "Network Devices", icon: "radio-tower", section: "network", sort: 30, newParent: "identity", newSection: "network", newSort: 30, enabled: false},
		{id: "network-access-nas-bindings", parent: "network-access-settings", path: "/network-access/nas-bindings", labelZH: "网络设备", labelEN: "Network Devices", icon: "radio-tower", section: "network", sort: 30, newParent: "network-access-settings", newSection: "network", newSort: 30, enabled: false},
		{id: "network-access-sites", parent: "identity", path: "/network-access/sites", labelZH: "站点", labelEN: "Sites", icon: "globe", section: "network", sort: 20, newParent: "identity", newSection: "vpn", newSort: 10, enabled: true},
		{id: "network-access-sites", parent: "identity", path: "/network-access/sites", labelZH: "站点", labelEN: "Sites", icon: "globe", section: "network", sort: 30, newParent: "identity", newSection: "vpn", newSort: 10, enabled: true},
		{id: "network-access-spaces", parent: "identity", path: "/network-access/spaces", labelZH: "网络空间", labelEN: "Network Spaces", icon: "network", section: "vpn", sort: 10, newParent: "identity", newSection: "vpn", newSort: 20, enabled: true},
		{id: "network-access-resources", parent: "identity", path: "/network-access/resources", labelZH: "资源", labelEN: "Resources", icon: "blocks", section: "vpn", sort: 20, newParent: "identity", newSection: "vpn", newSort: 30, enabled: true},
		{id: "network-access-gateways", parent: "identity", path: "/network-access/gateways", labelZH: "网关", labelEN: "Gateways", icon: "network", section: "vpn", sort: 30, newParent: "identity", newSection: "vpn", newSort: 40, enabled: true},
		{id: "network-access-site-profile-bindings", parent: "identity", path: "/network-access/site-profile-bindings", labelZH: "接入等级", labelEN: "Access Levels", icon: "shield", section: "network", sort: 40, newParent: "identity", newSection: "vpn", newSort: 50, enabled: true},
		{id: "network-access-access-grants", parent: "identity", path: "/network-access/access-grants", labelZH: "访问授权", labelEN: "Access Grants", icon: "shield", section: "vpn", sort: 50, newParent: "identity", newSection: "vpn", newSort: 60, enabled: true},
		{id: "network-access-policy", parent: "identity", path: "/network-access/policy", labelZH: "策略", labelEN: "Policies", icon: "shield", section: "vpn", sort: 60, newParent: "identity", newSection: "vpn", newSort: 70, enabled: true},
		{id: "network-access-sessions", parent: "identity", path: "/network-access/sessions", labelZH: "会话", labelEN: "Sessions", icon: "activity", section: "network", sort: 50, newParent: "identity", newSection: "vpn", newSort: 80, enabled: true},
		{id: "network-access-enrollments", parent: "identity", path: "/network-access/enrollments", labelZH: "运行时注册", labelEN: "Runtime Enrollment", icon: "key", section: "vpn", sort: 40, newParent: "identity", newSection: "vpn", newSort: 90, enabled: true},
		{id: "network-access-telemetry", parent: "identity", path: "/network-access/telemetry", labelZH: "遥测", labelEN: "Telemetry", icon: "gauge", section: "network", sort: 60, newParent: "identity", newSection: "vpn", newSort: 100, enabled: true},
	}
	for _, item := range items {
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET parent_id = ?, section = ?, sort_order = ?, enabled = ?, updated_at = ?
			WHERE id = ? AND parent_id = ? AND path = ? AND label_zh = ? AND label_en = ?
				AND icon_key = ? AND section = ? AND sort_order = ? AND enabled = TRUE
		`, item.newParent, item.newSection, item.newSort, item.enabled, now, item.id, item.parent, item.path, item.labelZH, item.labelEN, item.icon, item.section, item.sort).Error; err != nil {
			return err
		}
	}
	return nil
}

// Only update the original built-in ordering; preserve administrator customizations.
func syncNetworkClassMenuSeedUpgrades(ctx context.Context, db *gorm.DB, now time.Time) error {
	oldSorts := map[string]int{
		"network-ingressclasses":                 54,
		"network-gateway-api-gatewayclasses":     43,
		"network-gateway-api-gateways":           44,
		"network-gateway-api-httproutes":         45,
		"network-gateway-api-backendtlspolicies": 46,
		"network-gateway-api-grpcroutes":         47,
		"network-gateway-api-referencegrants":    48,
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range defaultMenuSeeds() {
			oldSort, ok := oldSorts[item.ID]
			if !ok {
				continue
			}
			if err := tx.Exec(`UPDATE menus SET sort_order = ?, updated_at = ?
    WHERE id = ? AND parent_id = ? AND path = ? AND sort_order = ?`,
				item.SortOrder, now, item.ID, item.ParentID, item.Path, oldSort).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func syncPlatformMenuSeedUpgrades(ctx context.Context, db *gorm.DB, now time.Time) error {
	for _, item := range []struct{ id, previous, current string }{
		{"cluster-resources-namespaces", "server", "blocks"},
		{"helm", "puzzle", "boxes"},
		{"helm-releases", "puzzle", "boxes"},
		{"helm-charts", "puzzle", "boxes"},
		{"storage", "waves", "storage"},
		{"storage-pvc", "waves", "storage"},
		{"storage-pv", "waves", "storage"},
		{"storage-classes", "waves", "storage"},
	} {
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus SET icon_key = ?, updated_at = ?
			WHERE id = ? AND icon_key = ?
		`, item.current, now, item.id, item.previous).Error; err != nil {
			return err
		}
	}
	return db.WithContext(ctx).Exec(`
		UPDATE menus
		SET sort_order = ?, updated_at = ?
		WHERE id = ? AND sort_order = ?
	`, 100, now, "platform-manifests", 15).Error
}

func syncMonitoringMenuSeedUpgrades(ctx context.Context, db *gorm.DB, now time.Time) error {
	for _, item := range defaultMenuSeeds() {
		if !isMonitoringMenuSeed(item) {
			continue
		}
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET label_zh = CASE WHEN label_zh = '监控工作台' THEN ? ELSE label_zh END,
				label_en = CASE WHEN label_en = 'Monitoring Workbench' THEN ? ELSE label_en END,
				section = ?,
				updated_at = ?
			WHERE id = ? AND path = ? AND section IN ('', 'ops', 'logging', 'observe-signals', 'observe-data', 'dashboards', 'alerting')
		`, item.LabelZH, item.LabelEN, item.Section, now, item.ID, item.Path).Error; err != nil {
			return err
		}
	}
	return nil
}

func syncAIWorkbenchMenuSeedUpgrades(ctx context.Context, db *gorm.DB, now time.Time) error {
	for _, item := range defaultMenuSeeds() {
		if !isAIMenuSeed(item) && !isAIGatewayMenuSeed(item) {
			continue
		}
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET parent_id = ?,
				label_zh = ?,
				label_en = ?,
				icon_key = ?,
				section = ?,
				sort_order = ?,
				updated_at = ?
			WHERE id = ? AND path = ?
		`, nullableMenu(item.ParentID), item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, now, item.ID, item.Path).Error; err != nil {
			return err
		}
	}
	return nil
}

func syncComputeMenuSeedUpgrades(ctx context.Context, db *gorm.DB, now time.Time) error {
	for _, item := range defaultMenuSeeds() {
		switch {
		case isVirtualizationMenuSeed(item) || isDockerMenuSeed(item):
			if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET parent_id = ?, path = ?, label_zh = ?, label_en = ?, icon_key = ?, section = ?, sort_order = ?, updated_at = ?
			WHERE id = ? AND (path LIKE '/virtualization%' OR path LIKE '/docker%')
		`, nullableMenu(item.ParentID), item.Path, item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, now, item.ID).Error; err != nil {
				return err
			}
		case strings.HasPrefix(item.ID, "compute-workbench-tasks-"):
			if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET parent_id = ?, path = ?, label_zh = ?, label_en = ?, icon_key = ?, section = ?, sort_order = ?, enabled = ?, updated_at = ?
			WHERE id = ?
		`, nullableMenu(item.ParentID), item.Path, item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, item.Enabled, now, item.ID).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func syncAccessMenuSeedUpgrades(ctx context.Context, db *gorm.DB, now time.Time) error {
	accessItems := []struct {
		id        string
		iconKey   string
		sortOrder int
	}{
		{id: "access-users", iconKey: "user", sortOrder: 226},
		{id: "access-roles", iconKey: "shield", sortOrder: 227},
		{id: "access-teams", iconKey: "users", sortOrder: 228},
		{id: "access-policies", iconKey: "shield", sortOrder: 229},
		{id: "access-directory-sync", iconKey: "sync", sortOrder: 230},
	}
	for _, item := range accessItems {
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET parent_id = NULL,
				icon_key = CASE WHEN icon_key = 'shield' THEN ? ELSE icon_key END,
				sort_order = ?,
				updated_at = ?
			WHERE id = ? AND parent_id = 'access'
		`, item.iconKey, item.sortOrder, now, item.id).Error; err != nil {
			return err
		}
	}

	settingsItems := []struct {
		id        string
		section   string
		sortOrder int
	}{
		{id: "identity-overview", section: "", sortOrder: 1},
		{id: "settings-overview", section: "", sortOrder: 1},
		{id: "identity-applications", section: "provider", sortOrder: 10},
		{id: "identity-providers", section: "provider", sortOrder: 20},
		{id: "identity-outposts", section: "provider", sortOrder: 30},
		{id: "settings-source-control", section: "integrations", sortOrder: 10},
		{id: "settings-secrets", section: "integrations", sortOrder: 20},
		{id: "access-users", section: "users", sortOrder: 10},
		{id: "access-roles", section: "users", sortOrder: 20},
		{id: "access-teams", section: "users", sortOrder: 30},
		{id: "access-policies", section: "users", sortOrder: 40},
		{id: "access-directory-sync", section: "users", sortOrder: 50},
		{id: "menus", section: "users", sortOrder: 60},
		{id: "settings-login", section: "users", sortOrder: 60},
		{id: "announcements", section: "operations", sortOrder: 30},
		{id: "system-online-users", section: "operations", sortOrder: 40},
		{id: "operations", section: "operations", sortOrder: 50},
		{id: "audit", section: "operations", sortOrder: 60},
		{id: "settings-branding", section: "extensions", sortOrder: 10},
		{id: "settings-runtime-configuration", section: "operations", sortOrder: 80},
		{id: "settings-backup", section: "operations", sortOrder: 90},
	}
	for _, item := range settingsItems {
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET section = ?,
				sort_order = ?,
				updated_at = ?
			WHERE id = ?
		`, item.section, item.sortOrder, now, item.id).Error; err != nil {
			return err
		}
	}
	return nil
}

func syncGatewayMenuSeedUpgrades(ctx context.Context, db *gorm.DB, now time.Time) error {
	gatewayItems := []struct {
		id        string
		path      string
		sortOrder int
	}{
		{id: "network-gateway-api-gatewayclasses", path: "/network/gateway-api/gatewayclasses", sortOrder: 43},
		{id: "network-gateway-api-gateways", path: "/network/gateway-api/gateways", sortOrder: 44},
		{id: "network-gateway-api-httproutes", path: "/network/gateway-api/httproutes", sortOrder: 45},
		{id: "network-gateway-api-backendtlspolicies", path: "/network/gateway-api/backendtlspolicies", sortOrder: 46},
		{id: "network-gateway-api-grpcroutes", path: "/network/gateway-api/grpcroutes", sortOrder: 47},
		{id: "network-gateway-api-referencegrants", path: "/network/gateway-api/referencegrants", sortOrder: 48},
	}
	for _, item := range gatewayItems {
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET parent_id = 'network',
				path = ?,
				sort_order = ?,
				updated_at = ?
			WHERE id = ? AND (parent_id = 'network-gateway-api' OR parent_id = 'network' OR parent_id IS NULL)
		`, item.path, item.sortOrder, now, item.id).Error; err != nil {
			return err
		}
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menu_role_bindings WHERE menu_id = 'network-gateway-api'`).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menus WHERE id = 'network-gateway-api'`).Error; err != nil {
		return err
	}
	return nil
}

func nullableMenu(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func filterSeedMenusByModules(items []menuSeed, modules cfgpkg.ModulesConfig) []menuSeed {
	filtered := make([]menuSeed, 0, len(items))
	for _, item := range items {
		switch {
		case !modules.Security.Enabled && isSecurityMenuSeed(item):
			continue
		case !modules.Delivery.Enabled && isDeliveryMenuSeed(item):
			continue
		case !modules.Monitoring.Enabled && isMonitoringMenuSeed(item):
			continue
		case !modules.AI.Enabled && !modules.AIGateway.Enabled && isAIWorkbenchSharedMenuSeed(item):
			continue
		case !modules.AI.Enabled && isAIFeatureMenuSeed(item):
			continue
		case !modules.AIGateway.Enabled && isAIGatewayMenuSeed(item):
			continue
		case !modules.Virtualization.Enabled && !modules.Docker.Enabled && isComputeMenuSeed(item):
			continue
		case !modules.Virtualization.Enabled && isVirtualizationMenuSeed(item):
			continue
		case !modules.Docker.Enabled && isDockerMenuSeed(item):
			continue
		default:
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func deleteDisabledModuleMenus(ctx context.Context, db *gorm.DB, items []menuSeed, modules cfgpkg.ModulesConfig) error {
	menuIDs := disabledModuleMenuIDs(items, modules)
	if len(menuIDs) == 0 {
		return nil
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menu_role_bindings WHERE menu_id IN ?`, menuIDs).Error; err != nil {
		return err
	}
	return db.WithContext(ctx).Exec(`DELETE FROM menus WHERE id IN ?`, menuIDs).Error
}

func disabledModuleMenuIDs(items []menuSeed, modules cfgpkg.ModulesConfig) []string {
	menuIDs := make([]string, 0)
	for _, item := range items {
		switch {
		case !modules.Security.Enabled && isSecurityMenuSeed(item):
			menuIDs = append(menuIDs, item.ID)
		case !modules.Delivery.Enabled && isDeliveryMenuSeed(item):
			menuIDs = append(menuIDs, item.ID)
		case !modules.Monitoring.Enabled && isMonitoringMenuSeed(item):
			menuIDs = append(menuIDs, item.ID)
		case !modules.AI.Enabled && !modules.AIGateway.Enabled && isAIWorkbenchSharedMenuSeed(item):
			menuIDs = append(menuIDs, item.ID)
		case !modules.AI.Enabled && isAIFeatureMenuSeed(item):
			menuIDs = append(menuIDs, item.ID)
		case !modules.AIGateway.Enabled && isAIGatewayMenuSeed(item):
			menuIDs = append(menuIDs, item.ID)
		case !modules.Virtualization.Enabled && !modules.Docker.Enabled && isComputeMenuSeed(item):
			menuIDs = append(menuIDs, item.ID)
		case !modules.Virtualization.Enabled && isVirtualizationMenuSeed(item):
			menuIDs = append(menuIDs, item.ID)
		case !modules.Docker.Enabled && isDockerMenuSeed(item):
			menuIDs = append(menuIDs, item.ID)
		}
	}
	return menuIDs
}

func isDeliveryMenuSeed(item menuSeed) bool {
	return strings.HasPrefix(item.Path, "/applications") ||
		strings.HasPrefix(item.Path, "/delivery/overview") ||
		strings.HasPrefix(item.Path, "/delivery/workflows") ||
		strings.HasPrefix(item.Path, "/delivery/batches") ||
		strings.HasPrefix(item.Path, "/application-environments") ||
		strings.HasPrefix(item.Path, "/build-templates") ||
		strings.HasPrefix(item.Path, "/deployment-templates") ||
		strings.HasPrefix(item.Path, "/delivery/onboarding") ||
		strings.HasPrefix(item.Path, "/delivery/manifests") ||
		strings.HasPrefix(item.Path, "/delivery/testing") ||
		strings.HasPrefix(item.Path, "/delivery/analysis") ||
		strings.HasPrefix(item.Path, "/delivery/blueprints") ||
		strings.HasPrefix(item.Path, "/delivery/environments") ||
		strings.HasPrefix(item.Path, "/delivery/release-bundles") ||
		strings.HasPrefix(item.Path, "/workflow-templates") ||
		strings.HasPrefix(item.Path, "/release-board") ||
		strings.HasPrefix(item.Path, "/execution-history") ||
		strings.HasPrefix(item.Path, "/releases") ||
		strings.HasPrefix(item.Path, "/registries")
}

func isSecurityMenuSeed(item menuSeed) bool {
	return item.ID == "identity" || item.ParentID == "identity" ||
		strings.HasPrefix(item.Path, "/identity") ||
		strings.HasPrefix(item.Path, "/internal-workbench") ||
		strings.HasPrefix(item.Path, "/network-access")
}

func isMonitoringMenuSeed(item menuSeed) bool {
	return item.ID == "monitoring-workbench" ||
		strings.HasPrefix(item.Path, "/monitoring-workbench")
}

func isAIMenuSeed(item menuSeed) bool {
	return isAIWorkbenchSharedMenuSeed(item) || isAIFeatureMenuSeed(item)
}

func isAIWorkbenchSharedMenuSeed(item menuSeed) bool {
	return item.ID == "ai-workbench" || item.ID == "ai-workbench-overview"
}

func isAIFeatureMenuSeed(item menuSeed) bool {
	return strings.HasPrefix(item.Path, "/ai-workbench") && !isAIWorkbenchSharedMenuSeed(item)
}

func isAIGatewayMenuSeed(item menuSeed) bool {
	return strings.HasPrefix(item.Path, "/ai-gateway")
}

func isVirtualizationMenuSeed(item menuSeed) bool {
	return item.ID == "virtualization-workbench" || strings.HasPrefix(item.ID, "virtualization-workbench-")
}

func isDockerMenuSeed(item menuSeed) bool {
	return item.ID == "docker-workbench" || strings.HasPrefix(item.ID, "docker-workbench-")
}

func isComputeMenuSeed(item menuSeed) bool {
	return item.ID == "compute-workbench" || strings.HasPrefix(item.ID, "compute-workbench-")
}

func upsertMenus(ctx context.Context, db *gorm.DB, items []menuSeed, now time.Time) error {
	if len(items) == 0 {
		return nil
	}
	var builder strings.Builder
	args := make([]any, 0, len(items)*11)
	builder.WriteString(`
		INSERT INTO menus (id, parent_id, path, label_zh, label_en, icon_key, section, sort_order, enabled, created_at, updated_at)
		VALUES
	`)
	for index, item := range items {
		if index > 0 {
			builder.WriteString(",")
		}
		builder.WriteString(" (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")
		args = append(args, item.ID, nullableMenu(item.ParentID), item.Path, item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, item.Enabled, now, now)
	}
	builder.WriteString(`
		ON CONFLICT (id) DO NOTHING
	`)
	return db.WithContext(ctx).Exec(builder.String(), args...).Error
}
