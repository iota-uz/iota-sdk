import { For, Show, createSignal } from 'solid-js';
import { mcpCardTranslator, mcpPost, mcpSafeHref, type MCPCardLabels, type MCPCardLink, type MCPFetch } from './shared';

export interface MCPUndoBannerProps {
  /** The applied operation; Undo calls POST {basePath}/api/operations/{operationId}/undo. */
  operationId: string;
  summary: string;
  links?: MCPCardLink[];
  clientName?: string;
  /** Hides the Undo button (an operation the server cannot reverse). */
  undoable?: boolean;
  /** Starts in the undone state (history replay). */
  undone?: boolean;
  basePath?: string;
  lang?: string;
  labels?: MCPCardLabels;
  fetch?: MCPFetch;
  onUndone?: (result: { status: string; undo_operation_id: string }) => void;
  class?: string;
}

/** A subtle inline line after an agent applied changes: what changed, deep links, and one-click Undo. */
export function MCPUndoBanner(props: MCPUndoBannerProps) {
  const t = mcpCardTranslator(props.lang, props.labels);
  const [state, setState] = createSignal<'applied' | 'undoing' | 'undone'>(props.undone ? 'undone' : 'applied');
  const [error, setError] = createSignal<string>();

  const undo = async () => {
    setState('undoing');
    setError(undefined);
    try {
      const res = await mcpPost<{ status: string; undo_operation_id: string }>(props.fetch, props.basePath, `/operations/${encodeURIComponent(props.operationId)}/undo`);
      setState('undone');
      props.onUndone?.(res);
    } catch (err) {
      setState('applied');
      setError(t('failed', { error: err instanceof Error ? err.message : String(err) }));
    }
  };

  return (
    <div
      role="status"
      class={`my-2 flex flex-col gap-1.5 rounded-lg border px-3 py-2 text-sm sm:flex-row sm:items-center sm:justify-between ${state() === 'undone' ? 'border-gray-200 bg-gray-50 text-gray-500 dark:border-gray-700 dark:bg-gray-800/50 dark:text-gray-400' : 'border-emerald-200 bg-emerald-50/70 text-gray-800 dark:border-emerald-900/60 dark:bg-emerald-950/30 dark:text-gray-200'} ${props.class ?? ''}`}
      data-mcp-operation={props.operationId}
    >
      <div class="min-w-0 space-y-0.5">
        <div class="flex flex-wrap items-center gap-x-2">
          <span class={`font-medium ${state() === 'undone' ? '' : 'text-emerald-700 dark:text-emerald-300'}`}>{state() === 'undone' ? t('undone') : t('applied')}</span>
          <span class={state() === 'undone' ? 'line-through' : ''}>{props.summary}</span>
          <Show when={props.clientName}><span class="text-xs text-gray-500 dark:text-gray-400">· {t('byAgent')} {props.clientName}</span></Show>
        </div>
        <Show when={props.links?.length}>
          <div class="flex flex-wrap gap-x-3 text-xs">
            <For each={props.links}>
              {(l) => (
                <Show when={mcpSafeHref(l.href)} fallback={<span>{l.label}</span>}>
                  {(href) => <a href={href()} class="text-primary-600 hover:underline dark:text-primary-400">{l.label} ↗</a>}
                </Show>
              )}
            </For>
          </div>
        </Show>
        <Show when={error()}><p role="alert" class="text-xs text-red-600 dark:text-red-400">{error()}</p></Show>
      </div>
      <Show when={props.undoable !== false && state() !== 'undone'}>
        <button
          type="button"
          class="inline-flex shrink-0 items-center gap-1 self-start rounded-md px-2 py-1 text-xs font-medium text-gray-700 transition-colors hover:bg-white/80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500/50 disabled:opacity-60 dark:text-gray-200 dark:hover:bg-gray-800 sm:self-auto"
          disabled={state() === 'undoing'}
          aria-busy={state() === 'undoing' || undefined}
          onClick={() => void undo()}
        >
          ↶ {t('undo')}
        </button>
      </Show>
    </div>
  );
}
