import { createMemo, createSignal, createEffect, on, mergeProps, Show, type JSX } from 'solid-js';
/**
 * UserMessage Component (Layer 3 Composite)
 * Styled component with slot-based customization for user messages
 */
import { PencilSimple } from '../icons';
import { formatRelativeTime } from '../utils/dateFormatting';
import { CopyButton } from './CopyButton';
import { Timestamp } from './Timestamp';
import { renderSlot } from './slot';
import AttachmentGrid from './AttachmentGrid';
import ImageModal from './ImageModal';
import type { Attachment, ImageAttachment, UserTurn } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { UNKNOWN_INITIALS } from '../utils/initials';
/* -------------------------------------------------------------------------------------------------
 * Slot Props Types
 * -----------------------------------------------------------------------------------------------*/
export interface UserMessageAvatarSlotProps {
    /** Default initials */
    initials: string;
}
export interface UserMessageContentSlotProps {
    /** Message content text */
    content: string;
}
export interface UserMessageAttachmentsSlotProps {
    /** Message attachments */
    attachments: Attachment[];
    /** Handler to open image viewer */
    onView: (index: number) => void;
}
export interface UserMessageActionsSlotProps {
    /** Copy content to clipboard */
    onCopy: () => void;
    /** Edit message (if available) */
    onEdit?: () => void;
    /** Formatted timestamp */
    timestamp: string;
    /** Whether copy action is available */
    canCopy: boolean;
    /** Whether edit action is available */
    canEdit: boolean;
}
/* -------------------------------------------------------------------------------------------------
 * Component Types
 * -----------------------------------------------------------------------------------------------*/
export interface UserMessageSlots {
    /** Custom avatar renderer */
    avatar?: JSX.Element | ((props: UserMessageAvatarSlotProps) => JSX.Element);
    /** Custom content renderer */
    content?: JSX.Element | ((props: UserMessageContentSlotProps) => JSX.Element);
    /** Custom attachments renderer */
    attachments?: JSX.Element | ((props: UserMessageAttachmentsSlotProps) => JSX.Element);
    /** Custom actions renderer */
    actions?: JSX.Element | ((props: UserMessageActionsSlotProps) => JSX.Element);
}
export interface UserMessageClassNames {
    /** Root container */
    root?: string;
    /** Inner content wrapper */
    wrapper?: string;
    /** Avatar container */
    avatar?: string;
    /** Message bubble */
    bubble?: string;
    /** Content text */
    content?: string;
    /** Attachments container */
    attachments?: string;
    /** Actions container */
    actions?: string;
    /** Action button */
    actionButton?: string;
    /** Timestamp */
    timestamp?: string;
}
export interface UserMessageProps {
    /** User turn data */
    turn: UserTurn;
    /** Turn ID for edit operations */
    turnId?: string;
    /** User initials for avatar */
    initials?: string;
    /** Optional sender name for shared/group chats */
    authorName?: string;
    /** Slot overrides */
    slots?: UserMessageSlots;
    /** Class name overrides */
    classNames?: UserMessageClassNames;
    /** Copy handler */
    onCopy?: (content: string) => Promise<void> | void;
    /** Edit handler */
    onEdit?: (turnId: string, newContent: string) => void;
    /** Hide avatar */
    hideAvatar?: boolean;
    /** Hide actions */
    hideActions?: boolean;
    /** Hide timestamp */
    hideTimestamp?: boolean;
    /** Whether edit action should be available */
    allowEdit?: boolean;
}
const defaultClassNames: Required<UserMessageClassNames> = {
    root: 'group flex justify-end gap-3',
    wrapper: 'flex min-w-0 flex-1 flex-col items-end gap-1',
    avatar: 'bichat-avatar h-8 w-8 text-xs',
    bubble: 'bichat-bubble max-w-[min(100%,36rem)] min-w-0',
    content: 'whitespace-pre-wrap break-words bichat-body',
    attachments: 'bichat-user-files mb-1 max-w-[36rem]',
    actions: 'bichat-actions bichat-actions--quiet',
    actionButton: 'bichat-icon-btn bichat-icon-btn--sm',
    timestamp: 'mr-1 bichat-meta',
};
function mergeClassNames(defaults: Required<UserMessageClassNames>, overrides?: UserMessageClassNames): Required<UserMessageClassNames> {
    return { ...defaults, ...Object.fromEntries(Object.entries(overrides ?? {}).filter(([, value]) => value !== undefined)) };
}
const isImage = (attachment: Attachment) => attachment.mimeType.startsWith('image/');
function withPreview(attachment: Attachment): Attachment {
    if (!isImage(attachment) || attachment.preview)
        return attachment;
    const data = attachment.base64Data;
    const preview = data ? (data.startsWith('data:') ? data : `data:${attachment.mimeType};base64,${data}`) : attachment.url;
    return preview ? { ...attachment, preview } : attachment;
}
const EDIT_MAX_HEIGHT = 320;
function EditForm(props: { content: string; onSave: (content: string) => void; onCancel: () => void }) {
    const { t } = useTranslation();
    const [draft, setDraft] = createSignal(props.content);
    const canSave = () => draft().trim() !== '' && draft() !== props.content;
    const fit = (element: HTMLTextAreaElement) => {
        element.style.height = 'auto';
        element.style.height = `${Math.min(element.scrollHeight + 2, EDIT_MAX_HEIGHT)}px`;
    };
    const mount = (element: HTMLTextAreaElement) => queueMicrotask(() => {
        element.focus();
        element.setSelectionRange(element.value.length, element.value.length);
        fit(element);
    });
    const onKeyDown = (event: KeyboardEvent) => {
        if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            props.onCancel();
        }
        else if (event.key === 'Enter' && (event.metaKey || event.ctrlKey) && canSave()) {
            event.preventDefault();
            props.onSave(draft());
        }
    };
    return (<div class="w-full space-y-2">
      <textarea ref={mount} value={draft()} rows={2} onInput={event => { setDraft(event.currentTarget.value); fit(event.currentTarget); }} onKeyDown={onKeyDown} class="bichat-input block resize-none bichat-body" aria-label={t('BiChat.Message.EditMessage')}/>
      <div class="flex flex-wrap items-center justify-end gap-2">
        <span class="mr-auto bichat-meta">{t('BiChat.Message.EditHint')}</span>
        <button type="button" onClick={() => props.onCancel()} class="bichat-btn">{t('BiChat.Message.Cancel')}</button>
        <button type="button" onClick={() => props.onSave(draft())} disabled={!canSave()} class="bichat-btn bichat-btn--primary">{t('BiChat.Message.SaveAndSend')}</button>
      </div>
    </div>);
}
export function UserMessage(input: UserMessageProps) {
    const props = mergeProps({ initials: '', hideAvatar: false, hideActions: false, hideTimestamp: false, allowEdit: true } as const, input);
    const { t, locale } = useTranslation();
    const [selectedImage, setSelectedImage] = createSignal<number | null>(null);
    const [editing, setEditing] = createSignal(false);
    createEffect(on(() => props.turnId, () => setEditing(false), { defer: true }));
    const classes = createMemo(() => mergeClassNames(defaultClassNames, props.classNames));
    const attachments = createMemo(() => props.turn.attachments.map(withPreview));
    const images = createMemo(() => attachments().filter(attachment => isImage(attachment) && (attachment.preview || attachment.url)).map(attachment => ({ ...attachment, base64Data: attachment.base64Data || '', preview: attachment.preview || attachment.url || '' }) as ImageAttachment));
    const viewAttachment = (index: number) => {
        const target = attachments()[index];
        const imageIndex = images().findIndex(image => image.id === target?.id && image.filename === target?.filename);
        if (target && isImage(target) && imageIndex >= 0)
            setSelectedImage(imageIndex);
    };
    const canEdit = () => !!props.onEdit && !!props.turnId && props.allowEdit;
    const copy = () => props.onCopy ? props.onCopy(props.turn.content) : navigator.clipboard.writeText(props.turn.content);
    const save = (content: string) => {
        setEditing(false);
        props.onEdit?.(props.turnId!, content);
    };
    const currentImage = () => selectedImage() === null ? undefined : images()[selectedImage()!];
    const attachmentsSlotProps: UserMessageAttachmentsSlotProps = { get attachments() { return attachments(); }, onView: viewAttachment };
    const actionsSlotProps: UserMessageActionsSlotProps = {
        onCopy: () => void copy(),
        get onEdit() { return canEdit() ? () => setEditing(true) : undefined; },
        get timestamp() { return formatRelativeTime(props.turn.createdAt, t, locale); },
        get canCopy() { return !!props.turn.content; },
        get canEdit() { return canEdit(); },
    };
    return (<div class={classes().root}>
      <div class={classes().wrapper}>
        <Show when={props.authorName}><span id={`${props.turn.id}-author`} class="bichat-meta">{props.authorName}</span></Show>
        <Show when={attachments().length > 0}>
          <div class={classes().attachments}>{renderSlot(props.slots?.attachments, attachmentsSlotProps, () => <AttachmentGrid attachments={attachments()} readonly onView={viewAttachment}/>)}</div>
        </Show>
        <Show when={props.turn.content && editing()}><EditForm content={props.turn.content} onSave={save} onCancel={() => setEditing(false)}/></Show>
        <Show when={props.turn.content && !editing()}>
          <div class={classes().bubble} aria-describedby={props.authorName ? `${props.turn.id}-author` : undefined}>
            <div class={classes().content}>{renderSlot(props.slots?.content, { get content() { return props.turn.content; } }, () => <>{props.turn.content}</>)}</div>
          </div>
        </Show>
        <Show when={!props.hideActions && !editing()}>
          <div class={classes().actions}>
            {renderSlot(props.slots?.actions, actionsSlotProps, () => (<>
                <Show when={!props.hideTimestamp}><Timestamp date={props.turn.createdAt} class={classes().timestamp}/></Show>
                <Show when={props.turn.content}><CopyButton onCopy={copy}/></Show>
                <Show when={canEdit() && props.turn.content}>
                  <button type="button" onClick={() => setEditing(true)} class={classes().actionButton} aria-label={t('BiChat.Message.EditMessage')} title={t('BiChat.Message.EditMessage')}><PencilSimple size={15}/></button>
                </Show>
              </>))}
          </div>
        </Show>
      </div>
      <Show when={!props.hideAvatar}><div class={classes().avatar}>{renderSlot(props.slots?.avatar, { get initials() { return props.initials || UNKNOWN_INITIALS; } }, () => <>{props.initials || UNKNOWN_INITIALS}</>)}</div></Show>
      <Show when={currentImage()}>{image => (<ImageModal isOpen onClose={() => setSelectedImage(null)} attachment={image()} allAttachments={images()} currentIndex={selectedImage() ?? 0} onNavigate={direction => setSelectedImage(index => Math.min(images().length - 1, Math.max(0, (index ?? 0) + (direction === 'prev' ? -1 : 1))))}/>)}</Show>
    </div>);
}
export default UserMessage;
