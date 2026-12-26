export interface ClipboardContent {
    text: string;
    html?: string;
}
/**
 * Word, Outlook and Excel take the HTML; a messenger or a plain field takes the text.
 * Content that is still being built is handed over as a promise: Safari allows a write only within the click itself.
 */
export async function writeClipboard(content: ClipboardContent | Promise<ClipboardContent>): Promise<void> {
    const clipboard = navigator.clipboard as Clipboard | undefined;
    if (!clipboard)
        throw new Error('Copying needs a secure (HTTPS) page');
    const plain = !(content instanceof Promise) && !content.html;
    if (!plain && typeof ClipboardItem !== 'undefined' && typeof clipboard.write === 'function') {
        try {
            const part = (type: string, read: (ready: ClipboardContent) => string) => {
                const blob = (ready: ClipboardContent) => new Blob([read(ready)], { type });
                if (!(content instanceof Promise))
                    return blob(content);
                const late = content.then(blob);
                // The browser may refuse before it reads the parts; the failure is reported below, once.
                late.catch(() => undefined);
                return late;
            };
            await clipboard.write([new ClipboardItem({ 'text/html': part('text/html', (ready) => ready.html ?? ''), 'text/plain': part('text/plain', (ready) => ready.text) })]);
            return;
        }
        catch {
            // Some browsers have the interface and still refuse HTML; the plain text is worth a try.
        }
    }
    await clipboard.writeText((await content).text);
}
