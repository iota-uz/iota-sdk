// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { writeClipboard } from './writeClipboard';
class Item { constructor(readonly parts: Record<string, Blob | Promise<Blob>>) {} }
const install = (clipboard: unknown) => {
  vi.stubGlobal('ClipboardItem', Item);
  Object.defineProperty(navigator, 'clipboard', { value: clipboard, configurable: true });
};
afterEach(() => { vi.unstubAllGlobals(); Reflect.deleteProperty(navigator, 'clipboard'); });
describe('writing to the clipboard', () => {
  it('says why nothing can be copied on an insecure page', async () => {
    // False green: any error would reject, so the TypeError of a missing object is ruled out by its text.
    install(undefined);
    await expect(writeClipboard({ text: 'a', html: '<p>a</p>' })).rejects.toThrow('HTTPS');
  });
  it('falls back to the plain text when formatted content is refused', async () => {
    // False green: without a refusal writeText is never needed, so the first call must have been made.
    const write = vi.fn().mockRejectedValue(new Error('NotAllowed'));
    const writeText = vi.fn().mockResolvedValue(undefined);
    install({ write, writeText });
    await writeClipboard({ text: 'a', html: '<p>a</p>' });
    await writeClipboard(Promise.resolve({ text: 'late', html: '<p>late</p>' }));
    expect(write).toHaveBeenCalledTimes(2);
    expect(writeText.mock.calls).toEqual([['a'], ['late']]);
  });
  it('asks the browser within the click while the content is still being built', async () => {
    // False green: awaiting the content first also ends in a write, so the call is checked before the content exists.
    const write = vi.fn().mockResolvedValue(undefined);
    install({ write, writeText: vi.fn() });
    let finish!: (content: { text: string; html: string }) => void;
    const done = writeClipboard(new Promise((resolve) => { finish = resolve; }));
    expect(write).toHaveBeenCalledTimes(1);
    finish({ text: 'a', html: '<p>a</p>' });
    await done;
    const { parts } = write.mock.calls[0][0][0] as Item;
    expect((await parts['text/html']).type).toBe('text/html');
    expect((await parts['text/plain']).size).toBe(1);
  });
  it('reports content that could not be built', async () => {
    // False green: a silent failure would look like a copy, so the original error must come through.
    install({ write: vi.fn().mockRejectedValue(new Error('no data')), writeText: vi.fn() });
    await expect(writeClipboard(Promise.reject(new Error('chunk failed')))).rejects.toThrow('chunk failed');
  });
});
