import { type JSX, Show, mergeProps } from 'solid-js';
export interface EmptyStateProps {
    /** Optional icon to display */
    icon?: JSX.Element;
    /** Main title text */
    title: string;
    /** Optional description text */
    description?: string;
    /** Optional action element (button, link, etc.) */
    action?: JSX.Element;
    /** Additional CSS classes */
    className?: string;
    /** Size variant */
    size?: 'sm' | 'md' | 'lg';
}
const PADDING = { sm: 'px-3 py-4', md: 'px-4 py-8', lg: 'px-6 py-12' };
export function EmptyState(input: EmptyStateProps) {
    const props = mergeProps({ className: '', size: 'md' as const }, input);
    return (<div class={`mx-auto max-w-sm text-center ${PADDING[props.size]} ${props.className}`}>
      <Show when={props.icon}>{(icon) => <div class="bichat-text-3 mb-3 flex justify-center">{icon()}</div>}</Show>
      <p class="bichat-label bichat-text m-0 font-medium">{props.title}</p>
      <Show when={props.description}><p class="bichat-label bichat-text-2 m-0 mt-1">{props.description}</p></Show>
      <Show when={props.action}>{(action) => <div class="mt-3">{action()}</div>}</Show>
    </div>);
}
export default EmptyState;
