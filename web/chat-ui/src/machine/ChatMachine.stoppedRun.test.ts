import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ChatDataSource, PendingQuestion, Session } from '../types';
import type { RateLimiter } from '../utils/RateLimiter';
import { onRun, type RunEventDetail } from '../utils/runEvents';
import { ChatMachine } from './ChatMachine';

const ID = 'session-1';
type Status = { active: boolean; runId?: string } | null;
const now = new Date(0).toISOString();
const session: Session = { id: ID, title: 'Chat', status: 'active', pinned: false, createdAt: now, updatedAt: now };
const question = (status: PendingQuestion['status']): PendingQuestion => ({ id: 'q1', turnId: 't1', status, questions: [{ id: 'period', text: 'Period?', type: 'SINGLE_CHOICE', options: [{ id: 'm', label: 'Month', value: 'm' }] }] });
const rateLimiter = { canMakeRequest: () => true, getTimeUntilNextRequest: () => 0 } as unknown as RateLimiter;

/** A chat with an open question on a server that a test can change at any moment. */
async function open(server: { status: Status; question: PendingQuestion | null }) {
  const source = {
    fetchSession: vi.fn(async () => ({ session, turns: [], pendingQuestion: server.question })),
    getStreamStatus: vi.fn(async () => server.status),
    stopGeneration: vi.fn(async () => {}),
    submitQuestionAnswers: vi.fn(async () => {
      server.question = question('ANSWER_SUBMITTED');
      return { success: true, data: { runId: 'run-1' } };
    }),
    resumeStream: (_session: string, _run: string, _onChunk: unknown, signal: AbortSignal) => new Promise<void>((_resolve, reject) => {
      signal.addEventListener('abort', () => reject(Object.assign(new Error('Stream cancelled'), { name: 'AbortError' })), { once: true });
    }),
  };
  const machine = new ChatMachine({ dataSource: source as unknown as ChatDataSource, rateLimiter });
  machine.setSessionId(ID);
  await vi.advanceTimersByTimeAsync(0);
  const status = () => machine.getMessagingSnapshot().pendingQuestion?.status;
  const answerAndStop = async () => {
    void machine.handleSubmitQuestionAnswers({ period: { options: ['m'] } });
    await vi.advanceTimersByTimeAsync(0);
    expect(status()).toBe('ANSWER_SUBMITTED');
    machine.cancel();
    await vi.advanceTimersByTimeAsync(0);
  };
  return { machine, source, status, answerAndStop };
}

beforeEach(() => {
  sessionStorage.clear();
  vi.useFakeTimers();
});
afterEach(() => { vi.useRealTimers(); });

describe('a stopped answer to a question', () => {
  /** Falsely green if the server had reopened the question before the first read: the locked state is checked first. */
  it('opens again although the status could not be read', async () => {
    const server = { status: { active: false } as Status, question: question('PENDING') as PendingQuestion | null };
    const { machine, status, answerAndStop } = await open(server);
    server.status = null;
    await answerAndStop();
    expect(status()).toBe('ANSWER_SUBMITTED');
    server.question = question('ANSWER_RESUME_FAILED');
    await vi.advanceTimersByTimeAsync(1_000);
    expect(status()).toBe('ANSWER_RESUME_FAILED');
    machine.dispose();
  });

  /** Falsely green if the question opened at once: it has to stay locked while a stop can still be confirmed. */
  it.each([
    ['the run stays active', { active: true, runId: 'run-1' }],
    ['the status is missing', null],
  ] as Array<[string, Status]>)('opens after a limit when %s, and the server is left alone', async (_name, late) => {
    const server = { status: { active: false } as Status, question: question('PENDING') as PendingQuestion | null };
    const { machine, source, status, answerAndStop } = await open(server);
    server.status = late;
    await answerAndStop();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(status()).toBe('ANSWER_SUBMITTED');
    await vi.advanceTimersByTimeAsync(8_000);
    expect(status()).toBe('ANSWER_RESUME_FAILED');
    expect(machine.getMessagingSnapshot().loading).toBe(false);
    const calls = source.getStreamStatus.mock.calls.length;
    expect(calls).toBeLessThan(15);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(source.getStreamStatus.mock.calls.length).toBe(calls);
    expect(status()).toBe('ANSWER_RESUME_FAILED');
    machine.dispose();
  });

  /** Falsely green if the first read answered: it never does, as on a broken connection. */
  it('opens after the limit when the chat cannot be read', async () => {
    const server = { status: { active: false } as Status, question: question('PENDING') as PendingQuestion | null };
    const { machine, source, status, answerAndStop } = await open(server);
    source.fetchSession.mockImplementation(() => new Promise(() => {}));
    await answerAndStop();
    await vi.advanceTimersByTimeAsync(18_000);
    expect(status()).toBe('ANSWER_RESUME_FAILED');
    machine.dispose();
  });
});

describe('an answer found by polling', () => {
  /** Falsely green if nothing is announced: the event itself is compared, with its run. */
  it('is announced with the run that ended, not as whatever runs now', async () => {
    const events: RunEventDetail[] = [];
    const off = onRun((detail) => events.push(detail));
    const server = { status: { active: true, runId: 'run-1' } as Status, question: null as PendingQuestion | null };
    const { machine } = await open(server);
    server.status = { active: true, runId: 'run-2' };
    await vi.advanceTimersByTimeAsync(2_000);
    server.status = { active: false };
    await vi.advanceTimersByTimeAsync(2_000);
    expect(events).toEqual([expect.objectContaining({ sessionId: ID, runId: 'run-2' })]);
    off();
    machine.dispose();
  });
});
