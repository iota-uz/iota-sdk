/** Chat header: session title, group members, state labels and host actions. */
import { type JSX, Show, createMemo } from 'solid-js';
import { ArrowLeft, PushPin } from '../icons';
import type { Session } from '../types';
import { sessionTitle } from '../utils/sessionTitle';
import { useTranslation } from '../hooks/useTranslation';
import { useBranding } from '../hooks/useBranding';
import { AvatarStack } from './AvatarStack';
interface ChatHeaderProps {
    session: Session | null;
    onBack?: () => void;
    readOnly?: boolean;
    /** The session is still being fetched: the title is a placeholder instead of "New chat" */
    loading?: boolean;
    /** There is no title to show, for example when the session failed to load */
    untitled?: boolean;
    /** Custom logo component to display */
    logoSlot?: JSX.Element;
    /** Custom action buttons */
    actionsSlot?: JSX.Element;
    /** Members to display in avatar stack for group chats */
    members?: Array<{
        firstName: string;
        lastName: string;
        initials?: string;
    }>;
    /** Callback when avatar stack is clicked (to open members modal) */
    onMembersClick?: () => void;
}
export function ChatHeader(props: ChatHeaderProps) {
    const { t } = useTranslation();
    const branding = useBranding();
    const title = createMemo(() => sessionTitle(props.session?.title, t).trim() || t('BiChat.Chat.NewChat'));
    const isGroup = () => Boolean(props.session?.isGroup || (props.session?.memberCount ?? 0) > 1);
    const state = () => props.session && props.session.status !== 'archived' && props.readOnly ? t('BiChat.Chat.ReadOnly') : '';
    return (<header class="bichat-header">
      <Show when={props.session && props.onBack}>
        <button type="button" onClick={() => props.onBack?.()} class="bichat-icon-btn bichat-header-back" aria-label={t('BiChat.Chat.GoBack')} title={t('BiChat.Chat.GoBack')}><ArrowLeft size={18}/></button>
      </Show>
      <Show when={props.logoSlot} fallback={<Show when={branding.logoUrl}><img src={branding.logoUrl} alt={branding.appName} class="h-6 w-auto"/></Show>}>{(slot) => slot()}</Show>
      <Show when={!props.loading && !props.untitled} fallback={<div class="flex-1"><Show when={props.loading}><div class="bichat-skeleton h-3.5 w-48 max-w-full"/></Show></div>}><h1 class="bichat-header-title" title={title()}>{title()}</h1></Show>
      <Show when={props.session?.pinned}><span class="bichat-text-3 shrink-0" role="img" aria-label={t('BiChat.Chat.Pinned')} title={t('BiChat.Chat.Pinned')}><PushPin size={14}/></span></Show>
      <Show when={state()}><span class="bichat-meta shrink-0">{state()}</span></Show>
      <Show when={isGroup() && (props.members?.length ?? 0) > 0}><AvatarStack users={props.members!} total={props.session?.memberCount} max={3} size="xs" onClick={props.onMembersClick} className="shrink-0"/></Show>
      <div class="ml-auto flex shrink-0 items-center gap-1">{props.actionsSlot}</div>
    </header>);
}
