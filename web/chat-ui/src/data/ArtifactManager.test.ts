import { describe, expect, it } from 'vitest';
import { fetchFigureRecords } from './ArtifactManager';

describe('fetchFigureRecords', () => {
  it('keeps the names of the money columns', async () => {
    // False green in the browser tests: their data source gives the drawer a ready table.
    const call = (async () => ({ status: 'ok', columns: ['number', 'premium'], rows: [['P-1', 20.5]], count: 1, moneyColumns: ['premium'] })) as unknown as Parameters<typeof fetchFigureRecords>[0];
    expect((await fetchFigureRecords(call, 'art-1', 0, 'premium')).table.moneyColumns).toEqual(['premium']);
  });
});
