/** Token usage of the session, shown above the composer in debug mode. Developer-facing, English only. */
import { For, Show, createMemo } from 'solid-js';
import type { DebugLimits, SessionDebugUsage } from '../../types';
import { calculateContextUsagePercent } from '../../utils/debugMetrics';
import { formatNumber } from '../../utils/format';
interface DebugStatsPanelProps {
    debugSessionUsage?: SessionDebugUsage;
    debugLimits?: DebugLimits | null;
}
export function DebugStatsPanel(props: DebugStatsPanelProps) {
    const usage = () => props.debugSessionUsage;
    const effectiveMax = () => props.debugLimits?.effectiveMaxTokens ?? 0;
    const percent = createMemo(() => calculateContextUsagePercent(usage()?.latestPromptTokens ?? 0, effectiveMax()));
    const level = () => (percent() ?? 0) > 75 ? 'var(--bichat-color-error-600)' : (percent() ?? 0) > 50 ? 'var(--bichat-color-warning-600)' : 'var(--bichat-color-accent)';
    const facts = createMemo<Array<[string, number]>>(() => [
        ...((usage()?.turnsWithUsage ?? 0) > 0 ? [['Prompt', usage()?.promptTokens ?? 0], ['Completion', usage()?.completionTokens ?? 0], ['Total', usage()?.totalTokens ?? 0]] as Array<[string, number]> : []),
        ...(props.debugLimits ? [['Policy max', props.debugLimits.policyMaxTokens ?? 0], ['Model max', props.debugLimits.modelMaxTokens ?? 0]] as Array<[string, number]> : []),
    ]);
    return (<section class="bichat-card mb-2 space-y-2 px-3 py-2" data-testid="bichat-debug-stats" aria-label="Debug">
      <dl class="bichat-meta m-0 flex flex-wrap items-center gap-x-4 gap-y-1">
        <div class="bichat-text-2 font-medium">Debug</div>
        <For each={facts()} fallback={<div>No token usage yet</div>}>
          {([label, value]) => (<div class="flex gap-1.5"><dt>{label}</dt><dd class="bichat-text m-0">{formatNumber(value, 'en')}</dd></div>)}
        </For>
      </dl>
      <Show when={effectiveMax() > 0}>
        <div class="space-y-1">
          <div class="bichat-meta flex justify-between gap-2">
            <span>Context</span>
            <span>{formatNumber(usage()?.latestPromptTokens ?? 0, 'en')} / {formatNumber(effectiveMax(), 'en')}{percent() === null ? '' : ` · ${percent()!.toFixed(1)}%`}</span>
          </div>
          <div class="bichat-fill h-1 overflow-hidden rounded-full">
            <div class="h-full rounded-full" style={{ width: `${Math.min(percent() ?? 0, 100)}%`, 'background-color': level() }}/>
          </div>
        </div>
      </Show>
    </section>);
}
