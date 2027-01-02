/** Skip link for keyboard users; visible only while focused. */
import { useTranslation } from '../hooks/useTranslation';
export default function SkipLink() {
    const { t } = useTranslation();
    return <a href="#main-content" class="bichat-skip-link bichat-btn bichat-btn--secondary">{t('BiChat.SkipLink.Label')}</a>;
}
