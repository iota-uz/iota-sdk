import { createSignal, onCleanup } from 'solid-js';
/** Runs a copy action and reports "done" or "failed" for a short moment. */
export function createCopyFeedback(copy: () => Promise<void> | void, duration = 2000) {
    const [state, setState] = createSignal<'idle' | 'done' | 'failed'>('idle');
    let timer: ReturnType<typeof setTimeout> | undefined;
    onCleanup(() => clearTimeout(timer));
    const run = async () => {
        try {
            await copy();
            setState('done');
        }
        catch {
            setState('failed');
        }
        clearTimeout(timer);
        timer = setTimeout(() => setState('idle'), duration);
    };
    return { state, run };
}
