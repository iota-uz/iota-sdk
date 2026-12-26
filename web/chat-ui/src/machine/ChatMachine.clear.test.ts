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
describe('commands that delete messages', () => {
  it('deletes nothing before the reader agrees', async () => {
    // False green: a command that never works deletes nothing either, so the agreed one must delete once.
    const { machine, clearSessionHistory } = open();
    await machine.sendMessage('/clear');
    expect(input(machine).commandToConfirm).toBe('/clear');
    input(machine).cancelCommand();
    await input(machine).confirmCommand();
    expect(clearSessionHistory).not.toHaveBeenCalled();
    await machine.sendMessage('/clear');
    await input(machine).confirmCommand();
    await input(machine).confirmCommand();
    expect(clearSessionHistory.mock.calls).toEqual([['s1']]);
    expect(input(machine).commandToConfirm).toBeNull();
  });
  it('replaces the history with a summary only after consent', async () => {
    // False green: the wrong command could run on consent, so /clear must stay unused.
    const { machine, clearSessionHistory, compactSessionHistory } = open();
    await machine.sendMessage('/compact');
    expect(input(machine).commandToConfirm).toBe('/compact');
    input(machine).cancelCommand();
    await input(machine).confirmCommand();
    expect(compactSessionHistory).not.toHaveBeenCalled();
    await machine.sendMessage('/compact');
    await input(machine).confirmCommand();
    expect(compactSessionHistory.mock.calls).toEqual([['s1']]);
    expect(clearSessionHistory).not.toHaveBeenCalled();
  });
  it.each(['/clear', '/compact'])('asks as well when %s waited in the queue', async (command) => {
    // False green: the queue must really send it, so the request is awaited after an ordinary message.
    const { machine, clearSessionHistory, compactSessionHistory } = open();
    input(machine).enqueueMessage(command, []);
    await machine.sendMessage('Привет');
    await vi.waitFor(() => expect(input(machine).commandToConfirm).toBe(command));
    expect(compactSessionHistory).not.toHaveBeenCalled();
    expect(clearSessionHistory).not.toHaveBeenCalled();
  });
  it('forgets the question when another chat is opened', async () => {
    // False green: the same steps without the switch do delete, as the first test shows.
    const { machine, clearSessionHistory } = open();
    await machine.sendMessage('/clear');
    machine.setSessionId('s2');
    await input(machine).confirmCommand();
    expect(clearSessionHistory).not.toHaveBeenCalled();
  });
  it('refuses text after a command', async () => {
    // False green: an unknown command is refused with another message, so the reason is compared.
    const { machine, clearSessionHistory, compactSessionHistory } = open();
    for (const command of ['/clear extra', '/compact extra args']) {
      await machine.sendMessage(command);
      expect(input(machine)).toMatchObject({ inputError: 'BiChat.Slash.ErrorNoArguments', commandToConfirm: null });
    }
    expect(clearSessionHistory).not.toHaveBeenCalled();
    expect(compactSessionHistory).not.toHaveBeenCalled();
  });
});
