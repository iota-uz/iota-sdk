/** Hosts the artifacts panel: a resizable column on wide screens, a drawer on narrow ones. */
import { Show, createSignal } from 'solid-js';
import { Portal as HostPortal } from '@iota-uz/sdk/solid';
import type { ChatDataSource } from '../types';
import { SessionArtifactsPanel } from './SessionArtifactsPanel';
import { useTranslation } from '../hooks/useTranslation';
import { readStored, writeStored } from '../utils/localStorage';
const WIDTH = { initial: 352, min: 280, max: 560 };
interface ArtifactsDockProps {
    dataSource: ChatDataSource;
    sessionId: string;
    isStreaming: boolean;
    allowDrop: boolean;
    narrow: boolean;
    storageKey: string;
    onClose: () => void;
}
export function ArtifactsDock(props: ArtifactsDockProps) {
    const { t } = useTranslation();
    const clamp = (value: number) => Math.min(WIDTH.max, Math.max(WIDTH.min, Math.round(value)));
    const widthKey = () => `${props.storageKey}.width`;
    const stored = Number.parseInt(readStored(widthKey()) ?? '', 10);
    const [width, setWidth] = createSignal(Number.isFinite(stored) ? clamp(stored) : WIDTH.initial);
    const save = () => writeStored(widthKey(), String(width()));
    const onPointerDown = (event: PointerEvent & { currentTarget: HTMLElement }) => {
        if (event.button !== 0)
            return;
        event.preventDefault();
        const handle = event.currentTarget;
        const right = handle.parentElement!.getBoundingClientRect().right;
        handle.setPointerCapture(event.pointerId);
        const move = (moved: PointerEvent) => setWidth(clamp(right - moved.clientX));
        const stop = () => {
            handle.removeEventListener('pointermove', move);
            save();
        };
        handle.addEventListener('pointermove', move);
        handle.addEventListener('lostpointercapture', stop, { once: true });
    };
    const onKeyDown = (event: KeyboardEvent) => {
        const step = event.shiftKey ? 40 : 20;
        const next = ({ ArrowLeft: width() + step, ArrowRight: width() - step, Home: WIDTH.min, End: WIDTH.max } as Record<string, number>)[event.key];
        if (next === undefined)
            return;
        event.preventDefault();
        setWidth(clamp(next));
        save();
    };
    const panel = () => <SessionArtifactsPanel dataSource={props.dataSource} sessionId={props.sessionId} isStreaming={props.isStreaming} allowDrop={props.allowDrop} onClose={props.onClose} className="min-h-0 min-w-0 flex-1"/>;
    return (<Show when={props.narrow} fallback={<div class="bichat-line relative flex min-h-0 shrink-0 border-l" style={{ width: `${width()}px` }}>
          <div role="separator" tabIndex={0} aria-label={t('BiChat.Artifacts.Resize')} aria-orientation="vertical" aria-valuenow={width()} aria-valuemin={WIDTH.min} aria-valuemax={WIDTH.max} onPointerDown={onPointerDown} onKeyDown={onKeyDown} class="bichat-resize"/>
          {panel()}
        </div>}>
      <HostPortal surface="drawer" class="fixed inset-0 flex" label={t('BiChat.Artifacts.Title')} onEscape={() => props.onClose()}>
        <div class="bichat-backdrop min-w-0 flex-1" onClick={() => props.onClose()} aria-hidden="true"/>
        <div class="bichat-surface flex h-full w-full max-w-sm flex-none flex-col">{panel()}</div>
      </HostPortal>
    </Show>);
}
