/** Page with archived chats: search, open, rename, restore. */
import { For, Index, Show, createEffect, createMemo, createSignal, mergeProps, on } from 'solid-js';
import { ArrowLeft } from '../icons';
import SessionItem from './SessionItem';
import SessionSkeleton from './SessionSkeleton';
import SearchInput from './SearchInput';
import DateGroupHeader from './DateGroupHeader';
import { EmptyState } from './EmptyState';
import { ToastContainer } from './ToastContainer';
import { sessionTitle } from '../utils/sessionTitle';
import { useTranslation } from '../hooks/useTranslation';
import { announceSessionsUpdated } from '../hooks/useSidebarSessions';
import { useToast, type UseToastReturn } from '../hooks/useToast';
import { groupSessionsByDate } from '../utils/sessionGrouping';
import { localizedErrorDisplay } from '../utils/errorDisplay';
import type { ChatDataSource, Session } from '../types';
export interface ArchivedChatListProps {
    dataSource: ChatDataSource;
    onBack: () => void;
    onSessionSelect: (sessionId: string) => void;
    activeSessionId?: string;
    className?: string;
    toast?: UseToastReturn;
}
const PAGE_SIZE = 100;
const MAX_PAGES = 20;
export default function ArchivedChatList(input: ArchivedChatListProps) {
    const props = mergeProps({ className: '' }, input);
    const { t } = useTranslation();
    const ownToast = useToast();
    const toast = () => props.toast ?? ownToast;
    const [query, setQuery] = createSignal('');
    const [sessions, setSessions] = createSignal<Session[]>([]);
    const [loading, setLoading] = createSignal(true);
    const [error, setError] = createSignal('');
    let request = 0;
    const load = async () => {
        const current = ++request;
        setLoading(true);
        setError('');
        try {
            // The API returns archived chats mixed with active ones, so every page is read.
            const archived: Session[] = [];
            for (let page = 0; page < MAX_PAGES; page += 1) {
                const result = await props.dataSource.listSessions({ limit: PAGE_SIZE, offset: page * PAGE_SIZE, includeArchived: true });
                if (current !== request)
                    return;
                archived.push(...result.sessions.filter((session) => session.status === 'archived'));
                setSessions([...archived]);
                if (!result.hasMore || result.sessions.length === 0)
                    break;
            }
        }
        catch (reason) {
            console.error('Failed to load archived sessions:', reason);
            if (current === request)
                setError(localizedErrorDisplay(reason, t, '').description);
        }
        finally {
            if (current === request)
                setLoading(false);
        }
    };
    createEffect(on(() => props.dataSource, () => { void load(); }));
    const restore = async (id: string) => {
        try {
            await props.dataSource.unarchiveSession(id);
            setSessions((list) => list.filter((session) => session.id !== id));
            announceSessionsUpdated('restored', id);
            toast().success(t('BiChat.Archived.ChatRestoredSuccessfully'));
        }
        catch (reason) {
            console.error('Failed to restore session:', reason);
            toast().error(t('BiChat.Archived.FailedToRestoreChat'));
        }
    };
    const rename = async (id: string, title: string) => {
        try {
            await props.dataSource.renameSession(id, title);
            setSessions((list) => list.map((session) => session.id === id ? { ...session, title } : session));
        }
        catch (reason) {
            console.error('Failed to rename session:', reason);
            toast().error(t('BiChat.Sidebar.FailedToRenameChat'));
        }
    };
    const matching = createMemo(() => {
        const text = query().trim().toLowerCase();
        return text ? sessions().filter((session) => sessionTitle(session.title, t).toLowerCase().includes(text)) : sessions();
    });
    const groups = createMemo(() => groupSessionsByDate(matching(), t));
    return (<div class={`bichat-page flex min-h-0 min-w-0 flex-1 flex-col ${props.className}`}>
      <header class="bichat-header">
        <button type="button" onClick={() => props.onBack()} class="bichat-icon-btn bichat-header-back" aria-label={t('BiChat.Archived.BackToChats')} title={t('BiChat.Archived.BackToChats')}><ArrowLeft size={18}/></button>
        <h1 class="bichat-header-title">{t('BiChat.Archived.Title')}</h1>
      </header>
      <div class="min-h-0 flex-1 overflow-y-auto px-4 py-4 sm:px-6">
        <div class="bichat-column">
          <Show when={sessions().length > 0}><SearchInput value={query()} onChange={setQuery} placeholder={t('BiChat.Archived.SearchArchivedChats')}/></Show>
          <Show when={error()}>
            <div class="bichat-note py-4" role="alert"><span class="bichat-dot bichat-dot--error"/><div><p class="bichat-text m-0">{t('BiChat.Archived.FailedToLoadChats')}</p><p class="m-0">{error()}</p><button type="button" class="bichat-link mt-1" onClick={() => void load()}>{t('BiChat.Retry.Label')}</button></div></div>
          </Show>
          <Show when={!loading() || sessions().length > 0} fallback={<SessionSkeleton/>}>
            <Index each={groups()}>{(group) => (<section>
                <DateGroupHeader groupName={group().name}/>
                <ul class="m-0 list-none p-0"><For each={group().sessions}>{(session) => <li><SessionItem session={session} isActive={session.id === props.activeSessionId} mode="archived" testIdPrefix="archived" onSelect={(id) => props.onSessionSelect(id)} onRestore={() => void restore(session.id)} onRename={(title) => void rename(session.id, title)}/></li>}</For></ul>
              </section>)}</Index>
            <Show when={matching().length === 0 && !error()}>
              <Show when={query().trim()} fallback={<EmptyState size="lg" title={t('BiChat.Archived.NoArchivedChats')} description={t('BiChat.Archived.NoArchivedChatsDescription')}/>}>
                <EmptyState size="lg" title={t('BiChat.Archived.NoResults')} action={<button type="button" class="bichat-link" onClick={() => setQuery('')}>{t('BiChat.Search.Clear')}</button>}/>
              </Show>
            </Show>
          </Show>
        </div>
      </div>
      <Show when={!props.toast}><ToastContainer toasts={ownToast.toasts} onDismiss={ownToast.dismiss}/></Show>
    </div>);
}
