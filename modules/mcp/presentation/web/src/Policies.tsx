import { For, Show, createEffect, createResource, createSignal, on } from 'solid-js'
import { Badge, Button, Checkbox, ConfirmationDialog, Input, Textarea, type BadgeVariant } from '@iota-uz/sdk/solid-ui'
import type { AutonomyMode, PoliciesResponse, PolicyDefaults, PolicyRule, PolicyRuleInput, StandingGrant } from './api'
import { AutonomySelect } from './Connections'
import { useMCP } from './context'
import { absoluteTime, errorText, opLabel, relativeTime } from './model'
import { Empty, LoadState, Notice, PageHeader, Section, createNotice } from './ui'

/** The preset cards: the mode each one sets. */
export const PRESETS: { mode: 'auto' | 'auto_guarded' | 'approve'; recommended?: boolean }[] = [
  { mode: 'auto' },
  { mode: 'auto_guarded', recommended: true },
  { mode: 'approve' },
]

/** The auto_guarded thresholds a tenant starts with (pkg/mcp/changes.DefaultAutoGuardedConfig). */
export const GUARDED_DEFAULTS: Required<Pick<PolicyDefaults, 'max_batch_size' | 'max_amount_minor_by_currency' | 'approval_ops'>> = {
  max_batch_size: 100,
  max_amount_minor_by_currency: { UZS: 1_000_000_000, USD: 100_000 },
  approval_ops: ['delete'],
}

/** Minor units per major unit (tiyin, cents): the amounts are edited in major units. */
const MINOR = 100
const modeVariant: Record<AutonomyMode, BadgeVariant> = { auto: 'green', auto_guarded: 'blue', draft: 'gray', approve: 'yellow' }

const withGuardrails = (d: PolicyDefaults): PolicyDefaults => ({
  ...d,
  max_batch_size: d.max_batch_size ?? GUARDED_DEFAULTS.max_batch_size,
  max_amount_minor_by_currency: d.max_amount_minor_by_currency ?? GUARDED_DEFAULTS.max_amount_minor_by_currency,
  approval_ops: d.approval_ops ?? GUARDED_DEFAULTS.approval_ops,
})

export function Policies() {
  const { client, t, lang } = useMCP()
  const [data, { refetch, mutate }] = createResource<PoliciesResponse>(() => client.policies())
  // Read only when loaded: reading a resource in its error state throws.
  const loaded = () => (data.error ? undefined : data.latest)
  const [draft, setDraft] = createSignal<PolicyDefaults>(withGuardrails({ mode: 'auto_guarded' }))
  const [saving, setSaving] = createSignal(false)
  const [deletingRule, setDeletingRule] = createSignal<PolicyRule>()
  const [revokingGrant, setRevokingGrant] = createSignal<StandingGrant>()
  const [busy, setBusy] = createSignal(false)
  const notice = createNotice()

  createEffect(on(() => loaded()?.defaults, (d) => { if (d) setDraft(withGuardrails(d)) }))
  const dirty = () => JSON.stringify(draft()) !== JSON.stringify(loaded() ? withGuardrails(loaded()!.defaults) : undefined)
  const amounts = () => Object.entries(draft().max_amount_minor_by_currency ?? {})
  const setAmount = (currency: string, major: string) =>
    setDraft((d) => {
      const next = { ...(d.max_amount_minor_by_currency ?? {}) }
      if (major === '') delete next[currency]
      else next[currency] = Math.max(0, Math.round(Number(major) * MINOR))
      return { ...d, max_amount_minor_by_currency: next }
    })
  const approveDeletes = () => (draft().approval_ops ?? []).includes('delete')

  const saveDefaults = async () => {
    setSaving(true)
    try {
      await client.savePolicy({ defaults: draft() })
      mutate((d) => d && { ...d, defaults: { ...draft() } })
      notice.ok(t('policies.saved'))
    } catch (err) {
      notice.fail(t('common.action_failed', { error: errorText(err) }))
    } finally {
      setSaving(false)
    }
  }

  /** Runs a request; true when it went through (a failure is shown and the form keeps its input). */
  const run = async (fn: () => Promise<unknown>, done: () => void): Promise<boolean> => {
    setBusy(true)
    try { await fn(); done(); return true } catch (err) { notice.fail(t('common.action_failed', { error: errorText(err) })); return false } finally { setBusy(false) }
  }

  const grantTitle = (g: StandingGrant) =>
    [g.entity || '*', g.op ? opLabel(t, g.op) : '*'].join(' · ') + (g.max_batch ? ` · ≤ ${g.max_batch}` : '')

  return (
    <div class="space-y-6">
      <PageHeader title={t('policies.title')} lead={t('policies.lead')} />
      <Notice notice={notice.notice()} onDismiss={notice.clear} />
      <LoadState loading={data.loading && !loaded()} error={data.error ? errorText(data.error) : undefined} retry={refetch}>
        <Show when={loaded()}>
          {(d) => (
            <>
              <div role="radiogroup" aria-label={t('policies.title')} class="grid gap-3 md:grid-cols-3">
                <For each={PRESETS}>
                  {(p) => {
                    const selected = () => draft().mode === p.mode
                    return (
                      <button
                        type="button"
                        role="radio"
                        aria-checked={selected()}
                        class={`relative flex flex-col gap-2 rounded-xl border-2 bg-surface-600 p-4 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 ${selected() ? 'border-primary-500 shadow-sm' : 'border-subtle hover:border-primary-500/40'}`}
                        onClick={() => setDraft((x) => (p.mode === 'auto_guarded' ? withGuardrails({ ...x, mode: p.mode }) : { ...x, mode: p.mode }))}
                      >
                        <span class="flex items-center justify-between gap-2">
                          <span class="font-medium text-100">{t(`policies.preset.${p.mode}`)}</span>
                          <span class={`grid h-5 w-5 place-items-center rounded-full border-2 ${selected() ? 'border-primary-500 bg-primary-500 text-white' : 'border-subtle'}`} aria-hidden="true">
                            <Show when={selected()}><span class="text-[10px]">✓</span></Show>
                          </span>
                        </span>
                        <Show when={p.recommended}><Badge variant="blue" class="self-start">{t('policies.recommended')}</Badge></Show>
                        <span class="text-sm text-300">{t(`policies.preset.${p.mode}.text`)}</span>
                      </button>
                    )
                  }}
                </For>
              </div>

              <Show when={draft().mode === 'auto_guarded'}>
                <Section title={t('policies.guardrails')}>
                  <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
                    <Input
                      type="number"
                      min={1}
                      label={t('policies.max_records')}
                      addonRight={<span class="px-2 text-sm text-300">{t('policies.max_records_unit')}</span>}
                      value={draft().max_batch_size ?? ''}
                      onInput={(e) => setDraft((x) => ({ ...x, max_batch_size: e.currentTarget.value ? Math.max(1, Math.round(Number(e.currentTarget.value))) : null }))}
                    />
                    <For each={amounts()}>
                      {([currency, minor]) => (
                        <Input
                          type="number"
                          min={0}
                          label={t('policies.max_amount')}
                          addonRight={<span class="px-2 font-mono text-sm text-300">{currency}</span>}
                          value={minor / MINOR}
                          onInput={(e) => setAmount(currency, e.currentTarget.value)}
                        />
                      )}
                    </For>
                  </div>
                  <div class="mt-4">
                    <Checkbox
                      label={t('policies.approve_deletes')}
                      checked={approveDeletes()}
                      onChange={(e) => {
                        const on = e.currentTarget.checked
                        setDraft((x) => ({ ...x, approval_ops: on ? [...new Set([...(x.approval_ops ?? []), 'delete'])] : (x.approval_ops ?? []).filter((o) => o !== 'delete') }))
                      }}
                    />
                  </div>
                </Section>
              </Show>

              <div class="flex justify-end">
                <Button loading={saving()} disabled={!dirty()} onClick={() => void saveDefaults()}>{t('common.save')}</Button>
              </div>

              <RulesSection
                rules={d().rules}
                onAdd={(rule) => run(
                  async () => {
                    const saved = await client.savePolicy({ rule })
                    const record = saved && typeof saved === 'object' && 'rule' in saved ? (saved as { rule: PolicyRule }).rule : undefined
                    if (record) mutate((x) => x && { ...x, rules: [...x.rules, record] })
                    else await refetch()
                  },
                  () => notice.ok(t('policies.saved')),
                )}
                onDelete={setDeletingRule}
              />

              <Section title={t('policies.grants')} lead={t('policies.grants_lead')}>
                <Show when={d().grants.length} fallback={<Empty title={t('policies.grants_empty')} icon="⚿" />}>
                  <ul class="-my-3 divide-y divide-subtle">
                    <For each={d().grants}>
                      {(g) => (
                        <li class="flex flex-col gap-2 py-3 sm:flex-row sm:items-center sm:justify-between">
                          <div class="min-w-0 space-y-1">
                            <p class="text-sm font-medium text-100">{grantTitle(g)}</p>
                            <div class="flex flex-wrap gap-x-2 text-xs text-300">
                              <Show when={g.client_name || g.client_id}><span>✦ {g.client_name || g.client_id}</span></Show>
                              <Show when={g.max_amount_minor != null}><span class="tabular-nums">≤ {(g.max_amount_minor ?? 0) / MINOR} {g.currency ?? ''}</span></Show>
                              <Show when={g.created_by}><span>{g.created_by}</span></Show>
                              <Show when={g.expires_at}><span title={absoluteTime(g.expires_at, lang)}>{t('policies.grant_expires', { when: relativeTime(g.expires_at, lang) })}</span></Show>
                            </div>
                          </div>
                          <Button size="sm" variant="danger" class="self-start sm:self-auto" onClick={() => setRevokingGrant(g)}>{t('common.revoke')}</Button>
                        </li>
                      )}
                    </For>
                  </ul>
                </Show>
              </Section>
            </>
          )}
        </Show>
      </LoadState>

      <ConfirmationDialog
        open={Boolean(deletingRule())}
        onOpenChange={(o) => !o && setDeletingRule(undefined)}
        heading={`${t('common.delete')} “${deletingRule()?.description || deletingRule()?.expression || ''}”?`}
        confirmText={t('common.delete')}
        cancelText={t('common.cancel')}
        closeLabel={t('common.close')}
        danger
        busy={busy()}
        onConfirm={() => {
          const r = deletingRule()
          if (r) void run(() => client.deleteRule(r.id), () => { mutate((x) => x && { ...x, rules: x.rules.filter((y) => y.id !== r.id) }); setDeletingRule(undefined) })
        }}
      />
      <ConfirmationDialog
        open={Boolean(revokingGrant())}
        onOpenChange={(o) => !o && setRevokingGrant(undefined)}
        heading={`${t('common.revoke')}: ${revokingGrant() ? grantTitle(revokingGrant()!) : ''}?`}
        text={t('policies.grants_lead')}
        confirmText={t('common.revoke')}
        cancelText={t('common.cancel')}
        closeLabel={t('common.close')}
        danger
        busy={busy()}
        onConfirm={() => {
          const g = revokingGrant()
          if (g) void run(() => client.revokeGrant(g.id), () => { mutate((x) => x && { ...x, grants: x.grants.filter((y) => y.id !== g.id) }); setRevokingGrant(undefined) })
        }}
      />
    </div>
  )
}

function RulesSection(props: { rules: PolicyRule[]; onAdd: (rule: PolicyRuleInput) => Promise<boolean>; onDelete: (r: PolicyRule) => void }) {
  const { t } = useMCP()
  const [description, setDescription] = createSignal('')
  const [expression, setExpression] = createSignal('')
  const [mode, setMode] = createSignal<AutonomyMode>('approve')
  const [error, setError] = createSignal<string>()
  const [adding, setAdding] = createSignal(false)

  const submit = async (e: Event) => {
    e.preventDefault()
    if (!description().trim() || !expression().trim()) { setError(t('policies.rule_required')); return }
    setError(undefined)
    setAdding(true)
    try {
      if (await props.onAdd({ description: description().trim(), expression: expression().trim(), mode: mode() })) {
        setDescription('')
        setExpression('')
      }
    } finally {
      setAdding(false)
    }
  }

  return (
    <Section title={t('policies.rules')} lead={t('policies.rules_lead')}>
      <div class="space-y-4">
        <Show when={props.rules.length} fallback={<p class="text-sm text-300">{t('policies.rules_empty')}</p>}>
          <div class="-mx-4 overflow-x-auto sm:mx-0">
            <table class="min-w-full text-sm">
              <thead class="text-left text-xs uppercase tracking-wide text-300">
                <tr>
                  <th scope="col" class="px-4 py-2 font-medium sm:pl-0">{t('policies.rule_name')}</th>
                  <th scope="col" class="px-4 py-2 font-medium">{t('policies.rule_expression')}</th>
                  <th scope="col" class="px-4 py-2 font-medium">{t('policies.rule_effect')}</th>
                  <th scope="col" class="px-4 py-2"><span class="sr-only">{t('common.delete')}</span></th>
                </tr>
              </thead>
              <tbody class="divide-y divide-subtle">
                <For each={props.rules}>
                  {(r) => (
                    <tr class={r.enabled === false ? 'opacity-60' : ''}>
                      <td class="px-4 py-2 sm:pl-0">
                        <div class="font-medium text-100">{r.description || '—'}</div>
                        <Show when={r.entity || r.op}><div class="text-xs text-300">{[r.entity, r.op && opLabel(t, r.op)].filter(Boolean).join(' · ')}</div></Show>
                      </td>
                      <td class="px-4 py-2"><code class="break-all rounded bg-surface-400 px-1.5 py-0.5 font-mono text-xs text-200">{r.expression}</code></td>
                      <td class="px-4 py-2"><Badge variant={modeVariant[r.mode] ?? 'gray'}>{t(`mode.${r.mode}`)}</Badge></td>
                      <td class="px-4 py-2 text-right"><Button size="xs" variant="ghost" onClick={() => props.onDelete(r)}>{t('common.delete')}</Button></td>
                    </tr>
                  )}
                </For>
              </tbody>
            </table>
          </div>
        </Show>
        <form class="grid gap-3 rounded-lg border border-dashed border-subtle p-3 md:grid-cols-[12rem_1fr_11rem_auto] md:items-end" onSubmit={(e) => void submit(e)}>
          <Input label={t('policies.rule_name')} value={description()} onInput={(e) => setDescription(e.currentTarget.value)} />
          <Textarea
            label={t('policies.rule_expression')}
            rows={1}
            class="font-mono text-sm"
            placeholder={'entity == "invoice" && amount_minor > 100000'}
            spellcheck={false}
            value={expression()}
            onInput={(e) => setExpression(e.currentTarget.value)}
          />
          <div>
            <span class="mb-1 block text-sm font-medium text-100">{t('policies.rule_effect')}</span>
            <AutonomySelect label={t('policies.rule_effect')} value={mode()} onChange={setMode} />
          </div>
          <Button type="submit" loading={adding()}>+ {t('policies.add_rule')}</Button>
          <Show when={error()}><p role="alert" class="text-sm text-red-600 md:col-span-4 dark:text-red-400">{error()}</p></Show>
        </form>
      </div>
    </Section>
  )
}
