/** The records behind a figure of an answer, beside the conversation it came from. */
import { type Accessor, For, type JSX, Match, Show, Switch, createContext, createEffect, createResource, on, useContext } from 'solid-js';
import { Portal as HostPortal } from '@iota-uz/sdk/solid';
import { X } from '../icons';
import type { ChatDataSource, FigureRecords } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { isPermissionDeniedError } from '../utils/errorDisplay';
import { formatNumber } from '../utils/format';
import { InteractiveTableCard } from './InteractiveTableCard';
import { InlineDialogPanel } from './InlineDialog';
export interface OpenedFigure {
    artifactId: string;
    /** Place of the row in the stored table. */
    row: number;
    measure: string;
    title: string;
    group: {
        label: string;
        value: string;
    }[];
}
type FetchFigureRecords = NonNullable<ChatDataSource['fetchFigureRecords']>;
const FigureRecordsContext = createContext<Accessor<FetchFigureRecords | undefined>>();
export function FigureRecordsProvider(props: {
    dataSource: ChatDataSource;
    children: JSX.Element;
}) {
    const fetchRecords = (): FetchFigureRecords | undefined => typeof props.dataSource.fetchFigureRecords === 'function' ? (...args) => props.dataSource.fetchFigureRecords!(...args) : undefined;
    return <FigureRecordsContext.Provider value={fetchRecords}>{props.children}</FigureRecordsContext.Provider>;
}
/** Undefined where the data source cannot open figures; they stay plain text there. */
export const useFigureRecords = (): Accessor<FetchFigureRecords | undefined> => useContext(FigureRecordsContext) ?? (() => undefined);
export function FigureRecordsDrawer(props: {
    figure: OpenedFigure;
    onClose: () => void;
}) {
    const { t, locale } = useTranslation();
    const fetchRecords = useFigureRecords();
    const [records, { refetch }] = createResource(() => props.figure, (figure) => fetchRecords()!(figure.artifactId, figure.row, figure.measure));
    const loaded = () => records.state === 'ready' ? records() : undefined;
    const count = (value: number) => formatNumber(value, locale);
    const amount = (value: string, unit: string) => unit
        ? `${formatNumber(value, locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}\u00a0${unit === 'UZS' ? t('BiChat.Records.Uzs') : unit}`
        : formatNumber(value, locale);
    const refusal = (status: FigureRecords['status']) => status === 'forbidden' ? t('BiChat.Records.Forbidden') : status === 'definition_changed' ? t('BiChat.Records.DefinitionChanged') : t('BiChat.Records.Unavailable');
    const note = (text: string, testId: string) => <p class="bichat-note m-0" role="status" data-testid={testId}><span class="bichat-dot bichat-dot--warning" aria-hidden="true"/><span>{text}</span></p>;
    let body!: HTMLDivElement;
    // A control that goes away with its state takes the focus along, and Escape would no longer reach the dialog.
    createEffect(on(() => records.state, () => {
        const root = body.getRootNode() as Document | ShadowRoot;
        const panel = body.closest<HTMLElement>('[data-testid="bichat-figure-records"]');
        if (panel?.isConnected && !panel.contains(root.activeElement))
            panel.focus({ preventScroll: true });
    }, { defer: true }));
    return (<HostPortal class="fixed inset-0" surface="modal" label={props.figure.title} onEscape={() => props.onClose()}>
      <div class="bichat-backdrop absolute inset-0" onClick={() => props.onClose()} aria-hidden="true"/>
      <InlineDialogPanel class="bichat-dialog bichat-records" data-testid="bichat-figure-records">
        <div class="bichat-line-subtle flex items-start gap-2 border-b py-2.5 pl-4 pr-2">
          <div class="min-w-0 flex-1">
            <h2 class="bichat-dialog-title">{props.figure.title}</h2>
            <p class="bichat-meta m-0"><For each={props.figure.group}>{(part, index) => <>{index() > 0 ? ' · ' : ''}{part.label}: {part.value}</>}</For></p>
          </div>
          <button type="button" onClick={() => props.onClose()} class="bichat-icon-btn" aria-label={t('BiChat.Common.Close')} title={t('BiChat.Common.Close')} data-testid="bichat-figure-records-close"><X size={18}/></button>
        </div>
        <div ref={body} class="flex min-h-0 flex-1 flex-col"><Switch>
          <Match when={records.loading}><div class="flex min-h-40 flex-1 items-center justify-center" role="status" aria-label={t('BiChat.Records.Loading')}><span class="bichat-spinner bichat-text-3"/></div></Match>
          <Match when={records.error && isPermissionDeniedError(records.error)}><div class="p-4">{note(t('BiChat.Records.Forbidden'), 'bichat-figure-records-refused')}</div></Match>
          <Match when={records.error}>
            <div class="flex flex-col items-start gap-3 p-4">
              {note(t('BiChat.Records.Failed'), 'bichat-figure-records-error')}
              <button type="button" onClick={() => void refetch()} class="bichat-btn bichat-btn--secondary" data-testid="bichat-figure-records-retry">{t('BiChat.Records.Retry')}</button>
            </div>
          </Match>
          <Match when={loaded()?.status !== 'ok' && loaded()}>{(refused) => <div class="p-4">{note(refusal(refused().status), 'bichat-figure-records-refused')}</div>}</Match>
          <Match when={loaded()}>{(set) => (<>
            <div class="flex flex-col gap-2 px-4 py-3">
              <p class="bichat-label bichat-text m-0 tabular-nums" data-testid="bichat-figure-records-summary" data-count={set().count} data-total={set().total}>
                {t('BiChat.Records.Count', { count: count(set().count) })}<Show when={set().unit}>{' · '}{t('BiChat.Records.Total', { total: amount(set().total, set().unit) })}</Show>
              </p>
              <Show when={!set().matches}>{note(t('BiChat.Records.Mismatch', { figure: amount(set().figure, set().unit), total: amount(set().total, set().unit) }), 'bichat-figure-records-mismatch')}</Show>
              <Show when={set().count > set().table.rows.length}>{note(t('BiChat.Records.Capped', { shown: count(set().table.rows.length), count: count(set().count) }), 'bichat-figure-records-capped')}</Show>
            </div>
            <div class="bichat-line-subtle flex min-h-0 flex-1 flex-col border-t">
              <InteractiveTableCard table={{ ...set().table, title: props.figure.title }} exportable={false} totalled={set().count <= set().table.rows.length} host={{ isFullscreen: true, onToggleFullscreen: () => undefined }}/>
            </div>
          </>)}</Match>
        </Switch></div>
      </InlineDialogPanel>
    </HostPortal>);
}
