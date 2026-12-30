import { formatDayLabel } from '../utils/dateFormatting';
import { useTranslation } from '../hooks/useTranslation';
interface DateSeparatorProps {
    date: Date;
}
export function DateSeparator(props: DateSeparatorProps) {
    const { t, locale } = useTranslation();
    return <div class="select-none py-1 text-center bichat-meta">{formatDayLabel(props.date, t, locale)}</div>;
}
export default DateSeparator;
