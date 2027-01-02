import { formatRelativeTime } from '../utils/dateFormatting';
import { formatDateTime } from '../utils/format';
import { useTranslation } from '../hooks/useTranslation';
/** Relative time with the exact date and time on hover. */
export function Timestamp(props: { date: string; class?: string }) {
    const { t, locale } = useTranslation();
    return <time dateTime={props.date} title={formatDateTime(props.date, locale)} class={props.class ?? 'bichat-meta'}>{formatRelativeTime(props.date, t, locale)}</time>;
}
export default Timestamp;
