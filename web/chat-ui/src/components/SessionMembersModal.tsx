/** Who can open the chat: members with their roles, and a search to add one more. */
import { For, Show, createEffect, createMemo, createSignal, createUniqueId, on } from 'solid-js';
import { InlineDialog, InlineDialogBackdrop, InlineDialogPanel, InlineDialogTitle } from './InlineDialog';
import { Trash, X } from '../icons';
import type { ChatDataSource, SessionMember, SessionUser } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { UserAvatar } from './UserAvatar';
import { ConfirmModal } from './ConfirmModal';
export interface SessionMembersModalProps {
    isOpen: boolean;
    sessionId?: string;
    dataSource: ChatDataSource;
    onClose: () => void;
}
type EditableRole = 'editor' | 'viewer';
const MAX_SUGGESTIONS = 50;
const fullName = (user: SessionUser) => `${user.firstName} ${user.lastName}`.trim();
function RoleSelect(props: {
    value: EditableRole;
    label: string;
    disabled?: boolean;
    onChange: (role: EditableRole) => void;
}) {
    const { t } = useTranslation();
    return (<select value={props.value} onChange={(event) => props.onChange(event.currentTarget.value as EditableRole)} disabled={props.disabled} aria-label={props.label} class="bichat-input bichat-select">
      <option value="editor">{t('BiChat.Share.RoleEditor')}</option>
      <option value="viewer">{t('BiChat.Share.RoleViewer')}</option>
    </select>);
}
export function SessionMembersModal(props: SessionMembersModalProps) {
    const { t, locale } = useTranslation();
    const listId = createUniqueId();
    const [users, setUsers] = createSignal<SessionUser[]>([]);
    const [members, setMembers] = createSignal<SessionMember[]>([]);
    const [phase, setPhase] = createSignal<'loading' | 'ready' | 'failed'>('loading');
    const [saving, setSaving] = createSignal(false);
    const [error, setError] = createSignal<string | null>(null);
    const [announcement, setAnnouncement] = createSignal('');
    const [removing, setRemoving] = createSignal<SessionMember | null>(null);
    const [query, setQuery] = createSignal('');
    const [picked, setPicked] = createSignal<SessionUser | null>(null);
    const [role, setRole] = createSignal<EditableRole>('editor');
    const [open, setOpen] = createSignal(false);
    const [highlight, setHighlight] = createSignal(0);
    const supported = () => Boolean(props.dataSource.listUsers && props.dataSource.listSessionMembers && props.dataSource.addSessionMember && props.dataSource.updateSessionMemberRole && props.dataSource.removeSessionMember);
    // Closing the window or opening it for another chat makes the answers still on their way stale.
    let request = 0;
    let change = 0;
    let list: HTMLDivElement | undefined;
    const listOpen = () => open() && !picked() && phase() === 'ready';
    const load = async () => {
        if (!props.sessionId || !supported())
            return;
        const current = ++request;
        try {
            const [userList, memberList] = await Promise.all([props.dataSource.listUsers!(), props.dataSource.listSessionMembers!(props.sessionId)]);
            if (current !== request)
                return;
            setUsers(userList);
            setMembers(memberList);
            setPhase('ready');
        }
        catch {
            if (current !== request)
                return;
            if (phase() === 'ready')
                setError(t('BiChat.Share.LoadFailed'));
            else
                setPhase('failed');
        }
    };
    createEffect(on(() => [props.isOpen, props.sessionId] as const, ([isOpen]) => {
        request++;
        change++;
        setSaving(false);
        setRemoving(null);
        if (!isOpen)
            return;
        setPhase('loading');
        setError(null);
        setAnnouncement('');
        setQuery('');
        setPicked(null);
        setRole('editor');
        setOpen(false);
        setHighlight(0);
        void load();
    }));
    const candidates = createMemo(() => {
        const taken = new Set(members().map((member) => member.user.id));
        const needle = query().trim().toLocaleLowerCase(locale);
        return users().filter((user) => !taken.has(user.id) && (!needle || fullName(user).toLocaleLowerCase(locale).includes(needle))).slice(0, MAX_SUGGESTIONS);
    });
    const save = async (action: () => Promise<unknown>, failureKey: string, successKey?: string, onSaved?: () => void) => {
        const current = ++change;
        const stale = () => current !== change;
        setSaving(true);
        setError(null);
        try {
            await action();
            if (stale())
                return;
            onSaved?.();
            if (successKey)
                setAnnouncement(t(successKey));
            await load();
        }
        catch {
            if (!stale())
                setError(t(failureKey));
        }
        finally {
            if (!stale())
                setSaving(false);
        }
    };
    const pick = (user: SessionUser | undefined) => {
        if (!user)
            return;
        setPicked(user);
        setQuery(fullName(user));
        setOpen(false);
    };
    const add = (event: Event) => {
        event.preventDefault();
        const user = picked();
        if (!user || saving())
            return;
        void save(() => props.dataSource.addSessionMember!(props.sessionId!, user.id, role()), 'BiChat.Share.AddFailed', 'BiChat.Share.MemberAdded', () => {
            setPicked(null);
            setQuery('');
            setHighlight(0);
        });
    };
    const onSearchKeyDown = (event: KeyboardEvent) => {
        if (event.key === 'Escape' && listOpen()) {
            event.preventDefault();
            event.stopPropagation();
            setOpen(false);
        }
        else if ((event.key === 'ArrowDown' || event.key === 'ArrowUp') && candidates().length > 0) {
            event.preventDefault();
            const step = event.key === 'ArrowDown' ? 1 : -1;
            setHighlight(listOpen() ? (highlight() + step + candidates().length) % candidates().length : 0);
            setOpen(true);
            list?.children[highlight()]?.scrollIntoView({ block: 'nearest' });
        }
        else if (event.key === 'Enter' && listOpen()) {
            event.preventDefault();
            pick(candidates()[highlight()]);
        }
    };
    return (<>
      <InlineDialog open={props.isOpen} onClose={props.onClose} label={t('BiChat.Share.Title')}>
        <InlineDialogBackdrop class="bichat-backdrop fixed inset-0"/>
        <div class="fixed inset-0 flex items-center justify-center p-4">
          <InlineDialogPanel class="bichat-dialog flex max-h-full w-full max-w-lg flex-col">
            <div class="flex items-center gap-2 pb-1 pl-5 pr-3 pt-3">
              <InlineDialogTitle class="bichat-dialog-title min-w-0 flex-1">{t('BiChat.Share.Title')}</InlineDialogTitle>
              <button type="button" onClick={() => props.onClose()} class="bichat-icon-btn" aria-label={t('BiChat.Common.Close')} title={t('BiChat.Common.Close')}><X size={18}/></button>
            </div>
            <div class="flex min-h-0 flex-col gap-4 px-5 pb-5">
              <span class="bichat-sr-only" aria-live="polite">{announcement()}</span>
              <Show when={supported()} fallback={<p class="bichat-label bichat-text-2 m-0">{t('BiChat.Share.Unsupported')}</p>}>
                <form onSubmit={add} class="flex flex-wrap items-center gap-2">
                  <div class="relative min-w-0 flex-1 basis-44" onFocusOut={(event) => {
            if (!event.currentTarget.contains(event.relatedTarget as Node | null))
                setOpen(false);
        }}>
                    <input type="text" role="combobox" value={query()} placeholder={t('BiChat.Share.SearchUsers')} aria-label={t('BiChat.Share.AddMember')} aria-expanded={listOpen()} aria-controls={listId} aria-autocomplete="list" aria-activedescendant={listOpen() && candidates().length > 0 ? `${listId}-${highlight()}` : undefined} autocomplete="off" class="bichat-input w-full" data-autofocus disabled={saving()} onClick={() => setOpen(true)} onKeyDown={onSearchKeyDown} onInput={(event) => {
            setQuery(event.currentTarget.value);
            setPicked(null);
            setHighlight(0);
            setOpen(true);
        }}/>
                    <Show when={listOpen()}>
                      <div ref={list} id={listId} role="listbox" aria-label={t('BiChat.Share.AddMember')} class="bichat-menu bichat-menu--scroll absolute inset-x-0 top-full z-10 mt-1">
                        <For each={candidates()} fallback={<p class="bichat-label bichat-text-2 m-0 px-2.5 py-1.5">{query().trim() ? t('BiChat.Share.NoSearchResults') : t('BiChat.Share.NoUsersAvailable')}</p>}>{(user, index) => (<div id={`${listId}-${index()}`} role="option" aria-selected={index() === highlight()} data-active={index() === highlight()} class="bichat-menu-item" onMouseEnter={() => setHighlight(index())} onMouseDown={(event) => {
                event.preventDefault();
                pick(user);
            }}><span class="truncate">{fullName(user)}</span></div>)}</For>
                      </div>
                    </Show>
                  </div>
                  <RoleSelect value={role()} label={t('BiChat.Share.RoleLabel')} disabled={saving()} onChange={setRole}/>
                  <button type="submit" disabled={saving() || !picked()} class="bichat-btn bichat-btn--primary bichat-btn--field">{t('BiChat.Share.Add')}</button>
                </form>
                <Show when={error()}><p class="bichat-note m-0" role="alert"><span class="bichat-dot bichat-dot--error" aria-hidden="true"/>{error()}</p></Show>
                <section class="flex min-h-0 flex-col">
                  <h3 class="bichat-section-label m-0 mb-1">{t('BiChat.Share.Members')}</h3>
                  <Show when={phase() === 'ready'} fallback={<Show when={phase() === 'failed'} fallback={<div role="status" aria-label={t('BiChat.Loading')}><For each={[44, 58]}>{(width) => <div class="flex h-11 items-center gap-3"><span class="bichat-skeleton h-7 w-7 rounded-full"/><span class="bichat-skeleton h-3" style={{ width: `${width}%` }}/></div>}</For></div>}>
                      <div role="alert"><p class="bichat-label bichat-text m-0">{t('BiChat.Share.LoadFailed')}</p><button type="button" class="bichat-btn bichat-btn--secondary mt-2" onClick={() => {
                    setPhase('loading');
                    void load();
                }}>{t('BiChat.Alert.Retry')}</button></div>
                    </Show>}>
                    <ul class="m-0 max-h-72 list-none overflow-y-auto p-0">
                      <For each={members()} fallback={<li class="bichat-label bichat-text-2 py-2">{t('BiChat.Share.Empty')}</li>}>{(member) => (<li class="flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1 py-1">
                          <UserAvatar firstName={member.user.firstName} lastName={member.user.lastName} initials={member.user.initials} size="sm"/>
                          <span class="bichat-label bichat-text min-w-0 flex-1 basis-40 break-words">{fullName(member.user)}</span>
                          <Show when={member.role !== 'owner'} fallback={<span class="bichat-label bichat-text-3">{t('BiChat.Share.RoleOwner')}</span>}>
                            <span class="ml-auto flex items-center gap-1">
                            <RoleSelect value={member.role as EditableRole} label={`${t('BiChat.Share.RoleLabel')}: ${fullName(member.user)}`} disabled={saving()} onChange={(next) => void save(() => props.dataSource.updateSessionMemberRole!(props.sessionId!, member.user.id, next), 'BiChat.Share.UpdateFailed')}/>
                            <button type="button" disabled={saving()} onClick={() => setRemoving(member)} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={`${t('BiChat.Share.Remove')}: ${fullName(member.user)}`} title={t('BiChat.Share.Remove')}><Trash size={16}/></button>
                            </span>
                          </Show>
                        </li>)}</For>
                    </ul>
                  </Show>
                </section>
              </Show>
            </div>
          </InlineDialogPanel>
        </div>
      </InlineDialog>
      <ConfirmModal isOpen={removing() !== null} isDanger title={t('BiChat.Share.RemoveConfirmTitle')} message={removing() ? t('BiChat.Share.RemoveConfirmMessage', { name: fullName(removing()!.user) }) : ''} confirmText={t('BiChat.Share.Remove')} onCancel={() => setRemoving(null)} onConfirm={() => {
            const member = removing();
            setRemoving(null);
            if (member)
                void save(() => props.dataSource.removeSessionMember!(props.sessionId!, member.user.id), 'BiChat.Share.RemoveFailed', 'BiChat.Share.MemberRemoved');
        }}/>
    </>);
}
export default SessionMembersModal;
