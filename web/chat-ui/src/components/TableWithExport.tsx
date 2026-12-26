/** A Markdown table with a button that asks the assistant to export it. */
import { type JSX, Show } from 'solid-js';
import { TableExportButton } from './TableExportButton';
import { useTranslation } from '../hooks/useTranslation';
interface TableWithExportProps {
    /** The table content to render */
    children: JSX.Element;
    /** Function to send a message (from chat context) */
    sendMessage?: (content: string) => void;
    /** Whether sending is disabled (loading or streaming) */
    disabled?: boolean;
    /** Custom export message to send */
    exportMessage?: string;
    /** Export button label */
    exportLabel?: string;
}
export function TableWithExport(props: TableWithExportProps) {
    const { t } = useTranslation();
    return (<div class="markdown-table-block">
      <div class="markdown-table-wrapper overflow-x-auto"><table class="markdown-table">{props.children}</table></div>
      <Show when={props.sendMessage}>
        <div class="flex justify-end"><TableExportButton onClick={() => props.sendMessage?.(props.exportMessage ?? t('BiChat.ExportTableToExcel'))} disabled={props.disabled} label={props.exportLabel ?? t('BiChat.Table.ExportToExcel')}/></div>
      </Show>
    </div>);
}
