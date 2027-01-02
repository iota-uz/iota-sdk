/** Shows its children only to a user who holds the required permissions. */
import { type JSX, Show } from 'solid-js';
export interface PermissionGuardProps {
    /** Permission names to check */
    permissions: string[];
    /** Check mode: 'all' requires all permissions (AND), 'any' requires at least one (OR) */
    mode?: 'all' | 'any';
    /** Function to check if user has a specific permission */
    hasPermission: (permission: string) => boolean;
    /** Fallback to render when permissions are not satisfied */
    fallback?: JSX.Element;
    /** Children to render when permissions are satisfied */
    children: JSX.Element;
}
export function PermissionGuard(props: PermissionGuardProps) {
    const permitted = () => props.permissions.length === 0
        || (props.mode === 'any' ? props.permissions.some((name) => props.hasPermission(name)) : props.permissions.every((name) => props.hasPermission(name)));
    return <Show when={permitted()} fallback={props.fallback}>{props.children}</Show>;
}
export default PermissionGuard;
