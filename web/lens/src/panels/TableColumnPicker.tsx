import { createEffect, For, onCleanup, Show } from 'solid-js'
import { Portal } from 'solid-js/web'
import type { TableColumn } from '../contract'
import { CaretDown, Columns } from '../icons'
import { useTranslate } from '../runtime'
import { columnSections, isChoosable, isShown, withColumns, type ColumnOverrides, type ColumnSection } from './tableColumns'
import { useMenuButton } from './useMenuButton'

/**
 * Which columns the reader wants on screen.
 *
 * One menu instead of a row of view tabs: a tab forces the producer to guess
 * the combinations a reader will need and gives no way to add a single figure
 * to one of them. The menu lists every column under the producer's sections,
 * a section switches as a whole, and the trigger says how many are on.
 */
export function TableColumnPicker(props: {
  columns: ReadonlyArray<TableColumn>
  overrides: ColumnOverrides
  onChange: (next: ColumnOverrides) => void
}) {
  const translate = useTranslate()
  const { container, menu, menuPlacementProps, open, overlay, setOpen, trigger } = useMenuButton('end')
  const choosable = () => props.columns.filter(isChoosable)
  const shown = () => choosable().filter((column) => isShown(column, props.overrides)).length
  const sections = () => columnSections(props.columns, translate('table.columnsOther', 'Other'))
  const title = () => translate('table.columns', 'Columns')
  const set = (columns: ReadonlyArray<TableColumn>, value: boolean) => {
    props.onChange(withColumns(props.columns, props.overrides, new Set(columns.map(({ field }) => field)), value))
  }

  // The menu is drawn at the end of the page: without this, Tab walks through
  // everything between the trigger and the list it just opened.
  createEffect(() => {
    if (!open() || !overlay()) return
    const frame = requestAnimationFrame(() => menu.current?.focus({ preventScroll: true }))
    onCleanup(() => cancelAnimationFrame(frame))
  })

  return (
    <div class="lens-export-control" ref={(el) => { container.current = el }}>
      <button
        aria-expanded={open()}
        aria-haspopup="dialog"
        aria-label={`${title()}: ${shown()} / ${choosable().length}`}
        class="lens-table-columns-trigger"
        onClick={() => setOpen((current) => !current)}
        ref={(el) => { trigger.current = el }}
        type="button"
      >
        <Columns />
        <span class="lens-table-columns-name">{title()}</span>
        <span class="lens-table-columns-count">{shown()}/{choosable().length}</span>
        <CaretDown className="lens-export-caret" />
      </button>
      <Show when={open() && overlay()}>
        <Portal mount={overlay()}>
          <div
            aria-label={title()}
            class="lens-export-menu lens-table-columns-menu"
            data-align={menuPlacementProps().align}
            data-side={menuPlacementProps().side}
            ref={(el) => { menu.current = el }}
            role="dialog"
            style={menuPlacementProps().style}
            tabIndex={-1}
          >
            <div class="lens-table-columns-list">
              <For each={sections()}>
                {(section) => <Section onSet={set} overrides={props.overrides} section={section} />}
              </For>
            </div>
            <div class="lens-facet-actions">
              <button disabled={Object.keys(props.overrides).length === 0} onClick={() => props.onChange({})} type="button">
                {translate('table.columnsReset', 'Reset')}
              </button>
              <button disabled={shown() === choosable().length} onClick={() => set(choosable(), true)} type="button">
                {translate('table.columnsShowAll', 'Show all')}
              </button>
            </div>
          </div>
        </Portal>
      </Show>
    </div>
  )
}

function Section(props: {
  section: ColumnSection
  overrides: ColumnOverrides
  onSet: (columns: ReadonlyArray<TableColumn>, value: boolean) => void
}) {
  const on = () => props.section.columns.filter((column) => isShown(column, props.overrides)).length
  const all = () => on() === props.section.columns.length
  return (
    <div aria-label={props.section.label} class="lens-table-columns-section" role="group">
      <Show when={props.section.label}>
        <label class="lens-facet-option lens-table-columns-heading">
          <input
            checked={all()}
            onChange={() => props.onSet(props.section.columns, !all())}
            ref={(input) => createEffect(() => { input.indeterminate = on() > 0 && !all() })}
            type="checkbox"
          />
          <span class="lens-facet-option-label">{props.section.label}</span>
        </label>
      </Show>
      <For each={props.section.columns}>
        {(column) => (
          <label class="lens-facet-option">
            <input
              checked={isShown(column, props.overrides)}
              onChange={(event) => props.onSet([column], event.currentTarget.checked)}
              type="checkbox"
            />
            <span class="lens-facet-option-label" title={column.label}>{column.label}</span>
          </label>
        )}
      </For>
    </div>
  )
}
