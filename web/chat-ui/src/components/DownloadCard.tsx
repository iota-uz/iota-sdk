import { Show } from 'solid-js';
import { Dynamic } from 'solid-js/web';
import { DownloadSimple } from '../icons';
import type { Artifact } from '../types';
import { getFileVisual } from '../utils/fileUtils';
import { formatNumber } from '../utils/format';
import { safeUrl } from '../utils/safeUrl';
import { useTranslation } from '../hooks/useTranslation';
interface DownloadCardProps {
    artifact: Artifact;
}
const MIME_BY_TYPE: Record<string, string> = {
    excel: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    pdf: 'application/pdf',
};
export function DownloadCard(props: DownloadCardProps) {
    const { t, locale } = useTranslation();
    const visual = () => getFileVisual(MIME_BY_TYPE[props.artifact.type], props.artifact.filename);
    const details = () => [
        props.artifact.sizeReadable,
        props.artifact.rowCount === undefined ? undefined : t('BiChat.Table.RowCount', { count: formatNumber(props.artifact.rowCount, locale) }),
        props.artifact.description,
    ].filter(Boolean).join(' · ');
    return (<a href={safeUrl(props.artifact.url)} download={props.artifact.filename} title={`${t('BiChat.Artifacts.Download')}: ${props.artifact.filename}`} class="bichat-card bichat-row flex w-full max-w-md min-w-0 items-center gap-3 px-3 py-2.5 no-underline">
      <span class={`bichat-thumb ${visual().bgColor} ${visual().iconColor}`}><Dynamic component={visual().icon} size={20}/></span>
      <span class="min-w-0 flex-1">
        <span class="block truncate font-medium bichat-label bichat-text">{props.artifact.filename}</span>
        <Show when={details()}><span class="block truncate bichat-meta">{details()}</span></Show>
      </span>
      <span class="flex-shrink-0 bichat-text-3"><DownloadSimple size={16}/></span>
    </a>);
}
