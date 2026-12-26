import { ArrowClockwise } from '../icons';
import { useTranslation } from '../hooks/useTranslation';
interface RetryActionAreaProps {
    /** Callback when retry button is clicked */
    onRetry: () => void;
}
export function RetryActionArea(props: RetryActionAreaProps) {
    const { t } = useTranslation();
    return (<div class="flex flex-wrap items-center gap-x-3 gap-y-2" role="status" aria-live="polite">
      <p class="bichat-note m-0"><span class="bichat-dot bichat-dot--warning" aria-hidden="true"/>{t('BiChat.Retry.Subtitle')}</p>
      <button type="button" onClick={() => props.onRetry()} class="bichat-btn bichat-btn--secondary">
        <ArrowClockwise size={14}/>
        {t('BiChat.Retry.Button')}
      </button>
    </div>);
}
export default RetryActionArea;
