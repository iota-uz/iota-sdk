import { createEffect, createMemo, createSignal, on } from 'solid-js'
import type { ScaffoldTableColumn } from './TableWorkflow'

export interface GridSettings { vertical: boolean; horizontal: boolean }

export interface ColumnSettings {
  columns: () => ScaffoldTableColumn[]
  grid: () => GridSettings
  toggleColumn: (key: string) => void
  setGrid: (grid: GridSettings) => void
  reset: () => void
}

interface Saved { visible: Record<string, boolean>; grid: GridSettings }

const defaults = (): Saved => ({ visible: {}, grid: { vertical: true, horizontal: true } })

/**
 * The visible columns and grid lines of a register, remembered in this
 * browser. The storage key and shape are those of the templ table
 * (`tableConfig` in alpine.js), so a register keeps its settings when it moves
 * from templ to Solid.
 */
export function createColumnSettings(id: () => string, columns: () => readonly ScaffoldTableColumn[]): ColumnSettings {
  const [saved, setSaved] = createSignal(defaults())
  const key = () => `iota-table-config-${id()}`

  createEffect(on(key, (current) => {
    setSaved(defaults())
    try {
      const stored = JSON.parse(window.localStorage.getItem(current) ?? 'null') as { columns?: { key: string; visible?: boolean; userSet?: boolean }[]; grid?: { verticalLines?: boolean; horizontalLines?: boolean } } | null
      if (!stored) return
      const visible = Object.fromEntries((stored.columns ?? []).filter((column) => column.userSet).map((column) => [column.key, column.visible !== false]))
      setSaved({ visible, grid: { vertical: stored.grid?.verticalLines !== false, horizontal: stored.grid?.horizontalLines !== false } })
    } catch (error) {
      console.warn('Failed to read the saved table settings:', error)
    }
  }))

  const resolved = createMemo(() => columns().map((column) => {
    const visible = Object.hasOwn(saved().visible, column.key) ? saved().visible[column.key] : undefined
    if (visible === undefined || column.sticky) return column
    // A column the user switched on stays visible at every width.
    return visible ? { ...column, visible, priority: undefined } : { ...column, visible }
  }))

  const save = (next: Saved) => {
    setSaved(next)
    const stored = {
      key: key(),
      columns: resolved().map((column) => ({ key: column.key, visible: column.visible !== false, userSet: Object.hasOwn(next.visible, column.key) })),
      grid: { verticalLines: next.grid.vertical, horizontalLines: next.grid.horizontal },
    }
    try { window.localStorage.setItem(key(), JSON.stringify(stored)) } catch (error) { console.warn('Failed to save the table settings:', error) }
  }

  return {
    columns: resolved,
    grid: () => saved().grid,
    toggleColumn: (columnKey) => {
      const column = resolved().find((item) => item.key === columnKey)
      if (column) save({ ...saved(), visible: { ...saved().visible, [columnKey]: column.visible === false } })
    },
    setGrid: (grid) => save({ ...saved(), grid }),
    reset: () => {
      setSaved(defaults())
      try { window.localStorage.removeItem(key()) } catch (error) { console.warn('Failed to reset the table settings:', error) }
    },
  }
}
