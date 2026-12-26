import { Show, createEffect, createSignal, on } from 'solid-js';
// InlineDialog stays inside the chat's shadow root, so scoped styles still apply.
import { InlineDialog, InlineDialogBackdrop, InlineDialogPanel, InlineDialogTitle } from './InlineDialog';
import { ConfirmModal } from './ConfirmModal';
import { RenameField } from './EditableText';
import { PencilSimple, Trash, X } from '../icons';
import type { SessionArtifact } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { getArtifactName } from '../utils/artifactHelpers';
import { errorCauseText } from '../utils/errorDisplay';
import { SessionArtifactPreview } from './SessionArtifactPreview';
interface SessionArtifactPreviewModalProps {
    isOpen: boolean;
    artifact: SessionArtifact | null;
    canRename?: boolean;
    canDelete?: boolean;
    onClose: () => void;
    onRename?: (artifact: SessionArtifact, name: string) => Promise<void>;
    onDelete?: (artifact: SessionArtifact) => Promise<void>;
}
export function SessionArtifactPreviewModal(props: SessionArtifactPreviewModalProps) {
    const { t } = useTranslation();
    const [renaming, setRenaming] = createSignal(false);
    const [confirming, setConfirming] = createSignal(false);
    const [busy, setBusy] = createSignal(false);
    const [error, setError] = createSignal<string | null>(null);
    createEffect(on(() => [props.isOpen, props.artifact?.id] as const, () => {
        setRenaming(false);
        setConfirming(false);
        setBusy(false);
        setError(null);
    }));
    const run = async (action: () => Promise<void> | undefined, fallbackKey: string): Promise<boolean> => {
        setBusy(true);
        setError(null);
        try {
            await action();
            return true;
        }
        catch (cause) {
            setError(errorCauseText(cause, t, t(fallbackKey)));
            return false;
        }
        finally {
            setBusy(false);
        }
    };
    const close = () => {
        if (!busy())
            props.onClose();
    };
    const remove = async (artifact: SessionArtifact) => {
        setConfirming(false);
        if (await run(() => props.onDelete?.(artifact), 'BiChat.Artifacts.DeleteFailed'))
            props.onClose();
    };
    return (<Show when={props.artifact}>{(artifact) => (<>
        <InlineDialog open={props.isOpen} onClose={close} label={getArtifactName(artifact(), t)}>
          <InlineDialogBackdrop class="bichat-backdrop fixed inset-0"/>
          <div class="fixed inset-0 flex items-center justify-center p-3 sm:p-6">
            <InlineDialogPanel class="bichat-dialog flex max-h-full w-full max-w-4xl flex-col overflow-hidden">
              <div class="bichat-line-subtle flex items-center gap-1 border-b py-2 pl-4 pr-2">
                <div class="min-w-0 flex-1">
                  <Show when={renaming()} fallback={<InlineDialogTitle class="bichat-dialog-title truncate">{getArtifactName(artifact(), t)}</InlineDialogTitle>}>
                    <RenameField value={artifact().name} label={t('BiChat.Artifacts.Rename')} maxLength={255} onClose={() => setRenaming(false)} onSave={(name) => void run(() => props.onRename?.(artifact(), name), 'BiChat.Artifacts.RenameFailed')}/>
                  </Show>
                  <Show when={artifact().description && !renaming()}><p class="bichat-meta m-0 truncate" title={artifact().description}>{artifact().description}</p></Show>
                </div>
                <Show when={busy()}><span class="bichat-spinner bichat-text-3 mx-2"/></Show>
                <Show when={props.canRename && props.onRename && !renaming()}>
                  <button type="button" onClick={() => setRenaming(true)} disabled={busy()} class="bichat-icon-btn" aria-label={t('BiChat.Artifacts.Rename')} title={t('BiChat.Artifacts.Rename')}><PencilSimple size={18}/></button>
                </Show>
                <Show when={props.canDelete && props.onDelete}>
                  <button type="button" onClick={() => setConfirming(true)} disabled={busy()} class="bichat-icon-btn" aria-label={t('BiChat.Artifacts.Delete')} title={t('BiChat.Artifacts.Delete')}><Trash size={18}/></button>
                </Show>
                <button type="button" onClick={close} class="bichat-icon-btn" aria-label={t('BiChat.Common.Close')} title={t('BiChat.Common.Close')}><X size={18}/></button>
              </div>
              <div class="min-h-0 flex-1 overflow-auto p-4">
                <Show when={error()}><p class="bichat-note m-0 mb-3" role="alert"><span class="bichat-dot bichat-dot--error" aria-hidden="true"/>{error()}</p></Show>
                <SessionArtifactPreview artifact={artifact()}/>
              </div>
            </InlineDialogPanel>
          </div>
        </InlineDialog>
        <ConfirmModal isOpen={confirming()} title={t('BiChat.Artifacts.Delete')} message={t('BiChat.Artifacts.DeleteConfirm')} confirmText={t('BiChat.Common.Delete')} isDanger onCancel={() => setConfirming(false)} onConfirm={() => void remove(artifact())}/>
      </>)}</Show>);
}
