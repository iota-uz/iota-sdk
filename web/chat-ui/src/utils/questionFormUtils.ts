/** Shared validation for question forms. */
import type { Question, QuestionAnswerData, QuestionAnswers } from '../types';
/** At least one ready answer, or non-empty custom text. */
export function isQuestionAnswered(data: QuestionAnswerData | undefined): boolean {
    return (data?.options?.length ?? 0) > 0 || Boolean(data?.customText?.trim());
}
/** Whether the form may move on. An optional question may be left empty. */
export function canLeaveQuestion(question: Question | undefined, answers: QuestionAnswers): boolean {
    return question !== undefined && (question.required === false || isQuestionAnswered(answers[question.id]));
}
