import { createMemo, mergeProps, Show, type JSX } from 'solid-js';
/**
 * TurnBubble component (Layer 4 - Backward Compatible)
 * Container for a conversation turn (user message + assistant response)
 *
 * Renders both the user's message and the assistant's response in a single
 * visual grouping. If the assistant hasn't responded yet, only shows user message.
 *
 * For primitive-level control, use Turn from '@eai/chat-ui/primitives'
 */
import type { ConversationTurn } from '../types';
import { UserTurnView, type UserTurnViewProps } from './UserTurnView';
import { AssistantTurnView, type AssistantTurnViewProps } from './AssistantTurnView';
import type { UserMessageSlots, UserMessageClassNames } from './UserMessage';
import type { AssistantMessageSlots, AssistantMessageClassNames } from './AssistantMessage';
export interface TurnBubbleClassNames {
    /** Root container */
    root?: string;
    /** User turn wrapper */
    userTurn?: string;
    /** Assistant turn wrapper */
    assistantTurn?: string;
}
export interface TurnBubbleProps {
    /** The conversation turn containing user and optional assistant content */
    turn: ConversationTurn;
    /** When true, this turn is the last in the list (e.g. Regenerate shows only on last assistant message) */
    isLastTurn?: boolean;
    /** Custom render function for user turn (full control) */
    renderUserTurn?: (turn: ConversationTurn) => JSX.Element;
    /** Custom render function for assistant turn (full control) */
    renderAssistantTurn?: (turn: ConversationTurn) => JSX.Element;
    /** Props passed to UserTurnView (when not using custom renderer) */
    userTurnProps?: Omit<UserTurnViewProps, 'turn'>;
    /** Props passed to AssistantTurnView (when not using custom renderer) */
    assistantTurnProps?: Omit<AssistantTurnViewProps, 'turn'>;
    /** Slots for user message customization */
    userMessageSlots?: UserMessageSlots;
    /** Slots for assistant message customization */
    assistantMessageSlots?: AssistantMessageSlots;
    /** Class names for user message */
    userMessageClassNames?: UserMessageClassNames;
    /** Class names for assistant message */
    assistantMessageClassNames?: AssistantMessageClassNames;
    /** Class names for turn bubble container */
    classNames?: TurnBubbleClassNames;
    /** Whether assistant response is streaming */
    isStreaming?: boolean;
}
const defaultClassNames: Required<TurnBubbleClassNames> = {
    root: 'min-w-0 space-y-6',
    userTurn: '',
    assistantTurn: '',
};
export function TurnBubble(input: TurnBubbleProps) {
    const props = mergeProps({ isLastTurn: false, isStreaming: false } as const, input);
    const classes = createMemo(() => ({
        root: props.classNames?.root ?? defaultClassNames.root,
        userTurn: props.classNames?.userTurn ?? defaultClassNames.userTurn,
        assistantTurn: props.classNames?.assistantTurn ?? defaultClassNames.assistantTurn,
    }));
    const isSummary = () => !(props.turn.userTurn?.content ?? '').trim() && !props.turn.userTurn?.attachments?.length && props.turn.assistantTurn?.role === 'system';
    return (<div class={classes().root} data-turn-id={props.turn.id}>
      <Show when={!isSummary()}>
        <div class={classes().userTurn}>
          <Show when={props.renderUserTurn} fallback={<UserTurnView turn={props.turn} slots={props.userMessageSlots} classNames={props.userMessageClassNames} {...props.userTurnProps}/>}>{props.renderUserTurn!(props.turn)}</Show>
        </div>
      </Show>
      <Show when={props.turn.assistantTurn}>
        <div class={classes().assistantTurn}>
          <Show when={props.renderAssistantTurn} fallback={<AssistantTurnView turn={props.turn} isLastTurn={props.isLastTurn} isStreaming={props.isStreaming} slots={props.assistantMessageSlots} classNames={props.assistantMessageClassNames} {...props.assistantTurnProps}/>}>{props.renderAssistantTurn!(props.turn)}</Show>
        </div>
      </Show>
    </div>);
}
export default TurnBubble;
