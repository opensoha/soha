/** @vitest-environment jsdom */

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  AreaChart,
  BarChart,
  CircularProgressChart,
  LineChart,
  LinearProgressChart,
} from '@visactor/react-vchart'
import OverviewMiniChart from './overview-mini-chart'

vi.mock('@visactor/react-vchart', () => ({
  LinearProgressChart: vi.fn(() => <div data-mini-chart="progress" />),
  CircularProgressChart: vi.fn(() => <div data-mini-chart="ring" />),
  BarChart: vi.fn(() => <div data-mini-chart="column" />),
  AreaChart: vi.fn(() => <div data-mini-chart="area" />),
  LineChart: vi.fn(() => <div data-mini-chart="line" />),
}))

let container: HTMLDivElement
let root: ReturnType<typeof createRoot>

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  container.remove()
  vi.clearAllMocks()
  vi.unstubAllGlobals()
  document.documentElement.style.cssText = ''
})

describe('OverviewMiniChart', () => {
  it('renders all 5 mini chart variants and resolves semantic tone tokens', () => {
    document.documentElement.style.setProperty('--soha-green', '#16a34a')
    document.documentElement.style.setProperty('--soha-red', '#dc2626')
    document.documentElement.style.setProperty('--soha-primary', '#1677ff')

    act(() =>
      root.render(<OverviewMiniChart chart={{ kind: 'progress', percent: 0.65 }} tone="success" />),
    )
    expect(container.querySelector('.soha-overview-mini-chart.is-progress')).not.toBeNull()
    expect(vi.mocked(LinearProgressChart).mock.lastCall?.[0].spec).toMatchObject({
      type: 'linearProgress',
      data: { values: [{ type: 'progress', value: 0.65 }] },
      progress: { style: { fill: '#16a34a' } },
      animation: false,
    })

    act(() =>
      root.render(<OverviewMiniChart chart={{ kind: 'ring', percent: 0.4 }} tone="danger" />),
    )
    expect(container.querySelector('.soha-overview-mini-chart.is-ring')).not.toBeNull()
    expect(vi.mocked(CircularProgressChart).mock.lastCall?.[0].spec).toMatchObject({
      type: 'circularProgress',
      innerRadius: 0.74,
      data: { values: [{ type: 'ring', value: 0.4 }] },
      progress: { style: { fill: '#dc2626' } },
    })

    act(() =>
      root.render(<OverviewMiniChart chart={{ kind: 'column', data: [2, 5, 3] }} tone="default" />),
    )
    expect(vi.mocked(BarChart).mock.lastCall?.[0].spec).toMatchObject({
      type: 'bar',
      data: {
        values: [
          { index: '0', value: 2 },
          { index: '1', value: 5 },
          { index: '2', value: 3 },
        ],
      },
      color: ['#1677ff'],
    })

    act(() =>
      root.render(<OverviewMiniChart chart={{ kind: 'area', data: [1, 4] }} tone="warning" />),
    )
    expect(vi.mocked(AreaChart).mock.lastCall?.[0].spec).toMatchObject({
      type: 'area',
      data: {
        values: [
          { index: '0', value: 1 },
          { index: '1', value: 4 },
        ],
      },
    })

    act(() => root.render(<OverviewMiniChart chart={{ kind: 'line', data: [3, 6] }} />))
    expect(vi.mocked(LineChart).mock.lastCall?.[0].spec).toMatchObject({
      type: 'line',
      data: {
        values: [
          { index: '0', value: 3 },
          { index: '1', value: 6 },
        ],
      },
    })
  })

  it.each([
    [-0.2, 0],
    [1.5, 1],
    [Number.NaN, 0],
  ])('clamps invalid or out-of-range ratio %s to %s', (input, expected) => {
    act(() => root.render(<OverviewMiniChart chart={{ kind: 'progress', percent: input }} />))
    expect(vi.mocked(LinearProgressChart).mock.lastCall?.[0].spec?.data).toMatchObject({
      values: [{ type: 'progress', value: expected }],
    })

    act(() => root.render(<OverviewMiniChart chart={{ kind: 'ring', percent: input }} />))
    expect(vi.mocked(CircularProgressChart).mock.lastCall?.[0].spec?.data).toMatchObject({
      values: [{ type: 'ring', value: expected }],
    })
  })
})
