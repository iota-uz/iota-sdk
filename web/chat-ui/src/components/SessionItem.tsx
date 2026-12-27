/** One chat in a list: opens it on click, everything else is in the row menu. */
import { For, Show, createMemo, createSignal, mergeProps } from 'solid-js';
import { Dynamic } from 'solid-js/web';
import { Archive, ArrowUUpLeft, ArrowsClockwise, DotsThree, PencilSimple, PushPin, PushPinSlash, ShareNetwork, Trash, UsersThree, type IconComponent } from '../icons';
import { Menu, MenuButton, MenuItem, MenuItems } from './Menu';
import { RenameField } from './EditableText';
import { UnreadMark } from './UnreadMark';
import { useAnswerSignals } from '../context/AnswerSignalsContext';
import type { Session } from '../types';
import { useLongPress } from '../hooks/useLongPress';
import { sessionTitle } from '../utils/sessionTitle';
import { useTranslation } from '../hooks/useTranslation';
import { formatRelativeTime } from '../utils/dateFormatting';
import { formatDateTime } from '../utils/format';
interface SessionItemProps {
    session: Session;
    isActive: boolean;
    mode?: 'active' | 'archived';
    onSelect: (sessionId: string) => void;
    onArchive?: () => void;
    onRestore?: () => void;
    onPin?: () => void;
    onRename?: (newTitle: string) => void;
    onRegenerateTitle?: () => void;
    onDelete?: () => void;
    /** Second line, for example the owner in an organization-wide list. */
    subtitle?: string;
    testIdPrefix?: string;
    className?: string;
}
interface SessionAction {
    id: string;
    label: string;
    icon: IconComponent;
    run: () => void;
    danger?: boolean;
}
const ROLE_KEYS: Record<string, string> = { editor: 'BiChat.Share.RoleEditor', viewer: 'BiChat.Share.RoleViewer', read_all: 'BiChat.Share.RoleReadOnly' };
export default function SessionItem(input: SessionItemProps) {
    const props = mergeProps({ mode: 'active' as const, testIdPrefix: 'sidebar', className: '' }, input);
    const { t, locale } = useTranslation();
    const signals = useAnswerSignals();
    const [renaming, setRenaming] = createSignal(false);
    let row!: HTMLDivElement;
    let longPressed = false;
    const generating = () => !props.session.title?.trim();
    const title = createMemo(() => generating() ? t('BiChat.Common.Generating') : sessionTitle(props.session.title, t));
    const shared = () => Boolean(props.session.isGroup || (props.session.memberCount ?? 0) > 1 || props.session.access?.role === 'editor' || props.session.access?.role === 'viewer');
    const sharedLabel = () => t(props.session.isGroup ? 'BiChat.Sidebar.GroupChat' : 'BiChat.Sidebar.SharedWithYou');
    const details = createMemo(() => [
        title(),
        shared() ? sharedLabel() : '',
        ROLE_KEYS[props.session.access?.role ?? ''] ? t(ROLE_KEYS[props.session.access!.role]) : '',
        formatDateTime(props.session.updatedAt, locale),
    ].filter(Boolean).join('\n'));
    const actions = createMemo<SessionAction[]>(() => {
        const archived = props.mode === 'archived';
        const list: Array<SessionAction | false | undefined> = [
            archived && props.onRestore && { id: 'restore', label: t('BiChat.Archived.RestoreButton'), icon: ArrowUUpLeft, run: () => props.onRestore?.() },
            !archived && props.onPin && { id: 'pin', label: t(props.session.pinned ? 'BiChat.Sidebar.UnpinChat' : 'BiChat.Sidebar.PinChat'), icon: props.session.pinned ? PushPinSlash : PushPin, run: () => props.onPin?.() },
            props.onRename && { id: 'rename', label: t('BiChat.Sidebar.RenameChat'), icon: PencilSimple, run: () => setRenaming(true) },
            !archived && props.onRegenerateTitle && { id: 'regenerate', label: t('BiChat.Sidebar.RegenerateTitle'), icon: ArrowsClockwise, run: () => props.onRegenerateTitle?.() },
            !archived && props.onArchive && { id: 'archive', label: t('BiChat.Sidebar.ArchiveChat'), icon: Archive, run: () => props.onArchive?.() },
            props.onDelete && { id: 'delete', label: t('BiChat.Sidebar.DeleteChat'), icon: Trash, run: () => props.onDelete?.(), danger: true },
        ];
        return list.filter((action): action is SessionAction => Boolean(action));
    });
    const press = useLongPress({ delay: 500, onLongPress: () => {
            longPressed = true;
            row.querySelector<HTMLElement>('[aria-haspopup="menu"]')?.click();
        } });
    return (<div ref={row} class={`bichat-row flex min-w-0 items-center ${props.className}`} data-active={props.isActive ? 'true' : undefined}>
      <Show when={!renaming()} fallback={<div class="w-full p-0.5"><RenameField value={sessionTitle(props.session.title, t)} label={t('BiChat.Sidebar.RenameChat')} onSave={(value) => props.onRename?.(value)} onClose={() => setRenaming(false)}/></div>}>
        <button type="button" data-session-item data-testid={`${props.testIdPrefix}-session-${props.session.id}`} aria-current={props.isActive ? 'page' : undefined} title={details()} class="bichat-row-main" onTouchStart={(event) => { longPressed = false; press.handlers.onTouchStart(event); }} onTouchMove={press.handlers.onTouchMove} onTouchEnd={press.handlers.onTouchEnd} onClick={() => {
                if (longPressed) {
                    longPressed = false;
                    return;
                }
                props.onSelect(props.session.id);
            }} onKeyDown={(event) => {
                if (event.key === 'F2' && props.onRename) {
                    event.preventDefault();
                    setRenaming(true);
                }
            }}>
          <span class="flex min-w-0 flex-1 flex-col">
            <span class="truncate" classList={{ 'bichat-text-3': generating() }}>{title()}</span>
            <Show when={props.subtitle}><span class="bichat-meta truncate">{props.subtitle}</span></Show>
          </span>
          <UnreadMark outcome={signals?.unread(props.session.id)} testId={`${props.testIdPrefix}-session-unread-${props.session.id}`}/>
          <Show when={shared()}><span class="bichat-text-3 shrink-0" role="img" aria-label={sharedLabel()}><Show when={props.session.isGroup} fallback={<ShareNetwork size={14}/>}><UsersThree size={14}/></Show></span></Show>
          <Show when={props.mode === 'archived'}><span class="bichat-meta shrink-0">{formatRelativeTime(props.session.updatedAt, t, locale)}</span></Show>
        </button>
        <Show when={actions().length > 0}>
          <Menu as="div" className="bichat-row-actions">
            <MenuButton className="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.Sidebar.ChatOptions')} title={t('BiChat.Sidebar.ChatOptions')} data-testid={`${props.testIdPrefix}-session-options-${props.session.id}`}><DotsThree size={18} weight="bold"/></MenuButton>
            <MenuItems anchor="bottom end" className="bichat-menu">
              <For each={actions()}>{(action) => (<MenuItem>
                  <button type="button" class="bichat-menu-item" classList={{ 'bichat-menu-item--danger': action.danger }} onClick={() => action.run()} data-testid={`${props.testIdPrefix}-session-${action.id}-${props.session.id}`}><Dynamic component={action.icon} size={16}/>{action.label}</button>
                </MenuItem>)}</For>
            </MenuItems>
          </Menu>
        </Show>
      </Show>
    </div>);
}
