import { BarChart, PieChart } from '@visactor/react-vchart'
import type { IBarChartSpec, IPieChartSpec } from '@visactor/vchart'
import { theme } from 'antd'
import { useMemo, useSyncExternalStore } from 'react'
import { localeText, useI18n } from '@/i18n'
import { usePreferencesStore } from '@/stores/preferences-store'
import { OVERVIEW_COMPACT_CHART_SIZE, resolveThemeMode } from '@/theme/app-theme'

export type SummaryChartItem = {
  label: string
  value?: number
  tone: 'success' | 'danger' | 'neutral' | 'active' | 'violet'
}

export type SummaryChartProps = {
  items: SummaryChartItem[]
  kind?: 'ring' | 'bars'
  surface?: 'default' | 'hero'
  total?: number
}

const motionQuery = '(prefers-reduced-motion: reduce)'
function subscribeMotion(onChange: () => void) {
  const media = window.matchMedia(motionQuery)
  media.addEventListener('change', onChange)
  return () => media.removeEventListener('change', onChange)
}

export default function SummaryChart({
  items,
  kind = 'ring',
  surface = 'default',
  total,
}: SummaryChartProps) {
  const { token } = theme.useToken()
  const { localeCode } = useI18n()
  const themeMode = usePreferencesStore((state) => state.themeMode)
  const reducedMotion = useSyncExternalStore(
    subscribeMotion,
    () => window.matchMedia(motionQuery).matches,
    () => false,
  )
  const resolvedMode = resolveThemeMode(themeMode)
  const isHero = surface === 'hero'
  const chartSize = isHero ? 76 : OVERVIEW_COMPACT_CHART_SIZE
  const colors = useMemo(
    () =>
      isHero
        ? {
            success: '#34d399',
            danger: '#fb7185',
            neutral: 'rgba(226, 232, 240, 0.28)',
            active: '#60a5fa',
            violet: '#a78bfa',
          }
        : {
            success: resolvedMode === 'dark' ? '#34d399' : '#10b981',
            danger: token.colorError,
            neutral: token.colorFillSecondary,
            active: token.colorPrimary,
            violet: resolvedMode === 'dark' ? '#a78bfa' : '#6366f1',
          },
    [isHero, resolvedMode, token.colorError, token.colorFillSecondary, token.colorPrimary],
  )
  const complete =
    items.length > 0 &&
    items.every(({ value }) => typeof value === 'number' && Number.isFinite(value) && value >= 0)
  const sum = items.reduce((result, { value }) => result + (value ?? 0), 0)
  const available = complete && (kind === 'bars' || sum === total)

  const pieSpec = useMemo<IPieChartSpec>(
    () => ({
      type: 'pie',
      theme: isHero ? 'dark' : resolvedMode,
      background: 'transparent',
      width: chartSize,
      height: chartSize,
      padding: 0,
      data: {
        id: 'summary',
        values: items
          .filter(({ value }) => typeof value === 'number' && value > 0)
          .map(({ label, value }) => ({ label, value: value! })),
      },
      valueField: 'value',
      categoryField: 'label',
      innerRadius: isHero ? 0.78 : 0.8,
      outerRadius: 0.96,
      legends: { visible: false },
      label: { visible: false },
      color: {
        type: 'ordinal',
        domain: items.map(({ label }) => label),
        range: items.map(({ tone }) => colors[tone]),
      },
      pie: {
        style: {
          stroke: isHero ? 'rgba(15, 23, 42, 0.24)' : token.colorBgContainer,
          lineWidth: 1.5,
        },
      },
      animation: !reducedMotion,
      animationAppear: reducedMotion ? false : { duration: 700 },
      animationUpdate: reducedMotion ? false : { duration: 400 },
      tooltip: {
        mark: {
          title: { value: (datum) => String(datum?.label ?? '') },
          content: [
            {
              key: localeText(localeCode, '数量', 'Count'),
              value: (datum) => String(datum?.value ?? ''),
            },
          ],
        },
      },
    }),
    [chartSize, colors, isHero, items, localeCode, reducedMotion, resolvedMode, token.colorBgContainer],
  )

  const barSpec = useMemo<IBarChartSpec>(
    () => ({
      type: 'bar',
      direction: 'horizontal',
      theme: resolvedMode,
      background: 'transparent',
      height: chartSize,
      padding: { top: 12, bottom: 0, left: 0, right: 0 },
      data: {
        id: 'summary',
        values: items.map(({ label, value }) => ({ label, value: value ?? 0 })),
      },
      xField: 'value',
      yField: 'label',
      seriesField: 'label',
      legends: { visible: false },
      axes: [
        { orient: 'bottom', visible: false },
        { orient: 'left', visible: false },
      ],
      color: {
        type: 'ordinal',
        domain: items.map(({ label }) => label),
        range: items.map(({ tone }) => colors[tone]),
      },
      bar: {
        style: {
          cornerRadius: 3,
        },
      },
      barMaxWidth: 6,
      label: {
        visible: true,
        position: 'top-left',
        style: {
          fill: token.colorTextSecondary,
          fontSize: 10,
          dy: -6,
          textBaseline: 'bottom',
        },
        formatMethod: (_value, datum) => String(datum?.label ?? ''),
      },
      animation: !reducedMotion,
      animationAppear: reducedMotion ? false : { duration: 700 },
      animationUpdate: reducedMotion ? false : { duration: 400 },
      tooltip: {
        mark: {
          title: { value: (datum) => String(datum?.label ?? '') },
          content: [
            {
              key: localeText(localeCode, '数量', 'Count'),
              value: (datum) => String(datum?.value ?? ''),
            },
          ],
        },
      },
    }),
    [chartSize, colors, items, localeCode, reducedMotion, resolvedMode, token.colorTextSecondary],
  )

  if (!available || sum === 0) {
    return (
      <div className="soha-compute-chart-empty" aria-hidden="true">
        <span>
          {available
            ? localeText(localeCode, '暂无资源', 'No resources')
            : localeText(localeCode, '数据不完整', 'Incomplete data')}
        </span>
      </div>
    )
  }

  return (
    <div
      className={`soha-compute-summary-chart is-${kind} ${isHero ? 'is-hero' : ''}`}
      aria-hidden="true"
    >
      {kind === 'ring' ? <PieChart spec={pieSpec} /> : <BarChart spec={barSpec} />}
    </div>
  )
}
