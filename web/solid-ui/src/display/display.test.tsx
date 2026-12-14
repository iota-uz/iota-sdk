import { afterEach, describe, expect, it } from 'vitest'
import { createSignal } from 'solid-js'
import { render } from 'solid-js/web'
import { Alert } from './Alert'
import { Badge } from './Badge'
import { Callout, Notice } from './Callout'
import { Card, CardHeader } from './Card'
import { Progress } from './Progress'
import { Skeleton } from './Skeleton'
import { Spinner } from './Spinner'
import { StatusBadge } from './StatusBadge'

let dispose: (() => void) | undefined
let host: HTMLDivElement

function mount(view: () => unknown) {
  host = document.createElement('div')
  document.body.append(host)
  dispose = render(view as never, host)
  return host
}

afterEach(() => {
  dispose?.()
  dispose = undefined
  document.body.replaceChildren()
})

describe('display primitives', () => {
  it('matches Card wrapper, header and content structure', () => {
    mount(() => <Card header={<CardHeader>Account</CardHeader>} contentClass="dense" data-card="account">Body</Card>)
    const card = host.firstElementChild as HTMLElement
    expect(card.className).toBe('bg-surface-300 rounded-lg border border-subtle')
    expect(card.dataset.card).toBe('account')
    expect(card.firstElementChild!.className).toBe('border-b border-subtle p-4')
    expect(card.lastElementChild!.className).toBe('p-4 dense')
  })

  it('renders canonical alert tones and native attributes', () => {
    mount(() => <Alert variant="success" aria-live="polite">Saved</Alert>)
    const alert = host.firstElementChild as HTMLElement
    expect(alert.className).toBe('bg-badge-green text-green py-2.5 px-4 text-sm font-medium rounded-md w-full text-center')
    expect(alert.getAttribute('aria-live')).toBe('polite')
    expect(alert.getAttribute('role')).toBe('alert')
  })

  it('covers every Badge tone and both sizes', () => {
    const tones = ['pink', 'yellow', 'green', 'blue', 'purple', 'gray'] as const
    mount(() => <>{tones.map((variant, index) => <Badge variant={variant} size={index % 2 ? 'lg' : 'normal'}>{variant}</Badge>)}</>)
    const badges = [...host.children]
    expect(badges).toHaveLength(6)
    expect(badges[0]!.classList.contains('border-pink')).toBe(true)
    expect(badges[1]!.classList.contains('h-9')).toBe(true)
    expect(badges[5]!.classList.contains('bg-badge-gray')).toBe(true)
  })

  it('clamps progress geometry and exposes the visible share to assistive technology', () => {
    mount(() => <Progress value={120} target={100} valueLabel="Done" targetLabel="100 jobs" label="Jobs" />)
    const bar = host.querySelector('[role="progressbar"]') as HTMLElement
    expect(bar.style.width).toBe('100%')
    // The announced value matches the clamped fill; the raw numbers stay in the value text.
    expect(bar.getAttribute('aria-label')).toBe('Jobs')
    expect(bar.getAttribute('aria-valuemin')).toBe('0')
    expect(bar.getAttribute('aria-valuemax')).toBe('100')
    expect(bar.getAttribute('aria-valuenow')).toBe('100')
    expect(bar.getAttribute('aria-valuetext')).toBe('120 / 100')
    expect(bar.textContent).toBe('Done')
    expect(host.querySelector('.shrink-0')!.textContent).toBe('100 jobs')
  })

  it('keeps an unnamed progress bar purely visual', () => {
    mount(() => <Progress value={3} target={0} />)
    expect(host.querySelector('[role="progressbar"]')).toBeNull()
    expect(host.querySelector('[aria-valuenow]')).toBeNull()
    expect((host.querySelector('.bg-success') as HTMLElement).style.width).toBe('0%')
  })

  it('matches Spinner SVG and accessible loading label', () => {
    mount(() => <Spinner spinnerClass="small" label="Saving" />)
    expect(host.firstElementChild!.getAttribute('role')).toBe('status')
    expect(host.querySelector('svg')!.classList.contains('fill-brand-600')).toBe(true)
    expect(host.querySelector('.sr-only')!.textContent).toBe('Saving')
  })

  it('renders canonical skeleton line defaults and variants', () => {
    mount(() => <Skeleton />)
    expect(host.firstElementChild!.children).toHaveLength(3)
    dispose?.()
    host.replaceChildren()
    dispose = render(() => <Skeleton variant="table" lines={2} />, host)
    expect(host.firstElementChild!.children).toHaveLength(2)
    expect(host.firstElementChild!.getAttribute('aria-hidden')).toBe('true')
  })

  it('renders StatusBadge tones with horizontal padding, single-line nowrap, and dark-safe tokens', () => {
    const tones = ['neutral', 'info', 'success', 'warning', 'danger', 'error', 'purple'] as const
    mount(() => <>{tones.map((tone, i) => <StatusBadge tone={tone} size={i % 2 ? 'md' : 'sm'} dot={i === 0}>Статус {tone}</StatusBadge>)}</>)
    const badges = [...host.children] as HTMLElement[]
    expect(badges).toHaveLength(7)
    expect(badges[0]!.className).toContain('whitespace-nowrap')
    expect(badges[0]!.className).toContain('px-2.5')
    expect(badges[0]!.querySelector('span[aria-hidden="true"]')).not.toBeNull()
    expect(badges[1]!.className).toContain('px-3')
    expect(badges[2]!.dataset.statusBadge).toBe('success')
    expect(badges[2]!.className).toContain('bg-badge-green')
    expect(badges[5]!.dataset.statusBadge).toBe('danger')
  })

  it('renders Callout and Notice alias with tones, titles, actions and accessible roles', () => {
    mount(() => (
      <>
        <Callout tone="warning" title="Verification needed" actions={<button type="button">Retry</button>}>
          Missing policy number
        </Callout>
        <Notice tone="error" compact icon={false}>Sync failed</Notice>
        <Callout tone="info">Informational note</Callout>
      </>
    ))
    const nodes = [...host.children] as HTMLElement[]
    expect(nodes).toHaveLength(3)
    expect(nodes[0]!.getAttribute('role')).toBe('status')
    expect(nodes[0]!.textContent).toContain('Verification needed')
    expect(nodes[0]!.textContent).toContain('Missing policy number')
    expect(nodes[0]!.querySelector('button')?.textContent).toBe('Retry')
    expect(nodes[1]!.getAttribute('role')).toBe('alert')
    expect(nodes[1]!.dataset.callout).toBe('danger')
    expect(nodes[1]!.querySelector('svg')).toBeNull()
    expect(nodes[2]!.getAttribute('role')).toBe('note')
  })

  it('updates Callout default icon reactively when tone changes', () => {
    let setTone!: (next: 'success' | 'danger') => void
    mount(() => {
      const [tone, update] = createSignal<'success' | 'danger'>('success')
      setTone = update
      return <Callout tone={tone()}>Status message</Callout>
    })
    expect(host.querySelector('svg polyline')).not.toBeNull()
    setTone('danger')
    expect(host.querySelector('svg polyline')).toBeNull()
    expect(host.querySelector('svg line')).not.toBeNull()
  })

  it('constructs JSX slot children only once in Callout and StatusBadge', () => {
    const counts = { icon: 0, title: 0, body: 0, actions: 0, badgeIcon: 0 }
    const Track = (props: { name: keyof typeof counts }) => {
      counts[props.name]++
      return <span>{props.name}</span>
    }
    mount(() => (
      <>
        <Callout
          icon={<Track name="icon" />}
          title={<Track name="title" />}
          actions={<Track name="actions" />}
        >
          <Track name="body" />
        </Callout>
        <StatusBadge icon={<Track name="badgeIcon" />}>Active</StatusBadge>
      </>
    ))
    expect(counts).toEqual({ icon: 1, title: 1, body: 1, actions: 1, badgeIcon: 1 })
  })
})

