/** Trace of one answer for developers. Its terms are the ones used by the tracing tools, so they are not translated. */
import { For, Show } from 'solid-js';
import { CaretRight } from '../icons';
import type { DebugTrace, StreamToolPayload } from '../types';
import { hasDebugTrace, hasMeaningfulUsage } from '../utils/debugTrace';
import { calculateCompletionTokensPerSecond, formatDuration, formatGenerationDuration } from '../utils/debugMetrics';
import { formatNumber } from '../utils/format';
import { CopyButton } from './CopyButton';
export interface DebugPanelProps {
    trace?: DebugTrace;
}
function httpUrl(value: string | undefined): string | undefined {
    try {
        const url = new URL(value?.trim() ?? '');
        return ['http:', 'https:'].includes(url.protocol) ? url.href : undefined;
    }
    catch {
        return undefined;
    }
}
function DebugText(props: {
    label: string;
    text?: string;
}) {
    return (<Show when={props.text}>
      <div>
        <div class="flex items-center justify-between"><span class="bichat-meta">{props.label}</span><CopyButton text={props.text}/></div>
        <pre class="bichat-code bichat-fill m-0 max-h-60 overflow-auto whitespace-pre-wrap break-words rounded-lg p-3 text-xs leading-relaxed">{props.text}</pre>
      </div>
    </Show>);
}
function DebugTool(props: {
    tool: StreamToolPayload;
}) {
    const state = () => props.tool.error ? 'error' : props.tool.result ? 'success' : 'pending';
    return (<details class="bichat-disclosure">
      <summary class="bichat-row flex items-center gap-2 px-2 py-1.5">
        <CaretRight size={12} class="bichat-disclosure-caret"/>
        <span class={`bichat-dot ${state() === 'pending' ? '' : `bichat-dot--${state()}`}`} role="img" aria-label={state()}/>
        <span class="bichat-label min-w-0 flex-1 truncate font-mono">{props.tool.name}</span>
        <Show when={props.tool.durationMs !== undefined}><span class="bichat-meta">{formatDuration(props.tool.durationMs!)}</span></Show>
      </summary>
      <div class="flex flex-col gap-2 pb-2 pl-7 pr-2">
        <DebugText label="Arguments" text={props.tool.arguments}/>
        <DebugText label="Result" text={props.tool.result}/>
        <DebugText label="Error" text={props.tool.error}/>
      </div>
    </details>);
}
export function DebugPanel(props: DebugPanelProps) {
    const trace = () => props.trace && hasDebugTrace(props.trace) ? props.trace : undefined;
    const rows = (): Array<[
        label: string,
        value: string
    ]> => {
        const current = trace();
        if (!current)
            return [];
        const usage = hasMeaningfulUsage(current.usage) ? current.usage : undefined;
        const speed = calculateCompletionTokensPerSecond(current.usage, current.generationMs);
        const attempt = current.attempts?.at(-1);
        const count = (value: number | undefined) => value ? formatNumber(value, 'en') : '';
        const entries: Array<[
            string,
            string
        ]> = [
            ['Model', [attempt?.model, attempt?.provider, attempt?.finishReason].filter(Boolean).join(' · ')],
            ['Generation', [current.generationMs ? formatGenerationDuration(current.generationMs) : '', speed === null ? '' : `${speed.toFixed(1)} tok/s`].filter(Boolean).join(' · ')],
            ['Prompt tokens', count(usage?.promptTokens)],
            ['Completion tokens', count(usage?.completionTokens)],
            ['Cached tokens', count(usage?.cachedTokens)],
            ['Total tokens', count(usage?.totalTokens)],
            ['Attempts / spans / events', [current.attempts, current.spans, current.events].some((list) => list?.length) ? [current.attempts, current.spans, current.events].map((list) => list?.length ?? 0).join(' / ') : ''],
            ['Observation', current.observationReason ?? ''],
        ];
        return entries.filter(([, value]) => value !== '');
    };
    const ids = () => ([['Trace', trace()?.traceId?.trim()], ['Session', trace()?.sessionId?.trim()]] as const).filter((entry): entry is readonly [
        'Trace' | 'Session',
        string
    ] => Boolean(entry[1]));
    return (<section class="bichat-card mt-2 p-3" aria-label="Debug">
      <div class="flex items-center justify-between gap-2">
        <h3 class="bichat-section-label m-0">Debug</h3>
        <Show when={trace()}><CopyButton text={JSON.stringify(trace(), null, 2)} label="Copy trace"/></Show>
      </div>
      <Show when={trace()} fallback={<p class="bichat-label bichat-text-2 m-0 mt-1">No trace was recorded for this answer.</p>}>{(current) => (<div class="mt-1 flex flex-col gap-3">
          <dl class="bichat-facts">
            <For each={rows()}>{([label, value]) => <><dt>{label}</dt><dd>{value}</dd></>}</For>
            <For each={ids()}>{([label, value]) => <><dt>{label}</dt><dd class="flex min-w-0 items-center gap-1"><span class="truncate font-mono" title={value}>{value}</span><CopyButton text={value} label={`Copy ${label.toLowerCase()} ID`}/></dd></>}</For>
          </dl>
          <Show when={httpUrl(current().traceUrl)}>{(url) => <a href={url()} target="_blank" rel="noopener noreferrer" class="bichat-link bichat-label self-start">Open in Langfuse</a>}</Show>
          <DebugText label="Reasoning" text={current().thinking}/>
          <Show when={current().tools.length > 0}>
            <div>
              <h4 class="bichat-section-label m-0 mb-1">Tool calls · {current().tools.length}</h4>
              <For each={current().tools}>{(tool) => <DebugTool tool={tool}/>}</For>
            </div>
          </Show>
        </div>)}</Show>
    </section>);
}
export default DebugPanel;
