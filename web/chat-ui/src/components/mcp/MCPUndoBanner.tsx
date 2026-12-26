import { For, Show, createEffect, createMemo, createSignal, on } from 'solid-js';
import { ArrowUUpLeft } from '../../icons';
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
  const translator = createMemo(() => mcpCardTranslator(props.lang, props.labels));
  const t: ReturnType<typeof translator> = (key, vars) => translator()(key, vars);
  const [state, setState] = createSignal<'applied' | 'undoing' | 'undone'>(props.undone ? 'undone' : 'applied');
  const [error, setError] = createSignal<string>();
  createEffect(on(() => [props.operationId, props.undone] as const, ([, undone]) => setState(undone ? 'undone' : 'applied'), { defer: true }));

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
    <div role="status" class={`bichat-card ${state() === 'undone' ? '' : 'bichat-wash--success'} my-2 flex max-w-xl items-center gap-3 px-4 py-2.5 ${props.class ?? ''}`} data-mcp-operation={props.operationId}>
      <div class="min-w-0 flex-1 space-y-0.5">
        <p class="bichat-note m-0">
          <span class={`bichat-dot ${state() === 'undone' ? '' : 'bichat-dot--success'}`} aria-hidden="true"/>
          <span class="min-w-0 break-words">
            <span class="bichat-text font-medium">{state() === 'undone' ? t('undone') : t('applied')}</span>{' · '}
            <span>{props.summary}</span>
          </span>
        </p>
        <Show when={props.clientName || props.links?.length}>
          <p class="bichat-meta m-0 flex flex-wrap gap-x-3" style={{ 'padding-left': '1.0625rem' }}>
            <Show when={props.clientName}><span>{t('byAgent')} {props.clientName}</span></Show>
            <For each={props.links}>
              {(l) => <Show when={mcpSafeHref(l.href)} fallback={<span>{l.label}</span>}>{(href) => <a href={href()} class="bichat-link">{l.label}</a>}</Show>}
            </For>
          </p>
        </Show>
        <Show when={error()}><p role="alert" class="bichat-note m-0"><span class="bichat-dot bichat-dot--error" aria-hidden="true"/>{error()}</p></Show>
      </div>
      <Show when={props.undoable !== false && state() !== 'undone'}>
        <button type="button" class="bichat-btn bichat-btn--secondary shrink-0" disabled={state() === 'undoing'} aria-busy={state() === 'undoing' || undefined} onClick={() => void undo()}>
          <ArrowUUpLeft size={14}/>{t('undo')}
        </button>
      </Show>
    </div>
  );
}
