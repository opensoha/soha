/** @vitest-environment jsdom */
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, expect, it, vi } from 'vitest'
import type { MonitoringPanel } from './types'
import { MonitoringChart } from './chart'

type ChartProps = {
  spec: Record<string, unknown>
  data: { id: string; values: Record<string, unknown>[] }
}
const state = vi.hoisted(() => ({
  line: [] as ChartProps[],
  mode: 'light' as 'light' | 'dark',
}))
vi.mock('@visactor/react-vchart', () => ({
  LineChart: (props: ChartProps) => {
    state.line.push(props)
    return <canvas />
  },
}))
vi.mock('antd', () => ({
  theme: {
    useToken: () => ({
      token: {
        colorBgContainer: '#fff',
        colorPrimary: '#1677ff',
      },
    }),
  },
}))
vi.mock('@/i18n', () => ({
  localeText: (_locale: string, _zh: string, en: string) => en,
  useI18n: () => ({ localeCode: 'en_US' }),
}))
vi.mock('@/stores/preferences-store', () => ({
  usePreferencesStore: (select: (state: { themeMode: string }) => unknown) =>
    select({ themeMode: state.mode }),
}))
vi.mock('@/theme/app-theme', () => ({
  resolveThemeMode: (value: string) => value,
  resolveThemeColorReference: (value: string) => value,
}))
let root: Root
beforeAll(() => vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true))
afterEach(async () => {
  await act(async () => root?.unmount())
  document.body.innerHTML = ''
  state.line = []
  state.mode = 'light'
})
function mount() {
  const el = document.createElement('div')
  document.body.append(el)
  root = createRoot(el)
}

it('preserves node UID, sample times and gaps while updating a stable chart', async () => {
  mount()
  const names = ['worker-0', 'worker-1']
  const panel: MonitoringPanel = {
    key: 'host.cpu.used',
    label: 'CPU',
    unit: 'cores',
    quality: 'valid',
    series: names.map((name, i) => ({
      nodeRef: {
        name,
        uid: `uid-${i}`,
        clusterId: 'prod',
        apiVersion: 'v1',
        kind: 'Node',
        scopeMode: 'cluster',
      },
      metricKey: 'host.cpu.used',
      unit: 'cores',
      source: 'prometheus',
      quality: 'valid',
      latest: i,
      sampledAt: '2026-10-19T08:00:00Z',
      points: [{ timestamp: '2026-10-19T08:00:00Z', value: i }],
    })),
  }
  await act(async () => root.render(<MonitoringChart panel={panel} names={['worker-0']} />))
  const first = state.line.at(-1)!
  expect(first.data.values.map((point) => point.node)).toEqual(['worker-0'])
  expect(first.data.values[0].id).toBe('prod:worker-0:uid-0:2026-10-19T08:00:00Z')
  expect(first.spec).toMatchObject({ dataKey: 'id', invalidType: 'break', data: { values: [] } })
  const updated = {
    ...panel,
    series: panel.series.map((item) => ({
      ...item,
      points: [
        ...item.points,
        { timestamp: '2026-10-19T08:01:00Z', value: null },
        { timestamp: '2026-10-19T08:02:00Z', value: 0 },
      ],
    })),
  }
  await act(async () => root.render(<MonitoringChart panel={updated} names={['worker-0']} />))
  expect(state.line.at(-1)!.spec).toBe(first.spec)
  expect(state.line.at(-1)!.data.values.map((point) => point.value)).toEqual([0, null, 0])
  const noUID = {
    ...panel,
    series: panel.series.map((item) => ({ ...item, nodeRef: { ...item.nodeRef, uid: undefined } })),
  }
  await act(async () => root.render(<MonitoringChart panel={noUID} names={['worker-0']} />))
  expect(state.line.at(-1)!.data.values[0].id).toBe('prod:worker-0::2026-10-19T08:00:00Z')
})
