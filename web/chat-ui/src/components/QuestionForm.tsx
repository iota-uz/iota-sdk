/** The assistant's questions in a dialog, with a review step before sending. */
import { Show, createSignal } from 'solid-js';
import { X } from '../icons';
import { type PendingQuestion, type QuestionAnswers } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { errorCauseText } from '../utils/errorDisplay';
import { canLeaveQuestion } from '../utils/questionFormUtils';
import QuestionStep from './QuestionStep';
import ConfirmationStep from './ConfirmationStep';
import { InlineDialog, InlineDialogBackdrop, InlineDialogPanel, InlineDialogTitle } from './InlineDialog';
interface QuestionFormProps {
    pendingQuestion: PendingQuestion;
    sessionId: string;
    onSubmit: (answers: QuestionAnswers) => Promise<void>;
    onCancel: () => void;
}
export default function QuestionForm(props: QuestionFormProps) {
    const { t } = useTranslation();
    const [step, setStep] = createSignal(0);
    const [answers, setAnswers] = createSignal<QuestionAnswers>({});
    const [submitting, setSubmitting] = createSignal(false);
    const [error, setError] = createSignal<string | null>(null);
    const questions = () => props.pendingQuestion.questions;
    const reviewing = () => step() >= questions().length;
    const cancel = () => {
        if (!submitting())
            props.onCancel();
    };
    const next = async (event: Event) => {
        event.preventDefault();
        if (submitting())
            return;
        if (!reviewing()) {
            if (canLeaveQuestion(questions()[step()], answers()))
                setStep(step() + 1);
            return;
        }
        setSubmitting(true);
        setError(null);
        try {
            await props.onSubmit(answers());
        }
        catch (cause) {
            setError(errorCauseText(cause, t, t('BiChat.InlineQuestion.SubmitFailed')));
        }
        finally {
            setSubmitting(false);
        }
    };
    return (<InlineDialog open onClose={cancel} label={t('BiChat.QuestionForm.Title')}>
      <InlineDialogBackdrop class="bichat-backdrop fixed inset-0"/>
      <div class="fixed inset-0 flex items-center justify-center p-4">
        <InlineDialogPanel class="bichat-dialog flex max-h-full w-full max-w-lg flex-col overflow-hidden">
          <form onSubmit={(event) => void next(event)} class="flex min-h-0 flex-col">
            <div class="flex items-start gap-3 pb-3 pl-5 pr-3 pt-4">
              <div class="min-w-0 flex-1">
                <InlineDialogTitle class="bichat-dialog-title">{t('BiChat.QuestionForm.Title')}</InlineDialogTitle>
                <p class="bichat-meta m-0" aria-live="polite">{t('BiChat.QuestionForm.Step', { current: step() + 1, total: questions().length + 1 })}</p>
              </div>
              <button type="button" onClick={cancel} disabled={submitting()} class="bichat-icon-btn" aria-label={t('BiChat.Common.Close')} title={t('BiChat.Common.Close')}><X size={18}/></button>
            </div>
            <div class="min-h-0 flex-1 overflow-y-auto px-5 py-1">
              <Show when={!reviewing() && questions()[step()]} keyed fallback={<ConfirmationStep questions={questions()} answers={answers()}/>}>{(question) => <QuestionStep question={question} selectedAnswers={answers()} onAnswer={(answer) => setAnswers({ ...answers(), [question.id]: answer })}/>}</Show>
              <Show when={error()}><p class="bichat-note m-0 mt-3" role="alert"><span class="bichat-dot bichat-dot--error" aria-hidden="true"/>{error()}</p></Show>
            </div>
            <div class="flex justify-end gap-2 px-5 pb-5 pt-4">
              <Show when={step() > 0}><button type="button" onClick={() => setStep(step() - 1)} disabled={submitting()} class="bichat-btn bichat-btn--quiet">{t('BiChat.QuestionForm.Back')}</button></Show>
              <button type="submit" disabled={submitting() || (!reviewing() && !canLeaveQuestion(questions()[step()], answers()))} class="bichat-btn bichat-btn--primary">
                {submitting() ? t('BiChat.QuestionForm.Submitting') : reviewing() ? t('BiChat.QuestionForm.Confirm') : t('BiChat.QuestionForm.Next')}
              </button>
            </div>
          </form>
        </InlineDialogPanel>
      </div>
    </InlineDialog>);
}
