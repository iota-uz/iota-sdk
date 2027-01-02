/** Page frame: a sidebar that becomes a drawer on phones, and the main content. */
import { type JSX, Show, createEffect, mergeProps } from 'solid-js';
import { Portal as HostPortal } from '@iota-uz/sdk/solid';
import { createHorizontalSwipe } from '../hooks/createHorizontalSwipe';
import { List } from '../icons';
import SkipLink from './SkipLink';
import { UnreadMark, unreadLabelKey } from './UnreadMark';
import { useAnswerSignals } from '../context/AnswerSignalsContext';
import { useSidebarState, type UseSidebarStateReturn } from '../hooks/useSidebarState';
import { useKeyboardShortcuts } from '../hooks/useKeyboardShortcuts';
import { useTranslation } from '../hooks/useTranslation';
export interface SidebarDrawerProps {
    onClose?: () => void;
}
export interface BiChatLayoutProps {
    /** Render function for the sidebar. Receives `{ onClose }` when in mobile drawer mode. */
    renderSidebar: (props: SidebarDrawerProps) => JSX.Element;
    /** Main page content */
    children: JSX.Element;
    /** Callback for Cmd+N keyboard shortcut */
    onNewChat?: () => void;
    /** Key for page transitions (e.g. location.pathname). */
    routeKey?: string;
    /** Custom class for the root container */
    className?: string;
}
const SWIPE_CLOSE_PX = 80;
export function BiChatLayout(input: BiChatLayoutProps) {
    const props = mergeProps({ className: '' }, input);
    const { t } = useTranslation();
    const sidebar = useSidebarState();
    const signals = useAnswerSignals();
    const menuLabel = () => {
        const unread = signals?.unreadAnywhere();
        return unread ? `${t('BiChat.Layout.OpenSidebar')}. ${t(unreadLabelKey(unread))}` : t('BiChat.Layout.OpenSidebar');
    };
    createEffect(() => {
        if (props.onNewChat)
            useKeyboardShortcuts([{ key: 'n', ctrl: true, callback: () => props.onNewChat?.(), description: 'New chat' }]);
    });
    const swipe = createHorizontalSwipe({ left: -120, ignore: 'input,textarea,select', onEnd: (_event, info) => {
            if (info.offset.x < -SWIPE_CLOSE_PX)
                sidebar.closeMobile();
        } });
    return (<div class={`bichat-layout relative flex h-full min-h-0 w-full flex-1 overflow-hidden ${props.className}`} data-mobile={sidebar.isMobile ? 'true' : undefined}>
      <SkipLink/>
      <Show when={!sidebar.isMobile}>{props.renderSidebar({})}</Show>
      <Show when={sidebar.isMobile && sidebar.isMobileOpen}>
        <HostPortal class="fixed inset-0" surface="drawer" label={t('BiChat.Sidebar.ChatSessions')} onEscape={sidebar.closeMobile}>
          <div class="bichat-backdrop fixed inset-0" style={{ 'z-index': 'var(--bichat-z-overlay, 30)' }} onClick={sidebar.closeMobile} aria-hidden="true"/>
          <div class="bichat-drawer fixed inset-y-0 left-0 w-64" {...swipe.handlers} style={{ 'z-index': 'var(--bichat-z-modal, 40)', 'max-width': '85vw', transform: `translateX(${swipe.offset()}px)`, 'touch-action': 'pan-y' }}>
            {props.renderSidebar({ onClose: sidebar.closeMobile })}
          </div>
        </HostPortal>
      </Show>
      <main id="main-content" tabIndex={-1} class="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden outline-none">
        <Show when={sidebar.isMobile}>
          <button type="button" onClick={sidebar.openMobile} class="bichat-icon-btn bichat-layout-menu" aria-label={menuLabel()} title={t('BiChat.Layout.OpenSidebar')}><List size={20}/><UnreadMark outcome={signals?.unreadAnywhere()} testId="bichat-menu-unread" corner/></button>
        </Show>
        <div class="flex min-h-0 min-w-0 flex-1">{props.children}</div>
      </main>
    </div>);
}
// Re-export useSidebarState for consumers who want custom layout control
export { useSidebarState, type UseSidebarStateReturn };
