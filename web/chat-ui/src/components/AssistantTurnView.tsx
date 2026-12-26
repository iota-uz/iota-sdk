/** The assistant's answer of a turn, wired to the chat's actions. */
import { Show, mergeProps } from 'solid-js';
import { useChatSession, useChatMessaging } from '../context/ChatContext';
import { useIotaContext } from '../context/IotaContext';
import type { ConversationTurn } from '../types';
import { AssistantMessage, type AssistantMessageSlots, type AssistantMessageClassNames } from './AssistantMessage';
import { SystemMessage } from './SystemMessage';
export interface AssistantTurnViewProps {
    /** The conversation turn containing the assistant response */
    turn: ConversationTurn;
    /** When true, this is the last turn in the list (Regenerate button shown only on last assistant message) */
    isLastTurn?: boolean;
    /** Whether the response is currently being streamed */
    isStreaming?: boolean;
    /** Slot overrides for customization */
    slots?: AssistantMessageSlots;
    /** Class name overrides */
    classNames?: AssistantMessageClassNames;
    /** Hide avatar */
    hideAvatar?: boolean;
    /** Hide actions */
    hideActions?: boolean;
    /** Hide timestamp */
    hideTimestamp?: boolean;
    /** Whether regenerate action should be available */
    allowRegenerate?: boolean;
}
export function AssistantTurnView(input: AssistantTurnViewProps) {
    const props = mergeProps({ isLastTurn: false, isStreaming: false, allowRegenerate: true }, input);
    const session = useChatSession();
    const messaging = useChatMessaging();
    const iota = useIotaContext();
    const models = () => {
        const available = iota.extensions?.llm?.models ?? [];
        return props.allowRegenerate && available.length > 1 ? available.map(({ id, label }) => ({ id, label })) : undefined;
    };
    return (<Show when={props.turn.assistantTurn}>{(turn) => (<Show when={turn().role === 'system'} fallback={<AssistantMessage turn={turn()} turnId={props.turn.id} isLastTurn={props.isLastTurn} isStreaming={props.isStreaming} pendingQuestion={messaging.pendingQuestion} slots={props.slots} classNames={props.classNames} onCopy={messaging.handleCopy} onRegenerate={props.allowRegenerate ? messaging.handleRegenerate : undefined} regenerateModels={models()} onSendMessage={messaging.sendMessage} sendDisabled={messaging.loading || props.isStreaming} hideAvatar={props.hideAvatar} hideActions={props.hideActions} hideTimestamp={props.hideTimestamp} showDebug={session.debugMode}/>}>
        <SystemMessage content={turn().content} createdAt={turn().createdAt} onCopy={messaging.handleCopy} hideActions={props.hideActions} hideTimestamp={props.hideTimestamp}/>
      </Show>)}</Show>);
}
export default AssistantTurnView;
