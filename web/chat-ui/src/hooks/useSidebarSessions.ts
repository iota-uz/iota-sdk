/** Chat list of the sidebar: loading, paging, refresh after changes and row actions. */
import { createEffect, createMemo, createSignal, on, onCleanup, onMount, untrack } from 'solid-js';
import { createStore, reconcile } from 'solid-js/store';
import type { ChatDataSource, Session } from '../types';
import { localizedErrorDisplay, type RPCErrorDisplay } from '../utils/errorDisplay';
import { useAnswerSignals } from '../context/AnswerSignalsContext';
import { useTranslation } from './useTranslation';
import type { UseToastReturn } from './useToast';
const PAGE_SIZE = 50;
const POLL_INTERVAL_MS = 2000;
const MAX_POLLS = 30;
const MISSING_ACTIVE_RETRIES = 8;
const MISSING_ACTIVE_DELAY_MS = 1000;
const UNDO_TOAST_MS = 8000;
const POLL_REASONS = new Set([undefined, 'session_created', 'message_sent', 'title_regenerate_requested']);
interface SidebarSessionsOptions {
    dataSource: () => ChatDataSource;
    activeSessionId: () => string | undefined;
    toast: UseToastReturn;
    onActiveArchived: () => void;
}
export function announceSessionsUpdated(reason: string, sessionId: string) {
    window.dispatchEvent(new CustomEvent('bichat:sessions-updated', { detail: { reason, sessionId } }));
}
export function useSidebarSessions(options: SidebarSessionsOptions) {
    const { t } = useTranslation();
    const signals = useAnswerSignals();
    // Rows are matched by id, so a refresh does not rebuild a row that has an open menu or rename field.
    const [state, setState] = createStore<{ sessions: Session[] }>({ sessions: [] });
    const [loading, setLoading] = createSignal(true);
    const [loadingMore, setLoadingMore] = createSignal(false);
    const [hasMore, setHasMore] = createSignal(false);
    const [error, setError] = createSignal<RPCErrorDisplay | null>(null);
    const [limit, setLimit] = createSignal(PAGE_SIZE);
    const [pollToken, setPollToken] = createSignal(0);
    let request = 0;
    const fetchPage = async () => {
        const current = ++request;
        try {
            const result = await options.dataSource().listSessions({ limit: limit() });
            if (current !== request)
                return;
            setState('sessions', reconcile(Array.isArray(result.sessions) ? result.sessions : [], { key: 'id' }));
            setHasMore(Boolean(result.hasMore));
            // A chat archived on another device would keep its mark with no row to open.
            signals?.reconcile(state.sessions.map((session) => session.id), !result.hasMore);
            setError(null);
        }
        catch (reason) {
            // Only the latest request decides what the list shows.
            if (current === request)
                throw reason;
        }
        finally {
            if (current === request)
                setLoading(false);
        }
    };
    const refresh = async () => {
        setLoading(true);
        try {
            await fetchPage();
        }
        catch (reason) {
            console.error('Failed to load sessions:', reason);
            setError(localizedErrorDisplay(reason, t, t('BiChat.Sidebar.FailedToLoadSessions')));
        }
    };
    const loadMore = async () => {
        if (loadingMore() || !hasMore())
            return;
        setLoadingMore(true);
        setLimit((value) => value + PAGE_SIZE);
        try {
            await fetchPage();
        }
        catch {
            setLimit((value) => value - PAGE_SIZE);
            options.toast.error(t('BiChat.Sidebar.FailedToLoadSessions'));
        }
        finally {
            setLoadingMore(false);
        }
    };
    createEffect(on(options.dataSource, () => { void refresh(); }));
    onMount(() => {
        const onUpdated = (event: Event) => {
            void refresh();
            if (POLL_REASONS.has((event as CustomEvent<{ reason?: string } | null>).detail?.reason))
                setPollToken((value) => value + 1);
        };
        window.addEventListener('bichat:sessions-updated', onUpdated);
        onCleanup(() => window.removeEventListener('bichat:sessions-updated', onUpdated));
    });
    // A new chat can be opened before the list knows about it.
    let missing = 0;
    createEffect(on(options.activeSessionId, () => { missing = 0; }));
    createEffect(() => {
        const active = options.activeSessionId();
        if (!active || loading() || missing >= MISSING_ACTIVE_RETRIES || state.sessions.some((session) => session.id === active))
            return;
        missing += 1;
        const timer = setTimeout(() => {
            void refresh();
            setPollToken((value) => value + 1);
        }, MISSING_ACTIVE_DELAY_MS);
        onCleanup(() => clearTimeout(timer));
    });
    // An answer can arrive in a chat the list has not heard of, for example one created in another tab. Asked once per chat.
    const requested = new Set<string>();
    createEffect(() => {
        const unknown = (signals?.unreadIds() ?? []).filter((id) => !requested.has(id) && !state.sessions.some((session) => session.id === id));
        if (loading() || unknown.length === 0)
            return;
        unknown.forEach((id) => requested.add(id));
        void untrack(refresh);
    });
    // The open chat shows the same title and pin state as its row.
    createEffect(() => {
        const session = state.sessions.find((item) => item.id === options.activeSessionId());
        if (session?.title)
            window.dispatchEvent(new CustomEvent('bichat:session-details', { detail: { sessionId: session.id, title: session.title, pinned: session.pinned } }));
    });
    // Titles are generated on the server after the first answer.
    const awaitingTitles = createMemo(() => state.sessions.some((session) => !session.title || session.title === t('BiChat.Chat.NewChat')));
    createEffect(on([awaitingTitles, pollToken], ([awaiting, token], previous) => {
        const titlesArrived = previous !== undefined && previous[0] && !awaiting && token === previous[1];
        if (titlesArrived || (!awaiting && token === 0))
            return;
        let polls = 0;
        const interval = setInterval(() => {
            polls += 1;
            if (polls >= MAX_POLLS)
                clearInterval(interval);
            fetchPage().catch(() => undefined);
        }, POLL_INTERVAL_MS);
        onCleanup(() => clearInterval(interval));
    }));
    const attempt = async (action: () => Promise<unknown>, failureKey: string): Promise<boolean> => {
        try {
            await action();
            return true;
        }
        catch (reason) {
            const display = localizedErrorDisplay(reason, t, t(failureKey));
            console.error(display.title, reason);
            options.toast.error(`${display.title}. ${display.description}`);
            return false;
        }
    };
    const restore = async (id: string) => {
        if (await attempt(() => options.dataSource().unarchiveSession(id), 'BiChat.Sidebar.FailedToRestoreChat'))
            announceSessionsUpdated('unarchived', id);
    };
    const archive = async (id: string) => {
        const wasActive = options.activeSessionId() === id;
        if (!await attempt(() => options.dataSource().archiveSession(id), 'BiChat.Sidebar.FailedToArchiveChat'))
            return;
        announceSessionsUpdated('archived', id);
        if (wasActive)
            options.onActiveArchived();
        options.toast.success(t('BiChat.Sidebar.ChatArchived'), UNDO_TOAST_MS, { label: t('BiChat.Common.Undo'), onClick: () => void restore(id) });
    };
    const togglePin = async (session: Session) => {
        if (await attempt(() => session.pinned ? options.dataSource().unpinSession(session.id) : options.dataSource().pinSession(session.id), 'BiChat.Sidebar.FailedToTogglePin'))
            void refresh();
    };
    const rename = async (id: string, title: string) => {
        if (await attempt(() => options.dataSource().renameSession(id, title), 'BiChat.Sidebar.FailedToRenameChat'))
            announceSessionsUpdated('renamed', id);
    };
    const regenerateTitle = async (id: string) => {
        if (!await attempt(() => options.dataSource().regenerateSessionTitle(id), 'BiChat.Sidebar.FailedToRegenerateTitle'))
            return;
        options.toast.success(t('BiChat.Sidebar.TitleRegenerated'));
        announceSessionsUpdated('title_regenerate_requested', id);
    };
    return { sessions: () => state.sessions, loading, loadingMore, hasMore, error, refresh, loadMore, archive, togglePin, rename, regenerateTitle };
}
