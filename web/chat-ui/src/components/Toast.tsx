import { createEffect, createSignal, mergeProps, onCleanup, Show } from 'solid-js';
import { Transition } from './Transition';
import { X } from '../icons';
import type { ToastType, ToastAction } from '../hooks/useToast';
import { useTranslation } from '../hooks/useTranslation';
export interface ToastProps {
    id: string;
    type: ToastType;
    message: string;
    duration?: number;
    onDismiss: (id: string) => void;
    /** Label for dismiss button (defaults to "Dismiss") */
    dismissLabel?: string;
    /** Optional action button rendered in the toast */
    action?: ToastAction;
}
const LEAVE_MS = 200;
export function Toast(input: ToastProps) {
    const props = mergeProps({ duration: 5000 } as const, input);
    const { t } = useTranslation();
    const [show, setShow] = createSignal(true);
    const [paused, setPaused] = createSignal(false);
    let remaining = props.duration;
    let leaveTimer: ReturnType<typeof setTimeout> | undefined;
    onCleanup(() => clearTimeout(leaveTimer));
    const dismiss = () => {
        setShow(false);
        clearTimeout(leaveTimer);
        leaveTimer = setTimeout(() => props.onDismiss(props.id), LEAVE_MS);
    };
    createEffect(() => {
        if (paused())
            return;
        const startedAt = Date.now();
        const timer = setTimeout(dismiss, remaining);
        onCleanup(() => {
            remaining = Math.max(0, remaining - (Date.now() - startedAt));
            clearTimeout(timer);
        });
    });
    const urgent = () => props.type === 'error' || props.type === 'warning';
    const dismissLabel = () => props.dismissLabel ?? t('BiChat.Chat.DismissNotification');
    return (<Transition show={show()} enter="transition duration-200 ease-out" enterFrom="translate-y-1 opacity-0" enterTo="translate-y-0 opacity-100" leave="transition duration-150 ease-in" leaveFrom="translate-y-0 opacity-100" leaveTo="translate-y-1 opacity-0">
      <div class="bichat-toast" role={urgent() ? 'alert' : 'status'} aria-live={props.type === 'error' ? 'assertive' : 'polite'} aria-atomic="true" onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(false)} onFocusIn={() => setPaused(true)} onFocusOut={() => setPaused(false)}>
        <p class="bichat-note m-0 flex-1 py-1"><span class={`bichat-dot bichat-dot--${props.type}`} aria-hidden="true"/><span class="min-w-0 break-words bichat-text">{props.message}</span></p>
        <Show when={props.action}>{action => (<button type="button" onClick={() => { action().onClick(); dismiss(); }} class="bichat-btn px-2">{action().label}</button>)}</Show>
        <button type="button" onClick={dismiss} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={dismissLabel()} title={dismissLabel()}><X size={14}/></button>
      </div>
    </Transition>);
}
export default Toast;
