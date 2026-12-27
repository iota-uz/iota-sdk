/** Message composer: text, file attachments, slash commands, the message queue and reasoning effort. */
import { For, Show, createEffect, createMemo, createSignal, createUniqueId, mergeProps, on, onCleanup, onMount } from 'solid-js';
import { Paperclip, PaperPlaneRight, Stop, X } from '../icons';
import AttachmentGrid from './AttachmentGrid';
import { MessageQueueList } from './MessageQueueList';
import ImageModal from './ImageModal';
import { DebugStatsPanel } from './composer/DebugStatsPanel';
import { ReasoningEffortSelector } from './composer/ReasoningEffortSelector';
import { ATTACHMENT_ACCEPT_ATTRIBUTE, attachmentErrorText, convertToBase64, createDataUrl, isImageMimeType, validateAttachmentFile, validateFileCount } from '../utils/fileUtils';
import type { Attachment, DebugLimits, ImageAttachment, QueuedMessage, SessionDebugUsage } from '../types';
import { useTranslation } from '../hooks/useTranslation';
export interface MessageInputRef {
    focus: () => void;
    clear: () => void;
}
export interface MessageInputProps {
    message: string;
    loading: boolean;
    isStreaming?: boolean;
    fetching?: boolean;
    disabled?: boolean;
    commandError?: string | null;
    debugMode?: boolean;
    debugSessionUsage?: SessionDebugUsage;
    debugLimits?: DebugLimits | null;
    /** Offers the debug command. */
    debugAllowed?: boolean;
    messageQueue?: QueuedMessage[];
    onClearCommandError?: () => void;
    onMessageChange: (value: string) => void;
    onSubmit: (e: Event, attachments: Attachment[]) => void;
    onCancelStreaming?: () => void;
    onUnqueue?: () => {
        content: string;
        attachments: Attachment[];
    } | null;
    onRemoveQueueItem?: (index: number) => void;
    onUpdateQueueItem?: (index: number, content: string) => void;
    placeholder?: string;
    maxFiles?: number;
    maxFileSize?: number;
    containerClassName?: string;
    formClassName?: string;
    reasoningEffortOptions?: string[];
    reasoningEffort?: string;
    onReasoningEffortChange?: (effort: string) => void;
}
const MAX_FILES_DEFAULT = 10;
const MAX_FILE_SIZE_DEFAULT = 20 * 1024 * 1024;
const MAX_INPUT_HEIGHT = 208;
const SLASH_COMMANDS = [
    { name: '/compact', titleKey: 'BiChat.Slash.CompactTitle', descriptionKey: 'BiChat.Slash.CompactDescription' },
    { name: '/clear', titleKey: 'BiChat.Slash.ClearTitle', descriptionKey: 'BiChat.Slash.ClearDescription' },
    { name: '/debug', titleKey: 'BiChat.Slash.DebugTitle', descriptionKey: 'BiChat.Slash.DebugDescription' },
];
const isTouch = () => typeof window !== 'undefined' && Boolean(window.matchMedia?.('(pointer: coarse)').matches);
const carriesFiles = (event: DragEvent) => Array.from(event.dataTransfer?.types ?? []).includes('Files');
const isViewableImage = (attachment: Attachment): attachment is ImageAttachment => isImageMimeType(attachment.mimeType) && Boolean(attachment.base64Data && attachment.preview);
export function MessageInput(input: MessageInputProps & {
    ref?: (handle: MessageInputRef | undefined) => void;
}) {
    const props = mergeProps({ maxFiles: MAX_FILES_DEFAULT, maxFileSize: MAX_FILE_SIZE_DEFAULT }, input);
    const { t } = useTranslation();
    const listId = createUniqueId();
    const [attachments, setAttachments] = createSignal<Attachment[]>([]);
    const [pendingFiles, setPendingFiles] = createSignal(0);
    const [dragDepth, setDragDepth] = createSignal(0);
    const [error, setError] = createSignal<string | null>(null);
    const [focused, setFocused] = createSignal(false);
    const [commandsDismissed, setCommandsDismissed] = createSignal(false);
    const [activeCommand, setActiveCommand] = createSignal(0);
    const [viewing, setViewing] = createSignal<number | null>(null);
    let textarea!: HTMLTextAreaElement;
    let fileInput!: HTMLInputElement;
    let form!: HTMLFormElement;
    let container!: HTMLDivElement;
    let composing = false;

    const queue = () => props.messageQueue ?? [];
    const hasText = () => props.message.trim() !== '';
    // Files alone are not a question. The button stays live and says what is missing.
    const needsText = () => !hasText() && attachments().length > 0;
    const canSubmit = () => !props.disabled && (hasText() || needsText()) && pendingFiles() === 0;
    const showStop = () => Boolean(props.isStreaming && props.onCancelStreaming);
    const dragging = () => dragDepth() > 0;
    const errorText = () => error() ?? (props.commandError ? t(props.commandError) : '');
    const clearError = () => {
        setError(null);
        if (props.commandError)
            props.onClearCommandError?.();
    };

    // --- Slash commands ---
    // Text after the name is not a choice from the list any more: it goes to the check of the command.
    const isSlash = () => /^\s*\/\S*\s*$/.test(props.message);
    const query = createMemo(() => props.message.trimStart().slice(1).split(/\s+/)[0]?.toLowerCase() ?? '');
    const commands = createMemo(() => SLASH_COMMANDS.filter((command) => (command.name !== '/debug' || props.debugAllowed)
        && (command.name.slice(1).startsWith(query()) || t(command.titleKey).toLowerCase().split(/\s+/).some((word) => word.startsWith(query())))));
    const commandsOpen = () => isSlash() && !commandsDismissed() && !props.loading && !props.disabled;
    createEffect(on(query, () => setActiveCommand(0)));
    createEffect(on(() => props.message, () => setCommandsDismissed(false), { defer: true }));
    const runCommand = (name: string) => {
        props.onMessageChange(name);
        setCommandsDismissed(true);
        requestAnimationFrame(() => form?.requestSubmit());
    };

    // --- Text field ---
    const resize = () => {
        if (!textarea)
            return;
        textarea.style.height = 'auto';
        textarea.style.height = `${Math.min(textarea.scrollHeight, MAX_INPUT_HEIGHT)}px`;
        textarea.style.overflowY = textarea.scrollHeight > MAX_INPUT_HEIGHT ? 'auto' : 'hidden';
    };
    createEffect(on(() => [props.message, props.placeholder], () => queueMicrotask(resize)));
    onMount(() => {
        if (typeof ResizeObserver === 'undefined')
            return;
        let width = 0;
        const observer = new ResizeObserver(([entry]) => {
            if (entry.contentRect.width !== width) {
                width = entry.contentRect.width;
                resize();
            }
        });
        observer.observe(container);
        onCleanup(() => observer.disconnect());
    });
    let autoFocused = false;
    createEffect(() => {
        if (autoFocused || props.loading || props.disabled || props.fetching)
            return;
        autoFocused = true;
        const frame = requestAnimationFrame(() => {
            // On a phone, focus would open the keyboard over the conversation.
            const active = document.activeElement;
            if (!isTouch() && !(active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement))
                textarea?.focus();
        });
        onCleanup(() => cancelAnimationFrame(frame));
    });
    props.ref?.({
        focus: () => textarea?.focus(),
        clear: () => {
            props.onMessageChange('');
            setAttachments([]);
            setError(null);
        },
    });
    onCleanup(() => props.ref?.(undefined));

    // --- Files ---
    const addFiles = async (files: File[]) => {
        if (files.length === 0 || props.disabled)
            return;
        setError(null);
        try {
            validateFileCount(attachments().length + pendingFiles(), files.length, props.maxFiles);
            files.forEach((file) => validateAttachmentFile(file, props.maxFileSize));
        }
        catch (reason) {
            setError(attachmentErrorText(reason, t));
            return;
        }
        setPendingFiles((count) => count + files.length);
        try {
            const contents = await Promise.all(files.map(convertToBase64));
            setAttachments((current) => [...current, ...files.map((file, index): Attachment => ({
                    clientKey: crypto.randomUUID(),
                    filename: file.name,
                    mimeType: file.type,
                    sizeBytes: file.size,
                    base64Data: contents[index],
                    preview: isImageMimeType(file.type) ? createDataUrl(contents[index], file.type) : undefined,
                }))]);
            textarea?.focus();
        }
        catch (reason) {
            setError(attachmentErrorText(reason, t));
        }
        finally {
            setPendingFiles((count) => count - files.length);
        }
    };
    const onPaste = (event: ClipboardEvent) => {
        const data = event.clipboardData;
        // Excel and Word put a picture of the selection next to its text; the text is what the user wants.
        if (!data || (data.getData('text/plain') && data.getData('text/html')))
            return;
        const files = Array.from(data.files);
        if (files.length > 0) {
            event.preventDefault();
            void addFiles(files);
        }
    };
    const onDrag = (delta: 1 | -1) => (event: DragEvent) => {
        if (!carriesFiles(event))
            return;
        event.preventDefault();
        setDragDepth((depth) => Math.max(0, depth + delta));
    };
    const onDrop = (event: DragEvent) => {
        if (!carriesFiles(event))
            return;
        event.preventDefault();
        event.stopPropagation();
        setDragDepth(0);
        void addFiles(Array.from(event.dataTransfer?.files ?? []));
    };
    const images = createMemo(() => attachments().filter(isViewableImage));
    const viewImage = (index: number) => {
        const position = images().findIndex((image) => image === attachments()[index]);
        if (position >= 0)
            setViewing(position);
    };

    // --- Submit ---
    const submit = (event: Event) => {
        event.preventDefault();
        if (composing || props.disabled || pendingFiles() > 0)
            return;
        if (!hasText()) {
            if (needsText()) {
                setError(t('BiChat.Input.TextRequired'));
                textarea.focus();
            }
            return;
        }
        setCommandsDismissed(true);
        setError(null);
        props.onSubmit(event, attachments());
        // A rejected message (full queue, rate limit, bad command) keeps its files for the next try.
        if (!props.commandError)
            setAttachments([]);
    };
    const onCommandKey = (event: KeyboardEvent): boolean => {
        const count = commands().length;
        const selected = commands()[activeCommand()];
        switch (event.key) {
            case 'Tab':
                if (!selected)
                    return false;
                props.onMessageChange(selected.name);
                break;
            case 'ArrowDown':
            case 'ArrowUp':
                if (count > 0)
                    setActiveCommand((index) => (index + (event.key === 'ArrowDown' ? 1 : count - 1)) % count);
                break;
            case 'Escape':
                setCommandsDismissed(true);
                break;
            case 'Enter':
                if (event.shiftKey || !selected)
                    return false;
                runCommand(selected.name);
                break;
            default:
                return false;
        }
        event.preventDefault();
        return true;
    };
    const onKeyDown = (event: KeyboardEvent) => {
        if (composing || event.isComposing || (commandsOpen() && onCommandKey(event)))
            return;
        if (event.key === 'Enter' && !event.shiftKey && (!isTouch() || event.ctrlKey || event.metaKey)) {
            event.preventDefault();
            submit(event);
        }
        else if (event.key === 'ArrowUp' && !props.message && attachments().length === 0) {
            const last = props.onUnqueue?.();
            if (last) {
                event.preventDefault();
                props.onMessageChange(last.content);
                setAttachments(last.attachments);
            }
        }
    };

    const effort = () => {
        const options = props.reasoningEffortOptions ?? [];
        return props.reasoningEffort && options.includes(props.reasoningEffort) ? props.reasoningEffort : options[1] ?? options[0];
    };
    createEffect(() => {
        const next = effort();
        if (next && next !== props.reasoningEffort)
            props.onReasoningEffortChange?.(next);
    });

    return (<div ref={container} class={props.containerClassName ?? 'shrink-0 px-4 pb-4 pt-2'}>
      <form ref={form} onSubmit={submit} class={`bichat-composer ${props.formClassName ?? 'bichat-column'}`}>
        <Show when={errorText()}>
          <div class="bichat-note mb-2 items-center" role="alert">
            <span class="bichat-dot bichat-dot--error" style={{ 'margin-top': 0 }}/>
            <span class="bichat-text min-w-0 flex-1">{errorText()}</span>
            <button type="button" class="bichat-icon-btn bichat-icon-btn--sm" onClick={clearError} aria-label={t('BiChat.Input.DismissError')} title={t('BiChat.Input.DismissError')}><X size={14}/></button>
          </div>
        </Show>
        <Show when={queue().length > 0 && props.onRemoveQueueItem && props.onUpdateQueueItem}>
          <MessageQueueList queue={queue()} onRemove={(index) => props.onRemoveQueueItem?.(index)} onUpdate={(index, content) => props.onUpdateQueueItem?.(index, content)}/>
        </Show>
        <Show when={props.debugMode}><DebugStatsPanel debugSessionUsage={props.debugSessionUsage} debugLimits={props.debugLimits}/></Show>

        <div class="bichat-composer-field relative" data-dragging={dragging() ? 'true' : undefined} onDragEnter={onDrag(1)} onDragLeave={onDrag(-1)} onDragOver={(event) => { if (carriesFiles(event)) event.preventDefault(); }} onDrop={onDrop}>
          <Show when={attachments().length > 0 || pendingFiles() > 0}>
            <AttachmentGrid className="px-3 pt-3" attachments={attachments()} pendingCount={pendingFiles()} maxCapacity={props.maxFiles} onRemove={(index) => { setAttachments((current) => current.filter((_, i) => i !== index)); setError(null); }} onView={viewImage}/>
          </Show>
          <div class="flex px-3.5 pt-3">
            <textarea data-testid="bichat-message-input" ref={textarea} value={props.message} onInput={(event) => { props.onMessageChange(event.currentTarget.value); clearError(); }} onKeyDown={onKeyDown} onPaste={onPaste} onCompositionStart={() => { composing = true; }} onCompositionEnd={() => { composing = false; }} onFocus={() => setFocused(true)} onBlur={() => { setFocused(false); setCommandsDismissed(true); }} placeholder={needsText() ? t('BiChat.Input.TextRequired') : props.placeholder || t('BiChat.Input.Placeholder')} class="bichat-composer-input bichat-body block w-full resize-none p-0" rows={1} disabled={props.disabled} aria-label={t('BiChat.Input.MessageInput')} aria-controls={commandsOpen() ? listId : undefined} aria-activedescendant={commandsOpen() && commands().length > 0 ? `${listId}-${activeCommand()}` : undefined}/>
          </div>
          <div class="flex items-center gap-1 p-2">
            <input ref={fileInput} type="file" accept={ATTACHMENT_ACCEPT_ATTRIBUTE} multiple onChange={(event) => { void addFiles(Array.from(event.currentTarget.files ?? [])); event.currentTarget.value = ''; }} class="hidden" aria-label={t('BiChat.Input.FileInput')}/>
            <button type="button" onClick={() => fileInput.click()} disabled={props.disabled || attachments().length >= props.maxFiles} class="bichat-icon-btn" aria-label={t('BiChat.Input.AttachFiles')} title={t('BiChat.Input.AttachFiles')}><Paperclip size={18}/></button>
            <Show when={props.reasoningEffortOptions?.length && props.onReasoningEffortChange}>
              <ReasoningEffortSelector options={props.reasoningEffortOptions!} value={effort()} onChange={(value) => props.onReasoningEffortChange?.(value)} disabled={props.disabled || props.loading}/>
            </Show>
            <span class="bichat-meta ml-auto min-w-0 truncate px-2" aria-hidden={dragging() ? undefined : 'true'}>
              <Show when={!dragging()} fallback={<span class="bichat-text">{t('BiChat.Input.DropFiles')}</span>}>
                <Show when={focused() && hasText() && !isTouch()}><span class="hidden sm:inline">{t(props.loading ? 'BiChat.Input.QueueHint' : 'BiChat.Input.ShiftEnterHint')}</span></Show>
              </Show>
            </span>
            <Show when={showStop()}>
              <button type="button" onClick={() => props.onCancelStreaming?.()} disabled={props.fetching} class="bichat-icon-btn bichat-composer-stop" aria-label={t('BiChat.Input.Stop')} title={t('BiChat.Input.Stop')}><Stop size={16} weight="fill"/></button>
            </Show>
            <Show when={!showStop() || hasText()}>
              <button type="submit" disabled={!canSubmit()} class="bichat-composer-send" aria-label={t(props.loading ? 'BiChat.Input.AddToQueue' : 'BiChat.Input.SendMessage')} title={t(props.loading ? 'BiChat.Input.AddToQueue' : 'BiChat.Input.SendMessage')}><PaperPlaneRight size={16} weight="fill"/></button>
            </Show>
          </div>

          <Show when={commandsOpen()}>
            <div class="bichat-menu absolute bottom-full left-0 mb-2 w-full max-w-sm">
              <Show when={commands().length > 0} fallback={<p class="bichat-meta m-0 px-2.5 py-2">{t('BiChat.Slash.NoMatches')}</p>}>
                <ul id={listId} role="listbox" aria-label={t('BiChat.Slash.CommandsList')} class="m-0 list-none p-0">
                  <For each={commands()}>{(command, index) => (<li id={`${listId}-${index()}`} role="option" aria-selected={index() === activeCommand()} data-active={index() === activeCommand() ? 'true' : undefined} class="bichat-menu-item" data-testid={`bichat-command-${command.name.slice(1)}`} onMouseEnter={() => setActiveCommand(index())} onMouseDown={(event) => { event.preventDefault(); runCommand(command.name); }}>
                      <span class="min-w-0 flex-1">
                        <span class="flex items-baseline justify-between gap-3"><span class="font-medium">{t(command.titleKey)}</span><span class="bichat-meta shrink-0">{command.name}</span></span>
                        <span class="block bichat-meta">{t(command.descriptionKey)}</span>
                      </span>
                    </li>)}</For>
                </ul>
              </Show>
            </div>
          </Show>
        </div>

        <Show when={viewing() !== null && images()[viewing()!]}>
          {(image) => (<ImageModal isOpen onClose={() => setViewing(null)} attachment={image()} allAttachments={images()} currentIndex={viewing()!} onNavigate={(direction) => setViewing((index) => Math.max(0, Math.min(images().length - 1, (index ?? 0) + (direction === 'next' ? 1 : -1))))}/>)}
        </Show>
      </form>
    </div>);
}
