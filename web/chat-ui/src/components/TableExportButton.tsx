import { DownloadSimple } from '../icons';
import { useTranslation } from '../hooks/useTranslation';
interface TableExportButtonProps {
    /** Click handler for export action */
    onClick: () => void;
    /** Whether the button should be disabled */
    disabled?: boolean;
    /** The button text. Without it the button says "Excel" and its tooltip says the rest. */
    label?: string;
    /** Disabled tooltip text */
    disabledTooltip?: string;
}
export function TableExportButton(props: TableExportButtonProps) {
    const { t } = useTranslation();
    const label = () => props.label ?? t('BiChat.Table.ExportToExcel');
    return (<button type="button" onClick={() => props.onClick()} disabled={props.disabled} class="bichat-btn bichat-btn--toolbar bichat-btn--quiet" aria-label={label()} title={props.disabled ? props.disabledTooltip ?? t('BiChat.Common.PleaseWait') : label()}>
      <DownloadSimple size={16} class="bichat-tone-green"/>{props.label ?? 'Excel'}
    </button>);
}
