import { createEffect, createSignal, onCleanup } from 'solid-js';
interface ScreenReaderAnnouncerProps {
    message: string;
    /** 'polite' waits for a pause in speech; 'assertive' interrupts it. */
    politeness?: 'polite' | 'assertive';
    /** Milliseconds after which the message is removed. */
    clearAfter?: number;
}
/** Reads a message aloud to screen reader users without showing it. */
export default function ScreenReaderAnnouncer(props: ScreenReaderAnnouncerProps) {
    const [announcement, setAnnouncement] = createSignal('');
    createEffect(() => {
        setAnnouncement(props.message);
        if (props.clearAfter && props.message) {
            const timer = setTimeout(() => setAnnouncement(''), props.clearAfter);
            onCleanup(() => clearTimeout(timer));
        }
    });
    return <div role="status" aria-live={props.politeness ?? 'polite'} aria-atomic="true" class="bichat-sr-only">{announcement()}</div>;
}
