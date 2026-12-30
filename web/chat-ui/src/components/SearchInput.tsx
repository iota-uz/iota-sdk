import { Show, mergeProps, onMount } from 'solid-js';
import { MagnifyingGlass, X } from '../icons';
import { useTranslation } from '../hooks/useTranslation';
export interface SearchInputProps {
    /** Current search value */
    value: string;
    /** Callback when value changes */
    onChange: (value: string) => void;
    /** Placeholder text */
    placeholder?: string;
    /** Auto-focus on mount */
    autofocus?: boolean;
    /** Callback when Enter is pressed */
    onSubmit?: (value: string) => void;
    /** Callback when Escape is pressed */
    onEscape?: () => void;
    /** Additional CSS classes for the container */
    className?: string;
    /** Size variant */
    size?: 'sm' | 'md' | 'lg';
    /** Disable the input */
    disabled?: boolean;
    /** ARIA label for accessibility */
    ariaLabel?: string;
}
const MIN_HEIGHT = { sm: '1.75rem', md: '2rem', lg: '2.5rem' };
export function SearchInput(input: SearchInputProps) {
    const props = mergeProps({ className: '', size: 'md' as const }, input);
    const { t } = useTranslation();
    let field!: HTMLInputElement;
    onMount(() => { if (props.autofocus) field.focus(); });
    const clear = () => {
        props.onChange('');
        field.focus();
    };
    const onKeyDown = (event: KeyboardEvent) => {
        if (event.key === 'Enter' && props.onSubmit) {
            event.preventDefault();
            props.onSubmit(props.value);
        }
        else if (event.key === 'Escape' && (props.onEscape || props.value)) {
            event.preventDefault();
            event.stopPropagation();
            if (props.onEscape)
                props.onEscape();
            else
                clear();
        }
    };
    return (<div class={`relative w-full ${props.className}`} role="search">
      <span class="bichat-text-3 pointer-events-none absolute inset-y-0 left-2.5 flex items-center"><MagnifyingGlass size={15}/></span>
      <input ref={field} type="search" value={props.value} onInput={(event) => props.onChange(event.currentTarget.value)} onKeyDown={onKeyDown} placeholder={props.placeholder ?? t('BiChat.Common.Search')} disabled={props.disabled} class="bichat-input w-full" style={{ 'min-height': MIN_HEIGHT[props.size], 'padding-left': '2rem', 'padding-right': props.value ? '2rem' : undefined }} aria-label={props.ariaLabel ?? props.placeholder ?? t('BiChat.Common.Search')}/>
      <Show when={props.value && !props.disabled}>
        <span class="absolute inset-y-0 right-0.5 flex items-center"><button type="button" onClick={clear} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.Search.Clear')} title={t('BiChat.Search.Clear')}><X size={13}/></button></span>
      </Show>
    </div>);
}
export default SearchInput;
