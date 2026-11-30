import { Show, createSignal, onCleanup } from 'solid-js'
import { createTranslator, type HostTranslate, type Messages } from './i18n'
import { agentRef, copyText } from './model'

export interface CopyAgentRefProps {
  entity: string
  id: string
  /** ref copies app://<entity>/<id>; prompt copies a sentence telling the agent to read it fresh. */
  mode?: 'ref' | 'prompt'
  /** The prompt to copy instead of the built-in one; {ref} is replaced by the reference. */
  prompt?: string
  /** The chip's text; the reference itself by default. */
  label?: string
  lang?: string
  messages?: Partial<Messages>
  t?: HostTranslate
  class?: string
  onCopied?: (text: string) => void
}

/**
 * A chip that copies the canonical agent reference of a record (app://<entity>/<id>) or a prompt built
 * on it. The prompt points the agent at the live record instead of pasting its contents, so what the
 * agent reads is never stale. Works on any page: it needs no provider.
 */
export function CopyAgentRef(props: CopyAgentRefProps) {
  const t = createTranslator({ lang: props.lang ?? (typeof document === 'undefined' ? 'en' : document.documentElement.lang), messages: props.messages, t: props.t })
  const [copied, setCopied] = createSignal(false)
  let timer: ReturnType<typeof setTimeout> | undefined
  onCleanup(() => clearTimeout(timer))
  const ref = () => agentRef(props.entity, props.id)
  const text = () => {
    if (props.mode !== 'prompt') return ref()
    return props.prompt ? props.prompt.split('{ref}').join(ref()) : t('ref.prompt', { ref: ref() })
  }
  const copy = async () => {
    try {
      await copyText(text())
      setCopied(true)
      props.onCopied?.(text())
      clearTimeout(timer)
      timer = setTimeout(() => setCopied(false), 2000)
    } catch {
      setCopied(false)
    }
  }
  const title = () => (props.mode === 'prompt' ? t('ref.copy_prompt') : t('ref.copy'))
  return (
    <button
      type="button"
      class={`group inline-flex max-w-full items-center gap-1.5 rounded-full border border-subtle bg-surface-500 px-2.5 py-1 font-mono text-xs text-200 transition-colors hover:border-primary-500 hover:text-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 ${props.class ?? ''}`}
      title={title()}
      aria-label={`${title()}: ${ref()}`}
      onClick={() => void copy()}
    >
      <span class="text-primary-600 dark:text-primary-400" aria-hidden="true">✦</span>
      <span class="truncate">{props.label ?? ref()}</span>
      <span class="shrink-0 font-sans text-[11px] text-300 group-hover:text-200" aria-live="polite">
        <Show when={copied()} fallback={t('common.copy')}>{t('common.copied')} ✓</Show>
      </span>
    </button>
  )
}
