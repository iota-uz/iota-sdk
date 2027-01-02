import { For, Show } from 'solid-js';
import { CaretDown, Check, X } from '../icons';
import { Menu, MenuButton, MenuItem, MenuItems } from './Menu';
import { useTranslation } from '../hooks/useTranslation';
import type { SessionUser } from '../types';
interface UserFilterProps {
    users: SessionUser[];
    selectedUser: SessionUser | null;
    onUserChange: (user: SessionUser | null) => void;
    loading?: boolean;
}
const fullName = (user: SessionUser) => `${user.firstName} ${user.lastName}`.trim();
export function UserFilter(props: UserFilterProps) {
    const { t } = useTranslation();
    const label = () => props.selectedUser ? fullName(props.selectedUser) : t(props.loading ? 'BiChat.AllChats.LoadingUsers' : 'BiChat.AllChats.AllUsers');
    return (<div class="flex items-center gap-1">
      <Menu as="div" className="min-w-0 flex-1">
        <MenuButton disabled={props.loading} className="bichat-btn bichat-btn--secondary w-full" aria-label={`${t('BiChat.AllChats.UserFilter')}: ${label()}`}>
          <span class="min-w-0 flex-1 truncate text-left font-normal">{label()}</span><CaretDown size={13}/>
        </MenuButton>
        <MenuItems anchor="bottom start" className="bichat-menu bichat-menu--scroll">
          <MenuItem><button type="button" class="bichat-menu-item" onClick={() => props.onUserChange(null)}><span class="flex-1">{t('BiChat.AllChats.AllUsers')}</span><Show when={!props.selectedUser}><Check size={14}/></Show></button></MenuItem>
          <div class="bichat-menu-sep"/>
          <For each={props.users} fallback={<p class="bichat-meta m-0 px-2.5 py-2">{t('BiChat.AllChats.NoUsersFound')}</p>}>
            {(user) => (<MenuItem><button type="button" class="bichat-menu-item" onClick={() => props.onUserChange(user)}><span class="min-w-0 flex-1 truncate">{fullName(user)}</span><Show when={props.selectedUser?.id === user.id}><Check size={14}/></Show></button></MenuItem>)}
          </For>
        </MenuItems>
      </Menu>
      <Show when={props.selectedUser}><button type="button" class="bichat-icon-btn" onClick={() => props.onUserChange(null)} aria-label={t('BiChat.AllChats.ClearUser')} title={t('BiChat.AllChats.ClearUser')}><X size={15}/></button></Show>
    </div>);
}
export default UserFilter;
