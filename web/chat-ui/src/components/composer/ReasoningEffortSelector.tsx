import { For, Show } from 'solid-js';
import { CaretDown, Check } from '../../icons';
import { useTranslation } from '../../hooks/useTranslation';
import { Menu, MenuButton, MenuItem, MenuItems } from '../Menu';
const EFFORT_LABEL_KEYS: Record<string, string> = {
    low: 'BiChat.Input.ReasoningEffortLow',
    medium: 'BiChat.Input.ReasoningEffortMedium',
    high: 'BiChat.Input.ReasoningEffortHigh',
    xhigh: 'BiChat.Input.ReasoningEffortXHigh',
};
interface ReasoningEffortSelectorProps {
    options: string[];
    value?: string;
    onChange: (effort: string) => void;
    disabled?: boolean;
}
export function ReasoningEffortSelector(props: ReasoningEffortSelectorProps) {
    const { t } = useTranslation();
    const optionLabel = (option: string) => t(EFFORT_LABEL_KEYS[option] ?? option);
    const label = () => t('BiChat.Input.ReasoningEffort');
    const summary = () => `${label()}: ${optionLabel(props.value ?? '')}`;
    return (<Menu as="div" className="relative min-w-0">
      <MenuButton disabled={props.disabled} className="bichat-btn bichat-btn--quiet bichat-btn--toolbar" aria-label={summary()} title={summary()}>
        <span class="bichat-text-3">{label()}</span>
        <span class="truncate">{optionLabel(props.value ?? '')}</span>
        <CaretDown size={12}/>
      </MenuButton>
      <MenuItems anchor="top start" className="bichat-menu">
        <For each={props.options}>{(option) => (<MenuItem>
            <button type="button" class="bichat-menu-item" onClick={() => props.onChange(option)} aria-current={option === props.value ? 'true' : undefined}>
              <span class="flex-1">{optionLabel(option)}</span>
              <Show when={option === props.value}><Check size={14}/></Show>
            </button>
          </MenuItem>)}</For>
      </MenuItems>
    </Menu>);
}
