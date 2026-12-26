/** Messages that will be sent, in order, after the current answer. */
import { For, Show, createSignal } from 'solid-js';
import { PencilSimple, X } from '../icons';
import type { QueuedMessage } from '../types';
import { useTranslation } from '../hooks/useTranslation';
interface MessageQueueListProps {
    queue: QueuedMessage[];
    onRemove: (index: number) => void;
    onUpdate: (index: number, content: string) => void;
}
export function MessageQueueList(props: MessageQueueListProps) {
    const { t } = useTranslation();
    // The message itself, not its place: the queue moves up when an answer ends during an edit.
    const [editing, setEditing] = createSignal<QueuedMessage | null>(null);
    const [draft, setDraft] = createSignal('');
    const save = () => {
        const index = props.queue.indexOf(editing()!);
        if (index >= 0 && draft().trim())
            props.onUpdate(index, draft().trim());
        setEditing(null);
    };
    const onKeyDown = (event: KeyboardEvent) => {
        if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) {
            event.preventDefault();
            save();
        }
        else if (event.key === 'Escape') {
            event.stopPropagation();
            setEditing(null);
        }
    };
    return (<Show when={props.queue.length > 0}>
      <section class="mb-2" aria-label={t('BiChat.Input.QueueTitle')}>
        <h2 class="bichat-section-label m-0 mb-1 px-1">{t('BiChat.Input.QueueTitle')}</h2>
        <ol class="bichat-card m-0 list-none p-0">
          <For each={props.queue}>{(item, index) => (<li class="bichat-line-subtle flex items-start gap-1 py-1.5 pl-3 pr-1.5" classList={{ 'border-t': index() > 0 }}>
              <Show when={editing() === item} fallback={<>
                  <p class="bichat-label bichat-text m-0 min-w-0 flex-1 truncate py-1" title={item.content}>
                    {item.content}
                    <Show when={item.attachments.length > 0}><span class="bichat-text-3"> · {t('BiChat.Attachment.Count', { count: item.attachments.length })}</span></Show>
                  </p>
                  <button type="button" class="bichat-icon-btn bichat-icon-btn--sm" onClick={() => { setDraft(item.content); setEditing(item); }} aria-label={t('BiChat.Input.EditQueueItem')} title={t('BiChat.Input.EditQueueItem')}><PencilSimple size={15}/></button>
                  <button type="button" class="bichat-icon-btn bichat-icon-btn--sm" onClick={() => { setEditing(null); props.onRemove(index()); }} aria-label={t('BiChat.Input.RemoveQueueItem')} title={t('BiChat.Input.RemoveQueueItem')}><X size={15}/></button>
                </>}>
                <div class="min-w-0 flex-1 space-y-2 py-1">
                  <textarea ref={(node) => requestAnimationFrame(() => { node.focus(); node.setSelectionRange(node.value.length, node.value.length); })} class="bichat-input w-full resize-none" rows={2} value={draft()} onInput={(event) => setDraft(event.currentTarget.value)} onKeyDown={onKeyDown} aria-label={t('BiChat.Input.EditQueueItem')}/>
                  <div class="flex justify-end gap-2">
                    <button type="button" class="bichat-btn bichat-btn--quiet" onClick={() => setEditing(null)}>{t('BiChat.Message.Cancel')}</button>
                    <button type="button" class="bichat-btn bichat-btn--secondary" onClick={save} disabled={!draft().trim()}>{t('BiChat.Message.Save')}</button>
                  </div>
                </div>
              </Show>
            </li>)}</For>
        </ol>
      </section>
    </Show>);
}
