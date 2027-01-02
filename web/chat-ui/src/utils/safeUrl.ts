/** Links in answers and artifacts come from a model or a tool, so their scheme is checked before the browser gets them. */
const LINK_PROTOCOLS = ['http:', 'https:', 'blob:'];
/** The URL if it is relative, http(s) or blob; undefined for `javascript:`, `data:` and unreadable input. */
export function safeUrl(input: string | null | undefined): string | undefined {
    const value = input?.trim();
    if (!value)
        return undefined;
    try {
        return LINK_PROTOCOLS.includes(new URL(value, window.location.href).protocol) ? value : undefined;
    }
    catch {
        return undefined;
    }
}
/** As `safeUrl`, plus inline image data. SVG is left out: opened on its own it can run scripts. */
export function safeImageUrl(input: string | null | undefined): string | undefined {
    return /^\s*data:image\/(?!svg)/i.test(input ?? '') ? input!.trim() : safeUrl(input);
}
/** A page of this application. Record links come from the server, so anything else is refused. */
export function recordUrl(input: string | null | undefined): string | undefined {
    // A browser drops tabs and line breaks, so «/<tab>/host» would leave the application.
    return input && /^\/(?![/\\])\P{Cc}*$/u.test(input) ? safeUrl(input) : undefined;
}
