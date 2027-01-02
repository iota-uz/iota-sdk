/** Questions about one row. The same as the column menu: a click sends the prepared text. */
import { Show } from 'solid-js';
import { DotsThreeVertical } from '../icons';
import { useTranslation } from '../hooks/useTranslation';
import type { RowDescription } from '../utils/rowQuestion';
import { Menu, MenuButton, MenuItem, MenuItems } from './Menu';
interface DataTableRowMenuProps {
    row: RowDescription;
    tableTitle: string;
    onSendMessage: (content: string) => void;
    sendDisabled?: boolean;
}
export function DataTableRowMenu(props: DataTableRowMenuProps) {
    const { t } = useTranslation();
    const ask = (key: string) => props.onSendMessage(t(key, { table: props.tableTitle, row: props.row.text }));
    const hint = () => props.sendDisabled ? t('BiChat.Table.PleaseWait') : undefined;
    return (<Menu>
      <MenuButton class="bichat-icon-btn bichat-icon-btn--sm bichat-row-menu" data-testid="bichat-row-menu" aria-label={`${t('BiChat.DataTable.RowActions')}: ${props.row.text.split('; ')[0]}`} title={t('BiChat.DataTable.RowActions')}><DotsThreeVertical size={14}/></MenuButton>
      <MenuItems anchor="bottom end" class="bichat-menu">
        <Show when={props.row.hasNumber}>
          <MenuItem><button type="button" class="bichat-menu-item" data-testid="bichat-row-why" disabled={props.sendDisabled} title={hint()} onClick={() => ask('BiChat.DataTable.Prompt.WhyRow')}>{t('BiChat.DataTable.WhyRow')}</button></MenuItem>
        </Show>
        <MenuItem><button type="button" class="bichat-menu-item" data-testid="bichat-row-details" disabled={props.sendDisabled} title={hint()} onClick={() => ask('BiChat.DataTable.Prompt.RowDetails')}>{t('BiChat.DataTable.RowDetails')}</button></MenuItem>
      </MenuItems>
    </Menu>);
}
