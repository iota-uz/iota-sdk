import { createEffect, createSignal, on, onCleanup, onMount } from 'solid-js';
import { useKeyboardShortcuts } from './useKeyboardShortcuts';
/** Distance from the end that still counts as "reading the latest message". */
const PINNED_PX = 40;
const BUTTON_PX = 160;
export interface MessageListScrollOptions {
    /** Current session id. A change opens the new session at its end. */
    currentSessionId: string | undefined;
    /** True while session data is loading. */
    fetching: boolean;
    /** Number of conversation turns. */
    turnsLength: number;
    /** Current streaming content. */
    streamingContent: string;
}
export interface MessageListScrollReturn {
    containerRef: {
        current: HTMLDivElement | null;
    };
    messagesEndRef: {
        current: HTMLDivElement | null;
    };
    showScrollButton: boolean;
    unreadCount: number;
    handleScrollToBottom: () => void;
}
/**
 * Keeps the thread at its end while the reader is there, and leaves it alone once they scroll up.
 * The content is observed instead of the data, so late charts, tables and images stay in view too.
 */
export function useMessageListScroll(options: MessageListScrollOptions): MessageListScrollReturn {
    const containerRef: MessageListScrollReturn['containerRef'] = { current: null };
    const messagesEndRef: MessageListScrollReturn['messagesEndRef'] = { current: null };
    const [showScrollButton, setShowScrollButton] = createSignal(false);
    const [unreadCount, setUnreadCount] = createSignal(0);
    let pinned = true;
    let lastTop = 0;
    let lastHeight = 0;
    const toEnd = (behavior: ScrollBehavior = 'auto') => containerRef.current?.scrollTo?.({ top: containerRef.current.scrollHeight, behavior });
    const pin = (behavior?: ScrollBehavior) => {
        pinned = true;
        setUnreadCount(0);
        setShowScrollButton(false);
        toEnd(behavior);
    };
    onMount(() => {
        const container = containerRef.current;
        if (!container)
            return;
        const onScroll = () => {
            const { scrollTop, scrollHeight, clientHeight } = container;
            const distance = scrollHeight - scrollTop - clientHeight;
            // Growing content moves the end, not the reader. Only a scroll towards the start unpins.
            if (distance <= PINNED_PX)
                pinned = true;
            else if (scrollTop < lastTop - 1 && scrollHeight >= lastHeight)
                pinned = false;
            lastTop = scrollTop;
            lastHeight = scrollHeight;
            setShowScrollButton(!pinned && distance > BUTTON_PX);
            if (pinned)
                setUnreadCount(0);
        };
        container.addEventListener('scroll', onScroll, { passive: true });
        onCleanup(() => container.removeEventListener('scroll', onScroll));
        const content = container.firstElementChild;
        if (typeof ResizeObserver === 'undefined' || !content)
            return;
        const observer = new ResizeObserver(() => { if (pinned) toEnd(); });
        observer.observe(content);
        observer.observe(container);
        onCleanup(() => observer.disconnect());
    });
    createEffect(on(() => options.currentSessionId, () => pin(), { defer: true }));
    createEffect(on(() => options.turnsLength, (length, previous = 0) => {
        if (length <= previous)
            return;
        if (pinned)
            toEnd();
        else
            setUnreadCount(count => count + length - previous);
    }));
    const handleScrollToBottom = () => pin('smooth');
    useKeyboardShortcuts([{ key: 'End', callback: handleScrollToBottom, description: 'Scroll to bottom' }]);
    return {
        containerRef, messagesEndRef, handleScrollToBottom,
        get showScrollButton() { return showScrollButton(); },
        get unreadCount() { return unreadCount(); },
    };
}
