import type { ActivityStep, ChatDataSource, ChartData, ConversationTurn, DebugTrace, PendingQuestion, RenderTableData, Session, SessionArtifact, SessionUser, StreamChunk } from '@iota-uz/sdk/chat-ui';
import { fetchFigureRecords, recordTurns } from './records';
import ru from '../../../../modules/bichat/presentation/locales/ru.json';
import uz from '../../../../modules/bichat/presentation/locales/uz.json';

const flatten = (value: unknown, prefix: string, out: Record<string, string>): Record<string, string> => {
 if (typeof value === 'string') out[prefix] = value;
 else if (value && typeof value === 'object') for (const [key, child] of Object.entries(value)) flatten(child, prefix ? `${prefix}.${key}` : key, out);
 return out;
};
export const translations = flatten(ru, '', {});
export const uzbek = flatten(uz, '', {});

const minute = 60_000;
export const ago = (minutes: number) => new Date(Date.now() - minutes * minute).toISOString();
const day = 24 * 60;

export const me: SessionUser = { id: '1', firstName: 'Дилноза', lastName: 'Каримова', initials: 'ДК' };
export const colleague: SessionUser = { id: '2', firstName: 'Тимур', lastName: 'Садыков', initials: 'ТС' };
export const users: SessionUser[] = [me, colleague, { id: '3', firstName: 'Ольга', lastName: 'Ким', initials: 'ОК' }, { id: '4', firstName: 'Жасур', lastName: 'Абдуллаев', initials: 'ЖА' }];

const owned = { role: 'owner' as const, source: 'owner' as const, canRead: true, canWrite: true, canManageMembers: true };
const makeSession = (id: string, title: string, minutes: number, extra: Partial<Session> = {}): Session => ({ id, title, status: 'active', pinned: false, createdAt: ago(minutes), updatedAt: ago(minutes), owner: me, access: owned, ...extra });
export const sessions: Session[] = [
 makeSession('s1', 'Премии по филиалам за третий квартал', 6),
 makeSession('s2', 'Убыточность ОСАГО', 3 * day, { pinned: true }),
 makeSession('s3', 'Сверка выплат с бухгалтерией и список расхождений по договорам КАСКО', 140, { isGroup: true, memberCount: 3 }),
 makeSession('s4', '', 1),
 makeSession('s5', 'Топ-10 агентов', 30 * 60),
 makeSession('s6', 'Просроченные платежи', 4 * day, { owner: colleague, access: { role: 'viewer', source: 'member', canRead: true, canWrite: false, canManageMembers: false } }),
 makeSession('s7', 'Курс доллара на дату договора', 21 * day),
];
export const archived: Session[] = [
 makeSession('a1', 'Черновик отчёта для правления', 9 * day, { status: 'archived' }),
 makeSession('a2', 'Проверка тарифов 2025', 60 * day, { status: 'archived' }),
];

export const table: RenderTableData = {
 id: 'tbl-1', title: 'Премии по филиалам', query: 'select …',
 columns: ['branch', 'policies', 'premium', 'paid_at', 'active'], columnTypes: ['string', 'number', 'number', 'date', 'boolean'],
 headers: ['Филиал', 'Договоры', 'Премия, сум', 'Последний платёж', 'Активен'],
 rows: [
  ['Ташкент, центральный офис', 1842, 4218450300.5, '2026-09-28T09:12:00Z', true],
  ['Самарканд', 917, 1384220000, '2026-09-30T04:40:00Z', true],
  ['Фергана', 655, 842115900, '2026-09-27T11:05:00Z', true],
  ['Бухара', 431, 508400000, '2026-09-22', true],
  ['Нукус', 118, 96120400, null, false],
  ...Array.from({ length: 27 }, (_, i) => [`Отделение № ${i + 12}`, 20 + i * 3, 5_400_000 + i * 731_000, `2026-08-${String((i % 27) + 1).padStart(2, '0')}`, i % 4 !== 0] as unknown[]),
 ],
 totalRows: 32, pageSize: 10, truncated: false, export: { url: '/export.xlsx', filename: 'premii.xlsx' },
};
export const secondTable: RenderTableData = { ...table, id: 'tbl-2', title: 'Выплаты', rows: table.rows.slice(0, 4), totalRows: 120, truncated: true, export: undefined, exportPrompt: 'Выгрузи выплаты в Excel' };
/** Tables small enough to be drawn as charts: names with a total and part of the rows, and months. */
export const branchTable: RenderTableData = {
 id: 'tbl-branches', title: 'Премии и выплаты по филиалам', query: 'select …',
 columns: ['branch', 'branch_id', 'policies', 'premium', 'payouts', 'ratio'], headers: ['Филиал', 'ID филиала', 'Договоры', 'Премии, сум', 'Выплаты, сум', 'Убыточность, %'],
 rows: [
  ['Ташкент', 70001, 1842, 4218450300.5, 1602300000, 38], ['Самарканд', 70002, 917, 1384220000, 712000000, 51.4], ['Фергана', 70003, 655, 842115900, 298400000, 35.4],
  ['Бухара', 70004, 431, 508400000, 97300000, 19.1], ['Андижан', 70005, 402, 488150000, 301200000, 61.7], ['Нукус', 70006, 118, 96120400, null, null], ['Итого', null, 4365, 7537456600.5, 3011200000, 39.9],
 ],
 totalRows: 14, pageSize: 25, truncated: true,
};
export const monthTable: RenderTableData = {
 id: 'tbl-months', title: 'Продажи по месяцам', query: 'select …', columns: ['month', 'policies'], headers: ['Месяц', 'Договоры ОСАГО'],
 rows: [812, 934, 1020, 988, 1105, 1240, 1312, 1188, 1296, 1402, 1510, 1630].map((value, i) => [`2026-${String(12 - i).padStart(2, '0')}-01`, value]),
 totalRows: 12, pageSize: 25, truncated: false,
};
/** Values that are hard to draw: a fall, a bar of a few pixels, a long header, and two columns under one header. */
export const resultTable: RenderTableData = {
 id: 'tbl-results', title: 'Итоги филиалов', query: 'select …',
 columns: ['branch', 'growth', 'fact', 'plan', 'returned'], headers: ['Филиал', 'Прирост, сум', 'Премия, сум', 'Премия, сум', 'Премия за вычетом возвратов по расторгнутым договорам и перерасчётов прошлых лет, сум'],
 rows: [
  ['Ташкент', -412_000_000, 4_218_450_300, 4_000_000_000, 4_100_000_000], ['Самарканд', 215_300_000, 1_384_220_000, 1_500_000_000, 1_350_000_000],
  ['Фергана', -88_100_000, 842_115_900, 700_000_000, 801_000_000], ['Бухара', 47_900_000, 8_400_000, 9_000_000, 7_900_000],
 ],
 totalRows: 4, pageSize: 25, truncated: false,
};
/** Long names lie the bars down; the longest bar is a round number, so the axis could end right at it. */
export const productTable: RenderTableData = {
 id: 'tbl-products', title: 'Виды страхования', query: 'select …', columns: ['product', 'policies', 'growth'], headers: ['Вид страхования', 'Полисы', 'Прирост, сум'],
 rows: [['Страхование имущества юридических лиц', 8000, 450_000_000], ['КАСКО для корпоративных клиентов', 6400, -120_000_000], ['Ответственность перевозчика', 12, 2_100_000], ['Добровольное медицинское страхование', 950, -3_000_000]],
 totalRows: 4, pageSize: 25, truncated: false,
};
export const gapChart = { chartType: 'bar', title: 'Выплаты по месяцам', series: [{ name: 'Выплаты', data: [812, null, 0] }], labels: ['Июль', 'Август', 'Сентябрь'], height: 240 } as unknown as ChartData;
export const chart: ChartData = { chartType: 'bar', title: 'Премии по месяцам, млн сум', series: [{ name: '2025', data: [812, 934, 1020, 988, 1105, 1240] }, { name: '2026', data: [901, 1012, 1188, 1141, 1296, 1402] }], labels: ['Апр', 'Май', 'Июн', 'Июл', 'Авг', 'Сен'], height: 280 };
/** Names that are markup: a chart must write them as text. */
const markup = (name: string) => `${name}<img src=x onerror="window.injected=true">`;
export const markupChart = (chartType: ChartData['chartType']): ChartData => ({ chartType, title: 'Разметка в названиях', series: chartType === 'donut' ? [{ name: 'Премия', data: [5, 7] }] : [{ name: markup('A'), data: [5, 7] }, { name: markup('B'), data: [3, 4] }], labels: [markup('Июль'), markup('Август')] });
export const lineChart: ChartData = { chartType: 'line', title: 'Убыточность, %', series: [{ name: 'ОСАГО', data: [41, 44, 39, 47, 52, 49] }], labels: ['Апр', 'Май', 'Июн', 'Июл', 'Авг', 'Сен'], height: 280 };
export const donut: ChartData = { chartType: 'donut', title: 'Структура портфеля', series: [{ name: 'Премия', data: [52, 23, 14, 11] }], labels: ['ОСАГО', 'КАСКО', 'Имущество', 'Прочее'], height: 280 };

export const markdown = `Премии за третий квартал выросли на **12,4 %** и составили **7,05 млрд сум**.

### Что изменилось

- Ташкент дал 60 % прироста: +842 млн сум.
- В Нукусе продажи упали второй месяц подряд.
- Средняя премия по \`ОСАГО\` — 168 тыс. сум.

| Филиал | Премия, сум | Доля |
|---|---:|---:|
| Ташкент | 4 218 450 300,50 | 59,8 % |
| Самарканд | 1 384 220 000,00 | 19,6 % |

> Данные за сентябрь предварительные: два филиала ещё не закрыли период.

1. Проверьте план по Нукусу.
2. Сравните агентов с прошлым годом.

\`\`\`sql
select branch, sum(premium) as premium
from insurance.policies
where issued_at >= '2026-07-01' -- третий квартал
group by branch
order by premium desc;
\`\`\`

Подробнее — в [отчёте по филиалам](https://example.com/report).`;

export const trace: DebugTrace = {
 generationMs: 8420, traceId: 'trace-7f1c9b2e', traceUrl: 'https://example.com/trace/7f1c9b2e', sessionId: 's1', thinking: 'Нужно сравнить третий квартал с тем же периодом прошлого года.',
 usage: { promptTokens: 12840, completionTokens: 912, totalTokens: 13752, cachedTokens: 9000 },
 attempts: [{ model: 'gpt-5', provider: 'openai', finishReason: 'stop' }],
 tools: [
  { callId: 'c1', name: 'sql_execute', arguments: '{"sql":"select branch, sum(premium) from policies group by 1"}', result: '{"rows":32}', durationMs: 640 },
  { callId: 'c2', name: 'draw_chart', arguments: '{"type":"bar"}', error: 'unknown column "premum"', durationMs: 12 },
 ],
};
export const pixel = 'data:image/svg+xml;base64,' + btoa('<svg xmlns="http://www.w3.org/2000/svg" width="640" height="400"><rect width="640" height="400" fill="#e8ecf2"/><rect x="60" y="180" width="80" height="160" fill="#8aa1bf"/><rect x="180" y="120" width="80" height="220" fill="#6d88ab"/><rect x="300" y="80" width="80" height="260" fill="#506f97"/><rect x="420" y="140" width="80" height="200" fill="#6d88ab"/></svg>');
export const attachments = [
 { clientKey: 'f1', filename: 'акт-сверки-сентябрь.png', mimeType: 'image/png', sizeBytes: 248_000, preview: pixel, base64Data: pixel },
 { clientKey: 'f2', filename: 'Реестр договоров КАСКО за третий квартал 2026.xlsx', mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', sizeBytes: 1_840_000 },
 { clientKey: 'f3', filename: 'Условия.pdf', mimeType: 'application/pdf', sizeBytes: 420_000 },
];
export const citations = [
 { id: 'c1', type: 'url_citation', title: 'Обзор страхового рынка за девять месяцев', url: 'https://cbu.uz/review', startIndex: 0, endIndex: 0, excerpt: 'Совокупный объём страховых премий вырос на 18 % к прошлому году.' },
 { id: 'c2', type: 'url_citation', title: 'Тарифы ОСАГО', url: 'https://www.lex.uz/osago', startIndex: 0, endIndex: 0 },
 { id: 'c3', type: 'url_citation', title: '', url: '', startIndex: 0, endIndex: 0, excerpt: 'Внутренний регламент, раздел 4.' },
];
const makeTurn = (id: string, minutes: number, question: string, answer: Partial<NonNullable<ConversationTurn['assistantTurn']>> | null, user: Partial<ConversationTurn['userTurn']> = {}): ConversationTurn => ({
 id, sessionId: 's1', createdAt: ago(minutes),
 userTurn: { id: `${id}-u`, content: question, attachments: [], createdAt: ago(minutes), author: me, ...user },
 assistantTurn: answer ? ({ id: `${id}-a`, role: 'assistant', content: '', citations: [], artifacts: [], codeOutputs: [], lifecycle: 'complete', createdAt: ago(minutes - 1), ...answer } as NonNullable<ConversationTurn['assistantTurn']>) : undefined,
});
export const turns: ConversationTurn[] = [
 makeTurn('t0', 2 * day, 'Сколько договоров ОСАГО оформили в августе?', { content: 'В августе оформили **12 408** договоров ОСАГО — на 640 больше, чем в июле.' }),
 makeTurn('t1', 12, 'Сравни премии по филиалам за третий квартал с прошлым годом и покажи, кто просел', { content: markdown, citations, debug: trace, explanation: 'Взял договоры, оформленные с 1 июля по 30 сентября, и сложил начисленную премию по филиалу продажи.' }, { attachments: attachments.slice(0, 2) as never }),
 makeTurn('t2', 6, 'Дай таблицу и график', { content: 'Готово: таблица по всем филиалам и динамика по месяцам.', renderTables: [table], charts: [chart], artifacts: [{ type: 'excel', filename: 'premii-po-filialam.xlsx', url: '/x.xlsx', sizeReadable: '184 КБ', rowCount: 1240, description: 'Все филиалы, третий квартал' }] }, {}),
];
export const pendingQuestion = (status: PendingQuestion['status'] = 'PENDING'): PendingQuestion => ({
 id: 'q1', turnId: 't2', status, questions: [
  { id: 'period', text: 'За какой период посчитать продажи?', type: 'SINGLE_CHOICE', required: true, options: [{ id: 'm', label: 'Этот месяц', value: 'm' }, { id: 'q', label: 'Третий квартал', value: 'q' }, { id: 'y', label: 'С начала года', value: 'y' }] },
  { id: 'lines', text: 'Какие виды страхования учитывать?', type: 'MULTIPLE_CHOICE', required: true, options: [{ id: 'o', label: 'ОСАГО', value: 'o' }, { id: 'k', label: 'КАСКО', value: 'k' }, { id: 'p', label: 'Имущество', value: 'p' }] },
 ],
});
export const steps: ActivityStep[] = [
 { id: '1', type: 'tool', toolName: 'schema_list', status: 'completed', startedAt: 0, durationMs: 320 },
 { id: '2', type: 'tool', toolName: 'sql_execute', status: 'failed', startedAt: 0, durationMs: 1400, error: 'column "premum" does not exist' },
 { id: '3', type: 'agent_delegation', toolName: 'task', arguments: '{"description":"аналитику"}', agentName: 'sql-analyst', status: 'active', startedAt: 0 },
 { id: '4', type: 'tool', toolName: 'sql_execute', agentName: 'sql-analyst', status: 'completed', startedAt: 0, durationMs: 2100 },
 { id: '5', type: 'tool', toolName: 'draw_chart', agentName: 'sql-analyst', status: 'active', startedAt: 0 },
];
export const artifacts: SessionArtifact[] = [
 { id: 'x1', sessionId: 's1', type: 'table', name: 'Премии по филиалам', sizeBytes: 0, createdAt: ago(8), metadata: { ...table } as never },
 { id: 'x2', sessionId: 's1', type: 'chart', name: 'Премии по месяцам', sizeBytes: 0, createdAt: ago(7), metadata: { spec: { ...chart } } as never },
 { id: 'x3', sessionId: 's1', type: 'attachment', name: 'акт-сверки-сентябрь.png', mimeType: 'image/png', url: pixel, sizeBytes: 248_000, createdAt: ago(12) },
 { id: 'x4', sessionId: 's1', type: 'export', name: 'premii-po-filialam-za-tretiy-kvartal.xlsx', mimeType: attachments[1].mimeType, url: '/x.xlsx', sizeBytes: 184_000, createdAt: ago(5), description: 'Все филиалы' },
];

export type Scenario = 'ok' | 'stream' | 'error' | 'hitl' | 'loading' | 'empty' | 'fail' | 'archived' | 'viewer' | 'records' | 'tables' | 'working' | 'question';
/** Commands that reached the server, for the tests to read. */
export const commands: string[] = [];
export function makeSource(mode: Scenario): ChatDataSource {
 const never = () => new Promise<never>(() => {});
 let list = mode === 'empty' ? [] : sessions.map(item => ({ ...item }));
 const patch = (id: string, value: Partial<Session>) => { list = list.map(item => item.id === id ? { ...item, ...value } : item); return list.find(item => item.id === id)!; };
 return {
  listSessions: async (options?: { includeArchived?: boolean }) => {
   if (mode === 'loading') return never();
   if (mode === 'fail') throw new Error('failed to fetch');
   return { sessions: options?.includeArchived ? [...list, ...(mode === 'empty' ? [] : archived)] : list, total: list.length, hasMore: false };
  },
  fetchSession: async (id: string) => {
   if (mode === 'loading') return never();
   if (mode === 'fail') throw new Error('failed to fetch');
   const base = [...list, ...archived].find(item => item.id === id) ?? sessions[0];
   const session = mode === 'archived' ? { ...base, status: 'archived' } : mode === 'viewer' ? { ...base, access: sessions[5].access } : base;
   if (mode === 'tables') return { session, turns: [{ ...turns[2], assistantTurn: { ...turns[2].assistantTurn!, renderTables: [branchTable, monthTable] } }], pendingQuestion: null };
   if (mode === 'question') return { session, turns, pendingQuestion: pendingQuestion() };
   if (mode === 'records') return { session, turns: recordTurns(ago), pendingQuestion: null };
   return { session, turns: mode === 'hitl' ? [...turns.slice(0, 1), { ...turns[2], assistantTurn: { ...turns[2].assistantTurn!, content: 'Уточните параметры, чтобы я посчитал продажи.', renderTables: [], charts: [], artifacts: [], lifecycle: 'waiting_for_human_input' } }] : turns, pendingQuestion: mode === 'hitl' ? pendingQuestion() : null };
  },
  createSession: async () => ({ ...sessions[0], id: 'new-1', title: '' }),
  async *sendMessage(_id: string, _content: string, _files: unknown, signal?: AbortSignal): AsyncGenerator<StreamChunk> {
   if (mode === 'error') { yield { type: 'error', error: 'provider_timeout' }; return; }
   yield { type: 'thinking', content: 'Проверяю, какие филиалы закрыли период.' };
   yield { type: 'tool_start', tool: { callId: 'a', name: 'schema_list' } };
   yield { type: 'tool_end', tool: { callId: 'a', name: 'schema_list', durationMs: 320 } };
   yield { type: 'tool_start', tool: { callId: 'b', name: 'sql_execute' } };
   if (mode === 'stream') { await new Promise<void>(resolve => signal?.addEventListener('abort', () => resolve(), { once: true })); return; }
   yield { type: 'tool_end', tool: { callId: 'b', name: 'sql_execute', durationMs: 900 } };
   yield { type: 'chunk', content: 'Готово.' };
   yield { type: 'done' };
  },
  resumeStream: never,
  stopGeneration: async () => {}, getStreamStatus: async () => mode === 'working' ? { active: true, runId: 'another-tab' } : { active: false },
  fetchSessionArtifacts: async () => ({ artifacts: mode === 'empty' ? [] : artifacts, hasMore: false }),
  uploadSessionArtifacts: async () => ({ artifacts: [] }),
  renameSessionArtifact: async (id: string, name: string) => ({ ...artifacts.find(item => item.id === id)!, name }), deleteSessionArtifact: async () => {}, fetchFigureRecords,
  pinSession: async (id: string) => patch(id, { pinned: true }), unpinSession: async (id: string) => patch(id, { pinned: false }),
  archiveSession: async (id: string) => { const found = list.find(item => item.id === id)!; list = list.filter(item => item.id !== id); return { ...found, status: 'archived' }; },
  unarchiveSession: async (id: string) => patch(id, { status: 'active' }), deleteSession: async () => {},
  renameSession: async (id: string, title: string) => patch(id, { title }), regenerateSessionTitle: async (id: string) => patch(id, { title: 'Новый заголовок' }),
  submitQuestionAnswers: async () => never(), rejectPendingQuestion: async () => never(),
  clearSessionHistory: async () => { commands.push('clear'); return { success: true, deletedMessages: 0, deletedArtifacts: 0 }; }, compactSessionHistory: () => { commands.push('compact'); return never(); },
  listUsers: async () => users,
  listAllSessions: async (options?: { includeArchived?: boolean; userId?: string | null }) => {
   const all = [...list, { ...sessions[4], id: 'o1', title: 'План продаж на ноябрь', owner: users[2] }, { ...sessions[4], id: 'o2', title: 'Комиссия агентов', owner: users[3] }, ...(options?.includeArchived ? archived : [])].filter(item => !options?.userId || item.owner?.id === options.userId);
   return { sessions: mode === 'empty' ? [] : all, total: mode === 'empty' ? 0 : all.length, hasMore: false };
  },
  listSessionMembers: async () => [{ user: me, role: 'owner', createdAt: ago(9), updatedAt: ago(9) }, { user: colleague, role: 'editor', createdAt: ago(9), updatedAt: ago(9) }],
  addSessionMember: async () => {}, updateSessionMemberRole: async () => {}, removeSessionMember: async () => {},
 } as unknown as ChatDataSource;
}
