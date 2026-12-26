/** Menu anchored to a pressed element, for hosts that open it on a long press. */
import { type Component, type JSX, For, Show, createEffect, onCleanup } from 'solid-js';
import { Portal } from 'solid-js/web';
import { useTranslation } from '../hooks/useTranslation';
export interface ContextMenuItem {
    id: string;
    label: string;
    icon?: JSX.Element;
    onClick: () => void;
    variant?: 'default' | 'danger';
    disabled?: boolean;
}
interface TouchContextMenuProps {
    items: ContextMenuItem[];
    isOpen: boolean;
    onClose: () => void;
    anchorRect: DOMRect | null;
}
const ITEM_HEIGHT = 40;
const EDGE = 8;
export const TouchContextMenu: Component<TouchContextMenuProps> = (props) => {
    const { t } = useTranslation();
    let menu: HTMLDivElement | undefined;
    const enabled = () => Array.from(menu?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([disabled])') ?? []);
    createEffect(() => {
        if (!props.isOpen || !props.anchorRect)
            return;
        const frame = requestAnimationFrame(() => (enabled()[0] ?? menu)?.focus());
        onCleanup(() => cancelAnimationFrame(frame));
    });
    const position = (anchor: DOMRect): JSX.CSSProperties => {
        const minWidth = Math.min(anchor.width, 320);
        const left = Math.max(EDGE, Math.min(anchor.left, window.innerWidth - Math.max(minWidth, menu?.offsetWidth ?? 0) - EDGE));
        const height = props.items.length * ITEM_HEIGHT + 8;
        const above = window.innerHeight - anchor.bottom < height && anchor.top > height;
        return { position: 'fixed', left: `${left}px`, 'min-width': `${minWidth}px`, 'max-width': `calc(100vw - ${left + EDGE}px)`, 'z-index': 9999, ...(above ? { bottom: `${window.innerHeight - anchor.top + 4}px` } : { top: `${anchor.bottom + 4}px` }) };
    };
    const onKeyDown = (event: KeyboardEvent) => {
        const items = enabled();
        const index = items.indexOf(document.activeElement as HTMLElement);
        const next = ({ ArrowDown: index + 1, ArrowUp: index - 1, Home: 0, End: items.length - 1 } as Record<string, number>)[event.key];
        if (event.key === 'Escape')
            props.onClose();
        else if (next !== undefined)
            items[(next + items.length) % items.length]?.focus();
        else
            return;
        event.preventDefault();
        event.stopPropagation();
    };
    return (<Show when={props.isOpen && props.anchorRect}>{(anchor) => (<Portal mount={document.getElementById('iota-client-route-portals') ?? document.body}>
        <div class="fixed inset-0" style={{ 'z-index': 9998 }} onClick={() => props.onClose()}/>
        <div ref={menu} role="menu" tabIndex={-1} aria-label={t('BiChat.ContextMenu')} style={position(anchor())} class="bichat-menu" onKeyDown={onKeyDown}>
          <For each={props.items}>{(item) => (<button type="button" role="menuitem" tabIndex={-1} disabled={item.disabled} class="bichat-menu-item" classList={{ 'bichat-menu-item--danger': item.variant === 'danger' }} onClick={() => { item.onClick(); props.onClose(); }}>{item.icon}<span class="flex-1">{item.label}</span></button>)}</For>
        </div>
      </Portal>)}</Show>);
};
export default TouchContextMenu;
