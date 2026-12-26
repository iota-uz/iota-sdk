/** Offers a browser notification while a long answer is on its way. Asking earlier would interrupt every short one. */
import { Show, createEffect, createMemo, createSignal, onCleanup } from 'solid-js';
import { useAnswerSignals } from '../context/AnswerSignalsContext';
import { useTranslation } from '../hooks/useTranslation';
const LONG_ANSWER_MS = 8_000;
export function AnswerNotificationOffer(props: { sessionId?: string }) {
    const { t } = useTranslation();
    const signals = useAnswerSignals();
    const notifications = signals?.notifications;
    const since = createMemo(() => props.sessionId ? signals?.waitingSince(props.sessionId) : undefined);
    const [long, setLong] = createSignal(false);
    createEffect(() => {
        const asked = since();
        if (asked === undefined)
            return;
        const timer = setTimeout(() => setLong(true), LONG_ANSWER_MS - (Date.now() - asked));
        onCleanup(() => {
            clearTimeout(timer);
            setLong(false);
        });
    });
    const state = () => long() ? notifications?.state() : undefined;
    return (<Show when={state() === 'ask' || state() === 'on'}>
      <div class="px-4 pb-1">
        <div class="bichat-column bichat-offer" data-testid="bichat-notify-offer">
          <Show when={state() === 'ask'} fallback={<>
              <span>{t('BiChat.Signals.NotifyOn')}</span>
              <button type="button" class="bichat-btn bichat-btn--quiet" onClick={() => notifications?.disable()} data-testid="bichat-notify-disable">{t('BiChat.Signals.NotifyDisable')}</button>
            </>}>
            <span>{t('BiChat.Signals.NotifyOffer')}</span>
            <span class="flex items-center gap-1">
              <button type="button" class="bichat-btn bichat-btn--tint" onClick={() => void notifications?.enable()} data-testid="bichat-notify-enable">{t('BiChat.Signals.NotifyEnable')}</button>
              <button type="button" class="bichat-btn bichat-btn--quiet" onClick={() => notifications?.decline()} data-testid="bichat-notify-decline">{t('BiChat.Signals.NotifyDecline')}</button>
            </span>
          </Show>
        </div>
      </div>
    </Show>);
}
