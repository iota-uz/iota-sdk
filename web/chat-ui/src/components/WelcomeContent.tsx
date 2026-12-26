/** Start screen of a new chat: a heading and example questions that fill the composer. */
import { For, Show, createMemo } from 'solid-js';
import { Dynamic } from 'solid-js/web';
import { ChartBar, FileText, Lightbulb, type IconComponent } from '../icons';
import { ChatMark } from './ChatMark';
import { useTranslation } from '../hooks/useTranslation';
export interface WelcomePrompt {
    /** A short line under the question, when the question alone is not enough. */
    category?: string;
    text: string;
    icon?: IconComponent;
}
interface WelcomeContentProps {
    onPromptSelect?: (prompt: string) => void;
    title?: string;
    description?: string;
    disabled?: boolean;
    /** Custom prompts to replace the default i18n prompts. Icons cycle from defaults if not provided. */
    prompts?: WelcomePrompt[];
}
/** The icon wears a tone, so three examples read as three different questions. */
const PROMPT_TONES = ['blue', 'teal', 'amber', 'violet'];
const DEFAULT_PROMPTS = [
    { textKey: 'BiChat.Welcome.Prompt1Text', icon: ChartBar, text: 'Show me a summary of key metrics' },
    { textKey: 'BiChat.Welcome.Prompt2Text', icon: FileText, text: 'Generate a report for the current period' },
    { textKey: 'BiChat.Welcome.Prompt3Text', icon: Lightbulb, text: 'What trends can you identify in the data?' },
];
function WelcomeContent(props: WelcomeContentProps) {
    const { t } = useTranslation();
    const textOr = (key: string, fallback: string) => {
        const text = t(key);
        return text === key ? fallback : text;
    };
    const prompts = createMemo(() => props.prompts?.length
        ? props.prompts.map((prompt, index) => ({ ...prompt, icon: prompt.icon ?? DEFAULT_PROMPTS[index % DEFAULT_PROMPTS.length].icon }))
        : DEFAULT_PROMPTS.map((prompt) => ({ category: undefined, text: textOr(prompt.textKey, prompt.text), icon: prompt.icon })));
    return (<div class="bichat-column">
      <Show when={props.title}><div class="flex items-start gap-3"><span class="flex h-8 shrink-0 items-center"><ChatMark size={26}/></span><h1 class="bichat-welcome-title">{props.title}</h1></div></Show>
      <Show when={props.description}><p class="bichat-body bichat-text-2 m-0 mt-2" style={{ 'max-width': '65ch' }}>{props.description}</p></Show>
      <h2 class="bichat-section-label m-0 mb-1.5" classList={{ 'mt-7': Boolean(props.title || props.description) }}>{t('BiChat.Welcome.QuickStart')}</h2>
      <ul class="bichat-prompts">
        <For each={prompts()}>{(prompt, index) => (<li>
            <button type="button" onClick={() => props.onPromptSelect?.(prompt.text)} disabled={props.disabled} class="bichat-prompt">
              <span class={`bichat-tile bichat-tint bichat-tone-${PROMPT_TONES[index() % PROMPT_TONES.length]}`}><Dynamic component={prompt.icon} size={16}/></span>
              <span class="bichat-prompt-text">
                <span class="bichat-text block">{prompt.text}</span>
                <Show when={prompt.category}><span class="bichat-meta block">{prompt.category}</span></Show>
              </span>
            </button>
          </li>)}</For>
      </ul>
    </div>);
}
export { WelcomeContent };
export default WelcomeContent;
