import { For, Match, Show, Switch } from 'solid-js';
import { DownloadSimple } from '../icons';
import type { CodeOutput } from '../types';
import { formatBytes } from '../utils/format';
import { useTranslation } from '../hooks/useTranslation';
interface CodeOutputsPanelProps {
    outputs: CodeOutput[];
}
function toBase64(value: string): string {
    // btoa() only supports Latin1, so encode the UTF-8 bytes.
    return btoa(Array.from(new TextEncoder().encode(value), byte => String.fromCharCode(byte)).join(''));
}
function outputUrl(output: CodeOutput): string {
    if (output.type === 'image') {
        return output.content.startsWith('data:') ? output.content : `data:${output.mimeType || 'image/png'};base64,${output.content}`;
    }
    return `data:${output.mimeType || 'text/plain'};base64,${toBase64(output.content)}`;
}
function OutputFile(props: { output: CodeOutput }) {
    const { t, locale } = useTranslation();
    return (<Show when={props.output.filename}>
      <a href={outputUrl(props.output)} download={props.output.filename} title={t('BiChat.Artifacts.Download')} class="mt-1.5 inline-flex max-w-full items-center gap-1.5 bichat-label bichat-link">
        <DownloadSimple size={14}/>
        <span class="truncate">{props.output.filename}</span>
        <Show when={props.output.sizeBytes}><span class="flex-shrink-0 font-normal bichat-meta">{formatBytes(props.output.sizeBytes!, locale)}</span></Show>
      </a>
    </Show>);
}
function CodeOutputsPanel(props: CodeOutputsPanelProps) {
    const { t } = useTranslation();
    return (<Show when={props.outputs?.length}>
      <section class="space-y-3" aria-label={t('BiChat.CodeOutput.Title')}>
        <h4 class="bichat-section-label">{t('BiChat.CodeOutput.Title')}</h4>
        <For each={props.outputs}>{output => (<div class="min-w-0">
            <Switch>
              <Match when={output.type === 'image'}>
                <img src={outputUrl(output)} alt={output.filename || t('BiChat.CodeOutput.CodeOutput')} class="block max-h-[28rem] max-w-full rounded-lg border bichat-line-subtle"/>
                <OutputFile output={output}/>
              </Match>
              <Match when={output.type === 'text'}>
                <pre class="m-0 max-h-80 overflow-auto rounded-lg px-3 py-2.5 font-mono text-xs leading-relaxed bichat-fill bichat-text">{output.content}</pre>
                <OutputFile output={output}/>
              </Match>
              <Match when={output.type === 'error'}>
                <p class="bichat-note"><span class="bichat-dot bichat-dot--error" aria-hidden="true"/><span class="font-medium bichat-text">{t('BiChat.CodeOutput.Failed')}</span></p>
                <pre class="m-0 mt-1.5 max-h-60 overflow-auto whitespace-pre-wrap rounded-lg px-3 py-2.5 font-mono text-xs leading-relaxed bichat-fill bichat-text-2">{output.content}</pre>
              </Match>
            </Switch>
          </div>)}</For>
      </section>
    </Show>);
}
export { CodeOutputsPanel };
export default CodeOutputsPanel;
