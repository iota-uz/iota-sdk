/** Compact cards for files attached to a message, with an optional remove action. */
import { For, Index, Show, createMemo, createSignal, mergeProps } from 'solid-js';
import { X } from '../icons';
import { useTranslation } from '../hooks/useTranslation';
import type { Attachment } from '../types';
import { formatFileSize, getFileVisual } from '../utils/fileUtils';
interface AttachmentGridProps {
    attachments: Attachment[];
    onRemove?: (index: number) => void;
    onView?: (index: number) => void;
    className?: string;
    readonly?: boolean;
    maxDisplay?: number;
    maxCapacity?: number;
    emptyMessage?: string;
    showCount?: boolean;
    /** Number of files being read now; each shows a placeholder card. */
    pendingCount?: number;
}
function imagePreview(attachment: Attachment): string {
    if (!attachment.mimeType.toLowerCase().startsWith('image/'))
        return '';
    if (attachment.preview)
        return attachment.preview;
    if (attachment.base64Data)
        return attachment.base64Data.startsWith('data:') ? attachment.base64Data : `data:${attachment.mimeType};base64,${attachment.base64Data}`;
    return attachment.url || '';
}
interface AttachmentCardProps {
    attachment: Attachment;
    onRemove?: () => void;
    onView?: () => void;
}
function AttachmentCard(props: AttachmentCardProps) {
    const { t, locale } = useTranslation();
    const [failed, setFailed] = createSignal(false);
    const preview = createMemo(() => imagePreview(props.attachment));
    const showImage = () => preview() !== '' && !failed();
    const visual = createMemo(() => getFileVisual(props.attachment.mimeType, props.attachment.filename));
    // A long name is cut before its extension, which says what the file is.
    const name = createMemo(() => /^(.+?)(\.[^.\s]{1,5})?$/.exec(props.attachment.filename)?.slice(1) ?? [props.attachment.filename]);
    const thumbnail = () => (<Show when={showImage()} fallback={<span class={`${visual().bgColor} ${visual().iconColor} flex h-9 w-9 items-center justify-center rounded-md`}>{visual().icon({ size: 18 })}</span>}>
      <img src={preview()} alt="" onError={() => setFailed(true)} class="bichat-fill h-9 w-9 rounded-md object-cover"/>
    </Show>);
    return (<li class="bichat-file" style={{ 'padding-right': props.onRemove ? undefined : '0.75rem' }}>
      <Show when={showImage() && props.onView} fallback={<span class="shrink-0">{thumbnail()}</span>}>
        <button type="button" onClick={() => props.onView?.()} class="shrink-0 cursor-zoom-in rounded-md" aria-label={t('BiChat.Attachment.View', { name: props.attachment.filename })} title={t('BiChat.Attachment.View', { name: props.attachment.filename })}>{thumbnail()}</button>
      </Show>
      <span class="min-w-0 flex-1">
        <span class="bichat-label bichat-text flex" title={props.attachment.filename}><span class="truncate">{name()[0]}</span><span class="shrink-0">{name()[1]}</span></span>
        <Show when={props.attachment.sizeBytes > 0}><span class="bichat-meta block">{formatFileSize(props.attachment.sizeBytes, locale)}</span></Show>
      </span>
      <Show when={props.onRemove}>
        <button type="button" onClick={() => props.onRemove?.()} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.Attachment.RemoveNamed', { name: props.attachment.filename })} title={t('BiChat.Attachment.Remove')}><X size={14}/></button>
      </Show>
    </li>);
}
function PendingCard() {
    return (<li class="bichat-file" aria-hidden="true">
      <span class="bichat-skeleton h-9 w-9 shrink-0"/>
      <span class="flex-1 space-y-1.5"><span class="bichat-skeleton block h-3 w-28"/><span class="bichat-skeleton block h-2.5 w-14"/></span>
    </li>);
}
function AttachmentGrid(input: AttachmentGridProps) {
    const props = mergeProps({ className: '', readonly: false, maxCapacity: 10, showCount: false, pendingCount: 0 }, input);
    const { t } = useTranslation();
    const shown = createMemo(() => props.maxDisplay ? props.attachments.slice(0, props.maxDisplay) : props.attachments);
    const hidden = () => props.attachments.length - shown().length;
    const editable = () => !props.readonly && Boolean(props.onRemove);
    const hasContent = () => shown().length > 0 || props.pendingCount > 0;
    return (<Show when={hasContent()} fallback={<Show when={props.showCount}><p class="bichat-meta py-4 text-center">{props.emptyMessage ?? t('BiChat.Attachment.Empty')}</p></Show>}>
      <div class={props.className} aria-busy={props.pendingCount > 0}>
        <Show when={props.showCount}><p class="bichat-meta mb-1.5">{t('BiChat.Attachment.Count', { count: props.attachments.length })}</p></Show>
        <ul class="m-0 flex list-none flex-wrap gap-2 p-0">
          <For each={shown()}>{(attachment, index) => (<AttachmentCard attachment={attachment} onRemove={editable() ? () => props.onRemove?.(index()) : undefined} onView={props.onView ? () => props.onView?.(index()) : undefined}/>)}</For>
          <Index each={Array.from({ length: props.pendingCount })}>{() => <PendingCard/>}</Index>
        </ul>
        <Show when={hidden() > 0}><p class="bichat-meta mt-1.5">{t('BiChat.Attachment.More', { count: hidden() })}</p></Show>
        <Show when={editable() && props.attachments.length >= props.maxCapacity}><p class="bichat-meta mt-1.5">{t('BiChat.Attachment.ErrorCount', { max: props.maxCapacity })}</p></Show>
      </div>
    </Show>);
}
export { AttachmentGrid };
export default AttachmentGrid;
