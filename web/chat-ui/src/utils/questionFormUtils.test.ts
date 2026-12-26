import { describe, expect, it } from 'vitest';
import type { Question } from '../types';
import { canLeaveQuestion, isQuestionAnswered } from './questionFormUtils';

const question = (required?: boolean) => ({ id: 'q', text: 'Period?', type: 'SINGLE_CHOICE', options: [], required }) as unknown as Question;

describe('question form', () => {
  it('counts a chosen option or non-empty custom text as an answer', () => {
    expect(isQuestionAnswered({ options: ['1'] })).toBe(true);
    expect(isQuestionAnswered({ options: [], customText: ' Q3 ' })).toBe(true);
    expect(isQuestionAnswered({ options: [], customText: '  ' })).toBe(false);
    expect(isQuestionAnswered(undefined)).toBe(false);
  });

  it('lets only an optional question stay empty', () => {
    expect(canLeaveQuestion(question(true), {})).toBe(false);
    expect(canLeaveQuestion(question(false), {})).toBe(true);
    expect(canLeaveQuestion(undefined, {})).toBe(false);
  });
});
