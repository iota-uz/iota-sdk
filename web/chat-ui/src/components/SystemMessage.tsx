import { createSignal, createUniqueId, lazy, mergeProps, onCleanup, onMount, Show, Suspense } from 'solid-js';
import { CaretRight } from '../icons';
import { CopyButton } from './CopyButton';
import { Timestamp } from './Timestamp';
import { createAnswerCopy } from '../hooks/createAnswerCopy';
import { useTranslation } from '../hooks/useTranslation';
const MarkdownRenderer = lazy(() => import('./MarkdownRenderer').then((module) => ({ default: module.MarkdownRenderer })));
const COLLAPSED_LINES = 6;
const COLLAPSED_HEIGHT = 144;
interface SystemMessageProps {
    content: string;
    createdAt: string;
    onCopy?: (content: string, html?: string) => Promise<void> | void;
    hideActions?: boolean;
    hideTimestamp?: boolean;
}
export function SystemMessage(input: SystemMessageProps) {
    const props = mergeProps({ hideActions: false, hideTimestamp: false } as const, input);
    const { t } = useTranslation();
    const answerCopy = createAnswerCopy();
    const [expanded, setExpanded] = createSignal(false);
    const [height, setHeight] = createSignal(0);
    const contentId = createUniqueId();
    let content!: HTMLDivElement;
    onMount(() => {
        const measure = () => setHeight(content.scrollHeight);
        measure();
        if (typeof ResizeObserver === 'undefined')
            return;
        const observer = new ResizeObserver(measure);
        observer.observe(content);
        onCleanup(() => observer.disconnect());
    });
    const expandable = () => height() > COLLAPSED_HEIGHT + 24;
    const clipped = () => expandable() && !expanded();
    return (<section class="border-y py-3 bichat-line-subtle" aria-label={t('BiChat.System.ConversationSummary')}>
      <div class="mb-1 flex items-center gap-2">
        <h4 class="flex-1 bichat-section-label">{t('BiChat.System.ConversationSummary')}</h4>
        <Show when={!props.hideTimestamp}><Timestamp date={props.createdAt}/></Show>
        <Show when={!props.hideActions}><CopyButton onCopy={() => answerCopy.copyAnswer({ content: props.content }, props.onCopy && ((content) => props.onCopy!(content.text, content.html)))}/></Show>
      </div>
      <div id={contentId} class="overflow-hidden" style={clipped() ? { display: '-webkit-box', '-webkit-box-orient': 'vertical', '-webkit-line-clamp': COLLAPSED_LINES } : undefined}>
        <div ref={content} class="prose text-[13px] bichat-text-2">
          <Suspense fallback={<p class="bichat-meta">{t('BiChat.System.LoadingSummary')}</p>}><MarkdownRenderer content={props.content} sendDisabled/></Suspense>
        </div>
      </div>
      <Show when={expandable()}>
        <button type="button" onClick={() => setExpanded(value => !value)} aria-expanded={expanded()} aria-controls={contentId} class="bichat-btn bichat-btn--quiet -ml-2 mt-1 px-2">
          <CaretRight size={12} weight="bold" class={`transition-transform duration-150 ${expanded() ? '-rotate-90' : 'rotate-90'}`}/>
          {expanded() ? t('BiChat.System.ShowLess') : t('BiChat.System.ShowMore')}
        </button>
      </Show>
    </section>);
}
export default SystemMessage;
