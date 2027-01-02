import { createSignal, mergeProps, Show } from 'solid-js';
import { useTranslation } from '../hooks/useTranslation';
interface ArchiveBannerProps {
    show?: boolean;
    onRestore?: () => Promise<void>;
    restoring?: boolean;
    onRestoreComplete?: () => void;
}
function ArchiveBanner(input: ArchiveBannerProps) {
    const props = mergeProps({ show: true, restoring: false } as const, input);
    const { t } = useTranslation();
    const [failed, setFailed] = createSignal(false);
    const restore = async () => {
        setFailed(false);
        try {
            await props.onRestore?.();
            props.onRestoreComplete?.();
        }
        catch {
            setFailed(true);
        }
    };
    return (<Show when={props.show}>
      <div class="flex items-center gap-4 border-b px-4 py-2 bichat-line-subtle bichat-surface" role="region" aria-label={t('BiChat.Archive.Banner')}>
        <div class="min-w-0 flex-1">
          <p class="bichat-label bichat-text-2 m-0">{t('BiChat.Archive.Archived')}</p>
          <Show when={failed()}><p class="bichat-label bichat-danger m-0" role="alert">{t('BiChat.Sidebar.FailedToRestoreChat')}</p></Show>
        </div>
        <Show when={props.onRestore}>
          <button type="button" onClick={() => void restore()} disabled={props.restoring} class="bichat-btn bichat-btn--secondary">
            <Show when={props.restoring}><span class="bichat-spinner" aria-hidden="true"/></Show>
            {props.restoring ? t('BiChat.Archive.Restoring') : t('BiChat.Archive.Restore')}
          </button>
        </Show>
      </div>
    </Show>);
}
export default ArchiveBanner;
