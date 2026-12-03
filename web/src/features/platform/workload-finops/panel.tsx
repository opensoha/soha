import type { components } from '@opensoha/contracts/gen/ts/sohaapi'
import { useQuery } from '@tanstack/react-query'
import { Button, Spin, Typography } from 'antd'
import type { ReactNode } from 'react'
import { ReadFeedback } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { comparisonKinds } from '../resource-comparison/kinds'
import type { FinOpsKind, FinOpsTarget } from './kinds'
import { workloadFinOpsQueries } from './queries'
import { finOpsReason } from './reasons'
import './styles.css'

const { Text } = Typography

type ResourceSignal = components['schemas']['KubernetesFinOpsResourceSignal']
type ReplicaTrial = components['schemas']['KubernetesFinOpsReplicaTrial']

function finite(value: number | undefined): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function numberFormatter(zh: boolean, options?: Intl.NumberFormatOptions) {
  return new Intl.NumberFormat(zh ? 'zh-CN' : 'en-US', options)
}

function percent(value: number | undefined, zh: boolean) {
  return finite(value)
    ? numberFormatter(zh, { style: 'percent', maximumFractionDigits: 2 }).format(value)
    : '—'
}

function amount(value: number | undefined, unit: 'cpu' | 'memory', zh: boolean) {
  if (!finite(value)) return '—'
  const formatted = numberFormatter(zh, { maximumFractionDigits: 2 })
  if (unit === 'cpu') return `${formatted.format(value)} mCPU`

  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  const index = units.findIndex((_, power) => value < 1024 ** (power + 1))
  const power = index >= 0 ? index : units.length - 1
  return `${formatted.format(value / 1024 ** power)} ${units[power]}`
}

function Metrics({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <dl className="soha-workload-finops-metrics">
      {rows.map(([label, value]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
  )
}

function Signal({
  unit,
  signal,
  zh,
}: {
  unit: 'cpu' | 'memory'
  signal: ResourceSignal
  zh: boolean
}) {
  const rows: [string, ReactNode][] = [
    [zh ? '当前 Request' : 'Current request', amount(signal.request, unit, zh)],
    [zh ? '当前 Limit' : 'Current limit', amount(signal.limit, unit, zh)],
    [unit === 'cpu' ? 'P95' : 'P99', amount(signal.percentile, unit, zh)],
    [zh ? '样本覆盖率' : 'Sample coverage', percent(signal.coverage, zh)],
  ]
  if (finite(signal.suggestedRequest)) {
    rows.push(
      [
        zh ? '建议 Request' : 'Suggested request',
        <strong>{amount(signal.suggestedRequest, unit, zh)}</strong>,
      ],
      [
        zh ? '每副本预计释放' : 'Estimated release per replica',
        `${amount(signal.estimatedRelease, unit, zh)} · ${percent(signal.reductionFraction, zh)}`,
      ],
    )
  }
  return (
    <section className="soha-workload-finops-signal">
      <h4>{unit === 'cpu' ? 'CPU' : zh ? '内存' : 'Memory'}</h4>
      <Metrics rows={rows} />
      {signal.reason ? <Text type="secondary">{finOpsReason(signal.reason, zh)}</Text> : null}
    </section>
  )
}

function Replicas({ replicas, zh }: { replicas: ReplicaTrial; zh: boolean }) {
  return (
    <section className="soha-workload-finops-section">
      <div className="soha-workload-finops-heading">
        <h3>{zh ? '副本试算' : 'Replica trial'}</h3>
        {replicas.confidence === 'low' ? (
          <StatusTag value="warning" label={zh ? '低置信度' : 'Low confidence'} />
        ) : null}
      </div>
      <Text type="secondary">
        {zh
          ? '最多减少 1 个副本，至少保留 2 个，并满足 PDB 的可用性限制。'
          : 'Reduce by at most one replica, keep at least two, and respect the PDB availability limit.'}
      </Text>
      <Metrics
        rows={[
          [zh ? '当前副本' : 'Current replicas', replicas.current ?? '—'],
          [zh ? '建议副本' : 'Suggested replicas', replicas.suggested ?? '—'],
          [zh ? 'PDB 最小可用副本' : 'PDB minimum availability', replicas.pdbMinimum ?? '—'],
          [zh ? '聚合 CPU P99' : 'Aggregate CPU P99', amount(replicas.cpuP99Millicores, 'cpu', zh)],
          [
            zh ? '聚合内存 P99' : 'Aggregate memory P99',
            amount(replicas.memoryP99Bytes, 'memory', zh),
          ],
          [
            zh ? '单副本 CPU Request' : 'CPU request per replica',
            amount(replicas.cpuRequestMillicores, 'cpu', zh),
          ],
          [
            zh ? '单副本内存 Request' : 'Memory request per replica',
            amount(replicas.memoryRequestBytes, 'memory', zh),
          ],
          [zh ? '样本覆盖率' : 'Sample coverage', percent(replicas.coverage, zh)],
        ]}
      />
      {replicas.reason ? <Text type="secondary">{finOpsReason(replicas.reason, zh)}</Text> : null}
    </section>
  )
}

export default function FinOpsPanel({ kind, target }: { kind: FinOpsKind; target: FinOpsTarget }) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const label = zh ? 'FinOps 建议' : 'FinOps recommendations'
  const snapshot = usePermissionSnapshot()
  const authenticated = useAuthStore((state) => state.isAuthenticated())
  const checkingPermission = authenticated && (snapshot.isPending || snapshot.isFetching)
  const authorized =
    authenticated &&
    snapshot.isSuccess &&
    !checkingPermission &&
    hasPermission(snapshot.data?.data, comparisonKinds[kind].permission)
  const query = useQuery(
    workloadFinOpsQueries.detail(kind, target, snapshot.dataUpdatedAt, authorized),
  )
  const report =
    authorized && query.isSuccess && !query.isFetching ? readableQueryData(query) : undefined
  const datetime = new Intl.DateTimeFormat(zh ? 'zh-CN' : 'en-US', {
    dateStyle: 'medium',
    timeStyle: 'short',
    timeZone: 'UTC',
  })
  return (
    <div className="soha-workload-finops">
      <div className="soha-workload-finops-toolbar">
        <div>
          <Text strong>
            {comparisonKinds[kind].kind} · {target.namespace}/{target.name}
          </Text>
          <div>
            <Text type="secondary">
              {zh
                ? '仅为建议，未修改任何资源。'
                : 'Recommendations only. No resources were changed.'}
            </Text>
          </div>
        </div>
        <Button
          disabled={!authorized}
          loading={authorized && query.isFetching}
          onClick={() => void query.refetch()}
        >
          {zh ? '刷新建议' : 'Refresh recommendations'}
        </Button>
      </div>
      <ReadFeedback query={snapshot} label={zh ? '读取权限' : 'Read access'} />
      <ReadFeedback query={query} label={label} />
      {checkingPermission || (authorized && query.isFetching) ? (
        <div className="soha-workload-finops-loading" role="status">
          <Spin size="small" /> {zh ? '正在读取 FinOps 依据…' : 'Loading FinOps evidence…'}
        </div>
      ) : null}
      {!checkingPermission && !authorized && !snapshot.isError ? (
        <Text type="danger" role="alert">
          {zh ? '无权读取所选工作负载' : 'No read access to the selected workload'}
        </Text>
      ) : null}
      {snapshot.isError && !queryAccessDenied(snapshot) ? (
        <Text type="danger" role="alert">
          {zh ? '无法确认读取权限' : 'Read access could not be verified'}
        </Text>
      ) : null}
      {authorized && query.isError && !queryAccessDenied(query) ? (
        <Text type="danger" role="alert">
          {zh
            ? 'FinOps 读取失败，可刷新重试。'
            : 'FinOps could not be loaded. Refresh to try again.'}
        </Text>
      ) : null}
      {report ? (
        <>
          <section className="soha-workload-finops-section">
            <h3>{zh ? '观测依据' : 'Observation window'}</h3>
            <Metrics
              rows={[
                [
                  zh ? '观测时间（UTC）' : 'Window (UTC)',
                  datetime.formatRange(new Date(report.windowStart), new Date(report.windowEnd)),
                ],
                [
                  zh ? '采样间隔' : 'Sample interval',
                  zh ? `${report.stepSeconds / 60} 分钟` : `${report.stepSeconds / 60} minutes`,
                ],
                [zh ? '最低覆盖率' : 'Minimum coverage', percent(report.minimumCoverage, zh)],
                [zh ? '内存建议依据' : 'Memory recommendation basis', 'P99 × 1.3'],
                [zh ? '最低降幅' : 'Minimum reduction', '20%'],
              ]}
            />
            {report.reasons.length > 0 ? (
              <ul className="soha-workload-finops-reasons">
                {report.reasons.map((reason) => (
                  <li key={reason}>{finOpsReason(reason, zh)}</li>
                ))}
              </ul>
            ) : null}
          </section>
          {report.containers.map((container) => (
            <section key={container.name} className="soha-workload-finops-section">
              <h3>{container.name}</h3>
              <div className="soha-workload-finops-signals">
                <Signal unit="cpu" signal={container.cpu} zh={zh} />
                <Signal unit="memory" signal={container.memory} zh={zh} />
              </div>
            </section>
          ))}
          {kind === 'deployments' ? <Replicas replicas={report.replicas} zh={zh} /> : null}
        </>
      ) : null}
    </div>
  )
}
