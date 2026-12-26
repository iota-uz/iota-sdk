import type { ConversationTurn, FigureRecords, RenderTableData } from '@iota-uz/sdk/chat-ui';

const policies: RenderTableData = {
 id: 'tbl-policies', artifactId: 'a-policies', title: 'Крупнейшие договоры ОСАГО', query: 'select …',
 columns: ['policy_number', 'policy_id', 'insurant', 'person_id', 'premium'], columnTypes: ['string', 'string', 'string', 'string', 'number'],
 headers: ['Полис', 'policy_id', 'Страхователь', 'person_id', 'Премия, сум'],
 rows: [['EAI 0004512', 'p-1', 'ООО «Орион Логистика»', 'o-1', 18_400_000], ['EAI 0004498', 'p-2', 'Саидова Нигора', 'o-2', 12_150_000], ['EAI 0003977', 'p-3', 'ИП Рахимов', 'o-3', 9_700_500.5], ['', 'p-4', ' ', 'o-4', 0]],
 totalRows: 4, pageSize: 25, truncated: false,
 recordLinks: [{ column: 'policy_number', idColumn: 'policy_id' }, { column: 'insurant', idColumn: 'person_id' }],
 recordUrls: { policy_number: ['/portfolio/policies/p-1', '/portfolio/policies/p-2', null, '/portfolio/policies/p-4'], insurant: ['/organizations/o-1', 'https://evil.example/', '//evil.example/', '/organizations/o-4'] },
};
const report: RenderTableData = {
 id: 'tbl-report', artifactId: 'a-report', title: 'Начисленная премия по месяцам, 2026 год', query: '',
 columns: ['contract_issued_at', 'premium_currency', 'written_premium', 'record_count'], columnTypes: ['date', 'string', 'number', 'number'], columnPeriods: { contract_issued_at: 'month' },
 headers: ['Месяц', 'Валюта', 'Премия, сум', 'Полисов'],
 rows: [['2026-09-01T00:00:00Z', 'UZS', 40_250_500.5, 3], ['2026-10-01T00:00:00Z', 'UZS', 5_120_000_000, 1234], ['2026-11-01T00:00:00Z', 'UZS', 81_400_000, 5], ['2026-12-01T00:00:00Z', 'UZS', 77_000_000, 4], ['2027-01-01T00:00:00Z', 'UZS', 6_500_000, 1]],
 moneyColumns: ['written_premium'], totalRows: 5, pageSize: 25, truncated: false, export: { url: '/export.xlsx', filename: 'premiya.xlsx' }, recordFigures: ['written_premium', 'record_count'],
};

/** Every state of an opened figure has its own row in the report. */
export const recordTurns = (ago: (minutes: number) => string) => [
 { id: 't1', sessionId: 's1', createdAt: ago(9), userTurn: { id: 't1-u', content: 'Покажи начисленную премию по месяцам и крупнейшие договоры', attachments: [], createdAt: ago(9) }, assistantTurn: { id: 't1-a', role: 'assistant', content: 'Премия выросла в октябре за счёт корпоративных договоров.', citations: [], artifacts: [], codeOutputs: [], renderTables: [report], lifecycle: 'complete', createdAt: ago(8) } },
 { id: 't2', sessionId: 's1', createdAt: ago(5), userTurn: { id: 't2-u', content: 'Какие договоры самые крупные?', attachments: [], createdAt: ago(5) }, assistantTurn: { id: 't2-a', role: 'assistant', content: 'Три крупнейших договора за ноябрь.', citations: [], artifacts: [], codeOutputs: [], renderTables: [policies], lifecycle: 'complete', createdAt: ago(4) } },
] as unknown as ConversationTurn[];

let failed = false;
export async function fetchFigureRecords(artifactId: string, row: number, measure: string): Promise<FigureRecords> {
 const size = row === 1 ? 500 : 3;
 const amounts = row === 0 ? [18_400_000, 12_150_000, 9_700_500.5] : [18_400_000, 12_150_000, 9_700_500];
 const rows = Array.from({ length: size }, (_, i) => [`EAI 000${4512 - i}`, amounts[i % 3], ['ООО «Орион Логистика»', 'Саидова Нигора', 'ИП Рахимов'][i % 3], `2026-09-${String((i % 28) + 1).padStart(2, '0')}`, 'ОСАГО', `p-${i}`]);
 const table: RenderTableData = { id: `${artifactId}:${row}:${measure}`, query: '', columns: ['policy_number', 'written_premium', 'insurant', 'issued', 'product', 'policy_id'], columnTypes: ['string', 'number', 'string', 'date', 'string', 'string'], headers: ['Полис', 'Премия, сум', 'Страхователь', 'Дата договора', 'Продукт', 'policy_id'], rows, totalRows: size, pageSize: 25, truncated: false, moneyColumns: ['written_premium'], recordLinks: [{ column: 'policy_number', idColumn: 'policy_id' }], recordUrls: { policy_number: rows.map((_, i) => `/portfolio/policies/p-${i}`) } };
 if (row === 2) return { status: 'forbidden', table: { ...table, rows: [] }, count: 0, limit: 0, total: '0', figure: '0', matches: false, unit: '' };
 if (row === 3 && !failed) { failed = true; throw new Error('failed to fetch'); }
 if (row === 4) throw Object.assign(new Error('HTTP 403'), { code: 'http_error', details: { status: 403 } });
 return row === 1
  ? { status: 'ok', table, count: 1236, limit: 500, total: '5128300000', figure: '5120000000', matches: false, unit: 'UZS' }
  : { status: 'ok', table, count: 3, limit: 500, total: row === 0 ? '40250500.5' : '40250500', figure: row === 0 ? '40250500.5' : '77000000', matches: true, unit: 'UZS' };
}
