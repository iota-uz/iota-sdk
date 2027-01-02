import { describe, expect, it, vi } from 'vitest';
import type { SessionArtifact } from '../types';
import { fetchSession } from './SessionManager';

const table = (number: number): SessionArtifact => ({ id: `art-${number}`, sessionId: 's', messageId: 'a', type: 'table', name: `T${number}`, sizeBytes: 0, createdAt: '2026-02-22T00:00:02.000Z', metadata: { report_plan: { dataset: 'd' }, title: `T${number}`, columns: ['premium'], rows: [[number]] } });
const answer = {
  session: { id: 's', title: 'T', status: 'active', pinned: false, createdAt: '2026-02-22T00:00:00.000Z', updatedAt: '2026-02-22T00:00:00.000Z' },
  turns: [{ id: 't', sessionId: 's', createdAt: '2026-02-22T00:00:00.000Z', userTurn: { id: 'u', content: 'q', attachments: [], createdAt: '2026-02-22T00:00:00.000Z' }, assistantTurn: { id: 'a', role: 'assistant', content: 'x', citations: [], artifacts: [], codeOutputs: [], lifecycle: 'complete', createdAt: '2026-02-22T00:00:01.000Z' } }],
};
const titles = async (fetchArtifacts: Parameters<typeof fetchSession>[2]) =>
  (await fetchSession('s', (async () => answer) as never, fetchArtifacts))!.turns[0].assistantTurn!.renderTables!.map((shown) => shown.title);

describe('fetchSession', () => {
  it('reads every page of the artifacts', async () => {
    // False green if the first page held everything: the second table comes with the second request only.
    const pages = vi.fn(async (_id: string, options?: { offset?: number }) => options?.offset ? { artifacts: [table(2)], hasMore: false, nextOffset: 0 } : { artifacts: [table(1)], hasMore: true, nextOffset: 200 });
    expect((await titles(pages)).sort()).toEqual(['T1', 'T2']);
    expect(pages).toHaveBeenCalledTimes(2);
  });

  it('keeps the tables it has read when a later page fails', async () => {
    // False green if the failure were ignored before the first page too: the first table has to be there.
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    expect(await titles(async (_id, options) => { if (options?.offset) throw new Error('offline'); return { artifacts: [table(1)], hasMore: true, nextOffset: 200 }; })).toEqual(['T1']);
    expect(warn).toHaveBeenCalled();
    warn.mockRestore();
  });
});
