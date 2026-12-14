import { Show, splitProps, type JSX } from 'solid-js'
import { classes } from '../internal/classes'

export type CalloutTone = 'info' | 'success' | 'warning' | 'danger' | 'error' | 'neutral'
export type NoticeTone = CalloutTone

export interface CalloutProps extends Omit<JSX.HTMLAttributes<HTMLDivElement>, 'title'> {
  tone?: CalloutTone
  title?: JSX.Element
  icon?: JSX.Element | false
  actions?: JSX.Element
  compact?: boolean
}

export type NoticeProps = CalloutProps

type NormalizedTone = Exclude<CalloutTone, 'error'>

const containerToneClasses: Record<NormalizedTone, string> = {
  info: 'border-blue bg-badge-blue text-100',
  success: 'border-green bg-badge-green text-100',
  warning: 'border-yellow bg-badge-yellow text-100',
  danger: 'border-pink bg-badge-pink text-100',
  neutral: 'border-default bg-surface-500 text-100',
}

const iconToneClasses: Record<NormalizedTone, string> = {
  info: 'text-blue',
  success: 'text-green',
  warning: 'text-yellow',
  danger: 'text-pink',
  neutral: 'text-200',
}

function DefaultCalloutIcon(props: { tone: NormalizedTone }) {
  if (props.tone === 'success') {
    return (
      <svg aria-hidden="true" width="18" height="18" viewBox="0 0 256 256" fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round">
        <circle cx="128" cy="128" r="96" />
        <polyline points="88 132 116 160 172 104" />
      </svg>
    )
  }
  if (props.tone === 'warning') {
    return (
      <svg aria-hidden="true" width="18" height="18" viewBox="0 0 256 256" fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round">
        <path d="M114.15 39.96 26.17 192a16 16 0 0 0 13.85 24h175.96a16 16 0 0 0 13.85-24L141.85 39.96a16 16 0 0 0-27.7 0Z" />
        <line x1="128" y1="104" x2="128" y2="144" />
        <circle cx="128" cy="180" r="8" fill="currentColor" stroke="none" />
      </svg>
    )
  }
  if (props.tone === 'danger') {
    return (
      <svg aria-hidden="true" width="18" height="18" viewBox="0 0 256 256" fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round">
        <circle cx="128" cy="128" r="96" />
        <line x1="128" y1="80" x2="128" y2="136" />
        <circle cx="128" cy="172" r="8" fill="currentColor" stroke="none" />
      </svg>
    )
  }
  return (
    <svg aria-hidden="true" width="18" height="18" viewBox="0 0 256 256" fill="none" stroke="currentColor" stroke-width="18" stroke-linecap="round" stroke-linejoin="round">
      <circle cx="128" cy="128" r="96" />
      <line x1="128" y1="120" x2="128" y2="176" />
      <circle cx="128" cy="84" r="8" fill="currentColor" stroke="none" />
    </svg>
  )
}

export function Callout(props: CalloutProps) {
  const [local, native] = splitProps(props, ['children', 'class', 'tone', 'title', 'icon', 'actions', 'compact'])
  const normalizedTone = (): NormalizedTone => {
    if (local.tone === 'error') return 'danger'
    return local.tone ?? 'info'
  }
  const defaultRole = () => {
    const tone = normalizedTone()
    if (tone === 'danger') return 'alert'
    if (tone === 'warning' || tone === 'success') return 'status'
    return 'note'
  }
  return (
    <div
      {...native}
      role={native.role ?? defaultRole()}
      data-callout={normalizedTone()}
      class={classes(
        'flex items-start gap-3 rounded-lg border text-left leading-5',
        local.compact ? 'px-3 py-2 text-xs' : 'px-4 py-3 text-sm',
        containerToneClasses[normalizedTone()],
        local.class,
      )}
    >
      <Show when={local.icon !== false}>
        <span aria-hidden="true" class={classes('mt-0.5 inline-flex shrink-0 items-center', iconToneClasses[normalizedTone()])}>
          {local.icon ?? <DefaultCalloutIcon tone={normalizedTone()} />}
        </span>
      </Show>
      <div class="min-w-0 flex-1">
        <Show when={local.title !== undefined && local.title !== ''}>
          <div class="font-semibold text-100">{local.title}</div>
        </Show>
        <Show when={local.children !== undefined && local.children !== ''}>
          <div class={classes('text-200', local.title !== undefined && local.title !== '' && 'mt-1')}>
            {local.children}
          </div>
        </Show>
        <Show when={local.actions}>
          <div class="mt-2.5 flex flex-wrap items-center gap-2">{local.actions}</div>
        </Show>
      </div>
    </div>
  )
}

export const Notice = Callout
