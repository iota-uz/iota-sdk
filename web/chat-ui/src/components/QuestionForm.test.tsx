import { cleanup, fireEvent, render, screen } from '@solidjs/testing-library';
import { type JSX, createSignal } from 'solid-js';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { PendingQuestion } from '../types';
import { IotaContextProvider } from '../context/IotaContext';
import type { IotaContext } from '../types/iota';
import QuestionForm from './QuestionForm';

vi.mock('@iota-uz/sdk/solid', () => ({ Portal: (props: { children: JSX.Element }) => <div>{props.children}</div> }));

afterEach(cleanup);

const context = { locale: { language: 'en', translations: {} }, config: { basePath: '/chat' }, user: { permissions: [] } } as unknown as IotaContext;
const pending = (id: string) => ({ id, status: 'PENDING', questions: [{ id: 'period', text: `Period for ${id}?`, type: 'SINGLE_CHOICE', options: [{ id: 'q1', label: 'Q1' }] }] }) as unknown as PendingQuestion;
const field = () => document.querySelector<HTMLInputElement>('input[type="text"]')!;

describe('QuestionForm', () => {
  it('keeps typed text through a refresh and starts over for another question', () => {
    const [question, setQuestion] = createSignal(pending('a'));
    render(() => <IotaContextProvider context={context}><QuestionForm pendingQuestion={question()} sessionId="s" onSubmit={async () => {}} onCancel={() => {}}/></IotaContextProvider>);
    const input = field();
    fireEvent.input(input, { target: { value: 'last year' } });
    setQuestion(pending('a'));
    expect(field()).toBe(input);
    expect(field().value).toBe('last year');
    setQuestion(pending('b'));
    expect(screen.getByText('Period for b?')).toBeTruthy();
    expect(field().value).toBe('');
  });
});
