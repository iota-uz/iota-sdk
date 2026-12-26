import { InlineDialog, InlineDialogBackdrop, InlineDialogDescription, InlineDialogPanel, InlineDialogTitle } from './InlineDialog';
import { useTranslation } from '../hooks/useTranslation';
export interface ConfirmModalProps {
    /** Whether the modal is open */
    isOpen: boolean;
    /** Modal title */
    title: string;
    /** Modal message/description */
    message: string;
    /** Callback when user confirms */
    onConfirm: () => void;
    /** Callback when user cancels */
    onCancel: () => void;
    /** Confirm button text (defaults to "Confirm") */
    confirmText?: string;
    /** Cancel button text (defaults to "Cancel") */
    cancelText?: string;
    /** Whether this is a danger/destructive action (red confirm button, focus on cancel) */
    isDanger?: boolean;
}
export function ConfirmModal(props: ConfirmModalProps) {
    const { t } = useTranslation();
    return (<InlineDialog open={props.isOpen} onClose={props.onCancel} label={props.title}>
      <InlineDialogBackdrop class="bichat-backdrop fixed inset-0"/>
      <div class="fixed inset-0 flex items-center justify-center p-4">
        <InlineDialogPanel class="bichat-dialog w-full max-w-sm p-5">
          <InlineDialogTitle class="bichat-dialog-title">{props.title}</InlineDialogTitle>
          <InlineDialogDescription class="bichat-label bichat-text-2 m-0 mt-1.5">{props.message}</InlineDialogDescription>
          <div class="mt-5 flex justify-end gap-2">
            <button type="button" onClick={() => props.onCancel()} data-autofocus={props.isDanger ? true : undefined} class="bichat-btn bichat-btn--secondary" data-testid="confirm-modal-cancel">{props.cancelText?.trim() || t('BiChat.Common.Cancel')}</button>
            <button type="button" onClick={() => props.onConfirm()} data-autofocus={props.isDanger ? undefined : true} class={`bichat-btn ${props.isDanger ? 'bichat-btn--danger' : 'bichat-btn--primary'}`} data-testid="confirm-modal-confirm">{props.confirmText?.trim() || t('BiChat.Common.Confirm')}</button>
          </div>
        </InlineDialogPanel>
      </div>
    </InlineDialog>);
}
export default ConfirmModal;
