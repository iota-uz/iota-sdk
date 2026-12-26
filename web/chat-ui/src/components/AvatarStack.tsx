/** Overlapping member avatars with a "+N" remainder. */
import { For, Show, createMemo, mergeProps } from 'solid-js';
import { Dynamic } from 'solid-js/web';
import { UserAvatar } from './UserAvatar';
import { useTranslation } from '../hooks/useTranslation';
export interface AvatarStackProps {
    /** List of users to display */
    users: Array<{
        firstName: string;
        lastName: string;
        initials?: string;
    }>;
    /** Number of members when `users` is only a part of them */
    total?: number;
    /** Maximum avatars to show before "+N" (default: 3) */
    max?: number;
    /** Avatar size */
    size?: 'xs' | 'sm';
    /** Click handler — makes the stack interactive */
    onClick?: () => void;
    /** Additional CSS classes */
    className?: string;
}
export function AvatarStack(input: AvatarStackProps) {
    const props = mergeProps({ max: 3, size: 'sm' as const, className: '' }, input);
    const { t } = useTranslation();
    const total = () => Math.max(props.users.length, props.total ?? 0);
    const shown = createMemo(() => props.users.slice(0, props.max));
    const label = () => t('BiChat.Share.MembersCount', { count: total() });
    return (<Dynamic component={props.onClick ? 'button' : 'span'} type={props.onClick ? 'button' : undefined} onClick={props.onClick} class={`bichat-avatar-stack ${props.className}`} aria-label={label()} title={label()}>
      <For each={shown()}>{(user) => <UserAvatar firstName={user.firstName} lastName={user.lastName} initials={user.initials} size={props.size}/>}</For>
      <Show when={total() > shown().length}><span class="bichat-meta ml-1">+{total() - shown().length}</span></Show>
    </Dynamic>);
}
export default AvatarStack;
