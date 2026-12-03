const reasons: Record<string, readonly [string, string]> = {
  prometheus_unconfigured: [
    '当前集群未配置 Prometheus。',
    'Prometheus is not configured for this cluster.',
  ],
  cluster_metric_identity_unverified: [
    '无法确认指标所属集群。',
    'The cluster identity in the metrics could not be verified.',
  ],
  historical_ownership_unverified: [
    '无法将历史样本关联到当前工作负载 UID。请检查指标中的历史归属标签。',
    'Historical samples could not be linked to the current workload UID. Check the historical ownership labels in the metrics.',
  ],
  window_too_short: ['工作负载创建未满 14 天。', 'The workload is less than 14 days old.'],
  prometheus_query_failed: [
    'Prometheus 查询失败，可刷新重试。',
    'The Prometheus query failed. Refresh to try again.',
  ],
  metric_missing: ['没有可用的指标样本。', 'No metric samples are available.'],
  insufficient_coverage: ['样本覆盖率不足 90%。', 'Sample coverage is below 90%.'],
  current_request_missing: ['未配置当前 Request。', 'No current request is configured.'],
  no_material_reduction: ['预计降幅低于 20%。', 'The estimated reduction is below 20%.'],
  replicas_not_supported: [
    '此工作负载类型不支持副本试算。',
    'Replica trials are unavailable for this workload kind.',
  ],
  minimum_replicas: ['当前副本数已达到下限。', 'The workload is already at the replica minimum.'],
  deployment_not_stable: [
    'Deployment 未达到稳定状态。',
    'The Deployment has not reached a stable state.',
  ],
  hpa_present: ['存在 HPA，跳过副本试算。', 'An HPA is present. The replica trial was skipped.'],
  hpa_unverified: ['无法确认 HPA 状态。', 'HPA status could not be verified.'],
  pdb_unverified: ['无法确认 PDB 约束。', 'PDB constraints could not be verified.'],
  pdb_blocks_reduction: [
    'PDB 可用性约束阻止减少副本。',
    'PDB availability constraints prevent a replica reduction.',
  ],
  replica_request_unverified: [
    '无法确认单副本 Request。',
    'Requests per replica could not be verified.',
  ],
  replica_capacity_insufficient: [
    '减少副本后无法满足聚合资源用量。',
    'Fewer replicas would leave insufficient capacity for aggregate usage.',
  ],
  workload_traffic_slo_unverified: [
    '缺少工作负载流量与 SLO 证据。',
    'Workload traffic and SLO evidence are unavailable.',
  ],
}

export function finOpsReason(code: string, zh: boolean) {
  const message = Object.hasOwn(reasons, code) ? reasons[code] : undefined
  return (
    message?.[zh ? 0 : 1] ??
    (zh ? `服务返回了原因代码 ${code}。` : `The service returned reason code ${code}.`)
  )
}
