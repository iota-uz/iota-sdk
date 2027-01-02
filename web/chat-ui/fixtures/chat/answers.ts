import type { ActiveRunDelivery, ChatDataSource, StreamChunk } from '@iota-uz/sdk/chat-ui';
import { makeSource, pendingQuestion } from './gallery-data';

// A server shared by every tab of the browser: runs go on after the reader leaves, and only finish() ends them.
const ACTIVE = 'fixture.active-runs';
const readActive = (): Record<string, string> => JSON.parse(localStorage.getItem(ACTIVE) ?? '{}');
const writeActive = (runs: Record<string, string>) => localStorage.setItem(ACTIVE, JSON.stringify(runs));
const channel = new BroadcastChannel('fixture.runs');
const listeners = new Set<(event: ActiveRunDelivery) => void>();
channel.onmessage = message => { for (const listener of listeners) listener(message.data); };
const publish = (event: ActiveRunDelivery) => { channel.postMessage(event); for (const listener of [...listeners]) listener(event); };

// What the server knows about a chat, shared by the tabs too: chats created here, and chats that are not as the list says.
type ChatState = 'created' | 'gone' | 'leaving' | 'denied' | 'resume-failed' | 'question' | 'empty' | 'broken' | 'slow';
const CHATS = 'fixture.chats';
const readChats = (): Record<string, ChatState> => JSON.parse(localStorage.getItem(CHATS) ?? '{}');
const setChat = (sessionId: string, state: ChatState) => localStorage.setItem(CHATS, JSON.stringify({ ...readChats(), [sessionId]: state }));

export const answers = {
 subscriptions: 0,
 stopped: [] as string[],
 active: readActive,
 chat: setChat,
 finish(sessionId: string, status: ActiveRunDelivery['status'] = 'completed') {
  const { [sessionId]: runId, ...rest } = readActive();
  writeActive(rest);
  publish({ event: 'update', sessionId, runId, status, updatedAt: Date.now() });
 },
 colleague: (sessionId: string) => publish({ event: 'update', sessionId, runId: 'colleague-run', status: 'completed', updatedAt: Date.now() }),
};

/** lost: the last question has no answer. broken: this chat does not load. more: the list is not complete. */
export function makeAnsweringSource({ channelDown, lost, broken, more }: { channelDown: boolean; lost: boolean; broken: string | null; more: boolean }): ChatDataSource {
 const base = makeSource('ok');
 return {
  ...base,
  fetchSession: async (id: string) => {
   const state = readChats()[id];
   if (id === broken || state === 'broken') throw new Error('failed to fetch');
   if (state === 'slow') return new Promise<never>(() => {});
   if (state === 'gone') return null;
   // Deleted too, but the answer comes only when a test says 'gone'.
   if (state === 'leaving') { while (readChats()[id] === 'leaving') await new Promise(resolve => setTimeout(resolve, 50)); return null; }
   if (state === 'denied') throw Object.assign(new Error('permission denied'), { code: 'forbidden' });
   const found = (await base.fetchSession(id))!;
   const chat = { ...found, session: { ...found.session, id } };
   const last = chat.turns.at(-1)!;
   if (state === 'empty') return { ...chat, turns: [...chat.turns.slice(0, -1), { ...last, assistantTurn: { ...last.assistantTurn!, content: '', toolCalls: [], artifacts: [] } }] };
   // As on the server: an answered question stays submitted while its run is active and reopens when that run is stopped.
   if (state === 'resume-failed' || state === 'question') return { ...chat, pendingQuestion: { ...pendingQuestion(), status: readActive()[id] ? 'ANSWER_SUBMITTED' : state === 'question' ? 'PENDING' : 'ANSWER_RESUME_FAILED' } };
   return lost ? { ...chat, turns: chat.turns.map((turn, index) => index === chat.turns.length - 1 ? { ...turn, assistantTurn: undefined } : turn) } : chat;
  },
  listSessions: async (options?: { includeArchived?: boolean }) => {
   const list = await base.listSessions(options);
   const created = Object.keys(readChats()).filter(id => readChats()[id] === 'created').map(id => ({ ...list.sessions[0], id, title: 'Премии за квартал' }));
   return { ...list, sessions: [...created, ...list.sessions], hasMore: more };
  },
  createSession: async () => {
   const chat = await base.createSession();
   setChat(chat.id, 'created');
   return chat;
  },
  async *sendMessage(sessionId: string, _content: string, _files: unknown, signal?: AbortSignal): AsyncGenerator<StreamChunk> {
   const runId = crypto.randomUUID();
   writeActive({ ...readActive(), [sessionId]: runId });
   yield { type: 'stream_started', runId } as StreamChunk;
   yield { type: 'thinking', content: 'Считаю премии по филиалам.' };
   const status = await new Promise<string | undefined>(resolve => {
    const listener = (event: ActiveRunDelivery) => { if (event.runId === runId) { listeners.delete(listener); resolve(event.status); } };
    listeners.add(listener);
    signal?.addEventListener('abort', () => { listeners.delete(listener); resolve(undefined); }, { once: true });
   });
   if (!status) return;
   if (status !== 'completed') { yield { type: 'error', error: 'provider_timeout' }; return; }
   yield { type: 'chunk', content: 'Готово.' };
   yield { type: 'done' };
  },
  submitQuestionAnswers: async (sessionId: string) => {
   const runId = crypto.randomUUID();
   writeActive({ ...readActive(), [sessionId]: runId });
   setChat(sessionId, 'resume-failed');
   return { success: true, data: { accepted: true, operation: 'question_submit', sessionId, runId, startedAt: Date.now() } };
  },
  resumeStream: async (_sessionId: string, runId: string, _onChunk: unknown, signal?: AbortSignal) => new Promise<void>((resolve, reject) => {
   const listener = (event: ActiveRunDelivery) => { if (event.runId === runId) { listeners.delete(listener); resolve(); } };
   listeners.add(listener);
   signal?.addEventListener('abort', () => { listeners.delete(listener); reject(new DOMException('Stream cancelled', 'AbortError')); }, { once: true });
  }),
  // The run ends a little later, when a test calls finish().
  stopGeneration: async (sessionId: string) => { answers.stopped.push(sessionId); },
  getStreamStatus: async (sessionId: string) => { const runId = readActive()[sessionId]; return { active: Boolean(runId), runId }; },
  subscribeActiveRuns: async ({ onEvent, signal }: Parameters<NonNullable<ChatDataSource['subscribeActiveRuns']>>[0]) => {
   if (channelDown) throw new Error('active runs are unavailable');
   answers.subscriptions += 1;
   listeners.add(onEvent);
   await new Promise<void>(resolve => signal?.addEventListener('abort', () => resolve(), { once: true }));
   answers.subscriptions -= 1;
   listeners.delete(onEvent);
  },
 } as unknown as ChatDataSource;
}
