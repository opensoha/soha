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
	{ID: "resource-comparison", Path: "/resource-comparison", LabelZH: "差异对比", LabelEN: "Resource Comparison", IconKey: "panels-top-left", SortOrder: 23, Enabled: true},

	{ID: "home-workbench", Path: "/portal", LabelZH: "首页", LabelEN: "Home", IconKey: "home", SortOrder: 1, Enabled: true},
	{ID: "asset-workbench", Path: "/assets", LabelZH: "资产工作台", LabelEN: "Assets", IconKey: "boxes", SortOrder: 55, Enabled: true},
	{ID: "asset-overview", ParentID: "asset-workbench", Path: "/assets/overview", LabelZH: "资产总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 1, Enabled: true},
	{ID: "asset-fixed", ParentID: "asset-workbench", Path: "/assets/fixed", LabelZH: "固定资产", LabelEN: "Fixed Assets", IconKey: "boxes", Section: "asset-ledger", SortOrder: 10, Enabled: true},
	{ID: "asset-it", ParentID: "asset-workbench", Path: "/assets/it", LabelZH: "IT 终端", LabelEN: "IT Endpoints", IconKey: "desktop", Section: "asset-ledger", SortOrder: 20, Enabled: true},
	{ID: "asset-leased", ParentID: "asset-workbench", Path: "/assets/leased", LabelZH: "租赁资产", LabelEN: "Leased Assets", IconKey: "file-clock", Section: "asset-ledger", SortOrder: 30, Enabled: true},
	{ID: "asset-consumables", ParentID: "asset-workbench", Path: "/assets/consumables", LabelZH: "耗材库存", LabelEN: "Consumables", IconKey: "blocks", Section: "asset-ledger", SortOrder: 40, Enabled: true},
	{ID: "asset-discovery", ParentID: "asset-workbench", Path: "/assets/discovery", LabelZH: "终端发现池", LabelEN: "Discovery Pool", IconKey: "radio-tower", Section: "asset-ledger", SortOrder: 50, Enabled: true},
	{ID: "asset-requests", ParentID: "asset-workbench", Path: "/assets/requests", LabelZH: "领用与流转", LabelEN: "Requests & Signoff", IconKey: "clipboard-list", Section: "asset-operations", SortOrder: 10, Enabled: true},
	{ID: "asset-audits", ParentID: "asset-workbench", Path: "/assets/audits", LabelZH: "资产盘点", LabelEN: "Audits", IconKey: "inspect", Section: "asset-operations", SortOrder: 20, Enabled: true},
	{ID: "asset-contracts", ParentID: "asset-workbench", Path: "/assets/contracts", LabelZH: "合同台账", LabelEN: "Contracts", IconKey: "file-clock", Section: "asset-contracts", SortOrder: 10, Enabled: true},
	{ID: "asset-lease-waste", ParentID: "asset-workbench", Path: "/assets/lease-waste", LabelZH: "闲置租赁分析", LabelEN: "Lease Waste", IconKey: "activity", Section: "asset-contracts", SortOrder: 20, Enabled: true},
	{ID: "asset-master-data", ParentID: "asset-workbench", Path: "/assets/master-data", LabelZH: "分类与位置", LabelEN: "Categories & Locations", IconKey: "panels-top-left", Section: "asset-settings", SortOrder: 10, Enabled: true},
	{ID: "asset-labels", ParentID: "asset-workbench", Path: "/assets/labels", LabelZH: "标签与预编码库", LabelEN: "Label Stock", IconKey: "key", Section: "asset-settings", SortOrder: 20, Enabled: true},
	{ID: "asset-settings", ParentID: "asset-workbench", Path: "/assets/settings", LabelZH: "协同与审批", LabelEN: "Collaboration & Rules", IconKey: "settings", Section: "asset-settings", SortOrder: 30, Enabled: true},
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
	{ID: "ai-workbench-chat", ParentID: "ai-workbench", Path: "/ai-workbench/chat", LabelZH: "Chat", LabelEN: "Chat", IconKey: "bot", Section: "ai-interaction", SortOrder: 10, Enabled: true},
	{ID: "ai-workbench-knowledge", ParentID: "ai-workbench", Path: "/ai-workbench/knowledge", LabelZH: "知识库", LabelEN: "Knowledge Base", IconKey: "book", Section: "ai-interaction", SortOrder: 20, Enabled: true},
	{ID: "ai-workbench-inspection", ParentID: "ai-workbench", Path: "/ai-workbench/inspection", LabelZH: "智能巡检", LabelEN: "Smart Inspection", IconKey: "inspect", Section: "ai-interaction", SortOrder: 30, Enabled: true},
	{ID: "ai-workbench-tasks", ParentID: "ai-workbench", Path: "/ai-workbench/tasks", LabelZH: "任务中心", LabelEN: "Task Center", IconKey: "history", Section: "ai-interaction", SortOrder: 40, Enabled: true},
	{ID: "ai-workbench-evaluations", ParentID: "ai-workbench", Path: "/ai-workbench/evaluations", LabelZH: "评测中心", LabelEN: "Evaluation Center", IconKey: "inspect", Section: "ai-interaction", SortOrder: 50, Enabled: true},
	{ID: "ai-workbench-mcp", ParentID: "ai-workbench", Path: "/ai-workbench/mcp", LabelZH: "能力中心", LabelEN: "Capabilities", IconKey: "wrench", Section: "ai-engineering", SortOrder: 10, Enabled: true},
	{ID: "ai-workbench-tool-settings", ParentID: "ai-workbench", Path: "/ai-workbench/tool-settings", LabelZH: "会话记忆", LabelEN: "Session Memory", IconKey: "settings", Section: "ai-engineering", SortOrder: 20, Enabled: true},
	{ID: "ai-workbench-agent-providers", ParentID: "ai-workbench", Path: "/ai-workbench/agent-providers", LabelZH: "Agent 运行时", LabelEN: "Agent Runtime", IconKey: "puzzle", Section: "ai-engineering", SortOrder: 30, Enabled: true},
	{ID: "ai-workbench-companion", ParentID: "ai-workbench", Path: "/ai-workbench/companion", LabelZH: "桌面伴侣", LabelEN: "Desktop Companion", IconKey: "bot", Section: "ai-engineering", SortOrder: 40, Enabled: true},
	{ID: "ai-gateway-relay", ParentID: "ai-workbench", Path: "/ai-gateway/relay", LabelZH: "模型管理", LabelEN: "Models", IconKey: "link", Section: "ai-model-access", SortOrder: 10, Enabled: true},
	{ID: "ai-gateway-governance", ParentID: "ai-workbench", Path: "/ai-gateway/governance", LabelZH: "治理策略", LabelEN: "Governance Policies", IconKey: "shield", Section: "ai-governance", SortOrder: 10, Enabled: true},
	{ID: "ai-gateway-call-logs", ParentID: "ai-workbench", Path: "/ai-gateway/call-logs", LabelZH: "调用日志", LabelEN: "Call Logs", IconKey: "history", Section: "ai-governance", SortOrder: 20, Enabled: true},
	{ID: "ai-workbench-work-governance", ParentID: "ai-workbench", Path: "/ai-workbench/work-governance", LabelZH: "Soha Work 运营", LabelEN: "Soha Work Ops", IconKey: "desktop", Section: "ai-governance", SortOrder: 30, Enabled: true},
	{ID: "settings-extensions", Path: "/settings/extensions", LabelZH: "扩展", LabelEN: "Extensions", IconKey: "puzzle", Section: "admin", SortOrder: 250, Enabled: true},
	{ID: "settings-extensions-marketplace", ParentID: "settings-extensions", Path: "/plugins/marketplace", LabelZH: "插件市场", LabelEN: "Marketplace", IconKey: "puzzle", Section: "extensions", SortOrder: 10, Enabled: true},
	{ID: "compute-workbench", Path: "/compute", LabelZH: "计算资源工作台", LabelEN: "Compute Workbench", IconKey: "server", SortOrder: 80, Enabled: true},
	{ID: "compute-workbench-overview", ParentID: "compute-workbench", Path: "/compute/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 81, Enabled: true},
	{ID: "virtualization-workbench", ParentID: "compute-workbench", Path: "/compute/virtualization", LabelZH: "虚拟化", LabelEN: "Virtualization", IconKey: "server", Section: "virtualization", SortOrder: 10, Enabled: true},
	{ID: "virtualization-workbench-vms", ParentID: "virtualization-workbench", Path: "/compute/virtualization/vms", LabelZH: "虚拟机", LabelEN: "Virtual Machines", IconKey: "desktop", Section: "virtualization", SortOrder: 12, Enabled: true},
	{ID: "virtualization-workbench-clusters", ParentID: "virtualization-workbench", Path: "/compute/virtualization/clusters", LabelZH: "虚拟化平台", LabelEN: "Hypervisors", IconKey: "cluster", Section: "virtualization", SortOrder: 13, Enabled: true},
	{ID: "virtualization-workbench-images", ParentID: "virtualization-workbench", Path: "/compute/virtualization/images", LabelZH: "系统镜像", LabelEN: "VM Images", IconKey: "image", Section: "virtualization", SortOrder: 14, Enabled: true},
	{ID: "virtualization-workbench-storage", ParentID: "virtualization-workbench", Path: "/compute/virtualization/storage", LabelZH: "虚拟化存储", LabelEN: "VM Storage", IconKey: "storage", Section: "virtualization", SortOrder: 15, Enabled: true},
	{ID: "virtualization-workbench-flavors", ParentID: "virtualization-workbench", Path: "/compute/virtualization/flavors", LabelZH: "实例规格", LabelEN: "VM Flavors", IconKey: "flavor", Section: "virtualization", SortOrder: 16, Enabled: true},
	{ID: "docker-workbench", ParentID: "compute-workbench", Path: "/compute/runtimes", LabelZH: "Docker", LabelEN: "Docker", IconKey: "docker", Section: "runtime", SortOrder: 20, Enabled: true},
	{ID: "docker-workbench-hosts", ParentID: "docker-workbench", Path: "/compute/runtimes/hosts", LabelZH: "Docker 主机", LabelEN: "Docker Hosts", IconKey: "server", Section: "runtime", SortOrder: 22, Enabled: true},
	{ID: "docker-workbench-projects", ParentID: "docker-workbench", Path: "/compute/runtimes/projects", LabelZH: "Docker 容器", LabelEN: "Docker Containers", IconKey: "docker", Section: "runtime", SortOrder: 23, Enabled: true},
	{ID: "delivery-overview", Path: "/delivery/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", Section: "", SortOrder: 0, Enabled: true},
	{ID: "delivery-applications", Path: "/applications", LabelZH: "应用中心", LabelEN: "Application Center", IconKey: "blocks", Section: "delivery", SortOrder: 10, Enabled: true},
	{ID: "delivery-workflows", Path: "/delivery/workflows", LabelZH: "工作流", LabelEN: "Workflows", IconKey: "activity", Section: "delivery", SortOrder: 20, Enabled: true},
	{ID: "delivery-batches", Path: "/delivery/batches", LabelZH: "交付批次", LabelEN: "Delivery Batches", IconKey: "history", Section: "delivery", SortOrder: 30, Enabled: true},
	{ID: "delivery-execution-tasks", Path: "/delivery/execution-tasks", LabelZH: "执行队列", LabelEN: "Execution Queue", IconKey: "file-clock", Section: "delivery", SortOrder: 40, Enabled: true},
	{ID: "delivery-analysis", Path: "/delivery/analysis", LabelZH: "问题分析", LabelEN: "Issue Analysis", IconKey: "inspect", Section: "delivery", SortOrder: 50, Enabled: true},
	{ID: "delivery-test-plans", Path: "/delivery/test-plans", LabelZH: "测试计划", LabelEN: "Test Plans", IconKey: "clipboard-list", Section: "delivery-quality-artifacts", SortOrder: 10, Enabled: true},
	{ID: "delivery-test-runs", Path: "/delivery/test-runs", LabelZH: "测试记录", LabelEN: "Test Runs", IconKey: "radio-tower", Section: "delivery-quality-artifacts", SortOrder: 20, Enabled: true},
	{ID: "delivery-quality-gates", Path: "/delivery/quality-gates", LabelZH: "质量门禁", LabelEN: "Quality Gates", IconKey: "shield", Section: "delivery-quality-artifacts", SortOrder: 30, Enabled: true},
	{ID: "delivery-release-bundles", Path: "/delivery/release-bundles", LabelZH: "版本包", LabelEN: "Release Bundles", IconKey: "boxes", Section: "delivery-quality-artifacts", SortOrder: 40, Enabled: true},
	{ID: "delivery-artifacts", Path: "/delivery/artifacts", LabelZH: "制品清单", LabelEN: "Artifacts", IconKey: "image", Section: "delivery-quality-artifacts", SortOrder: 50, Enabled: true},
	{ID: "delivery-channels", Path: "/delivery/channels", LabelZH: "渠道分发", LabelEN: "Channels", IconKey: "megaphone", Section: "delivery-quality-artifacts", SortOrder: 60, Enabled: true},
	{ID: "delivery-blueprints", Path: "/delivery/blueprints", LabelZH: "应用蓝图", LabelEN: "Blueprints", IconKey: "puzzle", Section: "delivery-templates", SortOrder: 10, Enabled: true},
	{ID: "delivery-deployment-templates", Path: "/delivery/deployment-templates", LabelZH: "部署模板", LabelEN: "Deployment Templates", IconKey: "panels-top-left", Section: "delivery-templates", SortOrder: 20, Enabled: true},
	{ID: "delivery-build-templates", Path: "/delivery/build-templates", LabelZH: "构建模板", LabelEN: "Build Templates", IconKey: "code", Section: "delivery-templates", SortOrder: 30, Enabled: true},
	{ID: "delivery-workflow-templates", Path: "/delivery/workflow-templates", LabelZH: "流程模板", LabelEN: "Workflow Templates", IconKey: "sync", Section: "delivery-templates", SortOrder: 40, Enabled: true},
	{ID: "delivery-environments", Path: "/delivery/environments", LabelZH: "环境目录", LabelEN: "Environments", IconKey: "cluster", Section: "delivery-platform", SortOrder: 10, Enabled: true},
	{ID: "delivery-registries", Path: "/delivery/registries", LabelZH: "镜像仓库", LabelEN: "Registries", IconKey: "storage", Section: "delivery-platform", SortOrder: 20, Enabled: true},
	{ID: "delivery-runners", Path: "/delivery/runners", LabelZH: "运行器池", LabelEN: "Runner Pools", IconKey: "server", Section: "delivery-platform", SortOrder: 30, Enabled: true},
	{ID: "delivery-signing-keys", Path: "/delivery/signing-keys", LabelZH: "验签密钥", LabelEN: "Signing Keys", IconKey: "key", Section: "delivery-platform", SortOrder: 40, Enabled: true},
	{ID: "identity", Path: "/internal-workbench", LabelZH: "内网工作台", LabelEN: "Internal Workbench", IconKey: "shield", Section: "admin", SortOrder: 220, Enabled: true},
	{ID: "identity-overview", ParentID: "identity", Path: "/internal-workbench/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 1, Enabled: true},
	{ID: "identity-software", ParentID: "identity", Path: "/internal-workbench/software", LabelZH: "软件库", LabelEN: "Software Library", IconKey: "blocks", Section: "software", SortOrder: 5, Enabled: true},
	{ID: "network-access-content-transfers", ParentID: "identity", Path: "/network-access/content-transfers", LabelZH: "受管内容传输", LabelEN: "Managed Content Transfers", IconKey: "shield", Section: "endpoint", SortOrder: 20, Enabled: true},
	{ID: "network-access-devices", ParentID: "identity", Path: "/network-access/devices", LabelZH: "终端资产", LabelEN: "Endpoint Assets", IconKey: "desktop", Section: "endpoint", SortOrder: 10, Enabled: true},
	{ID: "network-access-user-admission", ParentID: "identity", Path: "/network-access/user-admission", LabelZH: "用户入网", LabelEN: "User Admission", IconKey: "user", Section: "network", SortOrder: 10, Enabled: true},
	{ID: "network-access-settings", ParentID: "identity", Path: "/network-access/settings", LabelZH: "入网配置", LabelEN: "Admission Configuration", IconKey: "settings", Section: "network", SortOrder: 20, Enabled: true},
	{ID: "network-access-endpoint-onboarding", ParentID: "identity", Path: "/network-access/endpoint-onboarding", LabelZH: "终端入网", LabelEN: "Endpoint Onboarding", IconKey: "desktop", Section: "network", SortOrder: 25, Enabled: true},
	{ID: "network-access-endpoint-response", ParentID: "identity", Path: "/network-access/endpoint-response", LabelZH: "终端联动", LabelEN: "Endpoint Response", IconKey: "activity", Section: "network", SortOrder: 30, Enabled: true},
	{ID: "network-access-infrastructure", ParentID: "identity", Path: "/network-access/infrastructure", LabelZH: "网络站点", LabelEN: "Network Sites", IconKey: "network", Section: "vpn", SortOrder: 10, Enabled: true},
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
	{ID: "settings", Path: "/settings", LabelZH: "设置中心", LabelEN: "Settings Center", IconKey: "cog", Section: "admin", SortOrder: 260, Enabled: true},
	{ID: "settings-overview", ParentID: "settings", Path: "/settings/overview", LabelZH: "总览", LabelEN: "Overview", IconKey: "gauge", SortOrder: 1, Enabled: true},
	{ID: "settings-login", ParentID: "settings", Path: "/settings/login", LabelZH: "登录设置", LabelEN: "Login Settings", IconKey: "shield", Section: "users", SortOrder: 60, Enabled: true},
	{ID: "settings-service-accounts", ParentID: "settings", Path: "/settings/service-accounts", LabelZH: "服务账号", LabelEN: "Service Accounts", IconKey: "key", Section: "operations", SortOrder: 65, Enabled: true},
	{ID: "settings-personal-tokens", ParentID: "settings", Path: "/settings/personal-tokens", LabelZH: "个人密钥管理", LabelEN: "Personal Tokens", IconKey: "key", Section: "operations", SortOrder: 70, Enabled: true},
	{ID: "settings-source-control", ParentID: "settings", Path: "/settings/source-control", LabelZH: "代码源", LabelEN: "Source Control", IconKey: "code", Section: "integrations", SortOrder: 10, Enabled: true},
	{ID: "settings-secrets", ParentID: "settings", Path: "/settings/secrets", LabelZH: "Secret Store", LabelEN: "Secret Store", IconKey: "key", Section: "integrations", SortOrder: 20, Enabled: true},
	{ID: "settings-backup", ParentID: "settings", Path: "/settings/backup", LabelZH: "数据备份", LabelEN: "Data Backup", IconKey: "settings", Section: "operations", SortOrder: 90, Enabled: true},
	{ID: "settings-runtime-configuration", ParentID: "settings", Path: "/settings/runtime-configuration", LabelZH: "运行时配置", LabelEN: "Runtime Configuration", IconKey: "settings", Section: "operations", SortOrder: 80, Enabled: true},
}

func defaultMenuSeeds() []menuSeed {
	return append([]menuSeed(nil), builtinMenuSeeds...)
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
	if err := upsertMenus(ctx, db, items, now); err != nil {
		return err
	}
	if err := reconcileConsolidatedAIMenus(ctx, db, items, now); err != nil {
		return err
	}
	if err := reconcileConsolidatedDeliveryMenus(ctx, db, items, now); err != nil {
		return err
	}
	if err := reconcileConsolidatedAssetMenus(ctx, db, items, now); err != nil {
		return err
	}
	if err := reconcileRetiredSettingsMenus(ctx, db); err != nil {
		return err
	}
	menuIDs := make([]string, 0, len(items))
	for _, item := range items {
		menuIDs = append(menuIDs, item.ID)
	}
	return db.WithContext(ctx).Exec(`DELETE FROM menu_role_bindings WHERE menu_id IN ?`, menuIDs).Error
}

var retiredDeliveryWorkbenchMenuIDs = []string{
	"builds",
	"release-board",
	"delivery-testing",
	"execution-history",
	"release-bundles",
	"delivery-templates",
	"delivery-infrastructure",
	"delivery-onboarding",
	"delivery-manifest-library",
	"releases",
	"build-templates",
	"deployment-templates",
	"workflow-templates",
	"delivery-environment-directory",
	"registries",
	"execution-tasks",
	"workflows",
	"application-environments",
}

var canonicalDeliveryWorkbenchMenuIDs = map[string]struct{}{
	"delivery-overview":             {},
	"delivery-applications":         {},
	"delivery-workflows":            {},
	"delivery-batches":              {},
	"delivery-execution-tasks":      {},
	"delivery-analysis":             {},
	"delivery-test-plans":           {},
	"delivery-test-runs":            {},
	"delivery-quality-gates":        {},
	"delivery-release-bundles":      {},
	"delivery-artifacts":            {},
	"delivery-channels":             {},
	"delivery-blueprints":           {},
	"delivery-deployment-templates": {},
	"delivery-build-templates":      {},
	"delivery-workflow-templates":   {},
	"delivery-environments":         {},
	"delivery-registries":           {},
	"delivery-runners":              {},
	"delivery-signing-keys":         {},
}

var retiredAssetWorkbenchMenuIDs = []string{
	"asset-items",
}

var retiredSettingsMenuIDs = []string{
	"settings-branding",
}

const retiredBrandingSettingKey = "branding.console"

func reconcileRetiredSettingsMenus(ctx context.Context, db *gorm.DB) error {
	if err := db.WithContext(ctx).Exec(`DELETE FROM menu_role_bindings WHERE menu_id IN ?`, retiredSettingsMenuIDs).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menus WHERE id IN ?`, retiredSettingsMenuIDs).Error; err != nil {
		return err
	}
	return db.WithContext(ctx).Exec(`DELETE FROM app_settings WHERE setting_key = ?`, retiredBrandingSettingKey).Error
}

var canonicalAssetWorkbenchMenuIDs = map[string]struct{}{
	"asset-workbench":   {},
	"asset-overview":    {},
	"asset-fixed":       {},
	"asset-it":          {},
	"asset-leased":      {},
	"asset-consumables": {},
	"asset-discovery":   {},
	"asset-requests":    {},
	"asset-audits":      {},
	"asset-contracts":   {},
	"asset-lease-waste": {},
	"asset-master-data": {},
	"asset-labels":      {},
	"asset-settings":    {},
}

func reconcileConsolidatedAssetMenus(ctx context.Context, db *gorm.DB, items []menuSeed, now time.Time) error {
	if err := db.WithContext(ctx).Exec(
		`UPDATE menus SET parent_id = ?, updated_at = ? WHERE parent_id IN ? AND id NOT IN ?`,
		"asset-workbench", now, retiredAssetWorkbenchMenuIDs, retiredAssetWorkbenchMenuIDs,
	).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menu_role_bindings WHERE menu_id IN ?`, retiredAssetWorkbenchMenuIDs).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menus WHERE id IN ?`, retiredAssetWorkbenchMenuIDs).Error; err != nil {
		return err
	}
	for _, item := range items {
		if _, ok := canonicalAssetWorkbenchMenuIDs[item.ID]; !ok {
			continue
		}
		if err := db.WithContext(ctx).Exec(`
			INSERT INTO menus (id, parent_id, path, label_zh, label_en, icon_key, section, sort_order, enabled, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET
				parent_id = EXCLUDED.parent_id,
				path = EXCLUDED.path,
				label_zh = EXCLUDED.label_zh,
				label_en = EXCLUDED.label_en,
				icon_key = EXCLUDED.icon_key,
				section = EXCLUDED.section,
				sort_order = EXCLUDED.sort_order,
				enabled = EXCLUDED.enabled,
				updated_at = EXCLUDED.updated_at
		`, item.ID, nullableMenu(item.ParentID), item.Path, item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, item.Enabled, now, now).Error; err != nil {
			return err
		}
	}
	return nil
}

func reconcileConsolidatedDeliveryMenus(ctx context.Context, db *gorm.DB, items []menuSeed, now time.Time) error {
	// Detach any custom child menus under retired parent IDs before deleting the retired rows
	// so PostgreSQL's ON DELETE CASCADE on menus.parent_id never drops custom subtrees.
	if err := db.WithContext(ctx).Exec(
		`UPDATE menus SET parent_id = NULL, updated_at = ? WHERE parent_id IN ? AND id NOT IN ?`,
		now, retiredDeliveryWorkbenchMenuIDs, retiredDeliveryWorkbenchMenuIDs,
	).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menu_role_bindings WHERE menu_id IN ?`, retiredDeliveryWorkbenchMenuIDs).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menus WHERE id IN ?`, retiredDeliveryWorkbenchMenuIDs).Error; err != nil {
		return err
	}
	for _, item := range items {
		if _, ok := canonicalDeliveryWorkbenchMenuIDs[item.ID]; !ok {
			continue
		}
		if err := db.WithContext(ctx).Exec(`
			INSERT INTO menus (id, parent_id, path, label_zh, label_en, icon_key, section, sort_order, enabled, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET
				parent_id = EXCLUDED.parent_id,
				path = EXCLUDED.path,
				label_zh = EXCLUDED.label_zh,
				label_en = EXCLUDED.label_en,
				icon_key = EXCLUDED.icon_key,
				section = EXCLUDED.section,
				sort_order = EXCLUDED.sort_order,
				enabled = EXCLUDED.enabled,
				updated_at = EXCLUDED.updated_at
		`, item.ID, nullableMenu(item.ParentID), item.Path, item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, item.Enabled, now, now).Error; err != nil {
			return err
		}
	}
	return nil
}

var retiredAIWorkbenchMenuIDs = []string{
	"ai-workbench-knowledge-pipelines",
	"ai-workbench-agent-runs",
	"ai-workbench-evaluation-lifecycle",
	"ai-workbench-context",
	"ai-workbench-memory",
	"ai-workbench-data-sources",
	"ai-workbench-skills",
	"ai-workbench-provider-fleet",
	"ai-workbench-environments",
	"ai-workbench-model-settings",
	"ai-gateway-clients",
	"ai-gateway-tokens",
	"ai-gateway-manifest",
	"ai-workbench-production-operations",
}

func reconcileConsolidatedAIMenus(ctx context.Context, db *gorm.DB, items []menuSeed, now time.Time) error {
	// Reparent any custom child menus under retired parent IDs before deleting the retired rows
	// so PostgreSQL's ON DELETE CASCADE on menus.parent_id never drops custom subtrees.
	if err := db.WithContext(ctx).Exec(
		`UPDATE menus SET parent_id = ?, updated_at = ? WHERE parent_id IN ? AND id NOT IN ?`,
		"ai-workbench", now, retiredAIWorkbenchMenuIDs, retiredAIWorkbenchMenuIDs,
	).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menu_role_bindings WHERE menu_id IN ?`, retiredAIWorkbenchMenuIDs).Error; err != nil {
		return err
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM menus WHERE id IN ?`, retiredAIWorkbenchMenuIDs).Error; err != nil {
		return err
	}
	reconciledMenuIDs := map[string]struct{}{
		"ai-workbench-chat":                {},
		"ai-workbench-tasks":               {},
		"ai-workbench-knowledge":           {},
		"ai-workbench-evaluation":          {},
		"ai-workbench-tools":               {},
		"ai-workbench-agent-providers":     {},
		"ai-gateway-relay":                 {},
		"ai-gateway-governance":            {},
		"ai-gateway-call-logs":             {},
		"settings-service-accounts":        {},
		"settings-personal-tokens":         {},
		"settings-backup":                  {},
		"virtualization-workbench-images":  {},
		"virtualization-workbench-storage": {},
		"network-access-infrastructure":    {},
	}
	for _, item := range items {
		if _, ok := reconciledMenuIDs[item.ID]; !ok {
			continue
		}
		if err := db.WithContext(ctx).Exec(`
			UPDATE menus
			SET label_zh = ?, label_en = ?, icon_key = ?, section = ?, sort_order = ?, updated_at = ?
			WHERE id = ?
		`, item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, now, item.ID).Error; err != nil {
			return err
		}
	}
	return nil
}

func nullableMenu(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func isSeedMenuDisabled(item menuSeed, modules cfgpkg.ModulesConfig) bool {
	rules := []struct {
		disabled bool
		match    func(menuSeed) bool
	}{
		{!modules.Security.Enabled, isSecurityMenuSeed},
		{!modules.Asset.Enabled && !modules.CMDB.Enabled, isAssetMenuSeed},
		{!modules.Delivery.Enabled, isDeliveryMenuSeed},
		{!modules.Monitoring.Enabled, isMonitoringMenuSeed},
		{!modules.AI.Enabled && !modules.AIGateway.Enabled, isAIWorkbenchSharedMenuSeed},
		{!modules.AI.Enabled, isAIFeatureMenuSeed},
		{!modules.AIGateway.Enabled, isAIGatewayMenuSeed},
		{!modules.Virtualization.Enabled && !modules.Docker.Enabled, isComputeMenuSeed},
		{!modules.Virtualization.Enabled, isVirtualizationMenuSeed},
		{!modules.Docker.Enabled, isDockerMenuSeed},
	}
	for _, rule := range rules {
		if rule.disabled && rule.match(item) {
			return true
		}
	}
	return false
}

func filterSeedMenusByModules(items []menuSeed, modules cfgpkg.ModulesConfig) []menuSeed {
	filtered := make([]menuSeed, 0, len(items))
	for _, item := range items {
		if !isSeedMenuDisabled(item, modules) {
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
		if isSeedMenuDisabled(item, modules) {
			menuIDs = append(menuIDs, item.ID)
		}
	}
	return menuIDs
}

var deliveryMenuSeedPrefixes = []string{
	"/applications",
	"/delivery",
}

func isDeliveryMenuSeed(item menuSeed) bool {
	for _, prefix := range deliveryMenuSeedPrefixes {
		if strings.HasPrefix(item.Path, prefix) {
			return true
		}
	}
	return false
}

func isSecurityMenuSeed(item menuSeed) bool {
	return item.ID == "identity" || item.ParentID == "identity" ||
		strings.HasPrefix(item.Path, "/identity") ||
		strings.HasPrefix(item.Path, "/internal-workbench") ||
		strings.HasPrefix(item.Path, "/network-access")
}

func isAssetMenuSeed(item menuSeed) bool {
	return item.ID == "asset-workbench" || item.ParentID == "asset-workbench" ||
		strings.HasPrefix(item.Path, "/assets")
}

func isMonitoringMenuSeed(item menuSeed) bool {
	return item.ID == "monitoring-workbench" ||
		strings.HasPrefix(item.Path, "/monitoring-workbench")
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
		ON CONFLICT DO NOTHING
	`)
	return db.WithContext(ctx).Exec(builder.String(), args...).Error
}
