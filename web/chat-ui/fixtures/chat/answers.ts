import type { ActiveRunDelivery, ChatDataSource, StreamChunk } from '@iota-uz/sdk/chat-ui';
import { makeSource } from './gallery-data';

// A server shared by every tab of the browser: runs go on after the reader leaves, and only finish() ends them.
const ACTIVE = 'fixture.active-runs';
const readActive = (): Record<string, string> => JSON.parse(localStorage.getItem(ACTIVE) ?? '{}');
const writeActive = (runs: Record<string, string>) => localStorage.setItem(ACTIVE, JSON.stringify(runs));
const channel = new BroadcastChannel('fixture.runs');
const listeners = new Set<(event: ActiveRunDelivery) => void>();
channel.onmessage = message => { for (const listener of listeners) listener(message.data); };
const publish = (event: ActiveRunDelivery) => { channel.postMessage(event); for (const listener of [...listeners]) listener(event); };

export const answers = {
 subscriptions: 0,
 active: readActive,
 finish(sessionId: string, status: ActiveRunDelivery['status'] = 'completed') {
  const { [sessionId]: runId, ...rest } = readActive();
  writeActive(rest);
  publish({ event: 'update', sessionId, runId, status, updatedAt: Date.now() });
 },
 colleague: (sessionId: string) => publish({ event: 'update', sessionId, runId: 'colleague-run', status: 'completed', updatedAt: Date.now() }),
};

/** lost: the last question has no answer. broken: this chat does not load. */
export function makeAnsweringSource({ channelDown, lost, broken }: { channelDown: boolean; lost: boolean; broken: string | null }): ChatDataSource {
 const base = makeSource('ok');
 return {
  ...base,
  fetchSession: async (id: string) => {
   if (id === broken) throw new Error('failed to fetch');
   const chat = (await base.fetchSession(id))!;
   return lost ? { ...chat, turns: chat.turns.map((turn, index) => index === chat.turns.length - 1 ? { ...turn, assistantTurn: undefined } : turn) } : chat;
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
  // The run ends a little later, when a test calls finish().
  stopGeneration: async () => {},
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
