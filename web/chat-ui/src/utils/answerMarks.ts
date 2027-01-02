/**
 * What this browser remembers about answers: which chats still wait for one and which have one nobody opened.
 * Each chat has its own localStorage entry, so tabs changing different chats never overwrite each other.
 */
import { isOpenQuestionStatus } from '../machine/hitlLifecycle';
import type { ConversationTurn, PendingQuestion } from '../types';
const DAY_MS = 24 * 60 * 60 * 1000;
const MAX_AGE_MS = { waiting: DAY_MS, unread: 14 * DAY_MS };
const ROOT = 'bichat.answer.';
export type AnswerOutcome = 'ready' | 'interrupted';
/** How the last answer of a stored chat ended. An answer that broke off after some text looks finished: the server keeps no trace of the failure. */
export function storedOutcome(turns: ConversationTurn[], question: PendingQuestion | null | undefined): AnswerOutcome {
    if (question && isOpenQuestionStatus(question.status))
        return question.status === 'PENDING' ? 'ready' : 'interrupted';
    const answer = turns.at(-1)?.assistantTurn;
    return answer && (answer.content.trim() || answer.toolCalls?.length || answer.artifacts?.length) ? 'ready' : 'interrupted';
}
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
    /** Reports changes made by other tabs; onCleared when one of them emptied the storage. */
    onOtherTab: (handler: (sessionId: string, mark: AnswerMark | undefined) => void, onCleared: () => void) => () => void;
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
export function createAnswerMarkStore(scope: string): AnswerMarkStore {
    const prefix = `${ROOT}${scope}.`;
    const storage = openStorage();
    // Changes the storage refused (full, blocked, read-only). They win over what it still holds and last until a reload.
    const refused = new Map<string, AnswerMark | undefined>();
    const stored = (key: string) => {
        try {
            return parseMark(storage?.getItem(key) ?? null);
        }
        catch {
            return undefined;
        }
    };
    const remove = (key: string) => {
        try {
            storage?.removeItem(key);
        }
        catch { /* it expires */ }
    };
    const keys = () => {
        try {
            return storage ? Object.keys(storage).filter((key) => key.startsWith(ROOT)) : [];
        }
        catch {
            return [];
        }
    };
    return {
        read: (sessionId) => refused.has(sessionId) ? refused.get(sessionId) : stored(prefix + sessionId),
        all: () => {
            const marks: AnswerMarks = {};
            for (const key of keys()) {
                const mark = stored(key);
                // Expired marks go for every reader of a shared browser, not only for this one.
                if (!mark)
                    remove(key);
                else if (key.startsWith(prefix))
                    marks[key.slice(prefix.length)] = mark;
            }
            for (const [sessionId, mark] of refused) {
                if (mark)
                    marks[sessionId] = mark;
                else
                    delete marks[sessionId];
            }
            return marks;
        },
        write: (sessionId, mark) => {
            try {
                if (!storage)
                    throw new Error('no storage');
                if (mark)
                    storage.setItem(prefix + sessionId, JSON.stringify(mark));
                else
                    storage.removeItem(prefix + sessionId);
                refused.delete(sessionId);
            }
            catch {
                refused.set(sessionId, mark);
            }
        },
        onOtherTab: (handler, onCleared) => {
            const listener = (event: StorageEvent) => {
                if (event.storageArea !== storage)
                    return;
                if (event.key === null) {
                    refused.clear();
                    onCleared();
                }
                else if (event.key.startsWith(prefix)) {
                    const sessionId = event.key.slice(prefix.length);
                    refused.delete(sessionId);
                    handler(sessionId, parseMark(event.newValue));
                }
            };
            window.addEventListener('storage', listener);
            return () => window.removeEventListener('storage', listener);
        },
    };
}
