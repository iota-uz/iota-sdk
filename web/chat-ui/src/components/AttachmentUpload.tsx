/** File picker button that reads the chosen files into chat attachments. */
import { Show, createSignal, mergeProps } from 'solid-js';
import { Paperclip } from '../icons';
import type { Attachment } from '../types';
import { ATTACHMENT_ACCEPT_ATTRIBUTE, attachmentErrorText, convertToBase64, createDataUrl, isImageMimeType, validateAttachmentFile, validateFileCount } from '../utils/fileUtils';
import { useToast } from '../hooks/useToast';
import { useTranslation } from '../hooks/useTranslation';
import { ToastContainer } from './ToastContainer';
interface AttachmentUploadProps {
    /** Callback fired when files are successfully converted and validated */
    onAttachmentsSelected: (attachments: Attachment[]) => void;
    /** Maximum number of attachments allowed (default: 10) */
    maxAttachments?: number;
    /** Maximum file size in bytes (default: 20 MB) */
    maxSizeBytes?: number;
    /** Whether the component is disabled */
    disabled?: boolean;
}
export default function AttachmentUpload(input: AttachmentUploadProps) {
    const props = mergeProps({ maxAttachments: 10, maxSizeBytes: 20 * 1024 * 1024 }, input);
    const { t } = useTranslation();
    const toast = useToast();
    const [busy, setBusy] = createSignal(false);
    let fileInput!: HTMLInputElement;
    const read = async (file: File): Promise<Attachment> => {
        validateAttachmentFile(file, props.maxSizeBytes);
        const base64Data = await convertToBase64(file);
        return {
            clientKey: crypto.randomUUID(), filename: file.name, mimeType: file.type, sizeBytes: file.size, base64Data,
            preview: isImageMimeType(file.type) ? createDataUrl(base64Data, file.type) : undefined,
        };
    };
    const onFiles = async (files: File[]) => {
        if (files.length === 0)
            return;
        setBusy(true);
        try {
            validateFileCount(0, files.length, props.maxAttachments);
            const results = await Promise.allSettled(files.map(read));
            results.forEach((result) => { if (result.status === 'rejected') toast.error(attachmentErrorText(result.reason, t)); });
            const attachments = results.flatMap((result) => result.status === 'fulfilled' ? [result.value] : []);
            if (attachments.length > 0)
                props.onAttachmentsSelected(attachments);
        }
        catch (reason) {
            toast.error(attachmentErrorText(reason, t));
        }
        finally {
            setBusy(false);
        }
    };
    return (<>
      <input ref={fileInput} type="file" multiple accept={ATTACHMENT_ACCEPT_ATTRIBUTE} onChange={(event) => { const files = Array.from(event.currentTarget.files ?? []); event.currentTarget.value = ''; void onFiles(files); }} disabled={props.disabled || busy()} class="hidden" aria-label={t('BiChat.Attachment.SelectFiles')}/>
      <button type="button" onClick={() => fileInput.click()} disabled={props.disabled || busy()} class="bichat-icon-btn" aria-label={t('BiChat.Attachment.SelectFiles')} title={t('BiChat.Attachment.SelectFiles')} aria-busy={busy()}>
        <Show when={busy()} fallback={<Paperclip size={18}/>}><span class="bichat-spinner"/></Show>
      </button>
      <ToastContainer toasts={toast.toasts} onDismiss={toast.dismiss}/>
    </>);
}
