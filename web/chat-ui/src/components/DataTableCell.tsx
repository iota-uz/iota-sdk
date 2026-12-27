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
    /** Opens the records this figure consists of. */
    onOpenRecords?: () => void;
}
export function DataTableCell(props: DataTableCellProps) {
    const { t } = useTranslation();
    const [hovered, setHovered] = createSignal(false);
    const href = () => props.formatted.type === 'url' ? safeUrl(props.formatted.display) : undefined;
    const long = () => props.formatted.display.length > 28 || Boolean(props.width);
    const width = () => props.width ? { 'max-width': `${props.width - 24}px` } : undefined;
    return (<td class={props.alignment === 'right' ? 'bichat-num' : props.formatted.type === 'date' ? 'whitespace-nowrap tabular-nums' : ''} data-value={props.formatted.type === 'number' && !props.formatted.isNull ? String(props.formatted.raw) : undefined} data-sticky={props.isSticky ? true : undefined} style={props.isSticky ? { left: props.stickyOffset ?? '0' } : undefined} onMouseEnter={() => setHovered(true)} onMouseLeave={() => setHovered(false)}>
      <Switch fallback={<span class="bichat-cell" style={width()} title={long() ? props.formatted.display : undefined}>{props.formatted.display}</span>}>
        <Match when={props.formatted.isNull}><span class="bichat-text-3">—</span></Match>
        <Match when={props.recordHref}><a href={props.recordHref} target="_blank" rel="noopener" class="bichat-record bichat-cell" style={width()} title={long() ? props.formatted.display : undefined} data-testid="bichat-record-link">{props.formatted.display}</a></Match>
        <Match when={props.onOpenRecords}><button type="button" onClick={() => props.onOpenRecords!()} class="bichat-record bichat-cell" style={width()} aria-haspopup="dialog" aria-label={t('BiChat.Records.OpenFigure', { value: props.formatted.display })} title={t('BiChat.Records.Open')} data-testid="bichat-figure">{props.formatted.display}</button></Match>
        <Match when={href()}><a href={href()} target="_blank" rel="noopener noreferrer" class="bichat-link bichat-cell" title={props.formatted.display}>{props.formatted.display}</a></Match>
      </Switch>
      <Show when={props.onCopy && hovered() && !props.formatted.isNull}>
        <CopyButton text={typeof props.formatted.raw === 'object' ? props.formatted.display : String(props.formatted.raw)} onCopy={props.onCopy} label={t('BiChat.DataTable.Copy')} class={`bichat-cell-copy ${props.alignment === 'right' ? 'left-1' : 'right-1'}`}/>
      </Show>
    </td>);
}
