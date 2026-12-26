import { describe, expect, it } from 'vitest';
import type { ConversationTurn, SessionArtifact } from '../types';
import { MessageRole } from '../types';
import { attachArtifactsToTurns } from './mappers';

describe('attachArtifactsToTurns table artifacts', () => {
  it('attaches table artifact metadata to assistant turn renderTables', () => {
    const assistantId = 'msg-assistant-1';
    const turns: ConversationTurn[] = [
      {
        id: 'turn-1',
        sessionId: 'session-1',
        createdAt: '2026-02-22T00:00:00.000Z',
        userTurn: {
          id: 'user-1',
          content: 'Show revenue',
          attachments: [],
          createdAt: '2026-02-22T00:00:00.000Z',
        },
        assistantTurn: {
          id: assistantId,
          role: MessageRole.Assistant,
          content: 'Here is the table.',
          citations: [],
          artifacts: [],
          codeOutputs: [],
          lifecycle: 'complete',
          createdAt: '2026-02-22T00:00:01.000Z',
        },
      },
    ];

    const tableArtifact: SessionArtifact = {
      id: 'art-table-1',
      sessionId: 'session-1',
      messageId: assistantId,
      type: 'table',
      name: 'Revenue',
      sizeBytes: 0,
      createdAt: '2026-02-22T00:00:02.000Z',
      metadata: {
        query: 'SELECT * FROM revenue LIMIT 10',
        columns: ['region', 'amount'],
        headers: ['Region', 'Amount'],
        rows: [['North', 100], ['South', 200]],
        total_rows: 2,
        page_size: 25,
        truncated: false,
      },
    };

    const result = attachArtifactsToTurns(turns, [tableArtifact]);
    expect(result).toHaveLength(1);
    const assistant = result[0]?.assistantTurn;
    expect(assistant?.renderTables).toBeDefined();
    expect(assistant?.renderTables).toHaveLength(1);
    expect(assistant?.renderTables?.[0].query).toBe('SELECT * FROM revenue LIMIT 10');
    expect(assistant?.renderTables?.[0].columns).toEqual(['region', 'amount']);
    expect(assistant?.renderTables?.[0].headers).toEqual(['Region', 'Amount']);
    expect(assistant?.renderTables?.[0].totalRows).toBe(2);
  });

  it('dedupes table artifact against tool-call-derived renderTables', () => {
    const assistantId = 'msg-assistant-2';
    const turns: ConversationTurn[] = [
      {
        id: 'turn-2',
        sessionId: 'session-1',
        createdAt: '2026-02-22T00:00:00.000Z',
        userTurn: {
          id: 'user-2',
          content: 'Show table',
          attachments: [],
          createdAt: '2026-02-22T00:00:00.000Z',
        },
        assistantTurn: {
          id: assistantId,
          role: MessageRole.Assistant,
          content: 'Done.',
          citations: [],
          artifacts: [],
          codeOutputs: [],
          lifecycle: 'complete',
          createdAt: '2026-02-22T00:00:01.000Z',
          toolCalls: [
            {
              id: 'tc-1',
              name: 'render_table',
              arguments: '{}',
              result: JSON.stringify({
                query: 'SELECT 1',
                columns: ['a'],
                headers: ['A'],
                rows: [[1]],
                total_rows: 1,
                page_size: 25,
                truncated: false,
              }),
            },
          ],
        },
      },
    ];

    const tableArtifact: SessionArtifact = {
      id: 'art-table-2',
      sessionId: 'session-1',
      messageId: assistantId,
      type: 'table',
      name: 'Table',
      sizeBytes: 0,
      createdAt: '2026-02-22T00:00:02.000Z',
      metadata: {
        query: 'SELECT 1',
        columns: ['a'],
        headers: ['A'],
        rows: [[1]],
        total_rows: 1,
        page_size: 25,
        truncated: false,
      },
    };

    const result = attachArtifactsToTurns(turns, [tableArtifact]);
    expect(result).toHaveLength(1);
    const assistant = result[0]?.assistantTurn;
    expect(assistant?.renderTables).toHaveLength(1);
  });

  it('uses row_count metadata as totalRows fallback when total_rows is missing', () => {
    const assistantId = 'msg-assistant-3';
    const turns: ConversationTurn[] = [
      {
        id: 'turn-3',
        sessionId: 'session-1',
        createdAt: '2026-02-22T00:00:00.000Z',
        userTurn: {
          id: 'user-3',
          content: 'Show revenue',
          attachments: [],
          createdAt: '2026-02-22T00:00:00.000Z',
        },
        assistantTurn: {
          id: assistantId,
          role: MessageRole.Assistant,
          content: 'Here is the table.',
          citations: [],
          artifacts: [],
          codeOutputs: [],
          lifecycle: 'complete',
          createdAt: '2026-02-22T00:00:01.000Z',
        },
      },
    ];

    const tableArtifact: SessionArtifact = {
      id: 'art-table-3',
      sessionId: 'session-1',
      messageId: assistantId,
      type: 'table',
      name: 'Revenue',
      sizeBytes: 0,
      createdAt: '2026-02-22T00:00:02.000Z',
      metadata: {
        query: 'SELECT * FROM revenue LIMIT 10',
        columns: ['region', 'amount'],
        headers: ['Region', 'Amount'],
        rows: [['North', 100], ['South', 200]],
        row_count: 19,
        page_size: 25,
        truncated: false,
      },
    };

    const result = attachArtifactsToTurns(turns, [tableArtifact]);
    const assistant = result[0]?.assistantTurn;
    expect(assistant?.renderTables?.[0]?.totalRows).toBe(19);
  });

  it('gives the shown table what the reader may open and keeps its export', () => {
    // False green: a table without a tool result would hide that the stored copy is dropped as a repeat.
    const rows = [['P-1', 'id-1'], ['P-2', 'id-2']];
    const result = JSON.stringify({ query: 'SELECT 1', columns: ['number', 'id'], headers: ['No', 'id'], rows, total_rows: 2, export: { url: '/x.xlsx' }, record_links: [{ column: 'number', id_column: 'id', kind: 'policy' }] });
    const turns = [{ id: 't', sessionId: 's', createdAt: '', userTurn: { id: 'u', content: '', attachments: [], createdAt: '' }, assistantTurn: { id: 'a', role: MessageRole.Assistant, content: '', citations: [], artifacts: [], codeOutputs: [], lifecycle: 'complete', createdAt: '', toolCalls: [{ id: 'c', name: 'render_table', arguments: '{}', result }] } }] as unknown as ConversationTurn[];
    const artifact = (id: string, metadata: Record<string, unknown>): SessionArtifact => ({ id, sessionId: 's', messageId: 'a', type: 'table', name: 'T', sizeBytes: 0, createdAt: '2026-02-22T00:00:02.000Z', metadata });
    const tables = attachArtifactsToTurns(turns, [
      artifact('art-1', { query: 'SELECT 1', columns: ['number', 'id'], rows, record_links: [{ column: 'number', id_column: 'id', kind: 'policy' }], record_urls: { number: ['/p/1', ''] } }),
      artifact('art-2', { report_plan: { dataset: 'd' }, columns: ['premium'], rows: [[5]], record_figures: ['premium'] }),
      artifact('art-3', { columns: ['premium'], rows: [[5]] }),
    ])[0].assistantTurn!.renderTables!;
    expect(tables).toHaveLength(2);
    expect(tables[0]).toMatchObject({ artifactId: 'art-1', export: { url: '/x.xlsx' }, recordUrls: { number: ['/p/1', null] } });
    expect(tables[1]).toMatchObject({ artifactId: 'art-2', recordFigures: ['premium'] });
  });

  it('gives a repeated query the links of its own rows', () => {
    // False green with equal rows: the two runs of one query differ only by what the data was.
    const run = (id: string, rows: unknown[][]) => ({ id, name: 'render_table', arguments: '{}', result: JSON.stringify({ query: 'SELECT 1', columns: ['number'], headers: ['No'], rows, total_rows: rows.length }) });
    const first = [['P-1'], ['P-2']], second = [['P-2'], ['P-3']];
    const turns = [{ id: 't', sessionId: 's', createdAt: '', userTurn: { id: 'u', content: '', attachments: [], createdAt: '' }, assistantTurn: { id: 'a', role: MessageRole.Assistant, content: '', citations: [], artifacts: [], codeOutputs: [], lifecycle: 'complete', createdAt: '', toolCalls: [run('c1', first), run('c2', second)] } }] as unknown as ConversationTurn[];
    const artifact = (id: string, rows: unknown[][], urls: string[]): SessionArtifact => ({ id, sessionId: 's', messageId: 'a', type: 'table', name: 'T', sizeBytes: 0, createdAt: '2026-02-22T00:00:02.000Z', metadata: { query: 'SELECT 1', columns: ['number'], rows, record_urls: { number: urls } } });
    const tables = attachArtifactsToTurns(turns, [artifact('art-2', second, ['/p/2', '/p/3']), artifact('art-1', first, ['/p/1', '/p/2']), artifact('art-3', [['P-9']], ['/p/9'])])[0].assistantTurn!.renderTables!;
    for (const table of tables)
      expect(table.recordUrls?.number ?? []).toEqual(table.rows.map(([number]) => `/p/${String(number).slice(2)}`));
    expect(tables.length).toBeGreaterThan(0);
  });

  it('gives both cards of a call made twice the links of the one table that is stored', () => {
    // False green with one call: the second card is the one that used to stay without links.
    const call = (id: string) => ({ id, name: 'render_table', arguments: '{}', result: JSON.stringify({ query: 'SELECT 1', columns: ['number'], headers: ['No'], rows: [['P-1']], total_rows: 1 }) });
    const turns = [{ id: 't', sessionId: 's', createdAt: '', userTurn: { id: 'u', content: '', attachments: [], createdAt: '' }, assistantTurn: { id: 'a', role: MessageRole.Assistant, content: '', citations: [], artifacts: [], codeOutputs: [], lifecycle: 'complete', createdAt: '', toolCalls: [call('c1'), call('c2')] } }] as unknown as ConversationTurn[];
    const stored: SessionArtifact = { id: 'art-1', sessionId: 's', messageId: 'a', type: 'table', name: 'T', sizeBytes: 0, createdAt: '', metadata: { query: 'SELECT 1', columns: ['number'], rows: [['P-1']], record_urls: { number: ['/p/1'] } } };
    const tables = attachArtifactsToTurns(turns, [stored])[0].assistantTurn!.renderTables!;
    expect(tables.map((table) => table.recordUrls?.number)).toEqual(tables.map(() => ['/p/1']));
  });
});
