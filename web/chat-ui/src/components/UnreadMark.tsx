/** A small dot: an answer arrived that the reader has not opened. */
import { Show } from 'solid-js';
import type { AnswerOutcome } from '../utils/answerMarks';
import { useTranslation } from '../hooks/useTranslation';
interface UnreadMarkProps {
    outcome?: AnswerOutcome;
    testId: string;
    /** Sits on the corner of an icon button. */
    corner?: boolean;
}
export function UnreadMark(props: UnreadMarkProps) {
    const { t } = useTranslation();
    const label = () => t(props.outcome === 'interrupted' ? 'BiChat.Signals.Interrupted' : 'BiChat.Signals.Unread');
    return (<Show when={props.outcome}>
      <span class={`bichat-dot ${props.outcome === 'interrupted' ? 'bichat-dot--error' : 'bichat-dot--info'}`} classList={{ 'bichat-dot--corner': props.corner }} role="img" aria-label={label()} title={label()} data-testid={props.testId}/>
    </Show>);
}
