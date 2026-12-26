/** Offers a browser notification while a long answer is on its way. Asking earlier would interrupt every short one. */
import { Show, createEffect, createMemo, createSignal, onCleanup } from 'solid-js';
import { Bell } from '../icons';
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
              <button type="button" class="bichat-btn bichat-btn--quiet" onClick={() => notifications?.decline()} data-testid="bichat-notify-disable">{t('BiChat.Signals.NotifyDisable')}</button>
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
/** The permanent switch at the foot of the chat list. Where the browser forbids notifications it says so: a switch there would do nothing. */
export function AnswerNotificationSwitch() {
    const { t } = useTranslation();
    const notifications = useAnswerSignals()?.notifications;
    const on = () => notifications?.state() === 'on';
    return (<Show when={notifications && notifications.state() !== 'unsupported'}>
      <Show when={notifications?.state() !== 'blocked'} fallback={
        <div class="bichat-note px-2.5 py-1.5" data-testid="bichat-notify-blocked">
          <Bell size={16} class="mt-0.5 shrink-0"/>
          <div class="min-w-0">
            <p class="m-0">{t('BiChat.Signals.NotifySetting')}</p>
            <p class="bichat-meta m-0">{t('BiChat.Signals.NotifyBlocked')}</p>
          </div>
        </div>}>
        <button type="button" role="switch" aria-checked={on()} class="bichat-menu-item" onClick={() => on() ? notifications?.decline() : void notifications?.enable()} data-testid="bichat-notify-switch">
          <Bell size={16}/>
          <span class="min-w-0 flex-1">{t('BiChat.Signals.NotifySetting')}</span>
          <span class="bichat-meta" aria-hidden="true">{t(on() ? 'BiChat.Signals.NotifySettingOn' : 'BiChat.Signals.NotifySettingOff')}</span>
        </button>
      </Show>
    </Show>);
}
