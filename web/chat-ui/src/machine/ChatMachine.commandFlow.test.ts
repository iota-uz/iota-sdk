// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ChatDataSource, ConversationTurn, StreamChunk } from '../types';
import type { RateLimiter } from '../utils/RateLimiter';
import { ChatMachine } from './ChatMachine';
const rateLimiter = { canMakeRequest: () => true, getTimeUntilNextRequest: () => 0 } as unknown as RateLimiter;
const turn = (sessionId: string, id: string): ConversationTurn => ({
  id, sessionId, createdAt: '2026-01-01T00:00:00Z',
  userTurn: { id: `${id}-user`, content: `Вопрос ${id}`, attachments: [], createdAt: '2026-01-01T00:00:00Z' },
  assistantTurn: { id: `${id}-answer`, content: `Ответ ${id}`, citations: [], artifacts: [], codeOutputs: [], lifecycle: 'complete', createdAt: '2026-01-01T00:00:00Z' },
} as unknown as ConversationTurn);
function later<T>() {
  let resolve!: (value: T) => void;
  let reject!: (error: unknown) => void;
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
const settle = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); };
/** A server with chats s1 and s2. `log` keeps what reached it, in order. */
async function open(overrides: Partial<Record<keyof ChatDataSource, unknown>> = {}) {
  const log: string[] = [];
  const chats: Record<string, ConversationTurn[]> = { s1: [turn('s1', 'one')], s2: [turn('s2', 'two')] };
  const source = {
    fetchSession: async (id: string) => ({ session: { id, title: id, status: 'active' }, turns: [...chats[id]], pendingQuestion: null }),
    getStreamStatus: vi.fn(async () => ({ active: false } as { active: boolean; runId?: string })),
    resumeStream: async () => { chats.s1 = [turn('s1', 'summary')]; },
    clearSessionHistory: async (id: string) => { log.push('/clear'); chats[id] = []; return { success: true, deletedMessages: 1, deletedArtifacts: 0 }; },
    compactSessionHistory: async () => { log.push('/compact'); return { accepted: true, runId: 'compact-run' }; },
    sendMessage: async function* (id: string, content: string): AsyncGenerator<StreamChunk> {
      log.push(content);
      chats[id] = [...chats[id], turn(id, content)];
      yield { type: 'done', sessionId: id };
    },
    ...overrides,
  };
  const machine = new ChatMachine({ dataSource: source as unknown as ChatDataSource, rateLimiter });
  machine.setSessionId('s1');
  await settle();
  const view = () => ({
    turns: machine.getMessagingSnapshot().turns.map((item) => item.id),
    title: machine.getSessionSnapshot().session?.title,
    loading: machine.getMessagingSnapshot().loading,
    compacting: machine.getMessagingSnapshot().isCompacting,
    working: machine.getMessagingSnapshot().generationInProgress,
    error: machine.getInputSnapshot().inputError,
  });
  const queue = (...items: string[]) => items.forEach((item) => machine.getInputSnapshot().enqueueMessage(item, []));
  const asked = () => machine.getInputSnapshot().commandToConfirm;
  const agree = () => machine.getInputSnapshot().confirmCommand();
  return { machine, source, log, chats, view, queue, asked, agree };
}
beforeEach(() => { sessionStorage.clear(); vi.useFakeTimers(); });
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); });
describe('a chat opened while a command of the previous one still runs', () => {
  const second = { turns: ['two'], title: 's2', loading: false, compacting: false, working: false, error: null };
  const accepted = { accepted: true, runId: 'compact-run' };
  it.each([
    ['the request is accepted', 'compactSessionHistory', accepted],
    ['the request fails', 'compactSessionHistory', new Error('offline')],
    ['the summary is ready', 'resumeStream', undefined],
    ['the summary is lost', 'resumeStream', new Error('offline')],
  ] as const)('keeps its own messages when %s', async (_, method, outcome) => {
    // False green: a step that is never reached changes nothing, so the call is required before the switch.
    const step = later<unknown>();
    const call = vi.fn(() => step.promise);
    const { machine, view, agree } = await open({ [method]: call });
    await machine.sendMessage('/compact');
    const done = agree();
    await settle();
    expect(call).toHaveBeenCalledOnce();
    expect(view()).toMatchObject({ loading: true, compacting: true });
    machine.setSessionId('s2');
    await settle();
    expect(view()).toEqual(second);
    if (outcome instanceof Error) step.reject(outcome); else step.resolve(outcome);
    await done;
    await vi.advanceTimersByTimeAsync(10_000);
    expect(view()).toEqual(second);
  });
  it.each(['/clear', '/compact'])('keeps its own messages when the new history of %s arrives', async (command) => {
    // False green: the late answer must be the one after the command, so the number of requests is checked.
    const { machine, source, view, agree, log } = await open();
    const fetchSession = source.fetchSession;
    const step = later<void>();
    source.fetchSession = async (id) => { if (log.includes(command) && id === 's1') await step.promise; return fetchSession(id); };
    await machine.sendMessage(command);
    const done = agree();
    await settle();
    expect(log).toEqual([command]);
    machine.setSessionId('s2');
    await settle();
    step.resolve();
    await done;
    expect(view()).toEqual(second);
  });
  it('keeps its own messages when /debug has loaded the previous chat again', async () => {
    // False green: without the permission /debug asks nothing, so a second request for s1 is required.
    window.__APPLET_CONTEXT__ = { extensions: { debug: { allowed: true } } } as never;
    const { machine, source, view } = await open();
    const fetchSession = source.fetchSession;
    const step = later<void>();
    source.fetchSession = vi.fn(async (id: string) => { if (id === 's1') await step.promise; return fetchSession(id); });
    const done = machine.sendMessage('/debug');
    await settle();
    expect(source.fetchSession).toHaveBeenCalledWith('s1');
    machine.setSessionId('s2');
    await settle();
    machine.getInputSnapshot().setMessage('Черновик');
    step.resolve();
    await done;
    delete (window as { __APPLET_CONTEXT__?: unknown }).__APPLET_CONTEXT__;
    expect(view()).toEqual(second);
    expect(machine.getInputSnapshot().message).toBe('Черновик');
  });
  it('stays busy when the previous chat reports the end of its own answer', async () => {
    // False green: the second chat must be busy before the late report, or there is nothing to lose.
    const { machine, source, view } = await open();
    const step = later<{ active: boolean }>();
    source.getStreamStatus.mockImplementation(async () => ({ active: true, runId: 'another-tab' }));
    machine.setSessionId('s2');
    await settle();
    source.getStreamStatus.mockImplementationOnce(() => step.promise);
    await vi.advanceTimersByTimeAsync(2_000);
    machine.setSessionId('s1');
    await settle();
    expect(view()).toMatchObject({ title: 's1', working: true });
    step.resolve({ active: false });
    await settle();
    expect(view()).toMatchObject({ title: 's1', working: true });
  });
  it('stays busy when the status of the previous chat could not be read', async () => {
    // False green: the second chat must be busy before the late failure, or there is nothing to lose.
    const { machine, source, view } = await open();
    const step = later<{ active: boolean }>();
    source.getStreamStatus.mockImplementationOnce(() => step.promise);
    machine.setSessionId('s2');
    await settle();
    source.getStreamStatus.mockImplementation(async () => ({ active: true, runId: 'another-tab' }));
    machine.setSessionId('s1');
    await settle();
    expect(view()).toMatchObject({ working: true });
    step.reject(new Error('offline'));
    await settle();
    expect(view()).toMatchObject({ title: 's1', working: true });
  });
});
describe.each(['/clear', '/compact'])('%s and an answer from another tab', (command) => {
  it('is refused with a reason while the answer is written', async () => {
    // False green: any refusal opens no dialog, so the reason is compared, and the same command is asked about afterwards.
    const { machine, source, asked, view, chats } = await open();
    source.getStreamStatus.mockImplementation(async () => ({ active: true, runId: 'another-tab' }));
    machine.setSessionId('s2');
    await settle();
    await machine.sendMessage(command);
    expect(asked()).toBeNull();
    expect(view()).toMatchObject({ working: true, error: 'BiChat.Slash.ErrorAnswerInProgress' });
    source.getStreamStatus.mockImplementation(async () => ({ active: false }));
    chats.s2.push(turn('s2', 'fresh'));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(view().turns).toEqual(['two', 'fresh']);
    await machine.sendMessage(command);
    expect(asked()).toBe(command);
  });
  it('is refused while a reloaded page shows the rest of the answer', async () => {
    // False green: the page must really be receiving the answer, so the received text is compared.
    const { machine, asked, view } = await open({
      getStreamStatus: async () => ({ active: true, runId: 'own-run' }),
      resumeStream: (_: string, __: string, onChunk: (chunk: StreamChunk) => void) => { onChunk({ type: 'content', content: 'Начало' } as StreamChunk); return new Promise(() => undefined); },
    });
    sessionStorage.setItem('bichat.run.s2', 'own-run');
    machine.setSessionId('s2');
    await settle();
    expect(machine.getMessagingSnapshot().streamingContent).toBe('Начало');
    await machine.sendMessage(command);
    expect(asked()).toBeNull();
    expect(view().error).toBe('BiChat.Slash.ErrorAnswerInProgress');
  });
  it('deletes nothing when the answer began after the question', async () => {
    // False green: the dialog must have been open, and the view must learn about the answer from this check.
    const { machine, source, asked, agree, log, view } = await open();
    await machine.sendMessage(command);
    expect(asked()).toBe(command);
    source.getStreamStatus.mockImplementation(async () => ({ active: true, runId: 'another-tab' }));
    await agree();
    expect(log).toEqual([]);
    expect(view()).toMatchObject({ loading: false, compacting: false, working: true, error: 'BiChat.Slash.ErrorAnswerInProgress' });
  });
  it('shows an answer that nobody has seen instead of deleting it', async () => {
    // False green: a second consent, with the answer on the screen, must delete.
    const { machine, asked, agree, log, view, chats } = await open();
    await machine.sendMessage(command);
    chats.s1.push(turn('s1', 'fresh'));
    await agree();
    expect(log).toEqual([]);
    expect(view()).toMatchObject({ turns: ['one', 'fresh'], loading: false, compacting: false, error: 'BiChat.Slash.ErrorNewAnswer' });
    await machine.sendMessage(command);
    expect(asked()).toBe(command);
    await agree();
    expect(log).toEqual([command]);
  });
  it('takes the question back when an answer starts or arrives', async () => {
    // False green: the dialog must be open before each event.
    const { machine, asked, view, chats } = await open();
    await machine.sendMessage(command);
    expect(asked()).toBe(command);
    chats.s1.push(turn('s1', 'fresh'));
    machine.getSessionSnapshot().retryFetchSession();
    await settle();
    expect(asked()).toBeNull();
    expect(view()).toMatchObject({ turns: ['one', 'fresh'], error: 'BiChat.Slash.ErrorNewAnswer' });
    await machine.sendMessage(command);
    expect(asked()).toBe(command);
    const sent = machine.sendMessage('Вопрос из приложения');
    expect(asked()).toBeNull();
    expect(view().error).toBe('BiChat.Slash.ErrorAnswerInProgress');
    await sent;
  });
});
describe('messages queued around a command', () => {
  it.each(['/clear', '/compact'])('go on when %s is cancelled', async (command) => {
    // False green: the queue must stand while the question is open, or the cancel has nothing to continue.
    const { machine, queue, asked, log } = await open();
    queue('до', command, 'после', 'потом');
    await machine.sendMessage('начало');
    await vi.runAllTimersAsync();
    expect(asked()).toBe(command);
    expect(log).toEqual(['начало', 'до']);
    machine.getInputSnapshot().cancelCommand();
    await vi.runAllTimersAsync();
    expect(log).toEqual(['начало', 'до', 'после', 'потом']);
    expect(machine.getInputSnapshot().messageQueue).toEqual([]);
  });
  it.each(['/clear', '/compact'])('are sent before %s or after it, in the order they were written', async (command) => {
    // False green: the order on the server is compared, not only the empty queue.
    const { machine, queue, agree, log, view } = await open();
    queue('до', command, 'после', 'потом');
    await machine.sendMessage('начало');
    await vi.runAllTimersAsync();
    await agree();
    await vi.runAllTimersAsync();
    expect(log).toEqual(['начало', 'до', command, 'после', 'потом']);
    expect(view().turns).toEqual(command === '/clear' ? ['после', 'потом'] : ['summary', 'после', 'потом']);
  });
  it('do not come to the empty chat when they were left before a typed /clear', async () => {
    // False green: the queue must be full before the consent, and a message written after it must go.
    const { machine, source, queue, agree, log, view } = await open();
    queue('старое', 'тоже старое');
    const clear = source.clearSessionHistory;
    source.clearSessionHistory = async (id) => { queue('новое'); return clear(id); };
    await machine.sendMessage('/clear');
    expect(machine.getInputSnapshot().messageQueue).toHaveLength(2);
    await agree();
    await vi.runAllTimersAsync();
    expect(log).toEqual(['/clear', 'новое']);
    expect(view().turns).toEqual(['новое']);
  });
  it.each(['/clear', '/compact'])('stay paused when a typed %s is cancelled', async (command) => {
    // False green: the queue must have stopped before the command and still be able to go, so an ordinary message moves it afterwards.
    const { machine, queue, asked, log } = await open();
    queue('старое');
    await machine.sendMessage(command);
    expect(asked()).toBe(command);
    machine.getInputSnapshot().cancelCommand();
    await vi.runAllTimersAsync();
    expect(log).toEqual([]);
    await machine.sendMessage('новое');
    await vi.runAllTimersAsync();
    expect(log).toEqual(['новое', 'старое']);
  });
  it('stay paused after a typed /compact', async () => {
    // False green: the command itself must have run.
    const { machine, queue, agree, log } = await open();
    queue('старое');
    await machine.sendMessage('/compact');
    await agree();
    await vi.runAllTimersAsync();
    expect(log).toEqual(['/compact']);
    expect(machine.getInputSnapshot().messageQueue).toHaveLength(1);
  });
  it.each([
    ['has extra words', ['/clear лишнее', 'после'], {}, 'BiChat.Slash.ErrorNoArguments'],
    ['is unknown', ['/стереть', 'после'], {}, 'BiChat.Slash.ErrorUnknownCommand'],
    ['meets a new answer', ['/clear', 'после'], {}, 'BiChat.Slash.ErrorNewAnswer'],
    ['/clear fails', ['/clear', 'после'], { clearSessionHistory: async () => { throw new Error('offline'); } }, /./],
    ['/compact fails', ['/compact', 'после'], { compactSessionHistory: async () => { throw new Error('offline'); } }, /./],
  ])('wait in sight when the command before them %s', async (reason, items, overrides, error) => {
    // False green: the command must have been reached, so its own error is compared.
    const { machine, queue, asked, agree, log, chats, view } = await open(overrides);
    queue(...items);
    await machine.sendMessage('начало');
    await vi.runAllTimersAsync();
    if (reason === 'meets a new answer') chats.s1.push(turn('s1', 'fresh'));
    if (asked()) await agree();
    await vi.runAllTimersAsync();
    expect(log).toEqual(['начало']);
    expect(view().error).toMatch(error);
    expect(machine.getInputSnapshot().messageQueue.map((item) => item.content)).toEqual(['после']);
  });
  it.each([
    ['fails', new Error('offline'), 1],
    ['is stopped', new DOMException('stopped', 'AbortError'), 1],
    ['is ready', undefined, 0],
  ])('follow the summary of a queued /compact only when it %s', async (_, outcome, waiting) => {
    // False green: the three outcomes share every step but the last, and one of them sends.
    const { machine, queue, agree, log } = await open({ resumeStream: async () => { if (outcome) throw outcome; } });
    queue('/compact', 'после');
    await machine.sendMessage('начало');
    await vi.runAllTimersAsync();
    await agree();
    await vi.runAllTimersAsync();
    expect(log).toEqual(waiting ? ['начало', '/compact'] : ['начало', '/compact', 'после']);
    expect(machine.getInputSnapshot().messageQueue).toHaveLength(waiting);
  });
  it('do not return to a chat cleared while another one was open', async () => {
    // False green: the queue must be stored before the deletion ends, and what was written during it must stay.
    const { machine, source, queue, agree } = await open();
    const step = later<void>();
    const clear = source.clearSessionHistory;
    source.clearSessionHistory = async (id) => { await step.promise; return clear(id); };
    queue('старое');
    await machine.sendMessage('/clear');
    const done = agree();
    queue('новое');
    await settle();
    machine.setSessionId('s2');
    await settle();
    expect(sessionStorage.getItem('bichat.queue.s1')).toContain('старое');
    step.resolve();
    await done;
    machine.setSessionId('s1');
    await settle();
    expect(machine.getInputSnapshot().messageQueue.map((item) => item.content)).toEqual(['новое']);
  });
  it('are deleted by /clear also when they were edited meanwhile', async () => {
    // False green: the edit must happen after the consent, and a message written after the command must still go.
    const { machine, source, queue, agree, log } = await open();
    const clear = source.clearSessionHistory;
    source.clearSessionHistory = async (id) => { machine.getInputSnapshot().updateQueueItem(0, 'исправлено'); queue('новое'); return clear(id); };
    queue('старое');
    await machine.sendMessage('/clear');
    await agree();
    await vi.runAllTimersAsync();
    expect(log).toEqual(['/clear', 'новое']);
  });
  it('are not lost when the rate limiter refuses them', async () => {
    // False green: the limiter must refuse exactly the queued one, so its error is required.
    const { machine, queue, log, view } = await open();
    const allowed = vi.spyOn(rateLimiter, 'canMakeRequest').mockReturnValueOnce(true).mockReturnValue(false);
    queue('первое', 'второе');
    await machine.sendMessage('начало');
    await vi.runAllTimersAsync();
    expect(view().error).toContain('Rate limit');
    expect(log).toEqual(['начало']);
    expect(machine.getInputSnapshot().messageQueue.map((item) => item.content)).toEqual(['первое', 'второе']);
    allowed.mockReturnValue(true);
    await machine.sendMessage('ещё');
    await vi.runAllTimersAsync();
    expect(log).toEqual(['начало', 'ещё', 'первое', 'второе']);
  });
  it.each(['handleSubmitQuestionAnswers', 'handleRejectPendingQuestion'] as const)('go on when the run after %s is finished by polling', async (method) => {
    // False green: nothing may be sent before the polling ends, and the question must really have been open.
    const question = { id: 'q', turnId: 'one', status: 'PENDING', questions: [] };
    let open_ = true;
    const reply = async () => ({ success: true, data: { runId: 'answer-run' } });
    const { machine, source, queue, log, chats } = await open({ submitQuestionAnswers: reply, rejectPendingQuestion: reply, resumeStream: async () => { throw new Error('delivery failed'); } });
    const fetchSession = source.fetchSession;
    source.fetchSession = async (id) => ({ ...(await fetchSession(id)), pendingQuestion: open_ ? question as never : null });
    machine.setSessionId('s2');
    await settle();
    expect(machine.getMessagingSnapshot().pendingQuestion?.id).toBe('q');
    queue('после');
    source.getStreamStatus.mockImplementation(async () => ({ active: true, runId: 'answer-run' }));
    await machine.getMessagingSnapshot()[method]({} as never);
    await vi.advanceTimersByTimeAsync(5_000);
    expect(log).toEqual([]);
    open_ = false;
    chats.s2.push(turn('s2', 'ответ'));
    source.getStreamStatus.mockImplementation(async () => ({ active: false }));
    await vi.advanceTimersByTimeAsync(5_000);
    expect(log).toEqual(['после']);
  });
  it('follow a summary read by polling after a failed delivery', async () => {
    // False green: the queue must stand until the summary is there.
    const { machine, source, queue, agree, log, chats } = await open({ resumeStream: async () => { throw new Error('delivery failed'); } });
    queue('/compact', 'после');
    await machine.sendMessage('начало');
    await vi.advanceTimersByTimeAsync(10);
    source.getStreamStatus.mockImplementationOnce(async () => ({ active: false })).mockImplementation(async () => ({ active: true, runId: 'compact-run' }));
    await agree();
    await vi.advanceTimersByTimeAsync(5_000);
    expect(log).toEqual(['начало', '/compact']);
    chats.s1 = [turn('s1', 'summary')];
    source.getStreamStatus.mockImplementation(async () => ({ active: false }));
    await vi.advanceTimersByTimeAsync(5_000);
    expect(log).toEqual(['начало', '/compact', 'после']);
  });
  it('are named before a typed /clear deletes them', async () => {
    // False green: a message that stands after a queued command stays, so it must not be named.
    const { machine, queue } = await open();
    queue('старое');
    await machine.sendMessage('/clear');
    expect(machine.getInputSnapshot().queuedBeforeCommand.map((item) => item.content)).toEqual(['старое']);
    machine.getInputSnapshot().cancelCommand();
    machine.getInputSnapshot().removeQueueItem(0);
    queue('/clear', 'после');
    await machine.sendMessage('начало');
    await vi.runAllTimersAsync();
    expect(machine.getInputSnapshot()).toMatchObject({ commandToConfirm: '/clear', queuedBeforeCommand: [] });
  });
  it('go on after a queued /debug', async () => {
    // False green: without the permission the command is refused, so the debug mode must be on.
    window.__APPLET_CONTEXT__ = { extensions: { debug: { allowed: true } } } as never;
    const { machine, queue, log } = await open();
    delete (window as { __APPLET_CONTEXT__?: unknown }).__APPLET_CONTEXT__;
    queue('/debug', 'после');
    await machine.sendMessage('начало');
    await vi.runAllTimersAsync();
    expect(machine.getSessionSnapshot().debugMode).toBe(true);
    expect(log).toEqual(['начало', 'после']);
  });
  it('do not touch the text being typed when one of them fails', async () => {
    // False green: the queued message must really fail, so its error is required.
    const { machine, source, queue } = await open();
    const send = source.sendMessage;
    source.sendMessage = async function* (id, content) { if (content === 'сбой') throw new Error('offline'); yield* send(id, content); };
    queue('сбой');
    await machine.sendMessage('начало');
    machine.getInputSnapshot().setMessage('Черновик');
    await vi.runAllTimersAsync();
    expect(machine.getMessagingSnapshot().streamError).toBeTruthy();
    expect(machine.getInputSnapshot().message).toBe('Черновик');
  });
  it('leave nothing behind when /clear follows a message that failed', async () => {
    // False green: the failed message must be on the screen before the command.
    const { machine, source, agree, view } = await open();
    source.sendMessage = async function* () { yield { type: 'content', content: 'Часть' } as StreamChunk; throw new Error('offline'); };
    await machine.sendMessage('сбой');
    expect(view().turns).toHaveLength(2);
    await machine.sendMessage('/clear');
    await agree();
    expect(view().turns).toEqual([]);
  });
  it('wait on when the answer from another tab that stopped the command has ended', async () => {
    // False green: the end of that answer must have been noticed.
    const { machine, source, queue, agree, log, view } = await open();
    queue('/clear', 'после');
    await machine.sendMessage('начало');
    await vi.advanceTimersByTimeAsync(10);
    source.getStreamStatus.mockImplementation(async () => ({ active: true, runId: 'another-tab' }));
    await agree();
    expect(view().working).toBe(true);
    source.getStreamStatus.mockImplementation(async () => ({ active: false }));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(view().working).toBe(false);
    expect(log).toEqual(['начало']);
    expect(machine.getInputSnapshot().messageQueue).toHaveLength(1);
  });
  it.each([['is ready', 'summary', ['начало', '/compact', 'после']], ['was lost', 'one', ['начало', '/compact']]])('follow a summary read by polling when it %s', async (_, last, sent) => {
    // False green: the stream must have broken, so nothing may be sent before the polling ends.
    const { machine, source, queue, agree, log, chats, view } = await open({ resumeStream: async (_id: string, _run: string, onChunk: (chunk: StreamChunk) => void) => { onChunk({ type: 'error', error: 'offline', errorSource: 'transport' } as StreamChunk); } });
    queue('/compact', 'после');
    await machine.sendMessage('начало');
    await vi.advanceTimersByTimeAsync(10);
    source.getStreamStatus.mockImplementationOnce(async () => ({ active: false })).mockImplementation(async () => ({ active: true, runId: 'compact-run' }));
    await agree();
    expect(view().working).toBe(true);
    expect(log).toEqual(['начало', '/compact']);
    chats.s1 = last === 'summary' ? [turn('s1', 'summary')] : [{ ...turn('s1', 'one'), assistantTurn: undefined } as ConversationTurn];
    source.getStreamStatus.mockImplementation(async () => ({ active: false }));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(log).toEqual(sent);
  });
});
describe('a chat created by its first message', () => {
  it.each([false, true])('is opened when its answer is stored, unless the reader has left: %s', async (left) => {
    // False green: without leaving the same steps must open it.
    const { machine, source } = await open();
    const step = later<void>();
    const fetchSession = source.fetchSession;
    const onSessionCreated = vi.fn();
    Object.assign(source, { createSession: async () => ({ id: 's3' }), sendMessage: async function* () { yield { type: 'content', content: 'Ответ' } as StreamChunk; } });
    source.fetchSession = vi.fn(async (id: string) => { if (id !== 's3') return fetchSession(id); await step.promise; return { ...(await fetchSession('s1')), turns: [turn('s3', 'three')] }; });
    machine.updateConfig({ dataSource: source as unknown as ChatDataSource, onSessionCreated });
    machine.setSessionId('new');
    const done = machine.sendMessage('Привет');
    await settle();
    expect(source.fetchSession).toHaveBeenCalledWith('s3');
    if (left) machine.setSessionId('s2');
    step.resolve();
    await done;
    expect(onSessionCreated.mock.calls).toEqual(left ? [] : [['s3']]);
  });
});
