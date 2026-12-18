import { localeText, useI18n } from '@/i18n'
import { useMemo } from 'react'
import { theme } from 'antd'
import { LineChart } from '@visactor/react-vchart'
import type { ILineChartSpec } from '@visactor/vchart'
import { usePreferencesStore } from '@/stores/preferences-store'
import { resolveThemeMode, resolveThemeColorReference } from '@/theme/app-theme'
import { formatMetricValue } from '@/components/resource-metrics-format'
import type { MonitoringPanel } from './types'
export function MonitoringChart({ panel, names }: { panel: MonitoringPanel; names: string[] }) {
  const { localeCode } = useI18n()
  const { token } = theme.useToken()
  const themeMode = usePreferencesStore((state) => state.themeMode)
  const unit = panel.unit
  const series = panel.series.filter((item) => names.includes(item.nodeRef.name))
  const data = {
    id: 'observations',
    values: series.flatMap((item) =>
      item.points.map((point) => ({
        id: `${item.nodeRef.clusterId}:${item.nodeRef.name}:${item.nodeRef.uid || ''}:${point.timestamp}`,
        time: point.timestamp,
        value: point.value,
        node: item.nodeRef.name,
      })),
    ),
  }
  const spec = useMemo(
    () =>
      ({
        type: 'line',
        theme: resolveThemeMode(themeMode),
        background: token.colorBgContainer,
        animation: false,
        invalidType: 'break',
        data: { id: 'observations', values: [] },
        dataKey: 'id',
        xField: 'time',
        yField: 'value',
        seriesField: 'node',
        color: [
          'var(--soha-graph-metric)',
          'var(--soha-graph-service)',
          'var(--soha-warning)',
          'var(--soha-graph-span)',
          'var(--soha-graph-scope)',
          'var(--soha-graph-muted)',
          'var(--soha-graph-log)',
          'var(--soha-graph-hypothesis)',
          'var(--soha-graph-recommendation)',
          'var(--soha-danger)',
        ].map((value) =>
          resolveThemeColorReference(value, themeMode === 'dark' ? '#94a3b8' : '#64748b'),
        ),
        axes: [
          {
            orient: 'bottom',
            type: 'band',
            label: {
              formatMethod: (value: string | string[]) =>
                new Date(String(value)).toLocaleTimeString([], {
                  hour: '2-digit',
                  minute: '2-digit',
                }),
              autoHide: true,
            },
            domainLine: { visible: false },
            tick: { visible: false },
          },
          {
            orient: 'left',
            type: 'linear',
            zero: true,
            label: {
              formatMethod: (value: string | string[]) =>
                unit === 'count' && !Number.isInteger(Number(value))
                  ? ''
                  : formatMetricValue(Number(value), unit),
            },
            domainLine: { visible: false },
          },
        ],
        legends: { visible: true, orient: 'bottom' },
        point: { visible: true, style: { size: 3 } },
        line: { style: { lineWidth: 2 } },
      }) satisfies ILineChartSpec,
    [token.colorBgContainer, unit, themeMode],
  )
  return (
    <div
      className="soha-monitoring-chart"
      role="img"
      aria-label={`${panel.label}: ${names.join(', ')}. ${localeText(localeCode, '详细数值可在采样数据表中查看。', 'Exact values are available in the samples table.')}`}
    >
      <LineChart spec={spec} data={data} />
    </div>
  )
}
