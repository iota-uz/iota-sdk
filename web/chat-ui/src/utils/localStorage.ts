/** Storage can be blocked by the browser; a lost preference must not break the page. */
export function readStored(key: string): string | null {
    try {
        return window.localStorage.getItem(key);
    }
    catch {
        return null;
    }
}
export function writeStored(key: string, value: string): void {
    try {
        window.localStorage.setItem(key, value);
    }
    catch { /* the preference lasts until reload */ }
}
