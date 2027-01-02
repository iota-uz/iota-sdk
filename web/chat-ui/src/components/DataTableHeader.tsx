import { For, Show, onCleanup } from 'solid-js';
import { CaretDown, CaretUp, DotsThreeVertical } from '../icons';
import { Menu, MenuButton, MenuItem, MenuItems } from './Menu';
import type { ColumnMeta, SortState } from '../hooks/useDataTable';
import { useTranslation } from '../hooks/useTranslation';
const MIN_COLUMN_WIDTH = 60;
/** Width of the row-number column, which the first data column sticks next to. */
export const ROW_NUMBER_WIDTH = '2.75rem';
interface HeaderActions {
    sort: SortState | null;
    onToggleSort: (columnIndex: number) => void;
    onColumnResize: (columnIndex: number, width: number) => void;
    onToggleVisibility: (columnIndex: number) => void;
    onSendMessage?: (content: string) => void;
    sendDisabled?: boolean;
}
interface DataTableHeaderProps extends HeaderActions {
    columns: ColumnMeta[];
    showRowNumbers?: boolean;
    showRowMenu?: boolean;
}
export function DataTableHeader(props: DataTableHeaderProps) {
    const { t } = useTranslation();
    return (<thead>
      <tr>
        <Show when={props.showRowNumbers}><th scope="col" class="bichat-num" data-sticky style={{ left: '0', width: ROW_NUMBER_WIDTH, 'min-width': ROW_NUMBER_WIDTH }}>{t('BiChat.DataTable.RowNumber')}</th></Show>
        <For each={props.columns}>{(column, index) => <HeaderCell column={column} sticky={index() === 0} offset={props.showRowNumbers ? ROW_NUMBER_WIDTH : '0'} sort={props.sort} onToggleSort={props.onToggleSort} onColumnResize={props.onColumnResize} onToggleVisibility={props.onToggleVisibility} onSendMessage={props.onSendMessage} sendDisabled={props.sendDisabled}/>}</For>
        <Show when={props.showRowMenu}><th scope="col" class="bichat-row-tools"><span class="bichat-sr-only">{t('BiChat.DataTable.RowActions')}</span></th></Show>
      </tr>
    </thead>);
}
function HeaderCell(props: HeaderActions & {
    column: ColumnMeta;
    sticky: boolean;
    offset: string;
}) {
    const { t } = useTranslation();
    let cell!: HTMLTableCellElement;
    let stopResize: (() => void) | undefined;
    onCleanup(() => stopResize?.());
    const direction = () => props.sort?.columnIndex === props.column.index ? props.sort.direction : undefined;
    const numeric = () => props.column.type === 'number';
    const ask = (key: string) => props.onSendMessage?.(t(key, { column: props.column.header }));
    const startResize = (event: PointerEvent) => {
        event.preventDefault();
        event.stopPropagation();
        stopResize?.();
        const startX = event.clientX;
        const startWidth = cell.offsetWidth;
        const move = (moved: PointerEvent) => props.onColumnResize(props.column.index, Math.max(MIN_COLUMN_WIDTH, startWidth + moved.clientX - startX));
        stopResize = () => {
            document.removeEventListener('pointermove', move);
            document.removeEventListener('pointerup', stopResize!);
            document.removeEventListener('pointercancel', stopResize!);
        };
        document.addEventListener('pointermove', move);
        document.addEventListener('pointerup', stopResize);
        document.addEventListener('pointercancel', stopResize);
    };
    return (<th ref={cell} scope="col" aria-sort={direction() === 'asc' ? 'ascending' : direction() === 'desc' ? 'descending' : 'none'} class="bichat-th" data-sticky={props.sticky ? true : undefined} style={{
            left: props.sticky ? props.offset : undefined,
            ...(props.column.width ? { width: `${props.column.width}px`, 'min-width': `${props.column.width}px`, 'max-width': `${props.column.width}px` } : {}),
        }}>
      <div class={`flex items-center gap-1 ${numeric() ? 'flex-row-reverse' : ''}`}>
        <button type="button" class={`bichat-th-sort ${numeric() ? 'flex-row-reverse' : ''}`} onClick={() => props.onToggleSort(props.column.index)} title={t('BiChat.DataTable.SortBy', { column: props.column.header })}>
          <span class="truncate">{props.column.header}</span>
          <span class="bichat-th-caret" data-active={direction() ? true : undefined}><Show when={direction() === 'desc'} fallback={<CaretUp size={12}/>}><CaretDown size={12}/></Show></span>
        </button>
        <Show when={props.onSendMessage}>
          <Menu>
            <MenuButton class="bichat-icon-btn bichat-icon-btn--sm bichat-th-menu" aria-label={`${t('BiChat.DataTable.ColumnActions')}: ${props.column.header}`} title={t('BiChat.DataTable.ColumnActions')}><DotsThreeVertical size={14}/></MenuButton>
            <MenuItems anchor="bottom end" class="bichat-menu">
              <MenuItem><button type="button" class="bichat-menu-item" disabled={props.sendDisabled} onClick={() => ask('BiChat.DataTable.Prompt.SummarizeColumn')}>{t('BiChat.DataTable.SummarizeColumn')}</button></MenuItem>
              <MenuItem><button type="button" class="bichat-menu-item" disabled={props.sendDisabled} onClick={() => ask('BiChat.DataTable.Prompt.UniqueValues')}>{t('BiChat.DataTable.UniqueValues')}</button></MenuItem>
              <div class="bichat-menu-sep"/>
              <MenuItem><button type="button" class="bichat-menu-item" onClick={() => props.onToggleVisibility(props.column.index)}>{t('BiChat.DataTable.HideColumn')}</button></MenuItem>
            </MenuItems>
          </Menu>
        </Show>
      </div>
      <div aria-hidden="true" class="bichat-th-resize" onPointerDown={startResize}/>
    </th>);
}
