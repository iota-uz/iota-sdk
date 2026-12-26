import type { ConversationTurn, RenderTableData } from '@iota-uz/sdk/chat-ui';

const policies: RenderTableData = {
 id: 'tbl-policies', artifactId: 'a-policies', title: 'Крупнейшие договоры ОСАГО', query: 'select …',
 columns: ['policy_number', 'policy_id', 'insurant', 'person_id', 'premium'], columnTypes: ['string', 'string', 'string', 'string', 'number'],
 headers: ['Полис', 'policy_id', 'Страхователь', 'person_id', 'Премия, сум'],
 rows: [['EAI 0004512', 'p-1', 'ООО «Орион Логистика»', 'o-1', 18_400_000], ['EAI 0004498', 'p-2', 'Саидова Нигора', 'o-2', 12_150_000], ['EAI 0003977', 'p-3', 'ИП Рахимов', 'o-3', 9_700_500.5]],
 totalRows: 3, pageSize: 25, truncated: false,
 recordLinks: [{ column: 'policy_number', idColumn: 'policy_id' }, { column: 'insurant', idColumn: 'person_id' }],
 recordUrls: { policy_number: ['/portfolio/policies/p-1', '/portfolio/policies/p-2', null], insurant: ['/organizations/o-1', 'https://evil.example/', '//evil.example/'] },
};

export const recordTurns = (ago: (minutes: number) => string) => [
 { id: 't2', sessionId: 's1', createdAt: ago(5), userTurn: { id: 't2-u', content: 'Какие договоры самые крупные?', attachments: [], createdAt: ago(5) }, assistantTurn: { id: 't2-a', role: 'assistant', content: 'Три крупнейших договора за ноябрь.', citations: [], artifacts: [], codeOutputs: [], renderTables: [policies], lifecycle: 'complete', createdAt: ago(4) } },
] as unknown as ConversationTurn[];
