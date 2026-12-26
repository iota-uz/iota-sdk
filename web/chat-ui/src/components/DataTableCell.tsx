import { Match, Show, Switch, createSignal } from 'solid-js';
import type { FormattedCell } from '../utils/columnTypes';
import { useTranslation } from '../hooks/useTranslation';
import { safeUrl } from '../utils/safeUrl';
import { CopyButton } from './CopyButton';
interface DataTableCellProps {
    formatted: FormattedCell;
    alignment: 'left' | 'right';
    onCopy?: (value: string) => Promise<void> | void;
    width?: number | null;
    isSticky?: boolean;
    stickyOffset?: string;
    /** Page of the record this cell names. */
    recordHref?: string;
}
export function DataTableCell(props: DataTableCellProps) {
    const { t } = useTranslation();
    const [hovered, setHovered] = createSignal(false);
    const href = () => props.formatted.type === 'url' ? safeUrl(props.formatted.display) : undefined;
    const long = () => props.formatted.display.length > 28 || Boolean(props.width);
    return (<td class={props.alignment === 'right' ? 'bichat-num' : props.formatted.type === 'date' ? 'whitespace-nowrap tabular-nums' : ''} data-sticky={props.isSticky ? true : undefined} style={props.isSticky ? { left: props.stickyOffset ?? '0' } : undefined} onMouseEnter={() => setHovered(true)} onMouseLeave={() => setHovered(false)}>
      <Switch fallback={<span class="bichat-cell" style={props.width ? { 'max-width': `${props.width - 24}px` } : undefined} title={long() ? props.formatted.display : undefined}>{props.formatted.display}</span>}>
        <Match when={props.formatted.isNull}><span class="bichat-text-3">—</span></Match>
        <Match when={props.recordHref}><a href={props.recordHref} target="_blank" rel="noopener" class="bichat-record bichat-cell" title={long() ? props.formatted.display : undefined} data-testid="bichat-record-link">{props.formatted.display}</a></Match>
        <Match when={href()}><a href={href()} target="_blank" rel="noopener noreferrer" class="bichat-link bichat-cell" title={props.formatted.display}>{props.formatted.display}</a></Match>
      </Switch>
      <Show when={props.onCopy && hovered() && !props.formatted.isNull}>
        <CopyButton text={typeof props.formatted.raw === 'object' ? props.formatted.display : String(props.formatted.raw)} onCopy={props.onCopy} label={t('BiChat.DataTable.Copy')} class={`bichat-cell-copy ${props.alignment === 'right' ? 'left-1' : 'right-1'}`}/>
      </Show>
    </td>);
}
