/** Questions the assistant asks before it can go on, answered one step at a time. */
import { Show, createEffect, createSignal, on } from 'solid-js';
import { X } from '../icons';
import type { PendingQuestion, QuestionAnswers } from '../types';
import { useChatMessaging } from '../context/ChatContext';
import { useTranslation } from '../hooks/useTranslation';
import { canLeaveQuestion } from '../utils/questionFormUtils';
import QuestionStep from './QuestionStep';
interface InlineQuestionFormProps {
    pendingQuestion: PendingQuestion;
}
export function InlineQuestionForm(props: InlineQuestionFormProps) {
    const messaging = useChatMessaging();
    const { t } = useTranslation();
    const [step, setStep] = createSignal(0);
    const [answers, setAnswers] = createSignal<QuestionAnswers>({});
    const questions = () => Array.isArray(props.pendingQuestion.questions) ? props.pendingQuestion.questions : [];
    const question = () => questions()[step()];
    const last = () => step() === questions().length - 1;
    const retrying = () => props.pendingQuestion.status === 'ANSWER_RESUME_FAILED' || props.pendingQuestion.status === 'REJECT_RESUME_FAILED';
    createEffect(on(() => props.pendingQuestion.id, () => {
        setStep(0);
        setAnswers({});
    }, { defer: true }));
    // The step is kept by its place: a refresh of the same questions must not drop the text being typed.
    const stepView = () => {
        const at = step();
        const initial = questions()[at];
        const current = () => questions()[at] ?? initial;
        return <QuestionStep question={current()} selectedAnswers={answers()} onAnswer={(answer) => setAnswers({ ...answers(), [current().id]: answer })}/>;
    };
    const next = (event: Event) => {
        event.preventDefault();
        if (!canLeaveQuestion(question(), answers()) || messaging.loading)
            return;
        if (last())
            messaging.handleSubmitQuestionAnswers(answers());
        else
            setStep(step() + 1);
    };
    const dismiss = () => void messaging.handleRejectPendingQuestion();
    return (<Show when={question()} fallback={<div class="bichat-card p-4">
        <p class="bichat-label bichat-text m-0">{t('BiChat.InlineQuestion.Unavailable')}</p>
        <button type="button" onClick={dismiss} disabled={messaging.loading} class="bichat-btn bichat-btn--secondary mt-3">{t('BiChat.InlineQuestion.Dismiss')}</button>
      </div>}>
      <form data-testid="bichat-question-form" onSubmit={next} class="bichat-card bichat-wash--info p-4">
        <div class="mb-2 flex items-center gap-2">
          <span class="bichat-section-label bichat-tone-blue flex-1">
            {t('BiChat.InlineQuestion.InputNeeded')}
            <Show when={questions().length > 1}><span class="tabular-nums"> · {t('BiChat.QuestionForm.Step', { current: step() + 1, total: questions().length })}</span></Show>
          </span>
          <button type="button" onClick={dismiss} disabled={messaging.loading} class="bichat-icon-btn bichat-icon-btn--sm -my-1 -mr-1" aria-label={t('BiChat.InlineQuestion.Dismiss')} title={t('BiChat.InlineQuestion.Dismiss')}><X size={14}/></button>
        </div>
        <Show when={retrying()}>
          <p class="bichat-note m-0 mb-3" role="status"><span class="bichat-dot bichat-dot--warning" aria-hidden="true"/>{t('BiChat.InlineQuestion.RetryHint')}</p>
        </Show>
        <Show when={`${props.pendingQuestion.id}:${step()}`} keyed>{(_step) => stepView()}</Show>
        <div class="mt-4 flex items-center justify-end gap-2">
          <Show when={step() > 0}><button type="button" onClick={() => setStep(step() - 1)} class="bichat-btn bichat-btn--quiet">{t('BiChat.InlineQuestion.Back')}</button></Show>
          <button type="submit" data-testid="bichat-question-submit" disabled={messaging.loading || !canLeaveQuestion(question(), answers())} class="bichat-btn bichat-btn--primary">{last() ? t('BiChat.Submit') : t('BiChat.InlineQuestion.Next')}</button>
        </div>
      </form>
    </Show>);
}
