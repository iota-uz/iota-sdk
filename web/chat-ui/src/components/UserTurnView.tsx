/** The user's message of a turn, wired to the chat's actions. */
import { mergeProps } from 'solid-js';
import { useChatMessaging } from '../context/ChatContext';
import { useOptionalIotaContext } from '../context/IotaContext';
import { deriveInitials } from '../utils/initials';
import type { ConversationTurn } from '../types';
import { UserMessage, type UserMessageSlots, type UserMessageClassNames } from './UserMessage';
export interface UserTurnViewProps {
    /** The conversation turn containing the user message */
    turn: ConversationTurn;
    /** Slot overrides for customization */
    slots?: UserMessageSlots;
    /** Class name overrides */
    classNames?: UserMessageClassNames;
    /** User initials for avatar */
    initials?: string;
    /** Hide avatar */
    hideAvatar?: boolean;
    /** Hide actions */
    hideActions?: boolean;
    /** Hide timestamp */
    hideTimestamp?: boolean;
    /** Whether edit action should be available */
    allowEdit?: boolean;
    /** Show sender identity label above the message bubble */
    showAuthorName?: boolean;
}
export function UserTurnView(input: UserTurnViewProps) {
    const props = mergeProps({ showAuthorName: false }, input);
    const messaging = useChatMessaging();
    const iota = useOptionalIotaContext();
    const author = () => props.turn.userTurn.author;
    const authorName = () => props.showAuthorName ? [author()?.firstName, author()?.lastName].filter(Boolean).join(' ').trim() || undefined : undefined;
    // A turn without an author (for example one that was just sent) belongs to the viewer.
    const initials = () => props.initials || deriveInitials(author() ?? iota?.user);
    return (<UserMessage turn={props.turn.userTurn} turnId={props.turn.id} initials={initials()} authorName={authorName()} slots={props.slots} classNames={props.classNames} onCopy={messaging.handleCopy} onEdit={messaging.handleEdit} hideAvatar={props.hideAvatar} hideActions={props.hideActions} hideTimestamp={props.hideTimestamp} allowEdit={props.allowEdit}/>);
}
export default UserTurnView;
