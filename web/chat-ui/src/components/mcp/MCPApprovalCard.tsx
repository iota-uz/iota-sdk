import { For, Match, Show, Switch, createSignal } from 'solid-js';
import { MCPUndoBanner } from './MCPUndoBanner';
import { MCPCardError, mcpCardTranslator, mcpPost, mcpSafeHref, type MCPCardLabels, type MCPCardLink, type MCPFetch } from './shared';

/** The part of an MCP plan the inline card shows. */
export interface MCPApprovalPlan {
  id: string;
  plan_hash: string;
  title?: string | null;
  summary?: string | null;
  client_name?: string | null;
  change_count: number;
  policy_reasons?: string[];
  expires_at?: string | null;
}

export interface MCPApproveResult {
  status: string;
  operation_id: string;
  receipt?: { operation_id: string; applied?: number; links?: MCPCardLink[] } | null;
  error?: string | null;
}

export interface MCPApprovalCardProps {
  plan: MCPApprovalPlan;
  basePath?: string;
  /** The full plan page (default /mcp/plans/{id}). */
  planHref?: string;
  lang?: string;
  labels?: MCPCardLabels;
  fetch?: MCPFetch;
  onApproved?: (result: MCPApproveResult) => void;
  onRejected?: (note: string) => void;
  class?: string;
}

const REMEMBER_HOURS = 24;

/**
 * A compact card in the chat for a plan that waits for approval: Approve & apply (optionally remembered
 * for 24 h), Reject with a note, and a link to the full plan. After applying it turns into the undo line.
 */
export function MCPApprovalCard(props: MCPApprovalCardProps) {
  const t = mcpCardTranslator(props.lang, props.labels);
  const [phase, setPhase] = createSignal<'pending' | 'applying' | 'rejecting' | 'applied' | 'rejected'>('pending');
  const [remember, setRemember] = createSignal(false);
  const [noteOpen, setNoteOpen] = createSignal(false);
  const [note, setNote] = createSignal('');
  const [error, setError] = createSignal<string>();
  const [result, setResult] = createSignal<MCPApproveResult>();
  const planPath = () => `/plans/${encodeURIComponent(props.plan.id)}`;
  const href = () => mcpSafeHref(props.planHref) ?? `/mcp/plans/${encodeURIComponent(props.plan.id)}`;
  const fail = (err: unknown) =>
    setError(err instanceof MCPCardError && err.status === 409 ? t('stale') : t('failed', { error: err instanceof Error ? err.message : String(err) }));

  const approve = async () => {
    setPhase('applying');
    setError(undefined);
    try {
      const res = await mcpPost<MCPApproveResult>(props.fetch, props.basePath, `${planPath()}/approve`, {
        plan_hash: props.plan.plan_hash,
        ...(remember() ? { remember_grant: { ttl_hours: REMEMBER_HOURS } } : {}),
      });
      if (res.error) throw new Error(res.error);
      setResult(res);
      setPhase('applied');
      props.onApproved?.(res);
    } catch (err) {
      setPhase('pending');
      fail(err);
    }
  };

  const reject = async () => {
    setPhase('rejecting');
    setError(undefined);
    try {
      await mcpPost(props.fetch, props.basePath, `${planPath()}/reject`, { note: note().trim() });
      setPhase('rejected');
      props.onRejected?.(note().trim());
    } catch (err) {
      setPhase('pending');
      fail(err);
    }
  };

  const busy = () => phase() === 'applying' || phase() === 'rejecting';
  const count = () => (props.plan.change_count === 1 ? t('change', { n: 1 }) : t('changes', { n: props.plan.change_count }));

  return (
    <Switch>
      <Match when={phase() === 'applied' && result()}>
        {(r) => (
          <MCPUndoBanner
            operationId={r().operation_id}
            summary={props.plan.title || props.plan.summary || count()}
            links={r().receipt?.links}
            clientName={props.plan.client_name ?? undefined}
            basePath={props.basePath}
            lang={props.lang}
            labels={props.labels}
            fetch={props.fetch}
            class={props.class}
          />
        )}
      </Match>
      <Match when={true}>
        <section
          class={`my-2 max-w-xl overflow-hidden rounded-xl border border-amber-200 bg-white shadow-sm dark:border-amber-900/60 dark:bg-gray-900 ${props.class ?? ''}`}
          aria-label={t('approvalTitle')}
          data-mcp-plan={props.plan.id}
        >
          <header class="flex items-center justify-between gap-2 border-b border-amber-100 bg-amber-50/70 px-3 py-2 dark:border-amber-900/40 dark:bg-amber-950/30">
            <span class="text-xs font-medium uppercase tracking-wide text-amber-800 dark:text-amber-300">⚑ {t('approvalTitle')}</span>
            <span class="text-xs text-gray-500 dark:text-gray-400">{count()}</span>
          </header>
          <div class="space-y-2 px-3 py-2.5">
            <p class="text-sm font-medium text-gray-900 dark:text-gray-100">{props.plan.title || props.plan.summary || count()}</p>
            <Show when={props.plan.title && props.plan.summary}><p class="text-sm text-gray-600 dark:text-gray-400">{props.plan.summary}</p></Show>
            <Show when={props.plan.policy_reasons?.length}>
              <ul class="space-y-0.5 text-xs text-amber-800 dark:text-amber-300"><For each={props.plan.policy_reasons}>{(r) => <li>• {r}</li>}</For></ul>
            </Show>
            <Show when={props.plan.client_name}><p class="text-xs text-gray-500 dark:text-gray-400">✦ {t('byAgent')} {props.plan.client_name}</p></Show>
            <Show when={phase() === 'rejected'}><p role="status" class="text-sm font-medium text-gray-600 dark:text-gray-300">{t('rejected')}</p></Show>
            <Show when={error()}><p role="alert" class="text-xs text-red-600 dark:text-red-400">{error()}</p></Show>
            <Show when={noteOpen() && phase() !== 'rejected'}>
              <label class="block space-y-1">
                <span class="text-xs text-gray-600 dark:text-gray-400">{t('noteLabel')}</span>
                <textarea
                  class="w-full rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-sm text-gray-900 focus:border-primary-500 focus:outline-none focus:ring-2 focus:ring-primary-500/30 dark:border-gray-700 dark:bg-gray-800 dark:text-gray-100"
                  rows={2}
                  maxLength={1000}
                  value={note()}
                  onInput={(e) => setNote(e.currentTarget.value)}
                />
              </label>
            </Show>
          </div>
          <Show when={phase() !== 'rejected'}>
            <footer class="flex flex-col gap-2 border-t border-gray-100 px-3 py-2 dark:border-gray-800 sm:flex-row sm:items-center sm:justify-between">
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
                <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs text-gray-600 dark:text-gray-400">
                  <input type="checkbox" class="h-3.5 w-3.5 rounded border-gray-300 text-primary-600 focus:ring-primary-500 dark:border-gray-600" checked={remember()} disabled={busy()} onChange={(e) => setRemember(e.currentTarget.checked)} />
                  {t('rememberDay')}
                </label>
                <a href={href()} class="text-xs text-primary-600 hover:underline dark:text-primary-400">{t('fullPlan')} →</a>
              </div>
              <div class="flex gap-2">
                <Show
                  when={noteOpen()}
                  fallback={
                    <button type="button" class="rounded-lg px-3 py-1.5 text-sm font-medium text-gray-700 hover:bg-gray-100 disabled:opacity-60 dark:text-gray-300 dark:hover:bg-gray-800" disabled={busy()} onClick={() => setNoteOpen(true)}>
                      {t('reject')}
                    </button>
                  }
                >
                  <button type="button" class="rounded-lg px-3 py-1.5 text-sm text-gray-600 hover:bg-gray-100 dark:text-gray-400 dark:hover:bg-gray-800" disabled={busy()} onClick={() => setNoteOpen(false)}>{t('cancel')}</button>
                  <button type="button" class="rounded-lg bg-red-600 px-3 py-1.5 text-sm font-medium text-white hover:bg-red-700 disabled:opacity-60" disabled={busy()} aria-busy={phase() === 'rejecting' || undefined} onClick={() => void reject()}>
                    {t('sendReject')}
                  </button>
                </Show>
                <Show when={!noteOpen()}>
                  <button
                    type="button"
                    class="rounded-lg bg-primary-600 px-3 py-1.5 text-sm font-medium text-white shadow-sm hover:bg-primary-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500/50 disabled:opacity-60"
                    disabled={busy()}
                    aria-busy={phase() === 'applying' || undefined}
                    onClick={() => void approve()}
                  >
                    {phase() === 'applying' ? t('applying') : t('approve')}
                  </button>
                </Show>
              </div>
            </footer>
          </Show>
        </section>
      </Match>
    </Switch>
  );
}
