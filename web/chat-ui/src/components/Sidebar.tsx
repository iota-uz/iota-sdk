/** Chat list with search, or a narrow rail when collapsed on desktop. */
import { type JSX, For, Index, Show, createEffect, createMemo, createSignal, mergeProps, onCleanup } from 'solid-js';
import { Archive, CaretLineLeft, CaretLineRight, ChatCircle, MagnifyingGlass, Plus, Users, X } from '../icons';
import SessionSkeleton from './SessionSkeleton';
import SessionItem from './SessionItem';
import SearchInput from './SearchInput';
import DateGroupHeader from './DateGroupHeader';
import { EmptyState } from './EmptyState';
import AllChatsList from './AllChatsList';
import { UnreadMark, unreadLabelKey } from './UnreadMark';
import { AnswerNotificationSwitch } from './AnswerNotificationOffer';
import { useAnswerSignals } from '../context/AnswerSignalsContext';
import { ToastContainer } from './ToastContainer';
import { sessionTitle } from '../utils/sessionTitle';
import { groupSessionsByDate } from '../utils/sessionGrouping';
import { useTranslation } from '../hooks/useTranslation';
import { useSidebarSessions } from '../hooks/useSidebarSessions';
import { useToast } from '../hooks/useToast';
import type { ChatDataSource, Session } from '../types';
const COLLAPSE_STORAGE_KEY = 'bichat-sidebar-collapsed';
function createCollapse() {
    const read = () => {
        try {
            return localStorage.getItem(COLLAPSE_STORAGE_KEY) === 'true';
        }
        catch {
            return false;
        }
    };
    const [collapsed, setCollapsed] = createSignal(read());
    const set = (value: boolean) => {
        setCollapsed(value);
        try {
            localStorage.setItem(COLLAPSE_STORAGE_KEY, String(value));
        }
        catch { /* the choice lasts until reload */ }
    };
    return [collapsed, set] as const;
}
export type ActiveTab = 'my-chats' | 'all-chats';
export interface SidebarProps {
    dataSource: ChatDataSource;
    onSessionSelect: (sessionId: string) => void;
    onNewChat: () => void;
    onArchivedView?: () => void;
    /** The archive is the page open now. */
    archivedActive?: boolean;
    activeSessionId?: string;
    creating?: boolean;
    showAllChatsTab?: boolean;
    isOpen?: boolean;
    onClose?: () => void;
    headerSlot?: JSX.Element;
    footerSlot?: JSX.Element;
    className?: string;
    /** Controlled active tab. When provided, overrides internal state. */
    activeTab?: ActiveTab;
    /** Called when tab changes. Use with activeTab for controlled mode. */
    onTabChange?: (tab: ActiveTab) => void;
}
export default function Sidebar(input: SidebarProps) {
    const props = mergeProps({ className: '' }, input);
    const { t } = useTranslation();
    const toast = useToast();
    const signals = useAnswerSignals();
    // A drawer (it has onClose) is always expanded.
    const collapsible = () => !props.onClose;
    const [collapsedPreference, setCollapsed] = createCollapse();
    const collapsed = () => collapsible() && collapsedPreference();
    const [ownTab, setOwnTab] = createSignal<ActiveTab>('my-chats');
    const allChats = () => Boolean(props.showAllChatsTab) && (props.activeTab ?? ownTab()) === 'all-chats';
    const [query, setQuery] = createSignal('');
    let searchBox: HTMLDivElement | undefined;
    let list: HTMLElement | undefined;
    const chats = useSidebarSessions({ dataSource: () => props.dataSource, activeSessionId: () => props.activeSessionId, toast, onActiveArchived: () => props.onSessionSelect('') });
    const accessDenied = () => chats.error()?.isPermissionDenied === true;

    createEffect(() => {
        if (!collapsible())
            return;
        const onKeyDown = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && !event.shiftKey && !event.altKey && event.code === 'KeyB') {
                event.preventDefault();
                setCollapsed(!collapsedPreference());
            }
        };
        // The artifacts panel needs the width.
        const onArtifacts = (event: Event) => {
            if ((event as CustomEvent<{ expanded: boolean } | null>).detail?.expanded)
                setCollapsed(true);
        };
        document.addEventListener('keydown', onKeyDown);
        window.addEventListener('bichat:artifacts-panel-expanded', onArtifacts);
        onCleanup(() => {
            document.removeEventListener('keydown', onKeyDown);
            window.removeEventListener('bichat:artifacts-panel-expanded', onArtifacts);
        });
    });
    const setTab = (tab: ActiveTab) => {
        if (props.activeTab === undefined)
            setOwnTab(tab);
        props.onTabChange?.(tab);
    };
    const openSearch = () => {
        setCollapsed(false);
        requestAnimationFrame(() => searchBox?.querySelector('input')?.focus());
    };
    const matching = createMemo(() => {
        const text = query().trim().toLowerCase();
        return text ? chats.sessions().filter((session) => sessionTitle(session.title, t).toLowerCase().includes(text)) : chats.sessions();
    });
    const pinned = createMemo(() => matching().filter((session) => session.pinned));
    const groups = createMemo(() => groupSessionsByDate(matching().filter((session) => !session.pinned), t));
    const onListKeyDown = (event: KeyboardEvent) => {
        const rows = Array.from(list?.querySelectorAll<HTMLElement>('[data-session-item]') ?? []);
        const index = rows.indexOf(document.activeElement as HTMLElement);
        const next = ({ ArrowDown: index + 1, ArrowUp: index - 1, Home: 0, End: rows.length - 1 } as Record<string, number>)[event.key];
        if (index < 0 || next === undefined)
            return;
        event.preventDefault();
        rows[Math.max(0, Math.min(rows.length - 1, next))].focus();
    };
    const row = (session: Session) => {
        const canWrite = () => session.access?.canWrite ?? true;
        return (<li><SessionItem session={session} isActive={session.id === props.activeSessionId} onSelect={(id) => props.onSessionSelect(id)} onArchive={canWrite() ? () => void chats.archive(session.id) : undefined} onPin={canWrite() ? () => void chats.togglePin(session) : undefined} onRename={canWrite() ? (title) => void chats.rename(session.id, title) : undefined} onRegenerateTitle={canWrite() ? () => void chats.regenerateTitle(session.id) : undefined}/></li>);
    };
    const newChatLabel = () => accessDenied() ? t('BiChat.Sidebar.MissingPermission') : t('BiChat.Sidebar.CreateNewChat');
    const expandLabel = () => {
        const unread = signals?.unreadAnywhere();
        return unread ? `${t('BiChat.Sidebar.ExpandSidebar')}. ${t(unreadLabelKey(unread))}` : t('BiChat.Sidebar.ExpandSidebar');
    };
    const rail = () => (<div class="flex h-full flex-col items-center gap-1 py-2.5">
      <button type="button" class="bichat-icon-btn" onClick={() => setCollapsed(false)} aria-label={expandLabel()} title={`${t('BiChat.Sidebar.ExpandSidebar')} (Ctrl+B)`} aria-expanded="false"><CaretLineRight size={18}/><UnreadMark outcome={signals?.unreadAnywhere()} testId="sidebar-rail-unread" corner/></button>
      <button type="button" class="bichat-icon-btn" onClick={() => props.onNewChat()} disabled={props.creating || accessDenied()} aria-label={newChatLabel()} title={newChatLabel()}><Plus size={18}/></button>
      <button type="button" class="bichat-icon-btn" onClick={openSearch} aria-label={t('BiChat.Sidebar.SearchChats')} title={t('BiChat.Sidebar.SearchChats')}><MagnifyingGlass size={18}/></button>
      <div class="mt-auto flex flex-col gap-1">
        <Show when={props.showAllChatsTab}><button type="button" class="bichat-icon-btn" onClick={() => { setTab(allChats() ? 'my-chats' : 'all-chats'); setCollapsed(false); }} aria-label={t(allChats() ? 'BiChat.Sidebar.MyChats' : 'BiChat.Sidebar.AllChats')} title={t(allChats() ? 'BiChat.Sidebar.MyChats' : 'BiChat.Sidebar.AllChats')}><Show when={allChats()} fallback={<Users size={18}/>}><ChatCircle size={18}/></Show></button></Show>
        <Show when={props.onArchivedView}><button type="button" class="bichat-icon-btn" aria-current={props.archivedActive ? 'page' : undefined} onClick={() => props.onArchivedView?.()} aria-label={t('BiChat.Sidebar.ArchivedChats')} title={t('BiChat.Sidebar.ArchivedChats')}><Archive size={18}/></button></Show>
      </div>
    </div>);
    const myChats = () => (<>
      <div ref={searchBox} class="px-3 pb-1"><SearchInput value={query()} onChange={setQuery} placeholder={t('BiChat.Sidebar.SearchChats')}/></div>
      <nav ref={list} class="min-h-0 flex-1 overflow-y-auto px-2 pb-3" aria-label={t('BiChat.Sidebar.ChatHistory')} onKeyDown={onListKeyDown}>
        <Show when={chats.error()}>
          {(error) => (<div class="bichat-note px-2 py-3" role="alert">
              <span class={`bichat-dot ${error().isPermissionDenied ? '' : 'bichat-dot--error'}`}/>
              <div class="min-w-0">
                <p class="bichat-text m-0">{error().title}</p>
                <p class="m-0">{error().description}</p>
                <Show when={!error().isPermissionDenied}><button type="button" class="bichat-link mt-1" onClick={() => void chats.refresh()}>{t('BiChat.Retry.Label')}</button></Show>
              </div>
            </div>)}
        </Show>
        <Show when={!chats.loading() || chats.sessions().length > 0} fallback={<SessionSkeleton/>}>
          <Show when={pinned().length > 0}>
            <DateGroupHeader groupName={t('BiChat.Common.Pinned')}/>
            <ul class="m-0 list-none p-0" aria-label={t('BiChat.Sidebar.PinnedChats')}><For each={pinned()}>{row}</For></ul>
          </Show>
          <Index each={groups()}>{(group) => (<>
              <DateGroupHeader groupName={group().name}/>
              <ul class="m-0 list-none p-0" aria-label={group().name}><For each={group().sessions}>{row}</For></ul>
            </>)}</Index>
          <Show when={matching().length === 0 && !chats.error()}>
            <Show when={query().trim()} fallback={<EmptyState title={t('BiChat.Sidebar.NoChatsYet')} description={t('BiChat.Sidebar.CreateOneToGetStarted')}/>}>
              <EmptyState title={t('BiChat.Sidebar.NoChatsFound', { query: query().trim() })} action={<button type="button" class="bichat-link" onClick={() => setQuery('')}>{t('BiChat.Search.Clear')}</button>}/>
            </Show>
          </Show>
          <Show when={chats.hasMore()}>
            <button type="button" class="bichat-btn bichat-btn--quiet mt-2 w-full" onClick={() => void chats.loadMore()} disabled={chats.loadingMore()}>
              <Show when={chats.loadingMore()}><span class="bichat-spinner"/></Show>{t(query().trim() ? 'BiChat.Sidebar.SearchOlder' : 'BiChat.Sidebar.ShowOlder')}
            </button>
          </Show>
        </Show>
      </nav>
    </>);
    return (<>
      <aside class={`bichat-sidebar ${props.className}`} classList={{ 'bichat-sidebar--drawer': !collapsible() }} data-collapsed={collapsed() ? 'true' : undefined} aria-label={t('BiChat.Sidebar.ChatSessions')}>
        <Show when={!collapsed()} fallback={rail()}>
          <div class="flex h-full min-h-0 flex-col">
            <Show when={props.headerSlot}>{(slot) => <div class="px-3 pt-3">{slot()}</div>}</Show>
            <div class="flex items-center gap-2 px-3 py-2.5">
              <button type="button" class="bichat-btn bichat-btn--tint flex-1" onClick={() => props.onNewChat()} disabled={props.creating || accessDenied()} title={accessDenied() ? newChatLabel() : undefined} aria-label={newChatLabel()}>
                <Show when={props.creating} fallback={<Plus size={16}/>}><span class="bichat-spinner"/></Show>
                {t(props.creating ? 'BiChat.Common.Creating' : 'BiChat.Chat.NewChat')}
              </button>
              <Show when={collapsible()} fallback={<button type="button" class="bichat-icon-btn" onClick={() => props.onClose?.()} aria-label={t('BiChat.Sidebar.CloseSidebar')} title={t('BiChat.Sidebar.CloseSidebar')}><X size={18}/></button>}>
                <button type="button" class="bichat-icon-btn" onClick={() => setCollapsed(true)} aria-label={t('BiChat.Sidebar.CollapseSidebar')} title={`${t('BiChat.Sidebar.CollapseSidebar')} (Ctrl+B)`} aria-expanded="true"><CaretLineLeft size={18}/></button>
              </Show>
            </div>
            <Show when={allChats()} fallback={myChats()}>
              <AllChatsList dataSource={props.dataSource} onSessionSelect={props.onSessionSelect} activeSessionId={props.activeSessionId}/>
            </Show>
            {props.footerSlot}
            <Show when={props.showAllChatsTab || props.onArchivedView || (signals && signals.notifications.state() !== 'unsupported')}>
              <div class="bichat-line-subtle space-y-0.5 border-t p-2">
                <Show when={props.showAllChatsTab}>
                  <button type="button" class="bichat-menu-item" onClick={() => setTab(allChats() ? 'my-chats' : 'all-chats')}><Show when={allChats()} fallback={<Users size={16}/>}><ChatCircle size={16}/></Show>{t(allChats() ? 'BiChat.Sidebar.MyChats' : 'BiChat.Sidebar.AllChats')}</button>
                </Show>
                <Show when={props.onArchivedView}><button type="button" class="bichat-menu-item" aria-current={props.archivedActive ? 'page' : undefined} onClick={() => props.onArchivedView?.()}><Archive size={16}/>{t('BiChat.Sidebar.ArchivedChats')}</button></Show>
                <AnswerNotificationSwitch/>
              </div>
            </Show>
          </div>
        </Show>
      </aside>
      <ToastContainer toasts={toast.toasts} onDismiss={toast.dismiss}/>
    </>);
}
