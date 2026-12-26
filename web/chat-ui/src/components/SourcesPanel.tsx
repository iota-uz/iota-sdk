import { createSignal, createUniqueId, For, Show } from 'solid-js';
import { CaretRight } from '../icons';
import type { Citation } from '../types';
import { safeUrl } from '../utils/safeUrl';
import { useTranslation } from '../hooks/useTranslation';
interface SourcesPanelProps {
    citations: Citation[];
}
function extractDomain(url: string): string {
    try {
        return new URL(url).hostname.replace(/^www\./, '');
    }
    catch {
        return '';
    }
}
function Source(props: { citation: Citation; index: number }) {
    const { t } = useTranslation();
    const url = () => safeUrl(props.citation.url);
    const body = () => (<>
      <span class="w-5 flex-shrink-0 text-right bichat-meta">{props.index + 1}</span>
      <span class="min-w-0 flex-1">
        <span class={`block bichat-label ${url() ? 'bichat-link' : 'font-medium bichat-text'}`}>{props.citation.title || t('BiChat.Sources.SourceN', { n: String(props.index + 1) })}</span>
        <Show when={props.citation.excerpt}><span class="line-clamp-2 bichat-label bichat-text-2">{props.citation.excerpt}</span></Show>
        <Show when={extractDomain(props.citation.url ?? '')}>{domain => <span class="block truncate bichat-meta">{domain()}</span>}</Show>
      </span>
    </>);
    return (<li>
      <Show when={url()} fallback={<div class="flex gap-2.5 px-2 py-1.5">{body()}</div>}>
        <a href={url()} target="_blank" rel="noopener noreferrer" class="bichat-row flex gap-2.5 px-2 py-1.5 no-underline">{body()}</a>
      </Show>
    </li>);
}
export function SourcesPanel(props: SourcesPanelProps) {
    const { t } = useTranslation();
    const [open, setOpen] = createSignal(false);
    const listId = createUniqueId();
    return (<Show when={props.citations?.length}>
      <div class="mt-3">
        <button type="button" onClick={() => setOpen(value => !value)} aria-expanded={open()} aria-controls={listId} class="bichat-btn bichat-btn--quiet -ml-2 px-2">
          <CaretRight size={12} weight="bold" class={`transition-transform duration-150 ${open() ? 'rotate-90' : ''}`}/>
          {t('BiChat.Sources.Title')}
          <span class="bichat-meta">{props.citations.length}</span>
        </button>
        <Show when={open()}>
          <ol id={listId} class="mt-1 max-h-80 list-none space-y-0.5 overflow-y-auto p-0">
            <For each={props.citations}>{(citation, index) => <Source citation={citation} index={index()}/>}</For>
          </ol>
        </Show>
      </div>
    </Show>);
}
