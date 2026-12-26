import { For, Show, createEffect, onCleanup, onMount } from 'solid-js';
import { useChatSession } from '../context/ChatContext';
import { useIotaContext } from '../context/IotaContext';
import { useTranslation } from '../hooks/useTranslation';
/** Switches the model for the next answer. Ctrl/Cmd+Shift+M cycles through the models. */
export function ModelSelector() {
    const session = useChatSession();
    const context = useIotaContext();
    const { t } = useTranslation();
    const models = () => context.extensions?.llm?.models ?? [];
    const fallback = () => models().find((model) => model.default) ?? models()[0];
    const current = () => session.model ?? fallback()?.id;
    createEffect(() => {
        const initial = fallback();
        if (!session.model && initial)
            session.setModel(initial.id);
    });
    onMount(() => {
        const cycle = (event: KeyboardEvent) => {
            if (!(event.metaKey || event.ctrlKey) || !event.shiftKey || event.altKey || event.code !== 'KeyM' || models().length < 2)
                return;
            event.preventDefault();
            const index = models().findIndex((model) => model.id === current());
            session.setModel(models()[(index + 1) % models().length].id);
        };
        document.addEventListener('keydown', cycle);
        onCleanup(() => document.removeEventListener('keydown', cycle));
    });
    return (<Show when={models().length > 1}>
      <div class="bichat-segmented" role="radiogroup" aria-label={t('BiChat.Input.Model')} title={/Mac|iPhone|iPad/.test(navigator.userAgent) ? '⌘⇧M' : 'Ctrl+Shift+M'}>
        <For each={models()}>{(model) => <button type="button" role="radio" aria-checked={model.id === current()} onClick={() => session.setModel(model.id)}>{t(model.label)}</button>}</For>
      </div>
    </Show>);
}
