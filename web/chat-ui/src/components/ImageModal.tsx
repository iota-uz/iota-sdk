/** Full-window image viewer: previous/next, zoom, pan, rotation and download. */
import { type JSX, Show, createEffect, createSignal, mergeProps, on, onCleanup } from 'solid-js';
// InlineDialog stays inside the chat's shadow root, so scoped styles still apply.
import { InlineDialog, InlineDialogPanel } from './InlineDialog';
import { ArrowClockwise, CaretLeft, CaretRight, DownloadSimple, MagnifyingGlassMinus, MagnifyingGlassPlus, X } from '../icons';
import type { ImageAttachment } from '../types';
import { createDataUrl, formatFileSize } from '../utils/fileUtils';
import { safeImageUrl } from '../utils/safeUrl';
import { useTranslation } from '../hooks/useTranslation';
interface ImageModalProps {
    isOpen: boolean;
    onClose: () => void;
    attachment: ImageAttachment;
    allAttachments?: ImageAttachment[];
    currentIndex?: number;
    onNavigate?: (direction: 'prev' | 'next') => void;
}
const MIN_SCALE = 0.5;
const MAX_SCALE = 5;
const ZOOM_STEP = 0.25;
const FIT = { scale: 1, x: 0, y: 0, turns: 0 };
function ImageModal(input: ImageModalProps) {
    const props = mergeProps({ currentIndex: 0 }, input);
    const { t, locale } = useTranslation();
    const [status, setStatus] = createSignal<'loading' | 'ready' | 'failed'>('loading');
    const [view, setView] = createSignal(FIT);
    const [panning, setPanning] = createSignal(false);
    const count = () => props.allAttachments?.length ?? 1;
    const canGo = (direction: 'prev' | 'next') => Boolean(props.onNavigate) && (direction === 'prev' ? props.currentIndex > 0 : props.currentIndex < count() - 1);
    const go = (direction: 'prev' | 'next') => canGo(direction) && props.onNavigate?.(direction);
    const source = () => props.attachment.preview || createDataUrl(props.attachment.base64Data, props.attachment.mimeType);
    const zoom = (delta: number) => setView((current) => {
        const scale = Math.min(MAX_SCALE, Math.max(MIN_SCALE, current.scale + delta));
        return scale > 1 ? { ...current, scale } : { ...current, scale, x: 0, y: 0 };
    });
    const rotate = () => setView((current) => ({ ...current, turns: current.turns + 1 }));
    createEffect(on(() => props.attachment, () => {
        setStatus('loading');
        setView(FIT);
    }));
    createEffect(() => {
        if (!props.isOpen)
            return;
        const onKeyDown = (event: KeyboardEvent) => {
            const action = ({ ArrowLeft: () => go('prev'), ArrowRight: () => go('next'), '+': () => zoom(ZOOM_STEP), '=': () => zoom(ZOOM_STEP), '-': () => zoom(-ZOOM_STEP), '0': () => setView(FIT), r: rotate } as Record<string, () => unknown>)[event.key];
            if (!action || event.ctrlKey || event.metaKey || event.altKey)
                return;
            event.preventDefault();
            action();
        };
        document.addEventListener('keydown', onKeyDown);
        onCleanup(() => document.removeEventListener('keydown', onKeyDown));
    });
    const startPan = (event: PointerEvent & { currentTarget: HTMLElement }) => {
        if (view().scale <= 1 || event.button !== 0)
            return;
        event.preventDefault();
        const start = { x: event.clientX - view().x, y: event.clientY - view().y };
        const target = event.currentTarget;
        target.setPointerCapture(event.pointerId);
        setPanning(true);
        const move = (moved: PointerEvent) => setView((current) => ({ ...current, x: moved.clientX - start.x, y: moved.clientY - start.y }));
        target.addEventListener('pointermove', move);
        target.addEventListener('lostpointercapture', () => {
            target.removeEventListener('pointermove', move);
            setPanning(false);
        }, { once: true });
    };
    const button = (label: string, action: () => void, icon: JSX.Element, disabled?: () => boolean) => <button type="button" onClick={action} disabled={disabled?.()} class="bichat-icon-btn" aria-label={label} title={label}>{icon}</button>;
    return (<InlineDialog open={props.isOpen} onClose={props.onClose} label={props.attachment.filename}>
      <InlineDialogPanel class="bichat-viewer fixed inset-0 flex flex-col">
        <div class="flex items-center gap-1 py-2 pl-4 pr-2">
          <div class="mr-2 min-w-0 flex-1">
            <p class="bichat-label m-0 truncate">{props.attachment.filename}</p>
            <p class="bichat-meta m-0">{[count() > 1 ? `${props.currentIndex + 1} / ${count()}` : '', props.attachment.sizeBytes > 0 ? formatFileSize(props.attachment.sizeBytes, locale) : ''].filter(Boolean).join(' · ')}</p>
          </div>
          <Show when={status() === 'ready'}>
            {button(t('BiChat.Image.ZoomOut'), () => zoom(-ZOOM_STEP), <MagnifyingGlassMinus size={18}/>, () => view().scale <= MIN_SCALE)}
            <button type="button" onClick={() => setView(FIT)} class="bichat-btn bichat-btn--toolbar tabular-nums" aria-label={`${t('BiChat.Image.ResetZoom')}: ${Math.round(view().scale * 100)}%`} title={t('BiChat.Image.ResetZoom')}>{Math.round(view().scale * 100)}%</button>
            {button(t('BiChat.Image.ZoomIn'), () => zoom(ZOOM_STEP), <MagnifyingGlassPlus size={18}/>, () => view().scale >= MAX_SCALE)}
            {button(t('BiChat.Image.RotateRight'), rotate, <ArrowClockwise size={18}/>)}
            <a href={safeImageUrl(source())} download={props.attachment.filename} class="bichat-icon-btn" aria-label={t('BiChat.Artifacts.Download')} title={t('BiChat.Artifacts.Download')}><DownloadSimple size={18}/></a>
          </Show>
          {button(t('BiChat.Image.Close'), () => props.onClose(), <X size={18}/>)}
        </div>
        <div class="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden p-4 pt-0" onClick={(event) => {
            if (event.target === event.currentTarget)
                props.onClose();
        }} onWheel={(event) => zoom(event.deltaY > 0 ? -ZOOM_STEP : ZOOM_STEP)}>
          <Show when={status() === 'loading'}><span class="bichat-spinner absolute" role="status" aria-label={t('BiChat.Loading')}/></Show>
          <Show when={status() === 'failed'} fallback={<img src={source()} alt={props.attachment.filename} draggable={false} class="max-h-full max-w-full touch-none select-none object-contain" style={{
                opacity: status() === 'ready' ? 1 : 0,
                cursor: view().scale > 1 ? (panning() ? 'grabbing' : 'grab') : 'zoom-in',
                transform: `translate(${view().x}px, ${view().y}px) scale(${view().scale}) rotate(${view().turns * 90}deg)`,
                transition: panning() ? 'none' : 'transform 150ms ease-out',
            }} onLoad={() => setStatus('ready')} onError={() => setStatus('failed')} onPointerDown={startPan} onDblClick={() => setView((current) => current.scale === 1 ? { ...current, scale: 2 } : FIT)}/>}>
            <div role="alert" class="text-center">
              <p class="bichat-label m-0">{t('BiChat.Image.FailedToLoad')}</p>
              <button type="button" onClick={() => setStatus('loading')} class="bichat-btn bichat-btn--secondary mt-3">{t('BiChat.Retry.Label')}</button>
            </div>
          </Show>
          <Show when={count() > 1}>
            <div class="absolute left-2 top-1/2 -translate-y-1/2">{button(t('BiChat.Image.Previous'), () => void go('prev'), <CaretLeft size={20}/>, () => !canGo('prev'))}</div>
            <div class="absolute right-2 top-1/2 -translate-y-1/2">{button(t('BiChat.Image.Next'), () => void go('next'), <CaretRight size={20}/>, () => !canGo('next'))}</div>
          </Show>
        </div>
      </InlineDialogPanel>
    </InlineDialog>);
}
export { ImageModal };
export default ImageModal;
