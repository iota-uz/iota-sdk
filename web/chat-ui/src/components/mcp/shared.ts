/**
 * Shared pieces of the inline MCP cards: the words (English and Russian, overridable), link safety and
 * the calls to the MCP control-plane API (basePath, default /mcp-ui).
 */
export const MCP_DEFAULT_BASE_PATH = '/mcp-ui';

export interface MCPCardLink { label: string; href: string }

export const mcpCardMessages = {
  en: {
    approvalTitle: 'Approval needed',
    changes: '{n} changes',
    change: '{n} change',
    approve: 'Approve & apply',
    reject: 'Reject',
    sendReject: 'Send',
    cancel: 'Cancel',
    rememberDay: 'Remember for 24 h',
    noteLabel: 'Note for the agent (optional)',
    fullPlan: 'Review full plan',
    applying: 'Applying…',
    applied: '✦ Applied',
    rejected: 'Rejected',
    undo: 'Undo',
    undone: 'Undone',
    failed: 'That did not go through: {error}',
    stale: 'The plan changed. Open the full plan to review it again.',
    byAgent: 'by agent',
  },
  ru: {
    approvalTitle: 'Нужно подтверждение',
    changes: '{n} изм.',
    change: '{n} изм.',
    approve: 'Подтвердить и применить',
    reject: 'Отклонить',
    sendReject: 'Отправить',
    cancel: 'Отмена',
    rememberDay: 'Запомнить на 24 ч',
    noteLabel: 'Заметка для агента (необязательно)',
    fullPlan: 'Открыть весь план',
    applying: 'Применяем…',
    applied: '✦ Применено',
    rejected: 'Отклонено',
    undo: 'Отменить',
    undone: 'Отменено',
    failed: 'Не получилось: {error}',
    stale: 'План изменился. Откройте его целиком и проверьте ещё раз.',
    byAgent: 'агентом',
  },
} as const;

export type MCPCardMessageKey = keyof (typeof mcpCardMessages)['en'];
export type MCPCardLabels = Partial<Record<MCPCardMessageKey, string>>;

/** The card's words for lang, with the host's labels over them. */
export function mcpCardTranslator(lang?: string, labels?: MCPCardLabels) {
  const base = (lang ?? '').toLowerCase().startsWith('ru') ? mcpCardMessages.ru : mcpCardMessages.en;
  return (key: MCPCardMessageKey, vars?: Record<string, string | number>) => {
    const text: string = labels?.[key] ?? base[key];
    return vars ? text.replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k]) : m)) : text;
  };
}

/** Only same-origin paths and http(s) URLs become links; anything else (javascript:, data:) is dropped. */
export function mcpSafeHref(href?: string | null): string | undefined {
  const value = (href ?? '').trim();
  if (!value) return undefined;
  if (value.startsWith('/') && !value.startsWith('//') && !value.startsWith('/\\')) return value;
  try {
    const url = new URL(value);
    return url.protocol === 'https:' || url.protocol === 'http:' ? url.href : undefined;
  } catch {
    return undefined;
  }
}

export class MCPCardError extends Error {
  constructor(readonly status: number, message: string) {
    super(message);
    this.name = 'MCPCardError';
  }
}

export type MCPFetch = (input: string, init?: RequestInit) => Promise<Response>;

export async function mcpPost<T>(fetcher: MCPFetch | undefined, basePath: string | undefined, path: string, body?: unknown): Promise<T> {
  const base = (basePath ?? MCP_DEFAULT_BASE_PATH).replace(/\/+$/, '');
  const doFetch = fetcher ?? ((input: string, init?: RequestInit) => fetch(input, init));
  const res = await doFetch(`${base}/api${path}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  let json: Record<string, unknown> = {};
  try { json = text ? JSON.parse(text) : {}; } catch { json = {}; }
  if (!res.ok) throw new MCPCardError(res.status, typeof json.error === 'string' ? json.error : `HTTP ${res.status}`);
  return json as T;
}
