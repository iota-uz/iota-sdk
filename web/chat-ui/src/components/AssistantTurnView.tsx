/** The assistant's answer of a turn, wired to the chat's actions. */
import { Show, mergeProps } from 'solid-js';
import { useChatSession, useChatMessaging } from '../context/ChatContext';
import { useIotaContext } from '../context/IotaContext';
import type { ConversationTurn } from '../types';
import { isOpenQuestionStatus } from '../machine/hitlLifecycle';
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
    /** Whether tables may send questions. A chat opened for reading has nowhere to send them. */
    allowSend?: boolean;
}
export function AssistantTurnView(input: AssistantTurnViewProps) {
    const props = mergeProps({ isLastTurn: false, isStreaming: false, allowRegenerate: true, allowSend: true }, input);
    const session = useChatSession();
    const messaging = useChatMessaging();
    const iota = useIotaContext();
    const models = () => {
        const available = iota.extensions?.llm?.models ?? [];
        return props.allowRegenerate && available.length > 1 ? available.map(({ id, label }) => ({ id, label })) : undefined;
    };
    // An answer in another tab, or a question waiting for the reader, holds new questions back as well.
    const sendDisabled = () => messaging.loading || props.isStreaming || messaging.generationInProgress || isOpenQuestionStatus(messaging.pendingQuestion?.status);
    return (<Show when={props.turn.assistantTurn}>{(turn) => (<Show when={turn().role === 'system'} fallback={<AssistantMessage turn={turn()} turnId={props.turn.id} isLastTurn={props.isLastTurn} isStreaming={props.isStreaming} pendingQuestion={messaging.pendingQuestion} slots={props.slots} classNames={props.classNames} onRegenerate={props.allowRegenerate ? messaging.handleRegenerate : undefined} regenerateModels={models()} onSendMessage={props.allowSend ? messaging.sendMessage : undefined} sendDisabled={sendDisabled()} hideAvatar={props.hideAvatar} hideActions={props.hideActions} hideTimestamp={props.hideTimestamp} showDebug={session.debugMode}/>}>
        <SystemMessage content={turn().content} createdAt={turn().createdAt} hideActions={props.hideActions} hideTimestamp={props.hideTimestamp}/>
      </Show>)}</Show>);
}
export default AssistantTurnView;
