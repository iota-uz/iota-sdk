/** Initials of a person. Neutral on purpose: a colour per name would carry no meaning. */
import { mergeProps } from 'solid-js';
import { deriveInitials, UNKNOWN_INITIALS } from '../utils/initials';
export interface UserAvatarProps {
    /** User's first name */
    firstName: string;
    /** User's last name */
    lastName: string;
    /** Override initials (defaults to first letters of first and last name) */
    initials?: string;
    /** Avatar size */
    size?: 'xs' | 'sm' | 'md' | 'lg';
    /** Additional CSS classes */
    className?: string;
}
const SIZES = { xs: ['1.5rem', '0.625rem'], sm: ['1.75rem', '0.6875rem'], md: ['2.25rem', '0.8125rem'], lg: ['2.75rem', '0.9375rem'] } as const;
export function UserAvatar(input: UserAvatarProps) {
    const props = mergeProps({ size: 'md' as const, className: '' }, input);
    const name = () => `${props.firstName} ${props.lastName}`.trim();
    return (<span class={`bichat-avatar ${props.className}`} style={{ width: SIZES[props.size][0], height: SIZES[props.size][0], 'font-size': SIZES[props.size][1] }} role={name() ? 'img' : undefined} aria-label={name() || undefined} title={name() || undefined}>
      {deriveInitials(props) || UNKNOWN_INITIALS}
    </span>);
}
export default UserAvatar;
