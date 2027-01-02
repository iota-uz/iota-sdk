import { For, Show, createMemo, createSignal } from 'solid-js';
import { Dynamic } from 'solid-js/web';
import type { SessionArtifact } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { CHART_VISUAL, TABLE_VISUAL, formatFileSize, getFileVisual, type FileVisual } from '../utils/fileUtils';
import { getArtifactName, isImageArtifact } from '../utils/artifactHelpers';
import { formatDateTime } from '../utils/format';
import { EmptyState } from './EmptyState';
interface SessionArtifactListProps {
    artifacts: SessionArtifact[];
    selectedArtifactId?: string;
    onSelect?: (artifact: SessionArtifact) => void;
}
const TYPE_LABEL_KEYS: Record<string, string> = {
    chart: 'BiChat.Artifacts.GroupCharts',
    code_output: 'BiChat.Artifacts.GroupCodeOutputs',
    export: 'BiChat.Artifacts.GroupExports',
    attachment: 'BiChat.Artifacts.GroupAttachments',
    table: 'BiChat.Artifacts.GroupTables',
};
const TYPE_ORDER = ['chart', 'table', 'export', 'code_output', 'attachment'];
const typeRank = (type: string) => {
    const index = TYPE_ORDER.indexOf(type);
    return index < 0 ? TYPE_ORDER.length : index;
};
function groupByType(artifacts: SessionArtifact[]) {
    const groups = new Map<string, SessionArtifact[]>();
    for (const artifact of artifacts) {
        const type = TYPE_LABEL_KEYS[artifact.type] ? artifact.type : 'other';
        groups.set(type, [...(groups.get(type) ?? []), artifact]);
    }
    return Array.from(groups, ([type, items]) => ({ type, items: items.sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt)) }))
        .sort((a, b) => typeRank(a.type) - typeRank(b.type));
}
function visualOf(artifact: SessionArtifact): FileVisual {
    return artifact.type === 'chart' ? CHART_VISUAL : artifact.type === 'table' ? TABLE_VISUAL : getFileVisual(artifact.mimeType, getArtifactName(artifact));
}
function ArtifactThumb(props: {
    artifact: SessionArtifact;
}) {
    const [failed, setFailed] = createSignal(false);
    const visual = () => visualOf(props.artifact);
    return (<span class={`bichat-thumb ${visual().bgColor} ${visual().iconColor}`}>
      <Show when={isImageArtifact(props.artifact) && props.artifact.url && !failed()} fallback={<Dynamic component={visual().icon} size={18}/>}>
        <img src={props.artifact.url} alt="" loading="lazy" onError={() => setFailed(true)}/>
      </Show>
    </span>);
}
export function SessionArtifactList(props: SessionArtifactListProps) {
    const { t, locale } = useTranslation();
    const groups = createMemo(() => groupByType(props.artifacts));
    const details = (artifact: SessionArtifact) => [
        artifact.sizeBytes > 0 ? formatFileSize(artifact.sizeBytes, locale) : '',
        formatDateTime(artifact.createdAt, locale),
    ].filter(Boolean).join(' · ');
    return (<Show when={props.artifacts.length > 0} fallback={<EmptyState title={t('BiChat.Artifacts.Empty')} description={t('BiChat.Artifacts.EmptySubtitle')}/>}>
      <For each={groups()}>{(group) => (<section class="mb-3 last:mb-0">
          <h3 class="bichat-section-label m-0 px-2 py-1.5">{t(TYPE_LABEL_KEYS[group.type] ?? 'BiChat.Artifacts.GroupOther')}</h3>
          <ul class="m-0 list-none p-0">
            <For each={group.items}>{(artifact) => (<li>
                <button type="button" onClick={() => props.onSelect?.(artifact)} class="bichat-row bichat-row-main gap-3 px-2 py-2" data-active={artifact.id === props.selectedArtifactId} title={artifact.description || getArtifactName(artifact, t)}>
                  <ArtifactThumb artifact={artifact}/>
                  <span class="min-w-0 flex-1">
                    <span class="bichat-label block truncate">{getArtifactName(artifact, t)}</span>
                    <span class="bichat-meta block truncate">{details(artifact)}</span>
                  </span>
                </button>
              </li>)}</For>
          </ul>
        </section>)}</For>
    </Show>);
}
