import {
  AreaChart,
  BarChart,
  CircularProgressChart,
  LineChart,
  LinearProgressChart,
} from '@visactor/react-vchart'
import type {
  IAreaChartSpec,
  IBarChartSpec,
  ICircularProgressChartSpec,
  ILinearProgressChartSpec,
  ILineChartSpec,
} from '@visactor/vchart'
import { useMemo } from 'react'
import { resolveThemeColorReference } from '@/theme/app-theme'
import type { OverviewMiniChartConfig, OverviewTone } from './overview-types'

function resolveOverviewToneColor(tone: OverviewTone = 'default') {
  switch (tone) {
    case 'success':
      return resolveThemeColorReference('var(--soha-green)', '#22c55e')
    case 'warning':
      return resolveThemeColorReference('var(--soha-amber)', '#f97316')
    case 'danger':
      return resolveThemeColorReference('var(--soha-red)', '#ef4444')
    default:
      return resolveThemeColorReference('var(--soha-primary)', '#1677ff')
  }
}

function clampProgressRatio(percent: number): number {
  return Number.isFinite(percent) ? Math.min(1, Math.max(0, percent)) : 0
}

export default function OverviewMiniChart({
  chart,
  tone,
}: {
  chart: OverviewMiniChartConfig
  tone?: OverviewTone
}) {
  const baseColor = resolveOverviewToneColor(tone)
  const weakColor = resolveThemeColorReference('var(--soha-fill-weak)', '#f4f4f4')

  const ratio =
    chart.kind === 'progress' || chart.kind === 'ring' ? clampProgressRatio(chart.percent) : 0

  const progressSpec = useMemo<ILinearProgressChartSpec>(
    () => ({
      type: 'linearProgress',
      direction: 'horizontal',
      background: 'transparent',
      padding: 0,
      animation: false,
      legends: { visible: false },
      tooltip: { visible: false },
      data: { id: 'progress', values: [{ type: 'progress', value: ratio }] },
      xField: 'value',
      yField: 'type',
      cornerRadius: 4,
      progress: { style: { fill: baseColor } },
      track: { style: { fill: weakColor } },
      axes: [
        { orient: 'bottom', type: 'linear', min: 0, max: 1, visible: false },
        { orient: 'left', type: 'band', visible: false },
      ],
    }),
    [baseColor, ratio, weakColor],
  )

  const ringSpec = useMemo<ICircularProgressChartSpec>(
    () => ({
      type: 'circularProgress',
      width: 28,
      height: 28,
      background: 'transparent',
      padding: 0,
      animation: false,
      legends: { visible: false },
      tooltip: { visible: false },
      data: { id: 'ring', values: [{ type: 'ring', value: ratio }] },
      categoryField: 'type',
      valueField: 'value',
      radius: 0.96,
      innerRadius: 0.74,
      roundCap: true,
      progress: { style: { fill: baseColor } },
      track: { style: { fill: weakColor } },
      axes: [
        { orient: 'angle', type: 'linear', min: 0, max: 1, visible: false },
        { orient: 'radius', type: 'band', visible: false },
      ],
    }),
    [baseColor, ratio, weakColor],
  )

  const seriesValues = useMemo(
    () =>
      chart.kind === 'column' || chart.kind === 'area' || chart.kind === 'line'
        ? chart.data.map((value, index) => ({ index: String(index), value }))
        : [],
    [chart],
  )

  const columnSpec = useMemo<IBarChartSpec>(
    () => ({
      type: 'bar',
      background: 'transparent',
      padding: 0,
      animation: false,
      legends: { visible: false },
      tooltip: { visible: false },
      data: { id: 'column', values: seriesValues },
      xField: 'index',
      yField: 'value',
      color: [baseColor],
      axes: [
        { orient: 'bottom', visible: false },
        { orient: 'left', visible: false },
      ],
    }),
    [baseColor, seriesValues],
  )

  const areaSpec = useMemo<IAreaChartSpec>(
    () => ({
      type: 'area',
      background: 'transparent',
      padding: 0,
      animation: false,
      legends: { visible: false },
      tooltip: { visible: false },
      data: { id: 'area', values: seriesValues },
      xField: 'index',
      yField: 'value',
      color: [baseColor],
      point: { visible: false },
      line: { style: { curveType: 'monotone', lineWidth: 1.5 } },
      area: { style: { curveType: 'monotone', fillOpacity: 0.22 } },
      axes: [
        { orient: 'bottom', visible: false },
        { orient: 'left', visible: false },
      ],
    }),
    [baseColor, seriesValues],
  )

  const lineSpec = useMemo<ILineChartSpec>(
    () => ({
      type: 'line',
      background: 'transparent',
      padding: 0,
      animation: false,
      legends: { visible: false },
      tooltip: { visible: false },
      data: { id: 'line', values: seriesValues },
      xField: 'index',
      yField: 'value',
      color: [baseColor],
      point: { visible: false },
      line: { style: { curveType: 'monotone', lineWidth: 1.5 } },
      axes: [
        { orient: 'bottom', visible: false },
        { orient: 'left', visible: false },
      ],
    }),
    [baseColor, seriesValues],
  )

  if (chart.kind === 'progress') {
    return (
      <div className="soha-overview-mini-chart is-progress" aria-hidden="true">
        <LinearProgressChart spec={progressSpec} />
      </div>
    )
  }

  if (chart.kind === 'ring') {
    return (
      <div className="soha-overview-mini-chart is-ring" aria-hidden="true">
        <CircularProgressChart spec={ringSpec} />
      </div>
    )
  }

  if (chart.kind === 'column') {
    return (
      <div className="soha-overview-mini-chart" aria-hidden="true">
        <BarChart spec={columnSpec} />
      </div>
    )
  }

  if (chart.kind === 'area') {
    return (
      <div className="soha-overview-mini-chart" aria-hidden="true">
        <AreaChart spec={areaSpec} />
      </div>
    )
  }

  return (
    <div className="soha-overview-mini-chart" aria-hidden="true">
      <LineChart spec={lineSpec} />
    </div>
  )
}
