export interface ClipboardContent {
    text: string;
    html?: string;
}
/** Word, Outlook and Excel take the HTML; a messenger or a plain field takes the text. */
export async function writeClipboard({ text, html }: ClipboardContent): Promise<void> {
    if (html && typeof ClipboardItem !== 'undefined' && typeof navigator.clipboard.write === 'function') {
        try {
            const blob = (type: string, value: string) => new Blob([value], { type });
            await navigator.clipboard.write([new ClipboardItem({ 'text/html': blob('text/html', html), 'text/plain': blob('text/plain', text) })]);
            return;
        }
        catch {
            // Some browsers have the interface and still refuse HTML; the plain text is worth a try.
        }
    }
    await navigator.clipboard.writeText(text);
}
