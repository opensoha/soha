package resource

import (
	"fmt"
	"strconv"
)

type monitoringDefinition struct {
	key, label, unit, query, ageQuery string
	perCPU                            bool
	linuxOnly                         bool
}

func monitoringClusterMatcher(label, value string) string {
	if label == "" {
		return ""
	}
	return label + "=" + strconv.Quote(value)
}

func monitoringSelector(name, matcher, extra string) string {
	if matcher == "" {
		if extra == "" {
			return name
		}
		return name + "{" + extra + "}"
	}
	if extra != "" {
		matcher += "," + extra
	}
	return name + "{" + matcher + "}"
}

func nodeMetricsDefinitions(clusterValue, clusterLabel string) []monitoringDefinition {
	matcher := monitoringClusterMatcher(clusterLabel, clusterValue)
	clusterDimension := ""
	if clusterLabel != "" {
		clusterDimension = "," + clusterLabel
	}
	selector := func(name, extra string) string {
		return monitoringSelector(name, matcher, extra)
	}
	cpu := selector("node_cpu_seconds_total", `mode="idle"`)
	memoryTotal := selector("node_memory_MemTotal_bytes", "")
	memoryAvailable := selector("node_memory_MemAvailable_bytes", "")
	conntrackEntries := selector("node_nf_conntrack_entries", "")
	conntrackLimit := selector("node_nf_conntrack_entries_limit", "")
	tcpEstablished := selector("node_netstat_Tcp_CurrEstab", "")
	podsBound := fmt.Sprintf(
		`sum by (node%s) (max by (namespace,pod,uid,node%s) (%s) * on(namespace,pod,uid%s) group_left() max by(namespace,pod,uid%s) (%s == 1))`,
		clusterDimension, clusterDimension, selector("kube_pod_info", `uid!="",node!=""`),
		clusterDimension, clusterDimension, selector("kube_pod_status_phase", `uid!="",phase!~"Succeeded|Failed"`),
	)
	return []monitoringDefinition{
		{key: "host.cpu.used", label: "主机非空闲 CPU", unit: "cores", query: "1-rate(" + cpu + "[5m])", ageQuery: "time()-timestamp(" + cpu + ")", perCPU: true},
		{key: "host.memory.used", label: "主机内存已用（total - available）", unit: "bytes", query: memoryTotal + "-" + memoryAvailable, ageQuery: "time()-timestamp(" + memoryAvailable + ")"},
		{key: "host.memory.total", label: "主机内存总量", unit: "bytes", query: memoryTotal, ageQuery: "time()-timestamp(" + memoryTotal + ")"},
		{key: "conntrack.entries", label: "连接跟踪条目", unit: "count", query: conntrackEntries, ageQuery: "time()-timestamp(" + conntrackEntries + ")", linuxOnly: true},
		{key: "conntrack.limit", label: "连接跟踪上限", unit: "count", query: conntrackLimit, ageQuery: "time()-timestamp(" + conntrackLimit + ")", linuxOnly: true},
		{key: "tcp.established", label: "当前 TCP 已建立连接", unit: "count", query: tcpEstablished, ageQuery: "time()-timestamp(" + tcpEstablished + ")", linuxOnly: true},
		{key: "pods.bound", label: "已绑定非终态 Pod", unit: "count", query: podsBound},
	}
}
