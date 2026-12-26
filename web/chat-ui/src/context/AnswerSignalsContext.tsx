/**
 * Tells the reader that an answer arrived in a chat they are not looking at: a mark in the tab title and in the
 * chat list, and, when they asked for it, one browser notification.
 *
 * Only chats asked in from this browser are followed. The active-runs channel carries the runs of the whole
 * organization, and an answer asked for and read on another device must not stay marked here for ever.
 */
import { type JSX, createContext, createEffect, createMemo, createSignal, on, onCleanup, onMount, useContext } from 'solid-js';
import type { ChatDataSource } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { useIotaContext } from './IotaContext';
import { createAnswerMarkStore, storedOutcome, type AnswerMark, type AnswerOutcome } from '../utils/answerMarks';
import { isPermissionDeniedError } from '../utils/errorDisplay';
import { onRun } from '../utils/runEvents';
import { readStored, writeStored } from '../utils/localStorage';
/** blocked: the reader forbade notifications for this site in the browser, and only the browser can allow them again. */
export type AnswerNotificationState = 'unsupported' | 'blocked' | 'ask' | 'on' | 'declined';
export interface AnswerSignals {
    /** How the answer nobody opened yet ended, or undefined when there is none. */
    unread: (sessionId: string) => AnswerOutcome | undefined;
    /** The same for all chats together: ready when at least one answer is. */
    unreadAnywhere: () => AnswerOutcome | undefined;
    /** When the answer still on its way was asked for. */
    waitingSince: (sessionId: string) => number | undefined;
    /** The chat on the screen. Returns a function to call when it leaves the screen. */
    show: (sessionId: string) => () => void;
    /** Chats with an answer nobody opened yet. */
    unreadIds: () => string[];
    /** Drops the marks of chats that are gone. An incomplete list proves nothing, so the missing ones are looked up. */
    reconcile: (sessionIds: string[], complete: boolean) => void;
    notifications: {
        state: () => AnswerNotificationState;
        /** Asks the browser for permission, so call it only from a click. */
        enable: () => Promise<void>;
        /** Turns notifications off; the chat does not offer them again. */
        decline: () => void;
    };
}
export interface AnswerSignalsProviderProps {
    dataSource: ChatDataSource;
    /** Opens a chat after a click on its notification. */
    onOpenSession: (sessionId: string) => void;
    children: JSX.Element;
}
/** The no-break space tells this mark from a dot the host itself puts in front of its title. */
const TITLE_MARK = '●\u00A0';
const FIRST_CHECK_MS = 3_000;
const CHECK_INTERVAL_MS = 20_000;
/** A run is registered on the server a moment after it is accepted. */
const CHECK_MIN_AGE_MS = 2_000;
const LIST_LAG_MS = 5 * 60_000;
/** A tab the reader has on the screen gets to cancel the notification first. */
const NOTIFY_DELAY_MS = 500;
/** Another tab can see a localStorage write a little later than the lock is released. */
const CLAIM_SETTLE_MS = 300;
const REMEMBERED_RUNS = 100;
const OUTCOMES: Record<string, AnswerOutcome> = { completed: 'ready', cancelled: 'interrupted', failed: 'interrupted' };
const wait = (ms: number) => new Promise<void>((resolve) => { setTimeout(resolve, ms); });
/** Android browsers have the API but refuse the constructor. */
const notificationsSupported = () => 'Notification' in window && window.isSecureContext && 'locks' in navigator && !/Android/i.test(navigator.userAgent);

const AnswerSignalsContext = createContext<AnswerSignals>();
/** Undefined when the host does not mount AnswerSignalsProvider. */
export function useAnswerSignals(): AnswerSignals | undefined {
    return useContext(AnswerSignalsContext);
}

export function AnswerSignalsProvider(props: AnswerSignalsProviderProps) {
    const { t } = useTranslation();
    const { user, tenant } = useIotaContext();
    const scope = `${tenant?.id ?? ''}.${user?.id ?? ''}`;
    const store = createAnswerMarkStore(scope);
    let disposed = false;
    onCleanup(() => { disposed = true; });
    const [marks, setMarks] = createSignal(store.all());
    const [visible, setVisible] = createSignal(document.visibilityState === 'visible');
    const [shown, setShown] = createSignal<{ sessionId: string }>();
    const looksAt = (sessionId: string) => visible() && shown()?.sessionId === sessionId;

    const reflect = (sessionId: string, mark: AnswerMark | undefined) => setMarks((current) => {
        const { [sessionId]: _previous, ...rest } = current;
        return mark ? { ...rest, [sessionId]: mark } : rest;
    });
    const put = (sessionId: string, mark: AnswerMark | undefined) => {
        store.write(sessionId, mark);
        reflect(sessionId, mark);
    };

    // --- Following answers ---
    const finishedRuns = new Map<string, AnswerOutcome>();
    const finish = (sessionId: string, runId: string | undefined, outcome: AnswerOutcome) => {
        const mark = store.read(sessionId);
        if (mark?.state !== 'waiting' || (runId && mark.runId !== runId))
            return;
        if (looksAt(sessionId)) {
            put(sessionId, undefined);
            return;
        }
        put(sessionId, { state: 'unread', runId: mark.runId, at: Date.now(), outcome });
        void notify(sessionId, mark.runId);
    };
    onCleanup(onRun(({ phase, sessionId, runId }) => {
        if (phase === 'started' && runId) {
            if (store.read(sessionId)?.runId === runId)
                return;
            put(sessionId, { state: 'waiting', runId, at: Date.now() });
            const outcome = finishedRuns.get(runId);
            if (outcome)
                finish(sessionId, runId, outcome);
        }
        else if (phase === 'ended' || phase === 'failed')
            finish(sessionId, runId, phase === 'ended' ? 'ready' : 'interrupted');
        else if (phase === 'stopped' && store.read(sessionId)?.state === 'waiting')
            put(sessionId, undefined);
    }));
    onCleanup(store.onOtherTab((sessionId, mark) => {
        reflect(sessionId, mark);
        if (mark?.state === 'unread' && !mark.told)
            void notify(sessionId, mark.runId);
    }, () => setMarks({})));
    /** The chat as the server has it; null when it is deleted or closed to the reader, undefined when nobody can tell now. */
    const lookUp = (sessionId: string) => props.dataSource.fetchSession(sessionId).catch((reason) => isPermissionDeniedError(reason) ? null : undefined);
    /** Finds answers that ended while the page was closed or the channel was down. */
    const check = async () => {
        const waiting = Object.entries(marks()).filter(([, mark]) => mark.state === 'waiting' && Date.now() - mark.at > CHECK_MIN_AGE_MS);
        await Promise.all(waiting.map(async ([sessionId, mark]) => {
            if (!props.dataSource.getStreamStatus)
                return;
            // No status can mean a lost connection, but also a chat that is gone.
            const status = await props.dataSource.getStreamStatus(sessionId).catch(() => null);
            if (status?.active)
                return;
            // The status does not say how the run ended, the conversation does.
            const chat = await lookUp(sessionId);
            if (disposed)
                return;
            if (chat === null && store.read(sessionId)?.runId === mark.runId)
                put(sessionId, undefined);
            else if (chat && status)
                finish(sessionId, mark.runId, storedOutcome(chat.turns, chat.pendingQuestion));
        }));
    };
    const waiting = createMemo(() => Object.values(marks()).some((mark) => mark.state === 'waiting'));
    // The channel is open only while an answer is on its way: it holds a connection.
    createEffect(on([waiting, () => props.dataSource], ([active, source]) => {
        if (!active)
            return;
        const controller = new AbortController();
        source.subscribeActiveRuns?.({ signal: controller.signal, onEvent: (event) => {
            const outcome = OUTCOMES[event.status];
            if (!outcome)
                return;
            finishedRuns.set(event.runId, outcome);
            if (finishedRuns.size > REMEMBERED_RUNS)
                finishedRuns.delete(finishedRuns.keys().next().value!);
            finish(event.sessionId, event.runId, outcome);
        } }).catch(() => undefined);
        void check();
        const first = setTimeout(() => void check(), FIRST_CHECK_MS);
        const interval = setInterval(() => void check(), CHECK_INTERVAL_MS);
        onCleanup(() => {
            controller.abort();
            clearTimeout(first);
            clearInterval(interval);
        });
    }));

    // --- Seen and archived ---
    createEffect(() => {
        const id = shown()?.sessionId;
        if (id && visible() && marks()[id]?.state === 'unread')
            put(id, undefined);
    });
    onMount(() => {
        const onVisibility = () => {
            setVisible(document.visibilityState === 'visible');
            setPermission(currentPermission());
            if (visible())
                void check();
        };
        const onSessions = (event: Event) => {
            const detail = (event as CustomEvent<{ reason?: string; sessionId?: string } | null>).detail;
            if (detail?.sessionId && (detail.reason === 'archived' || detail.reason === 'deleted'))
                put(detail.sessionId, undefined);
        };
        document.addEventListener('visibilitychange', onVisibility);
        window.addEventListener('bichat:sessions-updated', onSessions);
        onCleanup(() => {
            document.removeEventListener('visibilitychange', onVisibility);
            window.removeEventListener('bichat:sessions-updated', onSessions);
        });
    });
    const unread = createMemo(() => Object.entries(marks()).filter(([, mark]) => mark.state === 'unread'));

    // --- Tab title. The host owns it: the mark follows every change and is taken off without a trace. ---
    onMount(() => {
        const apply = () => {
            const element = document.head.querySelector('title');
            if (!element)
                return;
            const current = element.textContent ?? '';
            const own = current.startsWith(TITLE_MARK) ? current.slice(TITLE_MARK.length) : current;
            const next = unread().length > 0 ? TITLE_MARK + own : own;
            if (next !== current)
                element.textContent = next;
        };
        const observer = new MutationObserver(apply);
        observer.observe(document.head, { childList: true, characterData: true, subtree: true });
        createEffect(apply);
        onCleanup(() => {
            observer.disconnect();
            const element = document.head.querySelector('title');
            if (element?.textContent?.startsWith(TITLE_MARK))
                element.textContent = element.textContent.slice(TITLE_MARK.length);
        });
    });

    // --- Browser notification ---
    const preferenceKey = `bichat.answer-notifications.${scope}`;
    const currentPermission = () => notificationsSupported() ? Notification.permission : 'denied';
    const [permission, setPermission] = createSignal(currentPermission());
    const [preference, setPreference] = createSignal(readStored(preferenceKey));
    const savePreference = (value: string) => {
        setPreference(value);
        writeStored(preferenceKey, value);
    };
    const onPreference = (event: StorageEvent) => {
        if (event.key === preferenceKey || event.key === null)
            setPreference(event.newValue);
    };
    window.addEventListener('storage', onPreference);
    onCleanup(() => window.removeEventListener('storage', onPreference));
    const notificationState = (): AnswerNotificationState => {
        if (!notificationsSupported())
            return 'unsupported';
        if (permission() === 'denied')
            return 'blocked';
        if (preference() === 'declined')
            return 'declined';
        return preference() === 'on' && permission() === 'granted' ? 'on' : 'ask';
    };
    const open = new Map<string, Notification>();
    /** True in exactly one tab for each answer. */
    const claim = async (sessionId: string, runId: string) => navigator.locks.request(`bichat.answer.${runId}`, async () => {
        const mark = store.read(sessionId);
        if (mark?.state !== 'unread' || mark.runId !== runId || mark.told)
            return false;
        put(sessionId, { ...mark, told: true });
        await wait(CLAIM_SETTLE_MS);
        return true;
    }).catch(() => false);
    const notify = async (sessionId: string, runId: string) => {
        if (notificationState() !== 'on')
            return;
        // A chat page on the screen already shows the mark, so it only stops the hidden tabs.
        const onScreen = visible();
        if (!onScreen)
            await wait(NOTIFY_DELAY_MS);
        if (!await claim(sessionId, runId) || disposed || onScreen || visible() || notificationState() !== 'on')
            return;
        const mark = store.read(sessionId);
        // Another tab may have opened the chat while this one waited for its turn.
        if (mark?.state !== 'unread' || mark.runId !== runId)
            return;
        // No chat title: it is made from the question and can name a customer.
        const kind = mark.outcome === 'interrupted' ? 'NotificationInterrupted' : 'Notification';
        let notification: Notification;
        try {
            notification = new Notification(t(`BiChat.Signals.${kind}Title`), { body: t(`BiChat.Signals.${kind}Body`), tag: runId });
        }
        catch {
            // Some embedded browsers have the constructor and refuse it. The marks still tell the reader.
            return;
        }
        notification.onclick = () => {
            window.focus();
            props.onOpenSession(sessionId);
            notification.close();
        };
        notification.onclose = () => {
            if (open.get(sessionId) === notification)
                open.delete(sessionId);
        };
        open.set(sessionId, notification);
    };
    // A click would lead to a chat page that is no longer there.
    onCleanup(() => open.forEach((notification) => notification.close()));
    createEffect(() => {
        const current = marks();
        for (const [sessionId, notification] of open) {
            if (current[sessionId]?.state === 'unread')
                continue;
            notification.close();
            open.delete(sessionId);
        }
    });

    /** The list is read every few seconds, a chat outside it once per page. */
    const lookedUp = new Set<string>();
    const signals: AnswerSignals = {
        unread: (sessionId) => {
            const mark = marks()[sessionId];
            return mark?.state === 'unread' ? mark.outcome ?? 'ready' : undefined;
        },
        unreadAnywhere: () => {
            const outcomes = unread().map(([, mark]) => mark.outcome);
            return outcomes.length === 0 ? undefined : outcomes.every((outcome) => outcome === 'interrupted') ? 'interrupted' : 'ready';
        },
        waitingSince: (sessionId) => {
            const mark = marks()[sessionId];
            return mark?.state === 'waiting' ? mark.at : undefined;
        },
        show: (sessionId) => {
            const current = { sessionId };
            setShown(current);
            return () => { setShown((value) => value === current ? undefined : value); };
        },
        unreadIds: () => unread().map(([sessionId]) => sessionId),
        reconcile: (sessionIds, complete) => {
            const known = new Set(sessionIds);
            for (const [sessionId, mark] of unread()) {
                if (known.has(sessionId) || Date.now() - mark.at < LIST_LAG_MS)
                    continue;
                if (complete)
                    put(sessionId, undefined);
                else if (!lookedUp.has(sessionId)) {
                    lookedUp.add(sessionId);
                    void lookUp(sessionId).then((chat) => {
                        // A newer run may have started while the chat was looked up.
                        if (!disposed && store.read(sessionId)?.runId === mark.runId && (chat === null || chat?.session.status === 'archived'))
                            put(sessionId, undefined);
                    });
                }
            }
        },
        notifications: {
            state: notificationState,
            enable: async () => {
                try {
                    await Notification.requestPermission();
                }
                catch { /* the permission below says what came of it */ }
                setPermission(currentPermission());
                savePreference(permission() === 'granted' ? 'on' : 'declined');
            },
            decline: () => savePreference('declined'),
        },
    };
    return (<AnswerSignalsContext.Provider value={signals}>
      {props.children}
      <span class="bichat-sr-only" role="status">{unread().length > 0 ? t('BiChat.Signals.UnreadElsewhere') : ''}</span>
    </AnswerSignalsContext.Provider>);
}
