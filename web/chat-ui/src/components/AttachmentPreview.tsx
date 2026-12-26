/** Thumbnail of one image attachment with its name and size. */
import { Show, createEffect, createMemo, createSignal, on } from 'solid-js';
import { X } from '../icons';
import type { ImageAttachment } from '../types';
import { formatFileSize, createDataUrl } from '../utils/fileUtils';
import { useTranslation } from '../hooks/useTranslation';
interface AttachmentPreviewProps {
    /** The attachment to display */
    attachment: ImageAttachment;
    /** Optional callback when remove button is clicked */
    onRemove?: () => void;
    /** Optional callback when thumbnail is clicked (for enlargement) */
    onClick?: () => void;
    /** If true, hide remove button and disable click interactions */
    readonly?: boolean;
}
export default function AttachmentPreview(props: AttachmentPreviewProps) {
    const { t, locale } = useTranslation();
    const [state, setState] = createSignal<'loading' | 'ready' | 'failed'>('loading');
    const url = createMemo(() => props.attachment.preview || createDataUrl(props.attachment.base64Data, props.attachment.mimeType));
    createEffect(on(url, () => setState('loading'), { defer: true }));
    const image = () => (<span class="bichat-fill relative block aspect-square overflow-hidden rounded-md">
      <Show when={state() === 'loading'}><span class="bichat-skeleton absolute inset-0"/></Show>
      <Show when={state() !== 'failed'} fallback={<span class="bichat-meta flex h-full items-center justify-center px-2 text-center">{t('BiChat.Attachment.PreviewUnavailable')}</span>}>
        <img src={url()} alt={props.attachment.filename} class="h-full w-full object-cover" onLoad={() => setState('ready')} onError={() => setState('failed')}/>
      </Show>
    </span>);
    return (<div class="bichat-card relative w-40 max-w-full p-2">
      <Show when={props.onClick && !props.readonly} fallback={image()}>
        <button type="button" onClick={() => props.onClick?.()} class="block w-full cursor-zoom-in rounded-md" aria-label={t('BiChat.Attachment.View', { name: props.attachment.filename })}>{image()}</button>
      </Show>
      <p class="bichat-label bichat-text m-0 mt-1.5 truncate" title={props.attachment.filename}>{props.attachment.filename}</p>
      <p class="bichat-meta m-0">{formatFileSize(props.attachment.sizeBytes, locale)}</p>
      <Show when={props.onRemove && !props.readonly}>
        <button type="button" onClick={() => props.onRemove?.()} class="bichat-icon-btn bichat-icon-btn--sm bichat-card absolute right-3 top-3" aria-label={t('BiChat.Attachment.RemoveNamed', { name: props.attachment.filename })} title={t('BiChat.Attachment.Remove')}><X size={14}/></button>
      </Show>
    </div>);
}
