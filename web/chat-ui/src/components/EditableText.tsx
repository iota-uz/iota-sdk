/** Text that turns into a field: on double click, on Enter, or through `ref.startEditing()`. */
import { Show, createSignal, mergeProps, onCleanup, onMount } from 'solid-js';
import { useTranslation } from '../hooks/useTranslation';
export interface EditableTextProps {
    /** Current text value */
    value: string;
    /** Callback when text is saved */
    onSave: (newValue: string) => void;
    /** Maximum character length */
    maxLength?: number;
    /** Whether the component is in loading state */
    isLoading?: boolean;
    /** Placeholder text when empty */
    placeholder?: string;
    /** Additional CSS classes for the text display */
    className?: string;
    /** Additional CSS classes for the input */
    inputClassName?: string;
    /** Font size variant */
    size?: 'sm' | 'md' | 'lg';
}
export interface EditableTextRef {
    /** Programmatically start editing mode */
    startEditing: () => void;
    /** Programmatically cancel editing */
    cancelEditing: () => void;
}
interface RenameFieldProps {
    value: string;
    onSave: (value: string) => void;
    onClose: () => void;
    maxLength?: number;
    placeholder?: string;
    class?: string;
    label?: string;
}
/** Enter and leaving the field save; Escape cancels; an empty or unchanged value is ignored. */
export function RenameField(props: RenameFieldProps) {
    const { t } = useTranslation();
    let field!: HTMLInputElement;
    let closed = false;
    const close = (save: boolean) => {
        if (closed)
            return;
        closed = true;
        const next = field.value.trim();
        props.onClose();
        if (save && next && next !== props.value)
            props.onSave(next);
    };
    onMount(() => {
        // The menu that starts a rename returns focus to its button first.
        const frame = requestAnimationFrame(() => {
            field.focus();
            field.select();
        });
        onCleanup(() => cancelAnimationFrame(frame));
    });
    return (<input ref={field} type="text" value={props.value} maxLength={props.maxLength ?? 100} placeholder={props.placeholder} class={`bichat-input min-w-0 ${props.class ?? 'w-full'}`} aria-label={props.label ?? t('BiChat.EditableText.AriaLabel')} onBlur={() => close(true)} onKeyDown={(event) => {
            event.stopPropagation();
            if (event.key === 'Enter' && !event.isComposing) {
                event.preventDefault();
                close(true);
            }
            else if (event.key === 'Escape') {
                event.preventDefault();
                close(false);
            }
        }}/>);
}
const FONT_SIZE = { sm: '0.875rem', md: '1rem', lg: '1.125rem' };
export function EditableText(input: EditableTextProps & {
    ref?: (handle: EditableTextRef | undefined) => void;
}) {
    const props = mergeProps({ maxLength: 100, className: '', size: 'sm' as const }, input);
    const { t } = useTranslation();
    const [editing, setEditing] = createSignal(false);
    const placeholder = () => props.placeholder ?? t('BiChat.Common.Untitled');
    props.ref?.({ startEditing: () => setEditing(true), cancelEditing: () => setEditing(false) });
    onCleanup(() => props.ref?.(undefined));
    return (<Show when={editing()} fallback={<span role="button" tabIndex={0} onDblClick={() => setEditing(true)} onKeyDown={(event) => {
                if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault();
                    setEditing(true);
                }
            }} class={`min-w-0 cursor-text truncate ${props.isLoading || !props.value ? 'bichat-text-3' : ''} ${props.className}`} style={{ 'font-size': FONT_SIZE[props.size] }} title={t('BiChat.EditableText.DoubleClickToEdit')}>{props.value || placeholder()}</span>}>
      <RenameField value={props.value} onSave={props.onSave} onClose={() => setEditing(false)} maxLength={props.maxLength} placeholder={placeholder()} class={props.inputClassName}/>
    </Show>);
}
export default EditableText;
