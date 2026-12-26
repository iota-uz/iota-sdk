import { useTranslation } from '../hooks/useTranslation';
function StreamingCursor() {
    const { t } = useTranslation();
    return <span role="img" class="ml-0.5 inline-block h-4 w-[2px] translate-y-[3px] animate-pulse bg-current" aria-label={t('BiChat.Common.AITyping')}/>;
}
export { StreamingCursor };
export default StreamingCursor;
