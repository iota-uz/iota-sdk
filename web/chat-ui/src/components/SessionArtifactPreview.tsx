import { type JSX, Match, Show, Switch, createMemo, createResource } from 'solid-js';
import { ArrowSquareOut, DownloadSimple } from '../icons';
import type { SessionArtifact } from '../types';
import { parseChartDataFromSpec, isRecord } from '../utils/chartSpec';
import { parseRenderTableDataFromMetadata } from '../utils/tableSpec';
import { ChartCard } from './ChartCard';
import { InteractiveTableCard } from './InteractiveTableCard';
import { safeImageUrl, safeUrl } from '../utils/safeUrl';
import { useTranslation } from '../hooks/useTranslation';
import { getArtifactName, isImageArtifact, isPDFArtifact, isTextArtifact } from '../utils/artifactHelpers';
interface SessionArtifactPreviewProps {
    artifact: SessionArtifact;
}
const TEXT_PREVIEW_MAX_CHARS = 24000;
function parseChart(artifact: SessionArtifact) {
    if (!isRecord(artifact.metadata))
        return null;
    const spec = isRecord(artifact.metadata.spec) ? artifact.metadata.spec : artifact.metadata;
    return parseChartDataFromSpec(spec, getArtifactName(artifact));
}
function PreviewNote(props: {
    title: string;
    children?: JSX.Element;
}) {
    return (<div class="flex min-h-40 flex-col items-center justify-center px-6 py-8 text-center">
      <p class="bichat-label bichat-text m-0 font-medium">{props.title}</p>
      <Show when={props.children}><p class="bichat-label bichat-text-2 m-0 mt-1">{props.children}</p></Show>
    </div>);
}
function FileActions(props: {
    artifact: SessionArtifact;
    url: string;
}) {
    const { t } = useTranslation();
    return (<div class="mt-4 flex flex-wrap items-center gap-2">
      <a href={props.url} download={getArtifactName(props.artifact)} class="bichat-btn bichat-btn--primary"><DownloadSimple size={16}/>{t('BiChat.Artifacts.Download')}</a>
      <a href={props.url} target="_blank" rel="noreferrer" class="bichat-btn bichat-btn--secondary"><ArrowSquareOut size={16}/>{t('BiChat.Artifacts.OpenInNewTab')}</a>
    </div>);
}
async function loadText(url: string) {
    const response = await fetch(url, { credentials: 'include' });
    if (!response.ok)
        throw new Error(`HTTP ${response.status}`);
    const text = await response.text();
    return { text: text.slice(0, TEXT_PREVIEW_MAX_CHARS), truncated: text.length > TEXT_PREVIEW_MAX_CHARS };
}
function TextPreview(props: {
    url: string;
}) {
    const { t } = useTranslation();
    const [content] = createResource(() => props.url, loadText);
    return (<Switch>
      <Match when={content.loading}><div class="flex min-h-40 items-center justify-center" role="status" aria-label={t('BiChat.Artifacts.PreviewLoading')}><span class="bichat-spinner bichat-text-3"/></div></Match>
      <Match when={content.error}><PreviewNote title={t('BiChat.Artifacts.TextPreviewFailed')}/></Match>
      <Match when={content()?.text}>
        <pre class="bichat-code bichat-fill m-0 max-h-[65vh] overflow-auto rounded-lg p-3 text-xs leading-relaxed" tabIndex={0}>{content()!.text}</pre>
        <Show when={content()!.truncated}><p class="bichat-meta m-0 mt-2">{t('BiChat.Artifacts.TextPreviewTruncated')}</p></Show>
      </Match>
      <Match when={content()}><PreviewNote title={t('BiChat.Artifacts.PreviewUnavailable')}/></Match>
    </Switch>);
}
export function SessionArtifactPreview(props: SessionArtifactPreviewProps) {
    const { t } = useTranslation();
    const url = () => isImageArtifact(props.artifact) ? safeImageUrl(props.artifact.url) : safeUrl(props.artifact.url);
    const chart = createMemo(() => props.artifact.type === 'chart' ? parseChart(props.artifact) : null);
    const table = createMemo(() => props.artifact.type === 'table' && isRecord(props.artifact.metadata) ? parseRenderTableDataFromMetadata(props.artifact.metadata, props.artifact.id) : null);
    return (<Switch>
      <Match when={chart()} keyed>{(data) => <ChartCard chartData={data}/>}</Match>
      <Match when={table()} keyed>{(data) => <InteractiveTableCard table={data}/>}</Match>
      <Match when={props.artifact.type === 'chart'}><PreviewNote title={t('BiChat.Artifacts.ChartUnavailable')}/></Match>
      <Match when={!url()}><PreviewNote title={t('BiChat.Artifacts.DownloadUnavailable')}/></Match>
      <Match when={true}>
        <Switch fallback={<PreviewNote title={t('BiChat.Artifacts.PreviewNotSupported')}>{t('BiChat.Artifacts.OfficePreviewUnavailable')}</PreviewNote>}>
          <Match when={isImageArtifact(props.artifact)}><img src={url()} alt={getArtifactName(props.artifact)} class="mx-auto block h-auto max-h-[68vh] max-w-full rounded-lg object-contain"/></Match>
          <Match when={isPDFArtifact(props.artifact)}><iframe src={url()} title={getArtifactName(props.artifact, t)} class="bichat-line block h-[68vh] w-full rounded-lg border"/></Match>
          <Match when={isTextArtifact(props.artifact)}><TextPreview url={url()!}/></Match>
        </Switch>
        <FileActions artifact={props.artifact} url={url()!}/>
      </Match>
    </Switch>);
}
