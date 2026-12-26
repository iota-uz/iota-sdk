import { For, Match, Show, Switch, createMemo, createSignal } from 'solid-js';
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
  const translator = createMemo(() => mcpCardTranslator(props.lang, props.labels));
  const t: ReturnType<typeof translator> = (key, vars) => translator()(key, vars);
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
        <section class={`bichat-card my-2 max-w-xl ${phase() === 'rejected' ? '' : 'bichat-wash--warning'} ${props.class ?? ''}`} aria-label={t('approvalTitle')} data-mcp-plan={props.plan.id}>
          <div class="space-y-1.5 px-4 pb-3 pt-3.5">
            <p class="bichat-meta m-0 flex flex-wrap items-center gap-2">
              <span class={`bichat-dot ${phase() === 'rejected' ? '' : 'bichat-dot--warning'}`} aria-hidden="true"/>
              <span role={phase() === 'rejected' ? 'status' : undefined} class={phase() === 'rejected' ? '' : 'bichat-tone-amber font-medium'}>{phase() === 'rejected' ? t('rejected') : t('approvalTitle')}</span>
              <span class="ml-auto">{count()}</span>
            </p>
            <h4 class="bichat-card-title">{props.plan.title || props.plan.summary || count()}</h4>
            <Show when={props.plan.title && props.plan.summary}><p class="bichat-label bichat-text-2 m-0">{props.plan.summary}</p></Show>
            <Show when={props.plan.policy_reasons?.length}>
              <ul class="bichat-label bichat-text m-0 list-disc space-y-0.5 pl-4"><For each={props.plan.policy_reasons}>{(r) => <li>{r}</li>}</For></ul>
            </Show>
            <Show when={props.plan.client_name}><p class="bichat-meta m-0">{t('byAgent')} {props.plan.client_name}</p></Show>
            <Show when={error()}><p role="alert" class="bichat-note m-0"><span class="bichat-dot bichat-dot--error" aria-hidden="true"/>{error()}</p></Show>
            <Show when={noteOpen() && phase() !== 'rejected'}>
              <label class="block space-y-1 pt-1">
                <span class="bichat-label bichat-text-2">{t('noteLabel')}</span>
                <textarea ref={(node) => queueMicrotask(() => node.focus())} class="bichat-input block" rows={2} maxLength={1000} value={note()} onInput={(e) => setNote(e.currentTarget.value)}/>
              </label>
            </Show>
            <Show when={!noteOpen() && phase() !== 'rejected'}>
              <label class="bichat-label bichat-text-2 inline-flex cursor-pointer items-center gap-2 pt-1">
                <input type="checkbox" class="bichat-check" checked={remember()} disabled={busy()} onChange={(e) => setRemember(e.currentTarget.checked)}/>
                {t('rememberDay')}
              </label>
            </Show>
          </div>
          <Show when={phase() !== 'rejected'}>
            <footer class="bichat-line-subtle flex flex-wrap items-center gap-2 border-t px-4 py-2.5">
              <a href={href()} class="bichat-link bichat-label mr-auto">{t('fullPlan')}</a>
              <Show
                when={noteOpen()}
                fallback={<>
                  <button type="button" class="bichat-btn" disabled={busy()} onClick={() => setNoteOpen(true)}>{t('reject')}</button>
                  <button type="button" class="bichat-btn bichat-btn--primary" disabled={busy()} aria-busy={phase() === 'applying' || undefined} onClick={() => void approve()}>
                    <Show when={phase() === 'applying'}><span class="bichat-spinner" aria-hidden="true"/></Show>
                    {phase() === 'applying' ? t('applying') : t('approve')}
                  </button>
                </>}
              >
                <button type="button" class="bichat-btn" disabled={busy()} onClick={() => setNoteOpen(false)}>{t('cancel')}</button>
                <button type="button" class="bichat-btn bichat-btn--danger" disabled={busy()} aria-busy={phase() === 'rejecting' || undefined} onClick={() => void reject()}>{t('sendReject')}</button>
              </Show>
            </footer>
          </Show>
        </section>
      </Match>
    </Switch>
  );
}
