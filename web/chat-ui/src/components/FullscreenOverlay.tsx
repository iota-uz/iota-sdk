/** Full-window surface that stays inside the chat's shadow root, so scoped styles still apply. */
import { type JSX } from 'solid-js';
import { Portal as HostPortal } from '@iota-uz/sdk/solid';
import { X } from '../icons';
interface FullscreenOverlayProps {
    title: string;
    onClose: () => void;
    closeLabel: string;
    children: JSX.Element;
}
export function FullscreenOverlay(props: FullscreenOverlayProps) {
    return (<HostPortal class="fixed inset-0" surface="modal" label={props.title} onEscape={() => props.onClose()}>
      <div class="bichat-backdrop absolute inset-0" onClick={() => props.onClose()} aria-hidden="true"/>
      <div class="bichat-dialog absolute inset-2 flex flex-col overflow-hidden sm:inset-4">
        <div class="bichat-line-subtle flex items-center gap-2 border-b py-2 pl-4 pr-2">
          <h2 class="bichat-dialog-title min-w-0 flex-1 truncate">{props.title}</h2>
          <button type="button" onClick={() => props.onClose()} class="bichat-icon-btn" aria-label={props.closeLabel} title={props.closeLabel}><X size={18}/></button>
        </div>
        <div class="flex min-h-0 flex-1 flex-col">{props.children}</div>
      </div>
    </HostPortal>);
}
