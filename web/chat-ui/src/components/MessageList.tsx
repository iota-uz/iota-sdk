import { createEffect, createMemo, For, lazy, on, Show, Suspense, type JSX } from 'solid-js';
import { useChatSession, useChatMessaging } from '../context/ChatContext';
import type { ConversationTurn } from '../types';
import { TurnBubble } from './TurnBubble';
import { StreamError } from './StreamError';
import { TypingIndicator } from './TypingIndicator';
import { ActivityTrace } from './ActivityTrace';
import StreamingCursor from './StreamingCursor';
import ScrollToBottomButton from './ScrollToBottomButton';
import { DateSeparator } from './DateSeparator';
import { normalizeStreamingMarkdown } from '../utils/markdownStream';
import { useMessageListScroll } from '../hooks/useMessageListScroll';
import { useTranslation } from '../hooks/useTranslation';
import { isSameDay } from 'date-fns';
// Load the chunk eagerly so it is ready before streaming begins.
const markdownImport = import('./MarkdownRenderer');
const MarkdownRenderer = lazy(() => markdownImport.then((m) => ({ default: m.MarkdownRenderer })));
export function MessageListSkeleton() {
    const { t } = useTranslation();
    return (<div class="space-y-8" role="status" aria-label={t('BiChat.Loading')}>
      <div class="ml-auto h-10 w-3/5 max-w-sm bichat-skeleton"/>
      <div class="space-y-2.5">
        <div class="h-3.5 w-full bichat-skeleton"/>
        <div class="h-3.5 w-11/12 bichat-skeleton"/>
        <div class="h-3.5 w-3/5 bichat-skeleton"/>
      </div>
      <div class="ml-auto h-10 w-2/5 max-w-xs bichat-skeleton"/>
      <div class="space-y-2.5">
        <div class="h-3.5 w-10/12 bichat-skeleton"/>
        <div class="h-3.5 w-1/2 bichat-skeleton"/>
      </div>
    </div>);
}
interface MessageListProps {
    renderUserTurn?: (turn: ConversationTurn) => JSX.Element;
    renderAssistantTurn?: (turn: ConversationTurn) => JSX.Element;
    /** Host-owned workflow/artifact placed in the scrollable conversation history. */
    historyArtifactSlot?: JSX.Element;
    thinkingVerbs?: string[];
    readOnly?: boolean;
}
const sameIds = (a: string[], b: string[]) => a.length === b.length && a.every((id, index) => id === b[index]);
export function MessageList(props: MessageListProps) {
    const session = useChatSession();
    const messaging = useChatMessaging();
    const scroll = useMessageListScroll({
        get currentSessionId() { return session.currentSessionId; },
        get fetching() { return session.fetching; },
        get turnsLength() { return messaging.turns.length; },
        get streamingContent() { return messaging.streamingContent; },
    });
    const streamingMarkdown = createMemo(() => messaging.streamingContent ? normalizeStreamingMarkdown(messaging.streamingContent) : '');
    // A sent message and its error always belong in view, wherever the reader was.
    createEffect(on(() => [messaging.isStreaming, messaging.streamError] as const, ([streaming, error]) => {
        if (streaming || error)
            queueMicrotask(scroll.handleScrollToBottom);
    }, { defer: true }));
    // Rows are keyed by turn id: an update of one turn keeps the state (edit form, table sort) of the others.
    // `messaging` changes with every streamed token; the memo passes on only a new list.
    const turns = createMemo(() => messaging.turns);
    const ids = createMemo(() => turns().map(turn => turn.id), [], { equals: sameIds });
    const positions = createMemo(() => new Map(turns().map((turn, index) => [turn.id, index])));
    const Turn = (row: { id: string }) => {
        const index = () => positions().get(row.id) ?? 0;
        const turn = createMemo<ConversationTurn>(previous => positions().has(row.id) ? turns()[index()] : previous!);
        const isLast = () => index() === turns().length - 1;
        const startsDay = createMemo(() => {
            const previous = turns()[index() - 1];
            return previous ? !isSameDay(new Date(turn().createdAt), new Date(previous.createdAt)) : !isSameDay(new Date(turn().createdAt), new Date());
        });
        return (<>
          <Show when={startsDay()}><DateSeparator date={new Date(turn().createdAt)}/></Show>
          <TurnBubble turn={turn()} isLastTurn={isLast()} renderUserTurn={props.renderUserTurn} renderAssistantTurn={props.renderAssistantTurn} userTurnProps={{ allowEdit: !props.readOnly && isLast() && !messaging.loading && !messaging.isStreaming, showAuthorName: Boolean(session.session?.isGroup), hideAvatar: true }} assistantTurnProps={props.readOnly ? { allowRegenerate: false, allowSend: false } : undefined}/>
          <Show when={isLast() && messaging.streamError}>
            <div class="min-w-0" data-testid="bichat-turn-error">
              <StreamError error={messaging.streamError!} compact showProviderLink={session.debugMode} onRetry={messaging.streamErrorRetryable ? () => void messaging.retryLastMessage() : undefined} onDismiss={messaging.clearStreamError}/>
            </div>
          </Show>
        </>);
    };
    return (<div class="relative min-h-0 min-w-0 flex-1">
      <div ref={element => scroll.containerRef.current = element} data-testid="bichat-message-list" class="bichat-messages h-full overflow-y-auto overflow-x-hidden px-4 py-6">
        <div class="bichat-column min-w-0 space-y-6">
          <Show when={session.fetching && messaging.turns.length === 0}><MessageListSkeleton /></Show>
          <For each={ids()}>{id => <Turn id={id}/>}</For>
          <Show when={props.historyArtifactSlot}>{(slot) => <div class="min-w-0" data-bichat-history-artifact>{slot()}</div>}</Show>
          <Show when={messaging.isStreaming && messaging.streamingContent}>
            <div class="prose min-w-0">
              <Suspense fallback={<div class="whitespace-pre-wrap">{messaging.streamingContent}</div>}><MarkdownRenderer content={streamingMarkdown()} sendDisabled/></Suspense>
              <StreamingCursor />
            </div>
          </Show>
          <Show when={messaging.showActivityTrace}><ActivityTrace thinkingContent={messaging.thinkingContent} activeSteps={messaging.activeSteps}/></Show>
          <Show when={messaging.showTypingIndicator}><TypingIndicator verbs={props.thinkingVerbs}/></Show>
          <div ref={element => scroll.messagesEndRef.current = element}/>
        </div>
      </div>
      <ScrollToBottomButton show={scroll.showScrollButton} onClick={scroll.handleScrollToBottom} unreadCount={scroll.unreadCount}/>
    </div>);
}
