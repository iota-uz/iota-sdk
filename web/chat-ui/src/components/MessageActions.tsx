import { createSignal, Show } from 'solid-js';
import { ArrowClockwise, PencilSimple } from '../icons';
import { MessageRole } from '../types';
import { CopyButton } from './CopyButton';
import { useTranslation } from '../hooks/useTranslation';
interface ActionableMessage {
    id: string;
    role: MessageRole;
    content: string;
}
interface MessageActionsProps {
    message: ActionableMessage;
    onCopy: (text: string) => Promise<void>;
    onRegenerate?: (messageId: string) => Promise<void>;
    onEdit?: (message: ActionableMessage) => void;
}
export function MessageActions(props: MessageActionsProps) {
    const { t } = useTranslation();
    const [regenerating, setRegenerating] = createSignal(false);
    const isUser = () => props.message.role === MessageRole.User;
    const regenerate = async () => {
        setRegenerating(true);
        try {
            await props.onRegenerate?.(props.message.id);
        }
        finally {
            setRegenerating(false);
        }
    };
    const regenerateLabel = () => t(regenerating() ? 'BiChat.Message.Regenerating' : 'BiChat.Message.Regenerate');
    return (<div class="bichat-actions">
      <CopyButton text={props.message.content} onCopy={props.onCopy}/>
      <Show when={!isUser() && props.onRegenerate}>
        <button type="button" onClick={() => void regenerate()} disabled={regenerating()} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={regenerateLabel()} title={regenerateLabel()}>
          <Show when={regenerating()} fallback={<ArrowClockwise size={15}/>}><span class="bichat-spinner"/></Show>
        </button>
      </Show>
      <Show when={isUser() && props.onEdit}>
        <button type="button" onClick={() => props.onEdit?.(props.message)} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.Message.EditMessage')} title={t('BiChat.Message.EditMessage')}><PencilSimple size={15}/></button>
      </Show>
    </div>);
}
export default MessageActions;
