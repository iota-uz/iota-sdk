/**
 * What this browser remembers about answers: which chats still wait for one and which have one nobody opened.
 * Each chat has its own localStorage entry, so tabs changing different chats never overwrite each other.
 */
const DAY_MS = 24 * 60 * 60 * 1000;
const MAX_AGE_MS = { waiting: DAY_MS, unread: 14 * DAY_MS };
export type AnswerOutcome = 'ready' | 'interrupted';
export interface AnswerMark {
    state: 'waiting' | 'unread';
    runId: string;
    at: number;
    outcome?: AnswerOutcome;
    /** One tab has already told the reader about this answer. */
    told?: boolean;
}
export type AnswerMarks = Record<string, AnswerMark>;
export interface AnswerMarkStore {
    all: () => AnswerMarks;
    read: (sessionId: string) => AnswerMark | undefined;
    write: (sessionId: string, mark: AnswerMark | undefined) => void;
    /** Reports changes made by other tabs. */
    onOtherTab: (handler: (sessionId: string, mark: AnswerMark | undefined) => void) => () => void;
}
function parseMark(raw: string | null): AnswerMark | undefined {
    if (!raw)
        return undefined;
    try {
        const mark = JSON.parse(raw) as AnswerMark;
        const maxAge = MAX_AGE_MS[mark.state];
        return maxAge && typeof mark.runId === 'string' && Date.now() - mark.at < maxAge ? mark : undefined;
    }
    catch {
        return undefined;
    }
}
function openStorage(): Storage | undefined {
    try {
        const storage = window.localStorage;
        storage.getItem('');
        return storage;
    }
    catch {
        return undefined;
    }
}
export function createAnswerMarkStore(prefix: string): AnswerMarkStore {
    const storage = openStorage();
    // Without storage the marks live until the page is reloaded.
    const memory = new Map<string, AnswerMark>();
    const read = (sessionId: string) => storage ? parseMark(storage.getItem(prefix + sessionId)) : memory.get(sessionId);
    return {
        read,
        all: () => {
            const marks: AnswerMarks = {};
            if (!storage)
                return Object.fromEntries(memory);
            for (const key of Object.keys(storage)) {
                if (!key.startsWith(prefix))
                    continue;
                const mark = parseMark(storage.getItem(key));
                if (mark)
                    marks[key.slice(prefix.length)] = mark;
                else
                    storage.removeItem(key);
            }
            return marks;
        },
        write: (sessionId, mark) => {
            if (mark)
                memory.set(sessionId, mark);
            else
                memory.delete(sessionId);
            try {
                if (mark)
                    storage?.setItem(prefix + sessionId, JSON.stringify(mark));
                else
                    storage?.removeItem(prefix + sessionId);
            }
            catch { /* a full storage loses the mark, not the page */ }
        },
        onOtherTab: (handler) => {
            const listener = (event: StorageEvent) => {
                if (event.storageArea === storage && event.key?.startsWith(prefix))
                    handler(event.key.slice(prefix.length), parseMark(event.newValue));
            };
            window.addEventListener('storage', listener);
            return () => window.removeEventListener('storage', listener);
        },
    };
}
