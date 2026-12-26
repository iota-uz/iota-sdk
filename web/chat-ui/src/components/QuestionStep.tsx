/** One question: ready answers plus a free-text answer. The two exclude each other. */
import { For, Show, createSignal, createUniqueId } from 'solid-js';
import { type Question, type QuestionAnswerData, type QuestionAnswers } from '../types';
import { useTranslation } from '../hooks/useTranslation';
interface QuestionStepProps {
    question: Question;
    selectedAnswers: QuestionAnswers;
    onAnswer: (answerData: QuestionAnswerData) => void;
}
export default function QuestionStep(props: QuestionStepProps) {
    const { t } = useTranslation();
    const name = createUniqueId();
    let customInput: HTMLInputElement | undefined;
    const multiple = () => props.question.type === 'MULTIPLE_CHOICE';
    const answer = () => props.selectedAnswers[props.question.id];
    // Kept apart from the answer, so typed text is still there after trying a ready answer.
    const [custom, setCustom] = createSignal(answer()?.customText ?? '');
    const customSelected = () => answer()?.customText !== undefined;
    const options = () => (props.question.options ?? []).filter((option) => typeof option?.label === 'string').map((option, index) => ({ id: option.id || `${props.question.id}-option-${index}`, label: option.label }));
    const toggle = (id: string, checked: boolean) => {
        const rest = (answer()?.options ?? []).filter((option) => option !== id);
        props.onAnswer({ options: checked ? (multiple() ? [...rest, id] : [id]) : rest, customText: undefined });
    };
    const chooseCustom = (checked: boolean) => props.onAnswer({ options: [], customText: checked ? custom() : undefined });
    return (<fieldset class="m-0 min-w-0 border-0 p-0">
      <legend class="bichat-body bichat-text p-0 font-medium">{props.question.text}</legend>
      <Show when={multiple()}><p class="bichat-meta m-0 mt-0.5">{t('BiChat.InlineQuestion.SelectAllThatApply')}</p></Show>
      <div class="mt-2.5 flex flex-col gap-0.5">
        <For each={options()}>{(option) => (<label data-testid={`bichat-question-option-${option.id}`} class="bichat-option">
            <input type={multiple() ? 'checkbox' : 'radio'} name={name} checked={answer()?.options.includes(option.id) ?? false} onChange={(event) => toggle(option.id, event.currentTarget.checked)} class="bichat-check"/>
            <span>{option.label}</span>
          </label>)}</For>
        <div class="bichat-option">
          <input type={multiple() ? 'checkbox' : 'radio'} name={name} checked={customSelected()} aria-label={t('BiChat.InlineQuestion.OtherOption')} class="bichat-check" onChange={(event) => {
            chooseCustom(event.currentTarget.checked);
            if (event.currentTarget.checked)
                customInput?.focus();
        }}/>
          <input ref={customInput} type="text" value={custom()} placeholder={t('BiChat.InlineQuestion.TypeYourAnswer')} aria-label={t('BiChat.InlineQuestion.TypeYourAnswer')} class="bichat-input min-w-0 flex-1" onInput={(event) => {
            setCustom(event.currentTarget.value);
            chooseCustom(true);
        }}/>
        </div>
      </div>
    </fieldset>);
}
