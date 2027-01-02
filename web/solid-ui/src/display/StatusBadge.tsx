import { children, Show, splitProps, type JSX } from 'solid-js'
import { classes } from '../internal/classes'

export type StatusBadgeTone = 'neutral' | 'info' | 'success' | 'warning' | 'danger' | 'error' | 'purple'
export type StatusBadgeSize = 'sm' | 'md'

export interface StatusBadgeProps extends JSX.HTMLAttributes<HTMLSpanElement> {
  tone?: StatusBadgeTone
  size?: StatusBadgeSize
  dot?: boolean
  icon?: JSX.Element
}

const toneClasses: Record<Exclude<StatusBadgeTone, 'error'>, string> = {
  neutral: 'border-default bg-badge-gray text-200',
  info: 'border-blue bg-badge-blue text-blue',
  success: 'border-green bg-badge-green text-green',
  warning: 'border-yellow bg-badge-yellow text-yellow',
  danger: 'border-pink bg-badge-pink text-pink',
  purple: 'border-purple bg-badge-purple text-purple',
}

const sizeClasses: Record<StatusBadgeSize, string> = {
  sm: 'min-h-6 px-2.5 py-0.5 text-xs leading-5',
  md: 'min-h-7 px-3 py-1 text-sm leading-5',
}

function hasSlotContent(value: unknown): boolean {
  return value !== undefined && value !== null && value !== '' && value !== false && (!Array.isArray(value) || value.length > 0)
}

export function StatusBadge(props: StatusBadgeProps) {
  const [local, native] = splitProps(props, ['children', 'class', 'tone', 'size', 'dot', 'icon'])
  const normalizedTone = (): Exclude<StatusBadgeTone, 'error'> => {
    if (local.tone === 'error') return 'danger'
    return local.tone ?? 'neutral'
  }
  const size = () => local.size ?? 'sm'
  const resolvedIcon = children(() => local.icon)
  return (
    <span
      {...native}
      data-status-badge={normalizedTone()}
      class={classes(
        'inline-flex items-center justify-center gap-1.5 whitespace-nowrap shrink-0 rounded-full border font-medium',
        toneClasses[normalizedTone()],
        sizeClasses[size()],
        local.class,
      )}
    >
      <Show when={local.dot}>
        <span aria-hidden="true" class="size-1.5 shrink-0 rounded-full bg-current" />
      </Show>
      <Show when={hasSlotContent(resolvedIcon())}>
        <span aria-hidden="true" class="inline-flex shrink-0 items-center">{resolvedIcon()}</span>
      </Show>
      {local.children}
    </span>
  )
}
