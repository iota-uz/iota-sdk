/** Modal building blocks on top of the host portal, which owns focus, Escape and stacking. */
import { type JSX, Show, onMount, splitProps } from 'solid-js';
import { Portal as HostPortal } from '@iota-uz/sdk/solid';
import { useTranslation } from '../hooks/useTranslation';
type HTMLAttributes<T> = JSX.HTMLAttributes<T> & {
    className?: string;
};
interface InlineDialogProps {
    open: boolean;
    onClose: () => void;
    /** Accessible name of the dialog, usually its title. */
    label?: string;
    className?: string;
    children: JSX.Element;
}
export function InlineDialog(props: InlineDialogProps) {
    const { t } = useTranslation();
    return (<Show when={props.open}>
      <HostPortal class="fixed inset-0" surface="modal" label={props.label ?? t('BiChat.Common.Dialog')} onEscape={() => props.onClose()}>
        <div class={props.className} onClick={() => props.onClose()} tabIndex={-1}>{props.children}</div>
      </HostPortal>
    </Show>);
}
export function InlineDialogBackdrop(props: HTMLAttributes<HTMLDivElement>) {
    return <div aria-hidden="true" {...props}/>;
}
/** The dialog surface. Clicks inside it do not reach the closing backdrop. */
export function InlineDialogPanel(props: HTMLAttributes<HTMLDivElement>) {
    const [local, rest] = splitProps(props, ['children', 'onClick']);
    let panel!: HTMLDivElement;
    // The portal focuses the first control, which is usually the close button. Start on the panel or on the marked control.
    onMount(() => queueMicrotask(() => {
        if (panel.isConnected)
            (panel.querySelector<HTMLElement>('[data-autofocus]') ?? panel).focus({ preventScroll: true });
    }));
    return (<div ref={panel} tabIndex={-1} onClick={(event) => {
            event.stopPropagation();
            if (typeof local.onClick === 'function')
                local.onClick(event);
        }} {...rest}>{local.children}</div>);
}
export function InlineDialogTitle(props: HTMLAttributes<HTMLHeadingElement>) {
    return <h2 {...props}/>;
}
export function InlineDialogDescription(props: HTMLAttributes<HTMLParagraphElement>) {
    return <p {...props}/>;
}
