/** Chats of the whole organization, grouped by owner or narrowed to one person. */
import { For, Show, createEffect, createMemo, createSignal, on, onCleanup } from 'solid-js';
import { CaretRight } from '../icons';
import { UserFilter } from './UserFilter';
import SessionItem from './SessionItem';
import SessionSkeleton from './SessionSkeleton';
import { EmptyState } from './EmptyState';
import { useTranslation } from '../hooks/useTranslation';
import { formatNumber } from '../utils/format';
import type { ChatDataSource, Session, SessionUser } from '../types';
interface AllChatsListProps {
    dataSource: ChatDataSource;
    onSessionSelect: (sessionId: string) => void;
    activeSessionId?: string;
}
const PAGE_SIZE = 20;
const NO_OWNER = '__unknown__';
export default function AllChatsList(props: AllChatsListProps) {
    const { t, locale } = useTranslation();
    const [includeArchived, setIncludeArchived] = createSignal(false);
    const [user, setUser] = createSignal<SessionUser | null>(null);
    const [chats, setChats] = createSignal<Session[]>([]);
    const [total, setTotal] = createSignal(0);
    const [hasMore, setHasMore] = createSignal(false);
    const [fetching, setFetching] = createSignal(true);
    const [failed, setFailed] = createSignal(false);
    const [people, setPeople] = createSignal<SessionUser[]>([]);
    const [peopleLoading, setPeopleLoading] = createSignal(false);
    const [folded, setFolded] = createSignal<ReadonlySet<string>>(new Set<string>());
    let request = 0;
    const load = async (reset: boolean) => {
        if (!props.dataSource.listAllSessions) {
            setFetching(false);
            return;
        }
        const current = ++request;
        if (reset)
            setChats([]);
        setFetching(true);
        setFailed(false);
        try {
            const result = await props.dataSource.listAllSessions({ limit: PAGE_SIZE, offset: reset ? 0 : chats().length, includeArchived: includeArchived(), userId: user()?.id ?? null });
            if (current !== request)
                return;
            setChats((loaded) => reset ? result.sessions : [...loaded, ...result.sessions]);
            setTotal(result.total);
            setHasMore(result.hasMore);
        }
        catch {
            if (current === request)
                setFailed(true);
        }
        finally {
            if (current === request)
                setFetching(false);
        }
    };
    createEffect(on([() => props.dataSource, includeArchived, user], () => { void load(true); }));
    createEffect(on(() => props.dataSource, (source) => {
        if (!source.listUsers)
            return;
        setPeopleLoading(true);
        source.listUsers().then(setPeople).catch(() => undefined).finally(() => setPeopleLoading(false));
    }));
    const users = createMemo(() => {
        if (props.dataSource.listUsers)
            return people();
        return Array.from(new Map(chats().flatMap((chat) => chat.owner ? [[chat.owner.id, chat.owner] as const] : [])).values());
    });
    const groups = createMemo(() => {
        const byOwner = new Map<string, { id: string; name: string; chats: Session[] }>();
        for (const chat of chats()) {
            const id = chat.owner?.id ?? NO_OWNER;
            const name = chat.owner ? `${chat.owner.firstName} ${chat.owner.lastName}`.trim() : '';
            const group = byOwner.get(id) ?? { id, name: name || t('BiChat.AllChats.UnknownOwner'), chats: [] };
            group.chats.push(chat);
            byOwner.set(id, group);
        }
        return Array.from(byOwner.values());
    });
    const toggle = (id: string) => setFolded((current) => {
        const next = new Set(current);
        if (!next.delete(id))
            next.add(id);
        return next;
    });
    const observeEnd = (node: HTMLElement) => {
        if (typeof IntersectionObserver === 'undefined')
            return;
        const observer = new IntersectionObserver((entries) => {
            if (entries[0].isIntersecting && !fetching() && !failed())
                void load(false);
        });
        observer.observe(node);
        onCleanup(() => observer.disconnect());
    };
    const row = (chat: Session) => <li><SessionItem session={chat} isActive={chat.id === props.activeSessionId} testIdPrefix="all" subtitle={chat.status === 'archived' ? t('BiChat.Chat.Archived') : undefined} onSelect={(id) => props.onSessionSelect(id)}/></li>;
    const emptyText = () => user() ? t('BiChat.AllChats.NoChatsFromUser', { firstName: user()!.firstName, lastName: user()!.lastName }) : t(includeArchived() ? 'BiChat.AllChats.NoChatsInOrg' : 'BiChat.AllChats.NoActiveChatsInOrg');
    return (<div class="flex min-h-0 flex-1 flex-col">
      <div class="space-y-2 px-3 pb-2">
        <UserFilter users={users()} selectedUser={user()} onUserChange={setUser} loading={peopleLoading()}/>
        <div class="flex items-center justify-between gap-2">
          <label class="bichat-label bichat-text flex cursor-pointer select-none items-center gap-2"><input type="checkbox" class="bichat-check" checked={includeArchived()} onChange={(event) => setIncludeArchived(event.currentTarget.checked)}/>{t('BiChat.AllChats.IncludeArchived')}</label>
          <Show when={total() > 0}><span class="bichat-meta">{t('BiChat.AllChats.ChatsFound', { count: formatNumber(total(), locale) })}</span></Show>
        </div>
      </div>
      <nav class="min-h-0 flex-1 overflow-y-auto px-2 pb-3" aria-label={t('BiChat.AllChats.OrganizationChats')}>
        <Show when={user()} fallback={<For each={groups()}>{(group) => (<section>
              <button type="button" onClick={() => toggle(group.id)} aria-expanded={!folded().has(group.id)} class="bichat-group-toggle">
                <CaretRight size={11} class={folded().has(group.id) ? '' : 'rotate-90'}/>
                <span class="min-w-0 flex-1 truncate text-left">{group.name}</span>
              </button>
              <Show when={!folded().has(group.id)}><ul class="m-0 list-none p-0 pl-3"><For each={group.chats}>{row}</For></ul></Show>
            </section>)}</For>}>
          <ul class="m-0 list-none p-0"><For each={chats()}>{row}</For></ul>
        </Show>
        <Show when={failed()}>
          <div class="bichat-note px-2 py-3" role="alert"><span class="bichat-dot bichat-dot--error"/><div><p class="bichat-text m-0">{t('BiChat.AllChats.FailedToLoad')}</p><button type="button" class="bichat-link mt-1" onClick={() => void load(chats().length === 0)}>{t('BiChat.Retry.Label')}</button></div></div>
        </Show>
        <Show when={fetching()}><SessionSkeleton count={chats().length > 0 ? 2 : 5}/></Show>
        <Show when={!fetching() && !failed() && chats().length === 0}><EmptyState title={t('BiChat.AllChats.NoChatsFound')} description={emptyText()}/></Show>
        <Show when={!fetching() && !failed() && hasMore()}><button ref={observeEnd} type="button" onClick={() => void load(false)} class="bichat-btn bichat-btn--quiet mt-1 w-full">{t('BiChat.AllChats.LoadMore')}</button></Show>
      </nav>
    </div>);
}
