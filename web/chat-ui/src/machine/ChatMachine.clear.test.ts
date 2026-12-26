// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import type { ChatDataSource, StreamChunk } from '../types';
import type { RateLimiter } from '../utils/RateLimiter';
import { ChatMachine } from './ChatMachine';
const rateLimiter = { canMakeRequest: () => true, getTimeUntilNextRequest: () => 0 } as unknown as RateLimiter;
function open() {
  const clearSessionHistory = vi.fn(async () => ({ success: true, deletedMessages: 1, deletedArtifacts: 0 }));
  const compactSessionHistory = vi.fn(async () => ({ accepted: true, runId: '' }));
  const fetchSession = async (id: string) => ({ session: { id, title: '', status: 'active' }, turns: [], pendingQuestion: null });
  const sendMessage = async function* (): AsyncGenerator<StreamChunk> { yield { type: 'done', sessionId: 's1' }; };
  const machine = new ChatMachine({ dataSource: { clearSessionHistory, compactSessionHistory, fetchSession, sendMessage } as unknown as ChatDataSource, rateLimiter });
  machine.setSessionId('s1');
  return { machine, clearSessionHistory, compactSessionHistory };
}
const input = (machine: ChatMachine) => machine.getInputSnapshot();
describe('/clear', () => {
  it('deletes nothing before the reader agrees', async () => {
    // False green: a command that never works deletes nothing either, so the agreed one must delete once.
    const { machine, clearSessionHistory } = open();
    await machine.sendMessage('/clear');
    expect(input(machine).clearRequested).toBe(true);
    input(machine).cancelClear();
    await input(machine).confirmClear();
    expect(clearSessionHistory).not.toHaveBeenCalled();
    await machine.sendMessage('/clear');
    await input(machine).confirmClear();
    await input(machine).confirmClear();
    expect(clearSessionHistory.mock.calls).toEqual([['s1']]);
    expect(input(machine).clearRequested).toBe(false);
  });
  it('asks as well when the command waited in the queue', async () => {
    // False green: the queue must really send it, so the request is awaited after an ordinary message.
    const { machine, clearSessionHistory } = open();
    input(machine).enqueueMessage('/clear', []);
    await machine.sendMessage('Привет');
    await vi.waitFor(() => expect(input(machine).clearRequested).toBe(true));
    expect(clearSessionHistory).not.toHaveBeenCalled();
  });
  it('forgets the question when another chat is opened', async () => {
    // False green: the same steps without the switch do delete, as the first test shows.
    const { machine, clearSessionHistory } = open();
    await machine.sendMessage('/clear');
    machine.setSessionId('s2');
    await input(machine).confirmClear();
    expect(clearSessionHistory).not.toHaveBeenCalled();
  });
  it('refuses text after a command', async () => {
    // False green: an unknown command is refused with another message, so the reason is compared.
    const { machine, clearSessionHistory, compactSessionHistory } = open();
    for (const command of ['/clear extra', '/compact extra args']) {
      await machine.sendMessage(command);
      expect(input(machine)).toMatchObject({ inputError: 'BiChat.Slash.ErrorNoArguments', clearRequested: false });
    }
    expect(clearSessionHistory).not.toHaveBeenCalled();
    expect(compactSessionHistory).not.toHaveBeenCalled();
  });
});
