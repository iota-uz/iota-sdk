import { mergeProps, Show } from 'solid-js';
import { ArrowDown } from '../icons';
import { useTranslation } from '../hooks/useTranslation';
interface ScrollToBottomButtonProps {
    show: boolean;
    onClick: () => void;
    unreadCount?: number;
    disabled?: boolean;
    /** Visible text next to the arrow (e.g. "New messages") */
    label?: string;
}
export function ScrollToBottomButton(input: ScrollToBottomButtonProps) {
    const props = mergeProps({ unreadCount: 0, disabled: false } as const, input);
    const { t } = useTranslation();
    const text = () => props.label ?? (props.unreadCount > 0 ? t('BiChat.ScrollToBottom.NewMessages') : undefined);
    return (<Show when={props.show}>
      <div class="pointer-events-none absolute inset-x-0 bottom-3 z-10 flex justify-center">
        <button type="button" onClick={() => props.onClick()} disabled={props.disabled} class="bichat-btn bichat-btn--secondary pointer-events-auto shadow-md" style={{ 'min-width': '2rem', 'padding-inline': text() ? undefined : '0.5rem' }} aria-label={text() ?? t('BiChat.Common.ScrollToBottom')} title={t('BiChat.Common.ScrollToBottom')}>
          {text()}
          <ArrowDown size={15}/>
        </button>
      </div>
    </Show>);
}
export default ScrollToBottomButton;
