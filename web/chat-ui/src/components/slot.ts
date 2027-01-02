import type { JSX } from 'solid-js';
export type SlotContent<T> = JSX.Element | ((props: T) => JSX.Element) | undefined;
/** Renders a host override, or the default content. The default is a thunk so an override never mounts it. */
export function renderSlot<T>(slot: SlotContent<T>, props: T, fallback: () => JSX.Element): JSX.Element {
    if (slot === undefined)
        return fallback();
    return typeof slot === 'function' ? (slot as (props: T) => JSX.Element)(props) : slot;
}
