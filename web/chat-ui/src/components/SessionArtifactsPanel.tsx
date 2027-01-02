/** Files of one chat: list, upload by button or drop, preview, rename and delete. */
import { For, Show, Switch, Match, createEffect, createMemo, createSignal, mergeProps, on, onCleanup, onMount } from 'solid-js';
import { Plus, X } from '../icons';
import type { ChatDataSource, SessionArtifact } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { useOptionalChatMessaging } from '../context/ChatContext';
import { attachmentErrorText, AttachmentError } from '../utils/fileUtils';
import { errorCauseText } from '../utils/errorDisplay';
import { SessionArtifactList } from './SessionArtifactList';
import { SessionArtifactPreviewModal } from './SessionArtifactPreviewModal';
interface SessionArtifactsPanelProps {
    dataSource: ChatDataSource;
    sessionId: string;
    isStreaming: boolean;
    allowDrop?: boolean;
    className?: string;
    /** Shows a close button in the header. */
    onClose?: () => void;
    /** When provided, used instead of useChatMessaging().artifactsInvalidationTrigger (allows use outside SDK ChatSessionProvider). */
    artifactsInvalidationTrigger?: number;
}
const PAGE_SIZE = 50;
const newestFirst = (a: SessionArtifact, b: SessionArtifact) => Date.parse(b.createdAt) - Date.parse(a.createdAt);
const canDeleteArtifact = (artifact: SessionArtifact) => artifact.type === 'attachment' && !artifact.messageId;
const hasDragFiles = (event: DragEvent) => Array.from(event.dataTransfer?.types ?? []).includes('Files');
export function SessionArtifactsPanel(input: SessionArtifactsPanelProps) {
    const props = mergeProps({ allowDrop: true, className: '' }, input);
    const { t } = useTranslation();
    const messaging = useOptionalChatMessaging();
    const [artifacts, setArtifacts] = createSignal<SessionArtifact[]>([]);
    const [phase, setPhase] = createSignal<'loading' | 'ready' | 'failed'>('loading');
    const [loadingMore, setLoadingMore] = createSignal(false);
    const [hasMore, setHasMore] = createSignal(false);
    const [uploading, setUploading] = createSignal(false);
    const [notice, setNotice] = createSignal<string | null>(null);
    const [dragging, setDragging] = createSignal(false);
    const [previewId, setPreviewId] = createSignal<string | null>(null);
    let fileInput: HTMLInputElement | undefined;
    let request = 0;
    let nextOffset = 0;
    let dragDepth = 0;
    const supported = () => typeof props.dataSource.fetchSessionArtifacts === 'function';
    const canUpload = () => props.allowDrop && typeof props.dataSource.uploadSessionArtifacts === 'function';
    const preview = createMemo(() => artifacts().find((artifact) => artifact.id === previewId()) ?? null);
    /** Reloads what is already listed. The current list stays on screen, and stays put if the reload fails. */
    const reload = async () => {
        if (!props.dataSource.fetchSessionArtifacts || !props.sessionId)
            return;
        const id = ++request;
        setLoadingMore(false);
        try {
            const page = await props.dataSource.fetchSessionArtifacts(props.sessionId, { limit: Math.max(PAGE_SIZE, artifacts().length), offset: 0 });
            if (id !== request)
                return;
            const items = [...(page.artifacts ?? [])].sort(newestFirst);
            setArtifacts(items);
            setHasMore(Boolean(page.hasMore));
            nextOffset = page.nextOffset ?? items.length;
            setPhase('ready');
        }
        catch {
            if (id === request && phase() !== 'ready')
                setPhase('failed');
        }
    };
    const loadMore = async () => {
        if (!props.dataSource.fetchSessionArtifacts || loadingMore())
            return;
        const id = ++request;
        setLoadingMore(true);
        setNotice(null);
        try {
            const page = await props.dataSource.fetchSessionArtifacts(props.sessionId, { limit: PAGE_SIZE, offset: nextOffset });
            if (id !== request)
                return;
            const incoming = page.artifacts ?? [];
            setArtifacts((current) => {
                const known = new Set(current.map((artifact) => artifact.id));
                return [...current, ...incoming.filter((artifact) => !known.has(artifact.id)).sort(newestFirst)];
            });
            setHasMore(Boolean(page.hasMore));
            nextOffset = page.nextOffset ?? nextOffset + incoming.length;
        }
        catch (error) {
            if (id === request)
                setNotice(errorCauseText(error, t, t('BiChat.Artifacts.FailedToLoad')));
        }
        finally {
            if (id === request)
                setLoadingMore(false);
        }
    };
    createEffect(on(() => props.sessionId, () => {
        setArtifacts([]);
        setPhase('loading');
        setHasMore(false);
        setNotice(null);
        setPreviewId(null);
        nextOffset = 0;
        void reload();
    }));
    createEffect(on(() => props.isStreaming, (streaming, before) => {
        if (before && !streaming)
            void reload();
    }, { defer: true }));
    createEffect(on(() => props.artifactsInvalidationTrigger ?? messaging?.artifactsInvalidationTrigger ?? 0, () => void reload(), { defer: true }));
    onMount(() => {
        const refresh = () => {
            if (document.visibilityState === 'visible')
                void reload();
        };
        document.addEventListener('visibilitychange', refresh);
        onCleanup(() => document.removeEventListener('visibilitychange', refresh));
    });
    onCleanup(() => { request += 1; });
    const upload = async (files: File[]) => {
        if (!props.dataSource.uploadSessionArtifacts || files.length === 0 || uploading())
            return;
        setNotice(null);
        setUploading(true);
        try {
            await props.dataSource.uploadSessionArtifacts(props.sessionId, files);
            await reload();
        }
        catch (error) {
            setNotice(error instanceof AttachmentError ? attachmentErrorText(error, t) : errorCauseText(error, t, t('BiChat.Artifacts.UploadFailed')));
        }
        finally {
            setUploading(false);
        }
    };
    const onDrag = (event: DragEvent, depth: number) => {
        if (!canUpload() || !hasDragFiles(event))
            return;
        event.preventDefault();
        event.stopPropagation();
        dragDepth = Math.max(0, dragDepth + depth);
        setDragging(dragDepth > 0);
    };
    const onDrop = (event: DragEvent) => {
        if (!canUpload() || !hasDragFiles(event))
            return;
        event.preventDefault();
        event.stopPropagation();
        dragDepth = 0;
        setDragging(false);
        void upload(Array.from(event.dataTransfer?.files ?? []));
    };
    const rename = async (artifact: SessionArtifact, name: string) => {
        const updated = await props.dataSource.renameSessionArtifact!(artifact.id, name, artifact.description || '');
        setArtifacts((current) => current.map((item) => (item.id === updated.id ? updated : item)));
    };
    const remove = async (artifact: SessionArtifact) => {
        await props.dataSource.deleteSessionArtifact!(artifact.id);
        setArtifacts((current) => current.filter((item) => item.id !== artifact.id));
    };
    return (<aside class={`bichat-surface relative flex flex-col ${props.className}`} aria-label={t('BiChat.Artifacts.Title')} aria-busy={uploading()} onDragEnter={(event) => onDrag(event, 1)} onDragOver={(event) => onDrag(event, 0)} onDragLeave={(event) => onDrag(event, -1)} onDrop={onDrop}>
      <header class="bichat-header bichat-header--panel">
        <h2 class="bichat-header-title">{t('BiChat.Artifacts.Title')} ({artifacts().length}{hasMore() ? '+' : ''})</h2>
        <Show when={canUpload()}>
          <button type="button" onClick={() => fileInput?.click()} disabled={uploading()} class="bichat-icon-btn" aria-label={t('BiChat.Artifacts.AttachFiles')} title={t('BiChat.Artifacts.AttachFiles')}>
            <Show when={uploading()} fallback={<Plus size={18}/>}><span class="bichat-spinner"/></Show>
          </button>
          <input ref={fileInput} type="file" multiple hidden aria-label={t('BiChat.Artifacts.AttachFiles')} onChange={(event) => {
            const files = Array.from(event.currentTarget.files ?? []);
            event.currentTarget.value = '';
            void upload(files);
        }}/>
        </Show>
        <Show when={props.onClose}>
          <button type="button" onClick={() => props.onClose?.()} class="bichat-icon-btn" aria-label={t('BiChat.Common.Close')} title={t('BiChat.Common.Close')}><X size={18}/></button>
        </Show>
      </header>
      <Show when={notice()}>
        <div class="bichat-note bichat-line-subtle border-b px-4 py-2.5" role="alert">
          <span class="bichat-dot bichat-dot--error" aria-hidden="true"/>
          <p class="min-w-0 flex-1 break-words">{notice()}</p>
        </div>
      </Show>
      <div class="min-h-0 flex-1 overflow-y-auto p-2">
        <Switch>
          <Match when={!supported()}><p class="bichat-label bichat-text-2 m-0 px-2 py-3">{t('BiChat.Artifacts.Unsupported')}</p></Match>
          <Match when={phase() === 'loading'}>
            <div role="status" aria-label={t('BiChat.Artifacts.Loading')} class="flex flex-col gap-1">
              <For each={[72, 54, 63]}>{(width) => <div class="flex items-center gap-3 px-2 py-2"><span class="bichat-skeleton h-9 w-9"/><span class="bichat-skeleton h-3" style={{ width: `${width}%` }}/></div>}</For>
            </div>
          </Match>
          <Match when={phase() === 'failed'}>
            <div role="alert" class="px-2 py-3">
              <p class="bichat-label bichat-text m-0">{t('BiChat.Artifacts.FailedToLoad')}</p>
              <button type="button" onClick={() => {
            setPhase('loading');
            void reload();
        }} class="bichat-btn bichat-btn--secondary mt-3">{t('BiChat.Alert.Retry')}</button>
            </div>
          </Match>
          <Match when={phase() === 'ready'}>
            <SessionArtifactList artifacts={artifacts()} selectedArtifactId={previewId() ?? undefined} onSelect={(artifact) => setPreviewId(artifact.id)}/>
            <Show when={hasMore()}>
              <button type="button" onClick={() => void loadMore()} disabled={loadingMore()} class="bichat-btn bichat-btn--quiet mt-1 w-full">
                {loadingMore() ? t('BiChat.Artifacts.LoadingMore') : t('BiChat.Artifacts.LoadMore')}
              </button>
            </Show>
          </Match>
        </Switch>
      </div>
      <Show when={dragging()}>
        <div class="bichat-drop pointer-events-none absolute inset-2 z-20" aria-hidden="true">{t('BiChat.Input.DropFiles')}</div>
      </Show>
      <SessionArtifactPreviewModal isOpen={preview() !== null} artifact={preview()} onClose={() => setPreviewId(null)} canRename={typeof props.dataSource.renameSessionArtifact === 'function'} canDelete={typeof props.dataSource.deleteSessionArtifact === 'function' && preview() !== null && canDeleteArtifact(preview()!)} onRename={rename} onDelete={remove}/>
    </aside>);
}
