import { mergeProps, Show } from 'solid-js';
import { X } from '../icons';
import { useTranslation } from '../hooks/useTranslation';
export type AlertVariant = 'error' | 'success' | 'warning' | 'info';
interface AlertProps {
    variant?: AlertVariant;
    message: string;
    title?: string;
    onDismiss?: () => void;
    onRetry?: () => void;
    show?: boolean;
    dismissible?: boolean;
}
function Alert(input: AlertProps) {
    const props = mergeProps({ variant: 'info', show: true, dismissible: true } as const, input);
    const { t } = useTranslation();
    const urgent = () => props.variant === 'error' || props.variant === 'warning';
    return (<Show when={props.show}>
      <div class="flex items-center gap-3 border-b px-4 py-2.5 bichat-line-subtle bichat-surface" role={urgent() ? 'alert' : 'status'}>
        <div class="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-2">
          <div class="bichat-note flex-1 basis-60">
            <span class={`bichat-dot bichat-dot--${props.variant}`} aria-hidden="true"/>
            <p class="m-0 min-w-0 break-words">
              <Show when={props.title}><span class="font-medium bichat-text">{props.title}. </span></Show>
              {props.message}
            </p>
          </div>
          <Show when={props.onRetry}>
            <button type="button" onClick={() => props.onRetry?.()} class="bichat-btn bichat-btn--secondary">{t('BiChat.Chat.Retry')}</button>
          </Show>
        </div>
        <Show when={props.dismissible && props.onDismiss}>
          <button type="button" onClick={() => props.onDismiss?.()} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.Chat.DismissNotification')} title={t('BiChat.Chat.DismissNotification')}>
            <X size={14}/>
          </button>
        </Show>
      </div>
    </Show>);
}
export default Alert;
