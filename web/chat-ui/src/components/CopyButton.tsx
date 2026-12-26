import { Show } from 'solid-js';
import { Check, Copy, X } from '../icons';
import { createCopyFeedback } from '../hooks/createCopyFeedback';
import { useTranslation } from '../hooks/useTranslation';
interface CopyButtonProps {
    /** Text to copy, or an action that copies it. */
    text?: string;
    onCopy?: (text: string) => Promise<void> | void;
    label?: string;
    class?: string;
}
export function CopyButton(props: CopyButtonProps) {
    const { t } = useTranslation();
    const { state, run } = createCopyFeedback(() => props.onCopy ? props.onCopy(props.text ?? '') : navigator.clipboard.writeText(props.text ?? ''));
    const title = () => state() === 'done' ? t('BiChat.Message.Copied') : state() === 'failed' ? t('BiChat.Message.CopyFailed') : t('BiChat.Message.Copy');
    return (<button type="button" onClick={() => void run()} class={`bichat-icon-btn bichat-icon-btn--sm ${state() === 'done' ? 'bichat-icon-btn--done' : ''} ${props.class ?? ''}`} aria-label={props.label ?? t('BiChat.Message.CopyMessage')} title={title()} data-copied={state() === 'done' ? 'true' : undefined}>
      <Show when={state() !== 'idle'} fallback={<Copy size={15}/>}>
        <Show when={state() === 'done'} fallback={<X size={15}/>}><Check size={15} weight="bold"/></Show>
      </Show>
      <span class="bichat-sr-only" aria-live="polite">{state() === 'idle' ? '' : title()}</span>
    </button>);
}
export default CopyButton;
