import { createEffect, createSignal, mergeProps, on, onCleanup } from 'solid-js';
import { ChatMark } from './ChatMark';
import { useTranslation } from '../hooks/useTranslation';
export interface TypingIndicatorProps {
    /** Custom thinking verbs to rotate through */
    verbs?: string[];
    /** Verb rotation interval in ms (defaults to 6000) */
    rotationInterval?: number;
    /** Additional CSS classes */
    className?: string;
}
const DEFAULT_VERBS = ['BiChat.Thinking.Thinking', 'BiChat.Thinking.Processing', 'BiChat.Thinking.Analyzing', 'BiChat.Thinking.WorkingOnIt'];
export function TypingIndicator(input: TypingIndicatorProps) {
    const props = mergeProps({ rotationInterval: 6000, className: '' } as const, input);
    const { t } = useTranslation();
    const verbs = () => props.verbs?.length ? props.verbs : DEFAULT_VERBS.map(key => t(key));
    const [index, setIndex] = createSignal(0);
    createEffect(on(() => props.rotationInterval, interval => {
        const timer = setInterval(() => setIndex(value => value + 1), interval);
        onCleanup(() => clearInterval(timer));
    }));
    const verb = () => verbs()[index() % verbs().length];
    // Only the first state is announced: a rotating verb is decoration, not news.
    return (<div role="status" class={`flex items-center gap-2 bichat-label bichat-text-2 ${props.className}`}>
      <ChatMark busy size={14}/>
      <span class="bichat-sr-only">{t('BiChat.Common.AITyping')}</span>
      <span aria-hidden="true">{verb()}…</span>
    </div>);
}
export default TypingIndicator;
