import { createMemo, Show } from 'solid-js';
import Prism from 'prismjs';
import 'prismjs/components/prism-javascript';
import 'prismjs/components/prism-typescript';
import 'prismjs/components/prism-jsx';
import 'prismjs/components/prism-tsx';
import 'prismjs/components/prism-python';
import 'prismjs/components/prism-go';
import 'prismjs/components/prism-sql';
import 'prismjs/components/prism-bash';
import 'prismjs/components/prism-json';
import 'prismjs/components/prism-yaml';
import 'prismjs/components/prism-java';
import 'prismjs/components/prism-c';
import 'prismjs/components/prism-cpp';
import 'prismjs/components/prism-csharp';
import 'prismjs/components/prism-ruby';
import 'prismjs/components/prism-markup-templating';
import 'prismjs/components/prism-php';
import { Copy, Check } from '../icons';
import { createCopyFeedback } from '../hooks/createCopyFeedback';
import { useTranslation } from '../hooks/useTranslation';
interface CodeBlockProps {
    language: string;
    value: string;
    inline?: boolean;
    copyLabel?: string;
    copiedLabel?: string;
}
const aliases: Record<string, string> = { js: 'javascript', ts: 'typescript', py: 'python', rb: 'ruby', yml: 'yaml', sh: 'bash', xml: 'markup', html: 'markup' };
export function CodeBlock(props: CodeBlockProps) {
    const { t } = useTranslation();
    const { state, run } = createCopyFeedback(() => navigator.clipboard.writeText(props.value));
    const language = createMemo(() => aliases[props.language.toLowerCase()] ?? (props.language.toLowerCase() || 'text'));
    const html = createMemo(() => {
        const grammar = Prism.languages[language()];
        return grammar ? Prism.highlight(props.value, grammar, language()) : String(Prism.util.encode(props.value));
    });
    const label = () => state() === 'failed' ? t('BiChat.Message.CopyFailed')
        : state() === 'done' ? props.copiedLabel ?? t('BiChat.Message.Copied')
            : props.copyLabel ?? t('BiChat.Message.Copy');
    return (<Show when={!props.inline} fallback={<code>{props.value}</code>}>
      <div class="my-4 min-w-0 overflow-hidden rounded-lg bichat-fill">
        <div class="flex items-center justify-between gap-3 pl-3.5 pr-1.5 pt-1">
          <span class="bichat-meta">{language() === 'text' ? '' : language()}</span>
          <button type="button" onClick={() => void run()} class="bichat-btn bichat-btn--quiet px-2" aria-live="polite">
            <Show when={state() === 'done'} fallback={<Copy size={14}/>}><Check size={14}/></Show>
            {label()}
          </button>
        </div>
        <pre class="bichat-code m-0 overflow-x-auto px-3.5 pb-3 pt-1 text-[13px] leading-6"><code class={'language-' + language()} innerHTML={html()}/></pre>
      </div>
    </Show>);
}
export default CodeBlock;
