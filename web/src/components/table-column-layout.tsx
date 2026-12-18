import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Button, InputNumber, Select } from 'antd'

type Preferences = { key?: string; widths: Record<string, number>; visible?: string[] }
export type LayoutColumn = { id: string; label: string; width: number; min: number }

export function fitColumnWidths(
  columns: Array<{ id: string; width: number; min: number }>,
  availableWidth: number,
  maxWidth = 800,
): Record<string, number> {
  if (columns.length === 0) return {}
  const base = columns.map((c) => {
    const min = Math.max(40, Math.round(c.min))
    const clamped = Math.max(min, Math.min(maxWidth, Math.round(c.width)))
    return { id: c.id, min, width: clamped }
  })
  if (!Number.isFinite(availableWidth) || availableWidth <= 0) {
    return Object.fromEntries(base.map((c) => [c.id, c.width]))
  }
  const target = Math.floor(availableWidth)
  const sumBase = base.reduce((acc, c) => acc + c.width, 0)
  if (sumBase === target) {
    return Object.fromEntries(base.map((c) => [c.id, c.width]))
  }
  if (sumBase < target) {
    const growCap = base.reduce((acc, c) => acc + (maxWidth - c.width), 0)
    const delta = Math.min(target - sumBase, growCap)
    if (delta <= 0) return Object.fromEntries(base.map((c) => [c.id, c.width]))
    const weightSum = base.reduce((acc, c) => acc + (c.width < maxWidth ? c.width : 0), 0)
    const out = base.map((c) => {
      if (c.width >= maxWidth || weightSum <= 0) return c.width
      return Math.min(maxWidth, c.width + Math.floor((delta * c.width) / weightSum))
    })
    let rem = delta - out.reduce((acc, w, i) => acc + (w - base[i].width), 0)
    for (let i = 0; i < out.length && rem > 0; i += 1) {
      const room = maxWidth - out[i]
      if (room > 0) {
        const add = Math.min(room, rem)
        out[i] += add
        rem -= add
      }
    }
    return Object.fromEntries(base.map((c, i) => [c.id, out[i]]))
  }
  const shrinkCap = base.reduce((acc, c) => acc + (c.width - c.min), 0)
  const delta = Math.min(sumBase - target, shrinkCap)
  if (delta <= 0) return Object.fromEntries(base.map((c) => [c.id, c.width]))
  const out = base.map((c) => {
    const room = c.width - c.min
    if (room <= 0 || shrinkCap <= 0) return c.width
    return Math.max(c.min, c.width - Math.floor((delta * room) / shrinkCap))
  })
  let rem = delta - out.reduce((acc, w, i) => acc + (base[i].width - w), 0)
  for (let i = 0; i < out.length && rem > 0; i += 1) {
    const room = out[i] - base[i].min
    if (room > 0) {
      const sub = Math.min(room, rem)
      out[i] -= sub
      rem -= sub
    }
  }
  return Object.fromEntries(base.map((c, i) => [c.id, out[i]]))
}

function read(key?: string): Preferences {
  try {
    const value = key
      ? JSON.parse(localStorage.getItem(`soha-table-layout:${key}`) || 'null')
      : null
    if (value?.version === 1) {
      const widths = Object.fromEntries(
        Object.entries(value.widths || {}).filter(
          ([, width]) =>
            typeof width === 'number' && Number.isFinite(width) && width >= 40 && width <= 800,
        ),
      ) as Record<string, number>
      const visible =
        Array.isArray(value.visible) && value.visible.every((id: unknown) => typeof id === 'string')
          ? value.visible
          : undefined
      return { key, widths, visible }
    }
  } catch {
    /* Storage can be unavailable; the table remains usable in memory. */
  }
  return { key, widths: {} }
}

export function useTableColumnLayout(key?: string) {
  const [preferences, setPreferences] = useState(() => read(key))
  const current = useRef(preferences)
  useEffect(() => {
    if (current.current.key === key) return
    const next = read(key)
    current.current = next
    setPreferences(next)
  }, [key])
  const update = useCallback(
    (
      patch: Partial<Preferences> | ((previous: Preferences) => Partial<Preferences>),
      persist = true,
    ) => {
      const previous = current.current.key === key ? current.current : read(key)
      const changes = typeof patch === 'function' ? patch(previous) : patch
      const next = Object.keys(changes).length ? { ...previous, ...changes, key } : previous
      current.current = next
      setPreferences(next)
      if (key && persist) {
        try {
          localStorage.setItem(
            `soha-table-layout:${key}`,
            JSON.stringify({ ...next, key: undefined, version: 1 }),
          )
        } catch {
          /* Private browsing or quota must not block resizing. */
        }
      }
    },
    [key],
  )
  const actions = useMemo(
    () => ({
      setVisible: (visible: string[]) =>
        update((previous) =>
          previous.visible?.length === visible.length &&
          visible.every((id, index) => id === previous.visible?.[index])
            ? {}
            : { visible },
        ),
      setWidth: (id: string, width: number, persist = true) =>
        update(
          (previous) =>
            previous.widths[id] === width ? {} : { widths: { ...previous.widths, [id]: width } },
          persist,
        ),
      fit: () => update((previous) => (Object.keys(previous.widths).length ? { widths: {} } : {})),
      reset: () =>
        update((previous) =>
          Object.keys(previous.widths).length || previous.visible !== undefined
            ? { widths: {}, visible: undefined }
            : {},
        ),
    }),
    [update],
  )
  const effective: Preferences = preferences.key === key ? preferences : { widths: {} }
  return {
    ...effective,
    ...actions,
  }
}

export function ColumnResizeHandle({
  column,
  width,
  onResize,
  zh,
}: {
  column: LayoutColumn
  width: number
  onResize: (width: number, persist?: boolean) => void
  zh: boolean
}) {
  const drag = useRef<{ id: number; x: number; width: number; latest: number } | null>(null)
  const clamp = (value: number) => Math.max(column.min, Math.min(800, Math.round(value)))
  return (
    <span
      role="separator"
      tabIndex={0}
      aria-orientation="vertical"
      aria-label={zh ? `调整${column.label}列宽` : `Resize ${column.label} column`}
      aria-valuemin={column.min}
      aria-valuemax={800}
      aria-valuenow={width}
      className="soha-table-column-resizer"
      title={
        zh
          ? '拖动调整，双击适应内容；方向键调宽，Home适应内容'
          : 'Drag to resize; double-click or Home to fit; arrow keys adjust width'
      }
      onClick={(event) => event.stopPropagation()}
      onDoubleClick={(event) => {
        event.stopPropagation()
        onResize(column.width)
      }}
      onKeyDown={(event) => {
        if (!['ArrowLeft', 'ArrowRight', 'Home'].includes(event.key)) return
        event.preventDefault()
        event.stopPropagation()
        onResize(
          event.key === 'Home'
            ? column.width
            : clamp(width + (event.key === 'ArrowRight' ? 8 : -8)),
        )
      }}
      onPointerDown={(event) => {
        if (event.button !== 0) return
        event.preventDefault()
        event.stopPropagation()
        drag.current = { id: event.pointerId, x: event.clientX, width, latest: width }
        event.currentTarget.setPointerCapture(event.pointerId)
      }}
      onPointerMove={(event) => {
        const start = drag.current
        if (!start || start.id !== event.pointerId) return
        start.latest = clamp(start.width + event.clientX - start.x)
        onResize(start.latest, false)
      }}
      onPointerUp={(event) => {
        const start = drag.current
        if (!start || start.id !== event.pointerId) return
        drag.current = null
        onResize(start.latest)
        event.currentTarget.releasePointerCapture(event.pointerId)
      }}
      onPointerCancel={() => {
        if (drag.current) onResize(drag.current.width)
        drag.current = null
      }}
    />
  )
}

export function ColumnLayoutControls({
  columns,
  widths,
  setWidth,
  fit,
  reset,
  zh,
}: {
  columns: LayoutColumn[]
  widths: Record<string, number>
  setWidth: (id: string, width: number) => void
  fit: () => void
  reset: () => void
  zh: boolean
}) {
  const [selected, setSelected] = useState<string>()
  const column = columns.find((item) => item.id === selected) ?? columns[0]
  if (!column) return null
  return (
    <div className="soha-table-column-layout-controls">
      <div className="soha-table-column-layout-width">
        <Select
          size="small"
          aria-label={zh ? '调整列宽的列' : 'Column to resize'}
          value={column.id}
          options={columns.map((item) => ({ value: item.id, label: item.label }))}
          onChange={setSelected}
        />
        <InputNumber
          size="small"
          aria-label={zh ? '列宽像素' : 'Column width in pixels'}
          min={column.min}
          max={800}
          step={8}
          precision={0}
          value={Math.max(column.min, widths[column.id] ?? column.width)}
          onChange={(value) => {
            if (typeof value === 'number' && Number.isFinite(value))
              setWidth(column.id, Math.max(column.min, Math.min(800, value)))
          }}
        />
      </div>
      <div className="soha-admin-table-column-actions">
        <Button size="small" onClick={fit}>
          {zh ? '适应内容' : 'Fit content'}
        </Button>
        <Button size="small" onClick={reset}>
          {zh ? '恢复默认' : 'Reset layout'}
        </Button>
      </div>
    </div>
  )
}
