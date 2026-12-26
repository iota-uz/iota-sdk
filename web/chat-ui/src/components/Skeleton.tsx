import { type JSX, Index, mergeProps } from 'solid-js';
export interface SkeletonProps {
    /** Skeleton variant */
    variant?: 'text' | 'circular' | 'rectangular' | 'rounded';
    /** Width (CSS value or number for pixels) */
    width?: string | number;
    /** Height (CSS value or number for pixels) */
    height?: string | number;
    /** Additional CSS classes */
    className?: string;
    /** Enable animation */
    animate?: boolean;
}
export interface SkeletonGroupProps {
    /** Number of skeleton items to render */
    count?: number;
    /** Gap between items */
    gap?: 'sm' | 'md' | 'lg';
    /** Additional CSS classes for the container */
    className?: string;
    /** Render function for each skeleton item */
    children?: (index: number) => JSX.Element;
}
const RADIUS = { text: '0.25rem', circular: '50%', rectangular: '0', rounded: '0.5rem' };
const GAP = { sm: 'space-y-1', md: 'space-y-2', lg: 'space-y-3' };
const LINE_WIDTHS = ['100%', '90%', '80%', '95%', '85%'];
const size = (value?: string | number) => typeof value === 'number' ? `${value}px` : value;
export function Skeleton(input: SkeletonProps) {
    const props = mergeProps({ variant: 'text' as const, className: '', animate: true }, input);
    return <div class={`bichat-skeleton ${props.className}`} style={{ width: size(props.width), height: size(props.height), 'border-radius': RADIUS[props.variant], animation: props.animate ? undefined : 'none' }} aria-hidden="true"/>;
}
/** Renders several skeleton items. */
export function SkeletonGroup(input: SkeletonGroupProps) {
    const props = mergeProps({ count: 3, gap: 'md' as const, className: '' }, input);
    return (<div class={`${GAP[props.gap]} ${props.className}`} aria-hidden="true">
      <Index each={Array.from({ length: props.count })}>{(_, index) => <div>{props.children ? props.children(index) : <Skeleton height={16}/>}</div>}</Index>
    </div>);
}
/** Text lines of varying width. */
export function SkeletonText(input: {
    lines?: number;
    className?: string;
}) {
    const props = mergeProps({ lines: 1, className: '' }, input);
    return (<div class={`space-y-2 ${props.className}`} aria-hidden="true">
      <Index each={Array.from({ length: props.lines })}>{(_, index) => <Skeleton width={LINE_WIDTHS[index % LINE_WIDTHS.length]} height={14}/>}</Index>
    </div>);
}
export function SkeletonAvatar(input: {
    size?: number;
    className?: string;
}) {
    const props = mergeProps({ size: 40 }, input);
    return <Skeleton variant="circular" width={props.size} height={props.size} className={props.className}/>;
}
export function SkeletonCard(input: {
    width?: string | number;
    height?: string | number;
    className?: string;
}) {
    const props = mergeProps({ height: 120 }, input);
    return <Skeleton variant="rounded" width={props.width} height={props.height} className={props.className}/>;
}
/** Icon and one line of text. */
export function ListItemSkeleton(props: {
    className?: string;
}) {
    return (<div class={`flex items-center gap-3 px-3 py-2 ${props.className ?? ''}`}>
      <Skeleton variant="rounded" width={20} height={20}/>
      <Skeleton height={16} className="flex-1"/>
    </div>);
}
export default Skeleton;
