/** What the open chat knows about an answer first: it was asked for, it arrived, it failed, or the reader stopped it. */
export type RunPhase = 'started' | 'ended' | 'failed' | 'stopped';
export interface RunEventDetail {
    phase: RunPhase;
    sessionId: string;
    runId?: string;
}
const RUN_EVENT = 'bichat:run';
export function announceRun(phase: RunPhase, sessionId: string | undefined, runId?: string): void {
    if (typeof window === 'undefined' || !sessionId || sessionId === 'new')
        return;
    window.dispatchEvent(new CustomEvent<RunEventDetail>(RUN_EVENT, { detail: { phase, sessionId, runId } }));
}
export function onRun(handler: (detail: RunEventDetail) => void): () => void {
    const listener = (event: Event) => handler((event as CustomEvent<RunEventDetail>).detail);
    window.addEventListener(RUN_EVENT, listener);
    return () => window.removeEventListener(RUN_EVENT, listener);
}
