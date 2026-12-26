/** The given answers, listed for a last look before they are sent. */
import { For } from 'solid-js';
import { type Question, type QuestionAnswers } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { isQuestionAnswered, questionOptions } from '../utils/questionFormUtils';
interface ConfirmationStepProps {
    questions: Question[];
    answers: QuestionAnswers;
}
export default function ConfirmationStep(props: ConfirmationStepProps) {
    const { t } = useTranslation();
    const answerText = (question: Question) => {
        const answer = props.answers[question.id];
        if (!isQuestionAnswered(answer))
            return t('BiChat.QuestionForm.Skip');
        const labels = new Map(questionOptions(question).map((option) => [option.id, option.label]));
        return [...answer.options.map((id) => labels.get(id) ?? id), answer.customText].filter(Boolean).join(', ');
    };
    return (<div>
      <h3 class="bichat-body bichat-text m-0 font-medium">{t('BiChat.QuestionForm.ReviewTitle')}</h3>
      <dl class="m-0 mt-3 flex flex-col gap-3">
        <For each={props.questions}>{(question) => (<div>
            <dt class="bichat-label bichat-text-2">{question.text}</dt>
            <dd class={`bichat-body m-0 ${isQuestionAnswered(props.answers[question.id]) ? 'bichat-text' : 'bichat-text-3'}`}>{answerText(question)}</dd>
          </div>)}</For>
      </dl>
    </div>);
}
