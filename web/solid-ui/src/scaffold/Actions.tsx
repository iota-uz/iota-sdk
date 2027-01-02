import { createSignal, For, splitProps, type JSX } from 'solid-js'
import { Button, type ButtonSize, type ButtonVariant } from '../forms/Button'
import { classes } from '../internal/classes'
import { CaretDownIcon, DotsThreeVerticalIcon } from '../internal/icons'
import { createMessages } from '../internal/messages'
import { Dropdown, DropdownItem } from '../navigation/Dropdown'

export type ActionType = 'create' | 'export' | 'import' | 'custom'

export interface ScaffoldAction {
  id?: string
  type?: ActionType
  label: JSX.Element
  href?: string
  icon?: JSX.Element
  variant?: ButtonVariant
  size?: ButtonSize
  disabled?: boolean
  class?: string
  ariaLabel?: string
  onSelect?: (event: Event) => void
}

export type ActionProps = ScaffoldAction

export function Action(props: ActionProps) {
  const variant = () => local.variant ?? (local.type === 'create' ? 'primary' : 'secondary')
  const local = props
  return local.href
    ? <Button id={local.id} href={local.href} icon={local.icon} variant={variant()} size={local.size ?? 'normal'} class={[local.disabled && 'btn-disabled', local.class].filter(Boolean).join(' ')} aria-label={local.ariaLabel} aria-disabled={local.disabled || undefined} onClick={(event) => { if (local.disabled) event.preventDefault(); else local.onSelect?.(event) }}>{local.label}</Button>
    : <Button id={local.id} icon={local.icon} variant={variant()} size={local.size ?? 'normal'} class={local.class} aria-label={local.ariaLabel} disabled={local.disabled} onClick={(event) => local.onSelect?.(event)}>{local.label}</Button>
}

export interface ActionsProps { actions?: readonly ScaffoldAction[]; children?: JSX.Element }

export function Actions(props: ActionsProps) {
  return <><For each={props.actions}>{(action) => <Action {...action} />}</For>{props.children}</>
}

export interface RowActionsProps extends ActionsProps { class?: string }

export function RowActions(props: RowActionsProps) {
  return <div class={['flex gap-2', props.class].filter(Boolean).join(' ')}><Actions actions={props.actions}>{props.children}</Actions></div>
}

/** One item of an ActionMenu. */
export interface MenuAction extends ScaffoldAction {
  testID?: string
  /** Replaces the item, for example with a locked action. */
  render?: () => JSX.Element
}

export interface ActionMenuProps extends Omit<JSX.HTMLAttributes<HTMLDivElement>, 'onChange'> {
  /** Names the menu; "More actions" by default. */
  label?: string
  /** Without it the button shows the label, or the "More actions" icon when there is none. */
  trigger?: JSX.Element
  /** The icon of the default button. */
  icon?: JSX.Element
  primary?: boolean
  actions: readonly MenuAction[]
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  lang?: string
}

/** A button that opens a list of actions, as the templ ActionMenu. */
export function ActionMenu(props: ActionMenuProps) {
  const [local, native] = splitProps(props, ['label', 'trigger', 'icon', 'primary', 'actions', 'open', 'defaultOpen', 'onOpenChange', 'lang', 'class'])
  const [internal, setInternal] = createSignal(local.defaultOpen ?? false)
  let root!: HTMLDivElement
  const messages = createMessages(() => local.lang, () => root)
  const label = () => local.label ?? messages.t().moreActions
  const standard = () => local.trigger === undefined
  const setOpen = (open: boolean) => {
    if (local.open === undefined) setInternal(open)
    local.onOpenChange?.(open)
  }
  const select = (action: MenuAction, event: Event) => {
    if (action.disabled) { event.preventDefault(); return }
    setOpen(false)
    action.onSelect?.(event)
  }
  const trigger = () => local.trigger ?? (local.label
    ? <Button size="sm" variant={local.primary ? 'primary' : 'secondary'} icon={local.icon}>{local.label}<CaretDownIcon size={14} /></Button>
    : <Button size="sm" variant="secondary" fixed icon={<DotsThreeVerticalIcon size={20} />} title={label()} />)
  const itemClass = (action: MenuAction) => classes(standard() && 'flex min-h-9 w-full items-center gap-2 text-left', action.class)
  return <Dropdown {...native} ref={root} class={classes(standard() && 'shrink-0 [&_summary]:list-none', local.class)} menuClass={standard() ? '!w-56' : undefined} label={label()} trigger={trigger()} open={local.open ?? internal()} onOpenChange={setOpen}>
    <For each={local.actions}>{(action) => action.render
      ? <li role="none">{action.render()}</li>
      : action.href
        ? <DropdownItem id={action.id} href={action.href} class={itemClass(action)} aria-label={action.ariaLabel} aria-disabled={action.disabled || undefined} data-testid={action.testID} onClick={(event) => select(action, event)}>{action.icon}{action.label}</DropdownItem>
        : <DropdownItem id={action.id} class={itemClass(action)} aria-label={action.ariaLabel} disabled={action.disabled} data-testid={action.testID} onClick={(event) => select(action, event)}>{action.icon}{action.label}</DropdownItem>}
    </For>
  </Dropdown>
}
