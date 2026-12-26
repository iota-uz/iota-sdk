import { onMount } from 'solid-js';
import { type ClipboardContent, writeClipboard } from '../utils/writeClipboard';
import type { CopiedAnswer, CopyWords } from '../utils/answerClipboard';
import type { CopiedTable } from '../utils/tableCopy';
import { useTranslation } from './useTranslation';
/** Formatted copying. Its Markdown code loads apart from the chat, before the first click. */
export function createAnswerCopy() {
    const { t, locale } = useTranslation();
    const load = () => import('../utils/answerClipboard');
    let ready: Awaited<ReturnType<typeof load>> | undefined;
    onMount(() => void load().then((module) => { ready = module; }, () => undefined));
    const words: CopyWords = {
        locale,
        sources: t('BiChat.Sources.Title'),
        source: (n) => t('BiChat.Sources.SourceN', { n: String(n) }),
        chart: t('BiChat.Chart.Title'),
        otherSlices: t('BiChat.Chart.RestOfSlices'),
    };
    const build = (make: (module: Awaited<ReturnType<typeof load>>) => ClipboardContent) => ready ? make(ready) : load().then(make);
    return {
        copyAnswer: async (answer: CopiedAnswer, write?: (content: ClipboardContent) => Promise<void> | void) => {
            const content = build((module) => module.answerClipboard(answer, words));
            await (write ? write(await content) : writeClipboard(content));
        },
        copyTable: (table: CopiedTable, text: string) => writeClipboard(build((module) => ({ text: [text, ...table.notes].join('\n'), html: module.tableHtml(table) }))),
    };
}
